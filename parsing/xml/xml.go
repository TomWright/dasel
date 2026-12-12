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

// xmlProcessingInstructionsKey is the metadata key for the processing
// instructions written before an element. Value type: []*xmlProcessingInstruction.
const xmlProcessingInstructionsKey = "xml_processing_instructions"

// xmlInnerCommentsKey is the metadata key for the number of a value's after
// comments that were read from inside its element, which held no text or
// child elements, so that they are written back inside it. Value type: int.
const xmlInnerCommentsKey = "xml_inner_comments"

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
	// textComments are written around the element's text, inside the element.
	textComments model.Comments
	// innerComments is the number of the after comments written inside the
	// element, before its end tag, rather than after it.
	innerComments int
	// docComments are the document's comments, written around the first top-level element.
	docComments model.Comments
	// first is true for the first top-level element.
	first           bool
	useChildrenOnly bool
	compact         bool
	depth           int // Tracks nesting depth for proper indentation

	// The byte offsets the element was read from: start and end surround the
	// whole element, innerStart and innerEnd its contents, and textStart and
	// textEnd its text, without the white space around it.
	start, end, innerStart, innerEnd, textStart, textEnd int64
	// hasText is true if the element holds text other than white space.
	hasText bool
	// hasComments is true if the element holds comments directly, rather
	// than within its child elements.
	hasComments bool
	// value is the value the element was read into, and textValue the value
	// its text was read into, if it is not value itself.
	value, textValue *model.Value
}

// appendChild appends child's children (if useChildrenOnly) or the child itself.
func (el *xmlElement) appendChild(child *xmlElement) {
	if child.useChildrenOnly {
		el.Children = append(el.Children, child.Children...)
	} else {
		el.Children = append(el.Children, child)
	}
}
