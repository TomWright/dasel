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

// ErrYamlNonScalarKey is returned when a mapping key is a map or a sequence.
var ErrYamlNonScalarKey = errors.New("cannot use a map or sequence as a yaml mapping key")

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
		if err := d.Decode(&unmarshalled); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		if unmarshalled == nil {
			expansionBudget := j.maxExpansionBudget
			unmarshalled = &yamlValue{
				node:              nil,
				value:             model.NewNullValue(),
				expansionDepth:    0,
				maxExpansionDepth: j.maxExpansionDepth,
				expansionBudget:   &expansionBudget,
			}
		}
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

			newVal := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newVal.UnmarshalYAML(val); err != nil {
				return err
			}

			keyNode, err := yv.scalarKey(key)
			if err != nil {
				return err
			}
			// Maps are keyed by string, so a key of another type, such as the
			// 200 of an OpenAPI response, is read as it is written.
			keyStr := keyNode.Value
			setPlainKey(res, keyStr, isPlainNonString(keyNode))

			if err := res.SetMapKey(keyStr, newVal.value); err != nil {
				return err
			}
		}
		yv.value = res
	case yaml.AliasNode:
		if err := yv.spendExpansionBudget(); err != nil {
			return err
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
			setPlainKey(res, key, isPlainKey(newVal.value, key))
			return res.SetMapKey(key, val)
		}); err != nil {
			return err
		}
	}
	return nil
}

// spendExpansionBudget takes one alias off the expansion budget.
func (yv *yamlValue) spendExpansionBudget() error {
	if yv.expansionBudget != nil {
		*yv.expansionBudget = *yv.expansionBudget - 1
		if *yv.expansionBudget < 0 {
			return ErrYamlExpansionBudgetExceeded
		}
	}
	return nil
}

// scalarKey returns the scalar node of a mapping key, which for an alias is the
// node it refers to.
func (yv *yamlValue) scalarKey(key *yaml.Node) (*yaml.Node, error) {
	node := key
	if key.Kind == yaml.AliasNode {
		if err := yv.spendExpansionBudget(); err != nil {
			return nil, err
		}
		node = key.Alias
	}
	if node.Kind != yaml.ScalarNode {
		return nil, fmt.Errorf("%w at line %d", ErrYamlNonScalarKey, key.Line)
	}
	return node, nil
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
