package execution_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/model"
)

func TestFuncCallOperatorsInArgs(t *testing.T) {
	t.Run("math", testCase{
		s:   `toString(1 + 2)`,
		out: model.NewStringValue("3"),
	}.run)
	t.Run("math in a later argument", testCase{
		s:   `max(1, 2 * 3)`,
		out: model.NewIntValue(6),
	}.run)
	t.Run("nested call", testCase{
		s:   `max(1, max(2, 3) + 4)`,
		out: model.NewIntValue(7),
	}.run)
	t.Run("comparison", testCase{
		s:   `toString(1 == 1)`,
		out: model.NewStringValue("true"),
	}.run)
	t.Run("logical", testCase{
		s:   `toString(true && false)`,
		out: model.NewStringValue("false"),
	}.run)
	t.Run("ternary", testCase{
		s:   `toString(true ? 1 : 2)`,
		out: model.NewStringValue("1"),
	}.run)
	t.Run("operator after the call", testCase{
		s:   `max(1, 2) + 3`,
		out: model.NewIntValue(5),
	}.run)
}
