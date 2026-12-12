package execution

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/tomwright/dasel/v3/model"
	"github.com/tomwright/dasel/v3/selector/ast"
)

// prepareArgs evaluates the arguments of a function call.
// If selecting is true, it also returns the values each argument selected,
// along with the entries they were read from, recorded before the next
// argument is evaluated.
func prepareArgs(ctx context.Context, opts *Options, data *model.Value, argsE ast.Expressions, selecting bool) (model.Values, [][]model.Selection, error) {
	args := make(model.Values, 0)
	var selections [][]model.Selection
	for i, arg := range argsE {
		var mark model.ReadMark
		if selecting {
			mark = model.MarkReads()
		}
		res, err := ExecuteAST(ctx, arg, data, opts)
		if err != nil {
			return nil, nil, fmt.Errorf("error evaluating argument %d: %w", i, err)
		}

		argVals, err := prepareSpreadValues(res)
		if err != nil {
			return nil, nil, fmt.Errorf("error handling spread values: %w", err)
		}

		if selecting {
			var selected []model.Selection
			for _, v := range argVals {
				s, err := model.SelectSince(mark, v)
				if err != nil {
					return nil, nil, fmt.Errorf("error selecting argument %d: %w", i, err)
				}
				selected = append(selected, s...)
			}
			selections = append(selections, selected)
		}

		args = append(args, argVals...)
	}
	return args, selections, nil
}

// selectingFuncs are functions whose arguments select values to change. A
// value held by more than one entry, e.g. after being assigned to another key,
// is changed in the entry it was selected from, which must be recorded before
// the next argument is evaluated, as that can read the same value from
// another entry.
var selectingFuncs = []string{
	"del",
}

type selectionsCtxKey struct{}

// withSelections returns a context holding the values selected by the arguments of a function call.
func withSelections(ctx context.Context, selections [][]model.Selection) context.Context {
	return context.WithValue(ctx, selectionsCtxKey{}, selections)
}

// selectionsFrom returns the values selected by the arguments of a function
// call, if the function is one of selectingFuncs.
func selectionsFrom(ctx context.Context) ([][]model.Selection, bool) {
	s, ok := ctx.Value(selectionsCtxKey{}).([][]model.Selection)
	return s, ok
}

func callFnExecutor(f FuncFn, argsE ast.Expressions, selecting bool) (expressionExecutor, error) {
	return func(ctx context.Context, options *Options, data *model.Value) (*model.Value, error) {
		ctx = WithExecutorID(ctx, "callFnExpr")
		args, selections, err := prepareArgs(ctx, options, data, argsE, selecting)
		if err != nil {
			return nil, fmt.Errorf("error preparing arguments: %w", err)
		}
		if selecting {
			ctx = withSelections(ctx, selections)
		}

		res, err := f(ctx, data, args)
		if err != nil {
			return nil, fmt.Errorf("error executing function: %w", err)
		}

		return res, nil
	}, nil
}

var unstableFuncs = []string{
	"ignore",
}

func callExprExecutor(options *Options, e ast.CallExpr) (expressionExecutor, error) {
	if !options.Unstable && (slices.Contains(unstableFuncs, e.Function)) {
		return nil, errors.New("unstable function are not enabled. to enable them use --unstable")
	}
	if f, ok := options.Funcs.Get(e.Function); ok {
		res, err := callFnExecutor(f, e.Args, slices.Contains(selectingFuncs, e.Function))
		if err != nil {
			return nil, fmt.Errorf("error executing function %q: %w", e.Function, err)
		}
		return res, nil
	}

	return nil, fmt.Errorf("unknown function: %q", e.Function)
}
