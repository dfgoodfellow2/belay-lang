package interp

import (
	belayerr "github.com/belay-lang/belay/errors"
)

// This file implements the M36b scoped row view's runtime. A ScopeValue is
// produced only by `db.scoped(p)`; its filter inputs (owner/school) come from
// the principal, never from the request. An out-of-scope read is reported as
// LookupError.missing, identical to a missing row, so the scope is not an
// existence oracle. A write may report DbError.denied only after the same scope
// check has already established the row is visible.

// scopeExpired reports whether the principal's session lifetime has passed in
// the gym's logical clock.
func (g *Gym) scopeExpired(sv ScopeValue) bool {
	return sv.ExpiresAt > 0 && g.nowMillis() > sv.ExpiresAt
}

// scopeRows returns the live rows a scope may see, in id order.
func (g *Gym) scopeRows(sv ScopeValue) []*RowValue {
	all := g.db.Rows()
	switch sv.Scope {
	case "Admin":
		return all
	case "Student":
		out := make([]*RowValue, 0, len(all))
		for _, row := range all {
			if owner, ok := row.Fields["owner"].(AtomValue); ok && string(owner) == "."+sv.User {
				out = append(out, row)
			}
		}
		return out
	case "School":
		out := make([]*RowValue, 0, len(all))
		for _, row := range all {
			if school, ok := row.Fields["school"].(AtomValue); ok && string(school) == "."+sv.School {
				out = append(out, row)
			}
		}
		return out
	}
	return nil
}

// scopeRow returns one in-scope row, or false. Out-of-range and out-of-scope
// are deliberately the same answer.
func (g *Gym) scopeRow(sv ScopeValue, id int64) (*RowValue, bool) {
	if g.scopeExpired(sv) {
		return nil, false
	}
	for _, row := range g.scopeRows(sv) {
		if rowID, ok := rowInt(row, "id"); ok && rowID == id {
			return row, true
		}
	}
	return nil, false
}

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
	g := in.gym
	switch method {
	case "rows":
		if err := wantArgs("DbScope", method, args, 0, line, col); err != nil {
			return nil, err
		}
		if g.scopeExpired(sv) {
			return ListValue{}, nil
		}
		rows := g.scopeRows(sv)
		out := make(ListValue, len(rows))
		for i, r := range rows {
			out[i] = r
		}
		return out, nil
	case "count":
		if err := wantArgs("DbScope", method, args, 0, line, col); err != nil {
			return nil, err
		}
		if g.scopeExpired(sv) {
			return IntValue(0), nil
		}
		return IntValue(len(g.scopeRows(sv))), nil
	case "row":
		if err := wantArgs("DbScope", method, args, 1, line, col); err != nil {
			return nil, err
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := g.scopeRow(sv, id)
		if !ok {
			return resultErr("missing"), nil
		}
		return resultOK(row), nil
	case "update":
		if err := wantArgs("DbScope", method, args, 2, line, col); err != nil {
			return nil, err
		}
		if !sv.Write {
			return resultErrDb("denied"), nil
		}
		if g.scopeExpired(sv) {
			return resultErrDb("denied"), nil
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := args[1].(*RowValue)
		if !ok {
			return nil, argTypeErr("DbScope", method, 1, args[1], "Row", line, col)
		}
		if _, inScope := g.scopeRow(sv, id); !inScope {
			return resultErrDb("denied"), nil
		}
		updated, ok := g.db.Update(id, row)
		if !ok {
			return resultErrDb("denied"), nil
		}
		return resultOK(updated), nil
	case "delete":
		if err := wantArgs("DbScope", method, args, 1, line, col); err != nil {
			return nil, err
		}
		if !sv.Write {
			return resultErrDb("denied"), nil
		}
		if g.scopeExpired(sv) {
			return resultErrDb("denied"), nil
		}
		id, err := argInt("DbScope", method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if _, inScope := g.scopeRow(sv, id); !inScope {
			return resultErrDb("denied"), nil
		}
		if !g.db.Delete(id) {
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
		"available: rows, row(id), count, update(id, row), delete(id), narrow")
}
