package parser_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/selector"
	"github.com/tomwright/dasel/v3/selector/parser"
)

// nested returns a selector that nests open/close n times around inner.
func nested(open, inner, close string, n int) string {
	return strings.Repeat(open, n) + inner + strings.Repeat(close, n)
}

func TestParser_DepthLimit(t *testing.T) {
	shapes := []struct {
		name  string
		build func(n int) string
	}{
		{"groups", func(n int) string { return nested("(", "1", ")", n) }},
		{"arrays", func(n int) string { return nested("[", "1", "]", n) }},
		{"objects", func(n int) string { return nested("{a:", "1", "}", n) }},
		{"function args", func(n int) string { return nested("len(", "1", ")", n) }},
	}

	for _, s := range shapes {
		t.Run(s.name, func(t *testing.T) {
			t.Run("nesting at the limit succeeds", func(t *testing.T) {
				if _, err := selector.Parse(s.build(10_000)); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})

			t.Run("nesting one past the limit returns error", func(t *testing.T) {
				_, err := selector.Parse(s.build(10_001))
				if !errors.Is(err, parser.ErrMaxDepthExceeded) {
					t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
				}
			})

			// Large enough to overflow the goroutine stack without the limit.
			// A stack overflow is fatal and can't be recovered, so if the limit
			// is missing this test crashes the test binary rather than failing.
			t.Run("very deep nesting returns error instead of overflowing the stack", func(t *testing.T) {
				_, err := selector.Parse(s.build(500_000))
				if !errors.Is(err, parser.ErrMaxDepthExceeded) {
					t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
				}
			})
		})
	}

	t.Run("unary operators", func(t *testing.T) {
		_, err := selector.Parse(strings.Repeat("!", 500_000) + "true")
		if !errors.Is(err, parser.ErrMaxDepthExceeded) {
			t.Fatalf("expected ErrMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("limit is per nesting level, not per expression", func(t *testing.T) {
		// 20,000 sibling groups, none nested, must not trip the limit.
		sel := "[" + strings.TrimSuffix(strings.Repeat("(1),", 20_000), ",") + "]"
		if _, err := selector.Parse(sel); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
