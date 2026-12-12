package execution

import (
	"context"

	"github.com/tomwright/dasel/v3/model"
)

// FuncDel deletes the values selected by each argument from the data it is
// called on, in place, and returns that data.
// An argument that selects several values, such as a recursive descent, deletes each of them.
var FuncDel = NewFunc(
	"del",
	func(ctx context.Context, data *model.Value, args model.Values) (*model.Value, error) {
		targets := make(model.Values, 0, len(args))
		for _, arg := range args {
			if !arg.IsBranch() {
				targets = append(targets, arg)
				continue
			}
			if err := arg.RangeSlice(func(_ int, v *model.Value) error {
				targets = append(targets, v)
				return nil
			}); err != nil {
				return nil, err
			}
		}

		if err := data.DeleteValues(targets...); err != nil {
			return nil, err
		}
		return data, nil
	},
	ValidateArgsMin(1),
)
