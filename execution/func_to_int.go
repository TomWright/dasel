package execution

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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

			// Base 0 accepts the 0x, 0o and 0b prefixes, but it also reads a
			// bare leading zero as octal. Read "010" as 10, as the selector
			// parser and the YAML reader do.
			base := 0
			digits := strings.TrimLeft(stringValue, "+-")
			if len(digits) > 1 && digits[0] == '0' && (digits[1] == '_' || digits[1] >= '0' && digits[1] <= '9') {
				base = 10
				// Underscores are only accepted with base 0. Remove them here,
				// but still reject the ones base 0 would.
				if strings.Contains(stringValue, "__") || strings.HasSuffix(stringValue, "_") {
					return nil, fmt.Errorf("invalid integer %q", stringValue)
				}
				stringValue = strings.ReplaceAll(stringValue, "_", "")
			}

			i, err := strconv.ParseInt(stringValue, base, 64)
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
			return model.NewIntValue(int64(i)), nil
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
