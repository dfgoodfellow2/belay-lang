package interp

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// This file implements the M36b scoped row view's runtime. A ScopeValue is
// produced only by `db.scoped(p)`; its filter inputs (owner/school) come from
// the principal, never from the request. An out-of-scope read is reported as
// LookupError.missing, identical to a missing row, so the scope is not an
// existence oracle. A write may report DbError.denied only after the same scope
// check has already established the row is visible.

// rowInt reads an Int field from a row.
func rowInt(row *RowValue, field string) (int64, bool) {
	if row == nil {
		return 0, false
	}
	v, ok := row.Fields[field].(IntValue)
	return int64(v), ok
}

// resultErrDb builds `Result.err(DbError.<case>)`.
func resultErrDb(caseName string) Value {
	return EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: "DbError",
			Case: caseName,
		},
	}
}

// dispatchScope evaluates a method call on a derived scope. The scope's write
// bit is the CSRF-relevant authority: a read scope cannot update or delete.
func (in *Interp) dispatchScope(sv ScopeValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	v, err := in.dispatchScopeInner(sv, method, args, line, col)
	if err == nil {
		if serr := in.gym.takeStoreError(line, col); serr != nil {
			return nil, serr
		}
	}
	return v, err
}

func (in *Interp) dispatchScopeInner(sv ScopeValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	g := in.gym
	switch method {
	case "rows":
		if err := wantArgs("DbScope", method, args, 0, line, col); err != nil {
			return nil, err
		}
		rows := g.db.RowsFor(sv, g.nowMillis())
		out := make(ListValue, len(rows))
		for i, r := range rows {
			out[i] = r
		}
		return out, nil
	case "count":
		if err := wantArgs("DbScope", method, args, 0, line, col); err != nil {
			return nil, err
		}
		return IntValue(g.db.CountFor(sv, g.nowMillis())), nil
	case "sum", "avg", "min", "max":
		// IT-3: the aggregate family beside count. The scope does the proving:
		// the row set is exactly rows()'s set, so the anti-oracle carries over
		// unchanged. Empty-set semantics are decided, not inherited (Q4):
		// sum is 0, avg/min/max are Result.err(LookupError.empty). A non-Int
		// field is a fail-closed E_RUNTIME, never a silently skipped row.
		if err := wantArgs("DbScope", method, args, 1, line, col); err != nil {
			return nil, err
		}
		field, err := aggFieldArg("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		value, status := g.db.AggregateFor(sv, g.nowMillis(), method, field)
		return aggValue(method, value, status, field, line, col)
	case "row":
		if err := wantArgs("DbScope", method, args, 1, line, col); err != nil {
			return nil, err
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := g.db.RowFor(sv, g.nowMillis(), id)
		if !ok {
			return resultErr("missing"), nil
		}
		return resultOK(row), nil
	case "update":
		if err := wantArgs("DbScope", method, args, 2, line, col); err != nil {
			return nil, err
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := args[1].(*RowValue)
		if !ok {
			return nil, argTypeErr("DbScope", method, 1, args[1], "Row", line, col)
		}
		updated, ok := g.db.UpdateFor(sv, g.nowMillis(), id, row)
		if !ok {
			return resultErrDb("denied"), nil
		}
		return resultOK(updated), nil
	case "delete":
		if err := wantArgs("DbScope", method, args, 1, line, col); err != nil {
			return nil, err
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if !g.db.DeleteFor(sv, g.nowMillis(), id) {
			return resultErrDb("denied"), nil
		}
		return resultOK(UnitValue{}), nil
	case "narrow":
		if err := wantArgs("DbScope", method, args, 0, line, col); err != nil {
			return nil, err
		}
		sv.Write = false
		return sv, nil
	}
	return nil, belayerr.Runtime(line, col,
		"`DbScope` has no method `"+method+"`",
		"available: rows, row(id), count, sum(field), avg(field), min(field), max(field), update(id, row), delete(id), narrow")
}

// aggFieldArg reads the atom field selector of an aggregate verb. `sum(.amount)`
// names a row field with an atom literal, consistent with the contract-arg
// discipline (symbols or literals only). The leading dot is the language's atom
// spelling; the row's field table is keyed without it.
func aggFieldArg(kind, method string, args []Value, idx, line, col int) (string, *belayerr.Err) {
	if idx >= len(args) {
		return "", belayerr.Runtime(line, col,
			"`"+method+"` requires a field selector",
			"signature: `"+method+"(field: Atom)`, e.g. `s."+method+"(.amount)`")
	}
	a, ok := args[idx].(AtomValue)
	if !ok {
		return "", belayerr.Runtime(line, col,
			"`"+method+"` expects an atom field selector, got "+TypeName(args[idx]), []string{
				"write the field as an atom: `s." + method + "(.amount)`",
				"a field selector names a row column; it is not a String expression",
			}...)
	}
	field := strings.TrimPrefix(string(a), ".")
	if field == "" {
		return "", belayerr.Runtime(line, col,
			"`"+method+"` needs a non-empty field selector",
			"write the field as an atom: `s."+method+"(.amount)`")
	}
	return field, nil
}

// aggValue maps a scoped fold to the verb's value. sum(empty) is 0; avg/min/max
// on an empty scope are Result.err(LookupError.empty). A bad field stops the run
// (E_RUNTIME): skipping a non-numeric row would turn a type error into a wrong
// number (Q5's runtime face; the compile-time E_AGG_FIELD is the later phase).
func aggValue(method string, value int64, status AggStatus, field string, line, col int) (Value, *belayerr.Err) {
	switch status {
	case AggBadField:
		return nil, belayerr.Runtime(line, col,
			"`"+method+"` requires an Int field `."+field+"` on every in-scope row", []string{
				"the field is missing or is not Int on at least one row in the scope",
				"aggregates never skip a non-numeric row: that would be a wrong number",
				"declare a row schema for a compile-time field check (a later phase), or select an Int field",
			}...)
	case AggEmpty:
		if method == "sum" || method == "sum_for" {
			return IntValue(0), nil
		}
		return resultErr("empty"), nil
	}
	if method == "sum" || method == "sum_for" {
		return IntValue(value), nil
	}
	return resultOK(IntValue(value)), nil
}
