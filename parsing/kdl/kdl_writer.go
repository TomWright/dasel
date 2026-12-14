package kdl

import (
	"fmt"
	"slices"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/kdl/internal"
)

var _ parsing.Writer = (*kdlWriter)(nil)

func newKDLWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	return &kdlWriter{options: options}, nil
}

type kdlWriter struct {
	options parsing.WriterOptions
}

func (w *kdlWriter) Write(value *model.Value) ([]byte, error) {
	// Compact output has no comments.
	c := &nodeConverter{comments: !w.options.Compact && !w.options.StripComments}
	doc, err := c.document(value)
	if err != nil {
		return nil, fmt.Errorf("kdl: %w", err)
	}

	opts := internal.DefaultGenerateOptions()
	opts.Compact = w.options.Compact
	if w.options.Indent != "" {
		opts.Indent = w.options.Indent
	}
	if v, ok := w.options.Ext["kdl-version"]; ok {
		switch v {
		case "1":
			opts.Version = internal.Version1
		case "2":
			opts.Version = internal.Version2
		default:
			return nil, fmt.Errorf("kdl: unsupported output version %q (use 1 or 2)", v)
		}
	}

	result, err := internal.GenerateString(doc, opts)
	if err != nil {
		return nil, fmt.Errorf("kdl: %w", err)
	}

	return []byte(result), nil
}

// nodeConverter converts values to KDL nodes.
type nodeConverter struct {
	// comments is true if comments are written.
	comments bool
}

// entryComments returns the comments of a value within the document being written.
func (c *nodeConverter) entryComments(v *model.Value) model.Comments {
	if !c.comments {
		return model.Comments{}
	}
	return kdlComments(v.Comments())
}

// kdlComments returns comments with the code points KDL doesn't allow in a
// document, and those it reads as a line break, escaped.
func kdlComments(c model.Comments) model.Comments {
	keep := func(r rune) bool {
		switch {
		case r == '\t', r == '\n', r == '\r':
			return true
		case r < 0x20, r == 0x7F, r == 0x85, r == 0x2028, r == 0x2029, r == 0xFEFF,
			r >= 0x200E && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return false
		}
		return true
	}
	escape := func(lines []string) []string {
		res := make([]string, len(lines))
		for i, l := range lines {
			res[i] = parsing.EscapeCommentCharacters(l, keep)
		}
		return res
	}
	return model.Comments{
		Before: escape(c.Before),
		Inline: parsing.EscapeCommentCharacters(c.Inline, keep),
		After:  escape(c.After),
	}
}

func (c *nodeConverter) document(value *model.Value) (*internal.Document, error) {
	var dc model.Comments
	if c.comments {
		// Only a document's own comments are written around it, not those
		// of a value selected from within one.
		dc = kdlComments(value.DocumentComments())
	}

	if value.Type() != model.TypeMap {
		// Non-map root: wrap as a single node
		node, err := c.node("root", value, dc)
		if err != nil {
			return nil, err
		}
		return &internal.Document{Nodes: []*internal.Node{node}}, nil
	}

	nodes, err := c.mapToNodes(value)
	if err != nil {
		return nil, err
	}
	// The document has no line of its own for an inline comment.
	dc = parsing.InlineCommentBefore(dc)
	return &internal.Document{
		Nodes:          nodes,
		CommentsBefore: dc.Before,
		CommentsAfter:  dc.After,
	}, nil
}

func (c *nodeConverter) mapToNodes(value *model.Value) ([]*internal.Node, error) {
	kvs, err := value.MapKeyValues()
	if err != nil {
		return nil, err
	}

	var nodes []*internal.Node
	for _, kv := range kvs {
		if kv.Value.Type() == model.TypeSlice {
			// Slice → duplicate nodes with the same name
			sliceNodes, err := c.sliceToNodes(kv.Key, kv.Value)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, sliceNodes...)
		} else {
			node, err := c.node(kv.Key, kv.Value, c.entryComments(kv.Value))
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

func (c *nodeConverter) sliceToNodes(name string, value *model.Value) ([]*internal.Node, error) {
	length, err := value.SliceLen()
	if err != nil {
		return nil, err
	}

	var nodes []*internal.Node
	for i := 0; i < length; i++ {
		elem, err := value.GetSliceIndex(i)
		if err != nil {
			return nil, err
		}
		node, err := c.node(name, elem, c.entryComments(elem))
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	// The slice's own comments go before its first node and after its last.
	if sc := c.entryComments(value); len(nodes) > 0 && !sc.IsEmpty() {
		first, last := nodes[0], nodes[len(nodes)-1]
		before := slices.Clone(sc.Before)
		switch {
		case first.CommentInline == "":
			first.CommentInline = sc.Inline
		case sc.Inline != "":
			// The first node has an inline comment of its own, so the
			// slice's goes on the line before it.
			before = append(before, sc.Inline)
		}
		first.CommentsBefore = append(before, first.CommentsBefore...)
		last.CommentsAfter = append(slices.Clone(last.CommentsAfter), sc.After...)
	}
	return nodes, nil
}

// node returns the node for a value, with the given comments written around it.
func (c *nodeConverter) node(name string, value *model.Value, comments model.Comments) (*internal.Node, error) {
	node := &internal.Node{
		Name:           name,
		CommentsBefore: comments.Before,
		CommentInline:  comments.Inline,
		CommentsAfter:  comments.After,
	}

	switch value.Type() {
	case model.TypeString:
		s, err := value.StringValue()
		if err != nil {
			return nil, err
		}
		node.Arguments = append(node.Arguments, &internal.Value{Value: s})

	case model.TypeInt:
		n, err := value.IntValue()
		if err != nil {
			return nil, err
		}
		node.Arguments = append(node.Arguments, &internal.Value{Value: n})

	case model.TypeFloat:
		f, err := value.FloatValue()
		if err != nil {
			return nil, err
		}
		node.Arguments = append(node.Arguments, &internal.Value{Value: f})

	case model.TypeBool:
		b, err := value.BoolValue()
		if err != nil {
			return nil, err
		}
		node.Arguments = append(node.Arguments, &internal.Value{Value: b})

	case model.TypeNull:
		// Node with no args/props/children represents null

	case model.TypeMap:
		// Check for $args key
		kvs, err := value.MapKeyValues()
		if err != nil {
			return nil, err
		}

		// scalarChildren is true once a scalar is written as a child node.
		scalarChildren := false
		var childNodes []*internal.Node
		for _, kv := range kvs {
			if kv.Key == "$args" {
				// $args → node arguments
				if kv.Value.Type() == model.TypeSlice {
					length, err := kv.Value.SliceLen()
					if err != nil {
						return nil, err
					}
					for i := 0; i < length; i++ {
						elem, err := kv.Value.GetSliceIndex(i)
						if err != nil {
							return nil, err
						}
						kdlVal, err := modelToKDLValue(elem)
						if err != nil {
							return nil, err
						}
						node.Arguments = append(node.Arguments, kdlVal)
					}
				}
				continue
			}

			// Scalar values → properties, complex values → children.
			// A scalar with comments is written as a child node, which is
			// read back the same way, so that its comments have somewhere to
			// go. Properties are read back before children, so the scalars
			// after it are written as child nodes too, to keep their order.
			if isScalarType(kv.Value.Type()) {
				if !c.entryComments(kv.Value).IsEmpty() {
					scalarChildren = true
				}
				if !scalarChildren {
					kdlVal, err := modelToKDLValue(kv.Value)
					if err != nil {
						return nil, err
					}
					node.Properties = append(node.Properties, &internal.Property{
						Key:   kv.Key,
						Value: kdlVal,
					})
					continue
				}
			}

			// Map or slice value, or a scalar written as a child → child nodes
			if kv.Value.Type() == model.TypeSlice {
				sliceNodes, err := c.sliceToNodes(kv.Key, kv.Value)
				if err != nil {
					return nil, err
				}
				childNodes = append(childNodes, sliceNodes...)
			} else {
				childNode, err := c.node(kv.Key, kv.Value, c.entryComments(kv.Value))
				if err != nil {
					return nil, err
				}
				childNodes = append(childNodes, childNode)
			}
		}

		if len(childNodes) > 0 {
			node.Children = childNodes
		}

	case model.TypeSlice:
		// Slice as direct value → arguments
		length, err := value.SliceLen()
		if err != nil {
			return nil, err
		}
		for i := 0; i < length; i++ {
			elem, err := value.GetSliceIndex(i)
			if err != nil {
				return nil, err
			}
			kdlVal, err := modelToKDLValue(elem)
			if err != nil {
				return nil, err
			}
			node.Arguments = append(node.Arguments, kdlVal)
		}
	}

	return node, nil
}

func modelToKDLValue(value *model.Value) (*internal.Value, error) {
	switch value.Type() {
	case model.TypeString:
		s, err := value.StringValue()
		if err != nil {
			return nil, err
		}
		return &internal.Value{Value: s}, nil
	case model.TypeInt:
		n, err := value.IntValue()
		if err != nil {
			return nil, err
		}
		return &internal.Value{Value: n}, nil
	case model.TypeFloat:
		f, err := value.FloatValue()
		if err != nil {
			return nil, err
		}
		return &internal.Value{Value: f}, nil
	case model.TypeBool:
		b, err := value.BoolValue()
		if err != nil {
			return nil, err
		}
		return &internal.Value{Value: b}, nil
	case model.TypeNull:
		return &internal.Value{Value: nil}, nil
	default:
		return nil, fmt.Errorf("cannot convert %s to KDL value", value.Type())
	}
}

func isScalarType(t model.Type) bool {
	switch t {
	case model.TypeString, model.TypeInt, model.TypeFloat, model.TypeBool, model.TypeNull:
		return true
	}
	return false
}
