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
