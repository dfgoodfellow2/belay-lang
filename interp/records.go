package interp

import (
	"strconv"
	"strings"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file is M14b's runtime half for user-defined types: construction,
// record update, enum construction and enum dispatch, plus the field-claim
// guards. The guards are inserted ONLY for claims the checker recorded as
// required runtime checks; a statically proven claim has no obligation and no
// guard. The interpreter and C backend make the same decision from the same
// obligation set, which is what keeps their output byte-identical.

// needsFieldCheck reports whether the construction/update site carries a
// required runtime check. With no obligation set (direct interpreter use), the
// honest fallback is to check every claim.
func (in *Interp) needsFieldCheck(typ, field string, line, col int) bool {
	if in.prog.FieldObligations == nil {
		return true
	}
	return in.prog.FieldObligations[obligationKey(in.fnName, typ, field, line, col)]
}

// claimViolation is the shared runtime diagnostic for a failed field claim.
func claimViolation(line, col int, claim string) *belayerr.Err {
	return belayerr.Runtime(line, col, "field claim violated: "+claim, []string{
		"the claim was not provable at check time, so the runtime check is the fallback",
		"the constructed value does not satisfy the type's declared invariant",
		"change the field value, or establish the claim in the context that builds it",
	}...)
}

// claimNotCheckable is the fail-closed guard (M26): a recorded runtime
// obligation whose claim shape the evaluator cannot decide is an error, never a
// silent skip. A declared invariant must be either proven or enforced.
func claimNotCheckable(line, col int, claim string) *belayerr.Err {
	return belayerr.Runtime(line, col, "field claim not runtime-checkable: "+claim, []string{
		"the checker recorded this claim as a runtime obligation but the evaluator does not support its shape",
		"declared invariants must be proven or enforced, never silently skipped",
		"reduce the claim to integer comparisons and + - *, or prove it at check time",
	}...)
}

// evalConstruction evaluates a memberwise struct construction.
func (in *Interp) evalConstruction(env *Env, x *syntax.CallBodyExpr, t *TypeInfo) (Value, *belayerr.Err) {
	vals := make(map[string]Value, len(t.Fields))
	exprs := make(map[string]syntax.BodyExpr, len(t.Fields))
	for _, a := range x.Args {
		na, ok := a.(*syntax.NamedArgExpr)
		if !ok {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"struct construction requires named fields: `"+t.Name+"(field: value)`")
		}
		if _, dup := vals[na.Name]; dup {
			return nil, belayerr.Runtime(na.Line, na.Col,
				"field `"+na.Name+"` is given more than once in `"+t.Name+"`")
		}
		v, err := in.eval(env, na.Value)
		if err != nil {
			return nil, err
		}
		vals[na.Name] = v
		exprs[na.Name] = na.Value
	}
	order := make([]string, 0, len(t.Fields))
	for _, f := range t.Fields {
		if _, ok := vals[f.Name]; !ok {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"missing field `"+f.Name+"` in construction of `"+t.Name+"`",
				"every field is required")
		}
		order = append(order, f.Name)
	}
	rec := &RecordValue{Type: t.Name, Order: order, Fields: vals}
	for _, f := range t.Fields {
		if f.Claim == nil {
			continue
		}
		valueExpr := exprs[f.Name]
		line, col := exprPos(valueExpr)
		if !in.needsFieldCheck(t.Name, f.Name, line, col) {
			continue
		}
		ok, supported := evalFieldClaim(f.Claim, vals)
		if !supported {
			return nil, claimNotCheckable(line, col, f.ClaimText)
		}
		if !ok {
			return nil, claimViolation(line, col, f.ClaimText)
		}
	}
	return rec, nil
}

// evalRowsConstruction evaluates a memberwise Row-literal construction against
// the `rows NAME { ... }` schema the literal's callee names. The result is a
// *RowValue (the store's row shape), not a RecordValue: rows are db-owned, so
// the literal is the only construction spelling, and it validates the exact
// declared field set. A positional argument, an unknown field, a duplicate, or
// a missing field is a fail-closed E_RUNTIME here — defense in depth behind
// the checker, which already refused the same literal at check time.
func (in *Interp) evalRowsConstruction(env *Env, x *syntax.CallBodyExpr, schema *construct.RowsSchema) (Value, *belayerr.Err) {
	vals := make(map[string]Value, len(schema.Fields))
	for _, a := range x.Args {
		na, ok := a.(*syntax.NamedArgExpr)
		if !ok {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"rows construction requires named fields: `"+schema.Name+"(field: value)`")
		}
		if _, declared := schema.Fields[na.Name]; !declared {
			return nil, belayerr.Runtime(na.Line, na.Col,
				"`"+schema.Name+"` has no field `"+na.Name+"`",
				"declared fields: "+strings.Join(schema.Order, ", "))
		}
		if _, dup := vals[na.Name]; dup {
			return nil, belayerr.Runtime(na.Line, na.Col,
				"field `"+na.Name+"` is given more than once in `"+schema.Name+"`")
		}
		v, err := in.eval(env, na.Value)
		if err != nil {
			return nil, err
		}
		vals[na.Name] = v
	}
	for _, field := range schema.Order {
		if _, ok := vals[field]; !ok {
			if schema.Nullable[field] {
				// The §3.3 relaxation (record-surface arc I4): a nullable
				// field's omission is legal — the constructed Row simply lacks
				// the key, and the wire omits it. Defense in depth stays
				// fail-closed for non-nullable fields.
				continue
			}
			return nil, belayerr.Runtime(x.Line, x.Col,
				"missing field `"+field+"` in construction of `"+schema.Name+"`",
				"every field is required")
		}
	}
	return &RowValue{Fields: vals, Table: strings.ToLower(schema.Name)}, nil
}

// evalUpdate evaluates `{ recv | field = value, ... }`: it copies the unchanged
// fields and re-checks only the changed fields' claims.
func (in *Interp) evalUpdate(env *Env, x *syntax.UpdateExpr) (Value, *belayerr.Err) {
	base, err := in.eval(env, x.Recv)
	if err != nil {
		return nil, err
	}
	rv, ok := base.(*RecordValue)
	if !ok {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"record update needs a record value, got "+TypeName(base),
			"a record update is `{ recv | field = value }`")
	}
	t := in.prog.Types[rv.Type]
	if t == nil {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"record type `"+rv.Type+"` is not declared in this program")
	}
	fields := make(map[string]Value, len(rv.Fields))
	for k, v := range rv.Fields {
		fields[k] = v
	}
	type changedField struct {
		info  *FieldInfo
		value syntax.BodyExpr
	}
	changed := make([]changedField, 0, len(x.Fields))
	seen := make(map[string]bool, len(x.Fields))
	for _, ch := range x.Fields {
		if seen[ch.Name] {
			return nil, belayerr.Runtime(ch.Line, ch.Col,
				"field `"+ch.Name+"` is updated more than once")
		}
		seen[ch.Name] = true
		f := t.Field(ch.Name)
		if f == nil {
			return nil, belayerr.Runtime(ch.Line, ch.Col,
				"`"+t.Name+"` has no field `"+ch.Name+"`")
		}
		v, err := in.eval(env, ch.Value)
		if err != nil {
			return nil, err
		}
		fields[ch.Name] = v
		changed = append(changed, changedField{info: f, value: ch.Value})
	}
	rec := &RecordValue{Type: rv.Type, Order: rv.Order, Fields: fields}
	changedSet := make(map[string]bool, len(changed))
	for _, ch := range changed {
		changedSet[ch.info.Name] = true
		if ch.info.Claim == nil {
			continue
		}
		line, col := exprPos(ch.value)
		if !in.needsFieldCheck(t.Name, ch.info.Name, line, col) {
			continue
		}
		ok, supported := evalFieldClaim(ch.info.Claim, fields)
		if !supported {
			return nil, claimNotCheckable(line, col, ch.info.ClaimText)
		}
		if !ok {
			return nil, claimViolation(line, col, ch.info.ClaimText)
		}
	}
	// M26: re-check claims on unchanged fields that mention a changed field
	// (`high >= low` when only `low` changes). The obligation is keyed at the
	// update expression, mirroring checkUpdate and the C emitter.
	for _, f := range t.Fields {
		if f.Claim == nil || changedSet[f.Name] {
			continue
		}
		if !claimReferencesAny(f.Claim, changedSet) {
			continue
		}
		if !in.needsFieldCheck(t.Name, f.Name, x.Line, x.Col) {
			continue
		}
		ok, supported := evalFieldClaim(f.Claim, fields)
		if !supported {
			return nil, claimNotCheckable(x.Line, x.Col, f.ClaimText)
		}
		if !ok {
			return nil, claimViolation(x.Line, x.Col, f.ClaimText)
		}
	}
	return rec, nil
}

// claimReferencesAny reports whether the claim mentions any name in set.
func claimReferencesAny(e syntax.Expr, set map[string]bool) bool {
	switch x := e.(type) {
	case *syntax.NameExpr:
		return set[x.Name]
	case *syntax.CallExpr:
		for _, a := range x.Args {
			if claimReferencesAny(a, set) {
				return true
			}
		}
	case *syntax.BinaryExpr:
		return claimReferencesAny(x.Left, set) || claimReferencesAny(x.Right, set)
	case *syntax.NotExpr:
		return claimReferencesAny(x.Operand, set)
	case *syntax.NegExpr:
		return claimReferencesAny(x.Operand, set)
	}
	return false
}

// nullaryEnumValue resolves a dotted nullary enum case used as a value:
// `SessionState.guest`, `AuthError.denied`, `LookupError.empty`. A payload case
// is constructed with a call instead, and a parameterized enum needs its type
// arguments, so neither is accepted here.
func (in *Interp) nullaryEnumValue(name string) (Value, bool) {
	head, rest, tail := splitSymbol(name)
	if !tail || strings.Contains(rest, ".") {
		return nil, false
	}
	t := in.prog.Types[head]
	if t == nil || !t.Enum {
		return nil, false
	}
	cs := t.Case(rest)
	if cs == nil || cs.HasPayload {
		return nil, false
	}
	return EnumValue{Type: t.Name, Case: cs.Name}, true
}

// evalEnumConstruction evaluates `SessionState.authed(p)` and the multi-payload
// form `Reply.created(v, "/accounts/7")`. Arguments are positional by default;
// all-named arguments are matched by the declared payload names. Mixing the two
// forms is refused so every argument's target is unambiguous.
func (in *Interp) evalEnumConstruction(env *Env, x *syntax.CallBodyExpr, t *TypeInfo, caseName string) (Value, *belayerr.Err) {
	cs := t.Case(caseName)
	if cs == nil {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"enum `"+t.Name+"` has no case `"+caseName+"`")
	}
	names := cs.PayloadNames
	if len(names) == 0 && cs.HasPayload {
		names = []string{cs.PayloadName}
	}
	if len(names) == 0 {
		if len(x.Args) != 0 {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"enum case `"+t.Name+"."+caseName+"` takes no payload")
		}
		return EnumValue{Type: t.Name, Case: caseName}, nil
	}
	if len(x.Args) != len(names) {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"enum case `"+t.Name+"."+caseName+"` takes exactly "+strconv.Itoa(len(names))+" payload value(s)")
	}

	vals := make([]Value, len(names))
	named := false
	for _, a := range x.Args {
		if _, ok := a.(*syntax.NamedArgExpr); ok {
			named = true
			break
		}
	}
	if named {
		index := make(map[string]int, len(names))
		for i, n := range names {
			index[n] = i
		}
		seen := make([]bool, len(names))
		for _, a := range x.Args {
			na, ok := a.(*syntax.NamedArgExpr)
			if !ok {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"enum payload arguments mix positional and named forms",
					"name every payload, or write them positionally")
			}
			i, ok := index[na.Name]
			if !ok {
				return nil, belayerr.Runtime(na.Line, na.Col,
					"enum case `"+t.Name+"."+caseName+"` has no payload `"+na.Name+"`",
					"declared payloads: "+strings.Join(names, ", "))
			}
			if seen[i] {
				return nil, belayerr.Runtime(na.Line, na.Col,
					"payload `"+na.Name+"` is given more than once")
			}
			seen[i] = true
			v, err := in.eval(env, na.Value)
			if err != nil {
				return nil, err
			}
			vals[i] = v
		}
		for i, ok := range seen {
			if !ok {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"missing payload `"+names[i]+"`",
					"every payload is required: "+strings.Join(names, ", "))
			}
		}
	} else {
		for i, a := range x.Args {
			v, err := in.eval(env, a)
			if err != nil {
				return nil, err
			}
			vals[i] = v
		}
	}
	return EnumValue{Type: t.Name, Case: caseName, Payload: vals[0], Payloads: vals}, nil
}

// evalEnumDispatch runs the matching enum case and binds every payload. Because
// the checker required the case set to equal the declaration, a subject case
// with no arm means the value did not come from this declaration: E_RUNTIME,
// never a silent no-op.
func (in *Interp) evalEnumDispatch(env *Env, d *syntax.DispatchStmt, ev EnumValue) (Value, *belayerr.Err) {
	for _, cs := range d.Cases {
		if cs.Cond.Name != ev.Case {
			continue
		}
		child := NewEnv(env)
		payloads := ev.PayloadValues()
		if len(cs.Cond.Args) != len(payloads) {
			return nil, belayerr.Runtime(d.Line, d.Col,
				"dispatch binds "+strconv.Itoa(len(cs.Cond.Args))+
					" payload(s), but `"+ev.Case+"` carries "+strconv.Itoa(len(payloads)))
		}
		for i, arg := range cs.Cond.Args {
			child.Define(arg.Value, payloads[i])
		}
		return in.evalBodyValue(child, cs.Body)
	}
	return nil, belayerr.Runtime(d.Line, d.Col,
		"dispatch fell through — enum violated?", []string{
			"no case of `dispatch " + d.Subject + " on " + d.Partition + "` matched `" + ev.Case + "`",
			"the enum declaration is exhaustive in the checker; reaching here means the value was not a declared case",
		}...)
}

// evalFieldClaim evaluates a field invariant over the constructed field values.
// The second result is false when the claim is outside the runtime fragment
// (the checker would normally have recorded such a claim only if it was a
// linear comparison, but an unsupported shape is skipped honestly).
func evalFieldClaim(e syntax.Expr, vals map[string]Value) (bool, bool) {
	return evalClaimBool(e, vals)
}

func evalClaimBool(e syntax.Expr, vals map[string]Value) (bool, bool) {
	switch x := e.(type) {
	case *syntax.NotExpr:
		// M26: negation is part of the claim shape the checker records (for
		// example `!(n == 0)`). It used to be silently skipped at run time.
		v, ok := evalClaimBool(x.Operand, vals)
		if !ok {
			return false, false
		}
		return !v, true
	case *syntax.BinaryExpr:
		if isCompareExpr(x.Op) {
			l, ok1 := evalClaimInt(x.Left, vals)
			r, ok2 := evalClaimInt(x.Right, vals)
			if !ok1 || !ok2 {
				return false, false
			}
			switch x.Op {
			case "<":
				return l < r, true
			case "<=":
				return l <= r, true
			case ">":
				return l > r, true
			case ">=":
				return l >= r, true
			case "==":
				return l == r, true
			case "!=":
				return l != r, true
			}
			return false, false
		}
		switch x.Op {
		case "and", "or", "implies":
			// No short-circuit: both sides evaluate, mirroring the body
			// operators and keeping the two runtimes identical.
			l, ok1 := evalClaimBool(x.Left, vals)
			r, ok2 := evalClaimBool(x.Right, vals)
			if !ok1 || !ok2 {
				return false, false
			}
			switch x.Op {
			case "and":
				return l && r, true
			case "or":
				return l || r, true
			default:
				return !l || r, true
			}
		}
	}
	return false, false
}

func evalClaimInt(e syntax.Expr, vals map[string]Value) (int64, bool) {
	switch x := e.(type) {
	case *syntax.NameExpr:
		v, ok := vals[x.Name]
		if !ok {
			return 0, false
		}
		n, ok := v.(IntValue)
		return int64(n), ok
	case *syntax.LitExpr:
		if x.Kind != syntax.LitInt {
			return 0, false
		}
		n, err := strconv.ParseInt(x.Text, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	case *syntax.NegExpr:
		n, ok := evalClaimInt(x.Operand, vals)
		return -n, ok
	case *syntax.BinaryExpr:
		l, ok1 := evalClaimInt(x.Left, vals)
		r, ok2 := evalClaimInt(x.Right, vals)
		if !ok1 || !ok2 {
			return 0, false
		}
		switch x.Op {
		case "+":
			return int64(uint64(l) + uint64(r)), true
		case "-":
			return int64(uint64(l) - uint64(r)), true
		case "*":
			return int64(uint64(l) * uint64(r)), true
		}
	}
	return 0, false
}

func isCompareExpr(op string) bool {
	switch op {
	case "<", "<=", ">", ">=", "==", "!=":
		return true
	}
	return false
}
