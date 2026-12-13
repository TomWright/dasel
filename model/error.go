package model

import (
	"errors"
	"fmt"
)

// ErrDivisionByZero is returned when an integer is divided by zero.
var ErrDivisionByZero = errors.New("integer division by zero")

// ErrIntOverflow is returned when an arbitrary-precision integer does not
// fit in an int64 and an int64 is requested for it.
var ErrIntOverflow = errors.New("integer overflows int64")

// MapKeyNotFound is returned when a key is not found in a map.
type MapKeyNotFound struct {
	Key string
}

// Error returns the error message.
func (e MapKeyNotFound) Error() string {
	return fmt.Sprintf("map key not found: %q", e.Key)
}

// SliceIndexOutOfRange is returned when an index is invalid.
type SliceIndexOutOfRange struct {
	Index int
}

// Error returns the error message.
func (e SliceIndexOutOfRange) Error() string {
	return fmt.Sprintf("slice index out of range: %d", e.Index)
}

// ErrIncompatibleTypes is returned when two values are incompatible.
type ErrIncompatibleTypes struct {
	A *Value
	B *Value
}

// Error returns the error message.
func (e ErrIncompatibleTypes) Error() string {
	return fmt.Sprintf("incompatible types: %s and %s", e.A.Type(), e.B.Type())
}

type ErrUnexpectedType struct {
	Expected Type
	Actual   Type
}

func (e ErrUnexpectedType) Error() string {
	return fmt.Sprintf("unexpected type: expected %s, got %s", e.Expected, e.Actual)
}

type ErrUnexpectedTypes struct {
	Expected []Type
	Actual   Type
}

func (e ErrUnexpectedTypes) Error() string {
	return fmt.Sprintf("unexpected type: expected %v, got %s", e.Expected, e.Actual)
}
