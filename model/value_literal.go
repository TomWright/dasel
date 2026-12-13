package model

import (
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"unicode/utf8"
)

func newPtr() reflect.Value {
	return reflect.New(reflect.TypeFor[any]())
}

// NewNullValue creates a new Value with a nil value.
func NewNullValue() *Value {
	return NewValue(newPtr())
}

// IsNull returns true if the value is null.
func (v *Value) IsNull() bool {
	return v.UnpackKinds(reflect.Pointer, reflect.Interface).isNull()
}

func (v *Value) isNull() bool {
	// This logic can be cleaned up.
	unpacked, err := v.UnpackUntilKinds(reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.UnsafePointer, reflect.Interface, reflect.Slice)
	if err != nil {
		return false
	}
	return unpacked.value.IsNil()
}

// NewStringValue creates a new Value with a string value.
func NewStringValue(x string) *Value {
	res := newPtr()
	res.Elem().Set(reflect.ValueOf(x))
	return NewValue(res)
}

// IsString returns true if the value is a string.
func (v *Value) IsString() bool {
	return v.unpackKindsValue(reflect.Pointer, reflect.Interface).Kind() == reflect.String
}

func (v *Value) isString() bool {
	return v.value.Kind() == reflect.String
}

// StringValue returns the string value of the Value.
func (v *Value) StringValue() (string, error) {
	unpacked := v.UnpackKinds(reflect.Pointer, reflect.Interface)
	if !unpacked.isString() {
		return "", ErrUnexpectedType{
			Expected: TypeString,
			Actual:   v.Type(),
		}
	}
	return unpacked.value.String(), nil
}

// StringLen returns the number of characters (runes) in the string.
// This matches the indexes used by StringIndexRange.
func (v *Value) StringLen() (int, error) {
	val, err := v.StringValue()
	if err != nil {
		return 0, err
	}
	return utf8.RuneCountInString(val), nil
}

// StringIndexRange returns a new string containing the values between the start and end indexes.
// Comparable to go's string[start:end].
func (v *Value) StringIndexRange(start, end int) (*Value, error) {
	strVal, err := v.StringValue()
	if err != nil {
		return nil, err
	}

	inBytes := []rune(strVal)
	l := len(inBytes)

	if start < 0 {
		start = l + start
	}
	if end < 0 {
		end = l + end
	}

	if start < 0 || start >= l {
		return nil, SliceIndexOutOfRange{Index: start}
	}
	if end < 0 || end >= l {
		return nil, SliceIndexOutOfRange{Index: end}
	}

	resBytes := make([]rune, 0)

	if start > end {
		for i := start; i >= end; i-- {
			resBytes = append(resBytes, inBytes[i])
		}
	} else {
		for i := start; i <= end; i++ {
			resBytes = append(resBytes, inBytes[i])
		}
	}

	res := string(resBytes)

	return NewStringValue(res), nil
}

// NewIntValue creates a new Value with an int value.
func NewIntValue(x int64) *Value {
	res := newPtr()
	res.Elem().Set(reflect.ValueOf(x))
	return NewValue(res)
}

// NewBigIntValue creates a new Value with an arbitrary-precision integer
// value. It is used for integers that do not fit in an int64; the value is
// still an int (TypeInt), but IntValue will fail for it with ErrIntOverflow.
func NewBigIntValue(x *big.Int) *Value {
	res := newPtr()
	res.Elem().Set(reflect.ValueOf(x))
	return NewValue(res)
}

// BigIntValue returns the arbitrary-precision integer held by the Value and
// true if the Value holds one created with NewBigIntValue. The returned
// *big.Int is the stored value itself, not a copy, so it must not be mutated.
func (v *Value) BigIntValue() (*big.Int, bool) {
	return v.asBigInt()
}

func (v *Value) asBigInt() (*big.Int, bool) {
	val := v
	for val.isDaselValue() {
		inner, err := val.daselValue()
		if err != nil {
			return nil, false
		}
		val = inner
	}

	res := val.value
	for res.IsValid() {
		if bi, ok := res.Interface().(*big.Int); ok && bi != nil {
			return bi, true
		}
		if res.Type() == reflect.TypeFor[big.Int]() {
			if res.CanAddr() {
				return res.Addr().Interface().(*big.Int), true
			}
			bi := res.Interface().(big.Int)
			return &bi, true
		}
		if res.Kind() == reflect.Interface && !res.IsNil() {
			res = res.Elem()
			continue
		}
		if res.Kind() == reflect.Pointer && !res.IsNil() {
			res = res.Elem()
			continue
		}
		break
	}

	return nil, false
}

// toBigInt returns the value as a *big.Int if it is an int (including an
// arbitrary-precision one), reporting false for any other type.
func (v *Value) toBigInt() (*big.Int, bool) {
	if bi, ok := v.asBigInt(); ok {
		return new(big.Int).Set(bi), true
	}
	if v.IsInt() {
		i, err := v.IntValue()
		if err != nil {
			return nil, false
		}
		return big.NewInt(i), true
	}
	return nil, false
}

// IsInt returns true if the value is an int.
func (v *Value) IsInt() bool {
	if _, ok := v.asBigInt(); ok {
		return true
	}
	return slices.Contains([]reflect.Kind{reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64}, v.unpackKindsValue(reflect.Pointer, reflect.Interface).Kind())
}

func (v *Value) isInt() bool {
	return slices.Contains([]reflect.Kind{reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64}, v.value.Kind())
}

// IntValue returns the int value of the Value. An arbitrary-precision
// integer that fits in an int64 is returned as its int64 value; one that
// does not fit fails with ErrIntOverflow.
func (v *Value) IntValue() (int64, error) {
	if bi, ok := v.asBigInt(); ok {
		if bi.IsInt64() {
			return bi.Int64(), nil
		}
		return 0, fmt.Errorf("%w: %s", ErrIntOverflow, bi.String())
	}
	unpacked := v.UnpackKinds(reflect.Pointer, reflect.Interface)
	if !unpacked.isInt() {
		return 0, ErrUnexpectedType{
			Expected: TypeInt,
			Actual:   v.Type(),
		}
	}
	return unpacked.value.Int(), nil
}

// NewFloatValue creates a new Value with a float value.
func NewFloatValue(x float64) *Value {
	res := newPtr()
	res.Elem().Set(reflect.ValueOf(x))
	return NewValue(res)
}

// IsFloat returns true if the value is a float.
func (v *Value) IsFloat() bool {
	return slices.Contains([]reflect.Kind{reflect.Float32, reflect.Float64}, v.unpackKindsValue(reflect.Pointer, reflect.Interface).Kind())
}

// FloatValue returns the float value of the Value.
func (v *Value) FloatValue() (float64, error) {
	unpacked := v.UnpackKinds(reflect.Pointer, reflect.Interface)
	if !unpacked.IsFloat() {
		return 0, ErrUnexpectedType{
			Expected: TypeFloat,
			Actual:   v.Type(),
		}
	}
	return unpacked.value.Float(), nil
}

// NewBoolValue creates a new Value with a bool value.
func NewBoolValue(x bool) *Value {
	res := newPtr()
	res.Elem().Set(reflect.ValueOf(x))
	return NewValue(res)
}

// IsBool returns true if the value is a bool.
func (v *Value) IsBool() bool {
	return v.unpackKindsValue(reflect.Pointer, reflect.Interface).Kind() == reflect.Bool
}

// BoolValue returns the bool value of the Value.
func (v *Value) BoolValue() (bool, error) {
	unpacked := v.UnpackKinds(reflect.Pointer, reflect.Interface)
	if !unpacked.IsBool() {
		return false, ErrUnexpectedType{
			Expected: TypeBool,
			Actual:   v.Type(),
		}
	}
	return unpacked.value.Bool(), nil
}
