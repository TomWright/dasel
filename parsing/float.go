package parsing

import "strconv"

// FormatFloat formats f in decimal notation, without an exponent.
// %g (and FormatFloat with 'g') switches to scientific notation for large
// and small values, e.g. 1234567.89 becomes 1.23456789e+06.
func FormatFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
