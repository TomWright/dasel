package parser

import (
	"errors"
	"fmt"

	"github.com/tomwright/dasel/v3/selector/lexer"
)

// ErrMaxDepthExceeded is returned when selector nesting depth exceeds maxExpressionDepth.
var ErrMaxDepthExceeded = errors.New("selector nesting depth exceeded")

type PositionalError struct {
	Position int
	Err      error
}

func (e *PositionalError) Error() string {
	return fmt.Sprintf("%v. Position %d.", e.Err, e.Position)
}

type UnexpectedTokenError struct {
	Token lexer.Token
}

func (e *UnexpectedTokenError) Error() string {
	return fmt.Sprintf("failed to parse: unexpected token %v %q at position %d.", e.Token.Kind, e.Token.Value, e.Token.Pos)
}
