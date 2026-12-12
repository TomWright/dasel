package internal

// Document represents a KDL document.
type Document struct {
	Nodes []*Node
	// Comments holds every comment read from the document, in order.
	Comments []Comment
	// CommentsBefore and CommentsAfter are written before and after the document's nodes.
	CommentsBefore []string
	CommentsAfter  []string
}

// Pos is a position in a document.
type Pos struct {
	Line int
	Col  int
}

// Before returns true if p comes before o.
func (p Pos) Before(o Pos) bool {
	return p.Line < o.Line || (p.Line == o.Line && p.Col < o.Col)
}

// Comment is a comment read from a document.
type Comment struct {
	// Text is the comment, including its markers.
	Text string
	Pos  Pos
	// Inline is true if the comment follows a token on its line.
	Inline bool
}

// Node represents a KDL node.
type Node struct {
	Name       string
	Type       string // type annotation, empty if none
	Arguments  []*Value
	Properties []*Property // ordered
	Children   []*Node

	// Start and End are where the node was read from, End being where its last token ends.
	Start, End Pos
	// HasChildrenBlock is true if the node was read with a children block,
	// which starts at ChildrenStart and ends at ChildrenEnd.
	HasChildrenBlock           bool
	ChildrenStart, ChildrenEnd Pos

	// CommentsBefore, CommentInline and CommentsAfter are written around the node.
	CommentsBefore []string
	CommentInline  string
	CommentsAfter  []string
}

// Property represents a KDL property (key=value pair on a node).
type Property struct {
	Key   string
	Value *Value
}

// Value represents a KDL value with optional type annotation.
type Value struct {
	Type  string      // type annotation, empty if none
	Value interface{} // string, int64, float64, bool, or nil
}
