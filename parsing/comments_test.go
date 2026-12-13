package parsing_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/hcl"
	"github.com/tomwright/dasel/v3/parsing/ini"
	"github.com/tomwright/dasel/v3/parsing/kdl"
	"github.com/tomwright/dasel/v3/parsing/toml"
	"github.com/tomwright/dasel/v3/parsing/xml"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

// commentDoc is a document with comments in every position, as written by its format.
type commentDoc struct {
	format parsing.Format
	doc    string
	// noLists is true for formats that can't hold the list d.
	noLists bool
	// repeatedLists is true for formats that write a list as repeated
	// entries, where the list's own comments are read back onto its first item.
	repeatedLists bool
}

var commentDocs = []commentDoc{
	{
		format: yaml.YAML,
		doc: `# doc head

# a head
a: 1 # a inline
# b head
b: # b inline
    # c head
    c: 2 # c inline
    # c after
# d head
d:
    - 1 # item inline
    # item head
    - 2
    # item after

# doc foot
`,
	},
	{
		format: toml.TOML,
		doc: `# doc head

# a head
a = 1 # a inline
# d head
d = [
  1, # item inline
  # item head
  2,
  # item after
]

# b head
[b] # b inline
# c head
c = 2 # c inline
# c after

# doc foot
`,
	},
	{
		format: hcl.HCL,
		doc: `# doc head

# a head
a = 1 # a inline
# d head
d = [
  1, # item inline
  # item head
  2,
  # item after
]
# b head
b { # b inline
  # c head
  c = 2 # c inline
  # c after
}

# doc foot
`,
	},
	{
		format: kdl.KDL,
		doc: `// doc head

// a head
a 1 // a inline
// b head
b { // b inline
  // c head
  c 2 // c inline
  // c after
}
// d head
d 1 // item inline
// item head
d 2
// item after

// doc foot
`,
		repeatedLists: true,
	},
	{
		format: xml.XML,
		doc: `<!-- doc head -->

<!-- a head -->
<a>1</a> <!-- a inline -->

<!-- b head -->
<b> <!-- b inline -->
  <!-- c head -->
  <c>2</c> <!-- c inline -->
  <!-- c after -->
</b>

<!-- d head -->
<d>1</d> <!-- item inline -->

<!-- item head -->
<d>2</d>
<!-- item after -->

<!-- doc foot -->
`,
		repeatedLists: true,
	},
	{
		format: ini.INI,
		doc: `; doc head

; a head
a = 1 ; a inline

; b head
[b] ; b inline
; c head
c = 2 ; c inline
; c after

; doc foot
`,
		noLists: true,
	},
}

// commentPath is a value in a comment document, along with the comments it should have.
type commentPath struct {
	path []any
	exp  model.Comments
}

// expectedComments returns the comments each value of a comment document
// should have, once read from or converted through the given documents.
func expectedComments(docs ...commentDoc) []commentPath {
	noLists, repeatedLists := false, false
	for _, d := range docs {
		noLists = noLists || d.noLists
		repeatedLists = repeatedLists || d.repeatedLists
	}

	res := []commentPath{
		{nil, model.Comments{Before: []string{"doc head"}, After: []string{"doc foot"}}},
		{[]any{"a"}, model.Comments{Before: []string{"a head"}, Inline: "a inline"}},
		{[]any{"b"}, model.Comments{Before: []string{"b head"}, Inline: "b inline"}},
		{[]any{"b", "c"}, model.Comments{Before: []string{"c head"}, Inline: "c inline", After: []string{"c after"}}},
	}
	if noLists {
		return res
	}
	if repeatedLists {
		return append(res,
			commentPath{[]any{"d"}, model.Comments{}},
			commentPath{[]any{"d", 0}, model.Comments{Before: []string{"d head"}, Inline: "item inline"}},
			commentPath{[]any{"d", 1}, model.Comments{Before: []string{"item head"}, After: []string{"item after"}}},
		)
	}
	return append(res,
		commentPath{[]any{"d"}, model.Comments{Before: []string{"d head"}}},
		commentPath{[]any{"d", 0}, model.Comments{Inline: "item inline"}},
		commentPath{[]any{"d", 1}, model.Comments{Before: []string{"item head"}, After: []string{"item after"}}},
	)
}

func readCommentDoc(t *testing.T, format parsing.Format, doc string) *model.Value {
	t.Helper()
	r, err := format.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.Read([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func writeCommentDoc(t *testing.T, format parsing.Format, v *model.Value, options parsing.WriterOptions) string {
	t.Helper()
	w, err := format.NewWriter(options)
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func assertComments(t *testing.T, root *model.Value, expected []commentPath) {
	t.Helper()
	for _, e := range expected {
		v := root
		for _, p := range e.path {
			var err error
			switch p := p.(type) {
			case string:
				v, err = v.GetMapKey(p)
			case int:
				v, err = v.GetSliceIndex(p)
			}
			if err != nil {
				t.Fatalf("%v: %s", e.path, err)
			}
		}
		got := v.Comments()
		if v == root {
			got = root.DocumentComments()
		}
		if diff := cmp.Diff(e.exp, got); diff != "" {
			t.Errorf("unexpected comments at %v (-want +got):\n%s", e.path, diff)
		}
	}
}

func TestComments_Read(t *testing.T) {
	for _, d := range commentDocs {
		t.Run(d.format.String(), func(t *testing.T) {
			root := readCommentDoc(t, d.format, d.doc)
			assertComments(t, root, expectedComments(d))
		})
	}
}

func TestComments_RoundTrip(t *testing.T) {
	for _, d := range commentDocs {
		t.Run(d.format.String(), func(t *testing.T) {
			root := readCommentDoc(t, d.format, d.doc)
			got := writeCommentDoc(t, d.format, root, parsing.DefaultWriterOptions())
			if diff := cmp.Diff(d.doc, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// TestComments_CRLF checks that comments are read from documents with \r\n
// line breaks without the \r, and are written back as they are from the
// same document with \n line breaks.
func TestComments_CRLF(t *testing.T) {
	for _, d := range commentDocs {
		t.Run(d.format.String(), func(t *testing.T) {
			root := readCommentDoc(t, d.format, strings.ReplaceAll(d.doc, "\n", "\r\n"))
			assertComments(t, root, expectedComments(d))
			got := writeCommentDoc(t, d.format, root, parsing.DefaultWriterOptions())
			if diff := cmp.Diff(d.doc, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestComments_CrossFormat(t *testing.T) {
	for _, from := range commentDocs {
		for _, to := range commentDocs {
			if from.format == to.format {
				continue
			}
			t.Run(from.format.String()+" to "+to.format.String(), func(t *testing.T) {
				root := readCommentDoc(t, from.format, from.doc)
				if to.noLists {
					if err := root.DeleteMapKey("d"); err != nil {
						t.Fatal(err)
					}
				}
				out := writeCommentDoc(t, to.format, root, parsing.DefaultWriterOptions())
				got := readCommentDoc(t, to.format, out)
				assertComments(t, got, expectedComments(from, to))
				if t.Failed() {
					t.Logf("written %s:\n%s", to.format, out)
				}
			})
		}
	}
}

func TestComments_Compact(t *testing.T) {
	for _, d := range commentDocs {
		t.Run(d.format.String(), func(t *testing.T) {
			root := readCommentDoc(t, d.format, d.doc)
			options := parsing.DefaultWriterOptions()
			options.Compact = true
			got := writeCommentDoc(t, d.format, root, options)
			hasComments := strings.Contains(got, "head")
			// XML has always kept comments in compact output.
			if wantComments := d.format == xml.XML; hasComments != wantComments {
				t.Errorf("expected comments in compact output: %v, got:\n%s", wantComments, got)
			}
		})
	}
}

func TestCommentLine(t *testing.T) {
	tests := []struct {
		marker, text, exp string
	}{
		{"#", "", "#"},
		{"#", "note", "# note"},
		{"#", "# Section", "## Section"},
		{"#", "#########", "##########"},
		{"//", "/ doc", "/// doc"},
		{";", "; twice", ";; twice"},
		{"#", "- item", "# - item"},
		{"//", "/* nested */", "// /* nested */"},
	}
	for _, tc := range tests {
		if got := parsing.CommentLine(tc.marker, tc.text); got != tc.exp {
			t.Errorf("CommentLine(%q, %q): expected %q, got %q", tc.marker, tc.text, tc.exp, got)
		}
	}
}

func TestCommentLines(t *testing.T) {
	got := parsing.CommentLines([]string{"a", "b\nc", "d\r\ne", "f\rg", "  h \f\r  i "})
	if diff := cmp.Diff([]string{"a", "b", "c", "d", "e", "f", "g", "  h", "  i"}, got); diff != "" {
		t.Errorf("unexpected lines (-want +got):\n%s", diff)
	}
	if got := parsing.InlineCommentText("a \nb\r\nc"); got != "a b c" {
		t.Errorf("expected line breaks replaced with spaces, got %q", got)
	}
}

func TestBlockCommentLines(t *testing.T) {
	tests := []struct {
		in  string
		exp []string
	}{
		{"/* a */", []string{"a"}},
		{"/*\n  a\n  b\n*/", []string{"a", "b"}},
		{"/* a\n*/", []string{"a"}},
		{"/*\n a */", []string{"a"}},
		{"/* a\r\n b */", []string{"a", "b"}},
		{"/* a\n\n b */", []string{"a", "", "b"}},
		{"/**/", []string{""}},
		{"/*\n*/", []string{""}},
	}
	for _, tc := range tests {
		if diff := cmp.Diff(tc.exp, parsing.BlockCommentLines(tc.in)); diff != "" {
			t.Errorf("BlockCommentLines(%q): unexpected lines (-want +got):\n%s", tc.in, diff)
		}
	}
}

func TestLineIndex(t *testing.T) {
	lines := parsing.NewLineIndex([]byte("ab\n\ncd\r\ne"))
	tests := []struct {
		offset int64
		exp    parsing.SourcePos
	}{
		{0, parsing.SourcePos{Line: 1, Col: 1}},
		{2, parsing.SourcePos{Line: 1, Col: 3}},
		{3, parsing.SourcePos{Line: 2, Col: 1}},
		{4, parsing.SourcePos{Line: 3, Col: 1}},
		{6, parsing.SourcePos{Line: 3, Col: 3}},
		{8, parsing.SourcePos{Line: 4, Col: 1}},
		{9, parsing.SourcePos{Line: 4, Col: 2}},
	}
	for _, tc := range tests {
		if got := lines.Pos(tc.offset); got != tc.exp {
			t.Errorf("Pos(%d): expected %+v, got %+v", tc.offset, tc.exp, got)
		}
	}
}

func TestEscapeCommentCharacters(t *testing.T) {
	printable := func(r rune) bool { return r >= 0x20 }
	tests := []struct{ in, exp string }{
		{"plain", "plain"},
		{"a\x01b", `a\u0001b`},
		{"caf\xe9", `caf\xE9`},
		{"é 😀", "é 😀"},
	}
	for _, tc := range tests {
		if got := parsing.EscapeCommentCharacters(tc.in, printable); got != tc.exp {
			t.Errorf("EscapeCommentCharacters(%q): expected %q, got %q", tc.in, tc.exp, got)
		}
	}
}

// TestComments_Characters checks that comments holding characters a format
// can't hold in a comment, such as control characters or a byte read from a
// Latin-1 INI file, are written so the document can still be read.
func TestComments_Characters(t *testing.T) {
	chars := map[string]string{
		"control":         "\x01",
		"vertical tab":    "\x0b",
		"delete":          "\x7f",
		"C1 control":      "\x80",
		"next line":       "\u0085",
		"line separator":  "\u2028",
		"bidi override":   "\u202e",
		"byte order mark": "\ufeff",
		"noncharacter":    "\uffff",
		"Latin-1 byte":    "\xe9",
	}
	for name, c := range chars {
		for _, f := range []parsing.Format{yaml.YAML, toml.TOML, hcl.HCL, ini.INI, kdl.KDL, xml.XML} {
			t.Run(name+" in "+f.String(), func(t *testing.T) {
				doc := model.NewMapValue()
				doc.MarkAsDocument()
				doc.SetComments(model.Comments{Before: []string{"before " + c + " x"}})
				a := model.NewStringValue("1")
				a.SetComments(model.Comments{Before: []string{"head " + c}, Inline: "inline " + c})
				if err := doc.SetMapKey("a", a); err != nil {
					t.Fatal(err)
				}
				if f != ini.INI {
					// A list, whose items' comments are written within it.
					item := model.NewStringValue("x")
					item.SetComments(model.Comments{Before: []string{"item " + c}, Inline: "item inline " + c})
					l := model.NewSliceValue()
					if err := l.Append(item); err != nil {
						t.Fatal(err)
					}
					if err := l.Append(model.NewStringValue("y")); err != nil {
						t.Fatal(err)
					}
					if err := doc.SetMapKey("l", l); err != nil {
						t.Fatal(err)
					}
				}
				w, err := f.NewWriter(parsing.DefaultWriterOptions())
				if err != nil {
					t.Fatal(err)
				}
				out, err := w.Write(doc)
				if err != nil {
					t.Fatalf("could not write: %v", err)
				}
				r, err := f.NewReader(parsing.DefaultReaderOptions())
				if err != nil {
					t.Fatal(err)
				}
				got, err := r.Read(out)
				if err != nil {
					t.Fatalf("could not read %q back: %v", out, err)
				}
				v, err := got.GetMapKey("a")
				if err != nil {
					t.Fatalf("could not read %q back: %v", out, err)
				}
				if s, err := v.StringValue(); err != nil || s != "1" {
					t.Errorf("expected a to be read back as 1 from %q, got %v", out, v)
				}
			})
		}
	}
}

// TestComments_RepeatedMarkers checks that comments starting with their own
// marker, such as headings and separator lines, are written as they were read.
func TestComments_RepeatedMarkers(t *testing.T) {
	docs := []struct {
		format parsing.Format
		doc    string
	}{
		{yaml.YAML, "##########\n## Section\na: 1 ## a inline\n"},
		{toml.TOML, "##########\n## Section\na = 1 ## a inline\n"},
		{ini.INI, ";;;;;;;;;;\n;; Section\na = 1 ;; a inline\n"},
		{hcl.HCL, "##########\n## Section\na = 1 ## a inline\n"},
		{kdl.KDL, "//////////\n/// Section\na 1 /// a inline\n"},
	}
	for _, d := range docs {
		t.Run(d.format.String(), func(t *testing.T) {
			root := readCommentDoc(t, d.format, d.doc)
			got := writeCommentDoc(t, d.format, root, parsing.DefaultWriterOptions())
			if diff := cmp.Diff(d.doc, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// TestComments_LineBreaks checks that comments holding line breaks, such as
// ones set through the Go API, are written as separate comment lines rather
// than breaking the document.
func TestComments_LineBreaks(t *testing.T) {
	for _, format := range []parsing.Format{yaml.YAML, toml.TOML, ini.INI, hcl.HCL, kdl.KDL} {
		t.Run(format.String(), func(t *testing.T) {
			root := model.NewMapValue()
			a := model.NewIntValue(1)
			a.SetComments(model.Comments{Before: []string{"first\nsecond"}, Inline: "one\ntwo"})
			if err := root.SetMapKey("a", a); err != nil {
				t.Fatal(err)
			}
			if err := root.SetMapKey("b", model.NewIntValue(2)); err != nil {
				t.Fatal(err)
			}
			out := writeCommentDoc(t, format, root, parsing.DefaultWriterOptions())
			got := readCommentDoc(t, format, out)
			assertComments(t, got, []commentPath{
				{[]any{"a"}, model.Comments{Before: []string{"first", "second"}, Inline: "one two"}},
				{[]any{"b"}, model.Comments{}},
			})
			if t.Failed() {
				t.Logf("written %s:\n%s", format, out)
			}
		})
	}
}
