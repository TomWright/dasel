package yaml

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"go.yaml.in/yaml/v4"
)

var _ parsing.Reader = (*yamlReader)(nil)

func newYAMLReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &yamlReader{
		maxExpansionDepth:  maxExpansionDepth,
		maxExpansionBudget: maxExpansionBudget,
	}, nil
}

type yamlReader struct {
	maxExpansionDepth  int
	maxExpansionBudget int
}

// ErrYamlExpansionDepthExceeded is returned when the maximum expansion depth is exceeded.
var ErrYamlExpansionDepthExceeded = errors.New("yaml expansion depth exceeded")

// ErrYamlExpansionBudgetExceeded is returned when the maximum expansion budget is exceeded.
var ErrYamlExpansionBudgetExceeded = errors.New("yaml expansion budget exceeded")

// ErrYamlInvalidMergeValue is returned when the value of a merge key (<<) is not a map or a sequence of maps.
var ErrYamlInvalidMergeValue = errors.New("yaml merge value must be a map or a sequence of maps")

// ErrYamlDuplicateMergeKey is returned when a mapping has more than one merge key (<<).
// Merging several maps is written as a sequence, as in <<: [*a, *b].
var ErrYamlDuplicateMergeKey = errors.New("yaml mapping key \"<<\" already defined")

const maxExpansionDepth = 32
const maxExpansionBudget = 1000

// Read reads a value from a byte slice.
func (j *yamlReader) Read(data []byte) (*model.Value, error) {
	src := sourceLines(data)
	// go-yaml places comments differently in a document with \r\n line
	// breaks, so it is given the document with \n line breaks, which YAML
	// reads the same way.
	d := yaml.NewDecoder(strings.NewReader(strings.Join(src, "\n")))
	docs := make([]*yaml.Node, 0)
	for {
		var doc yaml.Node
		if err := d.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		docs = append(docs, &doc)
	}
	bounds := documentBounds(docs, src)
	res := make([]*yamlValue, 0, len(docs))
	for i, doc := range docs {
		expansionBudget := j.maxExpansionBudget
		unmarshalled := &yamlValue{
			expansionDepth:    0,
			maxExpansionDepth: j.maxExpansionDepth,
			expansionBudget:   &expansionBudget,
		}
		root := doc
		if doc.Kind == yaml.DocumentNode {
			if len(doc.Content) == 0 {
				root = nil
			} else {
				root = doc.Content[0]
			}
		}
		if root == nil {
			unmarshalled.value = model.NewNullValue()
		} else {
			var prev *yaml.Node
			if i > 0 {
				prev = docs[i-1]
			}
			moveDocumentStartComments(root, prev, src, bounds[i])
			moveAnchorLineComments(root, src)
			moveListItemFootComments(root, src)
			moveEmptyNodeLineComments(root, src)
			moveDirectDocumentFootComments(doc, root, src, bounds[i], len(docs) > 1)
			if rest := liftFootComments(root, src); len(rest) > 0 {
				root.FootComment = joinFootLines(root.FootComment, rest)
			}
			if err := unmarshalled.UnmarshalYAML(root); err != nil {
				return nil, err
			}
		}
		res = append(res, unmarshalled)
	}
	for i, yv := range res {
		yv.value.SetComments(documentComments(docs[i], bounds[i], len(docs) > 1, yv.value, src))
		yv.value.MarkAsDocument()
	}

	switch len(res) {
	case 0:
		// go-yaml reads no document from one holding only comments.
		res := model.NewNullValue()
		if lines := sourceComments(src, 1, len(src)); len(lines) > 0 {
			res.SetComments(model.Comments{Before: lines})
			res.MarkAsDocument()
		}
		return res, nil
	case 1:
		return res[0].value, nil
	default:
		slice := model.NewSliceValue()
		slice.MarkAsBranch()
		for _, v := range res {
			if v == nil {
				continue
			}
			if err := slice.Append(v.value); err != nil {
				return nil, err
			}
		}
		return slice, nil
	}
}

func (yv *yamlValue) UnmarshalYAML(value *yaml.Node) error {
	yv.node = value
	if yv.expansionDepth > yv.maxExpansionDepth {
		return ErrYamlExpansionDepthExceeded
	}
	switch value.Kind {
	case yaml.ScalarNode:
		switch value.Tag {
		case "!!bool":
			var b bool
			if err := value.Decode(&b); err != nil {
				// Accept the YAML 1.1 spellings (yes/no/on/off) when the value
				// is explicitly tagged !!bool, as documents written for YAML 1.1
				// parsers commonly use them.
				yaml11, ok := parseYAML11Bool(value.Value)
				if !ok {
					return err
				}
				b = yaml11
			}
			yv.value = model.NewBoolValue(b)
		case "!!int":
			i, err := parseYAMLInt(value.Value)
			if err != nil {
				return err
			}
			yv.value = model.NewIntValue(i)
		case "!!float":
			var f float64
			if err := value.Decode(&f); err != nil {
				// Older versions of dasel wrote infinity and NaN as
				// "!!float +Inf", "!!float -Inf" and "!!float NaN", which the
				// YAML library rejects. Fall back to strconv.ParseFloat so
				// those documents stay readable.
				parsed, parseErr := strconv.ParseFloat(value.Value, 64)
				if parseErr != nil {
					return err
				}
				f = parsed
			}
			yv.value = model.NewFloatValue(f)
		case "!!null":
			yv.value = model.NewNullValue()
		case "!!str":
			yv.value = model.NewStringValue(value.Value)
			if value.Style != 0 {
				yv.value.SetMetadataValue("yaml-style", value.Style)
			}
		default:
			yv.value = model.NewStringValue(value.Value)
			if value.Style != 0 {
				yv.value.SetMetadataValue("yaml-style", value.Style)
			}
		}
	case yaml.DocumentNode:
		yv.value = model.NewNullValue()
	case yaml.SequenceNode:
		res := model.NewSliceValue()
		for _, item := range value.Content {
			newItem := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newItem.UnmarshalYAML(item); err != nil {
				return err
			}
			newItem.value.SetComments(nodeComments(item))
			if err := res.Append(newItem.value); err != nil {
				return err
			}
		}
		yv.value = res
	case yaml.MappingNode:
		res := model.NewMapValue()
		mergeLine := 0
		// merged holds the values set by the merge key, by key.
		var merged map[string]*model.Value
		// pending holds the comments of a merge key that set no keys,
		// which go before the next key.
		var pending []string
		var last *model.Value
		for i := 0; i < len(value.Content); i += 2 {
			key := value.Content[i]
			val := value.Content[i+1]

			if key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge" {
				// go-yaml rejects a second merge key in the same mapping too.
				if mergeLine != 0 {
					return fmt.Errorf("%w at line %d (duplicate at line %d)", ErrYamlDuplicateMergeKey, mergeLine, key.Line)
				}
				mergeLine = key.Line
				keys, values, err := yv.mergeInto(res, val)
				if err != nil {
					return err
				}
				merged = make(map[string]*model.Value, len(keys))
				for n, k := range keys {
					merged[k] = values[n]
				}
				// The merge key is not written, so its comments go around
				// the keys it sets.
				c := mergeComments(nodeComments(key), nodeComments(val))
				if len(values) == 0 {
					pending = slices.Concat(c.Before, commentLines(c.Inline), c.After)
					continue
				}
				first := values[0].Comments()
				first.Before = slices.Concat(c.Before, first.Before)
				if first.Inline == "" {
					first.Inline = c.Inline
				} else if c.Inline != "" {
					first.Before = append(first.Before, c.Inline)
				}
				values[0].SetComments(first)
				parsing.AddCommentsAfter(values[len(values)-1], c.After)
				last = values[len(values)-1]
				continue
			}

			newKey := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newKey.UnmarshalYAML(key); err != nil {
				return err
			}

			newVal := &yamlValue{
				expansionDepth:    yv.expansionDepth,
				maxExpansionDepth: yv.maxExpansionDepth,
				expansionBudget:   yv.expansionBudget,
			}
			if err := newVal.UnmarshalYAML(val); err != nil {
				return err
			}

			keyStr, err := newKey.value.StringValue()
			if err != nil {
				return fmt.Errorf("keys are expected to be strings: %w", err)
			}

			c := mergeComments(nodeComments(key), nodeComments(val))
			c.Before = append(pending, c.Before...)
			pending = nil
			if old, ok := merged[keyStr]; ok {
				// The key replaces one set by the merge key, so it keeps
				// the comments that were given to that.
				c = combineComments(old.Comments(), c)
			}
			newVal.value.SetComments(c)

			if err := res.SetMapKey(keyStr, newVal.value); err != nil {
				return err
			}
			last = newVal.value
		}
		parsing.AddCommentsAfter(last, pending)
		yv.value = res
	case yaml.AliasNode:
		if yv.expansionBudget != nil {
			*yv.expansionBudget = *yv.expansionBudget - 1
			if *yv.expansionBudget < 0 {
				return ErrYamlExpansionBudgetExceeded
			}
		}
		newVal := &yamlValue{
			expansionDepth:    yv.expansionDepth + 1,
			maxExpansionDepth: yv.maxExpansionDepth,
			expansionBudget:   yv.expansionBudget,
		}
		if err := newVal.UnmarshalYAML(value.Alias); err != nil {
			return err
		}
		// The comments within the anchored value are written where it is,
		// and are not repeated wherever it is used.
		clearComments(newVal.value)
		yv.value = newVal.value
		yv.value.SetMetadataValue("yaml-alias", value.Value)
	}
	if value.Style&yaml.FlowStyle != 0 && (value.Kind == yaml.MappingNode || value.Kind == yaml.SequenceNode) {
		yv.value.SetMetadataValue("yaml-style", yaml.FlowStyle)
	}
	return nil
}

// mergeInto copies the keys of a merge key's (<<) value into res, and
// returns the keys it set along with their values.
// The value must be a map, an alias to a map, or a sequence of those.
// A key that is already in res is not replaced, so explicit keys written before
// the merge key and keys from earlier maps in a sequence win. Explicit keys written
// after the merge key replace merged keys when they are set.
// See https://yaml.org/type/merge.html.
func (yv *yamlValue) mergeInto(res *model.Value, node *yaml.Node) ([]string, []*model.Value, error) {
	sources := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		sources = node.Content
	}
	keys := make([]string, 0)
	values := make([]*model.Value, 0)

	for _, source := range sources {
		newVal := &yamlValue{
			expansionDepth:    yv.expansionDepth,
			maxExpansionDepth: yv.maxExpansionDepth,
			expansionBudget:   yv.expansionBudget,
		}
		if err := newVal.UnmarshalYAML(source); err != nil {
			return nil, nil, err
		}
		if !newVal.value.IsMap() {
			return nil, nil, fmt.Errorf("%w: got %s", ErrYamlInvalidMergeValue, newVal.value.Type())
		}

		if err := newVal.value.RangeMap(func(key string, val *model.Value) error {
			exists, err := res.MapKeyExists(key)
			if err != nil {
				return err
			}
			if exists {
				return nil
			}
			keys = append(keys, key)
			values = append(values, val)
			return res.SetMapKey(key, val)
		}); err != nil {
			return nil, nil, err
		}
	}
	return keys, values, nil
}

// parseYAML11Bool parses the YAML 1.1 boolean spellings yes, no, on and off,
// case-insensitively. The second return value is false if s is not one of them.
func parseYAML11Bool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "yes", "on":
		return true, true
	case "no", "off":
		return false, true
	default:
		return false, false
	}
}

func parseYAMLInt(s string) (int64, error) {
	// Strip leading sign for prefix detection.
	clean := s
	if len(clean) > 0 && (clean[0] == '+' || clean[0] == '-') {
		clean = clean[1:]
	}

	switch {
	case strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X"):
		return strconv.ParseInt(s, 0, 64)
	case strings.HasPrefix(clean, "0o") || strings.HasPrefix(clean, "0O"):
		return strconv.ParseInt(s, 0, 64)
	case strings.HasPrefix(clean, "0b") || strings.HasPrefix(clean, "0B"):
		return strconv.ParseInt(s, 0, 64)
	default:
		// YAML 1.2 allows underscores in decimal integers (e.g. 1_000).
		// strconv.ParseInt with base 10 does not support underscores,
		// so we strip them before parsing.
		return strconv.ParseInt(strings.ReplaceAll(s, "_", ""), 10, 64)
	}
}

// commentLines splits a go-yaml comment into its lines, without the # markers.
func commentLines(comment string) []string {
	if comment == "" {
		return nil
	}
	res := make([]string, 0)
	for _, line := range strings.Split(comment, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		res = append(res, commentLine(line))
	}
	return res
}

// commentLine returns a single comment line without its # marker.
func commentLine(comment string) string {
	comment = strings.TrimPrefix(strings.TrimSpace(comment), "#")
	return strings.TrimPrefix(comment, " ")
}

// nodeComments returns the comments go-yaml attached to the node.
func nodeComments(n *yaml.Node) model.Comments {
	return model.Comments{
		Before: commentLines(n.HeadComment),
		Inline: commentLine(n.LineComment),
		After:  commentLines(n.FootComment),
	}
}

// combineComments returns the comments of a value that replaces another,
// keeping those of the value it replaces.
func combineComments(old, c model.Comments) model.Comments {
	res := model.Comments{
		Before: slices.Concat(old.Before, c.Before),
		Inline: c.Inline,
		After:  slices.Concat(old.After, c.After),
	}
	if res.Inline == "" {
		res.Inline = old.Inline
	} else if old.Inline != "" {
		res.Before = append(res.Before, old.Inline)
	}
	return res
}

// clearComments removes the comments of a value and the values within it.
func clearComments(v *model.Value) {
	v.SetComments(model.Comments{})
	switch {
	case v.IsMap():
		_ = v.RangeMap(func(_ string, item *model.Value) error {
			clearComments(item)
			return nil
		})
	case v.IsSlice():
		_ = v.RangeSlice(func(_ int, item *model.Value) error {
			clearComments(item)
			return nil
		})
	}
}

// sourceLines returns the lines of a document, for finding comments that
// go-yaml does not give to any node.
func sourceLines(data []byte) []string {
	text := strings.TrimPrefix(string(data), "\ufeff")
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

// sourceComments returns the full-line comments on lines start to end of the
// source, counted from 1.
func sourceComments(src []string, start, end int) []string {
	res := make([]string, 0)
	for l := max(start, 1); l <= end && l <= len(src); l++ {
		if line := strings.TrimSpace(src[l-1]); strings.HasPrefix(line, "#") {
			res = append(res, commentLine(line))
		}
	}
	return res
}

// isEmptyDocument returns true if a document has no content, such as one
// holding only comments.
func isEmptyDocument(doc *yaml.Node) bool {
	if doc.Kind != yaml.DocumentNode {
		return false
	}
	if len(doc.Content) == 0 {
		return true
	}
	root := doc.Content[0]
	return root.Kind == yaml.ScalarNode && root.ShortTag() == "!!null" && root.Value == "" && root.Anchor == ""
}

// lineRange is a range of lines in the source, counted from 1.
type lineRange struct {
	start, end int
}

// documentBounds returns the lines each document runs over. A document ends
// at the last --- or ... marker before the next document's content, so the
// comments after that marker belong to the next document.
func documentBounds(docs []*yaml.Node, src []string) []lineRange {
	res := make([]lineRange, len(docs))
	start := 1
	for i := range docs {
		end, nextStart := len(src), len(src)+1
		if i+1 < len(docs) {
			next := docs[i+1].Line
			end, nextStart = next-1, next
			for l := min(next, len(src)); l > docs[i].Line; l-- {
				if isDocumentMarker(src[l-1]) {
					// The marker line is skipped when reading comments, so
					// both documents can include it.
					end, nextStart = l, l
					break
				}
			}
		}
		res[i] = lineRange{start: start, end: end}
		start = nextStart
	}
	return res
}

// isDocumentMarker returns true if the line is a --- or ... document marker,
// optionally followed by a comment.
func isDocumentMarker(line string) bool {
	for _, marker := range []string{"---", "..."} {
		if line == marker || strings.HasPrefix(line, marker+" ") || strings.HasPrefix(line, marker+"\t") {
			rest := strings.TrimSpace(line[len(marker):])
			return rest == "" || strings.HasPrefix(rest, "#")
		}
	}
	return false
}

// documentComments returns the comments around doc, whose value is v.
// go-yaml gives these to the document node and the node at its root. In a
// stream of several documents it gives the comments at the start of one
// document to the end of the one before, and loses comments around a
// document with no content, so there they are read from the source.
func documentComments(doc *yaml.Node, bounds lineRange, multi bool, v *model.Value, src []string) model.Comments {
	c := v.Comments()
	if doc.Kind != yaml.DocumentNode {
		return c
	}
	if isEmptyDocument(doc) {
		return model.Comments{Before: sourceComments(src, bounds.start, bounds.end)}
	}
	root := doc.Content[0]
	head, foot := commentLines(doc.HeadComment), commentLines(doc.FootComment)
	switch {
	case multi:
		head, foot = documentSourceComments(doc, src, bounds.start, bounds.end)
	case startMarkerLine(root, src, bounds) > 0:
		// go-yaml gives the comments after a --- marker at the start of a
		// document to its first node, or loses them before a flow style
		// value, rather than to the document.
		head, _ = documentSourceComments(doc, src, bounds.start, bounds.end)
	}
	c.Before = slices.Concat(head, c.Before, commentLines(root.HeadComment))
	if c.Inline == "" {
		c.Inline = commentLine(root.LineComment)
	}
	c.After = slices.Concat(commentLines(root.FootComment), c.After, foot)
	return c
}

// startMarkerLine returns the line of the --- marker that starts the document
// with root as its root, or 0 if there is none before its content.
func startMarkerLine(root *yaml.Node, src []string, bounds lineRange) int {
	first := firstContentLine(root)
	for l := min(first, len(src)+1) - 1; l >= max(bounds.start, 1); l-- {
		if strings.HasPrefix(src[l-1], "---") && startsDocument(src[l-1]) {
			return l
		}
	}
	return 0
}

// moveDocumentStartComments removes the comments after a --- marker at the
// start of a document that are followed by a blank line from the nodes on the
// first line of the document. go-yaml gives the first of them to the first of
// those nodes as the comments after it, unless it gives them to prev, the
// document before, which would write them after it, and in a stream of several
// documents twice. It gives the rest to it as the comments before it. They are
// read from the source as comments of the document instead, as they would be
// without the marker.
func moveDocumentStartComments(root, prev *yaml.Node, src []string, bounds lineRange) {
	marker := startMarkerLine(root, src, bounds)
	if marker == 0 {
		return
	}
	first := firstContentLine(root)
	blank := 0
	for l := first - 1; l > marker; l-- {
		if strings.TrimSpace(src[l-1]) == "" {
			blank = l
			break
		}
	}
	pool := sourceComments(src, marker+1, blank)
	if len(pool) == 0 {
		return
	}
	nodes := make([]*yaml.Node, 0)
	walkNodes(root, func(n *yaml.Node) {
		if n.Line == first {
			nodes = append(nodes, n)
		}
	})
	// The comments from the start of the document come first in the
	// comments after a node, followed by any that are after it, and then
	// first in the comments before it.
	if group := firstCommentGroup(src, marker+1); prev != nil && endsWith(commentLines(prev.FootComment), group) {
		pool = pool[len(group):]
	} else {
		for _, n := range nodes {
			n.FootComment = removeLeadingLines(n.FootComment, &pool)
		}
	}
	for _, n := range nodes {
		n.HeadComment = removeLeadingLines(n.HeadComment, &pool)
	}
}

// firstCommentGroup returns the first run of comment lines from line start,
// counted from 1, after any blank lines.
func firstCommentGroup(src []string, start int) []string {
	l := max(start, 1)
	for l <= len(src) && strings.TrimSpace(src[l-1]) == "" {
		l++
	}
	res := make([]string, 0)
	for ; l <= len(src); l++ {
		line := strings.TrimSpace(src[l-1])
		if !strings.HasPrefix(line, "#") {
			break
		}
		res = append(res, commentLine(line))
	}
	return res
}

// endsWith returns true if lines ends with end.
func endsWith(lines, end []string) bool {
	return len(end) <= len(lines) && slices.Equal(lines[len(lines)-len(end):], end)
}

// removeLeadingLines removes the lines at the start of a go-yaml comment that
// match the first lines of pool, and removes those from pool.
func removeLeadingLines(comment string, pool *[]string) string {
	if comment == "" || len(*pool) == 0 {
		return comment
	}
	lines := strings.Split(comment, "\n")
	n := 0
	for i := 0; i < len(lines) && len(*pool) > 0; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if commentLine(line) != (*pool)[0] {
			break
		}
		*pool = (*pool)[1:]
		n = i + 1
	}
	if n == 0 {
		return comment
	}
	return strings.TrimLeft(strings.Join(lines[n:], "\n"), "\n")
}

// documentSourceComments returns the comments at the start and at the end of
// a document, on lines start to end of the source, that go-yaml did not give
// to the nodes at the start and end of the document.
func documentSourceComments(doc *yaml.Node, src []string, start, end int) ([]string, []string) {
	leading, trailing := documentSourceCommentLines(doc, src, start, end)
	texts := func(lines []footLine) []string {
		res := make([]string, len(lines))
		for i, l := range lines {
			res[i] = l.text
		}
		return res
	}
	return texts(leading), texts(trailing)
}

// documentSourceCommentLines returns the comments documentSourceComments
// does, with the lines they are on.
func documentSourceCommentLines(doc *yaml.Node, src []string, start, end int) ([]footLine, []footLine) {
	root := doc.Content[0]
	offset := min(max(start, 1), len(src))
	lines := src[offset-1 : min(end, len(src))]

	leading := make([]footLine, 0)
	first := 0
	for ; first < len(lines); first++ {
		line := strings.TrimSpace(lines[first])
		if line == "" || isDocumentMarker(line) || strings.HasPrefix(line, "%") {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			break
		}
		leading = append(leading, footLine{text: commentLine(line), line: offset + first})
	}

	trailing := make([]footLine, 0)
	last := lastNode(root)
	// The lines at the end of a block scalar can start with #, so after one
	// only lines that are less indented than its content are comments.
	blockScalar := last.Kind == yaml.ScalarNode && last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
	contentIndent := 0
	if blockScalar {
		contentIndent = blockScalarIndent(last, src)
	}
	// A quoted scalar can go on over lines that start with #.
	contentEnd := quotedScalarEnd(last, src)
	for l := len(lines) - 1; l >= first && offset+l > contentEnd; l-- {
		line := strings.TrimSpace(lines[l])
		if line == "" || isDocumentMarker(line) {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			break
		}
		if blockScalar && indentOf(lines[l]) >= contentIndent {
			break
		}
		trailing = append(trailing, footLine{text: commentLine(line), line: offset + l})
	}
	slices.Reverse(trailing)

	// go-yaml gives some of these comments to the nodes on the first line of
	// the document, or to the last nodes in it, and those are kept with them.
	headAttached := map[string]int{}
	firstLine := firstContentLine(root)
	walkNodes(root, func(n *yaml.Node) {
		if n.Line == firstLine {
			for _, l := range commentLines(n.HeadComment) {
				headAttached[l]++
			}
		}
	})
	footAttached := map[string]int{}
	for n := root; n != nil; n = lastChild(n) {
		nodes := []*yaml.Node{n}
		// go-yaml gives the comments after a mapping entry to its key.
		if n.Kind == yaml.MappingNode && len(n.Content) >= 2 {
			nodes = append(nodes, n.Content[len(n.Content)-2])
		}
		for _, node := range nodes {
			for _, l := range commentLines(node.FootComment) {
				footAttached[l]++
			}
		}
	}
	unattached := func(lines []footLine, attached map[string]int) []footLine {
		res := make([]footLine, 0, len(lines))
		for _, l := range lines {
			if attached[l.text] > 0 {
				attached[l.text]--
				continue
			}
			res = append(res, l)
		}
		return res
	}
	// The comments go-yaml attached are the ones nearest the content: the
	// last of those at the start, and the first of those at the end.
	slices.Reverse(leading)
	leading = unattached(leading, headAttached)
	slices.Reverse(leading)
	return leading, unattached(trailing, footAttached)
}

// indentOf returns the number of spaces and tabs a line starts with.
func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// blockScalarIndent returns the indentation of the content of a block scalar,
// which is that of its first line that isn't blank.
func blockScalarIndent(n *yaml.Node, src []string) int {
	for l := n.Line + 1; l <= len(src); l++ {
		if strings.TrimSpace(src[l-1]) != "" {
			return indentOf(src[l-1])
		}
	}
	return n.Column
}

// walkNodes calls fn for n and every node within it.
func walkNodes(n *yaml.Node, fn func(*yaml.Node)) {
	fn(n)
	for _, child := range n.Content {
		walkNodes(child, fn)
	}
}

// firstContentLine returns the line the content of n starts on.
func firstContentLine(n *yaml.Node) int {
	line := n.Line
	walkNodes(n, func(c *yaml.Node) {
		if c.Line > 0 && (line == 0 || c.Line < line) {
			line = c.Line
		}
	})
	return line
}

// lastChild returns the last node within n, if any. For a mapping this is
// the value of its last entry.
func lastChild(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode || len(n.Content) == 0 {
		return nil
	}
	return n.Content[len(n.Content)-1]
}

// lastNode returns the last node written within n.
func lastNode(n *yaml.Node) *yaml.Node {
	for c := lastChild(n); c != nil; c = lastChild(n) {
		n = c
	}
	return n
}

// moveListItemFootComments moves the comments after a list item that is a
// block map, and are followed by a blank line, back to that item. go-yaml
// gives them to the first key of the next item, as the comments after it, so
// they would be written within that item.
func moveListItemFootComments(n *yaml.Node, src []string) {
	for _, child := range n.Content {
		moveListItemFootComments(child, src)
	}
	if n.Kind != yaml.SequenceNode || n.Style&yaml.FlowStyle != 0 {
		return
	}
	for i := 1; i < len(n.Content); i++ {
		item := n.Content[i]
		if item.Kind != yaml.MappingNode || item.Style&yaml.FlowStyle != 0 || len(item.Content) == 0 {
			continue
		}
		key := item.Content[0]
		foot := commentLines(key.FootComment)
		if len(foot) == 0 || !containsRun(commentsBeforeLine(src, item.Line), foot) {
			continue
		}
		// Comments found after the key, within the item, are where go-yaml
		// put them, and only share their text with those before the item.
		end := len(src)
		if len(item.Content) > 2 {
			end = item.Content[2].Line - 1
		} else if i+1 < len(n.Content) {
			end = n.Content[i+1].Line - 1
		}
		if containsRun(sourceComments(src, key.Line+1, end), foot) {
			continue
		}
		prev := n.Content[i-1]
		if prev.FootComment != "" {
			prev.FootComment += "\n"
		}
		prev.FootComment += key.FootComment
		key.FootComment = ""
	}
}

// commentsBeforeLine returns the comments on the lines directly before line,
// counted from 1, up to the first line that is not a comment or blank.
func commentsBeforeLine(src []string, line int) []string {
	start := min(line, len(src)+1)
	for start > 1 {
		if l := strings.TrimSpace(src[start-2]); l != "" && !strings.HasPrefix(l, "#") {
			break
		}
		start--
	}
	return sourceComments(src, start, line-1)
}

// containsRun returns true if run appears in lines, in order and together.
func containsRun(lines, run []string) bool {
	for i := 0; i+len(run) <= len(lines); i++ {
		if slices.Equal(lines[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

// footLine is a line of a comment that go-yaml gave to a node as a comment
// after it, with where it is in the source.
type footLine struct {
	text   string
	line   int
	column int
	// next is the column of the next line holding a value, or 0 if the
	// document ends first. A comment can't go after an entry less indented
	// than that line, as the value on it would then come before the comment.
	next int
}

// liftFootComments moves each comment after an entry of a block map, or an
// item of a block sequence, to the entry or item at its indentation. go-yaml
// gives a comment after a nested map to its last entry, however far it is
// indented, which would write it further in each time it is read. The lines
// that are less indented than every node in n are returned, to go to the
// entry or item n is in.
func liftFootComments(n *yaml.Node, src []string) []footLine {
	if n.Style&yaml.FlowStyle != 0 {
		return nil
	}
	up := make([]footLine, 0)
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, val := n.Content[i], n.Content[i+1]
			up = append(up, splitFootLines(key, val, key.Column, src)...)
		}
	case yaml.SequenceNode:
		for _, item := range n.Content {
			up = append(up, splitFootLines(item, item, n.Column, src)...)
		}
	}
	slices.SortStableFunc(up, func(a, b footLine) int { return a.line - b.line })
	return up
}

// splitFootLines gives owner, the key of an entry or an item, the comments
// after val, its value, that are indented to column or further, and returns
// the others.
func splitFootLines(owner, val *yaml.Node, column int, src []string) []footLine {
	lines := liftFootComments(val, src)
	// A comment that can't be found in the source stays where it is.
	own, ok := locateFootLines(owner.FootComment, val, src)
	kept := ""
	if ok {
		lines = append(lines, own...)
	} else {
		kept = owner.FootComment
	}
	slices.SortStableFunc(lines, func(a, b footLine) int { return a.line - b.line })
	up := make([]footLine, 0)
	keep := make([]footLine, 0, len(lines))
	for _, l := range lines {
		if l.column >= column || l.next >= column {
			keep = append(keep, l)
		} else {
			up = append(up, l)
		}
	}
	owner.FootComment = joinFootLines(kept, keep)
	return up
}

// locateFootLines finds the lines of comment, which go-yaml gave to the key
// of val as the comment after it, in the source. They are on the lines after
// val with nothing but blank lines and other comments between them. ok is
// false if they can't be found, and they are left where they are.
func locateFootLines(comment string, val *yaml.Node, src []string) ([]footLine, bool) {
	texts := commentLines(comment)
	if len(texts) == 0 {
		return nil, true
	}
	last := lastNode(val)
	l := last.Line
	walkNodes(val, func(n *yaml.Node) { l = max(l, n.Line) })
	l++
	if last.Kind == yaml.ScalarNode && last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		indent := blockScalarIndent(last, src)
		for ; l <= len(src); l++ {
			if line := src[l-1]; strings.TrimSpace(line) != "" && indentOf(line) < indent {
				break
			}
		}
	}
	res := make([]footLine, 0, len(texts))
	for ; l <= len(src) && len(res) < len(texts); l++ {
		line := strings.TrimSpace(src[l-1])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			return nil, false
		}
		if commentLine(line) == texts[len(res)] {
			res = append(res, footLine{text: line, line: l, column: indentOf(src[l-1]) + 1})
		}
	}
	if len(res) != len(texts) {
		return nil, false
	}
	next := 0
	for ; l <= len(src); l++ {
		line := strings.TrimSpace(src[l-1])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !isDocumentMarker(line) {
			next = indentOf(src[l-1]) + 1
		}
		break
	}
	for i := range res {
		res[i].next = next
	}
	return res, true
}

// joinFootLines adds lines to the comment after a node.
func joinFootLines(comment string, lines []footLine) string {
	for _, l := range lines {
		if comment != "" {
			comment += "\n"
		}
		comment += l.text
	}
	return comment
}

// moveDirectDocumentFootComments moves the comments directly after the last
// line of a document, with no blank line between, to the last entry in it.
// go-yaml gives them to the last entry, unless a --- marker follows them,
// when it gives them to the document, or loses them. liftFootComments then
// moves them to the entry at their indentation.
func moveDirectDocumentFootComments(doc, root *yaml.Node, src []string, bounds lineRange, multi bool) {
	if doc.Kind != yaml.DocumentNode {
		return
	}
	var owner *yaml.Node
	for n := root; n != nil; {
		switch {
		case n.Style&yaml.FlowStyle != 0:
			n = nil
		case n.Kind == yaml.MappingNode && len(n.Content) >= 2:
			owner = n.Content[len(n.Content)-2]
			n = n.Content[len(n.Content)-1]
		case n.Kind == yaml.SequenceNode && len(n.Content) > 0:
			owner = n.Content[len(n.Content)-1]
			n = owner
		default:
			n = nil
		}
	}
	if owner == nil {
		return
	}
	direct := directCommentsAfter(root, src, min(bounds.end, len(src)))
	if len(direct) == 0 {
		return
	}

	// go-yaml can give the first of them to an entry and leave the rest at
	// the document level. Which ones were left is found from the source, as
	// comments can share their text.
	_, docLines := documentSourceCommentLines(doc, src, bounds.start, bounds.end)
	left := map[int]bool{}
	for _, l := range docLines {
		left[l.line] = true
	}
	moved := make([]string, 0, len(direct))
	for _, l := range direct {
		if left[l.line] {
			moved = append(moved, l.text)
		}
	}
	if !multi {
		// A single document keeps the comments go-yaml gave it, and those
		// moved are the first of them. A multi document file reads them from
		// the source instead, as go-yaml can give them to the wrong document.
		lines := strings.Split(doc.FootComment, "\n")
		n := 0
		for n < len(moved) && n < len(lines) && commentLine(strings.TrimSpace(lines[n])) == commentLine(moved[n]) {
			n++
		}
		moved = moved[:n]
		doc.FootComment = strings.TrimLeft(strings.Join(lines[n:], "\n"), "\n")
	}
	if len(moved) == 0 {
		return
	}
	if owner.FootComment != "" {
		owner.FootComment += "\n"
	}
	owner.FootComment += strings.Join(moved, "\n")
}

// directCommentsAfter returns the comment lines that directly follow the
// last line of a node, up to line end.
func directCommentsAfter(root *yaml.Node, src []string, end int) []footLine {
	l := 0
	walkNodes(root, func(n *yaml.Node) { l = max(l, n.Line) })
	last := lastNode(root)
	// A quoted scalar can go on over lines that start with #.
	l = max(l, quotedScalarEnd(last, src)) + 1
	if last.Kind == yaml.ScalarNode && last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		// Skip the content of a block scalar, which can hold lines that
		// start with #.
		indent := blockScalarIndent(last, src)
		for ; l <= end; l++ {
			line := src[l-1]
			if startsDocument(line) || (strings.TrimSpace(line) != "" && indentOf(line) < indent) {
				break
			}
		}
		if l > end || strings.TrimSpace(src[l-2]) == "" {
			return nil
		}
	}
	res := make([]footLine, 0)
	for ; l >= 1 && l <= end; l++ {
		line := strings.TrimSpace(src[l-1])
		if !strings.HasPrefix(line, "#") {
			break
		}
		res = append(res, footLine{text: line, line: l})
	}
	return res
}

// quotedScalarEnd returns the line a scalar ends on, which for a quoted
// scalar can be after the line it starts on.
func quotedScalarEnd(n *yaml.Node, src []string) int {
	if n.Kind != yaml.ScalarNode || n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) == 0 || n.Line < 1 || n.Line > len(src) {
		return n.Line
	}
	quote := '\''
	if n.Style&yaml.DoubleQuotedStyle != 0 {
		quote = '"'
	}
	// go-yaml counts columns in characters. The scalar's column can be that
	// of a tag or anchor before the opening quote.
	line := []rune(src[n.Line-1])
	start := min(max(n.Column-1, 0), len(line))
	open := slices.Index(line[start:], quote)
	if open < 0 {
		return n.Line
	}
	pos := start + open + 1
	for l := n.Line; l <= len(src); l++ {
		if l != n.Line {
			line, pos = []rune(src[l-1]), 0
		}
		for ; pos < len(line); pos++ {
			switch {
			case quote == '"' && line[pos] == '\\':
				pos++
			case line[pos] == quote && quote == '\'' && pos+1 < len(line) && line[pos+1] == '\'':
				pos++
			case line[pos] == quote:
				return l
			}
		}
	}
	return n.Line
}

// startsDocument returns true if a line starts a document.
func startsDocument(line string) bool {
	for _, marker := range []string{"---", "..."} {
		if line == marker || strings.HasPrefix(line, marker+" ") || strings.HasPrefix(line, marker+"\t") {
			return true
		}
	}
	return false
}

// moveEmptyNodeLineComments moves the comment at the end of the line of a
// value that is only an anchor or tag, such as `a: &x # note`, back to that
// value. go-yaml gives it to the node after it, or to the map or sequence
// holding the value if nothing comes after it.
func moveEmptyNodeLineComments(root *yaml.Node, src []string) {
	nodes := make([]*yaml.Node, 0)
	walkNodes(root, func(n *yaml.Node) { nodes = append(nodes, n) })
	for i, n := range nodes {
		if n.Kind != yaml.ScalarNode || n.Value != "" || n.Style&^yaml.TaggedStyle != 0 || n.LineComment != "" ||
			n.Line < 1 || n.Line > len(src) {
			continue
		}
		// go-yaml counts columns in characters.
		line := []rune(src[n.Line-1])
		if n.Column < 1 || n.Column > len(line) {
			continue
		}
		rest := string(line[n.Column-1:])
		if !strings.HasPrefix(rest, "&") && !strings.HasPrefix(rest, "!") {
			continue
		}
		_, comment, ok := strings.Cut(rest, " #")
		if !ok {
			continue
		}
		comment = "#" + comment
		var holder *yaml.Node
		// The node after it, if its own line doesn't end with the comment.
		for _, m := range nodes[i+1:] {
			if m.LineComment == "" {
				continue
			}
			if strings.TrimSpace(m.LineComment) == strings.TrimSpace(comment) && m.Line != n.Line &&
				(m.Line < 1 || m.Line > len(src) || !strings.HasSuffix(strings.TrimSpace(src[m.Line-1]), strings.TrimSpace(comment))) {
				holder = m
			}
			break
		}
		// Otherwise a map or sequence holding it, if the comment isn't on the
		// line that map or sequence starts on, other than the value's line.
		if holder == nil {
			for j := i - 1; j >= 0; j-- {
				m := nodes[j]
				if (m.Kind == yaml.MappingNode || m.Kind == yaml.SequenceNode) &&
					strings.TrimSpace(m.LineComment) == strings.TrimSpace(comment) &&
					(m.Line == n.Line || m.Line < 1 || m.Line > len(src) ||
						!strings.HasSuffix(strings.TrimSpace(src[m.Line-1]), strings.TrimSpace(comment))) {
					holder = m
					break
				}
			}
		}
		if holder != nil {
			n.LineComment = holder.LineComment
			holder.LineComment = ""
		}
	}
}

// moveAnchorLineComments moves the comment at the end of the line of an anchor
// or tag that starts a block map or sequence on the lines after it. go-yaml
// gives the comment to the first scalar within the map or sequence, where it
// is lost if that has a comment of its own, so it is moved to the map or
// sequence itself, as the comment on the line it starts on. The nodes within
// n are handled first, so the comment goes to the innermost map or sequence
// starting on its line, such as a map in a sequence rather than the sequence.
func moveAnchorLineComments(n *yaml.Node, src []string) {
	for _, child := range n.Content {
		moveAnchorLineComments(child, src)
	}
	if (n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode) && n.Style&yaml.FlowStyle == 0 &&
		len(n.Content) > 0 && n.LineComment == "" && n.Line >= 1 && n.Line <= len(src) {
		first := n.Content[0]
		for (first.Kind == yaml.MappingNode || first.Kind == yaml.SequenceNode) && len(first.Content) > 0 {
			first = first.Content[0]
		}
		if first.Line > n.Line && first.LineComment != "" {
			comment, rest, _ := strings.Cut(first.LineComment, "\n")
			if strings.HasSuffix(strings.TrimSpace(src[n.Line-1]), strings.TrimSpace(comment)) {
				n.LineComment = comment
				first.LineComment = rest
			}
		}
	}
}

// mergeComments combines the comments of a mapping key and its value.
// go-yaml puts the comments around an entry on the key, except the line
// comment of a scalar, which it puts on the value.
func mergeComments(key, val model.Comments) model.Comments {
	res := model.Comments{
		Before: append(key.Before, val.Before...),
		Inline: val.Inline,
		After:  append(key.After, val.After...),
	}
	if res.Inline == "" {
		res.Inline = key.Inline
	}
	return res
}
