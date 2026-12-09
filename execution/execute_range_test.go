package execution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
)

func TestRange(t *testing.T) {
	t.Run("string range", testCase{
		in:  model.NewStringValue("hello"),
		s:   `$this[1:3]`,
		out: model.NewStringValue("ell"),
	}.run)

	t.Run("slice range", testCase{
		s: `[10,20,30,40,50][1:3]`,
		outFn: func() *model.Value {
			s := model.NewSliceValue()
			_ = s.Append(model.NewIntValue(20))
			_ = s.Append(model.NewIntValue(30))
			_ = s.Append(model.NewIntValue(40))
			return s
		},
	}.run)

	// Out-of-range string ranges used to index past the end of the string and
	// panic, killing the process (GHSA-rm38-3m5q-grhj). The selector is the
	// kind a user would write; it's the data that makes the range invalid.
	t.Run("string range out of bounds returns error", func(t *testing.T) {
		data := func() *model.Value {
			m := model.NewMapValue()
			_ = m.SetMapKey("msg", model.NewStringValue("hello"))
			_ = m.SetMapKey("empty", model.NewStringValue(""))
			return m
		}
		for _, s := range []string{
			`msg[100:]`,
			`msg[0:100]`,
			`msg[-1000:]`,
			`msg[2:-1000]`,
			`empty[1:]`,
			`empty[0:]`,
			`empty[:0]`,
			`reverse(empty)`,
		} {
			t.Run(s, func(t *testing.T) {
				_, err := execution.ExecuteSelector(context.Background(), s, data(), execution.NewOptions())
				var target model.SliceIndexOutOfRange
				if !errors.As(err, &target) {
					t.Fatalf("expected SliceIndexOutOfRange error, got %v", err)
				}
			})
		}
	})

	t.Run("string range at the bounds", testCase{
		in: model.NewStringValue("hello"),
		s:  `[$this[0:4], $this[-5:-1], $this[4:0], $this[4:4]]`,
		outFn: func() *model.Value {
			s := model.NewSliceValue()
			_ = s.Append(model.NewStringValue("hello"))
			_ = s.Append(model.NewStringValue("hello"))
			_ = s.Append(model.NewStringValue("olleh"))
			_ = s.Append(model.NewStringValue("o"))
			return s
		},
	}.run)

	t.Run("slice range start only", testCase{
		s: `[10,20,30,40,50][3:]`,
		outFn: func() *model.Value {
			s := model.NewSliceValue()
			_ = s.Append(model.NewIntValue(40))
			_ = s.Append(model.NewIntValue(50))
			return s
		},
	}.run)
}
