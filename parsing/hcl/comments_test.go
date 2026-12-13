package hcl_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
)

func readCommentedHCL(t *testing.T, in string, opts parsing.ReaderOptions) *model.Value {
	t.Helper()
	r, err := hcl.HCL.NewReader(opts)
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func writeCommentedHCL(t *testing.T, v *model.Value, opts parsing.WriterOptions) string {
	t.Helper()
	w, err := hcl.HCL.NewWriter(opts)
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// rewriteHCL reads and writes an HCL document.
func rewriteHCL(t *testing.T, in string) string {
	t.Helper()
	return writeCommentedHCL(t, readCommentedHCL(t, in, parsing.DefaultReaderOptions()), parsing.DefaultWriterOptions())
}

func getPath(t *testing.T, v *model.Value, path ...any) *model.Value {
	t.Helper()
	for _, p := range path {
		var err error
		switch p := p.(type) {
		case string:
			v, err = v.GetMapKey(p)
		case int:
			v, err = v.GetSliceIndex(p)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func TestHclComments_Read(t *testing.T) {
	in := `# doc head

# a head
a = 1 # a inline
// b head
b = "x" // b inline
/* c head
   over lines */
c = [ # c inline
  # one head
  1, /* one inline */
  2,
  # two after
]
d = <<EOT
text
EOT
# d after

resource "aws_instance" "web" { # web inline
  # ami head
  ami = "x"
}
item {
  x = 1
}
# second item head
item { # second item inline
  x = 2
}
m = {
  # quoted head
  "a b" = 1 # quoted inline
}

# doc foot
`
	root := readCommentedHCL(t, in, parsing.DefaultReaderOptions())

	tests := []struct {
		name string
		val  *model.Value
		exp  model.Comments
	}{
		{"root", root, model.Comments{Before: []string{"doc head"}, After: []string{"doc foot"}}},
		{"a", getPath(t, root, "a"), model.Comments{Before: []string{"a head"}, Inline: "a inline"}},
		{"b", getPath(t, root, "b"), model.Comments{Before: []string{"b head"}, Inline: "b inline"}},
		{"c", getPath(t, root, "c"), model.Comments{Before: []string{"c head", "over lines"}, Inline: "c inline"}},
		{"c[0]", getPath(t, root, "c", 0), model.Comments{Before: []string{"one head"}, Inline: "one inline"}},
		{"c[1]", getPath(t, root, "c", 1), model.Comments{After: []string{"two after"}}},
		{"d", getPath(t, root, "d"), model.Comments{After: []string{"d after"}}},
		{"web", getPath(t, root, "resource", "aws_instance", "web"), model.Comments{Inline: "web inline"}},
		{"web.ami", getPath(t, root, "resource", "aws_instance", "web", "ami"), model.Comments{Before: []string{"ami head"}}},
		{"item[0]", getPath(t, root, "item", 0), model.Comments{}},
		{"item[1]", getPath(t, root, "item", 1), model.Comments{Before: []string{"second item head"}, Inline: "second item inline"}},
		{"quoted key", getPath(t, root, "m", "a b"), model.Comments{Before: []string{"quoted head"}, Inline: "quoted inline"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.exp, tc.val.Comments()); diff != "" {
				t.Errorf("unexpected comments (-want +got):\n%s", diff)
			}
		})
	}
}

// commentedHCL is written by the HCL writer exactly as it is read.
const commentedHCL = `# doc head

# a head
a = 1 # a inline
# a after

c = [1, {
  x = 1
}] # c inline
b = [
  # one head
  1, # one inline
  [
    2, # two inline
    3,
  ],
  {
    # key head
    k = 1 # k inline
  },
]
service { # service inline
  # port head
  port = 8080 # port inline
}
# first item head
item { # first item inline
  x = 1
}
item {
  x = 2
}
# item after

# doc foot
`

func TestHclComments_RoundTrip(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		if diff := cmp.Diff(commentedHCL, rewriteHCL(t, commentedHCL)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
	t.Run("blocks read as arrays", func(t *testing.T) {
		opts := parsing.DefaultReaderOptions()
		opts.Ext["hcl-block-format"] = "array"
		got := writeCommentedHCL(t, readCommentedHCL(t, commentedHCL, opts), parsing.DefaultWriterOptions())
		if diff := cmp.Diff(commentedHCL, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

func TestHclComments_Write(t *testing.T) {
	tests := []struct {
		name string
		in   string
		exp  string
	}{
		{
			name: "comment markers",
			in: `// slash
a = 1 // a inline
/* block
   comment */
b = 2 /* b inline */
`,
			exp: `# slash
a = 1 # a inline
# block
# comment
b = 2 # b inline
`,
		},
		{
			name: "block comment with its markers on lines of their own",
			in: `x = 1
/*
  about y
*/
y = 2
a {
  z = 1
  /*
    end of a
  */
}
`,
			exp: `x = 1
# about y
y = 2
a {
  z = 1
  # end of a
}
`,
		},
		{
			name: "comment after the closing brace of a block",
			in: `a {
  x = 1
} # end a
c { # start c
  y = 1
} # end c
b = 2
`,
			exp: `b = 2
a {
  x = 1
}
# end a

c { # start c
  y = 1
}
# end c
`,
		},
		{
			name: "comment after the closing bracket of a list",
			in: `l = [ # l inline
  1, # one
] # end l
b = 2
`,
			exp: `l = [ # l inline
  1,  # one
]
# end l

b = 2
`,
		},
		{
			// Attributes are written before blocks, and their comments go with them.
			name: "a block before an attribute",
			in: `# about b
b {
  x = 1 # x
}
# about a
a = 1 # a
`,
			exp: `# about a
a = 1 # a
# about b
b {
  x = 1 # x
}
`,
		},
		{
			name: "comment in a nested list",
			in: `n = [[1, # one
  2], [3]]
`,
			exp: `n = [
  [
    1, # one
    2,
  ],
  [3],
]
`,
		},
		{
			name: "comments in an object in a list",
			in: `f = [1, {
  # key c
  a = 1 # a inline
}]
`,
			exp: `f = [
  1,
  {
    # key c
    a = 1 # a inline
  },
]
`,
		},
		{
			name: "inline comment of a list holding an object",
			in:   "f = [1, {a = 1}] # f inline\n",
			exp: `f = [1, {
  a = 1
}] # f inline
`,
		},
		{
			name: "inline comment of a list written over several lines",
			in: `l = [ # l inline
  1, # one
]
`,
			exp: `l = [ # l inline
  1,  # one
]
`,
		},
		{
			name: "comments after list items",
			in: `l = [
  1,
  # one after

  2,
  # two after
]
`,
			exp: `l = [
  1,
  # one after

  2,
  # two after
]
`,
		},
		{
			name: "heredoc",
			in: `# h head
h = <<EOT
line one
line two
EOT
# h after

x = 1
`,
			exp: `# h head
h = "line one\nline two\n"
# h after

x = 1
`,
		},
		{
			name: "labelled blocks",
			in: `# resource head
resource "a" "b" { # b inline
  x = 1 # x inline
}
`,
			exp: `resource {
  a {
    # resource head
    b {     # b inline
      x = 1 # x inline
    }
  }
}
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rewriteHCL(t, tc.in)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			// Writing the output again must not change it.
			if diff := cmp.Diff(got, rewriteHCL(t, got)); diff != "" {
				t.Errorf("output changed when written again (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHclComments_Compact(t *testing.T) {
	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	got := writeCommentedHCL(t, readCommentedHCL(t, commentedHCL, parsing.DefaultReaderOptions()), opts)
	exp := `a = 1
c = [1, {
  x = 1
}]
b = [1, [2, 3], {
  k = 1
}]
service {
  port = 8080
}
item {
  x = 1
}
item {
  x = 2
}
`
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestHclComments_Selected(t *testing.T) {
	root := readCommentedHCL(t, `# doc head
# service head
service { # service inline
  # port head
  port = 1 # port inline
}

# doc foot
`, parsing.DefaultReaderOptions())

	got := writeCommentedHCL(t, getPath(t, root, "service"), parsing.DefaultWriterOptions())
	exp := `# port head
port = 1 # port inline
`
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestHclComments_ListOfBlocks(t *testing.T) {
	item := func(x int64, c model.Comments) *model.Value {
		m := model.NewMapValue()
		if err := m.SetMapKey("x", model.NewIntValue(x)); err != nil {
			t.Fatal(err)
		}
		m.SetComments(c)
		return m
	}
	list := model.NewSliceValue()
	for _, v := range []*model.Value{
		item(1, model.Comments{Before: []string{"first head"}, Inline: "first inline"}),
		item(2, model.Comments{}),
	} {
		if err := list.Append(v); err != nil {
			t.Fatal(err)
		}
	}
	list.SetComments(model.Comments{Before: []string{"list head"}, Inline: "list inline", After: []string{"list after"}})
	root := model.NewMapValue()
	if err := root.SetMapKey("item", list); err != nil {
		t.Fatal(err)
	}

	got := writeCommentedHCL(t, root, parsing.DefaultWriterOptions())
	exp := `# list head
# list inline
# first head
item { # first inline
  x = 1
}
item {
  x = 2
}
# list after
`
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

// TestHclWriter_Names checks names that aren't valid identifiers are written
// as they are, as hclwrite writes them, rather than being split up.
func TestHclWriter_Names(t *testing.T) {
	root := model.NewMapValue()
	set := func(m *model.Value, k string, v *model.Value) {
		if err := m.SetMapKey(k, v); err != nil {
			t.Fatal(err)
		}
	}
	set(root, "$args", model.NewIntValue(1))
	set(root, "1st", model.NewIntValue(2))
	set(root, "a/b", model.NewIntValue(3))
	set(root, "#text", model.NewIntValue(4))
	m := model.NewMapValue()
	k := model.NewMapValue()
	set(k, "z", model.NewIntValue(1))
	set(m, `k"`, k)
	set(root, "m", m)
	n := model.NewMapValue()
	o := model.NewMapValue()
	set(o, "p", model.NewIntValue(1))
	set(n, "o", o)
	set(root, "n", n)

	got := writeCommentedHCL(t, root, parsing.DefaultWriterOptions())
	exp := `$args = 1
1st   = 2
a/b   = 3
#text = 4
m {
  k" {
    z = 1
  }
}
n {
  o {
    p = 1
  }
}
`
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}
