package json_test

import (
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/json"
)

// go-json v0.10.6 panicked with an index out of range when an unterminated
// string contained enough invalid UTF-8 to run past its read buffer.
func TestJSONReader_InvalidUTF8(t *testing.T) {
	read := func(t *testing.T, input string) (string, error) {
		t.Helper()
		r, err := json.JSON.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		v, err := r.Read([]byte(input))
		if err != nil {
			return "", err
		}
		if !v.IsString() {
			return "", nil
		}
		return v.StringValue()
	}

	invalid := strings.Repeat("\xff", 2000)

	for name, input := range map[string]string{
		"root string":       `"` + invalid,
		"long root string":  `"` + strings.Repeat("\xff", 20000),
		"map value":         `{"a": "` + invalid,
		"map key":           `{"` + invalid,
		"array item":        `[1, "` + invalid,
		"after valid bytes": `"` + "Â" + invalid,
	} {
		t.Run("unterminated "+name, func(t *testing.T) {
			if _, err := read(t, input); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	t.Run("terminated string", func(t *testing.T) {
		got, err := read(t, `"`+invalid+`"`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if exp := strings.Repeat("�", 2000); got != exp {
			t.Fatalf("expected invalid bytes to be replaced with U+FFFD, got %q", got)
		}
	})
}

// go-json v0.10.6 accepted truncated literals, e.g. reading `nul` as null.
func TestJSONReader_TruncatedLiterals(t *testing.T) {
	for _, input := range []string{`nul`, `tru`, `fals`, `[tru]`, `{"a": nul}`, `[1, fals]`} {
		t.Run(input, func(t *testing.T) {
			r, err := json.JSON.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := r.Read([]byte(input)); err == nil {
				t.Fatalf("expected an error, got %s", got.String())
			}
		})
	}
}
