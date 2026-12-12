package yaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"go.yaml.in/yaml/v4"
)

var _ parsing.Reader = (*yamlReader)(nil)

func newYAMLReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &yamlReader{
		maxExpansionDepth:  maxExpansionDepth,
		maxExpansionBudget: maxExpansionBudget,
	}, nil
}

type yamlReader struct {
	maxExpansionDepth  int
	maxExpansionBudget int
}

// ErrYamlExpansionDepthExceeded is returned when the maximum expansion depth is exceeded.
var ErrYamlExpansionDepthExceeded = errors.New("yaml expansion depth exceeded")

// ErrYamlExpansionBudgetExceeded is returned when the maximum expansion budget is exceeded.
var ErrYamlExpansionBudgetExceeded = errors.New("yaml expansion budget exceeded")

// ErrYamlInvalidMergeValue is returned when the value of a merge key (<<) is not a map or a sequence of maps.
var ErrYamlInvalidMergeValue = errors.New("yaml merge value must be a map or a sequence of maps")

// ErrYamlDuplicateMergeKey is returned when a mapping has more than one merge key (<<).
// Merging several maps is written as a sequence, as in <<: [*a, *b].
var ErrYamlDuplicateMergeKey = errors.New("yaml mapping key \"<<\" already defined")

const maxExpansionDepth = 32
const maxExpansionBudget = 1000

// Read reads a value from a byte slice.
func (j *yamlReader) Read(data []byte) (*model.Value, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	res := make([]*yamlValue, 0)
	for {
		expansionBudget := j.maxExpansionBudget
		unmarshalled := &yamlValue{
			expansionDepth:    0,
			maxExpansionDepth: j.maxExpansionDepth,
			expansionBudget:   &expansionBudget,
		}
		var doc yaml.Node
		if err := d.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		root := &doc
		if doc.Kind == yaml.DocumentNode {
			if len(doc.Content) == 0 {
				root = nil
			} else {
				root = doc.Content[0]
			}
		}
		if root == nil {
			unmarshalled.value = model.NewNullValue()
		} else if err := unmarshalled.UnmarshalYAML(root); err != nil {
			return nil, err
		}
		if doc.Kind == yaml.DocumentNode {
			c := unmarshalled.value.Comments()
			c.Before = append(commentLines(doc.HeadComment), c.Before...)
			c.After = append(c.After, commentLines(doc.FootComment)...)
			if root != nil {
				c.Before = append(c.Before, commentLines(root.HeadComment)...)
				if c.Inline == "" {
					c.Inline = commentLine(root.LineComment)
				}
				c.After = append(commentLines(root.FootComment), c.After...)
			}
			unmarshalled.value.SetComments(c)
		}
		unmarshalled.value.MarkAsDocument()
		res = append(res, unmarshalled)
	}

	switch len(res) {
	case 0:
		return model.NewNullValue(), nil
	case 1:
		return res[0].value, nil
	default:
		slice := model.NewSliceValue()
		slice.MarkAsBranch()
		for _, v := range res {
			if v == nil {
				continue
			}
			if err := slice.Append(v.value); err != nil {
				return nil, err
			}
		}
		return slice, nil
	}
}

func (yv *yamlValue) UnmarshalYAML(value *yaml.Node) error {
	yv.node = value
	if yv.expansionDepth > yv.maxExpansionDepth {
		return ErrYamlExpansionDepthExceeded
	}
	switch value.Kind {
	case yaml.ScalarNode:
		switch value.Tag {
		case "!!bool":
			var b bool
			if err := value.Decode(&b); err != nil {
				// Accept the YAML 1.1 spellings (yes/no/on/off) when the value
				// is explicitly tagged !!bool, as documents written for YAML 1.1
				// parsers commonly use them.
				yaml11, ok := parseYAML11Bool(value.Value)
				if !ok {
					return err
				}
				b = yaml11
			}
			yv.value = model.NewBoolValue(b)
		case "!!int":
			i, err := parseYAMLInt(value.Value)
			if err != nil {
				return err
			}
			yv.value = model.NewIntValue(i)
		case "!!float":
			var f float64
			if err := value.Decode(&f); err != nil {
				// Older versions of dasel wrote infinity and NaN as
				// "!!float +Inf", "!!float -Inf" and "!!float NaN", which the
				// YAML library rejects. Fall back to strconv.ParseFloat so
				// those documents stay readable.
				parsed, parseErr := strconv.ParseFloat(value.Value, 64)
				if parseErr != nil {
					return err
				}
				f = parsed
			}
			yv.value = model.NewFloatValue(f)
		case "!!null":
			yv.value = model.NewNullValue()
		case "!!str":
			yv.value = model.NewStringValue(value.Value)
			if value.Style != 0 {
				yv.value.SetMetadataValue("yaml-style", value.Style)
			}
		default:
			yv.value = model.NewStringValue(value.Value)
			if value.Style != 0 {
				yv.value.SetMetadataValue("yaml-style", value.Style)
			}
		}
	case yaml.DocumentNode:
		yv.value = model.NewNullValue()
	case yaml.SequenceNode:
		res := model.NewSliceValue()
		for _, item := range value.Content {
			newItem := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newItem.UnmarshalYAML(item); err != nil {
				return err
			}
			newItem.value.SetComments(nodeComments(item))
			if err := res.Append(newItem.value); err != nil {
				return err
			}
		}
		yv.value = res
	case yaml.MappingNode:
		res := model.NewMapValue()
		mergeLine := 0
		for i := 0; i < len(value.Content); i += 2 {
			key := value.Content[i]
			val := value.Content[i+1]

			if key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge" {
				// go-yaml rejects a second merge key in the same mapping too.
				if mergeLine != 0 {
					return fmt.Errorf("%w at line %d (duplicate at line %d)", ErrYamlDuplicateMergeKey, mergeLine, key.Line)
				}
				mergeLine = key.Line
				if err := yv.mergeInto(res, val); err != nil {
					return err
				}
				continue
			}

			newKey := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newKey.UnmarshalYAML(key); err != nil {
				return err
			}

			newVal := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newVal.UnmarshalYAML(val); err != nil {
				return err
			}

			keyStr, err := newKey.value.StringValue()
			if err != nil {
				return fmt.Errorf("keys are expected to be strings: %w", err)
			}

			newVal.value.SetComments(mergeComments(nodeComments(key), nodeComments(val)))

			if err := res.SetMapKey(keyStr, newVal.value); err != nil {
				return err
			}
		}
		yv.value = res
	case yaml.AliasNode:
		if yv.expansionBudget != nil {
			*yv.expansionBudget = *yv.expansionBudget - 1
			if *yv.expansionBudget < 0 {
				return ErrYamlExpansionBudgetExceeded
			}
		}
		newVal := &yamlValue{
			expansionDepth:    yv.expansionDepth + 1,
			maxExpansionDepth: yv.maxExpansionDepth,
			expansionBudget:   yv.expansionBudget,
		}
		if err := newVal.UnmarshalYAML(value.Alias); err != nil {
			return err
		}
		yv.value = newVal.value
		yv.value.SetMetadataValue("yaml-alias", value.Value)
	}
	if value.Style&yaml.FlowStyle != 0 && (value.Kind == yaml.MappingNode || value.Kind == yaml.SequenceNode) {
		yv.value.SetMetadataValue("yaml-style", yaml.FlowStyle)
	}
	return nil
}

// mergeInto copies the keys of a merge key's (<<) value into res.
// The value must be a map, an alias to a map, or a sequence of those.
// A key that is already in res is not replaced, so explicit keys written before
// the merge key and keys from earlier maps in a sequence win. Explicit keys written
// after the merge key replace merged keys when they are set.
// See https://yaml.org/type/merge.html.
func (yv *yamlValue) mergeInto(res *model.Value, node *yaml.Node) error {
	sources := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		sources = node.Content
	}

	for _, source := range sources {
		newVal := &yamlValue{
			expansionDepth:    yv.expansionDepth,
			maxExpansionDepth: yv.maxExpansionDepth,
			expansionBudget:   yv.expansionBudget,
		}
		if err := newVal.UnmarshalYAML(source); err != nil {
			return err
		}
		if !newVal.value.IsMap() {
			return fmt.Errorf("%w: got %s", ErrYamlInvalidMergeValue, newVal.value.Type())
		}

		if err := newVal.value.RangeMap(func(key string, val *model.Value) error {
			exists, err := res.MapKeyExists(key)
			if err != nil {
				return err
			}
			if exists {
				return nil
			}
			return res.SetMapKey(key, val)
		}); err != nil {
			return err
		}
	}
	return nil
}

// parseYAML11Bool parses the YAML 1.1 boolean spellings yes, no, on and off,
// case-insensitively. The second return value is false if s is not one of them.
func parseYAML11Bool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "yes", "on":
		return true, true
	case "no", "off":
		return false, true
	default:
		return false, false
	}
}

func parseYAMLInt(s string) (int64, error) {
	// Strip leading sign for prefix detection.
	clean := s
	if len(clean) > 0 && (clean[0] == '+' || clean[0] == '-') {
		clean = clean[1:]
	}

	switch {
	case strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X"):
		return strconv.ParseInt(s, 0, 64)
	case strings.HasPrefix(clean, "0o") || strings.HasPrefix(clean, "0O"):
		return strconv.ParseInt(s, 0, 64)
	case strings.HasPrefix(clean, "0b") || strings.HasPrefix(clean, "0B"):
		return strconv.ParseInt(s, 0, 64)
	default:
		// YAML 1.2 allows underscores in decimal integers (e.g. 1_000).
		// strconv.ParseInt with base 10 does not support underscores,
		// so we strip them before parsing.
		return strconv.ParseInt(strings.ReplaceAll(s, "_", ""), 10, 64)
	}
}

// commentLines splits a go-yaml comment into its lines, without the # markers.
func commentLines(comment string) []string {
	if comment == "" {
		return nil
	}
	res := make([]string, 0)
	for _, line := range strings.Split(comment, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		res = append(res, commentLine(line))
	}
	return res
}

// commentLine returns a single comment line without its # marker.
func commentLine(comment string) string {
	comment = strings.TrimPrefix(strings.TrimSpace(comment), "#")
	return strings.TrimPrefix(comment, " ")
}

// nodeComments returns the comments go-yaml attached to the node.
func nodeComments(n *yaml.Node) model.Comments {
	return model.Comments{
		Before: commentLines(n.HeadComment),
		Inline: commentLine(n.LineComment),
		After:  commentLines(n.FootComment),
	}
}

// mergeComments combines the comments of a mapping key and its value.
// go-yaml puts the comments around an entry on the key, except the line
// comment of a scalar, which it puts on the value.
func mergeComments(key, val model.Comments) model.Comments {
	res := model.Comments{
		Before: append(key.Before, val.Before...),
		Inline: val.Inline,
		After:  append(key.After, val.After...),
	}
	if res.Inline == "" {
		res.Inline = key.Inline
	}
	return res
}
