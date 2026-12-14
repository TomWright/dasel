package toml

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/pelletier/go-toml/v2/unstable"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
)

var _ parsing.Reader = (*tomlReader)(nil)

func newTOMLReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &tomlReader{}, nil
}

const (
	tomlStringStyleKey = "toml_string_style"

	tomlStringStyleMultilineLiteral = "multiline_literal"
	tomlStringStyleMultilineBasic   = "multiline_basic"
	tomlStringStyleLiteral          = "literal"
	tomlStringStyleBasic            = "basic"

	tomlTableStyleKey      = "toml_table_style"
	tomlTableStyleStandard = "standard"
	tomlTableStyleArray    = "array"
	tomlTableStyleInline   = "inline"

	// tomlDateTimeKey marks a string read from a TOML date, time or datetime,
	// so the writer can write it back as one instead of as a quoted string.
	tomlDateTimeKey = "toml_datetime"
)

type tomlReader struct{}

// tomlParser is the parser for a single Read, along with the lines of the
// document it reads, for finding the line of each node.
type tomlParser struct {
	*unstable.Parser
	lines *parsing.LineIndex
}

// Read reads a value from a byte slice.
func (j *tomlReader) Read(data []byte) (*model.Value, error) {
	p := &tomlParser{
		Parser: &unstable.Parser{KeepComments: true},
		lines:  parsing.NewLineIndex(data),
	}
	p.Reset(data)

	root := model.NewMapValue()
	root.MarkAsDocument()
	comments := parsing.NewCommentCollector(root)

	var active *model.Value

	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Invalid:
			// ignore
			continue
		case unstable.Comment:
			start, _ := nodeLines(p, expr)
			comments.Comment(commentText(expr), start)
			continue
		case unstable.KeyValue:
			keyParts, val, err := j.parseKeyValueNode(p, expr)
			if err != nil {
				return nil, err
			}
			start, end := nodeLines(p, expr)
			comments.Value(val, start, end)
			parsing.SetInlineComment(val, inlineComment(expr))
			if active != nil {
				if err := setDottedKey(root, active, keyParts, val); err != nil {
					return nil, err
				}
			} else {
				if err := setDottedKey(root, nil, keyParts, val); err != nil {
					return nil, err
				}
			}

		case unstable.Table:
			parts, quoted, err := extractKeyFromTableNode(p, expr)
			if err != nil {
				return nil, err
			}
			m, err := ensureMapAt(root, parts)
			if err != nil {
				return nil, err
			}
			// Record table header parts and quoting info on the map so the writer
			// can reproduce the header exactly if needed.
			m.SetMetadataValue(tomlTableStyleKey, tomlTableStyleStandard)
			m.SetMetadataValue("toml_table_header_parts", parts)
			m.SetMetadataValue("toml_table_header_quoted", quoted)
			start, _ := nodeLines(p, expr)
			comments.Header(m, start)
			parsing.SetInlineComment(m, inlineComment(expr))
			active = m

		case unstable.ArrayTable:
			parts, quoted, err := extractKeyFromTableNode(p, expr)
			if err != nil {
				return nil, err
			}
			slice, err := ensureSliceAt(root, parts)
			if err != nil {
				return nil, err
			}
			obj := model.NewMapValue()
			// Mark this object as created via an array table so the writer can
			// emit [[...]] headers for it.
			obj.SetMetadataValue(tomlTableStyleKey, tomlTableStyleArray)
			obj.SetMetadataValue("toml_table_header_parts", parts)
			obj.SetMetadataValue("toml_table_header_quoted", quoted)
			start, _ := nodeLines(p, expr)
			comments.Header(obj, start)
			parsing.SetInlineComment(obj, inlineComment(expr))
			if err := slice.Append(obj); err != nil {
				return nil, err
			}
			active = obj

		default:
			// top-level value nodes are unexpected; ignore
		}
	}
	// NextExpression returns false on a syntax error as well as at the end of
	// the document, so the error must be checked or invalid input reads as a
	// partial (often empty) document.
	if err := p.Error(); err != nil {
		return nil, parseError(p, err)
	}
	comments.End(root)

	return root, nil
}

// commentText returns the text of a comment node without its # marker.
func commentText(n *unstable.Node) string {
	return parsing.StripCommentMarker(string(n.Data), "#")
}

// inlineComment returns the comment at the end of a top level expression's line.
func inlineComment(expr *unstable.Node) string {
	if next := expr.Next(); next != nil && next.Kind == unstable.Comment {
		return commentText(next)
	}
	return ""
}

// nodeLines returns the first and last line of a node, or -1 if the node has
// no position. Some nodes, such as tables and arrays, have no position of
// their own, so the positions of their children are used.
func nodeLines(p *tomlParser, n *unstable.Node) (int, int) {
	if n.Raw.Length > 0 {
		start := int64(n.Raw.Offset)
		return p.lines.Pos(start).Line, p.lines.Pos(start + int64(n.Raw.Length)).Line
	}
	start, end := -1, -1
	i := n.Children()
	for i.Next() {
		s, e := nodeLines(p, i.Node())
		if s < 0 {
			continue
		}
		if start < 0 || s < start {
			start = s
		}
		if e > end {
			end = e
		}
	}
	return start, end
}

// containerComments attaches the comments inside an array or inline table to
// the values in it. A comment on the same line as a value, after it, is that
// value's inline comment. Other comments come before the next value, or after
// the last one.
type containerComments struct {
	p        *tomlParser
	pending  []string
	last     *model.Value
	lastLine int
}

// comment records a comment node, along with the comments that follow it in
// the same run, which go-toml attaches as its children.
func (c *containerComments) comment(n *unstable.Node) {
	run := []*unstable.Node{n}
	i := n.Children()
	for i.Next() {
		if i.Node().Kind == unstable.Comment {
			run = append(run, i.Node())
		}
	}
	for _, comment := range run {
		line, _ := nodeLines(c.p, comment)
		if c.last != nil && line >= 0 && line == c.lastLine && c.last.Comments().Inline == "" {
			parsing.SetInlineComment(c.last, commentText(comment))
			continue
		}
		c.pending = append(c.pending, commentText(comment))
	}
}

// value attaches pending comments to v, which is read from n.
func (c *containerComments) value(v *model.Value, n *unstable.Node) {
	parsing.AddCommentsBefore(v, c.pending)
	c.pending = nil
	c.last = v
	c.lastLine = nodeEndLine(c.p, n)
}

// nodeEndLine returns the line a node ends on, or -1 if the node has no
// position. An array or inline table ends on the line of its closing bracket,
// which can be after the line of its last value.
func nodeEndLine(p *tomlParser, n *unstable.Node) int {
	if n.Kind != unstable.Array && n.Kind != unstable.InlineTable {
		_, end := nodeLines(p, n)
		return end
	}
	end := nodeEnd(p, n)
	if end <= 0 {
		return -1
	}
	return p.lines.Pos(int64(end - 1)).Line
}

// nodeEnd returns the offset just after the end of a node in the document, or
// -1 if the node has no position. An empty array has none.
func nodeEnd(p *tomlParser, n *unstable.Node) int {
	// go-toml gives an inline table the position of its opening brace.
	if n.Raw.Length > 0 && n.Kind != unstable.InlineTable {
		return int(n.Raw.Offset + n.Raw.Length)
	}
	end := -1
	if n.Raw.Length > 0 {
		end = int(n.Raw.Offset + n.Raw.Length)
	}
	i := n.Children()
	for i.Next() {
		end = max(end, nodeEnd(p, i.Node()))
	}
	if end < 0 || (n.Kind != unstable.Array && n.Kind != unstable.InlineTable) {
		return end
	}
	// Only spaces, commas and comments can come between the last value and
	// the closing bracket.
	data := p.Data()
	for end < len(data) {
		switch data[end] {
		case ']', '}':
			return end + 1
		case '#':
			for end < len(data) && data[end] != '\n' {
				end++
			}
			continue
		}
		end++
	}
	return -1
}

// end attaches comments left at the end of the container to its last value,
// or to the container itself if it is empty.
func (c *containerComments) end(container *model.Value) {
	if c.last != nil {
		parsing.AddCommentsAfter(c.last, c.pending)
		return
	}
	parsing.AddCommentsBefore(container, c.pending)
}

// parseError adds the line and column to a parser error where it can.
func parseError(p *tomlParser, err error) error {
	var perr *unstable.ParserError
	// Range panics if the highlight is not part of the input. A non-empty
	// highlight always is.
	if !errors.As(err, &perr) || len(perr.Highlight) == 0 {
		return err
	}
	pos := p.Shape(p.Range(perr.Highlight)).Start
	return fmt.Errorf("line %d, column %d: %w", pos.Line, pos.Column, err)
}

// readNode parses a value node (not table/keyvalue headers).
func (j *tomlReader) readNode(p *tomlParser, n *unstable.Node) (string, *model.Value, error) {
	switch n.Kind {
	// Meta
	case unstable.Invalid:
		return "", nil, nil
	case unstable.Comment:
		return "", nil, nil
	case unstable.Key:
		return "", model.NewStringValue(string(n.Data)), nil

	// Container values
	case unstable.Array:
		v, err := j.readArrayValue(p, n)
		return "", v, err
	case unstable.InlineTable:
		return j.readInlineTable(p, n)

	// Values
	case unstable.String:
		v := model.NewStringValue(string(n.Data))

		raw := p.Raw(n.Raw)
		switch {
		case len(raw) >= 3 && bytes.HasPrefix(raw, []byte("''")) && bytes.HasPrefix(raw, []byte("'''")):
			v.SetMetadataValue(tomlStringStyleKey, tomlStringStyleMultilineLiteral)
		case len(raw) >= 3 && bytes.HasPrefix(raw, []byte("\"\"\"")):
			v.SetMetadataValue(tomlStringStyleKey, tomlStringStyleMultilineBasic)
		case len(raw) >= 1 && raw[0] == '\'':
			v.SetMetadataValue(tomlStringStyleKey, tomlStringStyleLiteral)
		default:
			v.SetMetadataValue(tomlStringStyleKey, tomlStringStyleBasic)
		}

		return "", v, nil
	case unstable.Bool:
		return "", model.NewBoolValue(string(n.Data) == "true"), nil
	case unstable.Float:
		f, err := parseFloat(string(n.Data))
		if err != nil {
			return "", nil, err
		}
		return "", model.NewFloatValue(f), nil
	case unstable.Integer:
		i64, err := strconv.ParseInt(string(n.Data), 0, 64)
		if err != nil {
			return "", nil, err
		}
		return "", model.NewIntValue(int64(i64)), nil
	case unstable.LocalDate, unstable.LocalTime, unstable.LocalDateTime, unstable.DateTime:
		v := model.NewStringValue(string(n.Data))
		v.SetMetadataValue(tomlDateTimeKey, true)
		return "", v, nil
	default:
		return "", nil, fmt.Errorf("unhandled node kind: %s", n.Kind.String())
	}
}

// parseKeyValueNode extracts the key segments and value from a KeyValue node without consuming parser expressions.
func (j *tomlReader) parseKeyValueNode(p *tomlParser, n *unstable.Node) ([]string, *model.Value, error) {
	i := n.Children()
	var keyParts []string
	var val *model.Value

	for i.Next() {
		child := i.Node()
		if child.Kind == unstable.Key {
			keyParts = append(keyParts, string(child.Data))
			continue
		}
		_, v, err := j.readNode(p, child)
		if err != nil {
			return nil, nil, err
		}
		val = v
	}

	if len(keyParts) == 0 {
		return nil, nil, fmt.Errorf("missing key in key/value node")
	}
	if val == nil {
		return nil, nil, fmt.Errorf("missing value in key/value node")
	}

	return keyParts, val, nil
}

// extractKeyFromTableNode returns the key segments from a Table/ArrayTable node.
func extractKeyFromTableNode(p *tomlParser, n *unstable.Node) ([]string, []bool, error) {
	i := n.Children()
	var parts []string
	var quoted []bool
	for i.Next() {
		child := i.Node()
		if child.Kind == unstable.Key {
			parts = append(parts, string(child.Data))
			raw := p.Raw(child.Raw)
			isQuoted := false
			if len(raw) > 0 && (raw[0] == '"' || raw[0] == '\'') {
				isQuoted = true
			}
			quoted = append(quoted, isQuoted)
			continue
		}
		return nil, nil, fmt.Errorf("expected table child node, got %s", child.Kind.String())
	}
	if len(parts) == 0 {
		return nil, nil, fmt.Errorf("missing table child key node")
	}
	return parts, quoted, nil
}

// ensureMapAt ensures a map exists at the dotted path under root and returns it.
func ensureMapAt(root *model.Value, path []string) (*model.Value, error) {
	if len(path) == 0 {
		return root, nil
	}
	cur := root
	for _, seg := range path {
		exists, err := cur.MapKeyExists(seg)
		if err != nil {
			return nil, err
		}
		if !exists {
			m := model.NewMapValue()
			if err := cur.SetMapKey(seg, m); err != nil {
				return nil, err
			}
			cur = m
			continue
		}
		next, err := cur.GetMapKey(seg)
		if err != nil {
			return nil, err
		}
		if next.IsSlice() {
			sliceLen, err := next.Len()
			if err != nil {
				return nil, err
			}
			next, err = next.GetSliceIndex(sliceLen - 1)
			if err != nil {
				return nil, err
			}
		}
		if !next.IsMap() {
			return nil, fmt.Errorf("conflicting types at path '%s': expected map", seg)
		}
		cur = next
	}
	return cur, nil
}

// ensureSliceAt ensures a slice exists at the dotted path under root and returns it.
func ensureSliceAt(root *model.Value, path []string) (*model.Value, error) {
	if len(path) == 0 {
		return nil, fmt.Errorf("empty path for array table")
	}
	parentPath := path[:len(path)-1]
	finalSeg := path[len(path)-1]
	parent, err := ensureMapAt(root, parentPath)
	if err != nil {
		return nil, err
	}
	exists, err := parent.MapKeyExists(finalSeg)
	if err != nil {
		return nil, err
	}
	if !exists {
		s := model.NewSliceValue()
		if err := parent.SetMapKey(finalSeg, s); err != nil {
			return nil, err
		}
		return s, nil
	}
	v, err := parent.GetMapKey(finalSeg)
	if err != nil {
		return nil, err
	}
	if !v.IsSlice() {
		return nil, fmt.Errorf("conflicting types at path '%s': expected slice", finalSeg)
	}
	return v, nil
}

// setDottedKey sets a value at a (possibly dotted) key within the given container (creating intermediate maps).
// If active is non-nil, it is the current table object to set keys relative to; root is only used when active is nil to
// create implicit parent maps on the root.
func setDottedKey(root, active *model.Value, parts []string, val *model.Value) error {
	if len(parts) == 0 {
		return fmt.Errorf("empty key")
	}
	// If active table provided, we should set relative to it. But parts may be dotted (i.e., multiple segments).
	if active != nil {
		if len(parts) == 1 {
			return active.SetMapKey(parts[0], val)
		}
		parent, err := ensureMapAt(active, parts[:len(parts)-1])
		if err != nil {
			return err
		}
		return parent.SetMapKey(parts[len(parts)-1], val)
	}
	// No active table: set on root
	if len(parts) == 1 {
		return root.SetMapKey(parts[0], val)
	}
	parent, err := ensureMapAt(root, parts[:len(parts)-1])
	if err != nil {
		return err
	}
	return parent.SetMapKey(parts[len(parts)-1], val)
}

func (j *tomlReader) readInlineTable(p *tomlParser, n *unstable.Node) (string, *model.Value, error) {
	res := model.NewMapValue()
	res.SetMetadataValue(tomlTableStyleKey, tomlTableStyleInline)

	comments := &containerComments{p: p}
	i := n.Children()
	for i.Next() {
		childNode := i.Node()
		// Inline table children are key/value pairs. Handle KeyValue specially.
		switch childNode.Kind {
		case unstable.Comment:
			comments.comment(childNode)
		case unstable.KeyValue:
			kparts, v, err := j.parseKeyValueNode(p, childNode)
			if err != nil {
				return "", nil, err
			}
			comments.value(v, childNode)
			if err := setDottedKey(res, nil, kparts, v); err != nil {
				return "", nil, err
			}
		default:
			// fallback to readNode for other kinds (e.g., Key)
			key, val, err := j.readNode(p, childNode)
			if err != nil {
				return "", nil, err
			}
			if key == "" {
				return "", nil, fmt.Errorf("missing key in inline table child")
			}
			if err := res.SetMapKey(key, val); err != nil {
				return "", nil, err
			}
		}
	}
	comments.end(res)

	return "", res, nil
}

func (j *tomlReader) readArrayValue(p *tomlParser, n *unstable.Node) (*model.Value, error) {
	res := model.NewSliceValue()

	comments := &containerComments{p: p}
	i := n.Children()

	for i.Next() {
		childNode := i.Node()
		if childNode.Kind == unstable.Comment {
			comments.comment(childNode)
			continue
		}

		_, val, err := j.readNode(p, childNode)
		if err != nil {
			return nil, err
		}

		val.SetMetadataValue(tomlTableStyleKey, tomlTableStyleArray)
		comments.value(val, childNode)

		if err := res.Append(val); err != nil {
			return nil, err
		}
	}
	comments.end(res)

	return res, nil
}

// parseFloat parses a TOML float. strconv.ParseFloat accepts everything TOML
// allows apart from a signed nan.
func parseFloat(s string) (float64, error) {
	switch s {
	case "nan", "+nan", "-nan":
		return math.NaN(), nil
	}
	return strconv.ParseFloat(s, 64)
}
