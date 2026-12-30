package execution

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/tomwright/dasel/v3/model"
)

// FuncToInt is a function that converts the given value to a string.
var FuncToInt = NewFunc(
	"toInt",
	func(ctx context.Context, data *model.Value, args model.Values) (*model.Value, error) {
		switch args[0].Type() {
		case model.TypeString:
			stringValue, err := args[0].StringValue()
			if err != nil {
				return nil, err
			}

			i, err := strconv.ParseInt(stringValue, 0, 64)
			if err != nil {
				return nil, err
			}

			return model.NewIntValue(i), nil
		case model.TypeInt:
			return args[0], nil
		case model.TypeFloat:
			i, err := args[0].FloatValue()
			if err != nil {
				return nil, err
			}
			return floatToInt(i)
		case model.TypeBool:
			i, err := args[0].BoolValue()
			if err != nil {
				return nil, err
			}
			if i {
				return model.NewIntValue(1), nil
			}
			return model.NewIntValue(0), nil
		default:
			return nil, fmt.Errorf("cannot convert %s to int", args[0].Type())
		}
	},
	ValidateArgsExactly(1),
)

// floatToInt checks the range before converting, since Go leaves the result
// of an out-of-range conversion implementation-dependent. Use an exclusive
// upper bound because float64(math.MaxInt64) rounds up to 2^63.
func floatToInt(v float64) (*model.Value, error) {
	if math.IsNaN(v) || v < math.MinInt64 || v >= 1<<63 {
		return nil, fmt.Errorf("cannot convert %g to int: value out of range", v)
	}
	return model.NewIntValue(int64(v)), nil
}
