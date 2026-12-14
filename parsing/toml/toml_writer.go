package toml

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	pkg "github.com/pelletier/go-toml/v2"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
)

var _ parsing.Writer = (*tomlWriter)(nil)

func newTOMLWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	w := &tomlWriter{options: options}
	return w, nil
}

type tomlWriter struct {
	options parsing.WriterOptions
}

// Write writes the value as a TOML document.
// The layout of tables and key/values is written here, so that key order and
// comments are kept, while go-toml writes each individual value.
func (j *tomlWriter) Write(value *model.Value) ([]byte, error) {
	if value == nil {
		return nil, fmt.Errorf("nil value")
	}

	e := &tomlEncoder{
		compact:  j.options.Compact,
		indent:   j.options.Indent,
		comments: !j.options.Compact && !j.options.StripComments,
	}
	if e.indent == "" {
		e.indent = "  "
	}

	c := value.DocumentComments()
	if !e.comments {
		c = model.Comments{}
	}
	if value.IsMap() {
		// The document has no line of its own for an inline comment.
		c = parsing.InlineCommentBefore(c)
	}
	if len(c.Before) > 0 {
		e.commentLines(c.Before)
		e.pendingBlank = true
	}

	if value.IsMap() {
		if err := e.writeTableBody(nil, value, nil); err != nil {
			return nil, err
		}
	} else {
		// handle scalars, slices, etc. TOML has no way to write these at the
		// top level, so they are written on one line without the comments
		// within them, as a line of their own isn't read back as part of them.
		v, err := (&tomlEncoder{compact: e.compact, indent: e.indent}).inlineValue(value, 0)
		if err != nil {
			return nil, err
		}
		e.line(withInlineComment(v, c.Inline))
	}

	if len(c.After) > 0 {
		e.pendingBlank = true
		e.commentLines(c.After)
	}

	// Ensure trailing newline for consistency with other format writers/tests.
	outBytes := e.buf.Bytes()
	if len(outBytes) == 0 || outBytes[len(outBytes)-1] != '\n' {
		outBytes = append(outBytes, '\n')
	}

	return outBytes, nil
}

// tomlEncoder writes a TOML document.
type tomlEncoder struct {
	buf      bytes.Buffer
	compact  bool
	indent   string
	comments bool
	// lastHeader is true when the last line written is a table header.
	lastHeader bool
	// pendingBlank is true when a blank line must come before the next line,
	// e.g. after comments that come after a value.
	pendingBlank bool
}

func (e *tomlEncoder) line(s string) {
	if e.pendingBlank && e.buf.Len() > 0 && !bytes.HasSuffix(e.buf.Bytes(), []byte("\n\n")) {
		e.buf.WriteString("\n")
	}
	e.pendingBlank = false
	e.buf.WriteString(s)
	e.buf.WriteString("\n")
	e.lastHeader = false
}

func (e *tomlEncoder) commentLines(lines []string) {
	for _, l := range parsing.CommentLines(lines) {
		e.line(parsing.CommentLine("#", tomlCommentText(l)))
	}
}

// tomlCommentText returns a comment line with the control characters other
// than tab escaped, as TOML comments can't hold them.
func tomlCommentText(text string) string {
	return parsing.EscapeCommentCharacters(text, func(r rune) bool {
		return r == '\t' || r >= 0x20 && r != 0x7F
	})
}

// entryComments returns the comments of a value, unless comments are not written.
func (e *tomlEncoder) entryComments(v *model.Value) model.Comments {
	if !e.comments {
		return model.Comments{}
	}
	return v.Comments()
}

// after writes the comments after a value, followed by a blank line so they
// are read back as coming after it rather than before the next value.
func (e *tomlEncoder) after(lines []string) {
	if len(lines) == 0 {
		return
	}
	e.commentLines(lines)
	e.pendingBlank = true
}

func withInlineComment(s string, comment string) string {
	if comment == "" {
		return s
	}
	return s + " " + parsing.CommentLine("#", tomlCommentText(parsing.InlineCommentText(comment)))
}

// isTable returns true if the value is written as a [table].
func (e *tomlEncoder) isTable(v *model.Value) bool {
	if e.compact || !v.IsMap() {
		return false
	}
	style, _ := v.MetadataValue(tomlTableStyleKey)
	return style != tomlTableStyleInline
}

// isArrayOfTables returns true if the value is written as an [[array of tables]].
func (e *tomlEncoder) isArrayOfTables(v *model.Value) bool {
	if e.compact || !v.IsSlice() {
		return false
	}
	l, err := v.SliceLen()
	if err != nil || l == 0 {
		return false
	}
	return isTableList(v)
}

// isTableList returns true if a slice holds tables, where a null item is
// written as an empty table.
func isTableList(v *model.Value) bool {
	tables, others := 0, 0
	_ = v.RangeSlice(func(_ int, item *model.Value) error {
		switch {
		case item.IsMap():
			tables++
		case !item.IsNull():
			others++
		}
		return nil
	})
	return tables > 0 && others == 0
}

// writeTableBody writes the key/values of a table, followed by the comments
// after the table and then its sub tables. The comments come before the sub
// tables, as anything after them is read back as part of the last sub table.
func (e *tomlEncoder) writeTableBody(path []string, m *model.Value, after []string) error {
	kvs, err := m.MapKeyValues()
	if err != nil {
		return err
	}
	tables := make([]model.KeyValue, 0)
	for _, kv := range kvs {
		// TOML has no null, so null values are left out, keeping any
		// comments around them where they were.
		if kv.Value.IsNull() {
			c := e.entryComments(kv.Value)
			e.commentLines(c.Before)
			if c.Inline != "" {
				e.commentLines([]string{c.Inline})
			}
			e.after(c.After)
			continue
		}
		if e.isTable(kv.Value) || e.isArrayOfTables(kv.Value) {
			tables = append(tables, kv)
			continue
		}
		if err := e.writeKeyValue(kv.Key, kv.Value); err != nil {
			return fmt.Errorf("error writing key %q: %w", kv.Key, err)
		}
	}
	// The comments after the table follow any after its last value with no
	// blank line between, which would make them come before what follows.
	if len(after) > 0 {
		e.pendingBlank = false
	}
	e.after(after)
	for _, kv := range tables {
		tablePath := append(slices.Clone(path), kv.Key)
		var err error
		if kv.Value.IsMap() {
			err = e.writeTable(tablePath, kv.Value)
		} else {
			err = e.writeArrayOfTables(tablePath, kv.Value)
		}
		if err != nil {
			return fmt.Errorf("error writing table %q: %w", kv.Key, err)
		}
	}
	return nil
}

func (e *tomlEncoder) writeKeyValue(key string, v *model.Value) error {
	c := e.entryComments(v)
	k, err := encodeKey(key)
	if err != nil {
		return err
	}
	var val string
	if isMultilineString(v) {
		val, err = encodeString(v, true)
	} else {
		val, err = e.inlineValue(v, 0)
	}
	if err != nil {
		return err
	}
	e.commentLines(c.Before)
	e.line(withInlineComment(k+" = "+val, c.Inline))
	e.after(c.After)
	return nil
}

func (e *tomlEncoder) header(h string, c model.Comments) {
	if !e.lastHeader && e.buf.Len() > 0 {
		e.pendingBlank = true
	}
	e.commentLines(c.Before)
	e.line(withInlineComment(h, c.Inline))
	e.lastHeader = true
}

func (e *tomlEncoder) writeTable(path []string, m *model.Value) error {
	h, err := encodeKeyPath(path)
	if err != nil {
		return err
	}
	c := e.entryComments(m)
	e.header("["+h+"]", c)
	return e.writeTableBody(path, m, c.After)
}

func (e *tomlEncoder) writeArrayOfTables(path []string, s *model.Value) error {
	h, err := encodeKeyPath(path)
	if err != nil {
		return err
	}
	sc := e.entryComments(s)
	l, err := s.SliceLen()
	if err != nil {
		return err
	}
	return s.RangeSlice(func(i int, item *model.Value) error {
		c := e.entryComments(item)
		if i == 0 {
			before := slices.Clone(sc.Before)
			switch {
			case c.Inline == "":
				c.Inline = sc.Inline
			case sc.Inline != "":
				// The first table has an inline comment of its own, so the
				// array's goes on the line before it.
				before = append(before, sc.Inline)
			}
			c.Before = append(before, c.Before...)
		}
		if i == l-1 {
			c.After = append(slices.Clone(c.After), sc.After...)
		}
		e.header("[["+h+"]]", c)
		if item.IsNull() {
			e.after(c.After)
			return nil
		}
		return e.writeTableBody(path, item, c.After)
	})
}

// inlineValue returns a value as written after "key = ".
// Arrays whose items have comments are written over several lines so the
// comments can be kept.
func (e *tomlEncoder) inlineValue(v *model.Value, depth int) (string, error) {
	switch {
	case v.IsMap():
		kvs, err := v.MapKeyValues()
		if err != nil {
			return "", err
		}
		parts := make([]string, 0, len(kvs))
		for _, kv := range kvs {
			if kv.Value.IsNull() {
				continue
			}
			k, err := encodeKey(kv.Key)
			if err != nil {
				return "", err
			}
			// Inline tables are written on one line, so comments within them are lost.
			val, err := (&tomlEncoder{compact: e.compact, indent: e.indent}).inlineValue(kv.Value, depth+1)
			if err != nil {
				return "", fmt.Errorf("error in nested key %q: %w", kv.Key, err)
			}
			parts = append(parts, k+" = "+val)
		}
		if len(parts) == 0 {
			return "{}", nil
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	case v.IsSlice():
		items := make([]string, 0)
		itemComments := make([]model.Comments, 0)
		multiline := false
		tables := isTableList(v)
		if err := v.RangeSlice(func(_ int, item *model.Value) error {
			val := "{}"
			var err error
			if !tables || !item.IsNull() {
				val, err = e.inlineValue(item, depth+1)
			}
			if err != nil {
				return err
			}
			c := e.entryComments(item)
			if !c.IsEmpty() {
				multiline = true
			}
			items = append(items, val)
			itemComments = append(itemComments, c)
			return nil
		}); err != nil {
			return "", err
		}
		if !multiline {
			return "[" + strings.Join(items, ", ") + "]", nil
		}
		inner := strings.Repeat(e.indent, depth+1)
		var b strings.Builder
		b.WriteString("[\n")
		for i, item := range items {
			c := itemComments[i]
			for _, l := range parsing.CommentLines(c.Before) {
				b.WriteString(inner + parsing.CommentLine("#", tomlCommentText(l)) + "\n")
			}
			b.WriteString(inner + withInlineComment(item+",", c.Inline) + "\n")
			for _, l := range parsing.CommentLines(c.After) {
				b.WriteString(inner + parsing.CommentLine("#", tomlCommentText(l)) + "\n")
			}
		}
		b.WriteString(strings.Repeat(e.indent, depth) + "]")
		return b.String(), nil
	default:
		return encodeScalar(v)
	}
}

// encodeScalar returns a scalar as go-toml writes it.
func encodeScalar(v *model.Value) (string, error) {
	return encodeString(v, false)
}

// encodeString returns a scalar as go-toml writes it. If multiline is true, a
// string holding a line break is written as a multi-line string.
func encodeString(v *model.Value, multiline bool) (string, error) {
	var buf bytes.Buffer
	out, err := encodeRootValue(pkg.NewEncoder(&buf), &buf, v, multiline)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// isMultilineString returns true if v was read from a multi-line string. Such
// strings are written as multi-line strings where go-toml allows them, as the
// value of a key/value in a table.
func isMultilineString(v *model.Value) bool {
	if v.Type() != model.TypeString {
		return false
	}
	style, _ := v.MetadataValue(tomlStringStyleKey)
	return style == tomlStringStyleMultilineBasic || style == tomlStringStyleMultilineLiteral
}

// encodeKey returns a key as go-toml writes it: bare if it can be, otherwise quoted.
func encodeKey(key string) (string, error) {
	bare := key != ""
	for _, c := range []byte(key) {
		if !isBareKeyChar(c) {
			bare = false
			break
		}
	}
	if bare {
		return key, nil
	}
	return encodeScalar(model.NewStringValue(key))
}

// isBareKeyChar returns true if c can be used in a bare TOML key.
func isBareKeyChar(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}

// encodeKeyPath returns a dotted table header path.
func encodeKeyPath(path []string) (string, error) {
	parts := make([]string, len(path))
	for i, p := range path {
		k, err := encodeKey(p)
		if err != nil {
			return "", err
		}
		parts[i] = k
	}
	return strings.Join(parts, "."), nil
}

// rootValueKey is the placeholder key used when encoding a non-table value.
const rootValueKey = "v"

// encodeRootValue encodes a value that isn't a map, e.g. a scalar.
// A TOML document root must be a table, so go-toml will only encode these values
// as part of a key/value pair. We encode against a placeholder key and strip the
// `<key> = ` prefix back off, leaving go-toml in charge of formatting the value.
func encodeRootValue(encoder *pkg.Encoder, buf *bytes.Buffer, value *model.Value, multiline bool) ([]byte, error) {
	typ, rv, err := goTypeAndValue(value)
	if err != nil {
		return nil, fmt.Errorf("failed to convert non-map top-level value: %w", err)
	}

	// A null root has no TOML representation at all. Pass the nil interface
	// through so go-toml reports it rather than silently writing nothing.
	if typ.Kind() == reflect.Interface && rv.IsZero() {
		if err := encoder.Encode(nil); err != nil {
			return nil, fmt.Errorf("toml encode failed: %w", err)
		}
		return buf.Bytes(), nil
	}

	wrapper := reflect.New(wrapperType(typ, multiline)).Elem()
	wrapper.Field(0).Set(rv)

	if err := encoder.Encode(wrapper.Interface()); err != nil {
		return nil, fmt.Errorf("toml encode failed: %w", err)
	}

	prefix := []byte(rootValueKey + " = ")
	out := buf.Bytes()
	if !bytes.HasPrefix(out, prefix) {
		return nil, fmt.Errorf("toml encode failed: unexpected encoding of top-level value: %s", string(out))
	}
	return out[len(prefix):], nil
}

// wrapperKey identifies a struct type made by wrapperType.
type wrapperKey struct {
	typ       reflect.Type
	multiline bool
}

// wrapperTypes holds the struct types made by wrapperType, as each value is
// written on its own and making the type again for each is slow.
var wrapperTypes sync.Map

// wrapperType returns a struct type with a single field of type typ, which
// go-toml writes as a key/value with the placeholder key.
func wrapperType(typ reflect.Type, multiline bool) reflect.Type {
	key := wrapperKey{typ: typ, multiline: multiline}
	if t, ok := wrapperTypes.Load(key); ok {
		return t.(reflect.Type)
	}
	// The inline option keeps maps and lists of maps as inline tables, rather than
	// go-toml emitting table headers built from the placeholder key.
	tag := rootValueKey + ",inline"
	if multiline {
		tag += ",multiline"
	}
	t := reflect.StructOf([]reflect.StructField{{
		Name: "F0",
		Type: typ,
		Tag:  reflect.StructTag(fmt.Sprintf(`toml:"%s"`, tag)),
	}})
	wrapperTypes.Store(key, t)
	return t
}

// goTypeAndValue returns a reflect.Type and a reflect.Value suitable for use as a
// struct field/type for the given model.Value. It converts nested maps into
// reflect.StructOf types recursively (preserving key order), converts slices to
// slices of appropriate element types when possible, or []interface{} otherwise.
func goTypeAndValue(v *model.Value) (reflect.Type, reflect.Value, error) {
	switch v.Type() {
	case model.TypeString:
		s, err := v.StringValue()
		if err != nil {
			return nil, reflect.Value{}, err
		}
		if dt, ok := tomlDateTime(v, s); ok {
			return reflect.TypeOf(dt), reflect.ValueOf(dt), nil
		}
		return reflect.TypeOf(""), reflect.ValueOf(s), nil
	case model.TypeInt:
		i, err := v.IntValue()
		if err != nil {
			return nil, reflect.Value{}, err
		}
		// use int64 to be safe
		return reflect.TypeOf(int64(0)), reflect.ValueOf(i), nil
	case model.TypeFloat:
		f, err := v.FloatValue()
		if err != nil {
			return nil, reflect.Value{}, err
		}
		return reflect.TypeOf(float64(0)), reflect.ValueOf(f), nil
	case model.TypeBool:
		b, err := v.BoolValue()
		if err != nil {
			return nil, reflect.Value{}, err
		}
		return reflect.TypeOf(true), reflect.ValueOf(b), nil
	case model.TypeNull:
		// represent null as interface{}(nil)
		return reflect.TypeOf((*interface{})(nil)).Elem(), reflect.Zero(reflect.TypeOf((*interface{})(nil)).Elem()), nil
	case model.TypeMap:
		// For nested maps, prefer map[string]interface{} values rather than
		// generating nested struct types. Using struct types for nested maps
		// causes go-toml to emit explicit table headers for those nested
		// structures which can change the document shape on round-trip. The
		// top-level map is still handled by buildGoValueForMap which generates
		// a struct to preserve ordering.
		kvs, err := v.MapKeyValues()
		if err != nil {
			return nil, reflect.Value{}, err
		}
		m := make(map[string]interface{})
		for _, kv := range kvs {
			_, rv, err := goTypeAndValue(kv.Value)
			if err != nil {
				return nil, reflect.Value{}, fmt.Errorf("error in nested key %q: %w", kv.Key, err)
			}
			m[kv.Key] = rv.Interface()
		}
		return reflect.TypeOf(map[string]interface{}{}), reflect.ValueOf(m), nil
	case model.TypeSlice:
		// Decide element types. If all elements are maps and have compatible keys,
		// build a struct type for elements and return a slice of that struct type.
		length, _ := v.SliceLen()
		if length == 0 {
			// empty slice -> use []interface{}
			elemType := reflect.TypeOf((*interface{})(nil)).Elem()
			return reflect.SliceOf(elemType), reflect.MakeSlice(reflect.SliceOf(elemType), 0, 0), nil
		}

		// inspect first element
		first, _ := v.GetSliceIndex(0)
		if first.IsMap() {
			// Collect union of keys across elements in order of appearance
			seen := map[string]bool{}
			keys := make([]string, 0)
			_ = v.RangeSlice(func(_ int, item *model.Value) error {
				if !item.IsMap() {
					// mixed types -> fallback to []interface{}
					keys = nil
					return nil
				}
				kvs, _ := item.MapKeyValues()
				for _, kv := range kvs {
					if !seen[kv.Key] {
						seen[kv.Key] = true
						keys = append(keys, kv.Key)
					}
				}
				return nil
			})

			if keys != nil {
				// Build []map[string]interface{} to preserve keys and values without
				// forcing a generated struct type which can cause conversion issues.
				sliceMaps := make([]map[string]interface{}, 0, length)
				_ = v.RangeSlice(func(_ int, item *model.Value) error {
					m := map[string]interface{}{}
					if item.IsMap() {
						kvs, _ := item.MapKeyValues()
						for _, kv := range kvs {
							_, rv, err := goTypeAndValue(kv.Value)
							if err != nil {
								return err
							}
							m[kv.Key] = rv.Interface()
						}
					}
					sliceMaps = append(sliceMaps, m)
					return nil
				})
				return reflect.TypeOf([]map[string]interface{}{}), reflect.ValueOf(sliceMaps), nil
			}
		}

		// fallback: build []interface{}
		elems := make([]interface{}, 0, length)
		_ = v.RangeSlice(func(_ int, item *model.Value) error {
			gt, rv, err := goTypeAndValue(item)
			if err != nil {
				return err
			}
			// convert reflect.Value to interface{}
			elems = append(elems, rv.Interface())
			_ = gt
			return nil
		})
		return reflect.TypeOf([]interface{}{}), reflect.ValueOf(elems), nil
	default:
		// fallback to stringified interface
		s := fmt.Sprintf("%v", v.Interface())
		return reflect.TypeOf(""), reflect.ValueOf(s), nil
	}
}

// tomlDateTime decodes a string that was read from a TOML date, time or
// datetime back into the go-toml type for it (time.Time, LocalDate,
// LocalTime or LocalDateTime), so it is written without quotes.
func tomlDateTime(v *model.Value, s string) (any, bool) {
	if marked, ok := v.MetadataValue(tomlDateTimeKey); !ok || marked != true {
		return nil, false
	}
	var doc struct {
		V any `toml:"v"`
	}
	if err := pkg.Unmarshal([]byte("v = "+s), &doc); err != nil || doc.V == nil {
		return nil, false
	}
	if _, isString := doc.V.(string); isString {
		return nil, false
	}
	return doc.V, true
}
