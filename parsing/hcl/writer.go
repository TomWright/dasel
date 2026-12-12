package hcl

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/zclconf/go-cty/cty"
)

func newHCLWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	return &hclWriter{
		options: options,
	}, nil
}

type hclWriter struct {
	options parsing.WriterOptions
}

// Write writes a value to a byte slice.
// The document is written as text, with comments, and formatted by hclwrite.
func (j *hclWriter) Write(value *model.Value) ([]byte, error) {
	w := &hclOutput{writer: j, comments: !j.options.Compact}
	doc := value.DocumentComments()
	if !w.comments {
		doc = model.Comments{}
	}
	if len(doc.Before) > 0 {
		w.commentLines(doc.Before)
		w.pendingBlank = true
	}
	if err := w.body(value); err != nil {
		return nil, err
	}
	if len(doc.After) > 0 {
		w.pendingBlank = true
		w.commentLines(doc.After)
	}
	return hclwrite.Format(w.buf.Bytes()), nil
}

// hclOutput writes an HCL document as text.
type hclOutput struct {
	writer   *hclWriter
	buf      bytes.Buffer
	comments bool
	// pendingBlank is true when a blank line must come before the next line.
	pendingBlank bool
}

func (w *hclOutput) line(s string) {
	if w.pendingBlank && w.buf.Len() > 0 && !bytes.HasSuffix(w.buf.Bytes(), []byte("\n\n")) {
		w.buf.WriteString("\n")
	}
	w.pendingBlank = false
	w.buf.WriteString(s + "\n")
}

func (w *hclOutput) commentLines(lines []string) {
	for _, l := range parsing.CommentLines(lines) {
		w.line(parsing.CommentLine("#", l))
	}
}

func (w *hclOutput) entryComments(v *model.Value) model.Comments {
	if !w.comments {
		return model.Comments{}
	}
	return v.Comments()
}

// after writes the comments after a value, followed by a blank line so they
// are read back as coming after it rather than before the next value.
func (w *hclOutput) after(lines []string) {
	if len(lines) == 0 {
		return
	}
	w.commentLines(lines)
	w.pendingBlank = true
}

func withInlineComment(s string, comment string) string {
	if comment == "" {
		return s
	}
	return s + " " + parsing.CommentLine("#", parsing.InlineCommentText(comment))
}

// hclBlock is a block to write.
type hclBlock struct {
	name     string
	value    *model.Value
	comments model.Comments
}

// body writes the attributes of a map, followed by its blocks.
func (w *hclOutput) body(v *model.Value) error {
	if !v.IsMap() {
		return fmt.Errorf("hcl body is expected to be a map, got %s", v.Type())
	}

	kvs, err := v.MapKeyValues()
	if err != nil {
		return err
	}

	blocks := make([]hclBlock, 0)
	for _, kv := range kvs {
		switch kv.Value.Type() {
		case model.TypeMap:
			blocks = append(blocks, hclBlock{name: kv.Key, value: kv.Value, comments: w.entryComments(kv.Value)})
		case model.TypeSlice:
			allMaps := true
			if err := kv.Value.RangeSlice(func(_ int, value *model.Value) error {
				if _, err := w.writer.valueToCty(value); err != nil {
					return err
				}
				if !value.IsMap() {
					allMaps = false
				}
				return nil
			}); err != nil {
				return fmt.Errorf("failed to encode %q: %w", kv.Key, err)
			}

			if !allMaps {
				if err := w.attribute(kv.Key, kv.Value); err != nil {
					return err
				}
				continue
			}
			// The list's own comments go before its first block and after its last.
			sc := w.entryComments(kv.Value)
			l, _ := kv.Value.SliceLen()
			if err := kv.Value.RangeSlice(func(i int, value *model.Value) error {
				c := w.entryComments(value)
				if i == 0 {
					c.Before = append(slices.Clone(sc.Before), c.Before...)
					if c.Inline == "" {
						c.Inline = sc.Inline
					}
				}
				if i == l-1 {
					c.After = append(slices.Clone(c.After), sc.After...)
				}
				blocks = append(blocks, hclBlock{name: kv.Key, value: value, comments: c})
				return nil
			}); err != nil {
				return err
			}
		default:
			if err := w.attribute(kv.Key, kv.Value); err != nil {
				return err
			}
		}
	}

	for _, b := range blocks {
		w.commentLines(b.comments.Before)
		w.line(withInlineComment(b.name+" {", b.comments.Inline))
		if err := w.body(b.value); err != nil {
			return fmt.Errorf("failed to encode %q to hcl block: %w", b.name, err)
		}
		w.pendingBlank = false
		w.line("}")
		w.after(b.comments.After)
	}

	return nil
}

func (w *hclOutput) attribute(name string, v *model.Value) error {
	c := w.entryComments(v)
	val, err := w.expression(v)
	if err != nil {
		return fmt.Errorf("failed to encode attribute %q: %w", name, err)
	}
	w.commentLines(c.Before)
	// The inline comment of a value written over several lines goes at the
	// end of its first line, after the opening bracket.
	if first, rest, ok := strings.Cut(val, "\n"); ok && c.Inline != "" {
		val = withInlineComment(first, c.Inline) + "\n" + rest
		c.Inline = ""
	}
	w.line(withInlineComment(name+" = "+val, c.Inline))
	w.after(c.After)
	return nil
}

// expression returns a value as written after "name = ".
// Lists whose items have comments are written over several lines so the
// comments can be kept.
func (w *hclOutput) expression(v *model.Value) (string, error) {
	if v.IsSlice() {
		items := make([]string, 0)
		comments := make([]model.Comments, 0)
		multiline := false
		if err := v.RangeSlice(func(_ int, item *model.Value) error {
			s, err := w.expression(item)
			if err != nil {
				return err
			}
			c := w.entryComments(item)
			if !c.IsEmpty() {
				multiline = true
			}
			items = append(items, s)
			comments = append(comments, c)
			return nil
		}); err != nil {
			return "", err
		}
		if multiline {
			var b strings.Builder
			b.WriteString("[\n")
			for i, item := range items {
				for _, l := range parsing.CommentLines(comments[i].Before) {
					b.WriteString(parsing.CommentLine("#", l) + "\n")
				}
				b.WriteString(withInlineComment(item+",", comments[i].Inline) + "\n")
				for _, l := range parsing.CommentLines(comments[i].After) {
					b.WriteString(parsing.CommentLine("#", l) + "\n")
				}
			}
			b.WriteString("]")
			return b.String(), nil
		}
	}
	ctyVal, err := w.writer.valueToCty(v)
	if err != nil {
		return "", err
	}
	return string(hclwrite.TokensForValue(ctyVal).Bytes()), nil
}

func (j *hclWriter) valueToCty(v *model.Value) (cty.Value, error) {
	switch v.Type() {
	case model.TypeString:
		val, err := v.StringValue()
		if err != nil {
			return cty.Value{}, err
		}
		return cty.StringVal(val), nil
	case model.TypeBool:
		val, err := v.BoolValue()
		if err != nil {
			return cty.Value{}, err
		}
		return cty.BoolVal(val), nil
	case model.TypeInt:
		val, err := v.IntValue()
		if err != nil {
			return cty.Value{}, err
		}
		return cty.NumberIntVal(val), nil
	case model.TypeFloat:
		val, err := v.FloatValue()
		if err != nil {
			return cty.Value{}, err
		}
		// HCL has no literal for NaN or infinity. cty panics on NaN and
		// hclwrite would write infinity as +Inf/-Inf, which isn't valid HCL.
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return cty.Value{}, fmt.Errorf("hcl cannot represent %v", val)
		}
		return cty.NumberFloatVal(val), nil
	case model.TypeNull:
		return cty.NullVal(cty.NilType), nil
	case model.TypeSlice:
		var vals []cty.Value
		if err := v.RangeSlice(func(_ int, value *model.Value) error {
			ctyVal, err := j.valueToCty(value)
			if err != nil {
				return err
			}
			vals = append(vals, ctyVal)
			return nil
		}); err != nil {
			return cty.Value{}, err
		}
		return cty.TupleVal(vals), nil
	case model.TypeMap:
		mapV := map[string]cty.Value{}
		if err := v.RangeMap(func(s string, value *model.Value) error {
			ctyVal, err := j.valueToCty(value)
			if err != nil {
				return err
			}
			mapV[s] = ctyVal
			return nil
		}); err != nil {
			return cty.Value{}, err
		}
		return cty.ObjectVal(mapV), nil
	default:
		return cty.Value{}, fmt.Errorf("unhandled type when converting to cty value %q", v.Type())
	}
}
