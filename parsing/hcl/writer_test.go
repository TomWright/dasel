package hcl_test

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/model/orderedmap"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

type readWriteTestCase struct {
	in string
}

func (tc readWriteTestCase) run(t *testing.T) {
	r, err := hcl.HCL.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	w, err := hcl.HCL.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	in := []byte(tc.in)

	data, err := r.Read(in)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
		return
	}

	got, err := w.Write(data)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
		return
	}
	gotStr := string(got)

	if !cmp.Equal(tc.in, gotStr) {
		t.Errorf("unexpected output: %s", cmp.Diff(tc.in, gotStr))
	}
}

func TestHclReader_ReadWrite(t *testing.T) {
	t.Run("document a", readWriteTestCase{
		in: `io_mode = "async"
service {
  http {
    listen_addr = "127.0.0.1:8080"
    process {
      main {
        command = ["/usr/local/bin/awesome-app", "server"]
      }
      mgmt {
        command = ["/usr/local/bin/awesome-app", "mgmt"]
      }
      mgmt {
        command = ["/usr/local/bin/awesome-app", "mgmt2"]
      }
    }
  }
}
`,
	}.run)
}

func TestHclWriter_Attributes(t *testing.T) {
	w, err := hcl.HCL.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	in := orderedmap.NewMap().
		Set("a", 1).
		Set("block", orderedmap.NewMap().Set("x", 1).Set("long", "${y}")).
		Set("long_name", "a\nb").
		Set("nothing", nil).
		Set("list", []any{1, "two", []any{true}}).
		Set("objects", []any{1, orderedmap.NewMap().Set("k", "v").Set("a b", 2)}).
		Set("b", 1.5).
		// Setting a key again replaces its value.
		Set("a", 2)

	got, err := w.Write(model.NewValue(in))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	exp := `a         = 2
long_name = "a\nb"
nothing   = null
list      = [1, "two", [true]]
objects = [1, {
  "a b" = 2
  k     = "v"
}]
b = 1.5
block {
  x    = 1
  long = "$${y}"
}
`
	if !cmp.Equal(exp, string(got)) {
		t.Errorf("unexpected output: %s", cmp.Diff(exp, string(got)))
	}
}

func BenchmarkHclWriter_FlatMap(b *testing.B) {
	in := orderedmap.NewMap()
	for i := 0; i < 10000; i++ {
		in.Set(fmt.Sprintf("key_%d", i), i)
	}
	w, err := hcl.HCL.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := w.Write(model.NewValue(in)); err != nil {
			b.Fatal(err)
		}
	}
}
