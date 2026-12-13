package parsing

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tomwright/dasel/v3/model"
)

// CommentCollector attaches full-line comments to the values around them, for
// formats that are read line by line. Readers report each comment and each
// value with the lines they are on, and the collector decides where each
// comment belongs, so that every format places comments the same way:
//   - Comments directly after a value, followed by a blank line, come after that value.
//     The same goes for a header, such as a table header, with no values after it.
//   - Comments at the top of a document, followed by a blank line, come before the document.
//   - Comments at the end of a document, after a blank line, come after the document.
//   - Any other comment comes before the next value.
//
// Writers use the same layout, so comments stay where they are across a read
// and write in any of these formats.
type CommentCollector struct {
	doc    *model.Value
	groups []commentGroup
	last   *model.Value
	// header is the last header, while no value has followed it.
	header   *model.Value
	lastLine int
	started  bool
}

// commentGroup is a run of comments on consecutive lines.
type commentGroup struct {
	lines      []string
	start, end int
}

// NewCommentCollector returns a collector for the comments in a document,
// or in a block within one if doc is nil.
func NewCommentCollector(doc *model.Value) *CommentCollector {
	return &CommentCollector{doc: doc}
}

// Comment records a full-line comment, without its comment marker.
func (c *CommentCollector) Comment(text string, line int) {
	c.CommentLines(text, line, line)
}

// CommentLines records a comment written over the lines start to end that is
// kept as one entry, such as a block comment kept as it was written.
func (c *CommentCollector) CommentLines(text string, start, end int) {
	if n := len(c.groups); n > 0 && c.groups[n-1].end == start-1 {
		c.groups[n-1].lines = append(c.groups[n-1].lines, text)
		c.groups[n-1].end = end
		return
	}
	c.groups = append(c.groups, commentGroup{lines: []string{text}, start: start, end: end})
}

// Value attaches the comments recorded since the last value to v, which is on
// lines start to end, or to the value before it.
func (c *CommentCollector) Value(v *model.Value, start, end int) {
	// A value after a header is inside it, so the comments between them
	// come before the value.
	c.attach(v, start, c.last)
	c.last = v
	c.header = nil
	c.lastLine = end
}

// Header attaches comments like Value, for a value whose contents follow it,
// such as a table or section header. Comments after a header come before the
// first value inside it rather than after the header, unless there is no
// value inside it. The document itself can be given as the header of the
// values at its top, which is never treated as empty.
func (c *CommentCollector) Header(v *model.Value, line int) {
	c.attach(v, line, c.previous())
	c.last = nil
	c.header = nil
	if v != c.doc {
		c.header = v
		c.lastLine = line
	}
}

// previous returns the value that comments directly after the last line
// come after: the last value, or the last header if no value followed it.
func (c *CommentCollector) previous() *model.Value {
	if c.last != nil {
		return c.last
	}
	return c.header
}

// attach attaches the comments recorded since prev, the value before v, to
// prev or v.
func (c *CommentCollector) attach(v *model.Value, start int, prev *model.Value) {
	if len(c.groups) == 0 {
		c.started = true
		return
	}
	groups := c.groups
	c.groups = nil
	if len(groups) > 0 && prev != nil && groups[0].start == c.lastLine+1 && groups[0].end < start-1 {
		AddCommentsAfter(prev, groups[0].lines)
		groups = groups[1:]
	}
	if !c.started && c.doc != nil {
		for len(groups) > 0 && groups[0].end < start-1 {
			AddCommentsBefore(c.doc, groups[0].lines)
			groups = groups[1:]
		}
	}
	c.started = true
	before := make([]string, 0)
	for _, g := range groups {
		before = append(before, g.lines...)
	}
	AddCommentsBefore(v, before)
}

// End attaches the comments left at the end of the document or block.
// Comments directly after the last value, or after the last header if no
// value followed it, come after it. In a document, the rest come after the
// document. In a block they come after the last value, or after the block
// itself if it is empty.
func (c *CommentCollector) End(block *model.Value) {
	groups := c.groups
	c.groups = nil
	if len(groups) == 0 {
		return
	}
	if prev := c.previous(); prev != nil && (c.doc == nil || groups[0].start == c.lastLine+1) {
		AddCommentsAfter(prev, groups[0].lines)
		groups = groups[1:]
	}
	target := c.doc
	if target == nil {
		target = c.last
	}
	if target == nil {
		target = block
	}
	for _, g := range groups {
		AddCommentsAfter(target, g.lines)
	}
}

// AddCommentsBefore adds comment lines after any existing before comments of v.
func AddCommentsBefore(v *model.Value, lines []string) {
	if len(lines) == 0 || v == nil {
		return
	}
	c := v.Comments()
	c.Before = append(c.Before, lines...)
	v.SetComments(c)
}

// AddCommentsAfter adds comment lines after any existing after comments of v.
func AddCommentsAfter(v *model.Value, lines []string) {
	if len(lines) == 0 || v == nil {
		return
	}
	c := v.Comments()
	c.After = append(c.After, lines...)
	v.SetComments(c)
}

// SetInlineComment sets the inline comment of v, if it does not have one.
func SetInlineComment(v *model.Value, text string) {
	if text == "" || v == nil {
		return
	}
	c := v.Comments()
	if c.Inline != "" {
		return
	}
	c.Inline = text
	v.SetComments(c)
}

// StripCommentMarker returns a single line comment without its marker, such
// as # or //, and without the space following it.
func StripCommentMarker(comment string, marker string) string {
	comment = strings.TrimPrefix(strings.TrimSpace(comment), marker)
	return strings.TrimRight(strings.TrimPrefix(comment, " "), " \t\r")
}

// CommentLine returns a comment line with the given marker, such as # or //.
// A space separates the marker from the text, unless the text starts with the
// marker's first character, so that comments such as "## Section" or a row of
// # characters are written as they were read. Text that starts with a /*
// block comment is still given a space, so it is not written as ///*.
func CommentLine(marker string, text string) string {
	if text == "" {
		return marker
	}
	if text[0] == marker[0] && !strings.HasPrefix(text, "/*") {
		return marker + text
	}
	return marker + " " + text
}

// EscapeCommentCharacters returns text with each character keep returns false
// for, and each byte that isn't valid UTF-8, written as an escape such as
// \u0001 or \xE9. A comment read from one format can hold characters that
// another can't hold in a comment, which would make the document unreadable.
func EscapeCommentCharacters(text string, keep func(rune) bool) string {
	if utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool { return !keep(r) }) {
		return text
	}
	var sb strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&sb, `\x%02X`, text[i])
		case !keep(r):
			fmt.Fprintf(&sb, `\u%04X`, r)
		default:
			sb.WriteRune(r)
		}
		i += size
	}
	return sb.String()
}

// CommentLines returns the comment lines with any line holding a line break
// split into separate lines, for formats whose comments end at a line break.
func CommentLines(lines []string) []string {
	if !slices.ContainsFunc(lines, hasLineBreak) {
		return lines
	}
	res := make([]string, 0, len(lines))
	for _, l := range lines {
		res = append(res, splitLines(l)...)
	}
	return res
}

// InlineCommentText returns an inline comment on a single line, with any line
// breaks replaced by spaces.
func InlineCommentText(text string) string {
	if !hasLineBreak(text) {
		return text
	}
	return strings.Join(splitLines(text), " ")
}

func hasLineBreak(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

// splitLines splits a comment into its lines, without the white space at
// their ends, which reading the comment back would trim.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}
	return lines
}

// SourcePos is a position in a document.
type SourcePos struct {
	Line int
	Col  int
}

// Before returns true if p comes before o.
func (p SourcePos) Before(o SourcePos) bool {
	return p.Line < o.Line || (p.Line == o.Line && p.Col < o.Col)
}

// LineIndex finds the line and column of byte offsets in a document.
type LineIndex struct {
	// starts holds the offset each line starts at.
	starts []int64
}

// NewLineIndex returns the index of the lines in data, so that the position
// of an offset can be found without counting the lines before it each time.
func NewLineIndex(data []byte) *LineIndex {
	starts := []int64{0}
	for i := 0; ; {
		n := bytes.IndexByte(data[i:], '\n')
		if n < 0 {
			break
		}
		i += n + 1
		starts = append(starts, int64(i))
	}
	return &LineIndex{starts: starts}
}

// Pos returns the line and column of a byte offset, both counted from 1.
func (l *LineIndex) Pos(offset int64) SourcePos {
	i, found := slices.BinarySearch(l.starts, offset)
	if !found {
		i--
	}
	return SourcePos{Line: i + 1, Col: int(offset-l.starts[i]) + 1}
}

// SourceComment is a comment read from a document, along with where it was written.
type SourceComment struct {
	// Lines are the lines of the comment, without comment markers.
	Lines []string
	// Pos is where the comment starts.
	Pos SourcePos
	// EndLine is the line the comment ends on, when its last entry in Lines
	// is written over more than one line. Otherwise it can be left as zero.
	EndLine int
	// Inline is true if the comment follows other code on its line.
	Inline bool
}

// endLine returns the line the comment ends on.
func (c SourceComment) endLine() int {
	return max(c.Pos.Line+len(c.Lines)-1, c.EndLine)
}

// SourceEntry is a value read from a document, along with where it was written,
// for formats where values hold other values between brackets or braces.
type SourceEntry struct {
	Value *model.Value
	// Start and End are where the entry starts and ends.
	Start, End SourcePos
	// InlineLine is the line on which a trailing comment is the entry's inline comment.
	InlineLine int
	// InnerStart and InnerEnd surround the entry's contents, such as a block's
	// body. Comments within them are passed to Children rather than attached here.
	InnerStart, InnerEnd SourcePos
	// Children attaches the comments within the entry's contents to them.
	Children func([]SourceComment)
}

// AttachSourceComments attaches comments to the entries held by container,
// whose opening bracket or brace is on openLine. Comments within an entry are
// passed on to it. doc is the document when container is the document, and
// nil otherwise.
//
// A comment after an entry on the same line is its inline comment, as is a
// comment after the opening bracket of the container before any entry. A
// comment after the closing bracket of an entry whose inline comment goes on
// an earlier line, such as after its opening bracket, comes after the entry.
// Full-line comments are placed by a CommentCollector.
func AttachSourceComments(entries []SourceEntry, comments []SourceComment, container *model.Value, doc *model.Value, openLine int) {
	if len(comments) == 0 {
		return
	}
	// Readers mostly give the entries in order already.
	if !slices.IsSortedFunc(entries, compareEntryStarts) {
		entries = slices.Clone(entries)
		slices.SortFunc(entries, compareEntryStarts)
	}

	// The entries with contents, in order. Entries don't overlap, so a
	// comment can only be within the last of them that starts before it.
	parents := make([]int, 0)
	for i, e := range entries {
		if e.Children != nil {
			parents = append(parents, i)
		}
	}
	own := make([]SourceComment, 0, len(comments))
	// inner holds the comments within each of the parents.
	inner := make([][]SourceComment, len(parents))
	for _, c := range comments {
		n, _ := slices.BinarySearchFunc(parents, c.Pos, func(i int, p SourcePos) int {
			if p.Before(entries[i].InnerStart) {
				return 1
			}
			return -1
		})
		if n > 0 && c.Pos.Before(entries[parents[n-1]].InnerEnd) {
			inner[n-1] = append(inner[n-1], c)
			continue
		}
		own = append(own, c)
	}

	collector := NewCommentCollector(doc)
	var prev *SourceEntry
	// next is the entry after the comment, if any. A comment followed on the
	// same line by the next entry, as in a document written on one line,
	// comes before that entry rather than being the inline comment of the
	// one before it.
	handle := func(c SourceComment, next *SourceEntry) {
		// An empty comment after code on its line has nothing to keep. It is
		// dropped wherever it is, as it is when it would be an inline
		// comment, so the output doesn't change on another pass.
		if c.Inline && strings.TrimSpace(strings.Join(c.Lines, "")) == "" {
			return
		}
		if c.Inline && (next == nil || next.Start.Line > c.endLine()) {
			// A comment after the closing bracket or tag of an entry written
			// over several lines comes after the entry. As its inline
			// comment, it would be written on the line the entry starts on.
			if prev != nil && c.Pos.Line == prev.End.Line && prev.InlineLine != prev.End.Line {
				AddCommentsAfter(prev.Value, c.Lines)
				return
			}
			if prev != nil && c.Pos.Line == prev.InlineLine && prev.Value.Comments().Inline == "" {
				SetInlineComment(prev.Value, strings.Join(c.Lines, " "))
				return
			}
			if prev == nil && c.Pos.Line == openLine && container.Comments().Inline == "" {
				SetInlineComment(container, strings.Join(c.Lines, " "))
				return
			}
		}
		for i, l := range c.Lines {
			line := c.Pos.Line + i
			end := line
			if i == len(c.Lines)-1 {
				end = c.endLine()
			}
			collector.CommentLines(l, line, end)
		}
	}

	ci, pi := 0, 0
	for i := range entries {
		e := &entries[i]
		for ci < len(own) && own[ci].Pos.Before(e.Start) {
			handle(own[ci], e)
			ci++
		}
		collector.Value(e.Value, e.Start.Line, e.End.Line)
		prev = e
		if e.Children != nil {
			e.Children(inner[pi])
			pi++
		}
	}
	for ; ci < len(own); ci++ {
		handle(own[ci], nil)
	}
	collector.End(container)
}

// compareEntryStarts orders entries by where they start.
func compareEntryStarts(a, b SourceEntry) int {
	switch {
	case a.Start.Before(b.Start):
		return -1
	case b.Start.Before(a.Start):
		return 1
	default:
		return 0
	}
}

// InlineCommentBefore returns the comments with the inline comment, if any,
// moved to the end of the comments before, for a value written where an
// inline comment can't go, such as a document with no line of its own.
func InlineCommentBefore(c model.Comments) model.Comments {
	if c.Inline == "" {
		return c
	}
	c.Before = append(slices.Clone(c.Before), c.Inline)
	c.Inline = ""
	return c
}

// BlockCommentLines returns the lines of a /* */ comment without its markers
// or the indentation of each line.
func BlockCommentLines(comment string) []string {
	comment = strings.TrimSuffix(strings.TrimPrefix(comment, "/*"), "*/")
	lines := strings.Split(strings.ReplaceAll(comment, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	// Drop the empty lines left by markers on lines of their own.
	for len(lines) > 1 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
