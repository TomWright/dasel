package ini

import (
	"bytes"
	"fmt"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"gopkg.in/ini.v1"
	"strings"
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

	sections := make([]*iniSection, 0)
	if err := j.collect(&sections, ini.DefaultSection, value); err != nil {
		return nil, err
	}

	w := &iniOutput{comments: !j.options.Compact}
	doc := value.DocumentComments()
	if !w.comments {
		doc = model.Comments{}
	}
	if len(doc.Before) > 0 {
		w.commentLines(doc.Before)
		w.pendingBlank = true
	}
	for i, sec := range sections {
		if err := w.section(sec, i == 0); err != nil {
			return nil, err
		}
	}
	if len(doc.After) > 0 {
		w.pendingBlank = true
		w.commentLines(doc.After)
	}

	return w.buf.Bytes(), nil
}

// iniSection is a section to write, with its keys in order.
type iniSection struct {
	name  string
	value *model.Value
	keys  []model.KeyValue
}

// collect gathers the sections to write in the order go-ini writes them:
// each section before the sections nested within it.
func (j *iniWriter) collect(sections *[]*iniSection, path string, value *model.Value) error {
	sec := &iniSection{name: path, value: value}
	*sections = append(*sections, sec)

	nextSectionName := func(x string) string {
		path := strings.TrimSpace(strings.TrimPrefix(path, ini.DefaultSection))
		return strings.TrimSpace(path + " " + x)
	}

	switch value.Type() {
	case model.TypeMap:
		if err := value.RangeMap(func(s string, value *model.Value) error {
			switch {
			case value.IsScalar():
				sec.keys = append(sec.keys, model.KeyValue{Key: s, Value: value})
				return nil

			case value.IsSlice():
				return fmt.Errorf("ini writer cannot represent slice values directly; consider using nested sections")

			case value.IsMap():
				if err := j.collect(sections, nextSectionName(s), value); err != nil {
					return err
				}
				return nil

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

func (w *iniOutput) section(sec *iniSection, first bool) error {
	var c model.Comments
	if sec.name == ini.DefaultSection && first {
		// The default section has no header unless it is empty and
		// the document comments are written separately.
		if len(sec.keys) == 0 {
			return nil
		}
	} else {
		c = w.entryComments(sec.value)
		if w.buf.Len() > 0 && ini.PrettySection {
			w.pendingBlank = true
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
		w.commentLines(kc.Before)
		w.line(withInlineComment(name+" = "+iniQuoteValue(strVal), kc.Inline))
		if len(kc.After) > 0 {
			w.commentLines(kc.After)
			w.pendingBlank = true
		}
	}

	if len(c.After) > 0 {
		w.commentLines(c.After)
		w.pendingBlank = true
	}
	return nil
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
	case len(strings.TrimSpace(val)) != len(val):
		return `"` + val + `"`
	default:
		return val
	}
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
