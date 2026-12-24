package interp

// ScratchDB is the gym's synthetic database, table-parameterized
// (storage-generalization I3): it materializes exactly the tables the
// program's `rows` schemas declare, keyed by the lowercased table name. A
// program with no declared schema has NO tables — no rows, no seeded
// `students` — and a db verb on it refuses declare-first at the verb layer
// (the gym's dbTableFor), never a guessed built-in table.
//
// Every materialized table carries the same deterministic demo permutation the
// sandbox has always answered (the I1 preserved decision). Every value is a
// pure function of (seed, id, field), so the same seed is byte-identical
// across platforms and every run; a different seed means different values.
// This seed is the SANDBOX TIER's determinism fixture, not a contract: the
// foreign engines' hidden seed is gone (storage-generalization ruling 5 — a
// declared child table starts EMPTY and is fed by scaffold `--seed` inserts or
// the app's own writes), while the sandbox keeps its fixture so sandbox runs
// stay byte-reproducible without a seeding step.
//
// M36b's deterministic OWNERSHIP map is unchanged. The map is fixed by id (not
// seed-derived), so two runs with different seeds still agree on who owns row
// 5. Rows 1-4 belong to s1 (org sch1), 5-8 to s2 (org sch1), and 9-10 to s2
// (org sch2); an admin scope sees all rows. The `owner` and `org` fields are
// pinned keys, not user-visible columns a scoped update may change (the
// provider guard is the write path).

import (
	"sort"
	"strings"
	"sync"

	"github.com/belay-lang/belay/construct"
)

// ScratchRows is the number of rows in the sandbox's determinism demo seed
// (the fixture ScratchDB keeps under ruling 5; the foreign children seed
// NOTHING at declare). row(id) accepts ids
// in [1, ScratchRows]; count() reports this value for a fresh table.
const ScratchRows = 10

// ScratchDB is the gym's synthetic database: a map from the lowercased table
// name to that table's deterministic row state.
//
// THE GUARD (the concurrency arc's census, design-concurrency §2.3 + §5.1):
// ScratchDB is the sandbox tier's deterministic simulation, and its mutation
// overlay is SHARED-MUTABLE host state once a serve runs requests
// concurrently, so the store carries ONE `sync.RWMutex`, unsharded — the
// demo tier's honest statement of what a simulation's shared state costs,
// not a place to teach fine-grained locking. Reads (Row/Rows/Count and the
// scoped reads) take the read lock; every overlay write (Update/Delete/
// InsertFor and materialization) takes the write lock. COPY-ON-BOUNDARY (the
// memory-arc contract) means no interior pointer escapes, so the lock covers
// the overlay mutation, never a returned row: every row a method returns is
// a clone the caller owns. The lock discipline is flat — no method calls
// another locking method while holding the lock; the lock-free halves are
// the `*Locked` helpers, each documented with the lock its caller must hold.
type ScratchDB struct {
	seed uint64
	// mu is the store's ONE guard (§5.1). It covers the tables map, every
	// scratchTable's overlay (count/deleted/overrides/createdAt), and the
	// secrecy map — nothing under ScratchDB mutates outside it.
	mu     sync.RWMutex
	tables map[string]*scratchTable
	// secrecy carries the per-table Secret<String> field names the declared
	// schema marked (the I7 field layer), keyed by the lowercased table name
	// with the schema's declared name for the wrapper's `<Schema>.<field>`
	// label. The read-back wrap below uses it to keep the no-echo guarantee
	// identical across every store tier.
	secrecy map[string]*tableSecrets
	// keys carries the per-table natural-key field names (record-surface arc
	// I2, design-record-surface §4.3): the declared schema's KeyFields, keyed
	// by the lowercased table name, recorded at Materialize. A keyless table
	// (and a DemoTable fixture, which registers no schema) carries no entry —
	// the keyed verbs answer the honest miss/denial, never a guessed key.
	keys map[string][]string
}

// tableSecrets is one materialized table's declared Secret fields: the
// schema's declared NAME (the no-echo label's prefix) and the marked field
// names.
type tableSecrets struct {
	schema string
	fields map[string]bool
}

// scratchTable is one materialized table's state: the seeded demo permutation
// (reproducible from seed and id) plus the small mutation overlay — the seeded
// value is always reproducible, and a scoped write records a delta here.
type scratchTable struct {
	count int64
	// deleted and overrides are the mutation overlay: the seeded value is
	// always reproducible, and a scoped write records a delta here.
	deleted   map[int64]bool
	overrides map[int64]*RowValue
	// createdAt is the store-maintained creation stamp (R2), keyed by row id.
	// The gym's ScratchDB is deterministic, so the stamp is a fixed logical
	// spread from demoEpoch (never wall time): rows 1..N are created 20 days
	// apart, newest first, so a lookback window selects a stable prefix.
	createdAt map[int64]int64
}

// NewScratchDB builds an EMPTY synthetic database for seed: no tables, no
// rows. The declared schemas materialize at SetProgram (Materialize); the
// determinism-only fixture tables materialize explicitly (DemoTable) in the
// tests that pin the seeded permutation.
func NewScratchDB(seed int64) *ScratchDB {
	return &ScratchDB{
		seed:   uint64(seed),
		tables: make(map[string]*scratchTable),
	}
}

// Materialize creates one seeded table per declared `rows` schema
// (storage-generalization §3.1: a `rows` declaration IS a table declaration).
// The gym calls it when the run's program is installed, before any body runs.
// An already-materialized name is left alone (idempotent, declare-ONCE in
// spirit). The table name is the schema's name lowercased, exactly the
// selector the child allowlist derives.
func (d *ScratchDB) Materialize(schemas map[string]*construct.RowsSchema) {
	names := make([]string, 0, len(schemas))
	for name := range schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, name := range names {
		d.materializeLocked(strings.ToLower(name))
		if s := secretTableOf(schemas[name]); s != nil {
			if d.secrecy == nil {
				d.secrecy = map[string]*tableSecrets{}
			}
			d.secrecy[strings.ToLower(name)] = s
		}
		// The keyed-verbs surface (record-surface arc I2): the declared
		// schema's natural-key fields join the table's registry exactly as
		// they ride the declare channel to the foreign child, so the sandbox
		// answers the keyed verbs from the same declared source the child
		// does. A keyless schema registers an empty entry — no key, no keyed
		// verb (the same shape the child's registry carries).
		keys := append([]string(nil), schemas[name].KeyFields...)
		if d.keys == nil {
			d.keys = map[string][]string{}
		}
		d.keys[strings.ToLower(name)] = keys
	}
}

// secretTableOf extracts one declared schema's Secret field names (the
// construct table's secrecy map, keyed in declaration order), nil when the
// schema declares no Secret field.
func secretTableOf(schema *construct.RowsSchema) *tableSecrets {
	if schema == nil {
		return nil
	}
	var fields map[string]bool
	for _, name := range schema.Order {
		if schema.Secrecy[name] {
			if fields == nil {
				fields = map[string]bool{}
			}
			fields[name] = true
		}
	}
	if fields == nil {
		return nil
	}
	return &tableSecrets{schema: schema.Name, fields: fields}
}

// wrapSecrets is ScratchDB's read-back no-echo wrap — the identical rule the
// foreign child's store applies (wrapSecretReadback): a declared Secret
// field's StringValue becomes the opaque SecretValue named `<Schema>.<field>`,
// so every render path sees `secret(...)` and never the stored value. The
// input row must already be a copy (every caller of this method clones first).
// The secrecy map is guarded by d.mu (it is written under the write lock in
// Materialize), so every caller holds d.mu when calling this.
func (d *ScratchDB) wrapSecrets(table string, row *RowValue) *RowValue {
	if s := d.secrecy[table]; s != nil {
		wrapSecretReadback(s.schema, s.fields, row.Fields)
	}
	return row
}

// DemoTable materializes one demo-seeded table: the sandbox tier's determinism
// fixture (ScratchDB keeps it under ruling 5; the foreign children start every
// declared table EMPTY). Tests pin the permutation through it; production runs
// materialize only declared schemas (Materialize).
func (d *ScratchDB) DemoTable(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.materializeLocked(strings.ToLower(name))
}

// materializeLocked creates the table when absent, seeded with the demo
// permutation. The caller holds d.mu for writing.
func (d *ScratchDB) materializeLocked(name string) {
	if _, ok := d.tables[name]; ok {
		return
	}
	t := &scratchTable{
		count:     ScratchRows,
		deleted:   make(map[int64]bool),
		overrides: make(map[int64]*RowValue),
		createdAt: make(map[int64]int64, ScratchRows),
	}
	// R2: the deterministic logical spread. Row 1 is created at demoEpoch; each
	// later id is 20 days older. A 90-day lookback from demoEpoch therefore sees
	// rows 1..5 (0..80 days old) and excludes 6..10 (100..180 days old).
	const dayMillis = int64(24 * 60 * 60 * 1000)
	base := demoEpoch.UnixMilli()
	for id := int64(1); id <= ScratchRows; id++ {
		t.createdAt[id] = base - (id-1)*20*dayMillis
	}
	d.tables[name] = t
}

// table returns the named table's state, or nil when it was never
// materialized (the store then answers empty — the verb layer has already
// refused an undeclared table, so nil is the belt, not the gate). The lookup
// takes the read lock; the returned pointer is store state, so a caller must
// not mutate it outside the lock — production code never does (the store's
// own methods read the map under the lock they already hold), and the test
// fixture that touches it is single-threaded.
func (d *ScratchDB) table(name string) *scratchTable {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.tables[name]
}

// OwnerOrg returns the fixed owner and org for a row id. It is the
// deterministic IDOR map: s1 owns 1-4, s2 owns 5-10, org sch1 covers 1-8,
// org sch2 covers 9-10. Out-of-range ids are unowned.
func OwnerOrg(id int64) (owner, org string) {
	switch {
	case id >= 1 && id <= 4:
		return "s1", "sch1"
	case id >= 5 && id <= 8:
		return "s2", "sch1"
	case id >= 9 && id <= 10:
		return "s2", "sch2"
	}
	return "", ""
}

// Count returns the number of live rows in the table.
func (d *ScratchDB) Count(table string) int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	t := d.tables[table]
	if t == nil {
		return 0
	}
	var n int64
	for id := int64(1); id <= t.count; id++ {
		if !t.deleted[id] {
			n++
		}
	}
	return n
}

// Row returns the deterministic row for id, or false when id is outside
// [1, ScratchRows] or was deleted.
//
// The row is a COPY (memory-arc milestone ①). The overlay is store state; the
// caller must never be able to mutate it by writing through a returned field
// table, and the store must never be able to mutate a value the caller still
// holds. The same rule applies to the freshly generated base row so every path
// through this method has one shape. See docs/MEMORY-AUDIT.md.
func (d *ScratchDB) Row(table string, id int64) (*RowValue, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if !d.rowLiveLocked(table, id) {
		return nil, false
	}
	return d.rowLocked(table, id), true
}

// rowLocked is the lock-free half of Row: it returns the row COPY the caller
// owns (wrapSecrets included), or nil. The caller holds d.mu (read or write).
func (d *ScratchDB) rowLocked(table string, id int64) *RowValue {
	t := d.tables[table]
	if t == nil {
		return nil
	}
	if row, ok := t.overrides[id]; ok {
		return d.wrapSecrets(table, cloneRow(row))
	}
	if id < 1 || id > t.count {
		return nil
	}
	return d.wrapSecrets(table, cloneRow(d.seedRow(d.seed, id)))
}

// rowLiveLocked reports whether the row id is live (not deleted; an override
// exists or the id is in the seeded range). The check order is Row's
// historical one — deleted first, then the override, then the range — so the
// overlay's answers are byte-identical. The caller holds d.mu (read or
// write).
func (d *ScratchDB) rowLiveLocked(table string, id int64) bool {
	t := d.tables[table]
	if t == nil {
		return false
	}
	if t.deleted[id] {
		return false
	}
	if _, ok := t.overrides[id]; ok {
		return true
	}
	return id >= 1 && id <= t.count
}

// seedRow builds one demo row for (seed, id): the splitmix64 permutation, the
// sandbox tier's own fixture — the foreign children seed nothing at declare
// (ruling 5), so no cross-engine parity is claimed for these values.
func (d *ScratchDB) seedRow(seed uint64, id int64) *RowValue {
	n := uint64(id)
	name := scratchNames[(mix(seed^n^0x6e616d65)>>33)%uint64(len(scratchNames))]
	tag := scratchTags[(mix(seed^n^0x746167)>>33)%uint64(len(scratchTags))]
	value := int64(mix(seed^n^0x76616c75) % 1000)
	owner, org := OwnerOrg(id)
	return &RowValue{Fields: map[string]Value{
		"id":    IntValue(id),
		"name":  StringValue(name),
		"tag":   AtomValue(tag),
		"value": IntValue(value),
		"owner": AtomValue("." + owner),
		"org":   AtomValue("." + org),
	}}
}

// Rows returns every live row of the table in id order.
func (d *ScratchDB) Rows(table string) []*RowValue {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.rowsLocked(table)
}

// rowsLocked is the lock-free half of Rows. The caller holds d.mu (read or
// write).
func (d *ScratchDB) rowsLocked(table string) []*RowValue {
	t := d.tables[table]
	if t == nil {
		return []*RowValue{}
	}
	out := make([]*RowValue, 0, t.count)
	for id := int64(1); id <= t.count; id++ {
		if !d.rowLiveLocked(table, id) {
			continue
		}
		out = append(out, d.rowLocked(table, id))
	}
	return out
}

// Update MERGES a row's named fields into the stored row and returns the merged
// result. A field the request does not name keeps its stored value, so a
// partial update can never silently drop `tag`/`value`. The provider pins the
// identity columns: an update that tries to change `owner` or `org` reports
// denied at the call site.
//
// COPY-ON-BOUNDARY (memory-arc milestone ①): the merged row is STORE-OWNED.
// Every field value is cloned out of the caller's row, and the stored map is
// never the program's map. The return value is a second clone, so mutating
// either the program's input or the returned row cannot reach the stored
// overlay (and mutating the overlay cannot reach a value the program holds).
// This is the named retention site from the aliasing correction; it must hold
// before any region exists, because the overlay outlives the program's
// statement.
func (d *ScratchDB) Update(table string, id int64, row *RowValue) (*RowValue, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.updateLocked(table, id, row)
}

// updateLocked is the lock-free half of Update. The caller holds d.mu for
// writing.
func (d *ScratchDB) updateLocked(table string, id int64, row *RowValue) (*RowValue, bool) {
	t := d.tables[table]
	if t == nil {
		return nil, false
	}
	if id < 1 || id > t.count || t.deleted[id] {
		return nil, false
	}
	base := d.rowLocked(table, id)
	if base == nil {
		return nil, false
	}
	owner, org := OwnerOrg(id)
	for _, key := range []string{"owner", "org"} {
		if got, ok := row.Fields[key]; ok {
			want := AtomValue("." + owner)
			if key == "org" {
				want = AtomValue("." + org)
			}
			if got != want {
				return nil, false
			}
		}
	}
	merged := make(map[string]Value, len(base.Fields)+len(row.Fields))
	for k, v := range base.Fields {
		merged[k] = cloneValue(v)
	}
	for k, v := range row.Fields {
		merged[k] = cloneValue(v)
	}
	stored := &RowValue{Fields: merged}
	t.overrides[id] = stored
	return d.wrapSecrets(table, cloneRow(stored)), true
}

// Delete removes a row from the table's live set.
func (d *ScratchDB) Delete(table string, id int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.deleteLocked(table, id)
}

// deleteLocked is the lock-free half of Delete. The caller holds d.mu for
// writing.
func (d *ScratchDB) deleteLocked(table string, id int64) bool {
	t := d.tables[table]
	if t == nil {
		return false
	}
	if id < 1 || id > t.count || t.deleted[id] {
		return false
	}
	t.deleted[id] = true
	delete(t.overrides, id)
	return true
}

// RowsFor returns the rows a scope may see, in id order. It implements the
// RowStore seam: expiry and the owner/org filter live here so every backend
// answers the scoped verbs identically.
func (d *ScratchDB) RowsFor(table string, sv ScopeValue, nowMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.rowsForLocked(table, sv)
}

// rowsForLocked is the lock-free half of RowsFor (expiry, a pure predicate,
// stays with the public method). The caller holds d.mu for reading.
func (d *ScratchDB) rowsForLocked(table string, sv ScopeValue) []*RowValue {
	all := d.rowsLocked(table)
	out := make([]*RowValue, 0, len(all))
	for _, row := range all {
		if scopeVisible(sv, row) {
			out = append(out, row)
		}
	}
	return out
}

// CountFor returns the number of rows a scope may see.
func (d *ScratchDB) CountFor(table string, sv ScopeValue, nowMillis int64) int64 {
	return int64(len(d.RowsFor(table, sv, nowMillis)))
}

// RowsSince returns the scope's visible rows whose store-stamped created_at is
// >= sinceMillis (R2). It is RowsFor's set with one lower time bound, so the
// scope predicate (owner/org/expiry) is preserved exactly.
func (d *ScratchDB) RowsSince(table string, sv ScopeValue, nowMillis, sinceMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	rows := d.rowsForLocked(table, sv)
	out := make([]*RowValue, 0, len(rows))
	for _, row := range rows {
		id, ok := rowInt(row, "id")
		if !ok {
			continue
		}
		if t := d.tables[table]; t != nil && t.createdAt[int64(id)] >= sinceMillis {
			out = append(out, row)
		}
	}
	return out
}

// AggregateFor folds an Int field over the rows a scope may see (IT-3). It is
// RowsFor's set, folded in memory, exactly the shape the SQLite foreign uses
// after its scoped query. The sum wraps like List.sum (uint64 accumulation),
// `avg` truncates toward zero, and an empty scope is AggEmpty. A row without an
// Int field is AggBadField: the fold never skips it.
func (d *ScratchDB) AggregateFor(table string, sv ScopeValue, nowMillis int64, op, field string) (int64, AggStatus) {
	return foldScopedRows(d.RowsFor(table, sv, nowMillis), op, field)
}

// foldScopedRows is the shared in-memory aggregate fold. It returns AggEmpty
// for no rows — and for an all-absent field, the record-surface arc I4 §3.6
// aggregate skip: a nullable field's omitted key is NOT a value, so the fold
// skips the row entirely (SUM skipping absent is honest — this is the one
// place the three-valued trap would otherwise sneak back in), while a PRESENT
// non-Int field still refuses AggBadField. The `avg` divisor is the folded
// count — the number of rows whose field is present — never len(rows).
// Iteration order is irrelevant to the result; the arithmetic is exact and
// deterministic.
func foldScopedRows(rows []*RowValue, op, field string) (int64, AggStatus) {
	var total int64
	var best int64
	count := 0
	for _, row := range rows {
		v, present := row.Fields[field]
		if !present {
			// The skip-absent: the key's omission is the field's absence, not
			// a type error — skip the row, never fold a missing value.
			continue
		}
		iv, ok := v.(IntValue)
		if !ok {
			return 0, AggBadField
		}
		n := int64(iv)
		if count == 0 || (op == "min" && n < best) || (op == "max" && n > best) {
			best = n
		}
		total = int64(uint64(total) + uint64(n))
		count++
	}
	if count == 0 {
		return 0, AggEmpty
	}
	switch op {
	case "sum":
		return total, AggValue
	case "avg":
		return total / int64(count), AggValue
	case "min", "max":
		return best, AggValue
	}
	return 0, AggBadField
}

// RowFor returns one in-scope row, or false. Out-of-range, out-of-scope,
// expired, and deleted are deliberately the same answer.
func (d *ScratchDB) RowFor(table string, sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, row := range d.rowsForLocked(table, sv) {
		if rowID, ok := rowInt(row, "id"); ok && rowID == id {
			return row, true
		}
	}
	return nil, false
}

// UpdateFor merges an in-scope row's named fields into the stored row. A read
// scope, an expired scope, an out-of-scope id, or an identity-column change
// returns false.
//
// The visibility check and the merge run under ONE write lock, so a
// concurrent delete can never slip between the check and the write: the
// scoped write is atomic against the overlay.
func (d *ScratchDB) UpdateFor(table string, sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.rowForLocked(table, sv, id); !ok {
		return nil, false
	}
	return d.updateLocked(table, id, row)
}

// InsertFor adds a NEW row owned by the scope's identity. The store stamps the
// identity columns from the scope — owner, org, and a freshly assigned id —
// never from the request, so an inserted row is always the scope's own. A read
// scope, an expired scope, or a nil row returns false. COPY-ON-BOUNDARY: the
// stored overlay holds a deep copy of every field value, and the return value
// is a second clone.
//
// created_at is stamped at demoEpoch so a `rows_since` lookback includes the
// new row (R2): the store's logical clock is demoEpoch + request steps, and a
// just-inserted row must be visible to a zero-offset lookback.
func (d *ScratchDB) InsertFor(table string, sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.insertLocked(table, sv, row)
}

// insertLocked is the lock-free half of InsertFor. The caller holds d.mu and
// has already established the write guard (write scope, live scope); a nil or
// unknown table returns false exactly as the guarded InsertFor does.
func (d *ScratchDB) insertLocked(table string, sv ScopeValue, row *RowValue) (*RowValue, bool) {
	t := d.tables[table]
	if t == nil {
		return nil, false
	}
	t.count++
	newID := t.count
	stored := &RowValue{Fields: make(map[string]Value, len(row.Fields))}
	for k, v := range row.Fields {
		stored.Fields[k] = cloneValue(v)
	}
	stored.Fields["owner"] = AtomValue("." + sv.User)
	stored.Fields["org"] = AtomValue("." + sv.Org)
	stored.Fields["id"] = IntValue(newID)
	t.overrides[newID] = stored
	t.createdAt[newID] = demoEpoch.UnixMilli()
	return d.wrapSecrets(table, cloneRow(stored)), true
}

// BulkInsertFor inserts a LIST of records as ONE call (record-surface arc I3,
// design-record-surface §2): the collections form of InsertFor, all-or-
// nothing per call (ruling 2). The sandbox has no per-record failure a
// pre-validated list can hit, so the call is trivially atomic: every record
// is checked (nil) BEFORE any insert, then the list inserts under ONE write
// lock — a half-applied batch is unreachable by construction. The stamps are
// insertLocked's exactly (identity columns from the scope, fresh ids in
// order, COPY-ON-BOUNDARY), so a one-element list is byte-identical with the
// single-row path — the degenerate case is not a second idiom.
func (d *ScratchDB) BulkInsertFor(table string, sv ScopeValue, nowMillis int64, rows []*RowValue) ([]*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	if len(rows) == 0 {
		return []*RowValue{}, true
	}
	for _, row := range rows {
		if row == nil {
			return nil, false
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]*RowValue, 0, len(rows))
	for _, row := range rows {
		inserted, ok := d.insertLocked(table, sv, row)
		if !ok {
			// Unreachable after the pre-validation above (the nil check and
			// the write guard are the only InsertFor failures) — the
			// fail-closed shape stays: a store that cannot complete the
			// call reports the whole call failed.
			return nil, false
		}
		out = append(out, inserted)
	}
	return out, true
}

// DeleteFor removes an in-scope row. The same denials as UpdateFor apply.
// The visibility check and the delete run under ONE write lock, so the
// scoped delete is atomic against the overlay.
func (d *ScratchDB) DeleteFor(table string, sv ScopeValue, nowMillis int64, id int64) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.rowForLocked(table, sv, id); !ok {
		return false
	}
	return d.deleteLocked(table, id)
}

// rowForLocked is the lock-free half of RowFor. The caller holds d.mu (read
// or write).
func (d *ScratchDB) rowForLocked(table string, sv ScopeValue, id int64) (*RowValue, bool) {
	for _, row := range d.rowsForLocked(table, sv) {
		if rowID, ok := rowInt(row, "id"); ok && rowID == id {
			return row, true
		}
	}
	return nil, false
}

// keysOf reports a materialized table's declared natural-key field names, in
// declaration order (nil for a table with no registered schema — the
// DemoTable fixtures are keyless; the keyed verbs answer the honest miss).
func (d *ScratchDB) keysOf(table string) []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.keys[table]
}

// keyMatchesLocked reports whether one row carries exactly the request key:
// every field in the key RowValue's Fields equals the row's field value.
// The caller holds d.mu (read or write); the key map is the caller's own
// (never retained — COPY-ON-BOUNDARY).
func keyMatchesLocked(row *RowValue, key *RowValue) bool {
	if row == nil || key == nil || len(key.Fields) == 0 {
		return false
	}
	for name, want := range key.Fields {
		got, ok := row.Fields[name]
		if !ok || got != want {
			return false
		}
	}
	return true
}

// UpsertFor inserts OR REPLACES ALL FIELDS by the table's declared natural
// key (record-surface arc I2, design-record-surface §4.3). The store resolves
// the key fields from its registry, then — under ONE write lock, so the
// lookup and the write are atomic against the overlay:
//
//   - the key exists on an IN-SCOPE row: that row's own fields are replaced
//     WHOLESALE by the request row's (REPLACE, never merge — the record is
//     what the source says now; a field the source dropped is dropped), and
//     the identity columns (id/owner/org) and created_at stay the row's own;
//   - the key exists only on an OUT-OF-SCOPE row: false (denied) — the key
//     is a within-scope selector and a foreign-org key can never be replaced
//     or duplicated beside;
//   - the key is absent: a fresh insert, stamped with the scope's identity
//     and a fresh id exactly as InsertFor does.
//
// A read scope, an expired scope, a nil row, or a keyless table returns
// false. A key row whose Fields carry an undeclared name matches nothing
// (the belt behind the checker and the child's validate).
func (d *ScratchDB) UpsertFor(table string, sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	keys := d.keys[table]
	if len(keys) == 0 {
		return nil, false
	}
	key := &RowValue{Fields: make(map[string]Value, len(keys))}
	for _, name := range keys {
		v, ok := row.Fields[name]
		if !ok {
			// The record does not carry its own key: the checker demands it
			// (a key field is required), so this is a malformed write —
			// denied, never a keyless insert.
			return nil, false
		}
		key.Fields[name] = v
	}
	// Scan the WHOLE live table for the key: uniqueness is table-wide (the
	// child's UNIQUE expression index knows no scope), so the honest answer
	// distinguishes replace (in-scope) from denial (out-of-scope).
	for id := int64(1); id <= d.tableCountLocked(table); id++ {
		if !d.rowLiveLocked(table, id) {
			continue
		}
		candidate := d.rowLocked(table, id)
		if !keyMatchesLocked(candidate, key) {
			continue
		}
		if !scopeVisible(sv, candidate) {
			return nil, false
		}
		// REPLACE-ALL: the request row's fields become the record's own
		// fields; the identity columns and created_at are the row's own.
		stored := &RowValue{Fields: make(map[string]Value, len(row.Fields))}
		for k, v := range row.Fields {
			switch k {
			case "id", "owner", "org":
				continue
			}
			stored.Fields[k] = cloneValue(v)
		}
		for _, identity := range []string{"id", "owner", "org"} {
			stored.Fields[identity] = cloneValue(candidate.Fields[identity])
		}
		d.tables[table].overrides[id] = stored
		return d.wrapSecrets(table, cloneRow(stored)), true
	}
	// Absent key: a fresh insert, InsertFor's exact shape (insertLocked —
	// the same locked half BulkInsertFor rides).
	inserted, ok := d.insertLocked(table, sv, row)
	if !ok {
		return nil, false
	}
	return inserted, true
}

// RowForKey returns the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, the keyed READ — the owner's
// flag ruling 1). Expired, keyless, out-of-scope, and absent are
// deliberately the same answer: the scope is never an existence oracle.
// The returned row is a copy (COPY-ON-BOUNDARY).
func (d *ScratchDB) RowForKey(table string, sv ScopeValue, nowMillis int64, key *RowValue) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	keys := d.keys[table]
	if len(keys) == 0 {
		return nil, false
	}
	for _, row := range d.rowsForLocked(table, sv) {
		if keyMatchesLocked(row, key) {
			return row, true
		}
	}
	return nil, false
}

// DeleteForKey removes the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, §4.4). The visibility check
// and the delete run under ONE write lock, so the scoped keyed delete is
// atomic against the overlay. An absent key affects zero rows and answers
// false — the same shape as an out-of-scope key (no existence oracle).
func (d *ScratchDB) DeleteForKey(table string, sv ScopeValue, nowMillis int64, key *RowValue) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	keys := d.keys[table]
	if len(keys) == 0 {
		return false
	}
	for _, row := range d.rowsForLocked(table, sv) {
		if keyMatchesLocked(row, key) {
			id, ok := rowInt(row, "id")
			if !ok {
				return false
			}
			return d.deleteLocked(table, id)
		}
	}
	return false
}

// tableCountLocked returns a materialized table's id ceiling (the scan bound
// the key walk uses). The caller holds d.mu (read or write).
func (d *ScratchDB) tableCountLocked(table string) int64 {
	t := d.tables[table]
	if t == nil {
		return 0
	}
	return t.count
}

var scratchNames = []string{
	"Ada", "Babbage", "Curie", "Dijkstra", "Euler", "Feynman",
	"Grace", "Hopper", "Lovelace", "Noether", "Ritchie", "Turing",
}

var scratchTags = []string{".alpha", ".beta", ".gamma", ".delta"}

// mix is the splitmix64 finalizer. It is a fixed integer permutation, so row
// generation is deterministic across platforms and Go versions; no library RNG
// state is involved.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
