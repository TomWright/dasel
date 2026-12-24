package execution_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
)

func TestUnary(t *testing.T) {
	t.Run("not", func(t *testing.T) {
		t.Run("literals", func(t *testing.T) {
			t.Run("not true", testCase{
				s:   `!true`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("not not true", testCase{
				s:   `!!true`,
				out: model.NewBoolValue(true),
			}.run)
			t.Run("not not not true", testCase{
				s:   `!!!true`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("not false", testCase{
				s:   `!false`,
				out: model.NewBoolValue(true),
			}.run)
			t.Run("not not false", testCase{
				s:   `!!false`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("not not not false", testCase{
				s:   `!!!false`,
				out: model.NewBoolValue(true),
			}.run)
		})
		t.Run("variables", func(t *testing.T) {
			in := func() *model.Value {
				return model.NewValue(orderedmap.NewMap().
					Set("t", true).
					Set("f", false))
			}
			t.Run("not true", testCase{
				s:    `!t`,
				inFn: in,
				out:  model.NewBoolValue(false),
			}.run)
			t.Run("not not true", testCase{
				s:    `!!t`,
				inFn: in,
				out:  model.NewBoolValue(true),
			}.run)
			t.Run("not not not true", testCase{
				s:    `!!!t`,
				inFn: in,
				out:  model.NewBoolValue(false),
			}.run)
			t.Run("not false", testCase{
				s:    `!f`,
				inFn: in,
				out:  model.NewBoolValue(true),
			}.run)
			t.Run("not not false", testCase{
				s:    `!!f`,
				inFn: in,
				out:  model.NewBoolValue(false),
			}.run)
			t.Run("not not not false", testCase{
				s:    `!!!f`,
				inFn: in,
				out:  model.NewBoolValue(true),
			}.run)
		})
		t.Run("followed by an operator", func(t *testing.T) {
			t.Run("and", testCase{
				s:   `!true && true`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("or", testCase{
				s:   `!false || false`,
				out: model.NewBoolValue(true),
			}.run)
			t.Run("equal", testCase{
				s:   `!true == true`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("on both sides", testCase{
				s:   `!false && !false`,
				out: model.NewBoolValue(true),
			}.run)
			t.Run("not not", testCase{
				s:   `!!true && false`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("group", testCase{
				s:   `!(true && false) || false`,
				out: model.NewBoolValue(true),
			}.run)
			t.Run("ternary", testCase{
				s:   `!false ? "yes" : "no"`,
				out: model.NewStringValue("yes"),
			}.run)
		})
		t.Run("inside brackets", func(t *testing.T) {
			t.Run("group", testCase{
				s:   `(!false) && false`,
				out: model.NewBoolValue(false),
			}.run)
			t.Run("array", testCase{
				s:   `[!true, !false]`,
				out: model.NewValue([]any{false, true}),
			}.run)
			t.Run("object", testCase{
				s:   `{"a": !true, "b": 1}`,
				out: model.NewValue(orderedmap.NewMap().Set("a", false).Set("b", 1)),
			}.run)
			t.Run("if", testCase{
				s:   `if (!false) { "yes" } else { "no" }`,
				out: model.NewStringValue("yes"),
			}.run)
			t.Run("filter then map", testCase{
				s:   `[1, 2, 3].filter(!($this == 2)).map($this * 10)`,
				out: model.NewValue([]any{10, 30}),
			}.run)
		})
	})
}
