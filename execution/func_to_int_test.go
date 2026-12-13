package execution_test

import (
	"math/big"
	"testing"

	"github.com/tomwright/dasel/v3/model"
)

func TestFuncToInt(t *testing.T) {
	t.Run("string", testCase{
		s:   `toInt("2")`,
		out: model.NewIntValue(2),
	}.run)
	t.Run("string big int", testCase{
		s: `toInt("123456789012345678901234567890")`,
		out: model.NewBigIntValue(
			func() *big.Int { n, _ := new(big.Int).SetString("123456789012345678901234567890", 10); return n }(),
		),
	}.run)
	t.Run("big int", testCase{
		in: model.NewBigIntValue(
			func() *big.Int { n, _ := new(big.Int).SetString("123456789012345678901234567890", 10); return n }(),
		),
		s: `toInt($this)`,
		out: model.NewBigIntValue(
			func() *big.Int { n, _ := new(big.Int).SetString("123456789012345678901234567890", 10); return n }(),
		),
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
