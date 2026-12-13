package ini

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"gopkg.in/ini.v1"
)

var _ parsing.Writer = (*iniWriter)(nil)

func newINIWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	return &iniWriter{
		options: options,
	}, nil
}

type iniWriter struct {
	options parsing.WriterOptions
}

// Write writes a value to a byte slice.
// The layout follows go-ini's writer: key/values aligned within each section,
// and a blank line between sections. It is written here rather than by go-ini
// so that comments can be written in every position.
func (j *iniWriter) Write(value *model.Value) ([]byte, error) {
	if !value.IsMap() {
		return nil, fmt.Errorf("ini can only represent map values")
	}

	collected := &iniSections{byName: map[string]*iniSection{}}
	if err := collected.collect(ini.DefaultSection, value); err != nil {
		return nil, err
	}
	sections := collected.list

	w := &iniOutput{comments: !j.options.Compact && !j.options.StripComments}
	doc := value.DocumentComments()
	// def holds the comments written with the default section: the inline
	// comment on its header and the comments after its keys.
	var def model.Comments
	if w.comments {
		doc, def = defaultSectionComments(value, doc, len(sections[0].keys) > 0)
	} else {
		doc = model.Comments{}
	}
	if len(doc.Before) > 0 {
		w.commentLines(doc.Before)
		w.pendingBlank = true
	}
	for i, sec := range sections {
		if err := w.section(sec, i == 0, def); err != nil {
			return nil, err
		}
	}
	if len(doc.After) > 0 {
		w.pendingBlank = true
		w.commentLines(doc.After)
	}

	return w.buf.Bytes(), nil
}

// defaultSectionComments returns the comments of the document whose value is
// v, given its own comments doc, along with those to write with its default
// section. The comments around a map under a DEFAULT key, such as one read
// from another format, are the default section's, which in INI are the
// document's. Those after it are written after the default section's keys,
// if hasKeys, or else with the comments at the start of the document.
func defaultSectionComments(v *model.Value, doc model.Comments, hasKeys bool) (model.Comments, model.Comments) {
	def := model.Comments{Inline: doc.Inline}
	doc.Inline = ""
	m, err := v.GetMapKey(ini.DefaultSection)
	if err != nil || !m.IsMap() {
		return doc, def
	}
	c := m.Comments()
	if c.IsEmpty() {
		return doc, def
	}
	doc.Before = append(slices.Clone(doc.Before), c.Before...)
	switch {
	case def.Inline == "":
		def.Inline = c.Inline
	case c.Inline != "":
		doc.Before = append(doc.Before, c.Inline)
	}
	if hasKeys {
		def.After = c.After
	} else {
		doc.Before = append(doc.Before, c.After...)
	}
	return doc, def
}

// iniSection is a section to write, with its keys in order.
type iniSection struct {
	name  string
	value *model.Value
	keys  []model.KeyValue
	// index holds the position of each key in keys.
	index map[string]int
}

// iniSections holds the sections to write, in the order go-ini writes them.
type iniSections struct {
	list   []*iniSection
	byName map[string]*iniSection
}

// section returns the section with the given name, adding it if there is none.
// As in go-ini, maps that give the same section name, such as a.b and "a b",
// are written as one section.
func (s *iniSections) section(name string, value *model.Value) (*iniSection, error) {
	if name == "" {
		return nil, fmt.Errorf("failed to create section %s: %w", name, errors.New("empty section name"))
	}
	if sec, ok := s.byName[name]; ok {
		// The section keeps the comments of the first of them that has any.
		if sec.value.Comments().IsEmpty() {
			sec.value = value
		}
		return sec, nil
	}
	sec := &iniSection{name: name, value: value, index: map[string]int{}}
	s.list = append(s.list, sec)
	s.byName[name] = sec
	return sec, nil
}

// collect gathers the sections to write in the order go-ini writes them:
// each section before the sections nested within it.
func (s *iniSections) collect(path string, value *model.Value) error {
	sec, err := s.section(path, value)
	if err != nil {
		return err
	}

	nextSectionName := func(x string) string {
		path := strings.TrimSpace(strings.TrimPrefix(path, ini.DefaultSection))
		return strings.TrimSpace(path + " " + x)
	}

	switch value.Type() {
	case model.TypeMap:
		if err := value.RangeMap(func(key string, value *model.Value) error {
			switch {
			case value.IsScalar():
				if key == "" {
					return fmt.Errorf("failed to create key %s: %w", key, errors.New("error creating new key: empty key name"))
				}
				// A key set again keeps its place, with the new value.
				if i, ok := sec.index[key]; ok {
					sec.keys[i].Value = value
					return nil
				}
				sec.index[key] = len(sec.keys)
				sec.keys = append(sec.keys, model.KeyValue{Key: key, Value: value})
				return nil

			case value.IsSlice():
				return fmt.Errorf("ini writer cannot represent slice values directly; consider using nested sections")

			case value.IsMap():
				return s.collect(nextSectionName(key), value)

			default:
				return fmt.Errorf("ini writer cannot represent value of type %s", value.Type())
			}
		}); err != nil {
			return err
		}
	default:
		return fmt.Errorf("ini sections can only represent map values")
	}
	return nil
}

// iniOutput writes an INI document.
type iniOutput struct {
	buf      bytes.Buffer
	comments bool
	// pendingBlank is true when a blank line must come before the next line.
	pendingBlank bool
}

func (w *iniOutput) line(s string) {
	if w.pendingBlank && w.buf.Len() > 0 && !bytes.HasSuffix(w.buf.Bytes(), []byte(ini.LineBreak+ini.LineBreak)) {
		w.buf.WriteString(ini.LineBreak)
	}
	w.pendingBlank = false
	w.buf.WriteString(s + ini.LineBreak)
}

func (w *iniOutput) commentLines(lines []string) {
	for _, l := range parsing.CommentLines(lines) {
		w.line(parsing.CommentLine(";", l))
	}
}

func (w *iniOutput) entryComments(v *model.Value) model.Comments {
	if !w.comments {
		return model.Comments{}
	}
	return v.Comments()
}

func withInlineComment(s string, comment string) string {
	if comment == "" {
		return s
	}
	return s + " " + parsing.CommentLine(";", parsing.InlineCommentText(comment))
}

// section writes a section. The default section is written first, with no
// header unless def.Inline, the inline comment of the document, which is the
// comment on its header, must be written. def.After is written after its keys.
func (w *iniOutput) section(sec *iniSection, first bool, def model.Comments) error {
	var c model.Comments
	if sec.name == ini.DefaultSection && first {
		// The comments before the default section are the document's,
		// which are written separately.
		c.After = def.After
		if def.Inline != "" && !strings.Contains(def.Inline, "]") {
			w.line(withInlineComment("["+sec.name+"]", def.Inline))
		} else if def.Inline != "" {
			w.commentLines([]string{def.Inline})
		}
		if len(sec.keys) == 0 {
			return nil
		}
	} else {
		c = w.entryComments(sec.value)
		if w.buf.Len() > 0 && ini.PrettySection {
			w.pendingBlank = true
		}
		// go-ini reads a section name up to the last ] on its line.
		if strings.Contains(c.Inline, "]") {
			c = parsing.InlineCommentBefore(c)
		}
		w.commentLines(c.Before)
		w.line(withInlineComment("["+sec.name+"]", c.Inline))
	}

	names := make([]string, len(sec.keys))
	alignLength := 0
	for i, kv := range sec.keys {
		names[i] = iniKeyName(kv.Key)
		if len(names[i]) > alignLength {
			alignLength = len(names[i])
		}
	}

	for i, kv := range sec.keys {
		kc := w.entryComments(kv.Value)
		strVal, err := valueToString(kv.Value)
		if err != nil {
			return fmt.Errorf("failed to convert value to string: %w", err)
		}
		name := names[i]
		if ini.PrettyFormat {
			name += strings.Repeat(" ", alignLength-len(name))
		}
		quoted := iniQuoteValue(strVal)
		if kc.Inline != "" && !inlineCommentFits(quoted, kc.Inline) {
			kc = parsing.InlineCommentBefore(kc)
		}
		w.commentLines(kc.Before)
		w.line(withInlineComment(name+" = "+quoted, kc.Inline))
		if len(kc.After) > 0 {
			w.commentLines(kc.After)
			w.pendingBlank = true
		}
	}

	if len(c.After) > 0 {
		// They follow any comments after the last key with no blank line
		// between, which would make them come before the next section.
		w.pendingBlank = false
		w.commentLines(c.After)
		w.pendingBlank = true
	}
	return nil
}

// inlineCommentFits returns true if the inline comment can be written after
// the quoted value without changing the value read back, and is itself read
// back. It can't when it holds the quote that ends the value, as go-ini reads
// a value in backticks or triple quotes up to the last quote on its line, or
// when it ends with a backslash, which continues a value on the next line.
func inlineCommentFits(quoted string, comment string) bool {
	// go-ini only looks for quotes at the start of a value, and for a
	// backslash at the end of the line, so any other comment fits without
	// reading the line back.
	if quoted != "" && !strings.ContainsAny(quoted[:1], "`\"'") && !strings.Contains(comment, `\`) {
		return true
	}
	plain, _, err := readSingleValue("k = " + quoted)
	if err != nil {
		return false
	}
	value, readComment, err := readSingleValue(withInlineComment("k = "+quoted, comment))
	if err != nil {
		return false
	}
	want := parsing.StripCommentMarker(withInlineComment("", comment), ";")
	return value == plain && readComment == want
}

// readSingleValue reads a document holding a single key named k, and
// returns its value and inline comment.
func readSingleValue(doc string) (string, string, error) {
	root, err := (&iniReader{}).Read([]byte(doc))
	if err != nil {
		return "", "", err
	}
	k, err := root.GetMapKey("k")
	if err != nil {
		return "", "", err
	}
	value, err := k.StringValue()
	if err != nil {
		return "", "", err
	}
	return value, k.Comments().Inline, nil
}

// iniKeyName quotes a key name the way go-ini does.
func iniKeyName(name string) string {
	switch {
	case strings.Contains(name, `"`) || strings.ContainsAny(name, "=:"):
		return "`" + name + "`"
	case strings.Contains(name, "`"):
		return `"""` + name + `"""`
	default:
		return name
	}
}

// iniQuoteValue quotes a value the way go-ini does, when it contains
// characters that would otherwise change how it is read.
func iniQuoteValue(val string) string {
	switch {
	case strings.ContainsAny(val, "\n`"):
		return `"""` + val + `"""`
	case strings.ContainsAny(val, "#;"):
		return "`" + val + "`"
	case hasSurroundedQuote(val, '"') || hasSurroundedQuote(val, '\'') || strings.HasPrefix(val, `"""`):
		// The reader would remove the quotes, or read a value in triple quotes.
		return "`" + val + "`"
	case len(strings.TrimSpace(val)) != len(val):
		// The reader can't remove the quotes around a value with a quote in it.
		if strings.Contains(val, `"`) {
			return "`" + val + "`"
		}
		return `"` + val + `"`
	case strings.HasSuffix(val, `\`):
		// The reader would read the value as going on to the next line, and
		// drop the backslash, but not from a quoted value.
		if strings.Contains(val, `"`) {
			return "`" + val + "`"
		}
		return `"` + val + `"`
	default:
		return val
	}
}

// hasSurroundedQuote returns true if the value starts and ends with the
// quote, and has no other quote of that kind, as go-ini checks.
func hasSurroundedQuote(in string, quote byte) bool {
	return len(in) >= 2 && in[0] == quote && in[len(in)-1] == quote &&
		strings.IndexByte(in[1:], quote) == len(in)-2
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
		return "", fmt.Errorf("csv writer cannot format type %s to string", v.Type())
	}
}
