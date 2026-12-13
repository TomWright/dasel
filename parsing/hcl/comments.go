package hcl

import (
	"bytes"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/zclconf/go-cty/cty"
)

// readComments returns the comments in an HCL document.
// hclsyntax leaves comments out of its syntax tree, so they are read from the
// document's tokens.
func readComments(data []byte) []parsing.SourceComment {
	tokens, _ := hclsyntax.LexConfig(data, "input", hcl.InitialPos)
	res := make([]parsing.SourceComment, 0)
	lastCodeLine := 0
	for _, t := range tokens {
		switch t.Type {
		case hclsyntax.TokenComment:
			c := parsing.SourceComment{
				Lines:  commentLines(string(t.Bytes)),
				Pos:    pos(t.Range.Start),
				Inline: lastCodeLine == t.Range.Start.Line,
			}
			// A /* */ comment can end lines after its last line of text, as
			// when its markers are on lines of their own. A line comment's
			// token ends after its line break, on the next line.
			if bytes.HasPrefix(t.Bytes, []byte("/*")) {
				c.EndLine = t.Range.End.Line
			}
			res = append(res, c)
		case hclsyntax.TokenNewline, hclsyntax.TokenEOF:
		default:
			lastCodeLine = t.Range.End.Line
		}
	}
	return res
}

func pos(p hcl.Pos) parsing.SourcePos {
	return parsing.SourcePos{Line: p.Line, Col: p.Column}
}

// commentLines returns the lines of a #, // or /* */ comment without the markers.
func commentLines(comment string) []string {
	comment = strings.TrimRight(comment, "\r\n")
	switch {
	case strings.HasPrefix(comment, "#"):
		return []string{parsing.StripCommentMarker(comment, "#")}
	case strings.HasPrefix(comment, "//"):
		return []string{parsing.StripCommentMarker(comment, "//")}
	}
	return parsing.BlockCommentLines(comment)
}

// exprEntry returns the entry for a value read from an expression, such as an attribute or list item.
func exprEntry(val *model.Value, rng hcl.Range, expr hclsyntax.Expression) parsing.SourceEntry {
	e := parsing.SourceEntry{
		Value:      val,
		Start:      pos(rng.Start),
		End:        pos(rng.End),
		InlineLine: rng.End.Line,
		InnerStart: pos(expr.Range().Start),
		InnerEnd:   pos(expr.Range().End),
	}
	switch expr := expr.(type) {
	case *hclsyntax.TupleConsExpr:
		if !val.IsSlice() {
			break
		}
		// A comment after the opening bracket is the list's inline comment,
		// if the bracket ends its line. Otherwise it is the comment at the
		// end of the list's last line, which is where it is written.
		if len(expr.Exprs) == 0 || expr.Exprs[0].Range().Start.Line > expr.OpenRange.Start.Line {
			e.InlineLine = expr.OpenRange.Start.Line
		}
		items := make([]parsing.SourceEntry, 0, len(expr.Exprs))
		for i, itemExpr := range expr.Exprs {
			item, err := val.GetSliceIndex(i)
			if err != nil {
				break
			}
			items = append(items, exprEntry(item, itemExpr.Range(), itemExpr))
		}
		e.Children = func(comments []parsing.SourceComment) {
			parsing.AttachSourceComments(items, comments, val, nil, expr.OpenRange.Start.Line)
		}
	case *hclsyntax.ObjectConsExpr:
		if !val.IsMap() {
			break
		}
		if len(expr.Items) == 0 || expr.Items[0].KeyExpr.Range().Start.Line > expr.OpenRange.Start.Line {
			e.InlineLine = expr.OpenRange.Start.Line
		}
		items := make([]parsing.SourceEntry, 0, len(expr.Items))
		for _, item := range expr.Items {
			key, ok := objectKey(item.KeyExpr)
			if !ok {
				continue
			}
			itemVal, err := val.GetMapKey(key)
			if err != nil {
				continue
			}
			items = append(items, exprEntry(itemVal, hcl.RangeBetween(item.KeyExpr.Range(), item.ValueExpr.Range()), item.ValueExpr))
		}
		e.Children = func(comments []parsing.SourceComment) {
			parsing.AttachSourceComments(items, comments, val, nil, expr.OpenRange.Start.Line)
		}
	}
	return e
}

// objectKey returns the key of an object item, if it is a name or a literal.
func objectKey(expr hclsyntax.Expression) (string, bool) {
	if k := hcl.ExprAsKeyword(expr); k != "" {
		return k, true
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() || !v.IsKnown() || v.IsNull() || !v.Type().Equals(cty.String) {
		return "", false
	}
	return v.AsString(), true
}
