package hcl

import (
	"errors"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// maxHCLDepth is the maximum nesting depth - prevents stack overflow from deeply nested documents.
const maxHCLDepth = 10_000

// ErrHCLMaxDepthExceeded is returned when HCL nesting depth exceeds maxHCLDepth.
var ErrHCLMaxDepthExceeded = errors.New("hcl nesting depth exceeded")

// checkDepth returns ErrHCLMaxDepthExceeded if data nests more deeply than maxHCLDepth.
//
// hclsyntax.ParseConfig is a recursive descent parser with no depth limit of its
// own, so deeply nested input overflows the goroutine stack inside it. That is a
// fatal error that recover() cannot intercept, so the limit has to be enforced
// before parsing. The lexer is not recursive, so this works from its tokens.
//
// The depth tracked here is an upper bound on how deeply the parser recurses:
//   - Brackets, quotes, heredocs and template sequences (${ and %{) open a level
//     that their closing token ends.
//   - Unary operators (! and -) and conditionals (?) recurse without a closing
//     token, so they count until the expression ends: at a comma, a closing
//     token, or a newline where newlines separate items (a body or an object).
//   - Template if and for directives open a level that endif and endfor end.
func checkDepth(data []byte) error {
	tokens, _ := hclsyntax.LexConfig(data, "input", hcl.InitialPos)

	type level struct {
		// open is the token that opened this level, TokenNil at the top level.
		open hclsyntax.TokenType
		// pending is the number of unary and conditional levels in the current expression.
		pending int
		// directives is the number of unclosed template if/for directives.
		directives int
	}

	var (
		cur   = level{open: hclsyntax.TokenNil}
		stack []level
		depth int
	)

	for i, tok := range tokens {
		switch tok.Type {
		case hclsyntax.TokenOBrace, hclsyntax.TokenOBrack, hclsyntax.TokenOParen,
			hclsyntax.TokenOQuote, hclsyntax.TokenOHeredoc,
			hclsyntax.TokenTemplateInterp, hclsyntax.TokenTemplateControl:
			stack = append(stack, cur)
			cur = level{open: tok.Type}
			depth++

		case hclsyntax.TokenCBrace, hclsyntax.TokenCBrack, hclsyntax.TokenCParen,
			hclsyntax.TokenCQuote, hclsyntax.TokenCHeredoc,
			hclsyntax.TokenTemplateSeqEnd:
			if len(stack) == 0 {
				// Unbalanced input. Nothing to close, and the parser will reject it.
				continue
			}
			// Directives left open at this level stay counted. That only happens
			// with invalid input, and over-counting is the safe direction.
			depth -= cur.pending + 1
			cur = stack[len(stack)-1]
			stack = stack[:len(stack)-1]

		case hclsyntax.TokenBang, hclsyntax.TokenMinus, hclsyntax.TokenQuestion:
			cur.pending++
			depth++

		case hclsyntax.TokenComma:
			depth -= cur.pending
			cur.pending = 0

		case hclsyntax.TokenNewline:
			if cur.open == hclsyntax.TokenNil || cur.open == hclsyntax.TokenOBrace {
				depth -= cur.pending
				cur.pending = 0
			}

		case hclsyntax.TokenIdent:
			if !isTemplateDirective(tokens, i) {
				continue
			}
			// The directive belongs to the template containing the %{ }, which
			// is the level below the one the %{ opened. Scoping it there means
			// an endif in one template can't cancel an if from another.
			template := &stack[len(stack)-1]
			switch string(tok.Bytes) {
			case "if", "for":
				template.directives++
				depth++
			case "endif", "endfor":
				if template.directives > 0 {
					template.directives--
					depth--
				}
			}
		}

		if depth > maxHCLDepth {
			return ErrHCLMaxDepthExceeded
		}
	}

	return nil
}

// isTemplateDirective reports whether the identifier at tokens[i] is the keyword
// of a template directive, e.g. the "if" in %{ if x }.
func isTemplateDirective(tokens hclsyntax.Tokens, i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch tokens[j].Type {
		case hclsyntax.TokenTemplateControl:
			return true
		case hclsyntax.TokenBitwiseNot:
			// Strip marker, e.g. %{~ if x }.
			continue
		default:
			return false
		}
	}
	return false
}
