package ini

import (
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
	idx := &iniIndex{
		sections: map[string][]*model.Value{},
		keys:     map[iniKey][]*model.Value{},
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
	}

	res.MarkAsDocument()
	readComments(data, res, idx)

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
	keys     map[iniKey][]*model.Value
}

func (j *iniReader) readSection(s *ini.Section, children map[string][]*ini.Section, idx *iniIndex) (*model.Value, error) {
	res := model.NewMapValue()
	idx.sections[s.Name()] = append(idx.sections[s.Name()], res)
	for _, k := range s.Keys() {
		keyName := k.Name()
		keyValue := k.Value()

		v := model.NewStringValue(keyValue)
		ik := iniKey{section: s.Name(), key: keyName}
		idx.keys[ik] = append(idx.keys[ik], v)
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
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")

	// attached records the first value of each name that comments were attached to.
	sections := map[string]*model.Value{}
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
			section = strings.TrimSpace(line[1:closeIdx])
			values := idx.sections[section]
			if len(values) == 0 {
				continue
			}
			v := values[0]
			if section == ini.DefaultSection {
				v = root
			}
			sections[section] = v
			comments.Header(v, lineNo)
			parsing.SetInlineComment(v, iniInlineComment(line[closeIdx+1:]))
		default:
			name, value, ok := splitKeyValue(line)
			if !ok {
				continue
			}
			end := i
			// Skip the lines of values that continue onto more lines.
			switch {
			case strings.HasPrefix(value, `"""`) && !strings.Contains(value[3:], `"""`):
				for end+1 < len(lines) && !strings.Contains(lines[end+1], `"""`) {
					end++
				}
				if end+1 < len(lines) {
					end++
				}
			default:
				for strings.HasSuffix(strings.TrimSpace(lines[end]), `\`) && end+1 < len(lines) {
					end++
				}
			}
			ik := iniKey{section: section, key: name}
			values := idx.keys[ik]
			if len(values) > 0 {
				keys[ik] = values[0]
				comments.Value(values[0], lineNo, end+1)
				parsing.SetInlineComment(values[0], iniInlineComment(valueRemainder(value)))
			}
			i = end
		}
	}
	comments.End(root)

	// Copy comments to the other values read from the same section or key.
	for name, values := range idx.sections {
		if src, ok := sections[name]; ok {
			for _, v := range values {
				if v != src {
					v.SetComments(src.Comments())
				}
			}
		}
	}
	for ik, values := range idx.keys {
		if src, ok := keys[ik]; ok {
			for _, v := range values[1:] {
				v.SetComments(src.Comments())
			}
		}
	}
}

// splitKeyValue splits a key line at its first = or : delimiter.
func splitKeyValue(line string) (string, string, bool) {
	if len(line) > 0 && (line[0] == '`' || line[0] == '"') {
		quote := line[:1]
		if strings.HasPrefix(line, `"""`) {
			quote = `"""`
		}
		end := strings.Index(line[len(quote):], quote)
		if end < 0 {
			return "", "", false
		}
		name := line[len(quote) : len(quote)+end]
		rest := strings.TrimSpace(line[len(quote)+end+len(quote):])
		if rest == "" || (rest[0] != '=' && rest[0] != ':') {
			return "", "", false
		}
		return name, strings.TrimSpace(rest[1:]), true
	}
	i := strings.IndexAny(line, "=:")
	if i < 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:]), true
}

// valueRemainder returns the part of a value after any quotes around it,
// which is where an inline comment can be.
func valueRemainder(value string) string {
	for _, quote := range []string{`"""`, "`", `"`, "'"} {
		if !strings.HasPrefix(value, quote) {
			continue
		}
		end := strings.Index(value[len(quote):], quote)
		if end < 0 {
			return ""
		}
		return value[len(quote)+end+len(quote):]
	}
	return value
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
