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

	res, err := j.readSection(f.Section(ini.DefaultSection), children)
	if err != nil {
		return nil, err
	}

	for _, s := range f.Sections() {
		if s.Name() == ini.DefaultSection {
			continue
		}
		sectionValue, err := j.readSection(s, children)
		if err != nil {
			return nil, err
		}
		if err := res.SetMapKey(s.Name(), sectionValue); err != nil {
			return nil, err
		}
	}

	return res, nil
}

func (j *iniReader) readSection(s *ini.Section, children map[string][]*ini.Section) (*model.Value, error) {
	res := model.NewMapValue()
	for _, k := range s.Keys() {
		keyName := k.Name()
		keyValue := k.Value()

		if err := res.SetMapKey(keyName, model.NewStringValue(keyValue)); err != nil {
			return nil, err
		}
	}
	for _, s := range children[s.Name()] {
		childSection, err := j.readSection(s, children)
		if err != nil {
			return nil, err
		}
		if err := res.SetMapKey(s.Name(), childSection); err != nil {
			return nil, err
		}
	}
	return res, nil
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
