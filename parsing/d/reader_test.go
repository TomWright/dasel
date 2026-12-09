package json

import (
	"errors"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/selector/parser"
)

// The dasel reader runs its input through the selector parser, so untrusted
// data read with -i dasel must hit the parser's depth limit rather than
// overflowing the stack.
func TestDaselReader_DepthLimit(t *testing.T) {
	r, err := newDaselReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("deeply nested input returns error", func(t *testing.T) {
		const depth = 500_000
		data := []byte(strings.Repeat("(", depth) + "1" + strings.Repeat(")", depth))
		_, err := r.Read(data)
		if !errors.Is(err, parser.ErrMaxDepthExceeded) {
			t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("normal input succeeds", func(t *testing.T) {
		got, err := r.Read([]byte("{a: [1, (2), {b: 3}]}"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.IsNull() {
			t.Fatal("expected a value, got null")
		}
	})
}
