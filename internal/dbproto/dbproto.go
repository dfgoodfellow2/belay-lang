// Package dbproto is the newline-JSON wire vocabulary shared by Belay's
// persistent data-foreign children (the bundled sqlite child `belay-db`, and
// the pack-shipped children that follow it) and the interpreter that drives
// them. It is the protocol both engines speak, extracted from the sqlite child
// and the interpreter in pack-ization increment 2 so no second child copies it:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"owner","owner":"s1",...}}
//	{"id":1,"ok":true,"rows":[{"fields":{"id":{"i":1},...}}]}
//
// One request frame per line, one response frame per line, over the child's
// stdio. The package holds only the vocabulary the two sides must agree on:
// the wire types (Request/Response/Scope/Row/Value and the exact-one tagged
// codec), the op names, the framing, and the `protocol:` error vocabulary.
// Everything a child does with the vocabulary — dispatch, scope verification,
// the WHERE-clause pushdown, DDL and seeding — stays in that child's main; the
// interpreter's spawn/pipe handling and belt re-application stay in interp.
//
// Dialect-neutral by construction: no package here (and no importer of it)
// builds SQL text. A scoped verb carries its scope as data; every value
// crosses as a tagged parameter. SQL never crosses the seam in the program
// direction on any engine.
//
// Trusted consumer: the wire is spoken between the interpreter (the trusted
// consumer) and a child it spawned. The unscoped raw `row`/`rows`/`count` ops
// exist only in a child started with the admin opt-in; an attested tier's wire
// is scoped verbs only. The scope-claim generations (v1 plain, v2 MAC'd) are
// defined on Scope; each child verifies claims with its own key and clock.
package dbproto

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Value is one tagged language value on the wire. Exactly one pointer is
// non-nil, so a zero value (0, "", false) still encodes: the pointer, not the
// zero, carries presence.
type Value struct {
	I *int64  `json:"i,omitempty"`
	S *string `json:"s,omitempty"`
	A *string `json:"a,omitempty"`
	B *bool   `json:"b,omitempty"`
}

// UnmarshalJSON enforces the codec contract at the boundary: exactly one of
// i/s/a/b must be present. A multi-pointer value would otherwise be decoded
// lossily (the I > S > A > B priority silently drops the rest), and a
// zero-pointer value would be an undecodable tagged value. Both are protocol
// errors, refused rather than stored or guessed at.
func (w *Value) UnmarshalJSON(data []byte) error {
	type plain Value
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	n := 0
	if p.I != nil {
		n++
	}
	if p.S != nil {
		n++
	}
	if p.A != nil {
		n++
	}
	if p.B != nil {
		n++
	}
	if n != 1 {
		return fmt.Errorf("wire value must have exactly one of i/s/a/b, got %d", n)
	}
	*w = Value(p)
	return nil
}

// NewInt, NewString, NewAtom, and NewBool build the tagged shapes. They are
// constructors, not converters: the caller owns the language-side typing.
func NewInt(n int64) Value     { return Value{I: &n} }
func NewString(s string) Value { return Value{S: &s} }
func NewAtom(s string) Value   { return Value{A: &s} }
func NewBool(b bool) Value     { return Value{B: &b} }

// Scope is the scope filter a scoped verb carries. Owner and Org are bare
// ids (the interpreter's ScopeValue fields); ExpiresAt is the scope lifetime.
//
// Version selects the wire generation (TR-3). v1 (Version 0/1) is the plain
// local trusted-consumer claim and carries the caller-supplied `Now`; it is
// accepted ONLY in a declared local tier. v3 (Version 3) carries a scope/v3
// MAC and `ScopeID`, has NO `Now`, and is the only claim an attested tier
// accepts. The claim generation bumped WITH the storage-generalization arc's
// atomic rename (§8.4/§11.3): the claim's `org` field, the `Org` Kind
// spelling, and the MAC-bound `table` selector all changed the canonical
// bytes, so the claim domain bumped `scope/v1` → `scope/v2` in lockstep with
// this wire version. A claim minted under scope/v1 cannot verify here — the
// MAC input starts with the bumped domain — and an old-spelling Kind fails
// the claim construction itself; both are loud refusals, never a
// reinterpretation. The child verifies the MAC before building any predicate
// and stamps liveness with its own clock.
//
// The indexer-prerequisites arc's I2 repeats the ruling for the tenancy-kind
// rename (design-tenancy-kinds §8.2): the kind tokens rename to the closed
// owner/org/admin set, which changes the canonical bytes again — the claim
// domain bumps `scope/v2` → `scope/v3`, wire Version 3, no dual-accept. A
// v2-era claim is refused two ways: the MAC cannot verify over the bumped
// domain, and an old-spelling kind token (`Student`/`Org`/`Admin`) fails the
// claim construction itself. The `>= 2` version gates stay uniformly MAC-only:
// any MAC'd generation verifies against the CURRENT domain, so a v2 wire
// version number with a scope/v3 MAC is not a downgrade vector — the MAC is
// the authority, and the number names only the structural shape (v2/v3 are
// the same shape: MAC'd, no `Now`, ScopeID-bound).
//
// Table is the table/schema selector the same frame's Request carries (§3.2).
// On v1 it is the trusted consumer's own binding: there is no MAC, and the
// declared local posture is the authority that binds the selector. On v3 the
// selector's authority is the claim itself — the child rebuilds the verified
// claim with exactly Request.Table, so the MAC covers the selector and this
// field carries the same fact for the frame's readability; the child never
// reads it as an independent input, because tenancy and reach are facts about
// the signed token, never about an unsigned field.
type Scope struct {
	Version   int    `json:"version,omitempty"`
	Kind      string `json:"kind"`
	Owner     string `json:"owner,omitempty"`
	Org       string `json:"org,omitempty"`
	Table     string `json:"table,omitempty"`
	Write     bool   `json:"write,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Now       int64  `json:"now,omitempty"`      // v1 only
	ScopeID   string `json:"scope_id,omitempty"` // v2/v3 only
	MAC       string `json:"mac,omitempty"`      // v2/v3 only
}

// Row is one row on the wire: the same Fields map the interpreter's RowValue
// carries, including id/owner/org.
type Row struct {
	Fields map[string]Value `json:"fields"`
}

// FieldMeta is one declared row field on the declare op's metadata: the
// field's name and its 4-tag wire type ("Int", "String", "Atom", "Bool" —
// the same closed vocabulary valueToWire enforces). A type outside the
// vocabulary is refused by the child; a field that cannot cross the wire
// never reaches a child (§3.1).
type FieldMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// SchemaMeta is the schema-metadata payload of the `declare` op (§3.1/§3.2):
// the table name, the declared field names/types in declaration order, and
// the per-field secrecy/queryable flags. The DDL a child derives from it is
// deterministic and documented in the design note: tenancy columns
// (id/owner/org/created_at) are real columns; the declared fields live in
// the fields blob exactly as the seed does. The metadata is NOT an
// unauthenticated channel: it rides the declare op inside the MAC'd op
// stream after the handshake (RESOLVED §11.4), the child validates the table
// name itself against the identifier allowlist (§11.5 — the checker is not
// the child's trust boundary), and re-declaration is refused.
type SchemaMeta struct {
	Table  string      `json:"table"`
	Fields []FieldMeta `json:"fields"`
	// KeyFields is the natural-key surface (record-surface arc I1,
	// design-record-surface §4.1): the declared key field names, in
	// declaration order. Composite-ready from day one — single = length 1, a
	// later composite key is a validation relaxation, not a plumbing change —
	// so the child's DDL derives the UNIQUE constraint from the SLICE, never
	// from a "the key" singular. Empty means a keyless table (the pre-arc
	// shape, byte-identical on the wire).
	KeyFields []string `json:"key_fields,omitempty"`
	// Secrecy and Queryable are per-field flags keyed by field name. Empty
	// (the I1 shape: no Secret field type yet, every field queryable) means
	// all-false; the flags ride so the channel does not change shape when
	// they gain meaning (I6/I7).
	Secrecy   map[string]bool `json:"secrecy,omitempty"`
	Queryable map[string]bool `json:"queryable,omitempty"`
	// Nullable is the record-surface arc's nullable flag (I4,
	// design-record-surface §3.4): per-field flags keyed by field name, the
	// RESERVE-THE-BIT-NOW pattern (the storage §10 lesson) — the flag rides
	// the channel so a future field-query arc has it without a reshape, and
	// the child does NOT consume it: the fields blob is JSONB, absence is the
	// key's omission (no column, no DDL, no wire change), so there is nothing
	// for the child to derive from it yet. Empty means no nullable field (the
	// pre-arc shape, byte-identical on the wire).
	Nullable map[string]bool `json:"nullable,omitempty"`
}

// Request is one framed request. Trace is a child-side diagnostic hook (it
// makes a child echo the SQL it generated); the interpreter never sets it and
// never receives SQL.
type Request struct {
	ID int64  `json:"id"`
	Op string `json:"op"`
	// Table is the table/schema selector (§3.2). IT IS MAC-BOUND: the child
	// builds the verified ScopeClaim with exactly this value, so the selector
	// is inside the MAC input and a scope token minted for one table cannot
	// be verified or replayed against another. It is a declared table NAME,
	// never SQL: the child refuses any selector outside its declared
	// allowlist before any interpolation, because an identifier cannot be a
	// bind parameter (§11.5). An empty selector rides an empty claim field
	// (the interpreter's pre-declare shape) and resolves to the child's own
	// demo table.
	Table string `json:"table,omitempty"`
	// Schema is the declare op's metadata payload (SchemaMeta). Present only
	// on OpDeclare; every other op that carries it is refused rather than
	// guessed at.
	Schema *SchemaMeta      `json:"schema,omitempty"`
	Scope  *Scope           `json:"scope,omitempty"`
	RowID  int64            `json:"row_id,omitempty"`
	Row    map[string]Value `json:"row,omitempty"`
	Trace  bool             `json:"trace,omitempty"`
	// Field names the row column a scoped aggregate folds (IT-3). It is a
	// field NAME, never SQL: the child folds typed values in Go.
	Field string `json:"field,omitempty"`
	// Since is the lower time bound (epoch millis) for a scoped rows_since
	// (R2), bound against the created_at column, never interpolated.
	Since int64 `json:"since,omitempty"`
	// Rows is the bulk form's chunk (record-surface arc I3, design-record-
	// surface §2.2): this frame's slice of a `List<Row>` argument, each
	// element the same map shape the single-row Row carries, so the codec is
	// the existing 4-tag Value. The op stays `insert_for` — bulk is a FORM,
	// not a family member — and a request with no Rows (the single-row form)
	// is byte-identical on the wire with the pre-arc shape.
	Rows []map[string]Value `json:"rows,omitempty"`
	// Batch is the bulk call's parent-assigned call id, minted from the same
	// set-wide allocator as Request.ID (concurrency §5.5 requirement (a) —
	// the ID allocator stays the child-set manager's). The child keys the
	// call's cross-frame transaction by it (§2.3): the first frame of a call
	// begins the transaction, every frame writes inside it, the Final frame
	// commits it, and ANY failing frame rolls the whole call back.
	Batch string `json:"batch,omitempty"`
	// Final marks the last frame of a bulk call: the commit frame. A bulk
	// call is ONE logical round-trip expanded over frames — the parent holds
	// its round-trip lock across the whole call and never interleaves
	// another op onto the child mid-call (§2.4), which is what makes the
	// child's open transaction safe and the pool increment's routing rule
	// (§2.3) load-bearing.
	Final bool `json:"final,omitempty"`
	// Key carries the keyed family's within-scope selector (record-surface
	// arc I2, design-record-surface §4.3/§4.4): the natural-key value(s)
	// keyed by field name — a single-field map for the single-key form. The
	// key rides as a TAGGED VALUE (never SQL text — a typed key cannot be
	// confused with a query), and the child validates the map against the
	// table's declared key fields before any predicate is built
	// (ValidateRequestKey). `upsert_for` does not use this field: its key
	// rides the record itself (the child extracts it from the row), while
	// `row_for_key`/`delete_for_key` carry no row, so the key IS the payload.
	Key map[string]Value `json:"key,omitempty"`
}

// Response is one framed response. OK=false carries Error; a scoped
// aggregate's Empty and BadField are value-shaped facts sent with OK=true, so
// the interpreter maps them to LookupError.empty / a fail-closed runtime field
// stop rather than a transport failure.
type Response struct {
	ID     int64  `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Row    *Row   `json:"row,omitempty"`
	Rows   []Row  `json:"rows,omitempty"`
	Count  *int64 `json:"count,omitempty"`
	Found  bool   `json:"found,omitempty"`
	Denied bool   `json:"denied,omitempty"`
	SQL    string `json:"sql,omitempty"`
	// IT-3: a scoped aggregate's value. Empty marks a zero-row scope;
	// BadField names the first row whose named field was not an Int. Both are
	// value-shaped, so the response stays OK=true.
	Value    *int64 `json:"value,omitempty"`
	Empty    bool   `json:"empty,omitempty"`
	BadField string `json:"bad_field,omitempty"`
}

// The op names. This is the closed set the interpreter sends and every data
// child dispatches; a child that meets an op outside it answers with
// ErrorUnknownOp. The `*_for` ops carry a verified scope claim; the raw
// `row`/`rows`/`count` ops are unscoped and admin-opt-in only.
const (
	OpRow       = "row"
	OpRows      = "rows"
	OpCount     = "count"
	OpRowsFor   = "rows_for"
	OpRowsSince = "rows_since"
	OpCountFor  = "count_for"
	OpRowFor    = "row_for"
	OpUpdateFor = "update_for"
	OpInsertFor = "insert_for"
	OpDeleteFor = "delete_for"
	// The keyed family (record-surface arc I2, design-record-surface §4.3/§4.4
	// + the owner's flag ruling 1): the native-atomic upsert, the keyed READ,
	// and the keyed delete. All three are SCOPED ops — the verified scope
	// claim's owner/org/expiry predicate applies exactly as to every other
	// `*_for` op (the scoped-keyed-verbs rule), and the key is a WITHIN-SCOPE
	// selector: an owner's key cannot touch another owner's row, and a
	// foreign-org key answers exactly like a missing one (the scope is never
	// an existence oracle).
	OpUpsertFor    = "upsert_for"
	OpRowForKey    = "row_for_key"
	OpDeleteForKey = "delete_for_key"
	OpSumFor       = "sum_for"
	OpAvgFor       = "avg_for"
	OpMinFor       = "min_for"
	OpMaxFor       = "max_for"
	OpHealth       = "health"
	OpClose        = "close"
	// OpDeclare is the schema-metadata op (§11.4, RESOLVED): the child learns
	// the declared table's name, field names/types, and the per-field
	// secrecy/queryable flags through it, inside the MAC'd op stream after
	// the health handshake — the metadata is NOT an unauthenticated channel.
	// Declare-ONCE: a re-declaration is refused. The child derives its DDL
	// deterministically from the metadata and validates the table name
	// itself, so the declare op's allowlist IS the child's table surface.
	OpDeclare = "declare"
)

// ErrorFrameTooLong is the answer to a discarded over-limit frame. It carries
// no id (the frame was unreadable); the child keeps serving.
func ErrorFrameTooLong(max int) string {
	return fmt.Sprintf("protocol: frame exceeds %d bytes", max)
}

// ErrorInvalidRequest is the answer to a frame that does not decode as a
// Request.
func ErrorInvalidRequest(err error) string {
	return "protocol: invalid request: " + err.Error()
}

// ErrorUnknownOp is the answer to an op outside the closed set.
func ErrorUnknownOp(op string) string {
	return "protocol: unknown op " + op
}

// ErrorUnscopedOp is the loud protocol error for a raw, unscoped op when the
// child was not started as the trusted consumer. Scoped `*_for` verbs remain
// available; this refusal makes the unscoped surface explicit and opt-in
// rather than a default capability any second consumer can call.
func ErrorUnscopedOp(op string) string {
	return "protocol: op " + op + " is unscoped and requires --admin (trusted consumer only)"
}

// ErrorAttestedRawOp is the attested tier's answer to a raw op: the surface is
// ABSENT there, not merely admin-gated. `--admin` is a local trusted-consumer
// switch, and a flag a second consumer can pass is not attestation (Q16).
func ErrorAttestedRawOp(op string) string {
	return "protocol: op " + op + " is absent from the attested wire (raw ops are local --admin only; Q16)"
}

// The selector and declare vocabulary. The table selector is MAC-bound (the
// child builds the verified claim with exactly the request's Table), and the
// declare op carries SchemaMeta — so every data child needs the SAME
// validation rules and the SAME refusal texts: the parity harness compares
// `error` byte-for-byte across dialects, and a divergence in a refusal is a
// divergence on the wire. These helpers are that shared vocabulary: pure
// string/type predicates, no SQL, so the package stays dialect-neutral by
// construction (an identifier pattern is wire vocabulary, not a dialect).

// identifierPattern is the allowlist a table name (and, by the same hygiene,
// a declared field name) must match before a child may use it. A table name
// CANNOT be a bind parameter — `FROM <table>` is the one checker-authored
// interpolation in the system — so the child refuses anything outside this
// pattern before any interpolation (§11.5: defense in depth behind the
// checker's identifier rule, never a replacement for it).
const identifierPattern = `^[a-zA-Z_][a-zA-Z0-9_]*$`

var identifierRe = regexp.MustCompile(identifierPattern)

// ValidIdentifier reports whether name matches the identifier allowlist.
// Empty is never valid: the empty selector means "the child's own demo table"
// and resolves before this check, never through it.
func ValidIdentifier(name string) bool { return identifierRe.MatchString(name) }

// FieldTypes is the closed 4-tag type vocabulary a declared field may name on
// the declare wire (§3.1): exactly the shapes valueToWire can carry. A field
// whose type is outside it cannot cross the wire, so it never reaches a
// child — the refusal is loud, not a silent widening.
var FieldTypes = []string{"Int", "String", "Atom", "Bool"}

// ValidFieldType reports whether t is in the declared-field type vocabulary.
func ValidFieldType(t string) bool {
	for _, ok := range FieldTypes {
		if t == ok {
			return true
		}
	}
	return false
}

// TenancyFields are the columns every table carries beside its fields blob
// (id, owner, org, created_at): the row's identity and tenancy. A declared
// field with one of these names would shadow a tenancy column in the blob or
// contradict the belt's identity pinning, so the declare op refuses it.
var TenancyFields = []string{"id", "owner", "org", "created_at"}

// IsTenancyField reports whether name is one of the reserved tenancy columns.
func IsTenancyField(name string) bool {
	for _, reserved := range TenancyFields {
		if name == reserved {
			return true
		}
	}
	return false
}

// ErrorBadTableName is the allowlist refusal: a selector outside the
// identifier pattern, before any interpolation.
func ErrorBadTableName(name string) string {
	return "table: selector " + strconv.Quote(name) + " is not a legal identifier (" + identifierPattern + ")"
}

// ErrorUndeclaredTable is the unknown-selector refusal: a syntactically legal
// name the child has not received on a declare op. The child's table surface
// is exactly its declared names plus its own demo table — nothing is guessed.
func ErrorUndeclaredTable(name string) string {
	return "table: selector " + strconv.Quote(name) + " is not a declared table (declare it with the declare op first)"
}

// ErrorRedeclaredTable is the declare-ONCE refusal (§11.4): the metadata
// arrives once per child lifetime; a second declare for any table — the same
// shape or a different one — is refused rather than merged or re-derived.
func ErrorRedeclaredTable(name string) string {
	return "declare: table " + strconv.Quote(name) + " is already declared (declare-once)"
}

// ErrorNoSchema is the answer to a declare op whose frame carries no metadata.
func ErrorNoSchema() string {
	return "declare: the declare op requires schema metadata"
}

// ErrorBadFieldName is the answer to a declared field whose name is empty or
// outside the identifier allowlist.
func ErrorBadFieldName(name string) string {
	return "declare: field " + strconv.Quote(name) + " is not a legal identifier (" + identifierPattern + ")"
}

// ErrorReservedField is the tenancy-collision refusal: a declared field named
// like a column the child owns (id, owner, org, created_at).
func ErrorReservedField(name string) string {
	return "declare: field " + strconv.Quote(name) + " collides with the reserved tenancy columns (id, owner, org, created_at)"
}

// ErrorDuplicateField is the answer to a schema declaring one field name twice.
func ErrorDuplicateField(name string) string {
	return "declare: field " + strconv.Quote(name) + " is declared twice"
}

// ErrorBadFieldType is the 4-tag vocabulary refusal: a field whose declared
// type has no tagged wire representation.
func ErrorBadFieldType(name, t string) string {
	return "declare: field " + strconv.Quote(name) + " has type " + strconv.Quote(t) + ", outside the wire vocabulary (Int, String, Atom, Bool)"
}

// ---------------------------------------------------------------------------
// The secrecy metadata's contract (storage-generalization §9.2.3/§10.2, I7 —
// the Secret<String> field layer)
// ---------------------------------------------------------------------------

// The secrecy flag rides SchemaMeta.Secrecy (keyed by field name). The rules
// below are the child-side face of the checker's declaration validation: the
// checker is not the child's trust boundary, so every child re-derives the
// same refusals from the metadata — byte-identically, because the parity
// harness compares `error` across dialects and a divergence in a refusal is a
// divergence on the wire.

// ValidateSchemaSecrecy enforces the secrecy metadata's contract on one
// declare payload:
//
//   - every Secrecy key must name a DECLARED field (an orphan flag — naming a
//     field the schema does not carry, at either value — is metadata
//     corruption, refused rather than silently dropped: a dropped secrecy
//     flag would store a Secret field's plaintext);
//   - a secrecy-flagged field's wire type is exactly "String": the only
//     admitted Secret shape is Secret<String> (the checker refuses every
//     other Secret head at the declaration, and the interpreter refuses any
//     that survives), so a flagged non-String field is a wire-shape
//     corruption the child refuses rather than envelopes.
//
// Field order drives the non-String walk (deterministic, declaration order);
// the orphan walk sorts the flag names, so two children — and two runs of one
// child — refuse the same first offender with the same bytes.
func ValidateSchemaSecrecy(meta *SchemaMeta) error {
	types := make(map[string]string, len(meta.Fields))
	for _, f := range meta.Fields {
		types[f.Name] = f.Type
	}
	names := make([]string, 0, len(meta.Secrecy))
	for name := range meta.Secrecy {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := types[name]; !ok {
			return errors.New(ErrorOrphanSecrecyFlag(name))
		}
	}
	for _, f := range meta.Fields {
		if meta.Secrecy[f.Name] && f.Type != "String" {
			return errors.New(ErrorSecretFieldNotString(f.Name, f.Type))
		}
	}
	return nil
}

// ErrorOrphanSecrecyFlag is the orphan-flag refusal: a Secrecy key naming a
// field the declare payload does not carry. The flag set rides the declared
// fields exactly; a dropped or invented name is corruption, never a silent
// no-op (a silently dropped flag would store a Secret field's plaintext).
func ErrorOrphanSecrecyFlag(name string) string {
	return "declare: the secrecy metadata names " + strconv.Quote(name) + ", which is not a declared field (the secrecy flags ride the declared fields exactly)"
}

// ErrorSecretFieldNotString is the wire-shape refusal: a secrecy-flagged
// field whose declared type is not String. The Secret field layer seals
// exactly Secret<String> — the checker refuses every other Secret head at
// the declaration — so a flagged Int/Atom/Bool field on the declare wire is
// corruption, refused rather than enveloped.
func ErrorSecretFieldNotString(name, t string) string {
	return "declare: field " + strconv.Quote(name) + " carries the secrecy flag with type " + strconv.Quote(t) + "; the Secret field layer seals exactly Secret<String>"
}

// ErrorSecretFieldNoKey is the fields-key rule's declare refusal (I7, §9.2.3):
// a schema carrying a Secret<String> field declared into a keyless plaintext
// posture (BELAY_DB_SEAL=plain, no seal key). The keyless child could never
// envelope the field — the first write would be a plaintext store of a value
// the type promises to seal — so the declare refuses instead, and the schema
// stays unregistered (declare-once does not consume the name). `plain` with
// a key is the legal FIELDS-ONLY mode: the blob is not sealed, the Secret
// fields still envelope. The env name is dbseal.EnvKey, kept literal because
// dbseal imports this package (the layering runs vocabulary-first).
func ErrorSecretFieldNoKey(table, field string) string {
	return "declare: table " + strconv.Quote(table) + " declares the Secret field " + strconv.Quote(field) + " but the foreign was started with no seal key; a keyless plaintext foreign cannot store a Secret field — deliver BELAY_DB_SEAL_KEY (the fields-only mode) or remove the Secret<String> field"
}

// ---------------------------------------------------------------------------
// The natural-key metadata's contract (record-surface arc I1, design-record-
// surface §4.1/§4.2)
// ---------------------------------------------------------------------------

// ValidateSchemaKeys enforces the natural-key metadata's contract on one
// declare payload, byte-identically across the dialect children (the parity
// harness compares `error`):
//
//   - every KeyFields entry is a legal identifier (the key extraction is
//     interpolated into the child's DDL expression index, so the same
//     allowlist the table name passes gates it — §11.5);
//   - every KeyFields entry names a DECLARED field of the same schema (an
//     orphan entry — naming a field the schema does not carry — is metadata
//     corruption, refused rather than silently dropped: a dropped key would
//     silently widen uniqueness away);
//   - no entry is named twice (the duplicate would double-count one field's
//     uniqueness, a shape no table means).
//
// The count is NOT validated here: the metadata is composite-ready by design
// (single = length 1 today; a later composite key is a validation relaxation,
// never a plumbing change), and the child's DDL derives the UNIQUE index from
// the slice, never from a singular. The walk is in declaration order
// (deterministic — two children refuse the same first offender with the same
// bytes).
func ValidateSchemaKeys(meta *SchemaMeta) error {
	declared := make(map[string]bool, len(meta.Fields))
	for _, f := range meta.Fields {
		declared[f.Name] = true
	}
	seen := make(map[string]bool, len(meta.KeyFields))
	for _, key := range meta.KeyFields {
		if !ValidIdentifier(key) {
			return errors.New(ErrorBadKeyField(key))
		}
		if !declared[key] {
			return errors.New(ErrorOrphanKeyField(key))
		}
		if seen[key] {
			return errors.New(ErrorDuplicateKeyField(key))
		}
		seen[key] = true
	}
	return nil
}

// ErrorBadKeyField is the identifier-allowlist refusal for a key entry: the
// key extraction expression is interpolated into the child's DDL, so a key
// name outside the identifier pattern is refused before any interpolation.
func ErrorBadKeyField(name string) string {
	return "declare: key field " + strconv.Quote(name) + " is not a legal identifier (^[a-zA-Z_][a-zA-Z0-9_]*$)"
}

// ErrorOrphanKeyField is the orphan-entry refusal: a KeyFields entry naming a
// field the declare payload does not carry. The key set rides the declared
// fields exactly; a dropped or invented name is corruption, never a silent
// no-op (a silently dropped key would silently widen uniqueness away).
func ErrorOrphanKeyField(name string) string {
	return "declare: the key metadata names " + strconv.Quote(name) + ", which is not a declared field (the key fields ride the declared fields exactly)"
}

// ErrorDuplicateKeyField is the duplicate-entry refusal: one key field named
// twice in the metadata. The declared-field loop already refuses a schema
// declaring one NAME twice, so this fires only on a corrupted key set.
func ErrorDuplicateKeyField(name string) string {
	return "declare: the key metadata names " + strconv.Quote(name) + " twice (the key fields ride once each)"
}

// ErrorKeyFieldSealedBlob is the sealed-blob refusal for a keyed table
// (record-surface arc I1): the natural key's UNIQUE expression index extracts
// the key from the PLAINTEXT fields blob, but the sealed default seals the
// whole blob per row — every extraction would read ciphertext, answer NULL,
// and the key would silently stop being a key (SQLite's UNIQUE admits any
// number of NULLs). Fail-closed: a keyed table requires the fields-only mode
// (`plain` plus the seal key), where the key field — never a Secret field,
// the checker refuses that — is plaintext inside the blob and the index
// reads exactly what the record carries.
func ErrorKeyFieldSealedBlob(table, field string) string {
	return "declare: table " + strconv.Quote(table) + " declares the key field " + strconv.Quote(field) + " but the foreign's sealed-at-rest mode seals the whole fields blob; the key's UNIQUE index reads the plaintext blob, so a keyed table requires the fields-only mode — deliver " + dbsealEnvLiteral + "=" + dbsealModePlainLiteral + " plus the seal key, or drop the key field"
}

// ErrorDuplicateKey is the duplicate-key refusal for a keyed table
// (record-surface arc I1, design-record-surface §4.5, the sibling refusal):
// `insert_for` on a keyed table inserts only, so a record whose key value a
// row already carries fires the child's UNIQUE expression index — and the
// child answers THIS shared text, never the driver's constraint error. Every
// other refusal on this surface comes from dbproto for exactly one reason:
// the parity harness compares `error` byte for byte, and the two dialects'
// raw constraint texts (sqlite's `UNIQUE constraint failed: index …`, pg's
// `duplicate key value violates unique constraint …`) could never match. The
// text names the record (the table, the key field, and the colliding value)
// so the app can repair without reading SQL.
func ErrorDuplicateKey(table, field, value string) string {
	return "insert: table " + strconv.Quote(table) + " already carries a row whose key field " + strconv.Quote(field) + " holds " + strconv.Quote(value) + " (a natural key is unique — insert_for inserts only and never replaces)"
}

// ---------------------------------------------------------------------------
// The keyed family's request contract (record-surface arc I2, design-record-
// surface §4.3/§4.4). The checker is the first gate (a keyed verb on a keyless
// table refuses at check), but the checker is not the child's trust boundary,
// so every child re-derives the same refusals from the metadata —
// byte-identically, because the parity harness compares `error`.
// ---------------------------------------------------------------------------

// ValidateRequestKey validates one keyed op's Key map against the table's
// DECLARED key fields:
//
//   - a keyless table (no declared key fields) refuses outright: the keyed
//     verbs conflict on the natural key, and a keyless op has nothing to
//     conflict on — a loud protocol refusal, never a silent plain insert;
//   - the map must carry EXACTLY the declared key fields — a missing key
//     field, an undeclared one, or a duplicate name (impossible in a Go map,
//     but stated for the wire) is metadata corruption, refused rather than
//     guessed at;
//   - every value must be a well-formed tagged value (exactly one of i/s/a/b
//     — the codec guarantees it at decode; this re-check covers a
//     programmatically built map).
//
// The walk is sorted by field name so two children — and two runs of one
// child — refuse the same first offender with the same bytes.
func ValidateRequestKey(table string, keyFields []string, key map[string]Value) error {
	if len(keyFields) == 0 {
		return errors.New(ErrorNoKeyField(table))
	}
	names := make([]string, 0, len(key))
	for name := range key {
		names = append(names, name)
	}
	sort.Strings(names)
	declared := make(map[string]bool, len(keyFields))
	for _, field := range keyFields {
		declared[field] = true
	}
	for _, name := range names {
		if !declared[name] {
			return errors.New(ErrorUnexpectedKeyField(table, name))
		}
		v := key[name]
		n := 0
		if v.I != nil {
			n++
		}
		if v.S != nil {
			n++
		}
		if v.A != nil {
			n++
		}
		if v.B != nil {
			n++
		}
		if n != 1 {
			return errors.New("keyed: table " + strconv.Quote(table) + " key field " + strconv.Quote(name) + " carries a malformed tagged value (exactly one of i/s/a/b is required)")
		}
	}
	for _, field := range keyFields {
		if _, ok := key[field]; !ok {
			return errors.New(ErrorMissingKeyField(table, field))
		}
	}
	return nil
}

// ErrorNoKeyField is the keyless-table refusal: a keyed op (`upsert_for`,
// `row_for_key`, `delete_for_key`) naming a table whose declare carried no
// key fields. The keyed verbs conflict on the table's natural key; a keyless
// table has none, so the op is refused loudly — never answered as a silent
// plain insert (the checker refuses it first; this is the child's own gate).
func ErrorNoKeyField(table string) string {
	return "keyed: table " + strconv.Quote(table) + " declares no natural key field; the keyed verbs (upsert_for, row_for_key, delete_for_key) need one — declare `field: <Type> key` in the rows schema"
}

// ErrorMissingKeyField is the missing-key refusal: a keyed op whose Key does
// not carry one of the table's declared key fields. The key fields ride the
// request exactly; a dropped one is corruption, never a wildcard match.
func ErrorMissingKeyField(table, field string) string {
	return "keyed: table " + strconv.Quote(table) + " expects its key field " + strconv.Quote(field) + " in the request; the keyed op carried no value for it"
}

// ErrorUnexpectedKeyField is the undeclared-key refusal: a keyed op's Key
// naming a field the table does not declare as key. An extra name is
// corruption, never an ignored passenger.
func ErrorUnexpectedKeyField(table, field string) string {
	return "keyed: table " + strconv.Quote(table) + " does not declare " + strconv.Quote(field) + " as a key field; the Key rides the declared key fields exactly"
}

// KeyWireText renders one key value's tagged wire encoding as its JSON text —
// the encoding the fields blob stores per field (StoreRow marshals every
// field's tagged value), so the child's key predicate compares the SAME
// encoding the UNIQUE expression index extracts. The marshal is
// deterministic: the tagged struct carries exactly one non-nil pointer.
func KeyWireText(v Value) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("key value: %w", err)
	}
	return string(b), nil
}

// ValueText renders one wire value's payload as text for refusal messages:
// the s/i/a/b payload as-sent (an atom rides its full tag text). A zero- or
// multi-pointer value — undecodable at the boundary — renders empty: the
// message names the table and field regardless, and the codec never stored
// such a value.
func ValueText(v Value) string {
	switch {
	case v.S != nil:
		return *v.S
	case v.I != nil:
		return strconv.FormatInt(*v.I, 10)
	case v.A != nil:
		return *v.A
	case v.B != nil:
		if *v.B {
			return "true"
		}
		return "false"
	}
	return ""
}

// ---------------------------------------------------------------------------
// The bulk form's contract (record-surface arc I3, design-record-surface
// §2.2/§2.3). The texts live here so both dialect children refuse
// byte-identically — the parity harness compares `error` — and so the
// all-or-nothing refusal's shape is vocabulary, not dialect.
// ---------------------------------------------------------------------------

// ErrorBulkNoBatch is the protocol refusal for a bulk frame that carries Rows
// without a Batch id: the chunk has no call to belong to.
func ErrorBulkNoBatch() string {
	return "protocol: bulk insert_for carries rows but no batch id"
}

// ErrorBulkNoRows is the protocol refusal for a bulk frame that names a Batch
// but carries no rows. Every bulk frame carries at least one record — the
// parent's measured chunking never emits an empty chunk — so an empty one is
// corruption, never a commit frame.
func ErrorBulkNoRows() string {
	return "protocol: bulk insert_for carries a batch but no rows"
}

// ErrorBulkBusy is the one-open-batch guard: a second batch id cannot begin
// while another call's transaction is open. The trusted parent holds its
// round-trip lock across the whole call (§2.4), so frames never interleave;
// the guard makes the same fact structural against a buggy parent (SQLite's
// single connection would deadlock on a second Begin — the child refuses
// instead), and it is the pool increment's routing rule (§2.3: a bulk call is
// ONE logical round-trip; the policy must not interleave a different call
// onto the same child mid-batch) stated on the wire.
func ErrorBulkBusy(open, incoming string) string {
	return "protocol: batch " + strconv.Quote(incoming) + " cannot begin while batch " + strconv.Quote(open) + " is open (one bulk call at a time)"
}

// ErrorBulkRecord is the all-or-nothing bulk refusal (ruling 2): the whole
// call rolled back, and the failure NAMES the record — the batch-relative row
// index (0-based: the record's position in the caller's list) plus the
// record's deterministic field rendering (RecordText, its natural key named
// first when the table declares one). Never a bare "failed".
func ErrorBulkRecord(table, batch string, index int, record string) string {
	return "insert_for: table " + strconv.Quote(table) + " batch " + strconv.Quote(batch) + " record " + strconv.Itoa(index) + " failed: the whole call rolled back — " + record
}

// RecordText renders one record's fields deterministically for the bulk
// refusal: the natural-key fields first in declared key order (when the
// table declares one — the caller passes its keysOf list), then the rest in
// sorted name order, each as `name=payload` with strings and atoms quoted
// (a String "1" is distinguishable from an Int 1). Both children render
// byte-identically from the same wire map: the iteration is over sorted
// names, never Go's map order.
func RecordText(keys []string, fields map[string]Value) string {
	inKeys := make(map[string]bool, len(keys))
	for _, k := range keys {
		inKeys[k] = true
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		if !inKeys[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	terms := make([]string, 0, len(keys)+len(names))
	for _, k := range keys {
		if v, ok := fields[k]; ok {
			terms = append(terms, k+"="+recordValueText(v))
		}
	}
	for _, name := range names {
		terms = append(terms, name+"="+recordValueText(fields[name]))
	}
	return strings.Join(terms, ", ")
}

// recordValueText renders one tagged value's payload for RecordText: strings
// and atoms quoted, ints and bools bare. A zero- or multi-pointer value —
// undecodable at the boundary, never stored — renders "?" so the refusal
// still names the field.
func recordValueText(v Value) string {
	switch {
	case v.S != nil:
		return strconv.Quote(*v.S)
	case v.I != nil:
		return strconv.FormatInt(*v.I, 10)
	case v.A != nil:
		return strconv.Quote(*v.A)
	case v.B != nil:
		return strconv.FormatBool(*v.B)
	}
	return "?"
}

// The seal env spellings stay literal because dbseal imports this package
// (the layering runs vocabulary-first — ErrorSecretFieldNoKey's note).
const (
	dbsealEnvLiteral       = "BELAY_DB_SEAL"
	dbsealModePlainLiteral = "plain"
)

// MaxFrameBytes bounds one accepted request frame. It is deliberately far
// below the reader's internal buffers: an oversized frame is a recoverable
// protocol error (a response, then the child keeps serving), never a reason to
// exit and never an unbounded allocation.
const MaxFrameBytes = 1 << 20

// ReadFrame reads one newline-terminated frame, discarding any frame longer
// than max. tooLong reports a discarded frame; the caller answers with a
// protocol error and continues. A final unterminated frame is returned like a
// terminated one, then the next call reports io.EOF.
func ReadFrame(r *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	buf := make([]byte, 0, 64<<10)
	for {
		frag, rerr := r.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(frag) > max+1 { // +1 is the terminating newline
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, frag...)
			}
		}
		switch rerr {
		case nil:
			if tooLong {
				return nil, true, nil
			}
			buf = TrimFrameNewline(buf)
			return buf, false, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if tooLong {
				return nil, true, nil
			}
			if len(buf) == 0 {
				return nil, false, io.EOF
			}
			buf = TrimFrameNewline(buf)
			return buf, false, nil
		default:
			return nil, false, rerr
		}
	}
}

// TrimFrameNewline strips the frame's terminating \n (and a \r, so a
// stray CRLF peer decodes like an LF one).
func TrimFrameNewline(buf []byte) []byte {
	if len(buf) > 0 && buf[len(buf)-1] == '\n' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) > 0 && buf[len(buf)-1] == '\r' {
		buf = buf[:len(buf)-1]
	}
	return buf
}

// FrameRequest renders one request as one newline-terminated frame: the
// client's half of the framing. The bytes are the request's JSON encoding plus
// '\n' — exactly what the child's ReadFrame accepts.
func FrameRequest(req Request) ([]byte, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return append(payload, '\n'), nil
}
