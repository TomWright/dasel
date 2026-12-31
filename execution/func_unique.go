package execution

import (
	"context"
	"fmt"

	"github.com/tomwright/dasel/v3/model"
)

// FuncUnique is a function that removes duplicate values from an array.
var FuncUnique = NewFunc(
	"unique",
	func(ctx context.Context, data *model.Value, args model.Values) (*model.Value, error) {
		var input *model.Value
		if len(args) == 1 {
			input = args[0]
		} else {
			input = data
		}

		if !input.IsSlice() {
			return nil, fmt.Errorf("unique expects an array, got %s", input.Type().String())
		}

		res := model.NewSliceValue()
		seen := make(map[any]struct{})
		if err := input.RangeSlice(func(i int, value *model.Value) error {
			// Append flattens branches. After one, only the output slice
			// has a complete record of which values have been emitted.
			if value.IsBranch() {
				seen = nil
			}
			if key, ok := uniqueScalarKey(value); ok && seen != nil {
				if _, found := seen[key]; found {
					return nil
				}
				seen[key] = struct{}{}
			} else {
				duplicate := false
				_ = res.RangeSlice(func(j int, existing *model.Value) error {
					if equal, err := value.EqualTypeValue(existing); err == nil && equal {
						duplicate = true
					}
					return nil
				})
				if duplicate {
					return nil
				}
			}
			return res.Append(value)
		}); err != nil {
			return nil, err
		}

		return res, nil
	},
	ValidateArgsMax(1),
)

// Use the same scalar conversions as EqualTypeValue: integer widths compare
// alike, but an integer and a float with the same magnitude remain distinct.
func uniqueScalarKey(v *model.Value) (any, bool) {
	switch v.Type() {
	case model.TypeString:
		s, err := v.StringValue()
		return s, err == nil
	case model.TypeInt:
		i, err := v.IntValue()
		return i, err == nil
	case model.TypeFloat:
		f, err := v.FloatValue()
		return f, err == nil
	case model.TypeBool:
		b, err := v.BoolValue()
		return b, err == nil
	case model.TypeNull:
		return nil, true
	default:
		return nil, false
	}
}
