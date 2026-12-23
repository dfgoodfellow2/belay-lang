// Package interp is Belay's tree-walking interpreter and demo capability
// runtime (the gym).
//
// The interpreter evaluates the typed body fragment the checker accepts: `let`
// bindings, symbols, string and integer literals, atoms, field selection, calls,
// parentheses, holes, the infix operators `+ - *` and `++` (String
// concatenation), comparisons, `and or implies`, unary `-`, and `when`.
// Bodies compose work through calls: a
// capability method (`student_db.row(id)`) or another function in the same
// file. Claims have the same operator vocabulary but a separate, unchanged
// grammar; operators in bodies exist because a self-hosted kernel needs
// arithmetic and control flow (session 41).
//
// Integer arithmetic is 64-bit and wraps, matching Go's signed semantics and
// the C backend's deliberate uint64 wrapping. Operands are evaluated left to
// right and never short-circuit, so both runtimes charge identical fuel and
// produce identical output. Division and modulo stay deferred until their
// semantics are pinned (Go truncates; SMT `div` is Euclidean).
//
// The gym is the demo capability profile from the design note (session 21,
// "same world, less permissions"): a virtual in-memory fs, a seeded
// deterministic ScratchDb, a logical clock seeded to a fixed demo epoch,
// seeded randomness, a print sink, and an append-only audit log. Net is NONE
// and foreigns are absent; both produce structured runtime errors that point
// at the sandboxed M5 harness.
//
// Totality is a language guarantee in principle. The interpreter still counts
// every evaluation step against a hard fuel budget, because an interpreter
// bug or a pathological composite must never hang a run. Exceeding the budget
// is E_FUEL, never a silent truncation.
package interp

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// Value is a runtime value in the gym. The set is deliberately small: Int,
// String, Atom, Bool, Row, FsNode, AuditEntry, List, Unit, and a capability
// handle supplied by the gym.
type Value interface{ isValue() }

// cloneValue is the interpreter's copy-on-boundary primitive (memory-arc
// milestone ①). The runtime NEVER retains a program-owned pointer, and it never
// hands one out: every retention site (the ScratchDB overlay, a channel buffer,
// a parked rendezvous, a spawned task's argument list) stores or returns a
// clone built here instead.
//
// The copy is structural and complete for the aggregate values: a Row/Record
// field table, an enum's payloads, a List's elements, a Map's keys and values,
// and an audit entry's event are all copied. Scalars (Int, String, Atom, Bool,
// Unit) are immutable Go values and are returned as-is; FsNode and the sealed
// identity values are flat structs over immutable strings; capability, channel,
// and task values are identity handles, and copying one aliases the same
// capability/channel/task deliberately (that is their value semantics).
//
// This is what lets region memory be freed without the runtime noticing: after
// free_region, no retained state can point into the freed region, because the
// state was copied when it crossed the boundary.
func cloneValue(v Value) Value {
	switch x := v.(type) {
	case nil:
		return nil
	case *RowValue:
		if x == nil {
			return (*RowValue)(nil)
		}
		fields := make(map[string]Value, len(x.Fields))
		for k, f := range x.Fields {
			fields[k] = cloneValue(f)
		}
		return &RowValue{Fields: fields, Table: x.Table}
	case *RecordValue:
		if x == nil {
			return (*RecordValue)(nil)
		}
		fields := make(map[string]Value, len(x.Fields))
		for k, f := range x.Fields {
			fields[k] = cloneValue(f)
		}
		var order []string
		if x.Order != nil {
			order = append([]string(nil), x.Order...)
		}
		return &RecordValue{Type: x.Type, Order: order, Fields: fields}
	case EnumValue:
		var payload Value
		if x.Payload != nil {
			payload = cloneValue(x.Payload)
		}
		var payloads []Value
		if x.Payloads != nil {
			payloads = make([]Value, len(x.Payloads))
			for i, p := range x.Payloads {
				payloads[i] = cloneValue(p)
			}
		}
		return EnumValue{Type: x.Type, Case: x.Case, Payload: payload, Payloads: payloads}
	case ListValue:
		if x == nil {
			return ListValue(nil)
		}
		out := make(ListValue, len(x))
		for i, item := range x {
			out[i] = cloneValue(item)
		}
		return out
	case SetValue:
		if x == nil {
			return SetValue(nil)
		}
		out := make(SetValue, len(x))
		for i, e := range x {
			out[i] = MapEntryValue{Key: cloneValue(e.Key), Value: UnitValue{}}
		}
		return out
	case MapValue:
		if x == nil {
			return MapValue(nil)
		}
		out := make(MapValue, len(x))
		for i, e := range x {
			out[i] = MapEntryValue{Key: cloneValue(e.Key), Value: cloneValue(e.Value)}
		}
		return out
	case AuditEntryValue:
		return AuditEntryValue{Seq: x.Seq, Event: cloneValue(x.Event)}
	case RegionValue:
		// A region value crossing a retention boundary (a checker bypass) is
		// cloned so the runtime never aliases region memory; the region id is
		// kept so the liveness belt can still name the region. This is the
		// copy-on-boundary rule applied to the arena pool.
		return RegionValue{ID: x.ID, Inner: cloneValue(x.Inner)}
	default:
		// Immutable scalars, flat structs over immutable strings, and identity
		// handles. None of these can alias program-owned aggregate memory.
		return v
	}
}

// cloneRow is cloneValue narrowed to the row type the RowStore seam speaks.
func cloneRow(row *RowValue) *RowValue {
	if row == nil {
		return nil
	}
	return cloneValue(row).(*RowValue)
}

// IntValue is a 64-bit signed integer.
type IntValue int64

// DecimalValue is an NT-1 scaled decimal: N / 10^Scale, Int-backed. The scale
// is a static type fact the runtime carries so arithmetic/rendering are exact;
// the wire encoding is the scaled Int (the existing Int shape).
type DecimalValue struct {
	N     int64
	Scale int
}

// IntervalValue is an NT-2 honest enclosure: two same-scale Decimals, Lo <= Hi.
// It is not wire-bindable (intervals are for computation, not events); it exists
// so a computed value carries a guaranteed containment (the tier's invariant).
type IntervalValue struct {
	Lo DecimalValue
	Hi DecimalValue
}

// StringValue is a Belay string.
type StringValue string

// AtomValue is a dotted atom literal such as `.report_read`. The leading dot
// is retained, matching AtomExpr.Name.
type AtomValue string

// BoolValue is true or false. Bodies build booleans with comparisons
// (`== != < <=`) and combine them with `and`, `or`, and `implies`; a capability
// such as `fs.exists` may also return one.
type BoolValue bool

// UnitValue is the value of a body with no return expression and of effects
// that produce no data.
type UnitValue struct{}

// RowValue is one synthetic ScratchDb row: a field table keyed by name. The
// `id` field is always present; the rest are v0 generic columns.
//
// Table is the declared `rows` schema the construction resolved against,
// lowercased, stamped by evalRowsConstruction (storage-generalization I3):
// `db.insert_for(p, Notes(title: ...))` derives its table from the row's tag,
// so the insert addresses exactly the table the declaration named. A
// hand-built RowValue carries no Table; the verb then resolves the selector
// the ordinary way (the scope's binding, or the single declared schema).
type RowValue struct {
	Fields map[string]Value
	Table  string
}

// FsNodeValue is one file in the virtual scratch filesystem. Bytes is derived
// from Content, so a write can report both.
type FsNodeValue struct {
	Path    string
	Content string
}

// AuditEntryValue is one entry in the demo audit log.
type AuditEntryValue struct {
	Seq   int64
	Event Value // AtomValue or StringValue
}

// ListValue is an ordered sequence. The design value model did not list a list,
// but a queryable audit log (`entries()`) and a rows listing (`rows()`) need
// one; it renders as `[...]`.
type ListValue []Value

// MapEntryValue is one key/value pair of a MapValue.
type MapEntryValue struct {
	Key   Value
	Value Value
}

// MapValue is a sorted-key map. The slice IS the order — sorted by key, so
// canonical rendering is content-shaped: the same content produces the same
// bytes regardless of construction history. `set` inserts at the sorted
// position (or updates a duplicate in place); `keys()`/`values()` and iteration
// follow the key order. Deterministic iteration is a design pillar, so there is
// no hashing order to disagree with the C runtime.
type MapValue []MapEntryValue

// SetValue is R3b: an insertion-ordered set, backed by the SAME association
// list as MapValue (each element is a key with a Unit value). One backing, two
// names — a Set is a view over the map machinery.
type SetValue MapValue

// RecordValue is an instance of a user-declared struct (M14b). Order preserves
// declaration order for canonical rendering; Fields is the memberwise value
// table. Struct values are immutable: an update produces a new RecordValue.
type RecordValue struct {
	Type   string
	Order  []string
	Fields map[string]Value
}

// EnumValue is a tagged sum value (M14b): the declaration name, the case, and
// the payload for a payload case. Nullary cases have Payload nil.
//
// Payloads holds every payload in declaration order (T-2 multi-payload cases,
// e.g. `Reply.created(value, location)`). Payload stays as the first payload so
// single-payload values built before T-2 and most consumers are unchanged;
// PayloadValues is the one accessor.
type EnumValue struct {
	Type     string
	Case     string
	Payload  Value
	Payloads []Value
}

// PayloadValues returns the case's payloads in declaration order. A nullary
// case returns nil. A value with only the legacy Payload field set reports that
// one payload.
func (e EnumValue) PayloadValues() []Value {
	if len(e.Payloads) > 0 {
		return e.Payloads
	}
	if e.Payload != nil {
		return []Value{e.Payload}
	}
	return nil
}

// CapValue wraps a capability handle supplied by the gym. Capability values
// are called, not inspected; the handle carries the method table used for
// dispatch and did-you-mean diagnostics.
type CapValue struct {
	Cap Capability
}

// ChanValue is a channel handle (M27). It carries only an identity: the
// buffered values live in the owning Gym's channel store, keyed by ID. Copying
// a channel value therefore aliases the same channel, which is the intended
// semantics (a channel is a shared rendezvous point, not a value snapshot).
// Rendering shows the identity so a diagnostic can name which channel failed.
type ChanValue struct {
	ID int64
}

// TaskValue is a spawned-task handle (M28a). Like a channel handle it carries
// only an identity: the task's lifecycle and its blocked/resumable state live
// in the run's scheduler table, keyed by ID. Copying the handle aliases the
// same task, which is the intended semantics of a join handle.
type TaskValue struct {
	ID int64
}

// ArenaValue is the sealed handle `arena.new(quota)` returns (M-arc②). It is
// the region's identity: a witness naming one region in the run's registry,
// not a strategy object. It carries the monotonic region id and the owning gym
// (which holds the quota, used bytes, liveness, and both sites). There is no
// literal and no constructor; app code cannot mint one.
type ArenaValue struct {
	ID uint32
	g  *Gym
}

// RegionValue is a region-owned value as it sits in a local between
// `a.copy(v)` and the read that consumes it. Every symbol read unwraps it after
// the registry's liveness check, so a use after `free_region` is a loud
// E_REGION_DEAD rather than an aliased Go value. The inner value is a deep
// clone, so it is safe to hand out once the region is proven live.
type RegionValue struct {
	ID    uint32
	Inner Value
}

// RegionBufValue is the opaque, non-indexable buffer `a.alloc(sz)` returns
// (M-arc②). Application code cannot index it, do pointer arithmetic on it, or
// turn it into bytes; it exists so the allocation primitive and its quota
// check are real, while `a.copy(v)` is the typed front door most code uses.
type RegionBufValue struct {
	ID   uint32
	Size int64
}

func (IntValue) isValue()        {}
func (DecimalValue) isValue()    {}
func (IntervalValue) isValue()   {}
func (StringValue) isValue()     {}
func (AtomValue) isValue()       {}
func (BoolValue) isValue()       {}
func (UnitValue) isValue()       {}
func (*RowValue) isValue()       {}
func (*RecordValue) isValue()    {}
func (EnumValue) isValue()       {}
func (FsNodeValue) isValue()     {}
func (AuditEntryValue) isValue() {}
func (ListValue) isValue()       {}
func (MapValue) isValue()        {}
func (SetValue) isValue()        {}
func (CapValue) isValue()        {}
func (ChanValue) isValue()       {}
func (TaskValue) isValue()       {}
func (ArenaValue) isValue()      {}
func (RegionValue) isValue()     {}
func (RegionBufValue) isValue()  {}
func (PrincipalValue) isValue()  {}
func (ScopeValue) isValue()      {}

// PrincipalValue is the M36a/M36b proof value bound to a `Principal<Role>`
// parameter. The gym mints it only at the harness boundary and the Identity
// capability; app code has no constructor. It carries the role, the seeded user
// id, the user's org (for a teacher scope), the CSRF write bit, and the
// session expiry the runtime checks at every identity-bound call.
type PrincipalValue struct {
	Role      string
	User      string
	Org       string
	Write     bool
	ExpiresAt int64
}

// ScopeValue is the M36b derived row view. It is produced by `db.scoped(p)`
// (table-unbound: the table resolves at the verb from the program's declared
// schemas) and by the table-scoped mint `Notes.scoped(p)` (storage-generalization
// I2: the handle carries its table the way the MAC'd claim attests it). It is
// request-scoped: it is not a capability, not storable, and not returnable. It
// carries the filter inputs (owner/org) from the principal, never from the
// request. An empty Table is the unbound shape; a non-empty one is the
// lowercased table name the store resolves against.
type ScopeValue struct {
	Scope     string
	Role      string
	User      string
	Org       string
	Write     bool
	ExpiresAt int64
	Table     string
}

// SessionValue is the M36a session typestate value. `State` is the role name
// (`Guest` before login) and `ID` is the gym's server-side handle. The token is
// never carried in the value: the store owns it, exactly as the audited core
// owns a cookie in production. The full write bit and CSRF transition land in
// M36b.
type SessionValue struct {
	ID    int64
	State string
	Role  string
	User  string
	Write bool
	// AP-1: the session record. Lineage groups rotated descendants (revoke-by-
	// lineage kills all); CreatedAt is the mint instant; IdleExpiresAt is the
	// sliding idle TTL (refreshed on activity); ExpiresAt is the fixed absolute
	// TTL; Device carries the remember-device/profile tag.
	Lineage       int64
	CreatedAt     int64
	IdleExpiresAt int64
	Device        string
	ExpiresAt     int64
	// Token is the opaque production session handle (M36c). The gym leaves it
	// empty: its store is in-process and keyed by ID. The AuthCore backend
	// carries the HMAC-signed token the audited foreign validates. Render never
	// displays it, and app code cannot read it: a Session is opaque.
	Token string
}

func (SessionValue) isValue() {}

// Capability is one gym-provided capability object. Methods returns the
// canonical method list for unknown-method diagnostics; Call dispatches one
// method invocation and reports a structured runtime error at the call site.
//
// Call takes the running interpreter as its first parameter (the B1 fix of the
// concurrency arc, §9.1): the scheduler's pump — pumpUntil/runTask/spawnTask/
// pollTask — lives on *Interp, and the interpreter whose pump runs tasks is
// per-request under a concurrent serve. The gym holds no back-pointer: the
// dispatch site threads the calling request's interpreter through every
// capability call, so a spawned task always pumps through the interpreter it
// was spawned from, never another request's.
type Capability interface {
	Name() string
	Methods() []string
	Call(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err)
}

// renderDecimal formats a scaled Int as a fixed-point decimal string.
func renderDecimal(n int64, scale int) string {
	if scale <= 0 {
		return strconv.FormatInt(n, 10)
	}
	neg := n < 0
	var u uint64
	if neg {
		u = uint64(-(n + 1)) + 1
	} else {
		u = uint64(n)
	}
	digits := strconv.FormatUint(u, 10)
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale-len(digits)+1) + digits
	}
	cut := len(digits) - scale
	out := digits[:cut] + "." + digits[cut:]
	if neg {
		out = "-" + out
	}
	return out
}

// Render renders a value canonically for display: strings are quoted, atoms
// keep their dot, rows list fields alphabetically, and lists use brackets.
// This is the form printed for a run's final value and used in diagnostics.
func Render(v Value) string {
	switch x := v.(type) {
	case nil:
		return "<nil>"
	case IntValue:
		return strconv.FormatInt(int64(x), 10)
	case DecimalValue:
		return renderDecimal(x.N, x.Scale)
	case IntervalValue:
		return "[" + renderDecimal(x.Lo.N, x.Lo.Scale) + ", " + renderDecimal(x.Hi.N, x.Hi.Scale) + "]"
	case StringValue:
		return Quote(string(x))
	case AtomValue:
		return string(x)
	case BoolValue:
		if bool(x) {
			return "true"
		}
		return "false"
	case UnitValue:
		return "()"
	case *RowValue:
		return renderRow(x)
	case *RecordValue:
		return renderRecord(x)
	case EnumValue:
		ps := x.PayloadValues()
		if len(ps) == 0 {
			return x.Type + "." + x.Case
		}
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = Render(p)
		}
		return x.Type + "." + x.Case + "(" + strings.Join(parts, ", ") + ")"
	case FsNodeValue:
		return "FsNode{path: " + Quote(x.Path) + ", bytes: " +
			strconv.Itoa(len(x.Content)) + "}"
	case AuditEntryValue:
		return "AuditEntry{seq: " + strconv.FormatInt(x.Seq, 10) +
			", event: " + Render(x.Event) + "}"
	case ListValue:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = Render(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case MapValue:
		if len(x) == 0 {
			return "[:]"
		}
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = Render(e.Key) + ": " + Render(e.Value)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case SetValue:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = Render(e.Key)
		}
		return "Set{" + strings.Join(parts, ", ") + "}"
	case CapValue:
		if x.Cap == nil {
			return "<capability>"
		}
		return "<capability " + x.Cap.Name() + ">"
	case ChanValue:
		return "<chan #" + strconv.FormatInt(x.ID, 10) + ">"
	case TaskValue:
		return "<task #" + strconv.FormatInt(x.ID, 10) + ">"
	case PrincipalValue:
		// Identity is not displayable in the language; the harness's own
		// banner may print the role, but Render never leaks a token because
		// the value does not carry one.
		return "<principal " + x.Role + ">"
	case ScopeValue:
		if x.User == "" {
			return "<scope " + x.Scope + ">"
		}
		return "<scope " + x.Scope + "(" + x.User + ")>"
	case SessionValue:
		return "<session " + x.State + ">"
	case SecretValue:
		// SE-1: the anti-oracle belt. A secret renders as its declared NAME
		// and never the provisioned value — print, diagnostics, and the run's
		// final value all go through here, so there is no display path that
		// can leak a credential.
		return "secret(" + x.Name + ")"
	case ArenaValue:
		return "<arena #" + strconv.FormatUint(uint64(x.ID), 10) + ">"
	case RegionValue:
		return Render(x.Inner)
	case RegionBufValue:
		return "<region-buf #" + strconv.FormatUint(uint64(x.ID), 10) +
			", " + strconv.FormatInt(x.Size, 10) + " bytes>"
	default:
		return "<value>"
	}
}

// RenderJSON renders a value as one JSON document. It is the body encoder for
// JSON routes and for any Reply on a form route (T-2). The encoding is
// deterministic: record fields use declaration order, row fields are sorted,
// map keys follow SORTED key order (the Map semantic, 2026-12-05 — the slice is
// the canonical order), and strings are escaped by encoding/json.
//
// Capability handles, channels, tasks, principals, sessions, and other opaque
// runtime values have no JSON representation; they render as their canonical
// display string, so a JSON route can never emit an unescaped or ambiguous
// body.
func RenderJSON(v Value) string {
	var b strings.Builder
	writeJSONValue(&b, v)
	return b.String()
}

func writeJSONString(b *strings.Builder, s string) {
	data, err := json.Marshal(s)
	if err != nil {
		b.WriteString(`""`)
		return
	}
	b.Write(data)
}

func writeJSONValue(b *strings.Builder, v Value) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case IntValue:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case DecimalValue:
		b.WriteString(renderDecimal(x.N, x.Scale))
	case IntervalValue:
		b.WriteByte('[')
		b.WriteString(renderDecimal(x.Lo.N, x.Lo.Scale))
		b.WriteString(", ")
		b.WriteString(renderDecimal(x.Hi.N, x.Hi.Scale))
		b.WriteByte(']')
	case BoolValue:
		if bool(x) {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case StringValue:
		writeJSONString(b, string(x))
	case AtomValue:
		writeJSONString(b, string(x))
	case UnitValue:
		b.WriteString("null")
	case ListValue:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONValue(b, item)
		}
		b.WriteByte(']')
	case SetValue:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONValue(b, e.Key)
		}
		b.WriteByte(']')
	case MapValue:
		b.WriteByte('{')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, jsonKey(e.Key))
			b.WriteByte(':')
			writeJSONValue(b, e.Value)
		}
		b.WriteByte('}')
	case *RowValue:
		if x == nil {
			b.WriteString("{}")
			return
		}
		keys := make([]string, 0, len(x.Fields))
		for k := range x.Fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, k)
			b.WriteByte(':')
			writeJSONValue(b, x.Fields[k])
		}
		b.WriteByte('}')
	case *RecordValue:
		if x == nil {
			b.WriteString("{}")
			return
		}
		order := x.Order
		if len(order) == 0 {
			order = make([]string, 0, len(x.Fields))
			for k := range x.Fields {
				order = append(order, k)
			}
			sort.Strings(order)
		}
		b.WriteByte('{')
		for i, k := range order {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, k)
			b.WriteByte(':')
			writeJSONValue(b, x.Fields[k])
		}
		b.WriteByte('}')
	case EnumValue:
		// A bare enum value has no natural JSON object shape; its canonical
		// display string is the honest scalar rendering.
		writeJSONString(b, Render(x))
	case RegionValue:
		// A region value unwraps for JSON; the wrapper is a liveness belt, not
		// a distinct JSON shape.
		writeJSONValue(b, x.Inner)
	case SecretValue:
		// SE-1: the anti-oracle belt covers JSON bodies too. A secret
		// serializes as its canonical display string (`secret(<name>)`), so a
		// route body can never leak the provisioned value in JSON.
		writeJSONString(b, Render(x))
	default:
		writeJSONString(b, Render(v))
	}
}

// jsonKey renders a map key as a JSON object key. Belay maps are string-keyed
// in practice; a non-string key keeps its canonical text so output stays
// deterministic rather than silently dropping the entry.
func jsonKey(v Value) string {
	switch x := v.(type) {
	case StringValue:
		return string(x)
	case AtomValue:
		return string(x)
	}
	return Render(v)
}

// Display renders a value for the print capability: a string prints as its raw
// content (no quotes), because printing is for humans; every other value uses
// the canonical Render form.
func Display(v Value) string {
	if s, ok := v.(StringValue); ok {
		return string(s)
	}
	return Render(v)
}

// Quote renders a string as a Belay/C string literal. It is the single quoting
// rule shared by the interpreter and the C runtime (`bel_quote` in
// backend/runtime/runtime.c): printable ASCII passes through, the common
// controls use short escapes, and every other BYTE becomes `\xNN`.
//
// Working byte by byte is deliberate (M10, session-44 decision 4): a Belay
// string is a UTF-8 byte sequence, so a multi-byte character escapes as its
// component bytes (`é` becomes `\xc3\xa9`) instead of a code-point escape.
// That keeps the interpreter and C output byte-identical, which is the parity
// contract the differential suite enforces.
func Quote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\a':
			b.WriteString(`\a`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\v':
			b.WriteString(`\v`)
		default:
			if c >= 0x20 && c < 0x7f {
				b.WriteByte(c)
			} else {
				const hex = "0123456789abcdef"
				b.WriteString(`\x`)
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&0xf])
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// TypeName names a value's runtime type for diagnostics.
func TypeName(v Value) string {
	switch x := v.(type) {
	case IntValue:
		return "Int"
	case DecimalValue:
		return "Decimal"
	case IntervalValue:
		return "Interval"
	case StringValue:
		return "String"
	case AtomValue:
		return "Atom"
	case BoolValue:
		return "Bool"
	case UnitValue:
		return "Unit"
	case *RowValue:
		return "Row"
	case *RecordValue:
		if x == nil {
			return "record"
		}
		return x.Type
	case EnumValue:
		return x.Type
	case FsNodeValue:
		return "FsNode"
	case AuditEntryValue:
		return "AuditEntry"
	case ListValue:
		return "List"
	case MapValue:
		return "Map"
	case SetValue:
		return "Set"
	case CapValue:
		return "Capability"
	case ChanValue:
		return "chan"
	case TaskValue:
		return "task"
	case PrincipalValue:
		return "Principal"
	case ScopeValue:
		return "DbScope"
	case SessionValue:
		return "Session"
	case ArenaValue:
		return "Arena"
	case RegionValue:
		return TypeName(x.Inner)
	case RegionBufValue:
		return "RegionBuf"
	default:
		return "value"
	}
}

func renderRow(r *RowValue) string {
	if r == nil {
		return "Row{}"
	}
	keys := make([]string, 0, len(r.Fields))
	for k := range r.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+Render(r.Fields[k]))
	}
	return "Row{" + strings.Join(parts, ", ") + "}"
}

// renderRecord renders a struct in DECLARATION order (Order), which is the
// fixed-shape convention and the same order the C runtime prints.
func renderRecord(r *RecordValue) string {
	if r == nil {
		return "<record>"
	}
	parts := make([]string, 0, len(r.Order))
	for _, k := range r.Order {
		parts = append(parts, k+": "+Render(r.Fields[k]))
	}
	return r.Type + "{" + strings.Join(parts, ", ") + "}"
}

// FieldNames lists a value's readable fields in canonical order. Rows sort
// their fields; fixed-shape values use declaration order.
func FieldNames(v Value) []string {
	switch x := v.(type) {
	case *RowValue:
		if x == nil {
			return nil
		}
		names := make([]string, 0, len(x.Fields))
		for k := range x.Fields {
			names = append(names, k)
		}
		sort.Strings(names)
		return names
	case FsNodeValue:
		return []string{"bytes", "content", "path"}
	case *RecordValue:
		if x == nil {
			return nil
		}
		return x.Order
	case AuditEntryValue:
		return []string{"event", "seq"}
	default:
		return nil
	}
}

// field resolves one field selection on v.
func field(v Value, name string) (Value, bool) {
	switch x := v.(type) {
	case *RowValue:
		if x == nil {
			return nil, false
		}
		f, ok := x.Fields[name]
		return f, ok
	case *RecordValue:
		if x == nil {
			return nil, false
		}
		f, ok := x.Fields[name]
		return f, ok
	case FsNodeValue:
		switch name {
		case "path":
			return StringValue(x.Path), true
		case "content":
			return StringValue(x.Content), true
		case "bytes":
			return IntValue(len(x.Content)), true
		}
		return nil, false
	case AuditEntryValue:
		switch name {
		case "seq":
			return IntValue(x.Seq), true
		case "event":
			return x.Event, true
		}
		return nil, false
	default:
		return nil, false
	}
}
