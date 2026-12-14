package hcl

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/zclconf/go-cty/cty"
)

func newHCLReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &hclReader{
		alwaysReadLabelsToSlice: options.Ext["hcl-block-format"] == "array",
	}, nil
}

type hclReader struct {
	alwaysReadLabelsToSlice bool
}

// hclDecoder holds the state of a single Read, so that one reader can be used
// by several goroutines at once.
type hclDecoder struct {
	*hclReader
	// blockLists holds the lists of repeated blocks made while reading.
	blockLists []*model.Value
	// comments is true if the document has comments, which are attached to
	// the entries read from it. Without any, the entries aren't needed.
	comments bool
}

// Read reads a value from a byte slice.
// Reads the HCL data into a model that follows the HCL JSON spec.
// See https://github.com/hashicorp/hcl/blob/main/json%2Fspec.md
func (r *hclReader) Read(data []byte) (*model.Value, error) {
	if err := checkDepth(data); err != nil {
		return nil, err
	}

	f, diags := hclsyntax.ParseConfig(data, "input", hcl.InitialPos)
	// ParseConfig returns whatever it managed to parse alongside any errors, so
	// they must be checked or invalid input reads as a partial document.
	if diags.HasErrors() {
		return nil, diags
	}

	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return nil, fmt.Errorf("failed to assert file body type")
	}

	// Comments are read from the document's tokens, which a document without
	// any comment markers can't hold.
	var comments []parsing.SourceComment
	if bytes.ContainsAny(data, "#/") {
		comments = readComments(data)
	}
	d := &hclDecoder{hclReader: r, comments: len(comments) > 0}
	res, entries, err := d.decodeHCLBody(body)
	if err != nil {
		return nil, err
	}
	res.MarkAsDocument()
	parsing.AttachSourceComments(entries, comments, res, res, -1)
	if err := d.unlinkBlocks(); err != nil {
		return nil, err
	}
	return res, nil
}

// unlinkBlocks replaces each block in a list of repeated blocks with a copy
// holding the same entries and comments. The first block of a type is read
// into a map key, and moved into a list when the next block of that type is
// read. It still points back at the map key, so assigning to it would replace
// the whole list rather than the one block. It is moved rather than copied
// while reading so that its comments, attached once the whole document is
// read, go on the value in the list.
func (d *hclDecoder) unlinkBlocks() error {
	for _, list := range d.blockLists {
		n, err := list.SliceLen()
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			item, err := list.GetSliceIndex(i)
			if err != nil {
				return err
			}
			if !item.IsMap() {
				continue
			}
			cp, err := item.Copy()
			if err != nil {
				return err
			}
			cp.SetComments(item.Comments())
			if err := list.SetSliceIndex(i, cp); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *hclDecoder) decodeHCLBody(body *hclsyntax.Body) (*model.Value, []parsing.SourceEntry, error) {
	res := model.NewMapValue()
	entries := make([]parsing.SourceEntry, 0)

	for _, attr := range sortedAttributes(body.Attributes) {
		val, err := d.decodeHCLExpr(attr.Expr)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to decode attr %q: %w", attr.Name, err)
		}

		if err := res.SetMapKey(attr.Name, val); err != nil {
			return nil, nil, err
		}
		if d.comments {
			entries = append(entries, exprEntry(val, attr.SrcRange, attr.Expr))
		}
	}

	for _, block := range body.Blocks {
		blockVal, blockEntries, err := d.decodeHCLBlock(block, res)
		if err != nil {
			return nil, nil, err
		}
		if !d.comments {
			continue
		}
		openLine := block.OpenBraceRange.Start.Line
		entries = append(entries, parsing.SourceEntry{
			Value:      blockVal,
			Start:      pos(block.TypeRange.Start),
			End:        pos(block.CloseBraceRange.End),
			InlineLine: openLine,
			InnerStart: pos(block.Body.SrcRange.Start),
			InnerEnd:   pos(block.Body.SrcRange.End),
			Children: func(comments []parsing.SourceComment) {
				parsing.AttachSourceComments(blockEntries, comments, blockVal, nil, openLine)
			},
		})
	}

	return res, entries, nil
}

// sortedAttributes returns the attributes in the order they appear in the input.
// hclsyntax keeps them in a map, so ranging over it gives a random order.
func sortedAttributes(attrs hclsyntax.Attributes) []*hclsyntax.Attribute {
	res := make([]*hclsyntax.Attribute, 0, len(attrs))
	for _, attr := range attrs {
		res = append(res, attr)
	}
	slices.SortFunc(res, func(a, b *hclsyntax.Attribute) int {
		return cmp.Compare(a.SrcRange.Start.Byte, b.SrcRange.Start.Byte)
	})
	return res
}

// decodeHCLBlock decodes the block into res, and returns the value read from
// the block's body along with the entries within it.
func (d *hclDecoder) decodeHCLBlock(block *hclsyntax.Block, res *model.Value) (*model.Value, []parsing.SourceEntry, error) {
	key := block.Type
	v := res
	for _, label := range block.Labels {
		exists, err := v.MapKeyExists(key)
		if err != nil {
			return nil, nil, err
		}

		if exists {
			keyV, err := v.GetMapKey(key)
			if err != nil {
				return nil, nil, err
			}
			v = keyV
		} else {
			keyV := model.NewMapValue()
			if err := v.SetMapKey(key, keyV); err != nil {
				return nil, nil, err
			}
			v = keyV
		}

		key = label
	}

	body, entries, err := d.decodeHCLBody(block.Body)
	if err != nil {
		return nil, nil, err
	}

	exists, err := v.MapKeyExists(key)
	if err != nil {
		return nil, nil, err
	}
	if exists {
		keyV, err := v.GetMapKey(key)
		if err != nil {
			return nil, nil, err
		}

		switch keyV.Type() {
		case model.TypeSlice:
			if err := keyV.Append(body); err != nil {
				return nil, nil, err
			}
		case model.TypeMap:
			// Previous value was a map.
			// Create a new slice containing the previous map and the new map.
			// The previous map is moved rather than copied, so it keeps its comments.
			newKeyV := model.NewSliceValue()
			if err := newKeyV.Append(keyV); err != nil {
				return nil, nil, err
			}
			if err := newKeyV.Append(body); err != nil {
				return nil, nil, err
			}
			if err := v.SetMapKey(key, newKeyV); err != nil {
				return nil, nil, err
			}
			d.blockLists = append(d.blockLists, newKeyV)
		default:
			return nil, nil, fmt.Errorf("unexpected type: %s", keyV.Type())
		}
	} else {
		if d.alwaysReadLabelsToSlice {
			slice := model.NewSliceValue()
			if err := slice.Append(body); err != nil {
				return nil, nil, err
			}
			if err := v.SetMapKey(key, slice); err != nil {
				return nil, nil, err
			}
		} else {
			if err := v.SetMapKey(key, body); err != nil {
				return nil, nil, err
			}
		}
	}

	return body, entries, nil
}

func (r *hclReader) decodeHCLExpr(expr hcl.Expression) (*model.Value, error) {
	source := cty.Value{}
	_ = gohcl.DecodeExpression(expr, nil, &source)

	return r.decodeCtyValue(source)
}

func (r *hclReader) decodeCtyValue(source cty.Value) (res *model.Value, err error) {
	defer func() {
		r := recover()
		if r != nil {
			err = fmt.Errorf("failed to decode: %v", r)
			return
		}
	}()
	if source.IsNull() {
		return model.NewNullValue(), nil
	}

	sourceT := source.Type()
	if sourceT.HasDynamicTypes() {
		// TODO : Handle DynamicPseudoType.
		// I haben't found a clear way to do this.
		return model.NewNullValue(), nil
	}
	switch {
	case sourceT.IsListType(), sourceT.IsTupleType():
		res = model.NewSliceValue()
		it := source.ElementIterator()
		for it.Next() {
			k, v := it.Element()
			// We don't need the index as they should be in order.
			// Just validates the key is correct.
			_, _ = k.AsBigFloat().Float64()

			val, err := r.decodeCtyValue(v)
			if err != nil {
				return nil, fmt.Errorf("failed to decode tuple value: %w", err)
			}

			if err := res.Append(val); err != nil {
				return nil, err
			}
		}
		return res, nil
	case sourceT.IsMapType(), sourceT.IsObjectType(), sourceT.IsSetType():
		v := model.NewMapValue()
		it := source.ElementIterator()
		for it.Next() {
			k, el := it.Element()
			if k.Type() != cty.String {
				return nil, fmt.Errorf("object key must be a string")
			}
			kStr := k.AsString()

			elVal, err := r.decodeCtyValue(el)
			if err != nil {
				return nil, fmt.Errorf("failed to decode object value: %w", err)
			}

			if err := v.SetMapKey(kStr, elVal); err != nil {
				return nil, err
			}
		}
		return v, nil
	case sourceT.IsPrimitiveType():
		switch sourceT {
		case cty.String:
			v := source.AsString()
			return model.NewStringValue(v), nil
		case cty.Bool:
			v := source.True()
			return model.NewBoolValue(v), nil
		case cty.Number:
			v := source.AsBigFloat()
			f64, _ := v.Float64()
			if v.IsInt() {
				return model.NewIntValue(int64(f64)), nil
			}
			return model.NewFloatValue(f64), nil
		default:
			return nil, fmt.Errorf("unhandled primitive type %q", source.Type())
		}
	default:
		return nil, fmt.Errorf("unsupported type: %s", sourceT.FriendlyName())
	}
}
