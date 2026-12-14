package kdl_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/kdl"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

func readKDL(t *testing.T, in string) *model.Value {
	t.Helper()
	v, err := mustReader(t, kdl.KDL).Read([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func writeKDL(t *testing.T, v *model.Value, opts parsing.WriterOptions) string {
	t.Helper()
	w, err := kdl.KDL.NewWriter(opts)
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// rewriteKDL reads and writes a KDL document.
func rewriteKDL(t *testing.T, in string) string {
	t.Helper()
	return writeKDL(t, readKDL(t, in), parsing.DefaultWriterOptions())
}

func kdlPath(t *testing.T, v *model.Value, path ...any) *model.Value {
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

func TestKdlComments_Read(t *testing.T) {
	in := `// doc head

// a head
a 1 // a inline
/* b head /* nested */
   over lines */
b 2 /* b inline */
server port=1 { // server inline
    // host head
    host "x" // host inline
    // host after

    tls #true
}
text """
    multi
    line
    """ // text inline
c 3
/-skipped { // inside
    x 1 // x inline
}
d 4 /-"skipped" // d inline
e 5 /-{
    // inside
} // e inline
/-f 6 // f inline
g 7

// doc foot
`
	root := readKDL(t, in)

	tests := []struct {
		name string
		val  *model.Value
		exp  model.Comments
	}{
		{"root", root, model.Comments{Before: []string{"doc head"}, After: []string{"doc foot"}}},
		{"a", kdlPath(t, root, "a"), model.Comments{Before: []string{"a head"}, Inline: "a inline"}},
		{"b", kdlPath(t, root, "b"), model.Comments{Before: []string{"b head /* nested */", "over lines"}, Inline: "b inline"}},
		{"server", kdlPath(t, root, "server"), model.Comments{Inline: "server inline"}},
		{"server.port", kdlPath(t, root, "server", "port"), model.Comments{}},
		{"server.host", kdlPath(t, root, "server", "host"), model.Comments{Before: []string{"host head"}, Inline: "host inline", After: []string{"host after"}}},
		{"text", kdlPath(t, root, "text"), model.Comments{Inline: "text inline"}},
		{"c", kdlPath(t, root, "c"), model.Comments{}},
		{"d", kdlPath(t, root, "d"), model.Comments{Inline: "d inline"}},
		{"e", kdlPath(t, root, "e"), model.Comments{Inline: "e inline"}},
		{"g", kdlPath(t, root, "g"), model.Comments{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.exp, tc.val.Comments()); diff != "" {
				t.Errorf("unexpected comments (-want +got):\n%s", diff)
			}
		})
	}
}

// commentedKDL is written by the KDL writer exactly as it is read.
const commentedKDL = `// doc head

// name head
name "app" // name inline
// name after

server port=8080 { // server inline
  // host head
  host "localhost" // host inline
  tls enabled=#true
}
// first item head
item 1 // first item inline
item 2
// item after

// doc foot
`

func TestKdlComments_RoundTrip(t *testing.T) {
	if diff := cmp.Diff(commentedKDL, rewriteKDL(t, commentedKDL)); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestKdlComments_Write(t *testing.T) {
	tests := []struct {
		name string
		in   string
		exp  string
	}{
		{
			name: "block comments",
			in: `/* a head
   /* nested */ */
a 1 /* a inline */
`,
			exp: `// a head
// /* nested */
a 1 // a inline
`,
		},
		{
			name: "block comment with its markers on lines of their own",
			in: `x 1
/*
  about y
*/
y 2
a {
  z 1
  /*
    end of a
  */
}
`,
			exp: `x 1
// about y
y 2
a {
  z 1
  // end of a
}
`,
		},
		{
			name: "comment after the closing brace of a node",
			in: `a {
  x 1 // x
} // end a
c { // start c
  y 1 // y
} // end c
b 2
`,
			exp: `a {
  x 1 // x
}
// end a

c { // start c
  y 1 // y
}
// end c

b 2
`,
		},
		{
			name: "inline comment after a multi-line string",
			in: `a """
    x
    """ // after
b 2
`,
			exp: `a "x" // after
b 2
`,
		},
		{
			name: "comments in slashdashed code",
			in: `b 1
/-c { // inside
    x 1
}
d 2 /-{
    // inside
}
`,
			exp: `b 1
d 2
`,
		},
		{
			name: "commented property",
			in: `server port=1 {
    child 1 // c
}
`,
			exp: `server port=1 {
  child 1 // c
}
`,
		},
		{
			name: "properties after a commented scalar keep their order",
			in: `server {
    // host head
    host "x"
    sub a=1
    port 1
}
`,
			exp: `server {
  // host head
  host "x"
  sub a=1
  port 1
}
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rewriteKDL(t, tc.in)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			// Writing the output again must not change it.
			if diff := cmp.Diff(got, rewriteKDL(t, got)); diff != "" {
				t.Errorf("output changed when written again (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKdlComments_Compact(t *testing.T) {
	opts := parsing.DefaultWriterOptions()
	opts.Compact = true
	tests := []struct {
		name string
		in   string
		exp  string
	}{
		{
			name: "commented scalar is a property",
			in: `server port=1 {
    child 1 // c
}
`,
			exp: `server port=1 child=1`,
		},
		{
			name: "document",
			in:   commentedKDL,
			exp:  `name "app";server port=8080 host="localhost"{tls enabled=#true;};item 1;item 2`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := writeKDL(t, readKDL(t, tc.in), opts)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// TestKdlComments_KeyOrder checks comments don't change the order keys are
// read back in, as scalars with comments are written as child nodes rather
// than properties.
func TestKdlComments_KeyOrder(t *testing.T) {
	tests := []struct {
		name string
		in   string
		exp  string
	}{
		{
			name: "first commented",
			in: `server:
  # host head
  host: x
  port: 1
`,
			exp: `server {
  // host head
  host "x"
  port 1
}
`,
		},
		{
			name: "second commented",
			in: `server:
  host: x
  port: 1 # port inline
`,
			exp: `server host="x" {
  port 1 // port inline
}
`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, err := mustReader(t, yaml.YAML).Read([]byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			got := writeKDL(t, v, parsing.DefaultWriterOptions())
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			keys, err := kdlPath(t, readKDL(t, got), "server").MapKeys()
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]string{"host", "port"}, keys); diff != "" {
				t.Errorf("unexpected key order (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKdlComments_Selected(t *testing.T) {
	root := readKDL(t, `// doc head
// title head
title "x" // title inline
// server head
server { // server inline
    // port head
    port 1 // port inline
}

// doc foot
`)
	yamlRoot, err := mustReader(t, yaml.YAML).Read([]byte(`# tags head
tags: [a, b] # tags inline
`))
	if err != nil {
		t.Fatal(err)
	}
	yamlScalar, err := mustReader(t, yaml.YAML).Read([]byte(`# doc head
5 # doc inline
`))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		val  *model.Value
		exp  string
	}{
		{"scalar", kdlPath(t, root, "title"), "root \"x\"\n"},
		{"slice", kdlPath(t, yamlRoot, "tags"), "root \"a\" \"b\"\n"},
		{"map", kdlPath(t, root, "server"), "// port head\nport 1 // port inline\n"},
		{"scalar document", yamlScalar, "// doc head\nroot 5 // doc inline\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := writeKDL(t, tc.val, parsing.DefaultWriterOptions())
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKdlComments_ListInline(t *testing.T) {
	v, err := mustReader(t, yaml.YAML).Read([]byte(`r:
  tags: # list inline
    - x # x inline
    - y
`))
	if err != nil {
		t.Fatal(err)
	}
	got := writeKDL(t, v, parsing.DefaultWriterOptions())
	exp := `r {
  // list inline
  tags "x" // x inline
  tags "y"
}
`
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}
