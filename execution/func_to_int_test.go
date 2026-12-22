package execution_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
)

func TestFuncToInt(t *testing.T) {
	t.Run("string", testCase{
		s:   `toInt("2")`,
		out: model.NewIntValue(2),
	}.run)
	t.Run("string with leading zero", testCase{
		s:   `toInt("010")`,
		out: model.NewIntValue(10),
	}.run)
	t.Run("string with leading zero and non-octal digit", testCase{
		s:   `toInt("08")`,
		out: model.NewIntValue(8),
	}.run)
	t.Run("negative string with leading zero", testCase{
		s:   `toInt("-010")`,
		out: model.NewIntValue(-10),
	}.run)
	t.Run("hex string", testCase{
		s:   `toInt("0x10")`,
		out: model.NewIntValue(16),
	}.run)
	t.Run("octal string", testCase{
		s:   `toInt("0o10")`,
		out: model.NewIntValue(8),
	}.run)
	t.Run("binary string", testCase{
		s:   `toInt("0b11")`,
		out: model.NewIntValue(3),
	}.run)
	t.Run("string with underscores", testCase{
		s:   `toInt("1_000")`,
		out: model.NewIntValue(1000),
	}.run)
	t.Run("string with leading zero and underscores", testCase{
		s:   `toInt("01_000")`,
		out: model.NewIntValue(1000),
	}.run)
	t.Run("string with underscore after leading zero", testCase{
		s:   `toInt("0_10")`,
		out: model.NewIntValue(10),
	}.run)
	t.Run("negative string with leading zero and underscores", testCase{
		s:   `toInt("-01_0")`,
		out: model.NewIntValue(-10),
	}.run)
	t.Run("int", testCase{
		s:   `toInt(1)`,
		out: model.NewIntValue(1),
	}.run)
	t.Run("float", testCase{
		s:   `toInt(1.1)`,
		out: model.NewIntValue(1),
	}.run)
	t.Run("bool", testCase{
		s:   `toInt(true)`,
		out: model.NewIntValue(1),
	}.run)
}

func TestFuncToInt_InvalidUnderscores(t *testing.T) {
	for _, in := range []string{"01_", "0_", "0__1", "01__0", "-01_"} {
		t.Run(in, func(t *testing.T) {
			got, err := execution.ExecuteSelector(t.Context(), `toInt("`+in+`")`, model.NewNullValue(), execution.NewOptions())
			if err == nil {
				t.Fatalf("expected an error, got %v", got)
			}
		})
	}
}
