package execution_test

import (
	"context"
	"math"
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
)

func TestFuncUnique(t *testing.T) {
	t.Run("ints with duplicates", testCase{
		s: `unique([1, 2, 2, 3, 1])`,
		outFn: func() *model.Value {
			r := model.NewSliceValue()
			for _, v := range []int64{1, 2, 3} {
				if err := r.Append(model.NewIntValue(v)); err != nil {
					panic(err)
				}
			}
			return r
		},
	}.run)
	t.Run("strings with duplicates", testCase{
		s: `unique(["a", "b", "a", "c"])`,
		outFn: func() *model.Value {
			r := model.NewSliceValue()
			for _, v := range []string{"a", "b", "c"} {
				if err := r.Append(model.NewStringValue(v)); err != nil {
					panic(err)
				}
			}
			return r
		},
	}.run)
	t.Run("already unique", testCase{
		s: `unique([1, 2, 3])`,
		outFn: func() *model.Value {
			r := model.NewSliceValue()
			for _, v := range []int64{1, 2, 3} {
				if err := r.Append(model.NewIntValue(v)); err != nil {
					panic(err)
				}
			}
			return r
		},
	}.run)
	t.Run("chained", testCase{
		s: `[1, 1, 2].unique()`,
		outFn: func() *model.Value {
			r := model.NewSliceValue()
			for _, v := range []int64{1, 2} {
				if err := r.Append(model.NewIntValue(v)); err != nil {
					panic(err)
				}
			}
			return r
		},
	}.run)
}

func TestFuncUnique_KeptValues(t *testing.T) {
	object := func(keysAndValues ...any) *orderedmap.Map {
		m := orderedmap.NewMap()
		for i := 0; i < len(keysAndValues); i += 2 {
			m.Set(keysAndValues[i].(string), keysAndValues[i+1])
		}
		return m
	}
	branch := func(items ...any) *model.Value {
		v := model.NewValue(items)
		v.MarkAsBranch()
		return v
	}
	cyclic := object("a", 1)
	cyclic.Set("self", cyclic)

	// keep contains the indexes of the input values that are expected in the result.
	for _, tc := range []struct {
		name  string
		input []any
		keep  []int
	}{
		{name: "int and float differ", input: []any{1, 1.0, int8(1), float32(1)}, keep: []int{0, 1}},
		{name: "negative zero", input: []any{0.0, math.Copysign(0, -1)}, keep: []int{0}},
		{name: "nan is never equal", input: []any{math.NaN(), math.NaN(), []any{math.NaN()}, []any{math.NaN()}}, keep: []int{0, 1, 2, 3}},
		{name: "null, empty and false", input: []any{nil, "", false, nil, 0, "null", "", false}, keep: []int{0, 1, 2, 4, 5}},
		{name: "unknown types are never equal", input: []any{uint(1), uint(1)}, keep: []int{0, 1}},
		{name: "map key order is ignored", input: []any{object("a", 1, "b", 2), object("b", 2, "a", 1), object("a", 2, "b", 1)}, keep: []int{0, 2}},
		{name: "slice order matters", input: []any{[]any{1, 2}, []any{2, 1}, []int{1, 2}}, keep: []int{0, 1}},
		{name: "native and ordered maps", input: []any{object("a", 1), map[string]any{"a": 1}, map[string]int{"a": 1}}, keep: []int{0}},
		{name: "empty maps", input: []any{object(), map[string]any(nil), map[int]any{}, []any{}}, keep: []int{0, 3}},
		{name: "self-referencing value", input: []any{cyclic, object("a", 2, "self", 1)}, keep: []int{0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := model.NewSliceValue()
			var exp []*model.Value
			for i, item := range tc.input {
				v := model.NewValue(item)
				v.SetMetadataValue("index", i)
				if err := in.Append(v); err != nil {
					t.Fatal(err)
				}
				if len(exp) < len(tc.keep) && tc.keep[len(exp)] == i {
					exp = append(exp, v)
				}
			}
			assertUnique(t, in, exp)
		})
	}

	t.Run("branch items are compared individually", func(t *testing.T) {
		one, two := model.NewIntValue(1), model.NewIntValue(2)
		in := model.NewValue([]*model.Value{branch(one, one), model.NewIntValue(1), two})
		assertUnique(t, in, []*model.Value{one, one, two})
	})
}

// assertUnique checks that unique returns exactly the expected values, not copies of them.
func assertUnique(t *testing.T, in *model.Value, exp []*model.Value) {
	t.Helper()
	res, err := execution.ExecuteSelector(context.Background(), "unique()", in, execution.NewOptions())
	if err != nil {
		t.Fatal(err)
	}
	var got []*model.Value
	if err := res.RangeSlice(func(_ int, v *model.Value) error {
		got = append(got, v)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(exp) {
		t.Fatalf("expected %d values, got %d", len(exp), len(got))
	}
	for i := range exp {
		if got[i] != exp[i] {
			t.Errorf("unexpected value at index %d", i)
		}
	}
}
