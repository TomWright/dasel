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
