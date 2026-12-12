package internal

import (
	"testing"
)

func TestParser_CommentsInSlashdashedCode(t *testing.T) {
	doc, err := Parse(`// a head
a 1 /-"x" // a inline
/-b { // inside b
    c 1 /* inside c */
} // after b
d 2 /-{
    // inside d
} // d inline
/-e 3 // e inline
f /-key=1 /* f inline */
`)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(doc.Comments))
	for _, c := range doc.Comments {
		got = append(got, c.Text)
	}
	exp := []string{"// a head", "// a inline", "// d inline", "/* f inline */"}
	if len(got) != len(exp) {
		t.Fatalf("expected comments %q, got %q", exp, got)
	}
	for i := range exp {
		if got[i] != exp[i] {
			t.Fatalf("expected comments %q, got %q", exp, got)
		}
	}
}

func TestParser_NodeEndAfterMultiLineString(t *testing.T) {
	doc, err := Parse("a \"\"\"\n    x\n    \"\"\" // after\nb 2\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(doc.Nodes))
	}
	if got := doc.Nodes[0].End.Line; got != 3 {
		t.Errorf("expected node to end on line 3, got %d", got)
	}
	if len(doc.Comments) != 1 || !doc.Comments[0].Inline || doc.Comments[0].Pos.Line != 3 {
		t.Errorf("expected an inline comment on line 3, got %+v", doc.Comments)
	}
}
