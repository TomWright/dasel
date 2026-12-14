package xml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
)

// isValidXMLNameStartChar reports whether r is a valid first character of an
// XML Name, per the XML 1.0 (Fifth Edition) specification §2.3.
func isValidXMLNameStartChar(r rune) bool {
	return r == ':' || r == '_' ||
		(r >= 'A' && r <= 'Z') ||
		(r >= 'a' && r <= 'z') ||
		(r >= 0xC0 && r <= 0xD6) ||
		(r >= 0xD8 && r <= 0xF6) ||
		(r >= 0xF8 && r <= 0x2FF) ||
		(r >= 0x370 && r <= 0x37D) ||
		(r >= 0x37F && r <= 0x1FFF) ||
		(r >= 0x200C && r <= 0x200D) ||
		(r >= 0x2070 && r <= 0x218F) ||
		(r >= 0x2C00 && r <= 0x2FEF) ||
		(r >= 0x3001 && r <= 0xD7FF) ||
		(r >= 0xF900 && r <= 0xFDCF) ||
		(r >= 0xFDF0 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0xEFFFF)
}

// isValidXMLNameChar reports whether r is a valid subsequent character of an
// XML Name, per the XML 1.0 (Fifth Edition) specification §2.3.
func isValidXMLNameChar(r rune) bool {
	return isValidXMLNameStartChar(r) ||
		r == '-' || r == '.' ||
		(r >= '0' && r <= '9') ||
		r == 0xB7 ||
		(r >= 0x0300 && r <= 0x036F) ||
		(r >= 0x203F && r <= 0x2040)
}

// isValidXMLName reports whether s is a valid XML element or attribute name.
func isValidXMLName(s string) bool {
	if s == "" {
		return false
	}
	first, size := utf8.DecodeRuneInString(s)
	if (first == utf8.RuneError && size == 1) || !isValidXMLNameStartChar(first) {
		return false
	}
	for i := size; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && w == 1) || !isValidXMLNameChar(r) {
			return false
		}
		i += w
	}
	return true
}

func newXMLWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	return &xmlWriter{
		options: options,
	}, nil
}

type xmlWriter struct {
	options parsing.WriterOptions
}

// Write writes a value to a byte slice.
func (j *xmlWriter) Write(value *model.Value) ([]byte, error) {
	// Write emits the synthetic root's children, so scalar roots would be
	// discarded. Preserve their rejection while allowing nested scalars.
	switch value.Type() {
	case model.TypeInt, model.TypeFloat, model.TypeBool:
		return nil, fmt.Errorf("failed to convert to element: xml writer does not support value type: %s", value.Type())
	}

	buf := new(bytes.Buffer)
	writer := xml.NewEncoder(buf)
	defer func() {
		_ = writer.Close()
	}()
	if j.options.Compact {
		writer.Indent("", "")
	} else {
		writer.Indent("", "  ")
	}

	// The value's own comments are written around it only if it is a
	// document, which the document's comments below do.
	element, err := j.toElement("root", value, true)
	if err != nil {
		return nil, fmt.Errorf("failed to convert to element: %w", err)
	}
	// The document has no line of its own for an inline comment.
	doc := parsing.InlineCommentBefore(value.DocumentComments())
	if j.options.StripComments {
		doc = model.Comments{}
	}
	trailing := doc.After
	if len(element.Children) > 0 {
		element.Children[0].first = true
		// The document's comments go before its first element, after any processing instructions.
		element.Children[0].docComments.Before = doc.Before
	} else {
		// A document without elements holds nothing but its comments.
		trailing = append(slices.Clone(doc.Before), doc.After...)
	}
	for _, c := range element.Children {
		c.compact = j.options.Compact
		if err := writer.Encode(c); err != nil {
			return nil, err
		}
		if !j.options.Compact {
			if err := writer.EncodeToken(xml.CharData("\n")); err != nil {
				return nil, err
			}
		}
	}

	for i, line := range trailing {
		// A blank line separates the comments after the document from its
		// last element, and each comment starts on a new line.
		if !j.options.Compact && (i > 0 || len(element.Children) > 0) {
			if err := writer.EncodeToken(xml.CharData("\n")); err != nil {
				return nil, err
			}
		}
		if err := encodeComment(writer, line, 0, j.options.Compact); err != nil {
			return nil, err
		}
	}

	if err := writer.Flush(); err != nil {
		return nil, err
	}
	outBytes := buf.Bytes()
	if !bytes.HasSuffix(outBytes, []byte("\n")) {
		outBytes = append(outBytes, '\n')
	}
	return outBytes, nil
}

// toElement returns the element for a value. top is true for the value given
// to Write, whose own comments are left out, as they describe its entry in
// the document it was selected from.
func (j *xmlWriter) toElement(key string, value *model.Value, top bool) (*xmlElement, error) {
	if !isValidXMLName(key) {
		return nil, fmt.Errorf("key %q is not a valid XML element name", key)
	}
	readProcessingInstructions := func() []*xmlProcessingInstruction {
		if piMeta, ok := value.MetadataValue(xmlProcessingInstructionsKey); ok && piMeta != nil {
			if pis, ok := piMeta.([]*xmlProcessingInstruction); ok {
				return pis
			}
		}
		return nil
	}
	readComments := func() model.Comments {
		if j.options.StripComments || top {
			return model.Comments{}
		}
		return value.Comments()
	}
	// readInnerComments returns how many of the after comments were read
	// from inside the element. They are only written inside it while they
	// are still the comments it was read with, as a value assigned over
	// another keeps the comments of the value it replaces.
	readInnerComments := func() int {
		v, _ := value.MetadataValue(xmlInnerCommentsKey)
		inner, _ := v.([]string)
		after := value.Comments().After
		if j.options.StripComments || top || len(inner) == 0 || len(inner) > len(after) || !slices.Equal(after[:len(inner)], inner) {
			return 0
		}
		return len(inner)
	}
	switch value.Type() {

	case model.TypeString, model.TypeInt, model.TypeFloat, model.TypeBool:
		strVal, err := valueToString(value)
		return &xmlElement{
			Name:                   key,
			Content:                strVal,
			ProcessingInstructions: readProcessingInstructions(),
			Comments:               readComments(),
			innerComments:          readInnerComments(),
		}, err

	case model.TypeMap:
		kvs, err := value.MapKeyValues()
		if err != nil {
			return nil, err
		}

		el := &xmlElement{
			Name:                   key,
			ProcessingInstructions: readProcessingInstructions(),
			Comments:               readComments(),
			innerComments:          readInnerComments(),
		}

		if err := extractAttrsAndText(kvs, el); err != nil {
			return nil, err
		}
		if j.options.StripComments {
			el.textComments = model.Comments{}
		} else if !top {
			el.Comments = withAttributeComments(el.Comments, kvs)
		}

		orderMeta, hasOrder := value.MetadataValue(xmlChildOrderKey)
		if hasOrder {
			childOrder, ok := orderMeta.([]string)
			if !ok {
				hasOrder = false
			} else {
				if err := j.buildChildrenOrdered(kvs, el, childOrder); err != nil {
					return nil, err
				}
			}
		}

		if !hasOrder {
			if err := j.buildChildrenUnordered(kvs, el); err != nil {
				return nil, err
			}
		}

		return el, nil
	case model.TypeSlice:
		el := &xmlElement{
			Name:                   "root",
			ProcessingInstructions: readProcessingInstructions(),
			Comments:               readComments(),
			useChildrenOnly:        true,
		}
		if err := value.RangeSlice(func(i int, value *model.Value) error {
			childEl, err := j.toElement(key, value, false)
			if err != nil {
				return err
			}
			el.appendChild(childEl)

			return nil
		}); err != nil {
			return nil, err
		}
		// The slice's own comments go before its first element and after its
		// last. Its inline comment is the first element's, unless that has
		// one of its own, in which case it goes before the first element.
		// A document's comments are written around it by Write instead.
		if c := el.Comments; len(el.Children) > 0 && !c.IsEmpty() && !value.IsDocument() {
			first, last := el.Children[0], el.Children[len(el.Children)-1]
			before := slices.Clone(c.Before)
			if first.Comments.Inline == "" {
				first.Comments.Inline = c.Inline
			} else if c.Inline != "" {
				before = append(before, c.Inline)
			}
			first.Comments.Before = append(before, first.Comments.Before...)
			last.Comments.After = append(slices.Clone(last.Comments.After), c.After...)
		}
		return el, nil
	default:
		return nil, fmt.Errorf("xml writer does not support value type: %s", value.Type())
	}
}

// withAttributeComments returns the comments of an element with those of its
// attributes, the "-" prefixed keys in kvs, added. A comment can't go within a
// start tag, so they go before the element, apart from an inline comment,
// which goes after the start tag if the element has none of its own.
func withAttributeComments(c model.Comments, kvs []model.KeyValue) model.Comments {
	for _, kv := range kvs {
		if !strings.HasPrefix(kv.Key, "-") {
			continue
		}
		ac := kv.Value.Comments()
		if ac.IsEmpty() {
			continue
		}
		c.Before = append(slices.Clone(c.Before), ac.Before...)
		switch {
		case c.Inline == "":
			c.Inline = ac.Inline
		case ac.Inline != "":
			c.Before = append(c.Before, ac.Inline)
		}
		c.Before = append(c.Before, ac.After...)
	}
	return c
}

// extractAttrsAndText iterates kvs and extracts "-" prefixed attributes into
// el.Attrs and "#text" into el.Content.
func extractAttrsAndText(kvs []model.KeyValue, el *xmlElement) error {
	for _, kv := range kvs {
		if strings.HasPrefix(kv.Key, "-") {
			attrName := kv.Key[1:]
			if !isValidXMLName(attrName) {
				return fmt.Errorf("invalid XML attribute name %q from map key %q", attrName, kv.Key)
			}
			attr := xmlAttr{
				Name: attrName,
			}
			var err error
			attr.Value, err = valueToString(kv.Value)
			if err != nil {
				return fmt.Errorf("failed to convert attribute %q to string: %w", attr.Name, err)
			}
			el.Attrs = append(el.Attrs, attr)
			continue
		}

		if kv.Key == "#text" {
			var err error
			el.Content, err = valueToString(kv.Value)
			if err != nil {
				return fmt.Errorf("failed to convert content to string: %w", err)
			}
			el.textComments = kv.Value.Comments()
			continue
		}
	}
	return nil
}

// buildChildrenOrdered reconstructs child elements using counter-based ordering
// from the childOrder metadata slice.
func (j *xmlWriter) buildChildrenOrdered(kvs []model.KeyValue, el *xmlElement, childOrder []string) error {
	// Build local map for fast lookups without GetMapKey overhead.
	childValues := make(map[string]*model.Value, len(kvs))
	for _, kv := range kvs {
		if !strings.HasPrefix(kv.Key, "-") && kv.Key != "#text" {
			childValues[kv.Key] = kv.Value
		}
	}

	counters := make(map[string]int, len(childValues))
	seen := make(map[string]bool, len(childValues))

	for _, name := range childOrder {
		seen[name] = true
		childVal, exists := childValues[name]
		if !exists {
			// Key not in map (stale metadata after delete), skip.
			counters[name]++
			continue
		}

		index := counters[name]
		counters[name]++

		if childVal.Type() == model.TypeSlice {
			// SliceLen error is impossible after TypeSlice type check above.
			sliceLen, _ := childVal.SliceLen()
			if index >= sliceLen {
				// Counter overflow (more metadata entries than actual values), skip.
				continue
			}
			item, sliceErr := childVal.GetSliceIndex(index)
			if sliceErr != nil {
				// Should not happen after bounds check; skip gracefully if model is inconsistent.
				continue
			}
			childEl, childErr := j.toElement(name, item, false)
			if childErr != nil {
				return fmt.Errorf("failed to convert child element %q to element: %w", name, childErr)
			}
			el.appendChild(childEl)
		} else {
			if index >= 1 {
				// Scalar value, can only be emitted once.
				continue
			}
			childEl, childErr := j.toElement(name, childVal, false)
			if childErr != nil {
				return fmt.Errorf("failed to convert child element %q to element: %w", name, childErr)
			}
			el.appendChild(childEl)
		}
	}

	// Append any map keys not in the ordering (new keys from mutations).
	for _, kv := range kvs {
		if strings.HasPrefix(kv.Key, "-") || kv.Key == "#text" || seen[kv.Key] {
			continue
		}
		childEl, childErr := j.toElement(kv.Key, kv.Value, false)
		if childErr != nil {
			return fmt.Errorf("failed to convert child element %q to element: %w", kv.Key, childErr)
		}
		el.appendChild(childEl)
	}

	return nil
}

// buildChildrenUnordered iterates map keys in insertion order, skipping
// attributes and #text (backward-compatible fallback).
func (j *xmlWriter) buildChildrenUnordered(kvs []model.KeyValue, el *xmlElement) error {
	for _, kv := range kvs {
		if strings.HasPrefix(kv.Key, "-") || kv.Key == "#text" {
			continue
		}
		childEl, childErr := j.toElement(kv.Key, kv.Value, false)
		if childErr != nil {
			return fmt.Errorf("failed to convert child element %q to element: %w", kv.Key, childErr)
		}
		el.appendChild(childEl)
	}
	return nil
}

func valueToString(v *model.Value) (string, error) {
	if v.IsNull() {
		return "", nil
	}

	switch v.Type() {
	case model.TypeString:
		stringValue, err := v.StringValue()
		if err != nil {
			return "", err
		}
		return stringValue, nil
	case model.TypeInt:
		i, err := v.IntValue()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", i), nil
	case model.TypeFloat:
		i, err := v.FloatValue()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%g", i), nil
	case model.TypeBool:
		i, err := v.BoolValue()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%t", i), nil
	default:
		return "", fmt.Errorf("xml writer cannot format type %s to string", v.Type())
	}
}

// indentString returns the indentation for a given depth level.
func indentString(depth int) string {
	return strings.Repeat("  ", depth)
}

func (e *xmlElement) MarshalXML(enc *xml.Encoder, start xml.StartElement) error {
	// Write processing instructions before the element (document-level)
	if len(e.ProcessingInstructions) > 0 {
		for i, pi := range e.ProcessingInstructions {
			// The XML declaration can only start a document. Anywhere else it
			// can't be written, so it is left out.
			if pi.Target == "xml" && (!e.first || i > 0) {
				continue
			}
			if err := enc.EncodeToken(xml.ProcInst{
				Target: pi.Target,
				Inst:   []byte(pi.Value),
			}); err != nil {
				return err
			}
			if !e.compact {
				if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
					return err
				}
			}
		}
	}
	if len(e.docComments.Before) > 0 {
		for _, line := range e.docComments.Before {
			if err := encodeComment(enc, line, 0, e.compact); err != nil {
				return err
			}
			if !e.compact {
				if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
					return err
				}
			}
		}
		// A blank line separates the document's comments from the element's.
		if !e.compact {
			if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
				return err
			}
		}
	}
	if err := e.writeComments(enc, e.Comments.Before, e.first); err != nil {
		return err
	}
	start.Name = xml.Name{Local: e.Name}

	if len(e.Attrs) > 0 {
		for _, attr := range e.Attrs {
			start.Attr = append(start.Attr, xml.Attr{
				Name:  xml.Name{Local: attr.Name},
				Value: attr.Value,
			})
		}
	}

	if err := enc.EncodeToken(start); err != nil {
		return err
	}

	// The inline comment of an element with children follows its start tag.
	if len(e.Children) > 0 {
		if err := e.writeInlineComment(enc); err != nil {
			return err
		}
	}

	// Comments inside the element go on lines of their own, unless the
	// element's text is on the same line as its tags, where white space
	// around the comments would change the text.
	ownLines := !e.compact && (e.Content == "" || strings.HasPrefix(e.Content, "\n"))
	// afterText is true while the last thing written is the element's text,
	// which a comment must follow directly to leave the text as it is.
	afterText := false
	endsWithComment := false
	writeInner := func(lines ...string) error {
		for _, line := range lines {
			if !e.compact && !afterText && (ownLines || len(e.Children) > 0) {
				if err := enc.EncodeToken(xml.CharData("\n" + indentString(e.depth+1))); err != nil {
					return err
				}
			}
			if err := encodeComment(enc, line, e.depth+1, e.compact); err != nil {
				return err
			}
			afterText = false
			endsWithComment = true
		}
		return nil
	}

	// Comments around the text are written on its line, where an empty one
	// would be dropped when read back, so it is left out here.
	textComments := e.textComments
	textComments.Before = slices.DeleteFunc(slices.Clone(textComments.Before), isBlank)
	textComments.After = slices.DeleteFunc(slices.Clone(textComments.After), isBlank)

	if err := writeInner(textComments.Before...); err != nil {
		return err
	}

	// TODO : Handle CDATA sections on write.

	if len(e.Content) > 0 {
		if err := enc.EncodeToken(xml.CharData(e.Content)); err != nil {
			return err
		}
		afterText = true
		endsWithComment = false
	}

	if textComments.Inline != "" {
		if err := writeInner(textComments.Inline); err != nil {
			return err
		}
	}
	if err := writeInner(textComments.After...); err != nil {
		return err
	}

	childDepth := e.depth + 1
	for i, child := range e.Children {
		// Set child depth and compact flag for recursive calls
		child.depth = childDepth
		child.compact = e.compact
		if err := enc.Encode(child); err != nil {
			return err
		}
		// A blank line after comments that follow an element keeps them with
		// it, rather than with the next element.
		if !e.compact && len(child.Comments.After) > child.innerComments && i < len(e.Children)-1 {
			if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
				return err
			}
		}
		afterText = false
	}

	// Comments read from inside the element go back inside it.
	inner, after := e.Comments.After[:e.innerComments], e.Comments.After[e.innerComments:]
	if err := writeInner(inner...); err != nil {
		return err
	}
	// The encoder only starts a new line before the end tag of an element
	// with children.
	if endsWithComment && ownLines && len(e.Children) == 0 {
		if err := enc.EncodeToken(xml.CharData("\n" + indentString(e.depth))); err != nil {
			return err
		}
	}

	if err := enc.EncodeToken(start.End()); err != nil {
		return err
	}

	if len(e.Children) == 0 {
		if err := e.writeInlineComment(enc); err != nil {
			return err
		}
	}
	return e.writeComments(enc, after, false)
}

// writeComments writes comments on lines of their own, at the element's
// indentation. The encoder starts a new line before each element other than
// the first, so comments before the first element end with a new line
// instead of starting with one.
func (e *xmlElement) writeComments(enc *xml.Encoder, lines []string, beforeFirst bool) error {
	for _, line := range lines {
		if !e.compact && !beforeFirst {
			if err := enc.EncodeToken(xml.CharData("\n" + indentString(e.depth))); err != nil {
				return err
			}
		}
		if err := encodeComment(enc, line, e.depth, e.compact); err != nil {
			return err
		}
		if !e.compact && beforeFirst {
			if err := enc.EncodeToken(xml.CharData("\n")); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *xmlElement) writeInlineComment(enc *xml.Encoder) error {
	if e.Comments.Inline == "" {
		return nil
	}
	if !e.compact {
		if err := enc.EncodeToken(xml.CharData(" ")); err != nil {
			return err
		}
	}
	return encodeComment(enc, e.Comments.Inline, e.depth, e.compact)
}

// encodeComment writes a comment holding text, for an element at the given
// depth. A comment holding line breaks is written over several lines, with
// its markers on lines of their own and each line at the element's
// indentation.
func encodeComment(enc *xml.Encoder, text string, depth int, compact bool) error {
	// XML documents can't hold control characters other than white space,
	// or U+FFFE and U+FFFF, anywhere.
	text = parsing.EscapeCommentCharacters(text, func(r rune) bool {
		return r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000
	})
	comment := xmlComment(text)
	if strings.ContainsAny(text, "\r\n") {
		indent := ""
		if !compact {
			indent = indentString(depth)
		}
		var buf strings.Builder
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		for _, line := range strings.Split(text, "\n") {
			buf.WriteString("\n")
			if line != "" {
				buf.WriteString(indent + line)
			}
		}
		buf.WriteString("\n" + indent)
		comment = xml.Comment(escapeComment(buf.String()))
	}
	if err := enc.EncodeToken(comment); err != nil {
		return fmt.Errorf("failed to encode comment: %w", err)
	}
	return nil
}

// xmlComment returns a comment holding text, with a space inside its markers.
func xmlComment(text string) xml.Comment {
	if text == "" {
		return xml.Comment("")
	}
	return xml.Comment(" " + escapeComment(text) + " ")
}

// escapeComment returns text that can be written in a comment. XML comments
// can't contain "--", so a space is put between any two dashes.
func escapeComment(text string) string {
	for strings.Contains(text, "--") {
		text = strings.ReplaceAll(text, "--", "- -")
	}
	return text
}

func isBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}
