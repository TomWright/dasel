package xml_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	jsonfmt "github.com/tomwright/dasel/v3/parsing/json"
	daselxml "github.com/tomwright/dasel/v3/parsing/xml"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

func readDoc(t *testing.T, format parsing.Format, doc string) *model.Value {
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

func writeDoc(t *testing.T, format parsing.Format, v *model.Value, compact bool) string {
	t.Helper()
	options := parsing.DefaultWriterOptions()
	options.Compact = compact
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

// valueAt returns the value at the given map keys and slice indexes.
func valueAt(t *testing.T, v *model.Value, path ...any) *model.Value {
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
			t.Fatalf("%v: %s", path, err)
		}
	}
	return v
}

func assertCommentsAt(t *testing.T, root *model.Value, exp model.Comments, path ...any) {
	t.Helper()
	if diff := cmp.Diff(exp, valueAt(t, root, path...).Comments()); diff != "" {
		t.Errorf("unexpected comments at %v (-want +got):\n%s", path, diff)
	}
}

// assertXMLRoundTrip checks that doc is written back exactly as it was read.
func assertXMLRoundTrip(t *testing.T, doc string, compact bool) {
	t.Helper()
	got := writeDoc(t, daselxml.XML, readDoc(t, daselxml.XML, doc), compact)
	if diff := cmp.Diff(doc, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

const multiLineDoc = `<project>
  <!--
  <dependency>
    <id>old</id>
  </dependency>
  -->
  <dependency>
    <id>new</id>
  </dependency>
</project>
`

func TestXmlComments_MultiLine(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		docs := map[string]string{
			"before an element": multiLineDoc,
			"document header": `<?xml version="1.0" encoding="UTF-8"?>
<!--
Licensed under the Apache License.

  http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law.
-->

<project>
  <a>1</a>
</project>
`,
			"inside an element without children": `<project>
  <plugins>
    <!--
    <plugin>
      <id>x</id>
    </plugin>
    -->
  </plugins>
  <name>demo</name>
</project>
`,
			"inline": `<r>
  <a>1</a> <!--
  first
    second
  -->
  <b>2</b>
</r>
`,
		}
		for name, doc := range docs {
			t.Run(name, func(t *testing.T) {
				assertXMLRoundTrip(t, doc, false)
			})
		}
	})

	t.Run("kept as one comment without common indentation", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, multiLineDoc)
		assertCommentsAt(t, root, model.Comments{
			Before: []string{"<dependency>\n  <id>old</id>\n</dependency>"},
		}, "project", "dependency")
	})

	t.Run("text on the lines of the markers", func(t *testing.T) {
		doc := "<r>\n  <!-- Section:\n         - item -->\n  <a>1</a>\n</r>\n"
		root := readDoc(t, daselxml.XML, doc)
		assertCommentsAt(t, root, model.Comments{Before: []string{"Section:\n  - item"}}, "r", "a")
		exp := "<r>\n  <!--\n  Section:\n    - item\n  -->\n  <a>1</a>\n</r>\n"
		if diff := cmp.Diff(exp, writeDoc(t, daselxml.XML, root, false)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("windows line endings", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, strings.ReplaceAll(multiLineDoc, "\n", "\r\n"))
		assertCommentsAt(t, root, model.Comments{
			Before: []string{"<dependency>\n  <id>old</id>\n</dependency>"},
		}, "project", "dependency")
	})

	t.Run("compact", func(t *testing.T) {
		out := writeDoc(t, daselxml.XML, readDoc(t, daselxml.XML, multiLineDoc), true)
		exp := "<project><!--\n<dependency>\n  <id>old</id>\n</dependency>\n--><dependency><id>new</id></dependency></project>\n"
		if diff := cmp.Diff(exp, out); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
		assertXMLRoundTrip(t, out, true)
	})

	t.Run("converted to yaml one line at a time", func(t *testing.T) {
		got := writeDoc(t, yaml.YAML, readDoc(t, daselxml.XML, multiLineDoc), false)
		exp := `project:
    # <dependency>
    #   <id>old</id>
    # </dependency>
    dependency:
        id: new
`
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("separate lines are written as separate comments", func(t *testing.T) {
		root := readDoc(t, yaml.YAML, "r:\n    # one\n    # two\n    a: 1\n")
		exp := "<r>\n  <!-- one -->\n  <!-- two -->\n  <a>1</a>\n</r>\n"
		if diff := cmp.Diff(exp, writeDoc(t, daselxml.XML, root, false)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

func TestXmlComments_InsideElements(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		docs := map[string]string{
			"element without text": `<project>
  <plugins>
    <!-- <plugin>x</plugin> -->
  </plugins>
  <name>demo</name>
</project>
`,
			"element with attributes and text": `<r>
  <a x="1">
    <!-- c -->
    t
  </a>
  <z>1</z>
</r>
`,
			"root element":            "<r>\n  <!-- x -->\n</r>\n",
			"before text on one line": "<r>\n  <a><!-- c -->t</a>\n  <b>2</b>\n</r>\n",
			"after text": `<r>
  <a>
    t
    <!-- after t -->
    <!-- after t again -->
  </a>
  <b>x</b>
</r>
`,
			"inline with text": "<r>\n  <a>\n    t <!-- c -->\n  </a>\n</r>\n",
			"inside and after an element": `<r>
  <e>
    <!-- inside -->
  </e> <!-- e inline -->
  <!-- after e -->

  <f>1</f>
</r>
`,
		}
		for name, doc := range docs {
			t.Run(name, func(t *testing.T) {
				assertXMLRoundTrip(t, doc, false)
			})
		}
	})

	t.Run("compact round trip", func(t *testing.T) {
		assertXMLRoundTrip(t, "<r><plugins><!-- x --></plugins><a x=\"1\"><!-- c -->t</a><name>demo</name></r>\n", true)
	})

	t.Run("comments stay with their element", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, `<project>
  <plugins>
    <!-- <plugin>x</plugin> -->
  </plugins>
  <a x="1">
    <!-- c -->
    t
  </a>
  <name>demo</name>
</project>
`)
		assertCommentsAt(t, root, model.Comments{After: []string{"<plugin>x</plugin>"}}, "project", "plugins")
		assertCommentsAt(t, root, model.Comments{}, "project", "a")
		assertCommentsAt(t, root, model.Comments{Before: []string{"c"}}, "project", "a", "#text")
		assertCommentsAt(t, root, model.Comments{}, "project", "name")
	})

	t.Run("kept with their element when converted", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, "<r>\n  <plugins>\n    <!-- x -->\n  </plugins>\n  <name>demo</name>\n</r>\n")
		got := readDoc(t, yaml.YAML, writeDoc(t, yaml.YAML, root, false))
		assertCommentsAt(t, got, model.Comments{After: []string{"x"}}, "r", "plugins")
		assertCommentsAt(t, got, model.Comments{}, "r", "name")
	})

	t.Run("data", func(t *testing.T) {
		tests := []struct {
			name, doc, exp string
		}{
			{"element holding only a comment", "<a>\n <!-- c -->\n</a>", `{"a":{}}`},
			{"element with attributes holding a comment", "<a x=\"1\">\n <!-- c -->\n</a>", `{"a":{"-x":"1"}}`},
			{"comment inside an element with text", "<a><!-- c -->t</a>", `{"a":{"#text":"t"}}`},
			{"comment before an element with text", "<!-- c -->\n<a>t</a>", `{"a":"t"}`},
			{"document holding only a comment", "<!-- c -->\n", `""`},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got := writeDoc(t, jsonfmt.JSON, readDoc(t, daselxml.XML, tc.doc), true)
				if diff := cmp.Diff(tc.exp+"\n", got); diff != "" {
					t.Errorf("unexpected output (-want +got):\n%s", diff)
				}
			})
		}
	})
}

func TestXmlComments_ProcessingInstructions(t *testing.T) {
	t.Run("before a comment and an element holding only text", func(t *testing.T) {
		assertXMLRoundTrip(t, "<?xml version=\"1.0\"?>\n<!-- c -->\n<r>text</r>\n", false)
	})

	t.Run("before an element holding only text", func(t *testing.T) {
		assertXMLRoundTrip(t, "<?xml version=\"1.0\"?>\n<r>text</r>\n", false)
	})

	t.Run("within an element, before a comment", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, "<r>\n  <?pi x?>\n  <!-- c -->\n  <a>t</a>\n</r>\n")
		assertOrderedContains(t, writeDoc(t, daselxml.XML, root, false), []string{"<?pi x?>", "<!-- c -->", "<a>t</a>"})
	})

	// An XML declaration can only start a document, so one within it, which
	// Go's decoder reads, is left out rather than failing to write.
	t.Run("an xml declaration within an element", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, "<r a=\"1\">\n<?xml version=\"1.0\"?>\n  <p/>\n  <?xml version=\"1.0\"?>\n  <q><x>1</x></q>\n</r>\n")
		got := writeDoc(t, daselxml.XML, root, false)
		if diff := cmp.Diff("<r a=\"1\">\n  <p></p>\n  <q>\n    <x>1</x>\n  </q>\n</r>\n", got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

func TestXmlComments_SingleLine(t *testing.T) {
	const doc = "<r><i>2</i><!-- about 1 --><i>1</i></r>"

	t.Run("comment comes before the next element", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, doc)
		assertCommentsAt(t, root, model.Comments{}, "r", "i", 0)
		assertCommentsAt(t, root, model.Comments{Before: []string{"about 1"}}, "r", "i", 1)

		// Reorder the items, as sorting them would.
		r := valueAt(t, root, "r")
		sorted := model.NewSliceValue()
		for _, i := range []int{1, 0} {
			if err := sorted.Append(valueAt(t, r, "i", i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.SetMapKey("i", sorted); err != nil {
			t.Fatal(err)
		}
		exp := "<r>\n  <!-- about 1 -->\n  <i>1</i>\n  <i>2</i>\n</r>\n"
		if diff := cmp.Diff(exp, writeDoc(t, daselxml.XML, root, false)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("compact output is stable", func(t *testing.T) {
		assertXMLRoundTrip(t, doc+"\n", true)
	})

	t.Run("compact output has no space before inline comments", func(t *testing.T) {
		root := readDoc(t, daselxml.XML, "<r>\n  <a>1</a> <!-- a inline -->\n  <b>\n    <c>2</c> <!-- c inline -->\n  </b>\n</r>\n")
		exp := "<r><a>1</a><!-- a inline --><b><c>2</c><!-- c inline --></b></r>\n"
		got := writeDoc(t, daselxml.XML, root, true)
		if diff := cmp.Diff(exp, got); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
		assertXMLRoundTrip(t, got, true)
	})
}

// A comment after the end tag of an element with children comes after it,
// rather than moving to its start tag or to the next element.
func TestXmlComments_AfterEndTag(t *testing.T) {
	doc := `<r>
  <a>
    <x>1</x>
  </a> <!-- end a -->
  <b> <!-- start b -->
    <y>2</y>
  </b> <!-- end b -->
  <c>3</c>
</r>
`
	root := readDoc(t, daselxml.XML, doc)
	assertCommentsAt(t, root, model.Comments{After: []string{"end a"}}, "r", "a")
	assertCommentsAt(t, root, model.Comments{Inline: "start b", After: []string{"end b"}}, "r", "b")
	assertCommentsAt(t, root, model.Comments{}, "r", "c")

	exp := `<r>
  <a>
    <x>1</x>
  </a>
  <!-- end a -->

  <b> <!-- start b -->
    <y>2</y>
  </b>
  <!-- end b -->

  <c>3</c>
</r>
`
	if diff := cmp.Diff(exp, writeDoc(t, daselxml.XML, root, false)); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	assertXMLRoundTrip(t, exp, false)
}

// Selecting part of a document writes the comments within it, but not the
// comments around it.
func TestXmlComments_Selected(t *testing.T) {
	root := readDoc(t, yaml.YAML, `# the list
l: # l inline
    - 1 # one
    - 2
# after l
# m head
m: # m inline
    # x head
    x: 1 # x inline
# after m

# doc foot
`)
	tests := []struct {
		name string
		val  *model.Value
		exp  string
	}{
		{"list", valueAt(t, root, "l"), "<root>1</root> <!-- one -->\n\n<root>2</root>\n"},
		{"map", valueAt(t, root, "m"), "<!-- x head -->\n<x>1</x> <!-- x inline -->\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.exp, writeDoc(t, daselxml.XML, tc.val, false)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// A comment can't go within a start tag, so the comments of attributes from
// another format go before their element, and an inline comment after its
// start tag if the element has none of its own.
func TestXmlComments_Attributes(t *testing.T) {
	tests := []struct {
		name, doc, exp string
	}{
		{
			name: "element with children",
			doc:  "r:\n  # C1\n  -x: 1 # C2\n  b: 2\n",
			exp:  "<!-- C1 -->\n<r x=\"1\"> <!-- C2 -->\n  <b>2</b>\n</r>\n",
		},
		{
			name: "element with an inline comment of its own",
			doc:  "r:\n  a: # a inline\n    -x: 1 # C2\n    # C3\n    -y: 2\n    b: 2\n",
			exp:  "<r>\n  <!-- C2 -->\n  <!-- C3 -->\n  <a x=\"1\" y=\"2\"> <!-- a inline -->\n    <b>2</b>\n  </a>\n</r>\n",
		},
		{
			name: "element holding only text",
			doc:  "r:\n  a:\n    -x: 1 # C2\n    \"#text\": hi\n",
			exp:  "<r>\n  <a x=\"1\">hi</a> <!-- C2 -->\n</r>\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := writeDoc(t, daselxml.XML, readDoc(t, yaml.YAML, tc.doc), false)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			assertXMLRoundTrip(t, got, false)
		})
	}
}

func TestXmlComments_ListInlineComment(t *testing.T) {
	tests := []struct {
		name, doc, exp string
	}{
		{
			name: "first item has an inline comment",
			doc:  "r:\n  tags: # list inline\n    - x # x inline\n    - y\n",
			exp:  "<r>\n  <!-- list inline -->\n  <tags>x</tags> <!-- x inline -->\n  <tags>y</tags>\n</r>\n",
		},
		{
			name: "first item has no inline comment",
			doc:  "r:\n  tags: # list inline\n    - x\n    - y\n",
			exp:  "<r>\n  <tags>x</tags> <!-- list inline -->\n  <tags>y</tags>\n</r>\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := writeDoc(t, daselxml.XML, readDoc(t, yaml.YAML, tc.doc), false)
			if diff := cmp.Diff(tc.exp, got); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestXmlComments_ListDocument(t *testing.T) {
	// The comments of a document that is a list are written once, around
	// the document, rather than also before the list's first item.
	got := writeDoc(t, daselxml.XML, readDoc(t, yaml.YAML, "# about\n\n- a: 1\n- a: 2\n# end\n"), false)
	exp := "<!-- about -->\n\n<root>\n  <a>1</a>\n</root>\n\n<root>\n  <a>2</a>\n</root>\n<!-- end -->\n"
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

func TestXmlComments_CommentOnlyDocument(t *testing.T) {
	assertXMLRoundTrip(t, "<!-- only -->\n", false)
	assertXMLRoundTrip(t, "<!-- one -->\n<!-- two -->\n", false)
}

// TestXmlComments_CommentFreeOutput checks that documents without comments
// are written as they were before comments were kept.
func TestXmlComments_CommentFreeOutput(t *testing.T) {
	tests := []struct {
		name, doc, exp, compact string
	}{
		{
			name:    "attributes",
			doc:     "<r a=\"1\" b=\"two\">\n  <x y=\"z\">text</x>\n  <e/>\n</r>\n",
			exp:     "<r a=\"1\" b=\"two\">\n  <x y=\"z\">text</x>\n  <e></e>\n</r>\n",
			compact: "<r a=\"1\" b=\"two\"><x y=\"z\">text</x><e></e></r>\n",
		},
		{
			name:    "cdata",
			doc:     "<r>\n  <c><![CDATA[<b>bold</b> & more]]></c>\n  <d><![CDATA[]]></d>\n</r>\n",
			exp:     "<r>\n  <c>&lt;b&gt;bold&lt;/b&gt; &amp; more</c>\n  <d></d>\n</r>\n",
			compact: "<r><c>&lt;b&gt;bold&lt;/b&gt; &amp; more</c><d></d></r>\n",
		},
		{
			name:    "nested",
			doc:     "<?xml version=\"1.0\"?>\n<d>\n  <s>1</s>\n  <in><deep><deeper x=\"1\">v</deeper></deep></in>\n</d>\n",
			exp:     "<?xml version=\"1.0\"?>\n<d>\n  <s>1</s>\n  <in>\n    <deep>\n      <deeper x=\"1\">v</deeper>\n    </deep>\n  </in>\n</d>\n",
			compact: "<?xml version=\"1.0\"?><d><s>1</s><in><deep><deeper x=\"1\">v</deeper></deep></in></d>\n",
		},
		{
			name:    "repeated elements",
			doc:     "<r><i>1</i><j>x</j><i>2</i><i k=\"v\">3</i></r>",
			exp:     "<r>\n  <i>1</i>\n  <j>x</j>\n  <i>2</i>\n  <i k=\"v\">3</i>\n</r>\n",
			compact: "<r><i>1</i><j>x</j><i>2</i><i k=\"v\">3</i></r>\n",
		},
		{
			name:    "multi-line text",
			doc:     "<r>\n  <q>\n    multi\n    line\n  </q>\n</r>\n",
			exp:     "<r>\n  <q>\n    multi\n    line\n  </q>\n</r>\n",
			compact: "<r><q>\n    multi\n    line\n  </q></r>\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := readDoc(t, daselxml.XML, tc.doc)
			if diff := cmp.Diff(tc.exp, writeDoc(t, daselxml.XML, root, false)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.compact, writeDoc(t, daselxml.XML, root, true)); diff != "" {
				t.Errorf("unexpected compact output (-want +got):\n%s", diff)
			}
		})
	}
}

// An empty comment followed on its line by the next element is dropped, as an
// empty comment after an element is, rather than written on a line of its own.
func TestXmlComments_EmptyBetweenElements(t *testing.T) {
	got := writeDoc(t, daselxml.XML, readDoc(t, daselxml.XML, "<r><a>1</a><!----><b>2</b></r>"), false)
	exp := "<r>\n  <a>1</a>\n  <b>2</b>\n</r>\n"
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
}

// An empty comment within an element's text is dropped rather than written
// back and then dropped on the next pass.
func TestXmlComments_EmptyWithinText(t *testing.T) {
	doc := "<r>\n  <u>line1 <!--  -->\nline2</u>\n  <v>a<!---->b</v>\n  <w>\n<!---->0</w>\n</r>\n"
	exp := "<r>\n  <u>line1 \nline2</u>\n  <v>ab</v>\n  <w>0</w>\n</r>\n"
	got := writeDoc(t, daselxml.XML, readDoc(t, daselxml.XML, doc), false)
	if diff := cmp.Diff(exp, got); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	assertXMLRoundTrip(t, got, false)
}
