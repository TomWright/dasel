package model

import (
	"maps"
	"slices"
)

const commentsMetadataKey = "comments"

// Comments are the comments attached to a value.
// Each comment is stored without its comment markers (such as # or //), one
// entry per line, so that it can be written by any format that has comments.
type Comments struct {
	// Before holds the full-line comments on the lines before the value.
	Before []string
	// Inline is the comment at the end of the line the value starts on.
	Inline string
	// After holds the full-line comments on the lines after the value.
	After []string
}

// IsEmpty returns true if there are no comments.
func (c Comments) IsEmpty() bool {
	return len(c.Before) == 0 && c.Inline == "" && len(c.After) == 0
}

// Comments returns the comments attached to the value.
func (v *Value) Comments() Comments {
	if v == nil {
		return Comments{}
	}
	c, ok := v.MetadataValue(commentsMetadataKey)
	if !ok {
		return Comments{}
	}
	comments, _ := c.(Comments)
	return comments
}

// SetComments attaches comments to the value, replacing any it already had.
func (v *Value) SetComments(c Comments) {
	if c.IsEmpty() {
		if v.Metadata != nil {
			delete(v.Metadata, commentsMetadataKey)
		}
		return
	}
	v.SetMetadataValue(commentsMetadataKey, Comments{
		Before: slices.Clone(c.Before),
		Inline: c.Inline,
		After:  slices.Clone(c.After),
	})
}

// WithCommentsOf returns v carrying the comments of old, so that replacing a
// value keeps the comments written around it, which describe its entry rather
// than whatever value it holds. If old has no comments, v's own are left out,
// as they describe wherever v came from. A new value sharing v's data is
// returned, so the comments of anything else that holds v are left alone.
func (v *Value) WithCommentsOf(old *Value) *Value {
	c := old.Comments()
	if v == old || (c.IsEmpty() && v.Comments().IsEmpty()) {
		return v
	}
	res := &Value{
		value:    v.value,
		Metadata: maps.Clone(v.Metadata),
	}
	res.SetComments(c)
	return res
}

const documentMetadataKey = "document"

// MarkAsDocument marks the value as the root of a document read by a parser.
// Writers only write the comments of the value they are given when it is a
// document root, as the comments of a value within a document belong to its
// entry in the document rather than to the value on its own.
func (v *Value) MarkAsDocument() {
	v.SetMetadataValue(documentMetadataKey, true)
}

// IsDocument returns true if the value is the root of a document read by a parser.
func (v *Value) IsDocument() bool {
	if v == nil {
		return false
	}
	val, ok := v.MetadataValue(documentMetadataKey)
	if !ok {
		return false
	}
	doc, ok := val.(bool)
	return ok && doc
}

// DocumentComments returns the comments to write around a value given to a
// writer: its own comments if it is a document root, otherwise none.
func (v *Value) DocumentComments() Comments {
	if !v.IsDocument() {
		return Comments{}
	}
	return v.Comments()
}
