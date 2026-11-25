package interp

import (
	"fmt"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// DefaultFuel is the default evaluation step budget. It is a knob, not a
// language constant: `belay run --fuel N` overrides it.
const DefaultFuel = 100_000

// DefaultMaxDepth bounds function-call nesting. Fuel alone would bound it too,
// but a flag-raised fuel value should not be able to exhaust the host stack.
const DefaultMaxDepth = 256

// Options tunes one interpreter. Zero values select the defaults.
type Options struct {
	Fuel     int
	MaxDepth int
}

// Interp is a tree-walking evaluator for one loaded program and one gym.
type Interp struct {
	prog     *Program
	gym      *Gym
	fuel     int
	maxDepth int
	steps    int
	depth    int
}

// New builds an interpreter. The gym supplies capability values and the print
// sink; the interpreter supplies evaluation and the fuel counter.
func New(prog *Program, gym *Gym, opts Options) *Interp {
	if opts.Fuel <= 0 {
		opts.Fuel = DefaultFuel
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultMaxDepth
	}
	return &Interp{prog: prog, gym: gym, fuel: opts.Fuel, maxDepth: opts.MaxDepth}
}

// Steps reports how many evaluation steps the run consumed.
func (in *Interp) Steps() int { return in.steps }

// RunEntry selects the entry point and runs it with gym-bound capability
// parameters. A non-capability entry parameter is an error: the gym has no
// way to synthesize one, and inventing a value would be a lie.
func (in *Interp) RunEntry() (Value, *belayerr.Err) {
	fn, err := in.prog.Entry()
	if err != nil {
		return nil, err
	}
	args := make([]Value, len(fn.Params))
	for i, p := range fn.Params {
		if _, ok := capabilityHead(p.Type); !ok {
			return nil, belayerr.Runtime(fn.Line, fn.Col,
				"cannot run `"+fn.Name+"`: parameter `"+p.Name+"` has type `"+typeLabel(p.Type)+"`",
				"the gym can bind capability parameters only",
				"declare the entry point with capability parameters, or add a seedable parameter source")
		}
		args[i] = in.gym.CapabilityFor(p.Type, p.Name)
	}
	return in.invoke(fn, args, fn.Line, fn.Col)
}

// invoke calls fn with already-evaluated arguments. Every call gets a fresh
// environment: bodies are lexical, and M2 has no closures.
func (in *Interp) invoke(fn *Func, args []Value, line, col int) (Value, *belayerr.Err) {
	if err := in.tick(line, col); err != nil {
		return nil, err
	}
	if len(args) != len(fn.Params) {
		return nil, belayerr.Runtime(line, col,
			fmt.Sprintf("`%s` expects %d argument(s), got %d", fn.Name, len(fn.Params), len(args)),
			"check the declared signature; calls are positional")
	}
	if in.depth >= in.maxDepth {
		return nil, belayerr.Runtime(line, col, "call depth limit exceeded", []string{
			fmt.Sprintf("depth limit: %d", in.maxDepth),
			"recursion is bounded by a depth guard as well as --fuel",
		}...)
	}
	in.depth++
	defer func() { in.depth-- }()

	env := NewEnv(nil)
	for i, p := range fn.Params {
		env.Define(p.Name, args[i])
	}
	return in.evalBody(fn, env)
}

// evalBody walks the `let` bindings and then evaluates the implicit return.
// A body with no return expression yields Unit, matching the AST contract.
func (in *Interp) evalBody(fn *Func, env *Env) (Value, *belayerr.Err) {
	for _, st := range fn.Body.Stmts {
		if st.Kind != syntax.StmtLet {
			return nil, belayerr.Runtime(st.Line, st.Col,
				"operator and if statements are not interpreted until M7.2")
		}
		if err := in.tick(st.Line, st.Col); err != nil {
			return nil, err
		}
		v, err := in.eval(env, st.Value)
		if err != nil {
			return nil, err
		}
		// A `let` annotation is a checker concern; runtime values are the
		// value. Same-scope rebinding shadows, as in the checker's scope.
		env.Define(st.Name, v)
	}
	if fn.Body.HasResult {
		return in.eval(env, fn.Body.Result)
	}
	return UnitValue{}, nil
}

// eval evaluates one body expression. Every node costs one fuel step, so a
// pathological program stops with E_FUEL instead of hanging the run.
func (in *Interp) eval(env *Env, e syntax.BodyExpr) (Value, *belayerr.Err) {
	line, col := exprPos(e)
	if err := in.tick(line, col); err != nil {
		return nil, err
	}
	switch x := e.(type) {
	case *syntax.HoleExpr:
		return nil, belayerr.RuntimeHole(x.Line, x.Col, "")
	case *syntax.LitBodyExpr:
		return literal(x)
	case *syntax.AtomExpr:
		return AtomValue(x.Name), nil
	case *syntax.ParenBodyExpr:
		return in.eval(env, x.Inner)
	case *syntax.SymExpr:
		return in.evalSym(env, x)
	case *syntax.FieldBodyExpr:
		recv, err := in.eval(env, x.Recv)
		if err != nil {
			return nil, err
		}
		return in.getField(recv, x.Name, x.Line, x.Col)
	case *syntax.CallBodyExpr:
		return in.evalCall(env, x)
	}
	return nil, belayerr.Runtime(line, col, "unsupported expression in a body")
}

// evalSym resolves a symbol. The lexer merges dotted names, so `row.name` is
// one SymExpr, not a FieldBodyExpr: resolve the first segment in the
// environment, then read the remaining segments as fields.
func (in *Interp) evalSym(env *Env, x *syntax.SymExpr) (Value, *belayerr.Err) {
	head, rest, tail := splitSymbol(x.Name)
	v, ok := env.Lookup(head)
	if !ok {
		return nil, in.unknownSymbol(x, head, env)
	}
	if !tail {
		return v, nil
	}
	for _, seg := range strings.Split(rest, ".") {
		next, err := in.getField(v, seg, x.Line, x.Col)
		if err != nil {
			return nil, err
		}
		v = next
	}
	return v, nil
}

// getField reads one field from a value and, on failure, names what is
// available. Capabilities do not have fields: they have methods, so the error
// teaches the call form.
func (in *Interp) getField(v Value, name string, line, col int) (Value, *belayerr.Err) {
	if f, ok := field(v, name); ok {
		return f, nil
	}
	if capv, ok := v.(CapValue); ok {
		methods := []string{}
		if capv.Cap != nil {
			methods = capv.Cap.Methods()
		}
		hints := make([]string, 0, len(methods)+2)
		for _, cand := range belayerr.DidYouMean(name, methods) {
			hints = append(hints, "did you mean `"+name+"` as a method: `."+cand+"(...)`?")
		}
		if len(methods) > 0 {
			hints = append(hints, "available methods: "+strings.Join(methods, ", "))
		}
		hints = append(hints, "capability methods are called: `receiver.method(args)`")
		return nil, belayerr.Runtime(line, col,
			"capability `"+capv.Cap.Name()+"` has methods, not fields", hints...)
	}
	hints := []string{}
	if names := FieldNames(v); len(names) > 0 {
		for _, cand := range belayerr.DidYouMean(name, names) {
			hints = append(hints, "did you mean `"+cand+"`?")
		}
		hints = append(hints, "fields available: "+strings.Join(names, ", "))
	} else {
		hints = append(hints, "a value of type "+TypeName(v)+" has no fields")
	}
	return nil, belayerr.Runtime(line, col,
		"value of type "+TypeName(v)+" has no field `"+name+"`", hints...)
}

// evalCall evaluates a call. Dotted names are capability method calls when the
// head resolves to a capability value; otherwise they are namespace calls,
// which the gym does not provide. A bare name is a same-file function or a
// declared foreign.
func (in *Interp) evalCall(env *Env, x *syntax.CallBodyExpr) (Value, *belayerr.Err) {
	switch callee := x.Callee.(type) {
	case *syntax.SymExpr:
		if decl, ok := in.prog.Foreigns[callee.Name]; ok {
			return in.callForeign(decl, env, x)
		}
		head, rest, tail := splitSymbol(callee.Name)
		if recv, ok := env.Lookup(head); ok {
			if !tail {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"`"+head+"` is a value and is not callable", []string{
						"capabilities are called as `cap.method(args)`",
						"same-file functions are called by name",
					}...)
			}
			return in.dispatch(recv, rest, env, x.Args, x.Line, x.Col)
		}
		if !tail {
			if fn, ok := in.prog.Fns[head]; ok {
				args, err := in.evalArgs(env, x.Args)
				if err != nil {
					return nil, err
				}
				return in.invoke(fn, args, x.Line, x.Col)
			}
			return nil, in.unknownCall(callee.Name, x.Line, x.Col, env)
		}
		if isTypeName(head) {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"type namespace `"+head+"` is not available in the gym", []string{
					"the gym dispatches capability methods and same-file functions only",
					"`" + head + "." + rest + "` needs the stdlib/foreign surface (M5)",
				}...)
		}
		return nil, in.unknownCall(callee.Name, x.Line, x.Col, env)
	case *syntax.FieldBodyExpr:
		recv, err := in.eval(env, callee.Recv)
		if err != nil {
			return nil, err
		}
		return in.dispatch(recv, callee.Name, env, x.Args, x.Line, x.Col)
	case *syntax.ParenBodyExpr:
		recv, err := in.eval(env, callee.Inner)
		if err != nil {
			return nil, err
		}
		return nil, belayerr.Runtime(x.Line, x.Col,
			"value of type "+TypeName(recv)+" is not callable", []string{
				"capabilities are called as `cap.method(args)`",
				"a field is read without parentheses: `row.name`",
			}...)
	default:
		return nil, belayerr.Runtime(x.Line, x.Col,
			"expression is not callable", []string{
				"callees are capability methods, same-file function names, or fields",
			}...)
	}
}

// callForeign runs one declared foreign through the harness. Without a mapped
// binary the gym keeps its M3.5 behaviour: E_FOREIGN names the gap, and a
// declared-but-never-called foreign costs nothing. Arguments are evaluated
// before the seam so a body failure stays a body failure.
func (in *Interp) callForeign(decl *syntax.ForeignDecl, env *Env, x *syntax.CallBodyExpr) (Value, *belayerr.Err) {
	if in.gym == nil || in.gym.foreign == nil {
		return nil, belayerr.Foreign(x.Line, x.Col, decl.Name)
	}
	if !in.gym.foreign.Has(decl.Name) {
		return nil, belayerr.ForeignNoBinary(x.Line, x.Col, decl.Name)
	}
	args, err := in.evalArgs(env, x.Args)
	if err != nil {
		return nil, err
	}
	return in.gym.foreign.Call(decl, args, x.Line, x.Col)
}

// dispatch evaluates call arguments and invokes a capability method.
func (in *Interp) dispatch(recv Value, method string, env *Env, argExprs []syntax.BodyExpr, line, col int) (Value, *belayerr.Err) {
	capv, ok := recv.(CapValue)
	if !ok {
		return nil, belayerr.Runtime(line, col,
			"value of type "+TypeName(recv)+" is not callable", []string{
				"capabilities are called as `cap.method(args)`",
				"fields are read with `.name`, not `(...)`",
			}...)
	}
	if capv.Cap == nil {
		return nil, belayerr.Runtime(line, col, "capability handle is empty")
	}
	args, err := in.evalArgs(env, argExprs)
	if err != nil {
		return nil, err
	}
	return capv.Cap.Call(method, args, line, col)
}

func (in *Interp) evalArgs(env *Env, argExprs []syntax.BodyExpr) ([]Value, *belayerr.Err) {
	args := make([]Value, len(argExprs))
	for i, a := range argExprs {
		v, err := in.eval(env, a)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	return args, nil
}

func (in *Interp) unknownSymbol(x *syntax.SymExpr, head string, env *Env) *belayerr.Err {
	names := env.Names()
	hints := make([]string, 0, len(names)+3)
	for _, cand := range belayerr.DidYouMean(head, names) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if isTypeName(head) {
		hints = append(hints, "type namespaces are not values in the gym; capabilities are parameters")
	}
	hints = append(hints,
		"body symbols resolve to parameters and earlier `let` bindings only",
		"add it as a parameter, or bind it with `let` before use")
	return belayerr.Runtime(x.Line, x.Col, "unknown symbol: "+head, hints...)
}

func (in *Interp) unknownCall(name string, line, col int, env *Env) *belayerr.Err {
	candidates := append(in.prog.FunctionNames(), env.Names()...)
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range belayerr.DidYouMean(name, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(in.prog.Foreigns) > 0 {
		hints = append(hints, "foreigns are declared but not runnable in the gym")
	}
	hints = append(hints, "call a same-file function by name, or a capability method as `cap.method(args)`")
	return belayerr.Runtime(line, col, "unknown function: "+name, hints...)
}

// tick charges one evaluation step and reports E_FUEL when the budget is
// exhausted. The budget is inclusive: fuel == 1 permits exactly one step.
func (in *Interp) tick(line, col int) *belayerr.Err {
	in.steps++
	if in.steps > in.fuel {
		return belayerr.Fuel(line, col, in.fuel)
	}
	return nil
}

func literal(x *syntax.LitBodyExpr) (Value, *belayerr.Err) {
	if x.Kind == syntax.LitString {
		return StringValue(x.Text), nil
	}
	n, err := strconv.ParseInt(x.Text, 10, 64)
	if err != nil {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"integer literal out of range: "+x.Text,
			"integer literals are 64-bit signed values")
	}
	return IntValue(n), nil
}

// splitSymbol splits a dotted name at the first dot.
func splitSymbol(name string) (head, rest string, hasTail bool) {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:], true
	}
	return name, "", false
}

// isTypeName reports whether name follows the Belay convention for a type or
// namespace name (an uppercase ASCII initial).
func isTypeName(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

// exprPos returns the starting position of a body expression.
func exprPos(e syntax.BodyExpr) (int, int) {
	switch x := e.(type) {
	case *syntax.SymExpr:
		return x.Line, x.Col
	case *syntax.AtomExpr:
		return x.Line, x.Col
	case *syntax.LitBodyExpr:
		return x.Line, x.Col
	case *syntax.CallBodyExpr:
		return x.Line, x.Col
	case *syntax.FieldBodyExpr:
		return x.Line, x.Col
	case *syntax.HoleExpr:
		return x.Line, x.Col
	case *syntax.BinExpr:
		return x.Line, x.Col
	case *syntax.UnaryExpr:
		return x.Line, x.Col
	case *syntax.IfExpr:
		return x.Line, x.Col
	case *syntax.ParenBodyExpr:
		return exprPos(x.Inner)
	}
	return 1, 1
}
