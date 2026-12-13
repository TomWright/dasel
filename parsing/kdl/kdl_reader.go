package kdl

import (
	"fmt"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/kdl/internal"
)

var _ parsing.Reader = (*kdlReader)(nil)

func newKDLReader(_ parsing.ReaderOptions) (parsing.Reader, error) {
	return &kdlReader{}, nil
}

type kdlReader struct{}

func (r *kdlReader) Read(data []byte) (*model.Value, error) {
	doc, err := internal.Parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("kdl: parse error: %w", err)
	}
	res, entries, err := nodesToValue(doc.Nodes)
	if err != nil {
		return nil, err
	}
	res.MarkAsDocument()
	parsing.AttachSourceComments(entries, sourceComments(doc.Comments), res, res, -1)
	return res, nil
}

// sourceComments converts KDL comments for attaching to values.
func sourceComments(comments []internal.Comment) []parsing.SourceComment {
	res := make([]parsing.SourceComment, 0, len(comments))
	for _, c := range comments {
		sc := parsing.SourceComment{
			Lines:  []string{parsing.StripCommentMarker(c.Text, "//")},
			Pos:    sourcePos(c.Pos),
			Inline: c.Inline,
		}
		if strings.HasPrefix(c.Text, "/*") {
			sc.Lines = parsing.BlockCommentLines(c.Text)
			// It can end lines after its last line of text, as when its
			// markers are on lines of their own.
			sc.EndLine = c.Pos.Line + strings.Count(c.Text, "\n")
		}
		res = append(res, sc)
	}
	return res
}

func sourcePos(p internal.Pos) parsing.SourcePos {
	return parsing.SourcePos{Line: p.Line, Col: p.Col}
}

// nodesToValue converts a list of KDL nodes into a model.Value map.
// Duplicate node names at the same level are promoted to slices.
// It also returns the value read from each node, with where the node was
// written, so comments can be attached to them.
func nodesToValue(nodes []*internal.Node) (*model.Value, []parsing.SourceEntry, error) {
	result := model.NewMapValue()
	seen := make(map[string]int) // tracks how many times a name appears
	entries := make([]parsing.SourceEntry, 0, len(nodes))

	for _, node := range nodes {
		val, childEntries, err := nodeToValue(node)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, nodeEntry(node, val, childEntries))

		count := seen[node.Name]
		seen[node.Name] = count + 1

		switch count {
		case 0:
			// First time seeing this name
			if err := result.SetMapKey(node.Name, val); err != nil {
				return nil, nil, err
			}
		case 1:
			// Second time — promote existing value to slice
			existing, err := result.GetMapKey(node.Name)
			if err != nil {
				return nil, nil, err
			}
			slice := model.NewSliceValue()
			if err := slice.Append(existing); err != nil {
				return nil, nil, err
			}
			if err := slice.Append(val); err != nil {
				return nil, nil, err
			}
			if err := result.SetMapKey(node.Name, slice); err != nil {
				return nil, nil, err
			}
		default:
			// Third+ time — append to existing slice
			existing, err := result.GetMapKey(node.Name)
			if err != nil {
				return nil, nil, err
			}
			if err := existing.Append(val); err != nil {
				return nil, nil, err
			}
		}
	}

	return result, entries, nil
}

// nodeEntry returns the entry for the value read from a node.
func nodeEntry(node *internal.Node, val *model.Value, childEntries []parsing.SourceEntry) parsing.SourceEntry {
	e := parsing.SourceEntry{
		Value:      val,
		Start:      sourcePos(node.Start),
		End:        sourcePos(node.End),
		InlineLine: node.End.Line,
	}
	if node.HasChildrenBlock {
		openLine := node.ChildrenStart.Line
		// A comment after the opening brace is the node's inline comment.
		e.InlineLine = openLine
		e.InnerStart = sourcePos(node.ChildrenStart)
		e.InnerEnd = sourcePos(node.ChildrenEnd)
		e.Children = func(comments []parsing.SourceComment) {
			parsing.AttachSourceComments(childEntries, comments, val, nil, openLine)
		}
	}
	return e
}

// nodeToValue converts a single KDL node to a model.Value, and returns the
// entries for the values read from its children.
func nodeToValue(node *internal.Node) (*model.Value, []parsing.SourceEntry, error) {
	hasArgs := len(node.Arguments) > 0
	hasProps := len(node.Properties) > 0
	hasChildren := len(node.Children) > 0

	// Node with no args, no props, no children → null
	if !hasArgs && !hasProps && !hasChildren {
		return model.NewNullValue(), nil, nil
	}

	// Node with single argument, no properties, no children → scalar
	if len(node.Arguments) == 1 && !hasProps && !hasChildren {
		v, err := kdlValueToModelValue(node.Arguments[0])
		return v, nil, err
	}

	// Otherwise, build a map
	result := model.NewMapValue()

	// Multiple args → $args key
	if hasArgs {
		if len(node.Arguments) == 1 && (hasProps || hasChildren) {
			// Single arg with props/children: still use $args
			argsSlice := model.NewSliceValue()
			v, err := kdlValueToModelValue(node.Arguments[0])
			if err != nil {
				return nil, nil, err
			}
			if err := argsSlice.Append(v); err != nil {
				return nil, nil, err
			}
			if err := result.SetMapKey("$args", argsSlice); err != nil {
				return nil, nil, err
			}
		} else if len(node.Arguments) > 1 {
			argsSlice := model.NewSliceValue()
			for _, arg := range node.Arguments {
				v, err := kdlValueToModelValue(arg)
				if err != nil {
					return nil, nil, err
				}
				if err := argsSlice.Append(v); err != nil {
					return nil, nil, err
				}
			}
			if err := result.SetMapKey("$args", argsSlice); err != nil {
				return nil, nil, err
			}
		}
	}

	// Properties become keys
	for _, prop := range node.Properties {
		v, err := kdlValueToModelValue(prop.Value)
		if err != nil {
			return nil, nil, err
		}
		if err := result.SetMapKey(prop.Key, v); err != nil {
			return nil, nil, err
		}
	}

	// Children are merged into the map
	var childEntries []parsing.SourceEntry
	if hasChildren {
		childMap, entries, err := nodesToValue(node.Children)
		if err != nil {
			return nil, nil, err
		}
		childEntries = entries
		// Merge child keys into result
		if err := childMap.RangeMap(func(key string, val *model.Value) error {
			return result.SetMapKey(key, val)
		}); err != nil {
			return nil, nil, err
		}
	}

	return result, childEntries, nil
}

func kdlValueToModelValue(v *internal.Value) (*model.Value, error) {
	switch val := v.Value.(type) {
	case string:
		return model.NewStringValue(val), nil
	case int64:
		return model.NewIntValue(val), nil
	case float64:
		return model.NewFloatValue(val), nil
	case bool:
		return model.NewBoolValue(val), nil
	case nil:
		return model.NewNullValue(), nil
	default:
		return nil, fmt.Errorf("kdl: unsupported value type %T", val)
	}
}
