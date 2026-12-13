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
// If track is true, they are evaluated against tracked values, so that each
// value read from the data records the entry it was read from.
func prepareArgs(ctx context.Context, opts *Options, data *model.Value, argsE ast.Expressions, track bool) (model.Values, error) {
	if track {
		defer trackReads(ctx, opts)()
		data = data.Tracked()
	}
	args := make(model.Values, 0)
	for i, arg := range argsE {
		res, err := ExecuteAST(ctx, arg, data, opts)
		if err != nil {
			return nil, fmt.Errorf("error evaluating argument %d: %w", i, err)
		}

		argVals, err := prepareSpreadValues(res)
		if err != nil {
			return nil, fmt.Errorf("error handling spread values: %w", err)
		}

		args = append(args, argVals...)
	}
	return args, nil
}

// trackingFuncs are functions whose arguments select values to change. They
// are evaluated against tracked values, so that a value held by more than one
// entry, e.g. after being assigned to another key, is changed in the entry it
// was selected from. See model.Value.Tracked.
var trackingFuncs = []string{
	"del",
}

// trackReads makes $root tracked while the arguments of a function in
// trackingFuncs are evaluated, and returns a function that undoes it.
// If $root holds several documents, such as a multi-document YAML file, the
// function is called once for each, and $root is the document it is called on.
func trackReads(ctx context.Context, opts *Options) func() {
	this, hadThis := opts.Vars["this"]
	root, hadRoot := opts.Vars["root"]
	if hadRoot {
		trackedRoot := root
		if doc, ok := branchItem(ctx, root); ok && root.IsBranch() {
			trackedRoot = doc
		}
		opts.Vars["root"] = trackedRoot.Tracked()
	}
	return func() {
		restoreVar(opts, "this", this, hadThis)
		restoreVar(opts, "root", root, hadRoot)
	}
}

// restoreVar sets a variable back to the value it had, or removes it if it had none.
func restoreVar(opts *Options, name string, val *model.Value, had bool) {
	if had {
		opts.Vars[name] = val
		return
	}
	delete(opts.Vars, name)
}

func callFnExecutor(f FuncFn, argsE ast.Expressions, track bool) (expressionExecutor, error) {
	return func(ctx context.Context, options *Options, data *model.Value) (*model.Value, error) {
		ctx = WithExecutorID(ctx, "callFnExpr")
		args, err := prepareArgs(ctx, options, data, argsE, track)
		if err != nil {
			return nil, fmt.Errorf("error preparing arguments: %w", err)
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
		res, err := callFnExecutor(f, e.Args, slices.Contains(trackingFuncs, e.Function))
		if err != nil {
			return nil, fmt.Errorf("error executing function %q: %w", e.Function, err)
		}
		return res, nil
	}

	return nil, fmt.Errorf("unknown function: %q", e.Function)
}
