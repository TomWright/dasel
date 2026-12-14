package yaml_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"github.com/tomwright/dasel/v3/parsing/yaml"
)

const commentedYAML = `# doc head

# a head
a: 1 # a inline
# b head
b: # b inline
    # c head
    c: 2 # c inline
    # c after
d:
    - 1 # item inline
    # item head
    - 2
    # item after

# doc foot
`

func TestYamlComments_Read(t *testing.T) {
	r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
	if err != nil {
		t.Fatal(err)
	}
	root, err := r.Read([]byte(commentedYAML))
	if err != nil {
		t.Fatal(err)
	}

	get := func(path ...any) *model.Value {
		t.Helper()
		v := root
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

	tests := []struct {
		name string
		val  *model.Value
		exp  model.Comments
	}{
		{"root", root, model.Comments{Before: []string{"doc head"}, After: []string{"doc foot"}}},
		{"a", get("a"), model.Comments{Before: []string{"a head"}, Inline: "a inline"}},
		{"b", get("b"), model.Comments{Before: []string{"b head"}, Inline: "b inline"}},
		{"b.c", get("b", "c"), model.Comments{Before: []string{"c head"}, Inline: "c inline", After: []string{"c after"}}},
		{"d[0]", get("d", 0), model.Comments{Inline: "item inline"}},
		{"d[1]", get("d", 1), model.Comments{Before: []string{"item head"}, After: []string{"item after"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.exp, tc.val.Comments()); diff != "" {
				t.Errorf("unexpected comments (-want +got):\n%s", diff)
			}
		})
	}
}

func TestYamlComments_RoundTrip(t *testing.T) {
	t.Run("comments in every position", rwTestCase{in: commentedYAML}.run)
	t.Run("map in a slice", rwTestCase{
		in: `- x: 1 # x inline
  # y head
  y: 2
`,
	}.run)
	t.Run("empty map keeps its inline comment on the same line", rwTestCase{
		in: `a: {} # inline
`,
	}.run)
	t.Run("flow style values keep their inline comments", rwTestCase{
		in: `a: [1, 2] # a inline
b: {x: 1} # b inline
c:
    - [1, 2] # item inline
    - {y: 2} # map item inline
`,
	}.run)
	t.Run("indented comment text", rwTestCase{
		in: `#   indented
#
a: 1
`,
	}.run)
}

func TestYamlComments_Write(t *testing.T) {
	val := model.NewMapValue()
	a := model.NewIntValue(1)
	a.SetComments(model.Comments{Before: []string{"before"}, Inline: "inline", After: []string{"after"}})
	if err := val.SetMapKey("a", a); err != nil {
		t.Fatal(err)
	}
	b := model.NewSliceValue()
	b.SetComments(model.Comments{Inline: "list"})
	item := model.NewStringValue("x")
	item.SetComments(model.Comments{Before: []string{"item"}})
	if err := b.Append(item); err != nil {
		t.Fatal(err)
	}
	if err := val.SetMapKey("b", b); err != nil {
		t.Fatal(err)
	}

	t.Run("comments", func(t *testing.T) {
		w, err := yaml.YAML.NewWriter(parsing.WriterOptions{})
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(val)
		if err != nil {
			t.Fatal(err)
		}
		// go-yaml separates a top level comment after an entry from the next entry.
		exp := `# before
a: 1 # inline
# after

b: # list
    # item
    - x
`
		if diff := cmp.Diff(exp, string(out)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})

	t.Run("compact output has no comments", func(t *testing.T) {
		w, err := yaml.YAML.NewWriter(parsing.WriterOptions{Compact: true})
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(val)
		if err != nil {
			t.Fatal(err)
		}
		exp := "{a: 1, b: [x]}\n"
		if diff := cmp.Diff(exp, string(out)); diff != "" {
			t.Errorf("unexpected output (-want +got):\n%s", diff)
		}
	})
}

// go-yaml doesn't write the line comment of a block style map or list at the
// root, so a document's inline comment, such as one read from after an INI
// [DEFAULT] header, goes on the line before it.
func TestYamlComments_DocumentInlineComment(t *testing.T) {
	list := model.NewSliceValue()
	for _, i := range []int64{1, 2} {
		if err := list.Append(model.NewIntValue(i)); err != nil {
			t.Fatal(err)
		}
	}
	m := model.NewMapValue()
	if err := m.SetMapKey("a", model.NewIntValue(1)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		doc  *model.Value
		exp  string
	}{
		{"map", m, "# about\n\na: 1\n"},
		{"list", list, "# about\n\n- 1\n- 2\n"},
		{"scalar", model.NewIntValue(5), "5 # about\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.doc.MarkAsDocument()
			tc.doc.SetComments(model.Comments{Inline: "about"})
			w, err := yaml.YAML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			out, err := w.Write(tc.doc)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.exp, string(out)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
		})
	}
}

// Characters go-yaml reads as a line break or a byte order mark are written
// as escapes in comments, so each comment is read back on its own line.
func TestYamlComments_LineBreakCharacters(t *testing.T) {
	for _, c := range []struct{ char, escape string }{
		{"\u2028", `\u2028`},
		{"\u2029", `\u2029`},
		{"\ufeff", `\uFEFF`},
	} {
		t.Run(c.escape, func(t *testing.T) {
			root := model.NewMapValue()
			root.MarkAsDocument()
			a := model.NewIntValue(1)
			a.SetComments(model.Comments{Before: []string{"x" + c.char + "y"}, Inline: "i" + c.char + "j"})
			if err := root.SetMapKey("a", a); err != nil {
				t.Fatal(err)
			}
			if err := root.SetMapKey("b", model.NewIntValue(2)); err != nil {
				t.Fatal(err)
			}
			w, err := yaml.YAML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			out, err := w.Write(root)
			if err != nil {
				t.Fatal(err)
			}
			exp := "# x" + c.escape + "y\na: 1 # i" + c.escape + "j\nb: 2\n"
			if diff := cmp.Diff(exp, string(out)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.Read(out)
			if err != nil {
				t.Fatal(err)
			}
			v, err := got.GetMapKey("a")
			if err != nil {
				t.Fatal(err)
			}
			want := model.Comments{Before: []string{"x" + c.escape + "y"}, Inline: "i" + c.escape + "j"}
			if diff := cmp.Diff(want, v.Comments()); diff != "" {
				t.Errorf("unexpected comments read back (-want +got):\n%s", diff)
			}
		})
	}
}

func TestYamlComments_MultiDocument(t *testing.T) {
	t.Run("a comment also written further into the document", rwTestCase{
		in: `kind: Service
---
#
# Deployment for X
#

apiVersion: apps/v1
spec:
    #
    # containers
    #
    containers: []
`,
		out: `kind: Service
---
#
# Deployment for X
#

apiVersion: apps/v1
spec:
    #
    # containers
    #
    containers: []
`,
	}.run)
	t.Run("a document after ... with no ---", rwTestCase{
		in: `a: 1
...
# head b
b: 2
`,
		out: `a: 1
---
# head b
b: 2
`,
	}.run)
	t.Run("indented comments at the edges of documents", rwTestCase{
		in: `image: nginx
    # trailing note
---
  # indented head

b: 1
`,
		out: `image: nginx
# trailing note
---
# indented head

b: 1
`,
	}.run)
	t.Run("a block scalar at the end of a document", rwTestCase{
		in: `a: 1
---
script: |
    echo hi
    # not a comment
# real comment
`,
		out: `a: 1
---
script: |
    echo hi
    # not a comment
# real comment
`,
	}.run)
	t.Run("documents holding only comments", rwTestCase{
		in: `# c1
---
# c2
`,
		out: `# c1
# c2

null
`,
	}.run)
	t.Run("a document holding only comments between others", rwTestCase{
		in: `a: 1
# a foot
---
# only comment
---
b: 2 # b inline
`,
		out: `a: 1
# a foot
---
# only comment

null
---
b: 2 # b inline
`,
	}.run)
	t.Run("a document holding only comments after another", rwTestCase{
		in: `a:
    x: 1
    # x foot
# a foot
---
# c2
`,
		out: `a:
    x: 1
    # x foot
# a foot
---
# c2

null
`,
	}.run)
	t.Run("comments in every document", rwTestCase{
		in: `# head 1

a: 1 # a inline
---
# head 2

b: 2
# b foot
`,
	}.run)
	t.Run("only comments", rwTestCase{
		in: `# only
`,
		out: `# only

null
`,
	}.run)
}

func TestYamlComments_DocumentStartMarker(t *testing.T) {
	t.Run("a comment followed by a blank line belongs to the document", rwTestCase{
		in: `---
# Playbook

- hosts: all
  become: true
`,
		out: `# Playbook

- hosts: all
  become: true
`,
	}.run)
	t.Run("in several documents", rwTestCase{
		in: `---
# b

k: 1
j: 2
---
# a

z: 1
# a

y: 2
`,
		out: `# b

k: 1
j: 2
---
# a

z: 1
# a

y: 2
`,
	}.run)
	t.Run("comments followed by a blank line and one before the first key", rwTestCase{
		in: `---
# a

# b

# c
k: 1
`,
		out: `# a
# b

# c
k: 1
`,
	}.run)
	t.Run("the same comment after the first entry", rwTestCase{
		in: `---
# a

k: 1
# a

j: 2
`,
		out: `# a

k: 1
# a

j: 2
`,
	}.run)
	t.Run("a later document after ...", rwTestCase{
		in: `a: 1
...
---
# a

# b

k: 1
`,
		out: `a: 1
---
# a
# b

k: 1
`,
	}.run)
	t.Run("a flow style value", rwTestCase{
		in: `---
# a

[1, 2]
`,
		out: `# a

[1, 2]
`,
	}.run)
}

func TestYamlComments_Anchors(t *testing.T) {
	t.Run("comment after an anchor stays with its entry", rwTestCase{
		in: `base: &base # base inline
    x: 1 # x inline
list: &list # list inline
    - a: 1 # a inline
items:
    - &item # item inline
      y: 2
`,
		out: `base: # base inline
    x: 1 # x inline
list: # list inline
    - a: 1 # a inline
items:
    # item inline
    - y: 2
`,
	}.run)
	t.Run("aliases do not repeat the comments of the anchored value", rwTestCase{
		in: `base: &base
    # about x
    x: 1 # x inline
copy: *base # copy inline
`,
		out: `base:
    # about x
    x: 1 # x inline
copy: # copy inline
    x: 1
`,
	}.run)
	t.Run("comments on merge keys go around the merged keys", rwTestCase{
		in: `base: &base
    x: 1 # x inline
    y: 2
merged:
    # before merge
    <<: *base # merge inline
    # merge foot
    z: 3
replaced:
    <<: *base # merge inline
    x: 5 # own inline
`,
		out: `base:
    x: 1 # x inline
    y: 2
merged:
    # before merge
    x: 1 # merge inline
    y: 2
    # merge foot
    z: 3
replaced:
    # merge inline
    x: 5 # own inline
    y: 2
`,
	}.run)
	t.Run("a merge key's inline comment when the first merged value has one", rwTestCase{
		in: `m:
    <<: # merge inline
        x: 1 # x inline
    y: 2
`,
		out: `m:
    # merge inline
    x: 1 # x inline
    y: 2
`,
	}.run)
	t.Run("comments on a merge key that sets no keys", rwTestCase{
		in: `base: &base
    x: 1
m:
    x: 2
    # before merge
    <<: *base # merge inline
    y: 3
`,
		out: `base:
    x: 1
m:
    x: 2
    # before merge
    # merge inline
    y: 3
`,
	}.run)
}

func TestYamlComments_BlockScalars(t *testing.T) {
	rwTestCase{
		in: `# head
a: | # a inline
    line1
    # not a comment
# before b
b: >- # b inline
    x y
c:
    - | # item inline
      t
`,
	}.run(t)
}

func TestYamlComments_AfterSequenceItems(t *testing.T) {
	item := func(v int64, after ...string) *model.Value {
		m := model.NewMapValue()
		if err := m.SetMapKey("a", model.NewIntValue(v)); err != nil {
			t.Fatal(err)
		}
		m.SetComments(model.Comments{After: after})
		return m
	}
	list := model.NewSliceValue()
	for _, v := range []*model.Value{item(1, "item after"), item(2, "last after")} {
		if err := list.Append(v); err != nil {
			t.Fatal(err)
		}
	}
	nested := model.NewSliceValue()
	inner := model.NewSliceValue()
	if err := inner.Append(model.NewIntValue(1)); err != nil {
		t.Fatal(err)
	}
	inner.SetComments(model.Comments{After: []string{"inner after"}})
	if err := nested.Append(inner); err != nil {
		t.Fatal(err)
	}
	root := model.NewMapValue()
	for _, kv := range []model.KeyValue{{Key: "item", Value: list}, {Key: "nested", Value: nested}, {Key: "z", Value: model.NewIntValue(1)}} {
		if err := root.SetMapKey(kv.Key, kv.Value); err != nil {
			t.Fatal(err)
		}
	}

	w, err := yaml.YAML.NewWriter(parsing.WriterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(root)
	if err != nil {
		t.Fatal(err)
	}
	// go-yaml has no place for a comment after a map or slice in a sequence,
	// so it goes after the last entry within the item.
	exp := `item:
    - a: 1
      # item after
    - a: 2
      # last after
nested:
    - - 1
      # inner after
z: 1
`
	if diff := cmp.Diff(exp, string(out)); diff != "" {
		t.Errorf("unexpected output (-want +got):\n%s", diff)
	}
	t.Run("read back the same", rwTestCase{in: exp}.run)
}

func TestYamlComments_CRLF(t *testing.T) {
	t.Run("a comment before a key", rwTestCase{
		in:  "apiVersion: v1\r\n# before kind\r\nkind: Pod\r\n",
		out: "apiVersion: v1\n# before kind\nkind: Pod\n",
	}.run)
	t.Run("a comment after an anchor", rwTestCase{
		in:  "spec:\r\n  template: &tpl # c\r\n    # before labels\r\n    labels:\r\n      a: 1\r\n",
		out: "spec:\n    template: # c\n        # before labels\n        labels:\n            a: 1\n",
	}.run)
}

func TestYamlComments_AfterNestedBlocks(t *testing.T) {
	t.Run("a comment after a list item followed by a blank line", rwTestCase{
		in: `items:
    - name: a
      deep: 1
    # after a

    # before b
    - name: b
`,
		out: `items:
    - name: a
      deep: 1
      # after a
    # before b
    - name: b
`,
	}.run)
	t.Run("a comment less indented than the block before it", rwTestCase{
		in: `services:
    db:
        image: postgres:16
        healthcheck:
            test: x
            interval: 10s
        # end of db

    cache:
        image: redis:7
`,
		out: `services:
    db:
        image: postgres:16
        healthcheck:
            test: x
            interval: 10s
        # end of db
    cache:
        image: redis:7
`,
	}.run)
	t.Run("a comment less indented than the entry after it", rwTestCase{
		in: `a:
    b:
        c: 1
# comment
    d: 2
`,
		out: `a:
    b:
        c: 1
    # comment

    d: 2
`,
	}.run)
	t.Run("comments several levels out", rwTestCase{
		in: `a:
    b:
        c:
            d: 1
    # after b
# after a

e: 1
`,
	}.run)
	t.Run("a comment after a list in a list item", rwTestCase{
		in: `items:
    - name: a
      nested:
        deep: 1
        deeper:
            - x
            - y
      # after item a
    - name: b
`,
	}.run)
	t.Run("a comment after a block scalar", rwTestCase{
		in: `a:
    s: |
        x
        # content
    # after s
b: 1
`,
	}.run)
	t.Run("a comment after the first entry of a list item", rwTestCase{
		in: `items:
    - name: a
    - name: b
      # after name

      x: 1
`,
	}.run)
}

func TestYamlComments_DocumentEnd(t *testing.T) {
	t.Run("a comment directly after the last line stays there", rwTestCase{
		in: `metadata:
    - name: web
# after web

---
b: 1
`,
		out: `metadata:
    - name: web
# after web
---
b: 1
`,
	}.run)
	t.Run("a comment less indented than the one after it", rwTestCase{
		in: `a:
    b: 1
# after a
    # after b
---
c: 1
`,
		out: `a:
    b: 1
    # after b
# after a
---
c: 1
`,
	}.run)
	t.Run("comments that start with #", rwTestCase{
		in: `a: 1
## heading
---
b: 1
`,
	}.run)
	t.Run("an empty comment", rwTestCase{
		in: `- c
#
`,
	}.run)
	t.Run("the same comment after the last entry and after the document", rwTestCase{
		in: `- a
#

#
`,
	}.run)
	t.Run("the same comment at the start of a document twice", rwTestCase{
		in: `a: 1
---
# x
# y

# x
b: 1
`,
	}.run)
	t.Run("the same comment within two list items", rwTestCase{
		in: `- list: x
  value: 1
  # c
- version: 2
  # c

  server: 3
`,
	}.run)
	t.Run("a quoted value going on over a line starting with #", rwTestCase{
		in: `a: "foo
    # not a comment"
# a comment
---
b: 1
`,
		out: `a: "foo # not a comment"
# a comment
---
b: 1
`,
	}.run)
	t.Run("a double quoted value holding an escaped quote going on over a line starting with #", rwTestCase{
		in: `a: "foo \"
    # not a comment"
# a comment
---
b: 1
`,
		out: `a: "foo \" # not a comment"
# a comment
---
b: 1
`,
	}.run)
	t.Run("a single quoted value holding a quote going on over a line starting with #", rwTestCase{
		in: `a: 'foo ''
    # not a comment'
# a comment
---
b: 1
`,
		out: `a: 'foo '' # not a comment'
# a comment
---
b: 1
`,
	}.run)
	t.Run("the same comment twice", rwTestCase{
		in: `a: 1
# x
# x

# x
---
b: 1
`,
	}.run)
	t.Run("a comment after a literal block scalar document", rwTestCase{
		in: `a: 1
--- |
    literal # not a comment
# a comment
`,
		out: `a: 1
---
|
    literal # not a comment

# a comment
`,
	}.run)
	t.Run("a kept block scalar followed by comments keeps its line breaks", rwTestCase{
		in: `a: |+
    text

# foot
`,
		out: `a: "text\n\n"

# foot
`,
	}.run)
}

// A string at the end of a document ending in more than one line break is
// quoted when comments follow it, as go-yaml writes it as a block scalar with
// a blank line before the comments, which would be read back as part of it.
func TestYamlComments_KeptLineBreaks(t *testing.T) {
	tests := []struct {
		name  string
		value string
		// own are the comments of the value, doc those of the document.
		own, doc model.Comments
		exp      string
	}{
		{
			name:  "a value of just a line break, followed by the document's comments",
			value: "\n",
			doc:   model.Comments{After: []string{"foot"}},
			exp:   "a: \"\\n\"\n\n# foot\n",
		},
		{
			name:  "a value followed by its own comments",
			value: "x\n\n",
			own:   model.Comments{After: []string{"a foot"}},
			exp:   "a: \"x\\n\\n\"\n# a foot\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := model.NewMapValue()
			root.MarkAsDocument()
			root.SetComments(tc.doc)
			a := model.NewStringValue(tc.value)
			a.SetComments(tc.own)
			if err := root.SetMapKey("a", a); err != nil {
				t.Fatal(err)
			}
			w, err := yaml.YAML.NewWriter(parsing.DefaultWriterOptions())
			if err != nil {
				t.Fatal(err)
			}
			out, err := w.Write(root)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.exp, string(out)); diff != "" {
				t.Errorf("unexpected output (-want +got):\n%s", diff)
			}
			r, err := yaml.YAML.NewReader(parsing.DefaultReaderOptions())
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.Read(out)
			if err != nil {
				t.Fatal(err)
			}
			v, err := got.GetMapKey("a")
			if err != nil {
				t.Fatal(err)
			}
			if s, err := v.StringValue(); err != nil || s != tc.value {
				t.Errorf("expected %q to be read back, got %q", tc.value, s)
			}
		})
	}
}

func TestYamlComments_EmptyAnchoredValues(t *testing.T) {
	t.Run("an anchor or tag with no value keeps its line comment", rwTestCase{
		in: `a: &x # anchored
b: !!null # tagged
c: *x
`,
		out: `a: null # anchored
b: null # tagged
c: null
`,
	}.run)
	t.Run("characters wider than a byte before the value", rwTestCase{
		in: `ключ: &x # note
b: 1
`,
		out: `ключ: null # note
b: 1
`,
	}.run)
	t.Run("characters wider than a byte before the value and a comment after it", rwTestCase{
		in: `ключ: &x # note
日本: !!null # tagged
b: 1 # bee
`,
		out: `ключ: null # note
日本: null # tagged
b: 1 # bee
`,
	}.run)
	t.Run("characters wider than a byte in a list item", rwTestCase{
		in: `- ключ: &x # note
- b # bee
`,
		out: `- ключ: null # note
- b # bee
`,
	}.run)
}

func TestYamlComments_FlowStyle(t *testing.T) {
	t.Run("comments within a flow style list go before it", rwTestCase{
		in: `a: [
    1, # one
    2
] # after
`,
		out: `# one
a: [1, 2] # after
`,
	}.run)
	t.Run("a comment at the end of a nested flow style map", rwTestCase{
		in: `a:
    b:
        c: [{k: v, # kc
          }, {x: y}]
`,
		out: `a:
    b:
        # kc
        c: [{k: v}, {x: y}]
`,
	}.run)
}
