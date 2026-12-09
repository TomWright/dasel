package hcl_test

import (
	"errors"
	"strings"
	"testing"

	hclv2 "github.com/hashicorp/hcl/v2"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

// The reader used to ignore parse errors and return whatever hclsyntax had
// managed to parse, so invalid input read as a partial document.
func TestHCLReader_ParseErrors(t *testing.T) {
	read := func(t *testing.T, input string) error {
		t.Helper()
		r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Read([]byte(input))
		if err == nil {
			t.Fatalf("expected an error, got %s", got.String())
		}
		return err
	}

	for name, input := range map[string]string{
		"two attributes on one line": "a = 1 b = 2\n",
		"unclosed list":              "a = 1\nb = [1, 2\nc = 3\n",
		"unterminated string":        "a = \"unterminated\n",
		"stray closing brace":        "a = 1\n}\nb = 2\n",
		"unclosed block":             "a = 1\nblock {\n  x = 1\n",
		"quoted argument name":       "\"a\" = 1\n",
		"attribute redefined":        "a = 1\na = 2\n",
	} {
		t.Run(name, func(t *testing.T) {
			_ = read(t, input)
		})
	}

	t.Run("error includes position", func(t *testing.T) {
		err := read(t, "a = 1 b = 2\n")
		if !strings.HasPrefix(err.Error(), "input:1,7-8: ") {
			t.Fatalf("expected error to start with the position, got %q", err.Error())
		}
		var diags hclv2.Diagnostics
		if !errors.As(err, &diags) {
			t.Fatalf("expected hcl.Diagnostics, got %T", err)
		}
	})
}
