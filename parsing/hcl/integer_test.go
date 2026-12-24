package hcl_test

import (
	"math"
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

func readHCLAttr(t *testing.T, literal string) (any, error) {
	t.Helper()
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := r.Read([]byte("a = " + literal + "\n"))
	if err != nil {
		return nil, err
	}
	v, err := doc.GetMapKey("a")
	if err != nil {
		t.Fatal(err)
	}
	return v.GoValue()
}

// Integers were read through float64, which rounded anything above 2^53.
func TestHCLReader_Integers(t *testing.T) {
	for literal, want := range map[string]any{
		"9007199254740993":     int64(9007199254740993),
		"-9007199254740993":    int64(-9007199254740993),
		"1234567890123456789":  int64(1234567890123456789),
		"9223372036854775807":  int64(math.MaxInt64),
		"-9223372036854775808": int64(math.MinInt64),
		"9007199254740992 + 1": int64(9007199254740993),
		"1e3":                  int64(1000),
		"1.0":                  int64(1),
		"1.5":                  1.5,
		"3.141592653589793238": math.Pi,
		"9007199254740993.5":   9007199254740994.0,
	} {
		t.Run(literal, func(t *testing.T) {
			got, err := readHCLAttr(t, literal)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != want {
				t.Fatalf("expected %T %v, got %T %v", want, want, got, got)
			}
		})
	}
}
