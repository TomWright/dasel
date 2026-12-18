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
	tomlTableStyleDotted   = "dotted"

	// tomlDateTimeKey marks a string read from a TOML date, time or datetime,
	// so the writer can write it back as one instead of as a quoted string.
	tomlDateTimeKey = "toml_datetime"
)

type tomlReader struct{}

// Read reads a value from a byte slice.
func (j *tomlReader) Read(data []byte) (*model.Value, error) {
	p := &unstable.Parser{}
	p.Reset(data)

	root := model.NewMapValue()
	active := root

	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Invalid, unstable.Comment:
			// ignore
			continue
		case unstable.KeyValue:
			keyParts, val, err := j.parseKeyValueNode(p, expr)
			if err != nil {
				return nil, err
			}
			if err := setDottedKey(active, keyParts, val); err != nil {
				return nil, err
			}

		case unstable.Table:
			parts, quoted, err := extractKeyFromTableNode(p, expr)
			if err != nil {
				return nil, err
			}
			m, err := ensureMapAt(root, parts, false)
			if err != nil {
				return nil, err
			}
			if _, defined := m.MetadataValue(tomlTableStyleKey); defined {
				return nil, fmt.Errorf("table %q already defined", parts[len(parts)-1])
			}
			// Record table header parts and quoting info on the map so the writer
			// can reproduce the header exactly if needed.
			m.SetMetadataValue(tomlTableStyleKey, tomlTableStyleStandard)
			m.SetMetadataValue("toml_table_header_parts", parts)
			m.SetMetadataValue("toml_table_header_quoted", quoted)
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

	return root, nil
}

// parseError adds the line and column to a parser error where it can.
func parseError(p *unstable.Parser, err error) error {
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
func (j *tomlReader) readNode(p *unstable.Parser, n *unstable.Node) (string, *model.Value, error) {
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
func (j *tomlReader) parseKeyValueNode(p *unstable.Parser, n *unstable.Node) ([]string, *model.Value, error) {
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
func extractKeyFromTableNode(p *unstable.Parser, n *unstable.Node) ([]string, []bool, error) {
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

// The parent in [a.b] is implicit, so [a] can still define it. A dotted key
// like a.b = 1 defines its parent, allowing a.c = 2 but ruling out [a].
func ensureMapAt(root *model.Value, path []string, dotted bool) (*model.Value, error) {
	cur := root
	for _, seg := range path {
		next, err := cur.GetMapKey(seg)
		if errors.As(err, &model.MapKeyNotFound{}) {
			next = model.NewMapValue()
			if err := cur.SetMapKey(seg, next); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		if !dotted && isArrayOfTables(next) {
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
		style, defined := next.MetadataValue(tomlTableStyleKey)
		if style == tomlTableStyleInline || (dotted && defined && style != tomlTableStyleDotted) {
			return nil, fmt.Errorf("table %q already defined", seg)
		}
		if dotted && !defined {
			next.SetMetadataValue(tomlTableStyleKey, tomlTableStyleDotted)
		}
		cur = next
	}
	return cur, nil
}

// Only arrays created by [[...]] can be extended or traversed by later headers.
func isArrayOfTables(v *model.Value) bool {
	style, _ := v.MetadataValue(tomlTableStyleKey)
	return v.IsSlice() && style == tomlTableStyleArray
}

// ensureSliceAt ensures a slice exists at the dotted path under root and returns it.
func ensureSliceAt(root *model.Value, path []string) (*model.Value, error) {
	if len(path) == 0 {
		return nil, fmt.Errorf("empty path for array table")
	}
	parentPath := path[:len(path)-1]
	finalSeg := path[len(path)-1]
	parent, err := ensureMapAt(root, parentPath, false)
	if err != nil {
		return nil, err
	}
	exists, err := parent.MapKeyExists(finalSeg)
	if err != nil {
		return nil, err
	}
	if !exists {
		s := model.NewSliceValue()
		s.SetMetadataValue(tomlTableStyleKey, tomlTableStyleArray)
		if err := parent.SetMapKey(finalSeg, s); err != nil {
			return nil, err
		}
		return s, nil
	}
	v, err := parent.GetMapKey(finalSeg)
	if err != nil {
		return nil, err
	}
	if !isArrayOfTables(v) {
		return nil, fmt.Errorf("conflicting types at path '%s': expected array of tables", finalSeg)
	}
	return v, nil
}

// setDottedKey defines a key relative to the current table.
func setDottedKey(table *model.Value, parts []string, val *model.Value) error {
	if len(parts) == 0 {
		return fmt.Errorf("empty key")
	}
	parent, err := ensureMapAt(table, parts[:len(parts)-1], true)
	if err != nil {
		return err
	}
	key := parts[len(parts)-1]
	exists, err := parent.MapKeyExists(key)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("key %q already defined", key)
	}
	return parent.SetMapKey(key, val)
}

func (j *tomlReader) readInlineTable(p *unstable.Parser, n *unstable.Node) (string, *model.Value, error) {
	res := model.NewMapValue()
	res.SetMetadataValue(tomlTableStyleKey, tomlTableStyleInline)

	i := n.Children()
	for i.Next() {
		childNode := i.Node()
		// Inline table children are key/value pairs. Handle KeyValue specially.
		switch childNode.Kind {
		case unstable.KeyValue:
			kparts, v, err := j.parseKeyValueNode(p, childNode)
			if err != nil {
				return "", nil, err
			}
			if err := setDottedKey(res, kparts, v); err != nil {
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
			if err := setDottedKey(res, []string{key}, val); err != nil {
				return "", nil, err
			}
		}
	}

	return "", res, nil
}

func (j *tomlReader) readArrayValue(p *unstable.Parser, n *unstable.Node) (*model.Value, error) {
	res := model.NewSliceValue()

	i := n.Children()

	for i.Next() {
		childNode := i.Node()

		_, val, err := j.readNode(p, childNode)
		if err != nil {
			return nil, err
		}

		val.SetMetadataValue(tomlTableStyleKey, tomlTableStyleArray)

		if err := res.Append(val); err != nil {
			return nil, err
		}
	}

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
