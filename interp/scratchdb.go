package interp

// ScratchDB is the gym's synthetic database: a fixed number of rows whose every
// field is a pure function of (seed, id, field). Same seed means identical
// rows on every platform and every run; a different seed means different rows.
// There is no schema inspection yet: v0 rows use generic column names
// (id, name, tag, value). Schema-derived generators are the session-35
// refinement and are documented as future work, not pretended here.
type ScratchDB struct {
	seed  uint64
	count int64
}

// ScratchRows is the number of rows in the demo database. row(id) accepts ids
// in [1, ScratchRows]; count() reports this value.
const ScratchRows = 10

// NewScratchDB builds the deterministic row set for seed. The rows are
// generated eagerly so determinism does not depend on evaluation order.
func NewScratchDB(seed int64) *ScratchDB {
	return &ScratchDB{seed: uint64(seed), count: ScratchRows}
}

var scratchNames = []string{
	"Ada", "Babbage", "Curie", "Dijkstra", "Euler", "Feynman",
	"Grace", "Hopper", "Lovelace", "Noether", "Ritchie", "Turing",
}

var scratchTags = []string{".alpha", ".beta", ".gamma", ".delta"}

// Count returns the number of rows.
func (d *ScratchDB) Count() int64 { return d.count }

// Row returns the deterministic row for id, or false when id is outside
// [1, ScratchRows].
func (d *ScratchDB) Row(id int64) (*RowValue, bool) {
	if id < 1 || id > d.count {
		return nil, false
	}
	n := uint64(id)
	name := scratchNames[(mix(d.seed^n^0x6e616d65)>>33)%uint64(len(scratchNames))]
	tag := scratchTags[(mix(d.seed^n^0x746167)>>33)%uint64(len(scratchTags))]
	value := int64(mix(d.seed^n^0x76616c75) % 1000)
	return &RowValue{Fields: map[string]Value{
		"id":    IntValue(id),
		"name":  StringValue(name),
		"tag":   AtomValue(tag),
		"value": IntValue(value),
	}}, true
}

// Rows returns every row in id order.
func (d *ScratchDB) Rows() []*RowValue {
	out := make([]*RowValue, 0, d.count)
	for id := int64(1); id <= d.count; id++ {
		row, _ := d.Row(id)
		out = append(out, row)
	}
	return out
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
