package yaml

import (
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"go.yaml.in/yaml/v4"
)

// YAML represents the YAML file format.
const YAML parsing.Format = "yaml"

func init() {
	parsing.RegisterReader(YAML, newYAMLReader)
	parsing.RegisterWriter(YAML, newYAMLWriter)
}

type yamlValue struct {
	node              *yaml.Node
	value             *model.Value
	compact           bool
	expansionDepth    int
	maxExpansionDepth int
	expansionBudget   *int
}

// plainKeysMetadata is the metadata key under which a map keeps the set of its
// keys that isPlainNonString is true for, such as 200 or true. They are written
// back without quotes, which would turn them into strings.
const plainKeysMetadata = "yaml-plain-keys"

// isPlainNonString returns true if a scalar is an int, float, bool or null
// written without quotes or a tag. An empty scalar is a null too, but go-yaml
// can only write an empty key with quotes. Dates are not included because they
// are read as strings, so date values are written with quotes as well.
func isPlainNonString(node *yaml.Node) bool {
	if node.Style != 0 || node.Value == "" {
		return false
	}
	switch node.ShortTag() {
	case "!!int", "!!float", "!!bool", "!!null":
		return true
	default:
		return false
	}
}

func isPlainKey(m *model.Value, key string) bool {
	val, _ := m.MetadataValue(plainKeysMetadata)
	keys, _ := val.(map[string]bool)
	return keys[key]
}

func setPlainKey(m *model.Value, key string, plain bool) {
	val, _ := m.MetadataValue(plainKeysMetadata)
	keys, _ := val.(map[string]bool)
	if !plain {
		delete(keys, key)
		return
	}
	if keys == nil {
		keys = make(map[string]bool)
		m.SetMetadataValue(plainKeysMetadata, keys)
	}
	keys[key] = true
}
