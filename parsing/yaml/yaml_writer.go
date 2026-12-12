package yaml

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"go.yaml.in/yaml/v4"
)

var _ parsing.Writer = (*yamlWriter)(nil)

func newYAMLWriter(options parsing.WriterOptions) (parsing.Writer, error) {
	return &yamlWriter{options: options}, nil
}

type yamlWriter struct {
	options parsing.WriterOptions
}

func (j *yamlWriter) Separator() []byte {
	return []byte("---\n")
}

// Write writes a value to a byte slice.
func (j *yamlWriter) Write(value *model.Value) ([]byte, error) {
	yv := &yamlValue{value: value, compact: j.options.Compact}
	res, err := yv.ToNode()
	if err != nil {
		return nil, err
	}
	if !j.options.Compact {
		c := value.DocumentComments()
		// go-yaml does not write the line comment of a block style map or
		// slice at the root, so it goes on the line before instead.
		if !onOneLine(res) && c.Inline != "" {
			c.Before = append(slices.Clone(c.Before), c.Inline)
			c.Inline = ""
		}
		res.LineComment = commentText(c.Inline)
		res = &yaml.Node{
			Kind:        yaml.DocumentNode,
			Content:     []*yaml.Node{res},
			HeadComment: commentBlock(c.Before),
			FootComment: commentBlock(c.After),
		}
	}
	return yaml.Marshal(res)
}

// commentText returns a comment line with its # marker.
func commentText(line string) string {
	if line == "" {
		return ""
	}
	return parsing.CommentLine("#", parsing.InlineCommentText(line))
}

// commentBlock returns the comment lines as a go-yaml comment.
func commentBlock(lines []string) string {
	lines = parsing.CommentLines(lines)
	res := make([]string, len(lines))
	for i, l := range lines {
		res[i] = strings.TrimRight(parsing.CommentLine("#", l), " ")
	}
	return strings.Join(res, "\n")
}

func (yv *yamlValue) ToNode() (*yaml.Node, error) {
	res := &yaml.Node{}

	// TODO : Handle yaml aliases.
	//yamlAlias, ok := yv.value.Metadata["yaml-alias"].(string)
	//if ok {
	//res.Kind = yaml.AliasNode
	//res.Value = yamlAlias
	//return res, nil
	//}

	switch yv.value.Type() {
	case model.TypeString:
		v, err := yv.value.StringValue()
		if err != nil {
			return nil, err
		}
		res.Kind = yaml.ScalarNode
		res.Value = v
		res.Tag = "!!str"
		if styleVal, ok := yv.value.MetadataValue("yaml-style"); ok {
			if style, ok := styleVal.(yaml.Style); ok {
				res.Style = style
			}
		}
	case model.TypeBool:
		v, err := yv.value.BoolValue()
		if err != nil {
			return nil, err
		}
		res.Kind = yaml.ScalarNode
		res.Value = fmt.Sprintf("%t", v)
		res.Tag = "!!bool"
	case model.TypeInt:
		v, err := yv.value.IntValue()
		if err != nil {
			return nil, err
		}
		res.Kind = yaml.ScalarNode
		res.Value = fmt.Sprintf("%d", v)
		res.Tag = "!!int"
	case model.TypeFloat:
		v, err := yv.value.FloatValue()
		if err != nil {
			return nil, err
		}
		res.Kind = yaml.ScalarNode
		switch {
		case math.IsInf(v, 1):
			res.Value = ".inf"
		case math.IsInf(v, -1):
			res.Value = "-.inf"
		case math.IsNaN(v):
			res.Value = ".nan"
		default:
			res.Value = fmt.Sprintf("%g", v)
			// %g writes whole numbers without a decimal point, e.g. 72, which
			// resolves as an int. go-yaml drops the !!float tag in that case
			// rather than keeping it, so add .0 to keep the value a float.
			if !strings.ContainsAny(res.Value, ".eE") {
				res.Value += ".0"
			}
		}
		res.Tag = "!!float"
	case model.TypeMap:
		res.Kind = yaml.MappingNode
		if err := yv.value.RangeMap(func(key string, val *model.Value) error {
			keyNode := &yamlValue{value: model.NewStringValue(key), compact: yv.compact}
			valNode := &yamlValue{value: val, compact: yv.compact}

			marshalledKey, err := keyNode.ToNode()
			if err != nil {
				return err
			}
			marshalledVal, err := valNode.ToNode()
			if err != nil {
				return err
			}

			if !yv.compact {
				c := val.Comments()
				marshalledKey.HeadComment = commentBlock(c.Before)
				marshalledKey.FootComment = commentBlock(c.After)
				// go-yaml writes the line comment of a scalar, or of an empty
				// or flow style map or slice, after the value, and of any other
				// map or slice after the key.
				if onOneLine(marshalledVal) {
					marshalledVal.LineComment = commentText(c.Inline)
				} else {
					marshalledKey.LineComment = commentText(c.Inline)
				}
			}

			res.Content = append(res.Content, marshalledKey)
			res.Content = append(res.Content, marshalledVal)

			return nil
		}); err != nil {
			return nil, err
		}
	case model.TypeSlice:
		res.Kind = yaml.SequenceNode
		if err := yv.value.RangeSlice(func(i int, val *model.Value) error {
			valNode := &yamlValue{value: val, compact: yv.compact}
			marshalledVal, err := valNode.ToNode()
			if err != nil {
				return err
			}
			if !yv.compact {
				c := val.Comments()
				// go-yaml has nowhere to keep the line comment of a map or
				// slice in a sequence, and moves it to the next item, so it
				// goes on the line before the item instead.
				if !onOneLine(marshalledVal) && c.Inline != "" {
					c.Before = append(slices.Clone(c.Before), c.Inline)
					c.Inline = ""
				}
				marshalledVal.HeadComment = commentBlock(c.Before)
				marshalledVal.LineComment = commentText(c.Inline)
				// go-yaml writes the foot comment of a map or slice in a
				// sequence within the next item, so it goes after the last
				// entry within the item instead.
				addFootComment(marshalledVal, commentBlock(c.After))
			}
			res.Content = append(res.Content, marshalledVal)
			return nil
		}); err != nil {
			return nil, err
		}
	case model.TypeNull:
		res.Kind = yaml.ScalarNode
		res.Value = "null"
		res.Tag = "!!null"
	case model.TypeUnknown:
		return nil, fmt.Errorf("unknown type: %s", yv.value.Type())
	}

	if res.Kind == yaml.MappingNode || res.Kind == yaml.SequenceNode {
		style, _ := yv.value.MetadataValue("yaml-style")
		if yv.compact || style == yaml.FlowStyle {
			res.Style = yaml.FlowStyle
		}
	}

	return res, nil
}

// addFootComment adds a comment after a node in a sequence. The comment of a
// block style map goes after its last entry, and of a block style slice after
// its last item, as go-yaml can only keep a comment after those.
func addFootComment(n *yaml.Node, comment string) {
	if comment == "" {
		return
	}
	switch {
	case onOneLine(n):
	case n.Kind == yaml.MappingNode:
		n = n.Content[len(n.Content)-2]
	case n.Kind == yaml.SequenceNode:
		addFootComment(n.Content[len(n.Content)-1], comment)
		return
	}
	if n.FootComment != "" {
		comment = n.FootComment + "\n" + comment
	}
	n.FootComment = comment
}

// onOneLine returns true if a node is written on a single line: a scalar, or an
// empty or flow style map or slice.
func onOneLine(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode || len(n.Content) == 0 || n.Style&yaml.FlowStyle != 0
}

func (yv *yamlValue) MarshalYAML() (any, error) {
	res, err := yv.ToNode()
	if err != nil {
		return nil, err
	}
	return res, nil
}
