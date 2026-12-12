package xml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
)

// Security limits for XML parsing to prevent DoS attacks.
// These limits are intentionally conservative to balance usability and safety.
const (
	maxCommentLength = 10_000     // Maximum bytes per comment (10KB) - prevents memory exhaustion from single large comments
	maxTotalComments = 1_000      // Maximum comments per document - prevents abuse via comment flooding
	maxXMLSize       = 10_000_000 // Maximum XML input size (10MB) - prevents processing of excessively large files
	maxXMLDepth      = 10_000     // Maximum element nesting depth - prevents stack overflow from deeply nested documents
)

// ErrXMLMaxDepthExceeded is returned when XML nesting depth exceeds maxXMLDepth.
var ErrXMLMaxDepthExceeded = errors.New("xml nesting depth exceeded")

func newXMLReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &xmlReader{
		structured: options.Ext["xml-mode"] == "structured",
	}, nil
}

type xmlReader struct {
	structured bool
}

// Read reads a value from a byte slice.
func (j *xmlReader) Read(data []byte) (*model.Value, error) {
	if len(data) > maxXMLSize {
		return nil, fmt.Errorf("XML input exceeds maximum size of %d bytes", maxXMLSize)
	}

	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true

	p := &xmlParser{decoder: decoder, data: data}
	el, err := p.parseElement(xml.StartElement{
		Name: xml.Name{
			Local: "root",
		},
	}, 0)
	if err != nil {
		return nil, err
	}

	var res *model.Value
	if j.structured {
		res, err = el.toStructuredModel()
	} else {
		res, err = el.toFriendlyModel()
	}
	if err != nil {
		return nil, err
	}

	res.MarkAsDocument()
	lines := newLineIndex(data)
	comments := make([]parsing.SourceComment, 0, len(p.comments))
	multiLine := false
	for _, c := range p.comments {
		pos := lines.pos(c.start)
		// A comment is kept as one entry, however many lines it is written
		// on. The lines after its first are given placeholders, so that
		// comments are placed knowing which lines they are on.
		n := strings.Count(c.text, "\n") + 1
		sourceLines := make([]string, n)
		sourceLines[0] = xmlCommentText(c.text, pos.Col-1+len("<!--"))
		for i := 1; i < n; i++ {
			sourceLines[i] = commentContinuation
		}
		multiLine = multiLine || n > 1
		comments = append(comments, parsing.SourceComment{
			Lines:  sourceLines,
			Pos:    pos,
			Inline: c.inline,
		})
	}
	parsing.AttachSourceComments(el.childEntries(lines), comments, res, res, -1)
	if multiLine {
		el.dropCommentContinuations()
	}
	return res, nil
}

// commentContinuation stands in for the lines of a comment after its first
// while comments are placed, and is then dropped.
const commentContinuation = "\x00xml comment continuation\x00"

// dropCommentContinuations removes the placeholders for the lines of
// comments after their first from the comments of the values read from the
// element and the elements within it.
func (e *xmlElement) dropCommentContinuations() {
	dropCommentContinuations(e.value)
	dropCommentContinuations(e.textValue)
	for _, child := range e.Children {
		child.dropCommentContinuations()
	}
}

func dropCommentContinuations(v *model.Value) {
	c := v.Comments()
	if c.IsEmpty() {
		return
	}
	isContinuation := func(s string) bool { return s == commentContinuation }
	c.Before = slices.DeleteFunc(slices.Clone(c.Before), isContinuation)
	c.Inline = strings.ReplaceAll(c.Inline, " "+commentContinuation, "")
	c.After = slices.DeleteFunc(slices.Clone(c.After), isContinuation)
	v.SetComments(c)
}

// commentTexts returns the text of comments, without the placeholders for
// the lines after their first.
func commentTexts(comments []parsing.SourceComment) []string {
	res := make([]string, 0, len(comments))
	for _, c := range comments {
		res = append(res, c.Lines[0])
	}
	return res
}

// xmlParser reads elements and comments from a decoder.
type xmlParser struct {
	decoder  *xml.Decoder
	data     []byte
	comments []xmlSourceComment
	// lastTokenEnd is the offset at which the last token ended.
	lastTokenEnd int64
	// lastCodeEnd is the offset at which the last token other than a comment
	// or whitespace ended, not counting the whitespace after any text.
	lastCodeEnd int64
}

// xmlSourceComment is a comment read from a document.
type xmlSourceComment struct {
	text   string
	start  int64
	inline bool
}

// lineIndex finds the line and column of byte offsets in a document.
type lineIndex struct {
	starts []int64
}

func newLineIndex(data []byte) *lineIndex {
	starts := []int64{0}
	for i, b := range data {
		if b == '\n' {
			starts = append(starts, int64(i+1))
		}
	}
	return &lineIndex{starts: starts}
}

func (l *lineIndex) pos(offset int64) parsing.SourcePos {
	i, found := slices.BinarySearch(l.starts, offset)
	if !found {
		i--
	}
	return parsing.SourcePos{Line: i + 1, Col: int(offset-l.starts[i]) + 1}
}

// childEntries returns the entries for the values read from the element's children.
func (e *xmlElement) childEntries(lines *lineIndex) []parsing.SourceEntry {
	res := make([]parsing.SourceEntry, 0, len(e.Children))
	for _, child := range e.Children {
		if child.value == nil {
			continue
		}
		entry := parsing.SourceEntry{
			Value:      child.value,
			Start:      lines.pos(child.start),
			End:        lines.pos(child.end),
			InlineLine: lines.pos(child.end).Line,
		}
		switch {
		case len(child.Children) > 0:
			openLine := lines.pos(child.innerStart).Line
			value := child.value
			childEntries := child.childEntries(lines)
			// A comment after the start tag is the element's inline comment.
			entry.InlineLine = openLine
			entry.InnerStart = lines.pos(child.innerStart)
			entry.InnerEnd = lines.pos(child.innerEnd)
			entry.Children = func(comments []parsing.SourceComment) {
				parsing.AttachSourceComments(childEntries, comments, value, nil, openLine)
			}
		case child.hasComments:
			// Comments inside an element without child elements stay inside
			// it: around its text if it has any, or after its value otherwise.
			value := child.value
			var textEntries []parsing.SourceEntry
			if child.textValue != nil {
				textEntries = []parsing.SourceEntry{{
					Value:      child.textValue,
					Start:      lines.pos(child.textStart),
					End:        lines.pos(child.textEnd),
					InlineLine: lines.pos(child.textEnd).Line,
				}}
			}
			entry.InnerStart = lines.pos(child.innerStart)
			entry.InnerEnd = lines.pos(child.innerEnd)
			entry.Children = func(comments []parsing.SourceComment) {
				if textEntries != nil {
					parsing.AttachSourceComments(textEntries, comments, value, nil, -1)
					return
				}
				if len(comments) == 0 {
					return
				}
				inner := commentTexts(comments)
				parsing.AddCommentsAfter(value, inner)
				value.SetMetadataValue(xmlInnerCommentsKey, len(inner))
			}
		}
		res = append(res, entry)
	}
	return res
}

// xmlCommentText returns the text of an XML comment, which starts at column
// col of its line. A comment written on several lines is returned with a
// line break between each line, without the lines holding only its markers,
// and without the indentation common to its lines, so that the indentation
// of each line relative to the others is kept.
func xmlCommentText(text string, col int) string {
	if !strings.ContainsAny(text, "\r\n") {
		return strings.TrimSuffix(strings.TrimPrefix(text, " "), " ")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}

	// The text on the line of the opening marker has no indentation of its
	// own, so it only limits the indentation removed from the other lines.
	first := strings.TrimLeft(lines[0], " \t")
	firstCol := col + len(lines[0]) - len(first)
	indent, found := "", false
	for _, l := range lines[1:] {
		if l == "" {
			continue
		}
		lineIndent := l[:len(l)-len(strings.TrimLeft(l, " \t"))]
		if !found {
			indent, found = lineIndent, true
			continue
		}
		n := 0
		for n < len(indent) && n < len(lineIndent) && indent[n] == lineIndent[n] {
			n++
		}
		indent = indent[:n]
	}
	if first != "" && firstCol < len(indent) {
		indent = indent[:firstCol]
	}

	res := make([]string, 0, len(lines))
	if first != "" {
		res = append(res, first)
	}
	for _, l := range lines[1:] {
		if len(res) == 0 && l == "" {
			continue
		}
		res = append(res, strings.TrimPrefix(l, indent))
	}
	for len(res) > 0 && res[len(res)-1] == "" {
		res = res[:len(res)-1]
	}
	return strings.Join(res, "\n")
}

func (e *xmlElement) toStructuredModel() (*model.Value, error) {
	attrs := model.NewMapValue()
	for _, attr := range e.Attrs {
		if err := attrs.SetMapKey(attr.Name, model.NewStringValue(attr.Value)); err != nil {
			return nil, err
		}
	}
	res := model.NewMapValue()
	e.value = res
	if len(e.ProcessingInstructions) > 0 {
		res.SetMetadataValue(xmlProcessingInstructionsKey, e.ProcessingInstructions)
	}
	if err := res.SetMapKey("name", model.NewStringValue(e.Name)); err != nil {
		return nil, err
	}
	if err := res.SetMapKey("attrs", attrs); err != nil {
		return nil, err
	}

	content := model.NewStringValue(e.Content)
	if e.hasText {
		e.textValue = content
	}
	if err := res.SetMapKey("content", content); err != nil {
		return nil, err
	}
	children := model.NewSliceValue()
	for _, child := range e.Children {
		childModel, err := child.toStructuredModel()
		if err != nil {
			return nil, err
		}
		if err := children.Append(childModel); err != nil {
			return nil, err
		}
	}
	if err := res.SetMapKey("children", children); err != nil {
		return nil, err
	}
	return res, nil
}

func (e *xmlElement) toFriendlyModel() (*model.Value, error) {
	// An element holding comments is read as a map, so that the comments
	// can be kept on its text, or on the map if it has no text.
	if len(e.Attrs) == 0 && len(e.Children) == 0 && !e.hasComments {
		e.value = model.NewStringValue(e.Content)
		if len(e.ProcessingInstructions) > 0 {
			e.value.SetMetadataValue(xmlProcessingInstructionsKey, e.ProcessingInstructions)
		}
		return e.value, nil
	}

	res := model.NewMapValue()
	e.value = res
	if len(e.ProcessingInstructions) > 0 {
		res.SetMetadataValue(xmlProcessingInstructionsKey, e.ProcessingInstructions)
	}
	for _, attr := range e.Attrs {
		if err := res.SetMapKey("-"+attr.Name, model.NewStringValue(attr.Value)); err != nil {
			return nil, err
		}
	}

	if len(e.Content) > 0 {
		e.textValue = model.NewStringValue(e.Content)
		if err := res.SetMapKey("#text", e.textValue); err != nil {
			return nil, err
		}
	}

	if len(e.Children) > 0 {
		childElementKeys := make([]string, 0)
		childElements := make(map[string][]*xmlElement)
		// childOrder records document-order child names for round-trip preservation.
		childOrder := make([]string, 0, len(e.Children))

		for _, child := range e.Children {
			if _, ok := childElements[child.Name]; !ok {
				childElementKeys = append(childElementKeys, child.Name)
			}
			childElements[child.Name] = append(childElements[child.Name], child)
			childOrder = append(childOrder, child.Name)
		}

		for _, key := range childElementKeys {
			cs := childElements[key]
			switch len(cs) {
			case 0:
				continue
			case 1:
				childModel, err := cs[0].toFriendlyModel()
				if err != nil {
					return nil, err
				}
				if err := res.SetMapKey(key, childModel); err != nil {
					return nil, err
				}
			default:
				children := model.NewSliceValue()
				for _, child := range cs {
					childModel, err := child.toFriendlyModel()
					if err != nil {
						return nil, err
					}
					if err := children.Append(childModel); err != nil {
						return nil, err
					}
				}
				if err := res.SetMapKey(key, children); err != nil {
					return nil, err
				}
			}
		}

		res.SetMetadataValue(xmlChildOrderKey, childOrder)
	}

	return res, nil
}

// source returns the document between two offsets.
func (p *xmlParser) source(start, end int64) []byte {
	if start < 0 || end > int64(len(p.data)) || start > end {
		return nil
	}
	return p.data[start:end]
}

// nextToken returns the next token, along with the offset it starts at.
func (p *xmlParser) nextToken() (xml.Token, int64, error) {
	start := p.lastTokenEnd
	t, err := p.decoder.Token()
	p.lastTokenEnd = p.decoder.InputOffset()
	switch t.(type) {
	case xml.Comment:
	case xml.CharData:
		if _, end, ok := p.textBounds(start, p.lastTokenEnd); ok {
			p.lastCodeEnd = end
		}
	default:
		p.lastCodeEnd = p.lastTokenEnd
	}
	return t, start, err
}

// textBounds returns where the text between two offsets starts and ends,
// without the white space around it, and false if it is all white space.
func (p *xmlParser) textBounds(start, end int64) (int64, int64, bool) {
	src := p.source(start, end)
	trimmed := bytes.TrimLeft(src, " \t\r\n")
	if len(trimmed) == 0 {
		return 0, 0, false
	}
	textStart := start + int64(len(src)-len(trimmed))
	return textStart, textStart + int64(len(bytes.TrimRight(trimmed, " \t\r\n"))), true
}

func (p *xmlParser) parseElement(element xml.StartElement, depth int) (*xmlElement, error) {
	if depth > maxXMLDepth {
		return nil, ErrXMLMaxDepthExceeded
	}

	el := &xmlElement{
		Name:                   element.Name.Local,
		Attrs:                  make([]xmlAttr, 0),
		Children:               make([]*xmlElement, 0),
		ProcessingInstructions: make([]*xmlProcessingInstruction, 0),
		innerStart:             p.lastTokenEnd,
	}

	for _, attr := range element.Attr {
		el.Attrs = append(el.Attrs, xmlAttr{
			Name:  attr.Name.Local,
			Value: attr.Value,
		})
	}

	var processingInstructions []*xmlProcessingInstruction

	for {
		t, start, err := p.nextToken()
		if errors.Is(err, io.EOF) {
			if el.Name == "root" {
				return el, nil
			}
			return nil, fmt.Errorf("unexpected EOF")
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read token: %w", err)
		}
		if t == nil {
			if el.Name == "root" {
				return el, nil
			}
			return nil, fmt.Errorf("unexpected nil token")
		}

		switch t := t.(type) {
		case xml.StartElement:
			child, err := p.parseElement(t, depth+1)
			if err != nil {
				return nil, err
			}
			child.start = start
			if len(processingInstructions) > 0 {
				child.ProcessingInstructions = processingInstructions
				processingInstructions = nil
			}
			el.Children = append(el.Children, child)
		case xml.CharData:
			stringContent := string(t)
			if strings.TrimSpace(stringContent) == "" {
				continue
			}
			el.Content += stringContent
			if textStart, textEnd, ok := p.textBounds(start, p.lastTokenEnd); ok {
				if !el.hasText {
					el.textStart = textStart
				}
				el.textEnd = textEnd
				el.hasText = true
			}
		case xml.EndElement:
			el.innerEnd = start
			el.end = p.lastTokenEnd
			return el, nil
		case xml.Comment:
			commentText := string(t)
			if len(commentText) > maxCommentLength {
				return nil, fmt.Errorf("comment exceeds maximum length of %d bytes", maxCommentLength)
			}
			if len(p.comments) >= maxTotalComments {
				return nil, fmt.Errorf("document exceeds maximum comment count of %d", maxTotalComments)
			}
			p.comments = append(p.comments, xmlSourceComment{
				text:   commentText,
				start:  start,
				inline: p.lastCodeEnd > 0 && !bytes.ContainsAny(p.source(p.lastCodeEnd, start), "\r\n"),
			})
			// The comments of the document itself don't change how it is read.
			el.hasComments = depth > 0
			continue
		case xml.ProcInst:
			pi := &xmlProcessingInstruction{
				Target: t.Target,
				Value:  string(t.Inst),
			}
			processingInstructions = append(processingInstructions, pi)
			continue
		case xml.Directive:
			continue
		case xml.Attr:
			continue
		default:
			return nil, fmt.Errorf("unexpected token: %v", t)
		}
	}
}
