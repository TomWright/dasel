package hcl

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"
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
// The document is built as tokens, with comments, and formatted by hclwrite.
// Building tokens rather than text keeps names as they are, as hclwrite
// writes them, even when they aren't valid identifiers.
func (j *hclWriter) Write(value *model.Value) ([]byte, error) {
	w := &hclOutput{writer: j, comments: !j.options.Compact && !j.options.StripComments}
	// The document has no line of its own for an inline comment.
	doc := parsing.InlineCommentBefore(value.DocumentComments())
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
	f := hclwrite.NewEmptyFile()
	f.Body().AppendUnstructuredTokens(w.tokens)
	return f.Bytes(), nil
}

// hclOutput writes an HCL document as tokens.
type hclOutput struct {
	writer   *hclWriter
	tokens   hclwrite.Tokens
	comments bool
	// pendingBlank is true when a blank line must come before the next line.
	pendingBlank bool
}

func newToken(t hclsyntax.TokenType, s string) *hclwrite.Token {
	return &hclwrite.Token{Type: t, Bytes: []byte(s)}
}

// nameToken returns an attribute or block name, written as it is.
func nameToken(name string) *hclwrite.Token {
	return newToken(hclsyntax.TokenIdent, name)
}

func newlineToken() *hclwrite.Token {
	return newToken(hclsyntax.TokenNewline, "\n")
}

// commentToken returns a # comment. Like the comments read by hclsyntax, it
// includes the line break that ends it.
func commentToken(text string) *hclwrite.Token {
	return newToken(hclsyntax.TokenComment, parsing.CommentLine("#", text)+"\n")
}

// lineEnd returns the token that ends a line: its inline comment if it has
// one, otherwise a line break.
func lineEnd(inline string) *hclwrite.Token {
	if inline == "" {
		return newlineToken()
	}
	return commentToken(parsing.InlineCommentText(inline))
}

func isLineEnd(t *hclwrite.Token) bool {
	return t.Type == hclsyntax.TokenNewline || (t.Type == hclsyntax.TokenComment && bytes.HasSuffix(t.Bytes, []byte("\n")))
}

func appendCommentLines(dst hclwrite.Tokens, lines []string) hclwrite.Tokens {
	for _, l := range parsing.CommentLines(lines) {
		dst = append(dst, commentToken(l))
	}
	return dst
}

// startLine writes a blank line if one is pending and the last line written
// isn't already blank.
func (w *hclOutput) startLine() {
	n := len(w.tokens)
	blank := n > 1 && w.tokens[n-1].Type == hclsyntax.TokenNewline && isLineEnd(w.tokens[n-2])
	if w.pendingBlank && n > 0 && !blank {
		w.tokens = append(w.tokens, newlineToken())
	}
	w.pendingBlank = false
}

// line writes a line of tokens, ending with an inline comment if there is one.
func (w *hclOutput) line(inline string, tokens ...*hclwrite.Token) {
	w.startLine()
	w.tokens = append(w.tokens, tokens...)
	w.tokens = append(w.tokens, lineEnd(inline))
}

func (w *hclOutput) commentLines(lines []string) {
	for _, l := range parsing.CommentLines(lines) {
		w.startLine()
		w.tokens = append(w.tokens, commentToken(l))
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
					before := slices.Clone(sc.Before)
					switch {
					case c.Inline == "":
						c.Inline = sc.Inline
					case sc.Inline != "":
						// The first block has an inline comment of its own,
						// so the list's goes on the line before it.
						before = append(before, sc.Inline)
					}
					c.Before = append(before, c.Before...)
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
		w.line(b.comments.Inline, nameToken(b.name), newToken(hclsyntax.TokenOBrace, "{"))
		if err := w.body(b.value); err != nil {
			return fmt.Errorf("failed to encode %q to hcl block: %w", b.name, err)
		}
		w.pendingBlank = false
		w.line("", newToken(hclsyntax.TokenCBrace, "}"))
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
	w.startLine()
	w.tokens = append(w.tokens, nameToken(name), newToken(hclsyntax.TokenEqual, "="))
	w.tokens = appendLine(w.tokens, val, nil, c.Inline)
	w.after(c.After)
	return nil
}

// appendLine appends the tokens of a value, followed by suffix if it isn't
// nil, and ends the line with the value's inline comment.
// The inline comment of a list or object written with its opening bracket on
// a line of its own goes after that bracket. Any other value's goes at the
// end of its last line. Both are read back as the value's inline comment.
func appendLine(dst hclwrite.Tokens, val hclwrite.Tokens, suffix *hclwrite.Token, inline string) hclwrite.Tokens {
	opensLine := len(val) > 1 &&
		(val[0].Type == hclsyntax.TokenOBrack || val[0].Type == hclsyntax.TokenOBrace) &&
		val[1].Type == hclsyntax.TokenNewline
	if inline != "" && opensLine {
		dst = append(dst, val[0], lineEnd(inline))
		dst = append(dst, val[2:]...)
		inline = ""
	} else {
		dst = append(dst, val...)
	}
	if suffix != nil {
		dst = append(dst, suffix)
	}
	return append(dst, lineEnd(inline))
}

// appendEntry appends a list item or object attribute on lines of its own,
// along with its comments. name is empty for a list item.
func appendEntry(dst hclwrite.Tokens, name hclwrite.Tokens, val hclwrite.Tokens, suffix *hclwrite.Token, c model.Comments, last bool) hclwrite.Tokens {
	dst = appendCommentLines(dst, c.Before)
	dst = append(dst, name...)
	dst = appendLine(dst, val, suffix, c.Inline)
	if len(c.After) > 0 {
		dst = appendCommentLines(dst, c.After)
		if !last {
			// A blank line keeps them after this entry rather than before the next.
			dst = append(dst, newlineToken())
		}
	}
	return dst
}

// expression returns the tokens of a value written after "name = ".
// Lists and objects holding values with comments are written with one value
// per line so the comments can be kept. Any other value is written as
// hclwrite writes it.
func (w *hclOutput) expression(v *model.Value) (hclwrite.Tokens, error) {
	if w.comments && hasInnerComments(v) {
		switch v.Type() {
		case model.TypeSlice:
			return w.listExpression(v)
		case model.TypeMap:
			return w.objectExpression(v)
		}
	}
	ctyVal, err := w.writer.valueToCty(v)
	if err != nil {
		return nil, err
	}
	return hclwrite.TokensForValue(ctyVal), nil
}

func (w *hclOutput) listExpression(v *model.Value) (hclwrite.Tokens, error) {
	l, err := v.SliceLen()
	if err != nil {
		return nil, err
	}
	res := hclwrite.Tokens{newToken(hclsyntax.TokenOBrack, "["), newlineToken()}
	if err := v.RangeSlice(func(i int, item *model.Value) error {
		val, err := w.expression(item)
		if err != nil {
			return err
		}
		res = appendEntry(res, nil, val, newToken(hclsyntax.TokenComma, ","), item.Comments(), i == l-1)
		return nil
	}); err != nil {
		return nil, err
	}
	return append(res, newToken(hclsyntax.TokenCBrack, "]")), nil
}

func (w *hclOutput) objectExpression(v *model.Value) (hclwrite.Tokens, error) {
	kvs, err := v.MapKeyValues()
	if err != nil {
		return nil, err
	}
	// The keys are sorted, as they are in objects written by hclwrite.
	slices.SortFunc(kvs, func(a, b model.KeyValue) int {
		return strings.Compare(a.Key, b.Key)
	})
	res := hclwrite.Tokens{newToken(hclsyntax.TokenOBrace, "{"), newlineToken()}
	for i, kv := range kvs {
		val, err := w.expression(kv.Value)
		if err != nil {
			return nil, err
		}
		name := append(objectKeyTokens(kv.Key), newToken(hclsyntax.TokenEqual, "="))
		res = appendEntry(res, name, val, nil, kv.Value.Comments(), i == len(kvs)-1)
	}
	return append(res, newToken(hclsyntax.TokenCBrace, "}")), nil
}

// objectKeyTokens returns the tokens of an object key as hclwrite writes them: a
// name if the key is a valid identifier, otherwise a string.
func objectKeyTokens(key string) hclwrite.Tokens {
	if hclsyntax.ValidIdentifier(key) {
		return hclwrite.Tokens{nameToken(key)}
	}
	return hclwrite.TokensForValue(cty.StringVal(key))
}

// errHasComments stops hasInnerComments looking once comments are found.
var errHasComments = errors.New("has comments")

// hasInnerComments returns true if any value within v has comments.
func hasInnerComments(v *model.Value) bool {
	check := func(item *model.Value) error {
		if !item.Comments().IsEmpty() || hasInnerComments(item) {
			return errHasComments
		}
		return nil
	}
	switch v.Type() {
	case model.TypeSlice:
		return errors.Is(v.RangeSlice(func(_ int, item *model.Value) error {
			return check(item)
		}), errHasComments)
	case model.TypeMap:
		return errors.Is(v.RangeMap(func(_ string, item *model.Value) error {
			return check(item)
		}), errHasComments)
	}
	return false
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
