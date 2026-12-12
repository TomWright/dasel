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
	for _, c := range p.comments {
		comments = append(comments, parsing.SourceComment{
			Lines:  xmlCommentLines(c.text),
			Pos:    lines.pos(c.start),
			Inline: c.inline,
		})
	}
	parsing.AttachSourceComments(el.childEntries(lines), comments, res, res, -1)
	return res, nil
}

// xmlParser reads elements and comments from a decoder.
type xmlParser struct {
	decoder  *xml.Decoder
	data     []byte
	comments []xmlSourceComment
	// lastTokenEnd is the offset at which the last token ended.
	lastTokenEnd int64
	// lastCodeEnd is the offset at which the last token other than a comment or whitespace ended.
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
		if len(child.Children) > 0 {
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
		}
		res = append(res, entry)
	}
	return res
}

// xmlCommentLines returns the lines of an XML comment.
func xmlCommentLines(text string) []string {
	if !strings.ContainsAny(text, "\r\n") {
		return []string{strings.TrimSuffix(strings.TrimPrefix(text, " "), " ")}
	}
	return parsing.BlockCommentLines(text)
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
		res.SetMetadataValue("xml_processing_instructions", e.ProcessingInstructions)
	}
	if err := res.SetMapKey("name", model.NewStringValue(e.Name)); err != nil {
		return nil, err
	}
	if err := res.SetMapKey("attrs", attrs); err != nil {
		return nil, err
	}

	if err := res.SetMapKey("content", model.NewStringValue(e.Content)); err != nil {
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
	if len(e.Attrs) == 0 && len(e.Children) == 0 {
		e.value = model.NewStringValue(e.Content)
		return e.value, nil
	}

	res := model.NewMapValue()
	e.value = res
	if len(e.ProcessingInstructions) > 0 {
		res.SetMetadataValue("xml_processing_instructions", e.ProcessingInstructions)
	}
	for _, attr := range e.Attrs {
		if err := res.SetMapKey("-"+attr.Name, model.NewStringValue(attr.Value)); err != nil {
			return nil, err
		}
	}

	if len(e.Content) > 0 {
		if err := res.SetMapKey("#text", model.NewStringValue(e.Content)); err != nil {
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
	switch t := t.(type) {
	case xml.Comment:
	case xml.CharData:
		if len(bytes.TrimSpace(t)) > 0 {
			p.lastCodeEnd = p.lastTokenEnd
		}
	default:
		p.lastCodeEnd = p.lastTokenEnd
	}
	return t, start, err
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
