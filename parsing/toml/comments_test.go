package toml_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
	"github.com/tomwright/dasel/v3/parsing/toml"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

// convert reads in as the from format and writes it as the to format.
func convert(t *testing.T, from, to parsing.Format, in string) string {
	t.Helper()
	r, err := from.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	w, err := to.NewWriter(parsing.DefaultWriterOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

type tomlCommentCase struct {
	in string
	// out is the expected output, if it is not the same as in.
	out string
}

func (tc tomlCommentCase) run(t *testing.T) {
	exp := tc.out
	if exp == "" {
		exp = tc.in
	}
	got := convert(t, toml.TOML, toml.TOML, tc.in)
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	// The output must read back the same way.
	if again := convert(t, toml.TOML, toml.TOML, got); again != got {
		t.Errorf("output changed when read back (-first +second):\n%s", cmp.Diff(got, again))
	}
}

func TestTomlComments_RoundTrip(t *testing.T) {
	t.Run("array of tables", tomlCommentCase{
		in: `# about products
[[products]] # first
name = 'Hammer' # name
# after name

# before the second
[[products]] # second
name = 'Nail'

[[products]]
# only in the third

[other]
x = 1
`,
	}.run)

	t.Run("table header inline comments", tomlCommentCase{
		in: `[server] # the server
port = 80

[server.tls] # tls settings
cert = 'c'
`,
	}.run)

	t.Run("dotted keys", tomlCommentCase{
		in: `# about c
a.b.c = 1 # c inline
d = 2 # d inline
`,
		out: `d = 2 # d inline

[a]
[a.b]
# about c
c = 1 # c inline
`,
	}.run)

	t.Run("multi-line arrays", tomlCommentCase{
		in: `arr = [
  # before one
  1, # one
  2, # two
  # after two
] # arr inline
`,
		out: `arr = [
  # before one
  1, # one
  2, # two
  # after two
] # arr inline
`,
	}.run)

	t.Run("arrays and inline tables over several lines in an array", tomlCommentCase{
		in: `x = [
  [
    1, # one
  ], # nested
  # after nested
  [1, [2,
    3]], # deeper
  {a = 1, b = [2,
    3]}, # table
  's]', # string
]
`,
		out: `x = [
  [
    1, # one
  ], # nested
  # after nested
  [1, [2, 3]], # deeper
  {a = 1, b = [2, 3]}, # table
  's]', # string
]
`,
	}.run)

	t.Run("inline tables keep the comment on their line", tomlCommentCase{
		in: `# before t
t = {a = 1, b = {c = 2}} # t inline
`,
	}.run)

	t.Run("empty table", tomlCommentCase{
		in: `[a]
# only in a

[b]
y = 1
`,
	}.run)

	t.Run("empty table at the end", tomlCommentCase{
		in: `x = 1

[a]
# only in a
`,
	}.run)
}

func TestTomlWriter_MultilineStrings(t *testing.T) {
	t.Run("basic and literal strings at every depth", tomlCommentCase{
		in: `ml = """
line1
line2"""
lit = '''
raw\n
text''' # lit inline
single = """one line"""

[t]
nested = """
a
b"""

[[arr]]
item = """
x
y"""
`,
		// Literal strings are written as basic strings, as go-toml writes them.
		out: `ml = """
line1
line2"""
lit = """
raw\\n
text""" # lit inline
single = 'one line'

[t]
nested = """
a
b"""

[[arr]]
item = """
x
y"""
`,
	}.run)

	t.Run("inline tables and arrays are written on one line", tomlCommentCase{
		in: `arr = ["""
a
b"""]
t = {m = """
c
d"""}
`,
		out: `arr = ["a\nb"]
t = {m = "c\nd"}
`,
	}.run)
}

func TestTomlWriter_NestedKeyOrder(t *testing.T) {
	tomlCommentCase{
		in: `zeta = 1
alpha = 2

[t]
z = 1
a = 2

[t.sub]
y = 1
b = 2

[[list]]
z = 1
a = 2
`,
	}.run(t)
}

func TestTomlComments_FromYAML(t *testing.T) {
	t.Run("comments after a table come before its sub tables", func(t *testing.T) {
		in := `a:
  x: 1
  b:
    y: 2
# after a

z: 1
`
		got := convert(t, yaml.YAML, toml.TOML, in)
		exp := `z = 1

[a]
x = 1
# after a

[a.b]
y = 2
`
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}

		r, err := toml.TOML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		v, err := r.Read([]byte(got))
		if err != nil {
			t.Fatal(err)
		}
		y, err := v.GetMapKey("a")
		if err == nil {
			y, err = y.GetMapKey("b")
		}
		if err == nil {
			y, err = y.GetMapKey("y")
		}
		if err != nil {
			t.Fatal(err)
		}
		if c := y.Comments(); !c.IsEmpty() {
			t.Errorf("expected no comments on a.b.y, got %+v", c)
		}
	})

	t.Run("comments after a table and after its last value", func(t *testing.T) {
		in := `s:
  k: v
  # kA
# sA

t:
  x: 1
`
		got := convert(t, yaml.YAML, toml.TOML, in)
		exp := `[s]
k = 'v'
# kA
# sA

[t]
x = 1
`
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
		if again := convert(t, toml.TOML, toml.TOML, got); again != got {
			t.Errorf("output changed when read back (-first +second):\n%s", cmp.Diff(got, again))
		}
	})

	t.Run("comments of null values are kept where they were", func(t *testing.T) {
		in := `a: 1
# about b
b: null # b inline
c: 2
`
		got := convert(t, yaml.YAML, toml.TOML, in)
		exp := `a = 1
# about b
# b inline
c = 2
`
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

// Selecting part of a document writes the comments within it, but not the
// comments around it.
func TestTomlComments_Selected(t *testing.T) {
	r, err := toml.TOML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	root, err := r.Read([]byte(`# doc head

# a head
a = 1 # a inline

# s head
[s] # s inline
# k head
k = 1 # k inline
# k after

# doc foot
`))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, key, exp string
	}{
		{"table", "s", "# k head\nk = 1 # k inline\n# k after\n"},
		{"scalar", "a", "1\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, err := root.GetMapKey(tc.key)
			if err != nil {
				t.Fatal(err)
			}
			w, err := toml.TOML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			out, err := w.Write(v)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.exp, string(out)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTomlComments_EmptyBlocks(t *testing.T) {
	r, err := toml.TOML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(`[a]
# only in a

[[x]]
# only in x

[[x]]
z = 1

[b]
# before y
y = 1
`))
	if err != nil {
		t.Fatal(err)
	}
	get := func(path ...any) *model.Value {
		t.Helper()
		cur := v
		for _, p := range path {
			var err error
			switch p := p.(type) {
			case string:
				cur, err = cur.GetMapKey(p)
			case int:
				cur, err = cur.GetSliceIndex(p)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return cur
	}
	tests := []struct {
		name string
		val  *model.Value
		exp  model.Comments
	}{
		{"a", get("a"), model.Comments{After: []string{"only in a"}}},
		{"x[0]", get("x", 0), model.Comments{After: []string{"only in x"}}},
		{"x[1]", get("x", 1), model.Comments{}},
		{"b", get("b"), model.Comments{}},
		{"b.y", get("b", "y"), model.Comments{Before: []string{"before y"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.exp, tc.val.Comments()); diff != "" {
				t.Errorf("unexpected comments (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTomlComments_Headers(t *testing.T) {
	t.Run("a comment after a table header, followed by a blank line, comes before the first key", tomlCommentCase{
		in: `[t]
# about a

a = 1
`,
		out: `[t]
# about a
a = 1
`,
	}.run)
	t.Run("a comment after an empty table stays after it", tomlCommentCase{
		in: `[t]
# after t

[u]
b = 2
`,
	}.run)
	t.Run("an array of tables keeps its inline comment when the first table has one", func(t *testing.T) {
		got := convert(t, hcl.HCL, toml.TOML, `a = [ # list inline
  { # first inline
    n = 1
  },
  {
    n = 2
  },
]
`)
		exp := `# list inline
[[a]] # first inline
n = 1

[[a]]
n = 2
`
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

func TestTomlWriter_NonTableValues(t *testing.T) {
	write := func(t *testing.T, in string, compact bool) string {
		t.Helper()
		r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
		if err != nil {
			t.Fatal(err)
		}
		opts := parsing.DefaultWriterOptions()
		opts.Compact = compact
		w, err := toml.TOML.NewWriter(opts)
		if err != nil {
			t.Fatal(err)
		}
		v, err := r.Read([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	tables := `d:
  - a: 1 # one
  - null
  - c: 3
`
	t.Run("a null among tables is an empty table", func(t *testing.T) {
		exp := `[[d]]
a = 1 # one

[[d]]
[[d]]
c = 3
`
		if diff := cmp.Diff(exp, write(t, tables, false)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
	t.Run("a null among inline tables is an empty table", func(t *testing.T) {
		exp := "d = [{a = 1}, {}, {c = 3}]\n"
		if diff := cmp.Diff(exp, write(t, tables, true)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
	t.Run("a list at the top level is written on one line", func(t *testing.T) {
		exp := "['x', 'y']\n"
		if diff := cmp.Diff(exp, write(t, "- x # c\n- y\n", false)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}
