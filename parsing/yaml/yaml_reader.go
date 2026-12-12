package yaml

import (
	"bytes"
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
	d := yaml.NewDecoder(bytes.NewReader(data))
	res := make([]*yamlValue, 0)
	docs := make([]*yaml.Node, 0)
	for {
		expansionBudget := j.maxExpansionBudget
		unmarshalled := &yamlValue{
			expansionDepth:    0,
			maxExpansionDepth: j.maxExpansionDepth,
			expansionBudget:   &expansionBudget,
		}
		var doc yaml.Node
		if err := d.Decode(&doc); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		root := &doc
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
			moveAnchorLineComments(root, src)
			if err := unmarshalled.UnmarshalYAML(root); err != nil {
				return nil, err
			}
		}
		docs = append(docs, &doc)
		res = append(res, unmarshalled)
	}
	for i, yv := range res {
		yv.value.SetComments(documentComments(docs, i, yv.value, src))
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

// documentComments returns the comments around docs[i], whose value is v.
// go-yaml gives these to the document node and the node at its root. In a
// stream of several documents it gives the comments at the start of one
// document to the end of the one before, and loses comments around a
// document with no content, so there they are read from the source.
func documentComments(docs []*yaml.Node, i int, v *model.Value, src []string) model.Comments {
	doc := docs[i]
	c := v.Comments()
	if doc.Kind != yaml.DocumentNode {
		return c
	}
	// A document runs from its --- marker to the next document's.
	start, end := 1, len(src)
	if i > 0 {
		start = doc.Line
	}
	if i+1 < len(docs) {
		end = docs[i+1].Line - 1
	}
	if isEmptyDocument(doc) {
		return model.Comments{Before: sourceComments(src, start, end)}
	}
	head, foot := commentLines(doc.HeadComment), commentLines(doc.FootComment)
	if len(docs) > 1 {
		head, foot = documentSourceComments(doc, src, start, end)
	}
	root := doc.Content[0]
	c.Before = slices.Concat(head, c.Before, commentLines(root.HeadComment))
	if c.Inline == "" {
		c.Inline = commentLine(root.LineComment)
	}
	c.After = slices.Concat(commentLines(root.FootComment), c.After, foot)
	return c
}

// documentSourceComments returns the comments at the start and at the end of
// a document, on lines start to end of the source, that go-yaml did not give
// to any node within it. Only comments at the start of their line are
// returned, as indented ones belong to a node within the document, or could be
// part of a block scalar.
func documentSourceComments(doc *yaml.Node, src []string, start, end int) ([]string, []string) {
	root := doc.Content[0]
	attached := map[string]int{}
	countComments(root, attached)
	lines := src[min(max(start, 1), len(src))-1 : min(end, len(src))]

	isMarker := func(line string) bool {
		for _, marker := range []string{"---", "..."} {
			if line == marker || strings.HasPrefix(line, marker+" ") || strings.HasPrefix(line, marker+"\t") {
				rest := strings.TrimSpace(line[len(marker):])
				return rest == "" || strings.HasPrefix(rest, "#")
			}
		}
		return false
	}
	leading := make([]string, 0)
	first := 0
	for ; first < len(lines); first++ {
		line := strings.TrimSpace(lines[first])
		if line == "" || isMarker(line) || strings.HasPrefix(line, "%") {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			break
		}
		if lines[first][0] == '#' {
			leading = append(leading, commentLine(line))
		}
	}
	trailing := make([]string, 0)
	// The lines at the end of a block scalar at the root can start with #.
	if root.Kind != yaml.ScalarNode || root.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
		for l := len(lines) - 1; l >= first; l-- {
			line := strings.TrimSpace(lines[l])
			if line == "" || isMarker(line) {
				continue
			}
			if !strings.HasPrefix(line, "#") {
				break
			}
			if lines[l][0] == '#' {
				trailing = append(trailing, commentLine(line))
			}
		}
		slices.Reverse(trailing)
	}
	unattached := func(lines []string) []string {
		res := make([]string, 0, len(lines))
		for _, l := range lines {
			if attached[l] > 0 {
				attached[l]--
				continue
			}
			res = append(res, l)
		}
		return res
	}
	return unattached(leading), unattached(trailing)
}

// countComments counts the comment lines go-yaml gave to n and the nodes within it.
func countComments(n *yaml.Node, counts map[string]int) {
	for _, comment := range []string{n.HeadComment, n.LineComment, n.FootComment} {
		for _, l := range commentLines(comment) {
			counts[l]++
		}
	}
	for _, child := range n.Content {
		countComments(child, counts)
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
