package execution

import (
	"context"
	"fmt"
	"hash/maphash"
	"slices"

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
		seed := maphash.MakeSeed()
		// Only values with the same hash can be equal, so only those are compared.
		seen := make(map[uint64][]*model.Value)
		add := func(_ int, value *model.Value) error {
			hash := uniqueHash(seed, value, uniqueHashDepth)
			seen[hash] = append(seen[hash], value)
			return nil
		}

		if err := input.RangeSlice(func(i int, value *model.Value) error {
			hash := uniqueHash(seed, value, uniqueHashDepth)
			if slices.ContainsFunc(seen[hash], func(existing *model.Value) bool {
				equal, err := value.EqualTypeValue(existing)
				return err == nil && equal
			}) {
				return nil
			}
			if err := res.Append(value); err != nil {
				return err
			}
			if value.IsBranch() {
				// Append adds the items of a branch rather than the branch itself.
				return value.RangeSlice(add)
			}
			seen[hash] = append(seen[hash], value)
			return nil
		}); err != nil {
			return nil, err
		}

		return res, nil
	},
	ValidateArgsMax(1),
)

// uniqueHashDepth is how many levels of nested values are hashed. Values that only
// differ below that get the same hash and are told apart by comparing them.
const uniqueHashDepth = 4

// uniqueHash returns a hash that is the same for any two values that EqualTypeValue
// considers equal.
func uniqueHash(seed maphash.Seed, value *model.Value, depth int) uint64 {
	valueType := value.Type()
	hash := maphash.String(seed, valueType.String())
	combine := func(a, b uint64) uint64 {
		return maphash.Comparable(seed, [2]uint64{a, b})
	}

	switch valueType {
	case model.TypeString:
		if v, err := value.StringValue(); err == nil {
			return maphash.String(seed, v)
		}
	case model.TypeInt:
		if v, err := value.IntValue(); err == nil {
			return maphash.Comparable(seed, v)
		}
	case model.TypeFloat:
		if v, err := value.FloatValue(); err == nil {
			return maphash.Comparable(seed, v)
		}
	case model.TypeBool:
		if v, err := value.BoolValue(); err == nil {
			return maphash.Comparable(seed, v)
		}
	case model.TypeSlice:
		if depth == 0 {
			break
		}
		_ = value.RangeSlice(func(_ int, item *model.Value) error {
			hash = combine(hash, uniqueHash(seed, item, depth-1))
			return nil
		})
	case model.TypeMap:
		if depth == 0 {
			break
		}
		_ = value.RangeMap(func(key string, item *model.Value) error {
			// Adding the entries up ignores the order of the keys.
			hash += combine(maphash.String(seed, key), uniqueHash(seed, item, depth-1))
			return nil
		})
	}
	return hash
}
