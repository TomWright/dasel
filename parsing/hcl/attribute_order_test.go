package hcl_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

// hclsyntax stores attributes in a map, so the reader used to return them in a
// different order on every run.
func TestHCLReader_AttributeOrder(t *testing.T) {
	// Enough attributes, not in alphabetical order, that a random order would
	// almost never match by chance.
	var names []string
	var doc strings.Builder
	for i := 20; i > 0; i-- {
		name := fmt.Sprintf("attr_%02d", i)
		names = append(names, name)
		fmt.Fprintf(&doc, "%s = %d\n", name, i)
	}
	doc.WriteString("block \"label\" {\n")
	for _, name := range names {
		fmt.Fprintf(&doc, "  %s = true\n", name)
	}
	doc.WriteString("}\n")

	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}

	keys := func(t *testing.T, v *model.Value, path ...string) []string {
		t.Helper()
		for _, p := range path {
			var err error
			if v, err = v.GetMapKey(p); err != nil {
				t.Fatal(err)
			}
		}
		k, err := v.MapKeys()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	for i := 0; i < 20; i++ {
		got, err := r.Read([]byte(doc.String()))
		if err != nil {
			t.Fatal(err)
		}
		if exp, k := append(slices.Clone(names), "block"), keys(t, got); !slices.Equal(exp, k) {
			t.Fatalf("run %d: top level keys out of order:\nexp %v\ngot %v", i, exp, k)
		}
		if k := keys(t, got, "block", "label"); !slices.Equal(names, k) {
			t.Fatalf("run %d: block keys out of order:\nexp %v\ngot %v", i, names, k)
		}
	}
}
