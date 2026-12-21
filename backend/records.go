package backend

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// This file lowers M14b's user-defined-type runtime to C: record construction,
// record update, enum construction, enum dispatch, and the field-claim guards.
// Every helper call and every evaluation order mirrors interp/records.go, so a
// compiled binary and `belay run` are byte-identical (the differential suite).

// construction lowers a memberwise struct construction and its guards.
func (fe *fnEmitter) construction(x *syntax.CallBodyExpr, t *interp.TypeInfo) string {
	vals := make(map[string]string, len(t.Fields))
	exprs := make(map[string]syntax.BodyExpr, len(t.Fields))
	for _, a := range x.Args {
		na, ok := a.(*syntax.NamedArgExpr)
		if !ok {
			continue
		}
		v := fe.expr(na.Value)
		vals[na.Name] = v
		exprs[na.Name] = na.Value
	}
	names := make([]string, 0, len(t.Fields))
	values := make([]string, 0, len(t.Fields))
	for _, f := range t.Fields {
		names = append(names, f.Name)
		if v, ok := vals[f.Name]; ok {
			values = append(values, v)
		} else {
			values = append(values, "bel_unit(NULL)")
		}
	}
	rec := fe.temp()
	if len(names) == 0 {
		fmt.Fprintf(fe.w, "  bel_val %s = bel_record(NULL, %s, NULL, NULL, 0);\n", rec, cString(t.Name))
		return rec
	}
	nameArr := fmt.Sprintf("rn%d", fe.arrs)
	valArr := fmt.Sprintf("rv%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  const char *%s[%d] = {%s};\n", nameArr, len(names), cStringList(names))
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", valArr, len(values), strings.Join(values, ", "))
	fmt.Fprintf(fe.w, "  bel_val %s = bel_record(NULL, %s, %s, %s, %d);\n",
		rec, cString(t.Name), nameArr, valArr, len(names))
	for _, f := range t.Fields {
		if f.Claim == nil {
			continue
		}
		valueExpr := exprs[f.Name]
		line, col := bodyExprPos(valueExpr)
		if !fe.needs(t.Name, f.Name, line, col) {
			continue
		}
		cond := fe.claimCond(f.Claim, vals, line, col)
		if cond == "" {
			// Fail closed (M26): a recorded obligation the emitter cannot
			// express must never become a silent no-op.
			cond = "bel_bool(NULL, 0)"
		}
		fmt.Fprintf(fe.w, "  bel_rt_field_check(g, %s, %s, %d, %d);\n",
			cond, cString(f.ClaimText), line, col)
	}
	return rec
}

// update lowers `{ recv | field = value, ... }` and re-checks only changed
// fields' claims.
func (fe *fnEmitter) update(x *syntax.UpdateExpr) string {
	recv := fe.expr(x.Recv)
	typ := fe.exprType(x.Recv)
	t := fe.types[typ]

	changed := make(map[string]string, len(x.Fields))
	exprs := make(map[string]syntax.BodyExpr, len(x.Fields))
	var order []string
	for _, ch := range x.Fields {
		v := fe.expr(ch.Value)
		changed[ch.Name] = v
		exprs[ch.Name] = ch.Value
		order = append(order, ch.Name)
	}
	names := order
	values := make([]string, 0, len(order))
	for _, n := range order {
		values = append(values, changed[n])
	}
	rec := fe.temp()
	if len(names) == 0 {
		fmt.Fprintf(fe.w, "  bel_val %s = bel_record_with(g, %s, NULL, NULL, 0, %d, %d);\n",
			rec, recv, x.Line, x.Col)
		return rec
	}
	nameArr := fmt.Sprintf("un%d", fe.arrs)
	valArr := fmt.Sprintf("uv%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  const char *%s[%d] = {%s};\n", nameArr, len(names), cStringList(names))
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", valArr, len(values), strings.Join(values, ", "))
	fmt.Fprintf(fe.w, "  bel_val %s = bel_record_with(g, %s, %s, %s, %d, %d, %d);\n",
		rec, recv, nameArr, valArr, len(names), x.Line, x.Col)
	if t == nil {
		return rec
	}
	// Bind every field for claim evaluation: changed fields use their new
	// temps, unchanged fields are read from the new record.
	bind := make(map[string]string, len(t.Fields))
	for _, f := range t.Fields {
		if v, ok := changed[f.Name]; ok {
			bind[f.Name] = v
			continue
		}
		tmp := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_get_field(g, %s, %s, %d, %d);\n",
			tmp, rec, cString(f.Name), x.Line, x.Col)
		bind[f.Name] = tmp
	}
	for _, name := range order {
		f := t.Field(name)
		if f == nil || f.Claim == nil {
			continue
		}
		valueExpr := exprs[name]
		line, col := bodyExprPos(valueExpr)
		if !fe.needs(t.Name, f.Name, line, col) {
			continue
		}
		cond := fe.claimCond(f.Claim, bind, line, col)
		if cond == "" {
			cond = "bel_bool(NULL, 0)"
		}
		fmt.Fprintf(fe.w, "  bel_rt_field_check(g, %s, %s, %d, %d);\n",
			cond, cString(f.ClaimText), line, col)
	}
	// M26: sibling-dependent claims on unchanged fields, keyed at the update
	// expression, mirroring checkUpdate and interp.evalUpdate.
	changedSet := make(map[string]bool, len(order))
	for _, n := range order {
		changedSet[n] = true
	}
	for _, f := range t.Fields {
		if f.Claim == nil || changedSet[f.Name] {
			continue
		}
		if !backendClaimReferencesAny(f.Claim, changedSet) {
			continue
		}
		if !fe.needs(t.Name, f.Name, x.Line, x.Col) {
			continue
		}
		cond := fe.claimCond(f.Claim, bind, x.Line, x.Col)
		if cond == "" {
			cond = "bel_bool(NULL, 0)"
		}
		fmt.Fprintf(fe.w, "  bel_rt_field_check(g, %s, %s, %d, %d);\n",
			cond, cString(f.ClaimText), x.Line, x.Col)
	}
	return rec
}

// backendClaimReferencesAny reports whether the claim mentions any name in set.
func backendClaimReferencesAny(e syntax.Expr, set map[string]bool) bool {
	switch x := e.(type) {
	case *syntax.NameExpr:
		return set[x.Name]
	case *syntax.CallExpr:
		for _, a := range x.Args {
			if backendClaimReferencesAny(a, set) {
				return true
			}
		}
	case *syntax.BinaryExpr:
		return backendClaimReferencesAny(x.Left, set) || backendClaimReferencesAny(x.Right, set)
	case *syntax.NotExpr:
		return backendClaimReferencesAny(x.Operand, set)
	case *syntax.NegExpr:
		return backendClaimReferencesAny(x.Operand, set)
	}
	return false
}

// enumConstruction lowers `SessionState.authed(p)`, the multi-payload
// positional form `Reply.created(v, "/accounts/7")`, and the named-argument
// form `Reply.created(value: v, location: "/accounts/7")`, mirroring
// interp.evalEnumConstruction exactly: positional payloads map by index,
// all-named payloads map by declared payload name (mixing the two forms is
// refused by the checker, so it cannot reach the emitter), and every payload
// lands in declaration order. Multi-payload cases lower through
// bel_enum_multi; the legacy single-payload spelling keeps bel_enum.
// Impossible shapes (wrong arity, unknown names) are checker-refused; the
// emitter lowers them payloadless rather than mis-shape the value.
func (fe *fnEmitter) enumConstruction(x *syntax.CallBodyExpr, t *interp.TypeInfo, caseName string) string {
	cs := t.Case(caseName)
	tmp := fe.temp()
	payloadless := func() {
		fmt.Fprintf(fe.w, "  bel_val %s = bel_enum(NULL, %s, %s, 0, bel_unit(NULL));\n",
			tmp, cString(t.Name), cString(caseName))
	}
	if cs == nil || (!cs.HasPayload && len(cs.PayloadNames) == 0) {
		payloadless()
		return tmp
	}
	names := cs.PayloadNames
	if len(names) == 0 && cs.HasPayload {
		names = []string{cs.PayloadName}
	}
	if len(x.Args) != len(names) {
		payloadless()
		return tmp
	}
	// Slot i holds the C expression for declared payload names[i].
	slots := make([]string, len(names))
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
		for _, a := range x.Args {
			na, ok := a.(*syntax.NamedArgExpr)
			if !ok {
				// Mixed positional/named: the checker refused it; lower
				// payloadless rather than guess a slot.
				payloadless()
				return tmp
			}
			i, ok := index[na.Name]
			if !ok {
				payloadless()
				return tmp
			}
			slots[i] = fe.expr(na.Value)
		}
	} else {
		for i, a := range x.Args {
			slots[i] = fe.expr(a)
		}
	}
	if len(slots) == 1 {
		fmt.Fprintf(fe.w, "  bel_val %s = bel_enum(NULL, %s, %s, 1, %s);\n",
			tmp, cString(t.Name), cString(caseName), slots[0])
		return tmp
	}
	arr := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = { %s };\n", arr, len(slots), strings.Join(slots, ", "))
	fmt.Fprintf(fe.w, "  bel_val %s = bel_enum_multi(NULL, %s, %s, %d, %s);\n",
		tmp, cString(t.Name), cString(caseName), len(slots), arr)
	return tmp
}

// enumDispatchChain emits the case chain for an enum-typed dispatch. The
// subject is evaluated once by dispatchStmt; matching is by case value, exactly
// as interp.evalEnumDispatch.
func (fe *fnEmitter) enumDispatchChain(d *syntax.DispatchStmt, t *interp.TypeInfo, i int, subj, out string) {
	if i >= len(d.Cases) {
		fmt.Fprintf(fe.w, "  %s = bel_rt_enum_dispatch_fallthrough(g, %d, %d);\n", out, d.Line, d.Col)
		return
	}
	cs := d.Cases[i]
	fmt.Fprintf(fe.w, "  if (bel_enum_is(g, %s, %s, %d, %d)) {\n",
		subj, cString(cs.Cond.Name), cs.CondLine, cs.CondCol)
	fe.withScope(func() {
		// interp.evalEnumDispatch binds EVERY payload of the matched case
		// (PayloadValues in declaration order); a multi-payload arm binds
		// each by index, not just the first.
		if ci := t.Case(cs.Cond.Name); ci != nil && ci.HasPayload && len(cs.Cond.Args) > 0 {
			if len(cs.Cond.Args) == 1 {
				pay := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_enum_payload(g, %s, %d, %d);\n",
					pay, subj, cs.CondLine, cs.CondCol)
				fe.env[cs.Cond.Args[0].Value] = pay
			} else {
				for ai, arg := range cs.Cond.Args {
					pay := fe.temp()
					fmt.Fprintf(fe.w, "  bel_val %s = bel_enum_payload_at(g, %s, %d, %d, %d);\n",
						pay, subj, ai, cs.CondLine, cs.CondCol)
					fe.env[arg.Value] = pay
				}
			}
		}
		fe.stmts(cs.Body.Stmts)
		if cs.Body.HasResult {
			fmt.Fprintf(fe.w, "  %s = %s;\n", out, fe.expr(cs.Body.Result))
		} else {
			fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", out)
		}
	})
	fmt.Fprintf(fe.w, "  } else {\n")
	fe.enumDispatchChain(d, t, i+1, subj, out)
	fmt.Fprintf(fe.w, "  }\n")
}

// claimCond renders a field claim as a C Bool bel_val expression.
func (fe *fnEmitter) claimCond(e syntax.Expr, vals map[string]string, line, col int) string {
	switch x := e.(type) {
	case *syntax.NotExpr:
		inner := fe.claimCond(x.Operand, vals, line, col)
		if inner == "" {
			return ""
		}
		return fmt.Sprintf("bel_not(g, %s, %d, %d)", inner, line, col)
	case *syntax.BinaryExpr:
		l := fe.claimTerm(x.Left, vals)
		r := fe.claimTerm(x.Right, vals)
		switch x.Op {
		case "<":
			return fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", l, r, line, col)
		case "<=":
			return fmt.Sprintf("bel_le(g, %s, %s, %d, %d)", l, r, line, col)
		case ">":
			return fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", r, l, line, col)
		case ">=":
			return fmt.Sprintf("bel_le(g, %s, %s, %d, %d)", r, l, line, col)
		case "==":
			return fmt.Sprintf("bel_eq(g, %s, %s, %d, %d)", l, r, line, col)
		case "!=":
			return fmt.Sprintf("bel_ne(g, %s, %s, %d, %d)", l, r, line, col)
		case "and":
			return fmt.Sprintf("bel_and(g, %s, %s, %d, %d)", l, r, line, col)
		case "or":
			return fmt.Sprintf("bel_or(g, %s, %s, %d, %d)", l, r, line, col)
		case "implies":
			return fmt.Sprintf("bel_implies(g, %s, %s, %d, %d)", l, r, line, col)
		}
	}
	return ""
}

// claimTerm renders an integer term in a field claim.
func (fe *fnEmitter) claimTerm(e syntax.Expr, vals map[string]string) string {
	switch x := e.(type) {
	case *syntax.NameExpr:
		if v, ok := vals[x.Name]; ok {
			return v
		}
		return "bel_unit(NULL)"
	case *syntax.LitExpr:
		if x.Kind == syntax.LitInt {
			if _, err := strconv.ParseInt(x.Text, 10, 64); err == nil {
				return "bel_int(NULL, INT64_C(" + x.Text + "))"
			}
		}
	case *syntax.NegExpr:
		return fmt.Sprintf("bel_neg(g, %s, 0, 0)", fe.claimTerm(x.Operand, vals))
	case *syntax.BinaryExpr:
		l := fe.claimTerm(x.Left, vals)
		r := fe.claimTerm(x.Right, vals)
		switch x.Op {
		case "+":
			return fmt.Sprintf("bel_add(g, %s, %s, 0, 0)", l, r)
		case "-":
			return fmt.Sprintf("bel_sub(g, %s, %s, 0, 0)", l, r)
		case "*":
			return fmt.Sprintf("bel_mul(g, %s, %s, 0, 0)", l, r)
		}
	}
	return "bel_unit(NULL)"
}

// exprType infers the declared struct/enum type of a simple expression for
// update/claim lowering. Unknown answers ""; the caller then skips claim
// guards rather than guessing.
func (fe *fnEmitter) exprType(e syntax.BodyExpr) string {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return fe.exprType(x.Inner)
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			return ""
		}
		return fe.tenv[x.Name]
	case *syntax.CallBodyExpr:
		sym, ok := x.Callee.(*syntax.SymExpr)
		if !ok {
			return ""
		}
		if !strings.Contains(sym.Name, ".") {
			if t := fe.types[sym.Name]; t != nil && !t.Enum {
				return t.Name
			}
			return ""
		}
		head, rest, tail := splitSymbol(sym.Name)
		if tail && !strings.Contains(rest, ".") {
			// M-arc③: `arena.new(...)` has the handle type `Arena`, so an
			// inferred `let a = mem.new(4096)` is recognized the same way an
			// annotated binding is.
			if fe.tenv[head] == "ArenaCapability" && rest == "new" {
				return "Arena"
			}
			if t := fe.types[head]; t != nil && t.Enum {
				return t.Name
			}
		}
	case *syntax.UpdateExpr:
		return fe.exprType(x.Recv)
	}
	return ""
}

// needs reports whether a site carries a required runtime check. A nil check
// set means "check every claim" (the no-summary fallback).
func (fe *fnEmitter) needs(typ, field string, line, col int) bool {
	if fe.checks == nil {
		return true
	}
	return fe.checks[obligationKey(fe.fn, typ, field, line, col)]
}

func obligationKey(fn, typ, field string, line, col int) string {
	return fn + "|" + typ + "|" + field + "|" + strconv.Itoa(line) + "|" + strconv.Itoa(col)
}

func typeHead(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexAny(text, "<([| "); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	return text
}

func cStringList(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = cString(s)
	}
	return strings.Join(parts, ", ")
}
