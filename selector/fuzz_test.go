package selector_test

import (
	"testing"
	"time"

	"github.com/tomwright/dasel/v3/selector"
)

// FuzzParse checks that parsing an arbitrary selector never panics, crashes or
// hangs. Errors are fine.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		`foo.bar[0].baz`,
		`users.filter(age > 18 && name != "x").map(name)`,
		`{a: 1, b: [1, 2, ...$x], "c": (1 + 2) * 3}`,
		`$this.each($this = $this + 1)`,
		`a ?? b ?? "default"`,
		`if (x) { 1 } elseif (y) { 2 } else { 3 }`,
		`name[1:3] reverse(name) len(name) == 3`,
		`..foo search(key == "x")`,
		`sortBy($this, desc).groupBy(type)`,
		`!(-1 =~ "a.*") || x <= 2.5e3`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			t.Skip()
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = selector.Parse(s)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("parse did not finish within 10s for selector %q", s)
		}
	})
}
