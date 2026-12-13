package ini

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/parsing"
	"gopkg.in/ini.v1"
)

var _ parsing.Reader = (*iniReader)(nil)

func init() {
	parsing.RegisterReader(INI, newINIReader)
	parsing.RegisterWriter(INI, newINIWriter)
}

func newINIReader(options parsing.ReaderOptions) (parsing.Reader, error) {
	return &iniReader{}, nil
}

type iniReader struct{}

// childSectionDelimiter separates the parts of a child section name, e.g. [parent.child].
// This is the go-ini default, which applies because Read uses default load options.
const childSectionDelimiter = "."

// Read reads a value from a byte slice.
func (j *iniReader) Read(data []byte) (*model.Value, error) {
	f, err := ini.LoadSources(ini.LoadOptions{}, data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ini: %w", err)
	}

	children := childSections(f.Sections())
	// The values are indexed to attach comments to them, which a document
	// without any comment markers can't hold.
	var idx *iniIndex
	if bytes.ContainsAny(data, "#;") {
		idx = &iniIndex{
			sections: map[string][]*model.Value{},
			top:      map[string]*model.Value{},
			keys:     map[iniKey][]*model.Value{},
		}
	}

	res, err := j.readSection(f.Section(ini.DefaultSection), children, idx)
	if err != nil {
		return nil, err
	}

	for _, s := range f.Sections() {
		if s.Name() == ini.DefaultSection {
			continue
		}
		sectionValue, err := j.readSection(s, children, idx)
		if err != nil {
			return nil, err
		}
		if err := res.SetMapKey(s.Name(), sectionValue); err != nil {
			return nil, err
		}
		if idx != nil {
			idx.top[s.Name()] = sectionValue
		}
	}

	res.MarkAsDocument()
	if idx != nil {
		readComments(data, res, idx)
	}

	return res, nil
}

// iniKey identifies a key within a section.
type iniKey struct {
	section string
	key     string
}

// iniIndex records the values read for each section and key, so comments can be attached to them.
// A child section is read more than once, so a name can have several values.
type iniIndex struct {
	sections map[string][]*model.Value
	// top holds the value of each section at the top of the document, which
	// keeps the comments of the section.
	top  map[string]*model.Value
	keys map[iniKey][]*model.Value
}

func (j *iniReader) readSection(s *ini.Section, children map[string][]*ini.Section, idx *iniIndex) (*model.Value, error) {
	res := model.NewMapValue()
	if idx != nil {
		idx.sections[s.Name()] = append(idx.sections[s.Name()], res)
	}
	for _, k := range s.Keys() {
		keyName := k.Name()
		keyValue := k.Value()

		v := model.NewStringValue(keyValue)
		if idx != nil {
			ik := iniKey{section: s.Name(), key: keyName}
			idx.keys[ik] = append(idx.keys[ik], v)
		}
		if err := res.SetMapKey(keyName, v); err != nil {
			return nil, err
		}
	}
	for _, s := range children[s.Name()] {
		childSection, err := j.readSection(s, children, idx)
		if err != nil {
			return nil, err
		}
		if err := res.SetMapKey(s.Name(), childSection); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// readComments finds the comments in an INI document and attaches them to the
// values read from it. go-ini merges inline comments into the comments before
// a key and drops comments at the end of a section, so the document is scanned
// here instead, following the same rules as go-ini's parser.
func readComments(data []byte, root *model.Value, idx *iniIndex) {
	comments := parsing.NewCommentCollector(root)
	section := ini.DefaultSection
	text := strings.TrimPrefix(string(data), "\ufeff")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	// keys records the first value of each key that comments were attached to.
	keys := map[iniKey]*model.Value{}

	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "":
			continue
		case line[0] == '#' || line[0] == ';':
			comments.Comment(parsing.StripCommentMarker(line, line[:1]), lineNo)
		case line[0] == '[':
			closeIdx := strings.LastIndexByte(line, ']')
			if closeIdx < 0 {
				continue
			}
			// go-ini keeps any spaces around the name.
			section = line[1:closeIdx]
			values := idx.sections[section]
			if len(values) == 0 {
				continue
			}
			v := idx.top[section]
			if section == ini.DefaultSection {
				v = root
			}
			if v == nil {
				v = values[0]
			}
			comments.Header(v, lineNo)
			parsing.SetInlineComment(v, iniInlineComment(line[closeIdx+1:]))
		default:
			name, value, ok := splitKeyValue(line)
			if !ok {
				continue
			}
			end, comment := valueEnd(lines, i, value)
			ik := iniKey{section: section, key: name}
			values := idx.keys[ik]
			if len(values) > 0 {
				keys[ik] = values[0]
				comments.Value(values[0], lineNo, end+1)
				parsing.SetInlineComment(values[0], comment)
			}
			i = end
		}
	}
	comments.End(root)

	// Copy comments to the other values read from the same key. The comments
	// of a section are kept only by the section itself, not by its copy
	// within its parent section, as the copy is written as a section of its
	// own, and the comments would be read back twice.
	for ik, values := range idx.keys {
		if src, ok := keys[ik]; ok {
			for _, v := range values[1:] {
				v.SetComments(src.Comments())
			}
		}
	}
}

// splitKeyValue splits a key line at the first = or : delimiter after the
// key name, which can be quoted, as go-ini does.
func splitKeyValue(line string) (string, string, bool) {
	quote := ""
	switch {
	case len(line) > 6 && strings.HasPrefix(line, `"""`):
		quote = `"""`
	case line[0] == '"' || line[0] == '`':
		quote = line[:1]
	}
	name := ""
	start := 0
	if quote != "" {
		end := strings.Index(line[len(quote):], quote)
		if end < 0 {
			return "", "", false
		}
		name = strings.TrimSpace(line[len(quote) : len(quote)+end])
		start = len(quote) + end + len(quote)
	}
	i := strings.IndexAny(line[start:], "=:")
	if i < 0 || (quote == "" && i == 0) {
		return "", "", false
	}
	if quote == "" {
		name = strings.TrimSpace(line[:i])
	}
	return name, strings.TrimSpace(line[start+i+1:]), true
}

// valueEnd returns the index of the last line of the value that starts on
// lines[i], whose text after the delimiter is value, along with the inline
// comment after it. It follows go-ini's parser:
//   - A value in backticks or triple quotes ends at the last closing quote on
//     its line, or on the first line after it that has one, unless the rest of
//     that line ends in a backslash.
//   - Any other value ending in a backslash continues on the next line, and
//     has no comment.
//   - Otherwise the comment starts at the first # or ; that is not within
//     quotes at the start of the value.
func valueEnd(lines []string, i int, value string) (int, string) {
	quote := ""
	switch {
	case strings.HasPrefix(value, `"""`):
		quote = `"""`
	case strings.HasPrefix(value, "`"):
		quote = "`"
	}
	if quote != "" {
		if pos := strings.LastIndex(value[len(quote):], quote); pos >= 0 {
			return i, iniInlineComment(value[len(quote)+pos+len(quote):])
		}
		for end := i + 1; end < len(lines); end++ {
			pos := strings.LastIndex(lines[end], quote)
			if pos < 0 {
				continue
			}
			rest := lines[end][pos+len(quote):]
			if strings.HasSuffix(strings.TrimSpace(rest), `\`) {
				continue
			}
			return end, iniInlineComment(rest)
		}
		return len(lines) - 1, ""
	}
	if strings.HasSuffix(value, `\`) {
		end := i
		for end+1 < len(lines) {
			end++
			next := strings.TrimSpace(lines[end])
			if next == "" || !strings.HasSuffix(next, `\`) {
				break
			}
		}
		return end, ""
	}
	return i, iniInlineComment(value[inlineCommentStart(value):])
}

// inlineCommentStart returns where the comment in a value can start: after the
// closing quote if the value starts with a quote, as go-ini skips any # or ;
// within it. Backslashes escape characters within double quotes.
func inlineCommentStart(value string) int {
	if value == "" || (value[0] != '"' && value[0] != '\'') {
		return 0
	}
	quote := value[0]
	escaped := false
	for i := 1; i < len(value); i++ {
		switch {
		case escaped:
			escaped = false
		case quote == '"' && value[i] == '\\':
			escaped = true
		case value[i] == quote:
			return i + 1
		}
	}
	return len(value)
}

// iniInlineComment returns the comment in the rest of a line, from the first # or ;.
func iniInlineComment(rest string) string {
	i := strings.IndexAny(rest, "#;")
	if i < 0 {
		return ""
	}
	return parsing.StripCommentMarker(rest[i:], rest[i:i+1])
}

// childSections maps each section name to the sections nested directly beneath it.
//
// ini.Section.ChildSections can't be used for this. It returns every descendant
// rather than just direct children, so recursing over it reads a section once for
// every ancestor and the work doubles with each level of nesting. It also scans
// every section name on each call.
//
// Instead, each section is attached once, to its nearest ancestor that exists,
// e.g. [a.b.c] goes under [a.b], or under [a] if there is no [a.b]. Children
// keep the order they appear in the file. This works from a tree of name
// segments, so it's linear in the total length of the section names.
func childSections(sections []*ini.Section) map[string][]*ini.Section {
	type node struct {
		children map[string]*node
		section  *ini.Section
	}
	root := &node{}

	for _, s := range sections {
		n := root
		for _, segment := range strings.Split(s.Name(), childSectionDelimiter) {
			if n.children == nil {
				n.children = make(map[string]*node)
			}
			child, ok := n.children[segment]
			if !ok {
				child = &node{}
				n.children[segment] = child
			}
			n = child
		}
		n.section = s
	}

	res := make(map[string][]*ini.Section)
	for _, s := range sections {
		segments := strings.Split(s.Name(), childSectionDelimiter)
		var parent *ini.Section
		n := root
		for _, segment := range segments[:len(segments)-1] {
			n = n.children[segment]
			if n.section != nil {
				parent = n.section
			}
		}
		if parent != nil {
			res[parent.Name()] = append(res[parent.Name()], s)
		}
	}

	return res
}
