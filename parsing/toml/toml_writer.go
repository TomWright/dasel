package toml

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"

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

// Write converts the dasel model.Value into Go values backed by dynamically
// generated struct types (reflect.StructOf) that preserve key ordering, then
// delegates to go-toml Marshal to produce canonical TOML output.
// This implementation doesn't preserve all formatting metadata (multiline strings, etc)
// and needs some work to do so.
func (j *tomlWriter) Write(value *model.Value) ([]byte, error) {
	if value == nil {
		return nil, fmt.Errorf("nil value")
	}

	// We currently encode the top level value directly. We have little control over nested values.
	// Perhaps it would be better to implement a custom Encoder that respects metadata on nested values?
	var buf bytes.Buffer
	encoder := pkg.NewEncoder(&buf)
	if j.options.Compact {
		encoder.SetIndentTables(false)
		encoder.SetTablesInline(true)
		encoder.SetArraysMultiline(false)
	}

	var outBytes []byte

	if value.IsMap() {
		goValue, err := buildGoValueForMap(value)
		if err != nil {
			return nil, fmt.Errorf("failed to construct go value: %w", err)
		}
		if err := encoder.Encode(goValue); err != nil {
			return nil, fmt.Errorf("toml encode failed: %w", err)
		}
		outBytes = buf.Bytes()
	} else {
		// handle scalars, slices, etc.
		var err error
		outBytes, err = encodeRootValue(encoder, &buf, value)
		if err != nil {
			return nil, err
		}
	}

	// Ensure trailing newline for consistency with other format writers/tests.
	if len(outBytes) == 0 || outBytes[len(outBytes)-1] != '\n' {
		outBytes = append(outBytes, '\n')
	}

	return outBytes, nil
}

// rootValueKey is the placeholder key used when encoding a non-table document root.
const rootValueKey = "v"

// encodeRootValue encodes a top level value that isn't a map, e.g. the result of
// selecting a single scalar or list out of a document.
// A TOML document root must be a table, so go-toml will only encode these values
// as part of a key/value pair. We encode against a placeholder key and strip the
// `<key> = ` prefix back off, leaving go-toml in charge of formatting the value.
func encodeRootValue(encoder *pkg.Encoder, buf *bytes.Buffer, value *model.Value) ([]byte, error) {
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

	// The inline option keeps maps and lists of maps as inline tables, rather than
	// go-toml emitting table headers built from the placeholder key.
	wrapperType := reflect.StructOf([]reflect.StructField{{
		Name: "F0",
		Type: typ,
		Tag:  reflect.StructTag(fmt.Sprintf(`toml:"%s,inline"`, rootValueKey)),
	}})
	wrapper := reflect.New(wrapperType).Elem()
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

// buildGoValueForMap constructs a reflect.Value that is a struct with fields in
// the same order as keys in the provided map Value. The struct fields are
// tagged with `toml:"<original key>"` so go-toml will use the original key
// names when encoding.
func buildGoValueForMap(v *model.Value) (interface{}, error) {
	kvs, err := v.MapKeyValues()
	if err != nil {
		return nil, err
	}

	// go-toml reads a struct tag name up to the first comma, and falls back to the
	// Go field name for an empty one, so such keys can't be carried by a tag.
	// Encode the map as a plain map instead, giving up key order rather than keys.
	for _, kv := range kvs {
		if kv.Key == "" || strings.Contains(kv.Key, ",") {
			_, rv, err := goTypeAndValue(v)
			if err != nil {
				return nil, err
			}
			return rv.Interface(), nil
		}
	}

	// Build struct fields in order
	fields := make([]reflect.StructField, 0, len(kvs))
	fieldValues := make([]reflect.Value, 0, len(kvs))

	for i, kv := range kvs {
		ft, fv, err := goTypeAndValue(kv.Value)
		if err != nil {
			return nil, fmt.Errorf("error converting key %q: %w", kv.Key, err)
		}

		tomlTagContents := []string{kv.Key}

		//  These currently do not take effect. They are placeholders for future functionality.
		if v, ok := kv.Value.MetadataValue(tomlStringStyleKey); ok {
			if style, ok := v.(string); ok && style != "" {
				switch style {
				case tomlStringStyleMultilineBasic, tomlStringStyleMultilineLiteral:
					tomlTagContents = append(tomlTagContents, "multiline")
				}
			}
		}
		if v, ok := kv.Value.MetadataValue(tomlTableStyleKey); ok {
			if style, ok := v.(string); ok && style != "" {
				switch style {
				case tomlTableStyleInline:
					tomlTagContents = append(tomlTagContents, "inline")
				}
			}
		}

		// A lone "-" tag tells go-toml to skip the field, while "-," names it "-".
		if len(tomlTagContents) == 1 && kv.Key == "-" {
			tomlTagContents = append(tomlTagContents, "")
		}

		// create exported field name (F0, F1...) and set tag to preserve toml key.
		// The tag value is quoted so keys containing quotes or backslashes survive.
		field := reflect.StructField{
			Name: "F" + strconv.Itoa(i),
			Type: ft,
			Tag:  reflect.StructTag("toml:" + strconv.Quote(strings.Join(tomlTagContents, ","))),
		}
		fields = append(fields, field)
		fieldValues = append(fieldValues, fv)
	}

	structType := reflect.StructOf(fields)
	val := reflect.New(structType).Elem()

	for i := range fieldValues {
		val.Field(i).Set(fieldValues[i])
	}

	return val.Interface(), nil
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
