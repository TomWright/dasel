package execution

import (
	"context"

	"github.com/tomwright/dasel/v3/model"
)

// FuncDel deletes the values selected by each argument from the data it is
// called on, in place, and returns that data.
// An argument that selects several values, such as a recursive descent, deletes each of them.
// It takes any number of arguments, so that spreading an empty list deletes nothing.
var FuncDel = NewFunc(
	"del",
	func(ctx context.Context, data *model.Value, args model.Values) (*model.Value, error) {
		var err error
		if selections, ok := selectionsFrom(ctx); ok {
			err = data.DeleteSelections(selections...)
		} else {
			err = data.DeleteValues(args...)
		}
		if err != nil {
			return nil, err
		}
		return data, nil
	},
	nil,
)
