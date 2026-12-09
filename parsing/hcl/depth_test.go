package hcl_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

func readHCL(t *testing.T, data string) error {
	t.Helper()
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_, err = r.Read([]byte(data))
	return err
}

func nested(prefix, open, inner, close, suffix string, n int) string {
	return prefix + strings.Repeat(open, n) + inner + strings.Repeat(close, n) + suffix
}

// Each shape the hclsyntax parser recurses on. levels is how many levels of the
// shape fit within the 10,000 limit.
var depthShapes = []struct {
	name   string
	build  func(n int) string
	levels int
}{
	{"blocks", func(n int) string { return nested("", "b {\n", "x = 1\n", "}\n", "", n) }, 10_000},
	{"tuples", func(n int) string { return nested("x = ", "[", "1", "]", "\n", n) }, 10_000},
	{"objects", func(n int) string { return nested("x = ", "{a = ", "1", "}", "\n", n) }, 10_000},
	{"parens", func(n int) string { return nested("x = ", "(", "1", ")", "\n", n) }, 10_000},
	{"function calls", func(n int) string { return nested("x = ", "abs(", "1", ")", "\n", n) }, 10_000},
	{"not", func(n int) string { return nested("x = ", "!", "true", "", "\n", n) }, 10_000},
	{"negation", func(n int) string { return nested("x = ", "-", "1", "", "\n", n) }, 10_000},
	{"conditionals", func(n int) string { return nested("x = ", "true ? 1 : ", "1", "", "\n", n) }, 10_000},
	// A quoted template and an interpolation are a level each.
	{"interpolation", func(n int) string { return nested("x = ", `"${`, "1", `}"`, "\n", n) }, 5_000},
	// Each directive is a level, plus one for the surrounding quotes and one for
	// the %{ } holding the innermost directive while its condition is parsed.
	{"template if", func(n int) string { return nested(`x = "`, "%{ if true }", "a", "%{ endif }", "\"\n", n) }, 9_998},
	{"template for", func(n int) string {
		return nested(`x = "`, "%{ for v in x }", "a", "%{ endfor }", "\"\n", n)
	}, 9_998},
	{"template if with strip markers", func(n int) string {
		return nested(`x = "`, "%{~ if true ~}", "a", "%{~ endif ~}", "\"\n", n)
	}, 9_998},
}

func TestHclReader_DepthLimit(t *testing.T) {
	for _, s := range depthShapes {
		t.Run(s.name, func(t *testing.T) {
			t.Run("nesting one past the limit returns error", func(t *testing.T) {
				err := readHCL(t, s.build(s.levels+1))
				if !errors.Is(err, hcl.ErrHCLMaxDepthExceeded) {
					t.Fatalf("expected ErrHCLMaxDepthExceeded, got %v", err)
				}
			})
		})
	}

	// Objects and tuples are left out because decoding 10,000 levels of them is
	// slow, not because they behave differently.
	for _, name := range []string{"blocks", "parens", "not", "conditionals", "template if"} {
		t.Run(name+" nesting at the limit succeeds", func(t *testing.T) {
			for _, s := range depthShapes {
				if s.name != name {
					continue
				}
				if err := readHCL(t, s.build(s.levels)); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}

	// Large enough to overflow the goroutine stack inside hclsyntax.ParseConfig
	// without the limit. A stack overflow is fatal and can't be recovered, so if
	// the limit is missing these crash the test binary rather than failing.
	t.Run("very deep nesting returns error instead of overflowing the stack", func(t *testing.T) {
		for _, s := range depthShapes {
			if s.name != "blocks" && s.name != "tuples" && s.name != "not" {
				continue
			}
			t.Run(s.name, func(t *testing.T) {
				err := readHCL(t, s.build(300_000))
				if !errors.Is(err, hcl.ErrHCLMaxDepthExceeded) {
					t.Fatalf("expected ErrHCLMaxDepthExceeded, got %v", err)
				}
			})
		}
	})

	t.Run("unbalanced closing tokens do not offset the depth", func(t *testing.T) {
		data := strings.Repeat("}", 20_000) + nested("", "b {\n", "x = 1\n", "}\n", "", 10_001)
		err := readHCL(t, data)
		if !errors.Is(err, hcl.ErrHCLMaxDepthExceeded) {
			t.Fatalf("expected ErrHCLMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("endif in a nested template does not close an outer if", func(t *testing.T) {
		// Each unit opens an if in one template and an endif in a nested one.
		// Counted per template that's 3 levels a unit (12,001 here). If the endif
		// cancelled the outer if it would only be 2 (8,001) and slip under.
		unit := `%{ if true }${"%{ endif }`
		data := `x = "` + strings.Repeat(unit, 4_000) + `"` + "\n"
		err := readHCL(t, data)
		if !errors.Is(err, hcl.ErrHCLMaxDepthExceeded) {
			t.Fatalf("expected ErrHCLMaxDepthExceeded, got %v", err)
		}
	})

	// Things that appear many times in large real documents but don't nest must
	// not count towards the limit.
	t.Run("wide documents are not mistaken for deep ones", func(t *testing.T) {
		const n = 20_000
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "attr%d = -%d\n", i, i)
		}
		b.WriteString("list = [\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "  -%d,\n", i)
		}
		b.WriteString("]\n")
		b.WriteString("obj = {\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "  k%d = !true\n", i)
		}
		b.WriteString("}\n")
		b.WriteString("cond = [" + strings.TrimSuffix(strings.Repeat("true ? -1 : 1, ", n), ", ") + "]\n")
		b.WriteString(`tmpl = "` + strings.Repeat("%{ if true }a%{ endif }${-1}", n) + `"` + "\n")
		for i := 0; i < n; i++ {
			b.WriteString("blk {\n  x = -1\n}\n")
		}

		if err := readHCL(t, b.String()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
