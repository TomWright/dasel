package execution_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/model"
)

func TestArray(t *testing.T) {
	inSlice := func() *model.Value {
		s := model.NewSliceValue()
		if err := s.Append(model.NewIntValue(1)); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if err := s.Append(model.NewIntValue(2)); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if err := s.Append(model.NewIntValue(3)); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		return s
	}
	inMap := func() *model.Value {
		m := model.NewMapValue()
		if err := m.SetMapKey("numbers", inSlice()); err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		return m
	}

	runArrayTests := func(in func() *model.Value, prefix string) func(t *testing.T) {
		return func(t *testing.T) {
			t.Run("1:2", testCase{
				s:    prefix + `[1:2]`,
				inFn: in,
				outFn: func() *model.Value {
					res := model.NewSliceValue()
					if err := res.Append(model.NewIntValue(2)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(3)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					return res
				},
			}.run)
			t.Run("1:0", testCase{
				s:    prefix + `[1:0]`,
				inFn: in,
				outFn: func() *model.Value {
					res := model.NewSliceValue()
					if err := res.Append(model.NewIntValue(2)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(1)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					return res
				},
			}.run)
			t.Run("1:", testCase{
				s:    prefix + `[1:]`,
				inFn: in,
				outFn: func() *model.Value {
					res := model.NewSliceValue()
					if err := res.Append(model.NewIntValue(2)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(3)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					return res
				},
			}.run)
			t.Run(":1", testCase{
				s:    prefix + `[:1]`,
				inFn: in,
				outFn: func() *model.Value {
					res := model.NewSliceValue()
					if err := res.Append(model.NewIntValue(1)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(2)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					return res
				},
			}.run)
			t.Run("reverse", testCase{
				s:    prefix + `[len($this)-1:0]`,
				inFn: in,
				outFn: func() *model.Value {
					res := model.NewSliceValue()
					if err := res.Append(model.NewIntValue(3)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(2)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					if err := res.Append(model.NewIntValue(1)); err != nil {
						t.Fatalf("unexpected error: %s", err)
					}
					return res
				},
			}.run)
		}
	}

	t.Run("direct to slice", runArrayTests(inSlice, "$this"))
	t.Run("property to slice", runArrayTests(inMap, "numbers"))

	t.Run("index after call", func(t *testing.T) {
		t.Run("func", testCase{
			s:    `reverse($this)[0]`,
			inFn: inSlice,
			out:  model.NewIntValue(3),
		}.run)
		t.Run("chained func", testCase{
			s:    `numbers.unique()[2]`,
			inFn: inMap,
			out:  model.NewIntValue(3),
		}.run)
		t.Run("func range", testCase{
			s:    `reverse($this)[1:2]`,
			inFn: inSlice,
			outFn: func() *model.Value {
				res := model.NewSliceValue()
				if err := res.Append(model.NewIntValue(2)); err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				if err := res.Append(model.NewIntValue(1)); err != nil {
					t.Fatalf("unexpected error: %s", err)
				}
				return res
			},
		}.run)
		t.Run("split", testCase{
			s:   `"a,b,c".split(",")[1]`,
			out: model.NewStringValue("b"),
		}.run)
		t.Run("sortBy", testCase{
			s:    `sortBy($this, desc)[0]`,
			inFn: inSlice,
			out:  model.NewIntValue(3),
		}.run)
		t.Run("search", testCase{
			s:    `search($this == 2)[0]`,
			inFn: inSlice,
			out:  model.NewIntValue(2),
		}.run)
		t.Run("each", testCase{
			s:    `each($this = $this * 10)[0]`,
			inFn: inSlice,
			out:  model.NewIntValue(10),
		}.run)
		t.Run("group", testCase{
			s:    `($this)[1]`,
			inFn: inSlice,
			out:  model.NewIntValue(2),
		}.run)
	})
}
