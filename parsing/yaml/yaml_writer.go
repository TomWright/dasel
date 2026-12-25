package yaml

import (
	"fmt"
	"math"
	"regexp"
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
	return yaml.Marshal(res)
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
		} else if isYAML11NonString(v) {
			res.Style = yaml.DoubleQuotedStyle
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
			// The style of a key isn't kept when reading, so quoting keys such
			// as on would also change YAML documents that have them plain.
			marshalledKey.Style = 0
			marshalledVal, err := valNode.ToNode()
			if err != nil {
				return err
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

var yaml11Base60 = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?$`)

// isYAML11NonString returns true if a YAML 1.1 parser would load the plain
// scalar s as a bool (e.g. no) or a base 60 number (e.g. 12:30:00).
// They are strings in YAML 1.2, so go-yaml leaves them plain when writing a
// node. It quotes the same values when marshalling a Go string.
func isYAML11NonString(s string) bool {
	switch s {
	case "y", "Y", "yes", "Yes", "YES", "on", "On", "ON",
		"n", "N", "no", "No", "NO", "off", "Off", "OFF":
		return true
	}
	return strings.Contains(s, ":") && yaml11Base60.MatchString(s)
}

func (yv *yamlValue) MarshalYAML() (any, error) {
	res, err := yv.ToNode()
	if err != nil {
		return nil, err
	}
	return res, nil
}
