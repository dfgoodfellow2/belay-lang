package interp

import (
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// RUN-3: the RowStore seam.
//
// The db capability's verbs (row/rows/count/rows_for/count_for/row_for/
// update_for/delete_for) are the dialect-neutral protocol a Belay program
// speaks. This interface is the seam behind those verbs: the gym holds a
// RowStore, never a concrete backend. ScratchDB is the deterministic test
// backend; cmd/belay-db's SQLite store is the production foreign backend.
//
// The scope filter is part of the seam, not the call sites. A store must
// enforce, for its own rows:
//
//   - Admin sees every row; Student sees rows whose `owner` atom equals its
//     user; Org sees rows whose `org` atom equals its org; every other
//     scope sees none.
//   - An expired scope (ExpiresAt > 0 && nowMillis > ExpiresAt) sees no rows and
//     grants no write.
//   - A read scope (Write false) cannot update or delete.
//   - Out-of-scope reads are reported exactly like missing rows (false / empty),
//     never as a distinct denial: the scope must not become an existence
//     oracle. Out-of-scope writes are reported as false, which the verb layer
//     maps to DbError.denied.
//
// The foreign backend pushes the same filter into SQL (the WHERE clause) and
// keeps an in-memory belt check on the returned rows. The interface is what
// makes both implementations interchangeable without changing the language.
//
// COPY-ON-BOUNDARY CONTRACT (memory-arc milestone ①). Every method that accepts
// a *RowValue owns a copy of it, and every method that returns one hands out a
// copy: the store never retains a caller's pointer and never exposes an
// interior pointer to its own state. ScratchDB deep-copies every field value;
// the SQLite client copies at the JSON wire in both directions. This is the
// store-side instance of the interpreter's rule (docs/MEMORY-AUDIT.md): the
// runtime never retains a program-owned pointer, so a region can be freed
// without the store noticing.
type RowStore interface {
	// Row returns one row by id, or false when it is outside the table or was
	// deleted. It is the unscoped `db.row` verb. The unscoped verbs are the
	// TRUSTED CONSUMER's own surface (the interpreter); the foreign gates them
	// behind `--admin`, and a second consumer without it is refused. They are
	// never a scoping primitive: scoped routes use the `*_for` verbs.
	//
	// Every method is table-parameterized (storage-generalization I3): table
	// is the resolved selector the verb addresses, and a store serves exactly
	// the tables it materialized (ScratchDB: the declared schemas; the foreign
	// child: the declared table the declare op named). The store never guesses
	// a table; an undeclared one is refused by the child's allowlist.
	Row(table string, id int64) (*RowValue, bool)
	// Rows returns every live row in id order. It is the unscoped `db.rows`.
	Rows(table string) []*RowValue
	// Count returns the number of live rows. It is the unscoped `db.count`.
	Count(table string) int64

	// RowsFor returns the live rows a scope may see, in id order. An expired
	// scope returns an empty slice, never nil's absence semantics.
	RowsFor(table string, sv ScopeValue, nowMillis int64) []*RowValue
	// RowsSince returns the live rows a scope may see whose store-stamped
	// created_at is >= sinceMillis, in id order. The scope predicate is
	// identical to RowsFor's (owner/org/expiry preserved); only a lower time
	// bound is added. It is the scoped `rows_since(t)` range query (R2). The
	// store owns created_at: the gym's ScratchDB stamps its logical clock, the
	// SQLite foreign stamps wall time at insert.
	RowsSince(table string, sv ScopeValue, nowMillis int64, sinceMillis int64) []*RowValue
	// CountFor returns the number of rows a scope may see.
	CountFor(table string, sv ScopeValue, nowMillis int64) int64
	// RowFor returns one in-scope row, or false. Out-of-range, out-of-scope,
	// expired, and deleted are deliberately the same answer.
	RowFor(table string, sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool)
	// UpdateFor MERGES the request row's named fields into the in-scope row: a
	// field the caller does not name keeps its stored value, so a partial
	// update cannot destroy `tag`/`value`. A read scope, an expired scope, an
	// out-of-scope id, or an identity-column change returns false.
	UpdateFor(table string, sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool)
	// InsertFor adds a NEW row owned by the scope's identity. The store stamps
	// the identity columns (owner/org/id) from the scope, never from the
	// request, so an inserted row is always the scope's own. A read scope, an
	// expired scope, or a nil row returns false (the verb maps false to
	// DbError.denied). COPY-ON-BOUNDARY: every field value is cloned out of
	// the caller's row into the store, and the return value is a second clone,
	// so the store never retains a program-owned pointer and never exposes its
	// own state.
	InsertFor(table string, sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool)
	// DeleteFor removes an in-scope row. The same denials as UpdateFor apply.
	DeleteFor(table string, sv ScopeValue, nowMillis int64, id int64) bool

	// AggregateFor folds an Int field over exactly the rows a scope may see.
	// The row set is RowsFor's set: same provider predicate, same belt, no
	// aggregate-specific widening path (IT-3). op is "sum", "avg", "min", or
	// "max". value is meaningful only when status is AggValue. A store must
	// report AggEmpty for a scope that sees no rows and AggBadField when an
	// in-scope row lacks an Int field: it never silently skips a non-numeric
	// row, because skipping would turn a type error into a wrong number.
	AggregateFor(table string, sv ScopeValue, nowMillis int64, op, field string) (value int64, status AggStatus)
}

// AggStatus is the outcome of a scoped aggregate fold. The verb layer decides
// the empty-set value per operation: sum(empty) is 0, while avg/min/max(empty)
// are Result.err(LookupError.empty) (Q4). AggBadField is a fail-closed runtime
// field stop (E_RUNTIME), not a wrong number.
type AggStatus int

const (
	// AggValue means at least one in-scope row folded and every row had an Int
	// field; value is the aggregate.
	AggValue AggStatus = iota
	// AggEmpty means the scope saw no rows (or was expired).
	AggEmpty
	// AggBadField means an in-scope row lacked an Int field `field`.
	AggBadField
)

// scopeExpiredAt reports whether sv's lifetime has passed at nowMillis. A zero
// ExpiresAt means the scope has no expiry (the harness-bound gym principal),
// matching the original M36b rule.
func scopeExpiredAt(sv ScopeValue, nowMillis int64) bool {
	return sv.ExpiresAt > 0 && nowMillis > sv.ExpiresAt
}

// scopeVisible reports whether a row passes the scope's owner/org filter.
// It is the in-memory belt the SQLite backend re-applies after its WHERE clause
// and the whole filter for ScratchDB.
func scopeVisible(sv ScopeValue, row *RowValue) bool {
	if row == nil {
		return false
	}
	switch sv.Scope {
	case "Admin":
		return true
	case "Student":
		owner, ok := row.Fields["owner"].(AtomValue)
		return ok && string(owner) == "."+sv.User
	case "Org":
		org, ok := row.Fields["org"].(AtomValue)
		return ok && string(org) == "."+sv.Org
	}
	return false
}

// dbTableFor resolves the table selector a db verb addresses
// (storage-generalization §3.2, I3): the verbs speak tables, and the selector
// is a fact about the resolved request, never a guess the store makes.
//
// A table-bound scope (the `Notes.scoped(p)` mint, whose Table rides the same
// handle the MAC'd claim attests) resolves to exactly that table, validated
// against the program's declared schemas. The table-unbound `db.` surface
// resolves from the declared schemas alone: exactly one declared schema names
// the surface's table; ZERO declared schemas is the declare-first refusal
// (a CRUD op before any declare refuses — it never guesses a built-in table,
// the demo table is gone); several declared schemas are ambiguous for the
// unbound surface and refuse naming the mint that disambiguates.
func (g *Gym) dbTableFor(sv ScopeValue, line, col int) (string, *belayerr.Err) {
	if sv.Table != "" {
		table := strings.ToLower(sv.Table)
		if !g.declaredTable(table) {
			return "", belayerr.Runtime(line, col,
				"the db scope names table `"+table+"`, which no declared `rows` schema provides", []string{
					"declare the table: `rows " + sv.Table + " { ... }`",
					"a db scope addresses exactly the tables the program declared",
				}...)
		}
		return table, nil
	}
	schemas := g.declaredSchemaNames()
	switch len(schemas) {
	case 0:
		return "", belayerr.Runtime(line, col,
			"the db verbs address a table, but the program declares no `rows` schema", []string{
				"declare the table first: `rows Notes { title: String }` — then `db.count_for(p)`",
				"declare-first: a CRUD op before any declared schema refuses; the interpreter never guesses a built-in table",
				"the storage arc (design-storage-generalization §3.1): a `rows` declaration IS the table declaration",
			}...)
	case 1:
		return strings.ToLower(schemas[0]), nil
	default:
		return "", belayerr.Runtime(line, col,
			"the program declares "+strconv.Itoa(len(schemas))+" rows schemas ("+strings.Join(schemas, ", ")+"); the table-unbound db verbs are ambiguous", []string{
				"mint a table-bound scope: `Notes.scoped(p)` — the handle carries its table",
				"the `db.` verbs resolve a table only when exactly one schema is declared",
			}...)
	}
}

// declaredTable reports whether table (already lowercased) is one of the
// program's declared schemas.
func (g *Gym) declaredTable(table string) bool {
	if g.prog == nil {
		return false
	}
	for name := range g.prog.RowsSchemas {
		if strings.ToLower(name) == table {
			return true
		}
	}
	return false
}

// declaredSchemaNames lists the program's declared schema names, sorted so the
// diagnostics are deterministic.
func (g *Gym) declaredSchemaNames() []string {
	if g.prog == nil {
		return nil
	}
	names := make([]string, 0, len(g.prog.RowsSchemas))
	for name := range g.prog.RowsSchemas {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
