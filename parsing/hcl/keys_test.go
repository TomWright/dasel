package hcl_test

import (
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

// Attribute and block names must be identifiers. A map key such as "a b" used
// to be written unquoted in a block, which HCL can't read back.
func TestHCLWriter_NonIdentifierKeys(t *testing.T) {
	// a-b is a valid identifier, so it stays in a block.
	keys := []string{"a b", "a.b", "a-b", "1a", "-a", ""}

	placements := map[string]func(t *testing.T, key string) *model.Value{
		"in a block": func(t *testing.T, key string) *model.Value {
			return hclTestMap(t, "m", hclTestMap(t, key, model.NewIntValue(1), "c", model.NewIntValue(2)))
		},
		"in a nested block": func(t *testing.T, key string) *model.Value {
			return hclTestMap(t, "x", hclTestMap(t, "y", hclTestMap(t, key, model.NewIntValue(1)), "z", model.NewIntValue(2)))
		},
		"as a block name": func(t *testing.T, key string) *model.Value {
			return hclTestMap(t, "m", hclTestMap(t, key, hclTestMap(t, "c", model.NewIntValue(1))))
		},
		"in a list of blocks": func(t *testing.T, key string) *model.Value {
			return hclTestMap(t, "m", hclTestSlice(t, hclTestMap(t, key, model.NewIntValue(1)), hclTestMap(t, "c", model.NewIntValue(2))))
		},
		"in an object in a list": func(t *testing.T, key string) *model.Value {
			return hclTestMap(t, "m", hclTestSlice(t, hclTestMap(t, key, model.NewIntValue(1)), model.NewIntValue(2)))
		},
	}

	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range keys {
		for placementName, build := range placements {
			t.Run(placementName+" "+key, func(t *testing.T) {
				in := build(t, key)
				out, err := writeHCL(t, in)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				got, err := r.Read(out)
				if err != nil {
					t.Fatalf("failed to read back %q: %v", out, err)
				}
				equal, err := in.EqualTypeValue(got)
				if err != nil {
					t.Fatal(err)
				}
				if !equal {
					t.Fatalf("read back a different value from %q", out)
				}
			})
		}
	}
}

func TestHCLWriter_NonIdentifierKeysOutput(t *testing.T) {
	t.Run("map with a key that isn't an identifier", readWriteTestCase{
		in: `m = {
  "a b" = 1
  c     = 2
}
`,
	}.run)
	t.Run("map with identifier keys", readWriteTestCase{
		in: `m {
  a-b = 1
  c   = 2
}
`,
	}.run)
}

// HCL has no syntax for a top-level name that isn't an identifier.
func TestHCLWriter_TopLevelNonIdentifierKey(t *testing.T) {
	values := map[string]*model.Value{
		"attribute": hclTestMap(t, "a b", model.NewIntValue(1)),
		"block":     hclTestMap(t, "a b", hclTestMap(t, "c", model.NewIntValue(1))),
	}
	for name, v := range values {
		t.Run(name, func(t *testing.T) {
			got, err := writeHCL(t, v)
			if err == nil {
				t.Fatalf("expected an error, got %q", got)
			}
			want := `hcl cannot represent top-level key "a b"`
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("expected error to contain %q, got %q", want, err.Error())
			}
		})
	}
}
