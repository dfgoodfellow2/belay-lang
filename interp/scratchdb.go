package interp

// ScratchDB is the gym's synthetic database: a fixed number of rows whose every
// value is a pure function of (seed, id, field). Same seed means identical rows
// on every platform and every run; a different seed means different values.
//
// M36b adds the deterministic OWNERSHIP map the IDOR fixtures exercise. The map
// is fixed by id (not seed-derived), so two runs with different seeds still
// agree on who owns row 5. Rows 1-4 belong to s1 (school sch1), 5-8 to s2
// (school sch1), and 9-10 to s2 (school sch2); an admin scope sees all rows.
// The `owner` and `school` fields are pinned keys, not user-visible columns a
// scoped update may change (the provider guard is the write path).
type ScratchDB struct {
	seed  uint64
	count int64
	// deleted and overrides are the small mutation overlay: the seeded value is
	// always reproducible, and a scoped write records a delta here.
	deleted   map[int64]bool
	overrides map[int64]*RowValue
	// createdAt is the store-maintained creation stamp (R2), keyed by row id. The
	// gym's ScratchDB is deterministic, so the stamp is a fixed logical spread
	// from demoEpoch (never wall time): rows 1..N are created 20 days apart,
	// newest first, so a lookback window selects a stable prefix.
	createdAt map[int64]int64
}

// ScratchRows is the number of rows in the demo database. row(id) accepts ids
// in [1, ScratchRows]; count() reports this value.
const ScratchRows = 10

// NewScratchDB builds the deterministic row set for seed. The rows are
// generated eagerly so determinism does not depend on evaluation order.
func NewScratchDB(seed int64) *ScratchDB {
	d := &ScratchDB{
		seed:      uint64(seed),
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
		d.createdAt[id] = base - (id-1)*20*dayMillis
	}
	return d
}

var scratchNames = []string{
	"Ada", "Babbage", "Curie", "Dijkstra", "Euler", "Feynman",
	"Grace", "Hopper", "Lovelace", "Noether", "Ritchie", "Turing",
}

var scratchTags = []string{".alpha", ".beta", ".gamma", ".delta"}

// OwnerSchool returns the fixed owner and school for a row id. It is the
// deterministic IDOR map: s1 owns 1-4, s2 owns 5-10, school sch1 covers 1-8,
// school sch2 covers 9-10. Out-of-range ids are unowned.
func OwnerSchool(id int64) (owner, school string) {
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

// Count returns the number of live rows.
func (d *ScratchDB) Count() int64 {
	var n int64
	for id := int64(1); id <= d.count; id++ {
		if !d.deleted[id] {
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
func (d *ScratchDB) Row(id int64) (*RowValue, bool) {
	if d.deleted[id] {
		return nil, false
	}
	if row, ok := d.overrides[id]; ok {
		return cloneRow(row), true
	}
	if id < 1 || id > d.count {
		return nil, false
	}
	n := uint64(id)
	name := scratchNames[(mix(d.seed^n^0x6e616d65)>>33)%uint64(len(scratchNames))]
	tag := scratchTags[(mix(d.seed^n^0x746167)>>33)%uint64(len(scratchTags))]
	value := int64(mix(d.seed^n^0x76616c75) % 1000)
	owner, school := OwnerSchool(id)
	return cloneRow(&RowValue{Fields: map[string]Value{
		"id":     IntValue(id),
		"name":   StringValue(name),
		"tag":    AtomValue(tag),
		"value":  IntValue(value),
		"owner":  AtomValue("." + owner),
		"school": AtomValue("." + school),
	}}), true
}

// Rows returns every live row in id order.
func (d *ScratchDB) Rows() []*RowValue {
	out := make([]*RowValue, 0, d.count)
	for id := int64(1); id <= d.count; id++ {
		row, ok := d.Row(id)
		if !ok {
			continue
		}
		out = append(out, row)
	}
	return out
}

// Update MERGES a row's named fields into the stored row and returns the merged
// result. A field the request does not name keeps its stored value, so a
// partial update can never silently drop `tag`/`value`. The provider pins the
// identity columns: an update that tries to change `owner` or `school` reports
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
func (d *ScratchDB) Update(id int64, row *RowValue) (*RowValue, bool) {
	if id < 1 || id > d.count || d.deleted[id] {
		return nil, false
	}
	base, ok := d.Row(id)
	if !ok {
		return nil, false
	}
	owner, school := OwnerSchool(id)
	for _, key := range []string{"owner", "school"} {
		if got, ok := row.Fields[key]; ok {
			want := AtomValue("." + owner)
			if key == "school" {
				want = AtomValue("." + school)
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
	d.overrides[id] = stored
	return cloneRow(stored), true
}

// Delete removes a row from the live set.
func (d *ScratchDB) Delete(id int64) bool {
	if id < 1 || id > d.count || d.deleted[id] {
		return false
	}
	d.deleted[id] = true
	delete(d.overrides, id)
	return true
}

// RowsFor returns the rows a scope may see, in id order. It implements the
// RowStore seam: expiry and the owner/school filter live here so every backend
// answers the scoped verbs identically.
func (d *ScratchDB) RowsFor(sv ScopeValue, nowMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	all := d.Rows()
	out := make([]*RowValue, 0, len(all))
	for _, row := range all {
		if scopeVisible(sv, row) {
			out = append(out, row)
		}
	}
	return out
}

// CountFor returns the number of rows a scope may see.
func (d *ScratchDB) CountFor(sv ScopeValue, nowMillis int64) int64 {
	return int64(len(d.RowsFor(sv, nowMillis)))
}

// RowsSince returns the scope's visible rows whose store-stamped created_at is
// >= sinceMillis (R2). It is RowsFor's set with one lower time bound, so the
// scope predicate (owner/school/expiry) is preserved exactly.
func (d *ScratchDB) RowsSince(sv ScopeValue, nowMillis, sinceMillis int64) []*RowValue {
	rows := d.RowsFor(sv, nowMillis)
	out := make([]*RowValue, 0, len(rows))
	for _, row := range rows {
		id, ok := row.Fields["id"].(IntValue)
		if !ok {
			continue
		}
		if d.createdAt[int64(id)] >= sinceMillis {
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
func (d *ScratchDB) AggregateFor(sv ScopeValue, nowMillis int64, op, field string) (int64, AggStatus) {
	return foldScopedRows(d.RowsFor(sv, nowMillis), op, field)
}

// foldScopedRows is the shared in-memory aggregate fold. It returns AggEmpty
// for no rows and AggBadField when any row lacks an Int field. Iteration order
// is irrelevant to the result; the arithmetic is exact and deterministic.
func foldScopedRows(rows []*RowValue, op, field string) (int64, AggStatus) {
	if len(rows) == 0 {
		return 0, AggEmpty
	}
	var total int64
	var best int64
	for i, row := range rows {
		n, ok := rowInt(row, field)
		if !ok {
			return 0, AggBadField
		}
		if i == 0 || (op == "min" && n < best) || (op == "max" && n > best) {
			best = n
		}
		total = int64(uint64(total) + uint64(n))
	}
	switch op {
	case "sum":
		return total, AggValue
	case "avg":
		return total / int64(len(rows)), AggValue
	case "min", "max":
		return best, AggValue
	}
	return 0, AggBadField
}

// RowFor returns one in-scope row, or false. Out-of-range, out-of-scope,
// expired, and deleted are deliberately the same answer.
func (d *ScratchDB) RowFor(sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	for _, row := range d.RowsFor(sv, nowMillis) {
		if rowID, ok := rowInt(row, "id"); ok && rowID == id {
			return row, true
		}
	}
	return nil, false
}

// UpdateFor merges an in-scope row's named fields into the stored row. A read
// scope, an expired scope, an out-of-scope id, or an identity-column change
// returns false.
func (d *ScratchDB) UpdateFor(sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	if _, ok := d.RowFor(sv, nowMillis, id); !ok {
		return nil, false
	}
	return d.Update(id, row)
}

// InsertFor adds a NEW row owned by the scope's identity. The store stamps the
// identity columns from the scope — owner, school, and a freshly assigned id —
// never from the request, so an inserted row is always the scope's own. A read
// scope, an expired scope, or a nil row returns false. COPY-ON-BOUNDARY: the
// stored overlay holds a deep copy of every field value, and the return value
// is a second clone.
//
// created_at is stamped at demoEpoch so a `rows_since` lookback includes the
// new row (R2): the store's logical clock is demoEpoch + request steps, and a
// just-inserted row must be visible to a zero-offset lookback.
func (d *ScratchDB) InsertFor(sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	d.count++
	newID := d.count
	stored := &RowValue{Fields: make(map[string]Value, len(row.Fields))}
	for k, v := range row.Fields {
		stored.Fields[k] = cloneValue(v)
	}
	stored.Fields["owner"] = AtomValue("." + sv.User)
	stored.Fields["school"] = AtomValue("." + sv.School)
	stored.Fields["id"] = IntValue(newID)
	d.overrides[newID] = stored
	d.createdAt[newID] = demoEpoch.UnixMilli()
	return cloneRow(stored), true
}

// DeleteFor removes an in-scope row. The same denials as UpdateFor apply.
func (d *ScratchDB) DeleteFor(sv ScopeValue, nowMillis int64, id int64) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	if _, ok := d.RowFor(sv, nowMillis, id); !ok {
		return false
	}
	return d.Delete(id)
}

// mix is the splitmix64 finalizer. It is a fixed integer permutation, so row
// generation is deterministic across platforms and Go versions; no library RNG
// state is involved.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
