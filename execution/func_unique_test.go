package execution_test

import (
	"strconv"
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
)

func TestFuncUnique(t *testing.T) {
	t.Run("flattened branch contributes to later comparisons", testCase{
		s: "unique()",
		inFn: func() *model.Value {
			branch := model.NewValue([]int{1, 2})
			branch.MarkAsBranch()
			return model.NewValue([]any{branch, 2, 3})
		},
		outFn: func() *model.Value {
			return model.NewValue([]int{1, 2, 3})
		},
	}.run)
	t.Run("mixed types keep the first occurrence", testCase{
		s: "unique()",
		inFn: func() *model.Value {
			return model.NewValue([]any{int32(1), "1", 1.0, nil, true, []int{1}, 1, nil, float32(1), []int{1}, "1", true, false})
		},
		outFn: func() *model.Value {
			return model.NewValue([]any{1, "1", 1.0, nil, true, []int{1}, false})
		},
	}.run)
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

func BenchmarkUniqueDistinctInts(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			data := make([]int, n)
			for i := range data {
				data[i] = i
			}
			input := model.NewValue(data)
			unique := execution.FuncUnique.Handler()
			b.ReportAllocs()
			for b.Loop() {
				if _, err := unique(b.Context(), input, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
