package execution_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/model"
)

func TestFuncIndexOf(t *testing.T) {
	t.Run("found", testCase{
		s:   `"hello world".indexOf("world")`,
		out: model.NewIntValue(6),
	}.run)
	t.Run("not found", testCase{
		s:   `"hello world".indexOf("xyz")`,
		out: model.NewIntValue(-1),
	}.run)
	t.Run("at start", testCase{
		s:   `"hello".indexOf("hello")`,
		out: model.NewIntValue(0),
	}.run)
	t.Run("arg input", testCase{
		s:   `indexOf("hello world", "world")`,
		out: model.NewIntValue(6),
	}.run)
	t.Run("empty substring", testCase{
		s:   `"hello".indexOf("")`,
		out: model.NewIntValue(0),
	}.run)
	t.Run("non-ascii", testCase{
		s:   `"josé@example.com".indexOf("@")`,
		out: model.NewIntValue(4),
	}.run)
	t.Run("non-ascii substring", testCase{
		s:   `indexOf("日本語", "語")`,
		out: model.NewIntValue(2),
	}.run)
	t.Run("matches range start", testCase{
		in:  model.NewStringValue("josé@example.com"),
		s:   `$this[indexOf($this, "@")+1:]`,
		out: model.NewStringValue("example.com"),
	}.run)
}
