package internal

import (
	"fmt"
	"io"
	"math"
	"strings"
	"unicode"
)

// GenerateOptions controls the output format.
type GenerateOptions struct {
	Indent  string
	Compact bool
	Version Version // Output version. Defaults to Version2.
}

// DefaultGenerateOptions returns sensible defaults.
func DefaultGenerateOptions() GenerateOptions {
	return GenerateOptions{
		Indent:  "    ",
		Version: Version2,
	}
}

// Generate writes a Document to the given writer as KDL.
func Generate(w io.Writer, doc *Document, opts GenerateOptions) error {
	if opts.Version == VersionUnknown {
		opts.Version = Version2
	}
	g := &generator{w: w, opts: opts}
	return g.writeDocument(doc, 0)
}

// GenerateString returns a KDL string for the document.
func GenerateString(doc *Document, opts GenerateOptions) (string, error) {
	var sb strings.Builder
	if err := Generate(&sb, doc, opts); err != nil {
		return "", err
	}
	return sb.String(), nil
}

type generator struct {
	w    io.Writer
	opts GenerateOptions
	// pendingBlank is true when a blank line must come before the next node,
	// e.g. after comments that come after a node.
	pendingBlank bool
}

func (g *generator) writeDocument(doc *Document, depth int) error {
	if !g.opts.Compact && len(doc.CommentsBefore) > 0 {
		if err := g.writeComments(doc.CommentsBefore, depth); err != nil {
			return err
		}
		g.pendingBlank = true
	}
	for i, node := range doc.Nodes {
		if !g.opts.Compact {
			if g.pendingBlank {
				if err := g.writeNewline(); err != nil {
					return err
				}
				g.pendingBlank = false
			}
			if err := g.writeComments(node.CommentsBefore, depth); err != nil {
				return err
			}
		}
		if err := g.writeNode(node, depth); err != nil {
			return err
		}
		if !g.opts.Compact && len(node.Children) == 0 && node.CommentInline != "" {
			if _, err := fmt.Fprint(g.w, " "+commentLine(node.CommentInline)); err != nil {
				return err
			}
		}
		if !g.opts.Compact {
			if err := g.writeNewline(); err != nil {
				return err
			}
		} else if i < len(doc.Nodes)-1 {
			// Compact output has no line breaks, so nodes are ended by a semicolon.
			if _, err := fmt.Fprint(g.w, ";"); err != nil {
				return err
			}
		}
		if !g.opts.Compact && len(node.CommentsAfter) > 0 {
			if err := g.writeComments(node.CommentsAfter, depth); err != nil {
				return err
			}
			g.pendingBlank = true
		}
	}
	if !g.opts.Compact && len(doc.CommentsAfter) > 0 {
		if len(doc.Nodes) > 0 {
			if err := g.writeNewline(); err != nil {
				return err
			}
		}
		if err := g.writeComments(doc.CommentsAfter, depth); err != nil {
			return err
		}
	}
	// A blank line is not needed before the end of a children block.
	g.pendingBlank = false
	return nil
}

// writeComments writes full-line comments.
func (g *generator) writeComments(lines []string, depth int) error {
	for _, l := range splitCommentLines(lines) {
		if err := g.writeIndent(depth); err != nil {
			return err
		}
		if _, err := fmt.Fprint(g.w, commentLine(l)+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// lineBreaks replaces the line breaks in an inline comment with spaces.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// splitCommentLines splits any comment line holding a line break into separate lines.
func splitCommentLines(lines []string) []string {
	res := make([]string, 0, len(lines))
	for _, l := range lines {
		res = append(res, strings.Split(strings.ReplaceAll(strings.ReplaceAll(l, "\r\n", "\n"), "\r", "\n"), "\n")...)
	}
	return res
}

func commentLine(text string) string {
	text = lineBreaks.Replace(text)
	if text == "" {
		return "//"
	}
	if text[0] == '/' && !strings.HasPrefix(text, "/*") {
		return "//" + text
	}
	return "// " + text
}

func (g *generator) writeNode(node *Node, depth int) error {
	if !g.opts.Compact {
		if err := g.writeIndent(depth); err != nil {
			return err
		}
	}

	// Type annotation
	if node.Type != "" {
		if _, err := fmt.Fprintf(g.w, "(%s)", g.quoteIdentifier(node.Type)); err != nil {
			return err
		}
	}

	// Node name
	if _, err := fmt.Fprint(g.w, g.quoteIdentifier(node.Name)); err != nil {
		return err
	}

	// Arguments
	for _, arg := range node.Arguments {
		if _, err := fmt.Fprint(g.w, " "); err != nil {
			return err
		}
		if err := g.writeValue(arg); err != nil {
			return err
		}
	}

	// Properties
	for _, prop := range node.Properties {
		if _, err := fmt.Fprint(g.w, " "); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(g.w, "%s=", g.quoteIdentifier(prop.Key)); err != nil {
			return err
		}
		if err := g.writeValue(prop.Value); err != nil {
			return err
		}
	}

	// Children
	if len(node.Children) > 0 {
		if g.opts.Compact {
			if _, err := fmt.Fprint(g.w, "{"); err != nil {
				return err
			}
			for _, child := range node.Children {
				if err := g.writeNode(child, depth+1); err != nil {
					return err
				}
				if _, err := fmt.Fprint(g.w, ";"); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprint(g.w, "}"); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprint(g.w, " {"); err != nil {
				return err
			}
			if node.CommentInline != "" {
				if _, err := fmt.Fprint(g.w, " "+commentLine(node.CommentInline)); err != nil {
					return err
				}
			}
			if err := g.writeNewline(); err != nil {
				return err
			}
			if err := g.writeDocument(&Document{Nodes: node.Children}, depth+1); err != nil {
				return err
			}
			if err := g.writeIndent(depth); err != nil {
				return err
			}
			if _, err := fmt.Fprint(g.w, "}"); err != nil {
				return err
			}
		}
	}

	return nil
}

func (g *generator) writeValue(v *Value) error {
	if v.Type != "" {
		if _, err := fmt.Fprintf(g.w, "(%s)", g.quoteIdentifier(v.Type)); err != nil {
			return err
		}
	}

	switch val := v.Value.(type) {
	case string:
		if _, err := fmt.Fprint(g.w, quoteString(val)); err != nil {
			return err
		}
	case int64:
		if _, err := fmt.Fprintf(g.w, "%d", val); err != nil {
			return err
		}
	case float64:
		if math.IsInf(val, 1) {
			if _, err := fmt.Fprint(g.w, g.keyword("inf")); err != nil {
				return err
			}
		} else if math.IsInf(val, -1) {
			if _, err := fmt.Fprint(g.w, g.keyword("-inf")); err != nil {
				return err
			}
		} else if math.IsNaN(val) {
			if _, err := fmt.Fprint(g.w, g.keyword("nan")); err != nil {
				return err
			}
		} else {
			s := fmt.Sprintf("%g", val)
			// Ensure there's a decimal point so it's clearly a float
			if !strings.Contains(s, ".") && !strings.Contains(s, "e") && !strings.Contains(s, "E") {
				s += ".0"
			}
			if _, err := fmt.Fprint(g.w, s); err != nil {
				return err
			}
		}
	case bool:
		if val {
			if _, err := fmt.Fprint(g.w, g.keyword("true")); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprint(g.w, g.keyword("false")); err != nil {
				return err
			}
		}
	case nil:
		if _, err := fmt.Fprint(g.w, g.keyword("null")); err != nil {
			return err
		}
	default:
		return fmt.Errorf("kdl: unsupported value type %T", val)
	}
	return nil
}

// keyword returns the version-appropriate keyword form.
// In v2: #true, #false, #null, #inf, #-inf, #nan
// In v1: true, false, null (inf/-inf/nan not spec keywords in v1)
func (g *generator) keyword(name string) string {
	if g.opts.Version == Version1 {
		return name
	}
	return "#" + name
}

func (g *generator) writeIndent(depth int) error {
	if g.opts.Indent == "" {
		return nil
	}
	_, err := fmt.Fprint(g.w, strings.Repeat(g.opts.Indent, depth))
	return err
}

func (g *generator) writeNewline() error {
	if g.opts.Compact {
		return nil
	}
	_, err := fmt.Fprint(g.w, "\n")
	return err
}

// quoteIdentifier returns a bare identifier if possible, otherwise quotes it.
func (g *generator) quoteIdentifier(s string) string {
	if canBeBareIdent(s, g.opts.Version) {
		return s
	}
	return quoteString(s)
}

// canBeBareIdent returns true if s is a valid bare identifier in the given
// version of KDL, which is read back as the same identifier.
func canBeBareIdent(s string, version Version) bool {
	if s == "" {
		return false
	}
	runes := []rune(s)
	for _, r := range runes {
		if !isIdentChar(r) {
			return false
		}
		// Version 2 doesn't allow # in identifiers, nor some characters
		// that change the direction of text.
		if version != Version1 && (r == '#' || isDisallowedCodePoint(r)) {
			return false
		}
	}
	// A # at the start starts a keyword or raw string in either version, as
	// does r# in version 1.
	if runes[0] == '#' || strings.HasPrefix(s, "r#") {
		return false
	}
	// A digit, or a sign followed by one, starts a number. In version 2 so
	// does a dot followed by a digit, after an optional sign.
	rest := runes
	if rest[0] == '+' || rest[0] == '-' {
		rest = rest[1:]
	}
	if len(rest) > 0 && isDigit(rest[0]) {
		return false
	}
	if version != Version1 && len(rest) > 1 && rest[0] == '.' && isDigit(rest[1]) {
		return false
	}
	// Keywords are read as values rather than identifiers.
	switch s {
	case "true", "false", "null", "inf", "-inf", "nan":
		return false
	}
	return true
}

// isDisallowedCodePoint returns true for the characters version 2 of KDL
// doesn't allow in a document outside an escape, that isIdentChar allows.
func isDisallowedCodePoint(r rune) bool {
	return (r >= 0x200E && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0xFEFF
}

// quoteString returns a properly escaped KDL quoted string. Control
// characters, the characters version 2 doesn't allow in a document and the
// line and paragraph separators, which version 2 reads as new lines, are
// written as unicode escapes, which both versions read.
func quoteString(s string) string {
	var sb strings.Builder
	sb.WriteRune('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		default:
			if unicode.IsControl(r) || isDisallowedCodePoint(r) || r == 0x2028 || r == 0x2029 {
				fmt.Fprintf(&sb, `\u{%x}`, r)
				continue
			}
			sb.WriteRune(r)
		}
	}
	sb.WriteRune('"')
	return sb.String()
}
