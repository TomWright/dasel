package xml

import (
	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
)

const (
	// XML represents the XML file format.
	XML parsing.Format = "xml"
)

// xmlChildOrderKey is the metadata key for preserving child element
// document order during XML round-trips. Value type: []string.
const xmlChildOrderKey = "xml_child_order"

var _ parsing.Reader = (*xmlReader)(nil)
var _ parsing.Writer = (*xmlWriter)(nil)

func init() {
	parsing.RegisterReader(XML, newXMLReader)
	parsing.RegisterWriter(XML, newXMLWriter)
}

type xmlAttr struct {
	Name  string
	Value string
}

type xmlProcessingInstruction struct {
	Target string
	Value  string
}

type xmlElement struct {
	Name                   string
	Attrs                  []xmlAttr
	Children               []*xmlElement
	Content                string
	ProcessingInstructions []*xmlProcessingInstruction
	// Comments are written around the element.
	Comments model.Comments
	// docComments are the document's comments, written around the first top-level element.
	docComments model.Comments
	// first is true for the first top-level element.
	first           bool
	useChildrenOnly bool
	compact         bool
	depth           int // Tracks nesting depth for proper indentation

	// The byte offsets the element was read from: start and end surround the
	// whole element, innerStart and innerEnd its contents.
	start, end, innerStart, innerEnd int64
	// value is the value the element was read into.
	value *model.Value
}

// appendChild appends child's children (if useChildrenOnly) or the child itself.
func (el *xmlElement) appendChild(child *xmlElement) {
	if child.useChildrenOnly {
		el.Children = append(el.Children, child.Children...)
	} else {
		el.Children = append(el.Children, child)
	}
}
