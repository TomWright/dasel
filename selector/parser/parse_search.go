package parser

import (
	"github.com/tomwright/dasel/v3/selector/ast"
	"github.com/tomwright/dasel/v3/selector/lexer"
)

func parseSearch(p *Parser) (ast.Expr, error) {
	if err := p.expect(lexer.Search); err != nil {
		return nil, err
	}
	p.advance()

	expr, err := p.parseExpressionsFromTo(
		lexer.OpenParen,
		lexer.CloseParen,
		[]lexer.TokenKind{},
		true,
		bpDefault,
	)
	if err != nil {
		return nil, err
	}

	searchExpr := ast.SearchExpr{
		Expr: expr,
	}

	res, err := parseFollowingSymbol(p, searchExpr)
	if err != nil {
		return nil, err
	}

	return res, nil
}
