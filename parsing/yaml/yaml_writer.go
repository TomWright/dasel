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
	yv := &yamlValue{value: value, compact: j.options.Compact, stripComments: j.options.StripComments}
	res, err := yv.ToNode()
	if err != nil {
		return nil, err
	}
	if !j.options.Compact && !j.options.StripComments {
		c := value.DocumentComments()
		// go-yaml does not write the line comment of a block style map or
		// slice at the root, so it goes on the line before instead.
		if !onOneLine(res) && c.Inline != "" {
			c.Before = append(slices.Clone(c.Before), c.Inline)
			c.Inline = ""
		}
		res.LineComment = commentText(c.Inline)
		head := joinComments(commentBlock(c.Before), res.HeadComment)
		res.HeadComment = ""
		res = &yaml.Node{
			Kind:        yaml.DocumentNode,
			Content:     []*yaml.Node{res},
			HeadComment: head,
			FootComment: commentBlock(c.After),
		}
		quoteKeptLineBreaksBeforeComments(res)
	}
	return yaml.Marshal(res)
}

// quoteKeptLineBreaksBeforeComments quotes a string at the end of a document
// that ends in more than one line break when comments are written after it.
// go-yaml writes it as a block scalar keeping its line breaks, such as |+,
// and a blank line before the comments, which would be read as one more line
// break of the string.
func quoteKeptLineBreaksBeforeComments(doc *yaml.Node) {
	comments := false
	n := doc
	for {
		if n.FootComment != "" {
			comments = true
		}
		if n.Kind == yaml.MappingNode && len(n.Content) >= 2 && n.Content[len(n.Content)-2].FootComment != "" {
			comments = true
		}
		if n.Kind == yaml.AliasNode || len(n.Content) == 0 {
			break
		}
		n = n.Content[len(n.Content)-1]
	}
	if !comments || n.Kind != yaml.ScalarNode || n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		return
	}
	if n.Value == "\n" || strings.HasSuffix(n.Value, "\n\n") {
		n.Style = yaml.DoubleQuotedStyle
	}
}

// commentText returns a comment line with its # marker.
func commentText(line string) string {
	if line == "" {
		return ""
	}
	return parsing.CommentLine("#", yamlCommentText(parsing.InlineCommentText(line)))
}

// commentBlock returns the comment lines as a go-yaml comment.
func commentBlock(lines []string) string {
	lines = parsing.CommentLines(lines)
	res := make([]string, len(lines))
	for i, l := range lines {
		res[i] = strings.TrimRight(parsing.CommentLine("#", yamlCommentText(l)), " ")
	}
	return strings.Join(res, "\n")
}

// yamlCommentText returns a comment line with the characters YAML can't hold
// in a comment escaped: those that aren't printable, and those go-yaml reads
// as a line break or a byte order mark.
func yamlCommentText(text string) string {
	return parsing.EscapeCommentCharacters(text, func(r rune) bool {
		switch {
		case r == '\t', r >= 0x20 && r <= 0x7E:
			return true
		case r >= 0xA0 && r <= 0xD7FF:
			return r != 0x2028 && r != 0x2029
		case r >= 0xE000 && r <= 0xFFFD:
			return r != 0xFEFF
		}
		return r >= 0x10000
	})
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
			keyNode := &yamlValue{value: model.NewStringValue(key), compact: yv.compact, stripComments: yv.stripComments}
			valNode := &yamlValue{value: val, compact: yv.compact, stripComments: yv.stripComments}

			marshalledKey, err := keyNode.ToNode()
			if err != nil {
				return err
			}
			marshalledVal, err := valNode.ToNode()
			if err != nil {
				return err
			}

			if !yv.compact && !yv.stripComments {
				c := val.Comments()
				marshalledKey.HeadComment = joinComments(commentBlock(c.Before), marshalledVal.HeadComment)
				marshalledVal.HeadComment = ""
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
			valNode := &yamlValue{value: val, compact: yv.compact, stripComments: yv.stripComments}
			marshalledVal, err := valNode.ToNode()
			if err != nil {
				return err
			}
			if !yv.compact && !yv.stripComments {
				c := val.Comments()
				// go-yaml has nowhere to keep the line comment of a map or
				// slice in a sequence, and moves it to the next item, so it
				// goes on the line before the item instead.
				if !onOneLine(marshalledVal) && c.Inline != "" {
					c.Before = append(slices.Clone(c.Before), c.Inline)
					c.Inline = ""
				}
				marshalledVal.HeadComment = joinComments(commentBlock(c.Before), marshalledVal.HeadComment)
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
			// The entry holding res writes these before its line.
			res.HeadComment = joinComments(takeFlowComments(res)...)
		}
	}

	return res, nil
}

// takeFlowComments removes and returns the comments within a flow style map
// or slice, which go-yaml can't always write there: comments on lines of their
// own break the flow style map or slice that holds them, and after a comment at
// the end of a line go-yaml writes a closing } at the start of the next line,
// which can end the block that holds it.
func takeFlowComments(n *yaml.Node) []string {
	res := make([]string, 0)
	for _, c := range n.Content {
		res = append(res, c.HeadComment, c.LineComment, c.FootComment)
		c.HeadComment, c.LineComment, c.FootComment = "", "", ""
		res = append(res, takeFlowComments(c)...)
	}
	return res
}

// joinComments joins go-yaml comments, leaving out empty ones.
func joinComments(comments ...string) string {
	res := make([]string, 0, len(comments))
	for _, c := range comments {
		if c != "" {
			res = append(res, c)
		}
	}
	return strings.Join(res, "\n")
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
