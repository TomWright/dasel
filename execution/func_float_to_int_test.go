package execution_test

import (
	"context"
	"math"
	"testing"

	"github.com/tomwright/dasel/v3/execution"
	"github.com/tomwright/dasel/v3/model"
)

func TestFloatToIntRange(t *testing.T) {
	for _, selector := range []string{"toInt($this)", "ceil($this)", "floor($this)", "round($this)"} {
		t.Run(selector, func(t *testing.T) {
			for _, v := range []float64{
				1 << 63, math.Nextafter(math.MinInt64, math.Inf(-1)),
				math.NaN(), math.Inf(1), math.Inf(-1),
			} {
				got, err := execution.ExecuteSelector(context.Background(), selector, model.NewFloatValue(v), execution.NewOptions())
				if err == nil {
					t.Errorf("expected an error for %g, got %v", v, got)
				}
			}

			for _, v := range []float64{math.MinInt64, math.Nextafter(1<<63, 0)} {
				testCase{
					in:  model.NewFloatValue(v),
					s:   selector,
					out: model.NewIntValue(int64(v)),
				}.run(t)
			}
		})
	}
}
