package hcl_test

import (
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
	"github.com/tomwright/dasel/v3/parsing/json"
)

func hclToJSON(t *testing.T, input string) string {
	t.Helper()
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	w, err := json.JSON.NewWriter(opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.Write(v)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return string(got)
}

// A null inside a list or object used to turn the whole value into null.
func TestHCLReader_Null(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
	}{
		"top level":    {in: `a = null`, want: `{"a":null}`},
		"in a list":    {in: `a = ["x", null, "y"]`, want: `{"a":["x",null,"y"]}`},
		"only nulls":   {in: `a = [null, null]`, want: `{"a":[null,null]}`},
		"in an object": {in: `a = { b = "x", c = null }`, want: `{"a":{"b":"x","c":null}}`},
		"nested": {
			in:   `a = [1, { b = [null, { c = null, d = [] }] }, [null]]`,
			want: `{"a":[1,{"b":[null,{"c":null,"d":[]}]},[null]]}`,
		},
		"in a block": {in: "b {\n  a = [null, true]\n}", want: `{"b":{"a":[null,true]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := hclToJSON(t, tc.in+"\n"), tc.want+"\n"; got != want {
				t.Fatalf("expected %q, got %q", want, got)
			}
		})
	}
}

// Values holding something unknown are still read as null as a whole.
func TestHCLReader_UnknownValues(t *testing.T) {
	for name, in := range map[string]string{
		"reference":                     `a = var.x`,
		"reference in a list":           `a = [var.x, 1]`,
		"reference and null":            `a = { b = var.x, c = null }`,
		"unknown string next to a null": `a = ["x-${var.y}", null]`,
		"function call":                 `a = [upper("x"), null]`,
	} {
		t.Run(name, func(t *testing.T) {
			if got, want := hclToJSON(t, in+"\n"), "{\"a\":null}\n"; got != want {
				t.Fatalf("expected %q, got %q", want, got)
			}
		})
	}
}

func TestHCL_NullRoundTrip(t *testing.T) {
	in := `a = [1, null, "x"]
b = [{
  c = null
}, null]
d = null
e {
  f = null
  g = [null]
}
`
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(in))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := writeHCL(t, v)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != in {
		t.Fatalf("expected %q, got %q", in, string(got))
	}
}
