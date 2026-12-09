package hcl_test

import (
	"math"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

func hclTestMap(t *testing.T, kvs ...any) *model.Value {
	t.Helper()
	m := model.NewMapValue()
	for i := 0; i < len(kvs); i += 2 {
		if err := m.SetMapKey(kvs[i].(string), kvs[i+1].(*model.Value)); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func hclTestSlice(t *testing.T, items ...*model.Value) *model.Value {
	t.Helper()
	s := model.NewSliceValue()
	for _, item := range items {
		if err := s.Append(item); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func writeHCL(t *testing.T, v *model.Value) ([]byte, error) {
	t.Helper()
	w, err := hcl.HCL.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}
	return w.Write(v)
}

// HCL has no literal for NaN or infinity. Writing NaN used to panic in cty,
// and infinity was written as +Inf/-Inf, which can't be read back.
func TestHCLWriter_NonFiniteFloats(t *testing.T) {
	floats := map[string]float64{
		"NaN":  math.NaN(),
		"+Inf": math.Inf(1),
		"-Inf": math.Inf(-1),
	}

	placements := map[string]func(t *testing.T, f *model.Value) *model.Value{
		"top level": func(t *testing.T, f *model.Value) *model.Value {
			return hclTestMap(t, "a", f)
		},
		"in a block": func(t *testing.T, f *model.Value) *model.Value {
			return hclTestMap(t, "b", hclTestMap(t, "a", f))
		},
		"in a list": func(t *testing.T, f *model.Value) *model.Value {
			return hclTestMap(t, "a", hclTestSlice(t, model.NewIntValue(1), f))
		},
		"in an object in a list": func(t *testing.T, f *model.Value) *model.Value {
			return hclTestMap(t, "a", hclTestSlice(t, model.NewIntValue(1), hclTestMap(t, "c", f)))
		},
		"in a list of blocks": func(t *testing.T, f *model.Value) *model.Value {
			return hclTestMap(t, "b", hclTestSlice(t, hclTestMap(t, "a", f)))
		},
	}

	for floatName, f := range floats {
		for placementName, build := range placements {
			t.Run(floatName+" "+placementName, func(t *testing.T) {
				got, err := writeHCL(t, build(t, model.NewFloatValue(f)))
				if err == nil {
					t.Fatalf("expected an error, got %q", got)
				}
				want := "hcl cannot represent " + floatName
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("expected error to contain %q, got %q", want, err.Error())
				}
			})
		}
	}
}

func TestHCLWriter_FiniteFloats(t *testing.T) {
	v := hclTestMap(t,
		"a", model.NewFloatValue(1.5),
		"l", hclTestSlice(t, model.NewFloatValue(-2.25), model.NewIntValue(3)),
		"b", hclTestMap(t, "c", model.NewFloatValue(0.1)),
	)
	got, err := writeHCL(t, v)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "a = 1.5\nl = [-2.25, 3]\nb {\n  c = 0.1\n}\n"
	if string(got) != want {
		t.Fatalf("expected %q, got %q", want, string(got))
	}
}
