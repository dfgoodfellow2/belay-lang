package interp

// RUN-3: the production data backend. `go.sqlite` is the authcore pattern
// applied to rows: a hash-pinned, out-of-process foreign that owns the SQL
// dialect, while the language keeps speaking the dialect-neutral db verbs.
//
// Unlike authcore's one-shot invocation, the data foreign is PERSISTENT: the
// interpreter spawns it once per run (or serve), frames one JSON request per
// line over stdin, reads one JSON response per line from stdout, and closes the
// child at process exit. The child holds the SQLite connection open, so a
// route's writes are visible to the next route without a process spawn.
//
// SQL never crosses this seam in the program direction. The interpreter sends
// verbs and values; the foreign binds every value as a parameter. The scope is
// part of the request so the foreign can push it into the WHERE clause, and
// the store re-applies the same owner/school filter in memory on the way back
// (the belt).
//
// Failure is loud. A crashed or protocol-violating child leaves a pending
// backend error that the next db verb surfaces as E_FOREIGN; it is never
// flattened into a missing row or a silent denial.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/belay-lang/belay/authcore"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// DataTrust is the DECLARED data-plane trust tier plus the resolved signing
// key (trust-arc TR-3). The tier is operator configuration, never sniffed from
// the host: an undeclared gym stays on the keyless local tier, exactly as
// before. In an attested tier the interpreter signs every scoped request with
// this key and the foreign verifies it with the same key (passed by fd).
//
// Key is never printed, formatted, or placed in an error; Source names the
// provenance rung for the tier preamble.
type DataTrust struct {
	Tier      authcore.Tier
	Key       []byte
	KeySource authcore.KeySource
}

// effectiveTier reports the tier in force, defaulting an unset gym to local.
func (t DataTrust) effectiveTier() authcore.Tier {
	if t.Tier == "" {
		return authcore.TierLocal
	}
	return t.Tier
}

// attested reports whether scopes on this gym are MAC'd v2 claims.
func (t DataTrust) attested() bool { return t.effectiveTier().Attested() }

// dbWireValue is one tagged value. Exactly one pointer is non-nil.
type dbWireValue struct {
	I *int64  `json:"i,omitempty"`
	S *string `json:"s,omitempty"`
	A *string `json:"a,omitempty"`
	B *bool   `json:"b,omitempty"`
}

// UnmarshalJSON enforces the codec contract on the interpreter side too: a
// child that sends a multi-pointer or zero-pointer value is a protocol
// violation, not a lossy decode. The decoder's I > S > A > B priority is a
// fallback for the OLD wire, not an invitation to send more than one tag.
func (w *dbWireValue) UnmarshalJSON(data []byte) error {
	type plain dbWireValue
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
		return fmt.Errorf("db wire value must have exactly one of i/s/a/b, got %d", n)
	}
	*w = dbWireValue(p)
	return nil
}

// dbWireScope carries the scope inputs a scoped verb pushes into SQL.
//
// Version selects the wire generation (TR-3):
//
//   - 0/1 (v1, local tier): the plain fields plus the caller-supplied `Now`.
//     Accepted only when the declared tier is local; the preamble says the
//     claim is unattested.
//   - 2 (v2, attested tier): `MAC` is an authcore scope/v1 claim over the
//     fields, `ScopeID` cross-checks the role, and `Now` is ABSENT. The foreign
//     verifies the MAC with its key and stamps liveness with its own clock.
//     Raw `row`/`rows`/`count` ops are absent from this generation.
type dbWireScope struct {
	Version   int    `json:"version,omitempty"`
	Kind      string `json:"kind"`
	Owner     string `json:"owner,omitempty"`
	School    string `json:"school,omitempty"`
	Write     bool   `json:"write,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Now       int64  `json:"now,omitempty"`      // v1 only
	ScopeID   string `json:"scope_id,omitempty"` // v2 only
	MAC       string `json:"mac,omitempty"`      // v2 only
}

type dbWireRow struct {
	Fields map[string]dbWireValue `json:"fields"`
}

type dbRequest struct {
	ID    int64                  `json:"id"`
	Op    string                 `json:"op"`
	Scope *dbWireScope           `json:"scope,omitempty"`
	RowID int64                  `json:"row_id,omitempty"`
	Row   map[string]dbWireValue `json:"row,omitempty"`
	// Field names the row column a scoped aggregate folds (IT-3). It is a
	// field NAME, never SQL: the foreign folds the typed values in Go, so a
	// field atom cannot reach a query string.
	Field string `json:"field,omitempty"`
	// Since is the lower time bound (epoch millis) for a scoped `rows_since`
	// (R2). It is a bind parameter against the store's created_at column, never
	// interpolated into SQL.
	Since int64 `json:"since,omitempty"`
}

type dbResponse struct {
	ID     int64       `json:"id"`
	OK     bool        `json:"ok"`
	Error  string      `json:"error,omitempty"`
	Row    *dbWireRow  `json:"row,omitempty"`
	Rows   []dbWireRow `json:"rows,omitempty"`
	Count  *int64      `json:"count,omitempty"`
	Found  bool        `json:"found,omitempty"`
	Denied bool        `json:"denied,omitempty"`
	SQL    string      `json:"sql,omitempty"`
	// Value is a scoped aggregate's result (IT-3). Empty marks a scope that
	// saw no rows; BadField names the first row whose field was not Int. Both
	// are value-shaped protocol facts, not transport failures: the child
	// answers OK=true and the interpreter maps them to the verb's empty/field
	// stop.
	Value    *int64 `json:"value,omitempty"`
	Empty    bool   `json:"empty,omitempty"`
	BadField string `json:"bad_field,omitempty"`
}

// dbClient owns one persistent belay-db child. Calls are serialized: the DB
// verbs are request/response, and one connection is the foreign's model.
type dbClient struct {
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	stderr      *lockedBuffer
	timeout     time.Duration
	scratch     string
	confinement string

	mu       sync.Mutex
	nextID   int64
	closed   bool
	waitOnce sync.Once
}

// lockedBuffer is a bounded, thread-safe stderr sink. The reader goroutine
// writes while a failing call reads the tail, so a plain bytes.Buffer would
// race.
type lockedBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	limit   int
	dropped bool
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) <= remaining {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:remaining])
			b.dropped = true
		}
	} else if len(p) > 0 {
		b.dropped = true
	}
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.buf.String()
	if b.dropped {
		s += "\n[output truncated by the harness]"
	}
	return s
}

// SetDataTrust installs the DECLARED data-plane tier before SetDBForeign. It
// must be called before the child spawns; a later call does not re-sign an
// already-running foreign.
//
// T-4: an attested tier also anchors the `time` capability to the deployment
// authority. The same host clock that the TR-3 foreign stamps scope liveness
// with (v2 scopes omit `now`) is injected here, so a program cannot read a
// logical clock in an attested deployment. Local/gym tiers stay logical unless
// serve injects its wall clock separately.
func (g *Gym) SetDataTrust(t DataTrust) {
	g.dataTrust = t
	if t.attested() && g.wallClock == nil {
		g.SetWallClock(func() int64 { return time.Now().UnixMilli() })
	}
}

// DataTrust reports the data-plane tier in force (local when unset), for the
// run/serve tier preamble.
func (g *Gym) DataTrust() DataTrust { return g.dataTrust }

// defaultDBEngine is the engine selected when no foreign declares an `engine:`
// clause. It is the sqlite child (pack-ization increment 2): every pre-pack
// program declares `foreign trusted go.sqlite (...)` with no engine field and
// resolves here, byte-identical to the pre-pack selection.
const defaultDBEngine = "go.sqlite"

// dbEngineDialects maps a declared engine name to the backend's banner label.
// The label is derived from the declaration, not a hardcoded literal, so the
// Postgres pack (increment 3) extends this table without touching the banner.
// The set opened for `go.postgres` in pack-ization increment 1: check accepts
// the name, and the run banner reads `postgres` the moment the pack's child
// exists. Until then the child seam refuses honestly (startDBClient).
var dbEngineDialects = map[string]string{
	"go.sqlite":   "sqlite",
	"go.postgres": "postgres",
}

// dbEngineChildren names the persistent child binary each engine resolves to
// (design-sqlite-postgres-spec §1.1: one distinct executable per engine, so a
// `binary_sha256` pin never covers two dialects). It exists so the child seam's
// not-built refusal can name the missing child honestly instead of the generic
// no-binary diagnostic.
var dbEngineChildren = map[string]string{
	defaultDBEngine: "belay-db",
	"go.postgres":   "belay-db-pg",
}

// engineNameFor resolves the effective engine name for a declaration: the
// declared `engine:` clause, or the sqlite child when none is named.
func engineNameFor(decl *syntax.ForeignDecl) string {
	if decl != nil && decl.Engine != "" {
		return decl.Engine
	}
	return defaultDBEngine
}

// dialectForEngine returns the banner label for an engine name, or "unknown"
// for a name outside the table (unreachable behind the checker's closed set).
func dialectForEngine(engine string) string {
	if label, ok := dbEngineDialects[engine]; ok {
		return label
	}
	return "unknown"
}

// DBEngineDecl resolves the program's database engine declaration (pack-ization
// increment 2). The engine is the foreign whose `engine:` clause names one; when
// no foreign declares an engine, the sqlite child is the default — the pre-pack
// behavior, byte-identical. More than one engine is a refusal, never a guess.
func (p *Program) DBEngineDecl() (*syntax.ForeignDecl, *belayerr.Err) {
	var engine *syntax.ForeignDecl
	for _, d := range p.Foreigns {
		if d == nil || d.Engine == "" {
			continue
		}
		if engine != nil {
			return nil, belayerr.ForeignFailure(1, 1, d.Name,
				"more than one engine declaration (also `"+engine.Name+"`)",
				"one `engine:` clause per program; the declaration names the db engine",
				"remove one `engine:` clause")
		}
		engine = d
	}
	if engine != nil {
		return engine, nil
	}
	return p.Foreigns[defaultDBEngine], nil
}

// SetDBForeign installs the persistent data foreign when its declaration is
// mapped. An unmapped foreign leaves ScratchDB in place, so a run without
// --foreign is byte-identical to the sandbox tier. The database path is already
// resolved and confined by the driver; this method only spawns the child and
// checks its binary pin.
func (g *Gym) SetDBForeign(decl *syntax.ForeignDecl, dbPath string, seed int64) *belayerr.Err {
	if decl == nil || g.foreign == nil || !g.foreign.Has(decl.Name) {
		return nil
	}
	client, err := startDBClient(g.foreign, decl, dbPath, seed, g.dataTrust)
	if err != nil {
		return err
	}
	if old, ok := g.db.(interface{ Close() error }); ok {
		_ = old.Close()
	}
	g.db = &dbForeignStore{client: client, trust: g.dataTrust}
	g.dbName = decl.Name
	g.dbDialect = dialectForEngine(engineNameFor(decl))
	g.dbConfinement = client.confinement
	return nil
}

// DBBackend names the active data backend for the run banner. The dialect label
// is derived from the resolved engine, so the banner follows the declaration.
func (g *Gym) DBBackend() string {
	if g.dbName != "" {
		return g.dbName + " (" + g.dbDialect + " foreign, persistent)"
	}
	return "scratch (deterministic sandbox rows)"
}

// DBConfinement describes the data foreign's filesystem confinement, or "" when
// ScratchDB is active.
func (g *Gym) DBConfinement() string { return g.dbConfinement }

// Close tears down the persistent data child. It is safe on ScratchDB.
func (g *Gym) Close() {
	if c, ok := g.db.(interface{ Close() error }); ok {
		_ = c.Close()
	}
}

// takeStoreError surfaces a pending backend failure as a loud E_FOREIGN. The
// store cannot return an error through the RowStore interface (the verbs have
// value-shaped results), so it parks the failure and the gym checks after every
// db call.
func (g *Gym) takeStoreError(line, col int) *belayerr.Err {
	f, ok := g.db.(interface{ TakeBackendError() string })
	if !ok {
		return nil
	}
	msg := f.TakeBackendError()
	if msg == "" {
		return nil
	}
	name := g.dbName
	if name == "" {
		name = "db"
	}
	return belayerr.ForeignFailure(line, col, name, msg,
		"the db foreign is a persistent child; a crash or protocol violation is fatal, never a silent missing row",
		"check the foreign binary, its GLIBC/runtime, and the database path's permissions")
}

// dbForeignStore implements RowStore over the persistent child. It is the
// foreign-child store, dialect-agnostic by construction: every method speaks
// the newline-JSON child protocol (ops, scopes, tagged values), never SQL, so
// the same adapter serves the bundled sqlite child and any pack-shipped child
// alike (menu 4.5: the former `sqliteStore` name was a lie the moment a second
// dialect entered the closed set). ScratchDB keeps its own name — it is the
// in-memory deterministic store, not a foreign.
type dbForeignStore struct {
	client *dbClient
	trust  DataTrust

	mu      sync.Mutex
	pending string
}

func (s *dbForeignStore) setErr(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.pending = err.Error()
	s.mu.Unlock()
}

// TakeBackendError returns and clears the parked failure.
func (s *dbForeignStore) TakeBackendError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := s.pending
	s.pending = ""
	return msg
}

func (s *dbForeignStore) call(req dbRequest) (dbResponse, bool) {
	resp, err := s.client.call(req)
	if err != nil {
		s.setErr(err)
		return dbResponse{}, false
	}
	return resp, true
}

func (s *dbForeignStore) Close() error { return s.client.Close() }

func (s *dbForeignStore) Row(id int64) (*RowValue, bool) {
	resp, ok := s.call(dbRequest{Op: "row", RowID: id})
	if !ok || !resp.Found || resp.Row == nil {
		return nil, false
	}
	row, err := wireRowToValue(resp.Row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return row, true
}

func (s *dbForeignStore) Rows() []*RowValue {
	resp, ok := s.call(dbRequest{Op: "rows"})
	if !ok {
		return nil
	}
	out, err := wireRowsToValues(resp.Rows)
	if err != nil {
		s.setErr(err)
		return nil
	}
	return out
}

func (s *dbForeignStore) Count() int64 {
	resp, ok := s.call(dbRequest{Op: "count"})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

func (s *dbForeignStore) RowsFor(sv ScopeValue, nowMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return nil
	}
	resp, ok := s.call(dbRequest{Op: "rows_for", Scope: scope})
	if !ok {
		return nil
	}
	rows, err := wireRowsToValues(resp.Rows)
	if err != nil {
		s.setErr(err)
		return nil
	}
	out := make([]*RowValue, 0, len(rows))
	for _, row := range rows {
		if scopeVisible(sv, row) {
			out = append(out, row)
		}
	}
	return out
}

func (s *dbForeignStore) CountFor(sv ScopeValue, nowMillis int64) int64 {
	if scopeExpiredAt(sv, nowMillis) {
		return 0
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return 0
	}
	resp, ok := s.call(dbRequest{Op: "count_for", Scope: scope})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

// RowsSince is the scoped `rows_since(t)` range query (R2). The foreign pushes
// the SAME scopeWhere predicate as rows_for plus `created_at >= ?`, and the
// interpreter re-applies the scopeVisible belt before returning, so the time
// bound can never widen the scope.
func (s *dbForeignStore) RowsSince(sv ScopeValue, nowMillis, sinceMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return nil
	}
	resp, ok := s.call(dbRequest{Op: "rows_since", Scope: scope, Since: sinceMillis})
	if !ok {
		return nil
	}
	rows, err := wireRowsToValues(resp.Rows)
	if err != nil {
		s.setErr(err)
		return nil
	}
	out := make([]*RowValue, 0, len(rows))
	for _, row := range rows {
		if scopeVisible(sv, row) {
			out = append(out, row)
		}
	}
	return out
}

// AggregateFor folds an Int field over a scope's rows in the data foreign
// (IT-3). The foreign applies the SAME scopeWhere predicate rows_for uses and
// re-checks the belt (rowVisible) before folding, so an aggregate cannot widen
// the scope. A transport failure returns AggEmpty and parks the backend error:
// the gym's takeStoreError then raises E_FOREIGN, exactly as for the row verbs.
// A bad field is a value-shaped AggBadField, which the verb layer turns into a
// fail-closed E_RUNTIME (never a silently skipped row).
func (s *dbForeignStore) AggregateFor(sv ScopeValue, nowMillis int64, op, field string) (int64, AggStatus) {
	if scopeExpiredAt(sv, nowMillis) {
		return 0, AggEmpty
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return 0, AggEmpty
	}
	resp, ok := s.call(dbRequest{Op: op + "_for", Scope: scope, Field: field})
	if !ok {
		return 0, AggEmpty
	}
	if resp.BadField != "" || resp.Empty || resp.Value == nil {
		if resp.BadField != "" {
			return 0, AggBadField
		}
		return 0, AggEmpty
	}
	return *resp.Value, AggValue
}

func (s *dbForeignStore) RowFor(sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbRequest{
		Op:    "row_for",
		Scope: scope,
		RowID: id,
	})
	if !ok || !resp.Found || resp.Row == nil {
		return nil, false
	}
	row, err := wireRowToValue(resp.Row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, row) {
		return nil, false
	}
	return row, true
}

func (s *dbForeignStore) UpdateFor(sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	existing, ok := s.RowFor(sv, nowMillis, id)
	if !ok {
		return nil, false
	}
	// The provider guard: identity columns are pinned.
	for _, key := range []string{"owner", "school"} {
		if got, present := row.Fields[key]; present && got != existing.Fields[key] {
			return nil, false
		}
	}
	fields, err := rowToWire(row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbRequest{
		Op:    "update_for",
		Scope: scope,
		RowID: id,
		Row:   fields,
	})
	if !ok || resp.Denied || !resp.Found || resp.Row == nil {
		return nil, false
	}
	updated, err := wireRowToValue(resp.Row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return updated, true
}

// InsertFor adds a NEW row owned by the scope's identity. It mirrors UpdateFor:
// a write-scope guard, then the request row over the wire, and the foreign
// stamps the identity columns (owner/school/id) and created_at — never from the
// request — so an inserted row is always the scope's own. A read scope, an
// expired scope, or a nil row returns false (the verb maps false to
// DbError.denied). The returned row is the store's stamped copy, re-checked
// against the scopeVisible belt so a foreign bug that widened the scope cannot
// hand back a row the scope must not see.
func (s *dbForeignStore) InsertFor(sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	fields, err := rowToWire(row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbRequest{
		Op:    "insert_for",
		Scope: scope,
		Row:   fields,
	})
	if !ok || resp.Denied || resp.Row == nil {
		return nil, false
	}
	inserted, err := wireRowToValue(resp.Row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, inserted) {
		return nil, false
	}
	return inserted, true
}

func (s *dbForeignStore) DeleteFor(sv ScopeValue, nowMillis int64, id int64) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	if _, ok := s.RowFor(sv, nowMillis, id); !ok {
		return false
	}
	scope, ok := s.scopeWire(sv, nowMillis)
	if !ok {
		return false
	}
	resp, ok := s.call(dbRequest{
		Op:    "delete_for",
		Scope: scope,
		RowID: id,
	})
	return ok && !resp.Denied
}

// scopeWire renders the request scope for the declared tier. Local emits the
// v1 plain claim (with the caller-supplied `now`, exactly as today); an
// attested tier emits the v2 MAC'd claim with NO `now` — the foreign's clock is
// authoritative. A signing failure parks a loud backend error and refuses the
// call: it never falls back to an unauthenticated claim.
func (s *dbForeignStore) scopeWire(sv ScopeValue, nowMillis int64) (*dbWireScope, bool) {
	sc, err := scopeToWire(sv, nowMillis, s.trust)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return sc, true
}

func scopeToWire(sv ScopeValue, nowMillis int64, trust DataTrust) (*dbWireScope, error) {
	if !trust.attested() {
		return &dbWireScope{
			Version:   1,
			Kind:      sv.Scope,
			Owner:     sv.User,
			School:    sv.School,
			Write:     sv.Write,
			ExpiresAt: sv.ExpiresAt,
			Now:       nowMillis,
		}, nil
	}
	// TR-2's canonical encoder refuses an unattested scope with no expiry and
	// unknown/empty role mappings. In the attested tier that is a refusal, not
	// a silent zero-expiry claim.
	claim := authcore.ScopeClaim{
		Kind:      sv.Scope,
		Owner:     sv.User,
		School:    sv.School,
		Write:     sv.Write,
		ExpiresAt: sv.ExpiresAt,
		ScopeID:   sv.Scope,
	}
	mac, err := claim.MAC(trust.Key)
	if err != nil {
		return nil, err
	}
	return &dbWireScope{
		Version:   2,
		Kind:      claim.Kind,
		Owner:     claim.Owner,
		School:    claim.School,
		Write:     claim.Write,
		ExpiresAt: claim.ExpiresAt,
		ScopeID:   claim.ScopeID,
		MAC:       mac,
	}, nil
}

func rowToWire(row *RowValue) (map[string]dbWireValue, error) {
	out := make(map[string]dbWireValue, len(row.Fields))
	for k, v := range row.Fields {
		w, err := valueToWire(v)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", k, err)
		}
		out[k] = w
	}
	return out, nil
}

func valueToWire(v Value) (dbWireValue, error) {
	switch x := v.(type) {
	case IntValue:
		n := int64(x)
		return dbWireValue{I: &n}, nil
	case StringValue:
		s := string(x)
		return dbWireValue{S: &s}, nil
	case AtomValue:
		a := string(x)
		return dbWireValue{A: &a}, nil
	case BoolValue:
		b := bool(x)
		return dbWireValue{B: &b}, nil
	default:
		return dbWireValue{}, fmt.Errorf("value of type %s has no db wire representation", TypeName(v))
	}
}

func wireToValue(w dbWireValue) (Value, error) {
	switch {
	case w.I != nil:
		return IntValue(*w.I), nil
	case w.S != nil:
		return StringValue(*w.S), nil
	case w.A != nil:
		return AtomValue(*w.A), nil
	case w.B != nil:
		return BoolValue(*w.B), nil
	}
	return nil, fmt.Errorf("empty tagged value")
}

func wireRowToValue(row *dbWireRow) (*RowValue, error) {
	if row == nil {
		return nil, fmt.Errorf("nil row")
	}
	fields := make(map[string]Value, len(row.Fields))
	for k, w := range row.Fields {
		v, err := wireToValue(w)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", k, err)
		}
		fields[k] = v
	}
	return &RowValue{Fields: fields}, nil
}

func wireRowsToValues(rows []dbWireRow) ([]*RowValue, error) {
	out := make([]*RowValue, 0, len(rows))
	for i := range rows {
		row, err := wireRowToValue(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// startDBClient resolves, pins, and spawns the persistent child. The child
// inherits the sandboxed tier's Landlock ruleset when the kernel supports it,
// with the database's directory as the one extra read/write grant. On hosts
// without Landlock the trusted declaration plus the interpreter's path
// confinement is the documented (and recorded) fallback.
func startDBClient(h *Harness, decl *syntax.ForeignDecl, dbPath string, seed int64, trust DataTrust) (*dbClient, *belayerr.Err) {
	bin := h.Binaries[decl.Name]
	if bin == "" {
		// The not-built refusal (pack-ization increment 1): a declaration
		// naming a non-default engine has no child in this build — the pack
		// ships the child, so until it is built the honest state is a loud
		// refusal naming the engine and the pack, never a silent fallback to
		// the sqlite child (design-sqlite-postgres-spec §2, increment 1).
		if engine := engineNameFor(decl); engine != defaultDBEngine {
			if child := dbEngineChildren[engine]; child != "" {
				return nil, belayerr.ForeignFailure(1, 1, decl.Name,
					"the "+engine+" engine's child ("+child+") is not built — the pack ships it; see .redteam/design-sqlite-postgres-spec.md §2",
					"the engine name is already legal at check; only the child is missing",
					"map the child when it is built: --foreign "+decl.Name+"=path/to/"+child)
			}
		}
		return nil, belayerr.ForeignNoBinary(1, 1, decl.Name)
	}
	path, err := resolveForeignBinary(bin)
	if err != nil {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, err.Error(),
			"pass --foreign "+decl.Name+"=path with an executable path",
			"or build the foreign binary first")
	}
	if want := h.ExpectedBinaryHash[decl.Name]; want != "" {
		got, hashErr := fileSHA256(path)
		if hashErr != nil {
			got = ""
		}
		if hashErr != nil || got != strings.ToLower(want) {
			return nil, belayerr.ForeignBinaryMismatch(1, 1, decl.Name, path, want, got)
		}
	}

	scratch, err := os.MkdirTemp("", "belay-db-")
	if err != nil {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "create scratch dir: "+err.Error())
	}

	argv := []string{path}
	confinement := "path-confined (trusted declaration; landlock unavailable or disabled)"
	dbRoot := filepath.Dir(dbPath)
	if h.Enforce && landlockAvailable() {
		self, exeErr := os.Executable()
		if exeErr == nil {
			argv = []string{self, ForeignSandboxArg, scratch, path, dbRoot}
			confinement = "landlock (read/write beneath " + dbRoot + " only)"
		}
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = scratch
	// Minimal environment plus the values the protocol needs. The child is
	// launched through the Landlock shim when available, and the shim's exec
	// drops argv beyond its own arguments, so the path/seed/tier travel as
	// environment (never as a SQL fragment, never as a caller-supplied clock).
	tier := trust.effectiveTier()
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + scratch,
		"TMPDIR=" + scratch,
		"LANG=C",
		"TZ=UTC",
		"BELAY_DB_PATH=" + dbPath,
		"BELAY_DB_SEED=" + strconv.FormatInt(seed, 10),
		// The DECLARED data tier travels to the foreign through the shim's
		// inherited environment. The foreign enforces the downgrade rule: v1 is
		// accepted only in `local`; an attested tier verifies a v2 scope MAC.
		"BELAY_DB_TIER=" + string(tier),
	}
	var extraFiles []*os.File
	if trust.attested() {
		// The interpreter and the foreign share the process key over an
		// inherited descriptor (fd 3), never the environment: a second consumer
		// that opens the pipe does not know the key, so it cannot forge a scope.
		// The Landlock shim execs the foreign and preserves the descriptor.
		env = append(env, "BELAY_DB_KEY_FD="+strconv.Itoa(authcore.SupervisorKeyFD))
		pr, pw, perr := os.Pipe()
		if perr != nil {
			os.RemoveAll(scratch)
			return nil, belayerr.ForeignFailure(1, 1, decl.Name, "key pipe: "+perr.Error())
		}
		go func() {
			_, _ = pw.Write(trust.Key)
			_ = pw.Close()
		}()
		extraFiles = append(extraFiles, pr)
	} else {
		// The local trusted consumer: it owns the language's db verbs, including
		// the unscoped `db.row/rows/count` that the checker admits on DbRead. The
		// flag is carried through the shim's environment (the shim drops argv).
		// An attested tier does NOT set it; the raw surface is absent there.
		env = append(env, "BELAY_DB_ADMIN=1")
	}
	cmd.Env = env
	cmd.ExtraFiles = extraFiles
	stdin, err := cmd.StdinPipe()
	if err != nil {
		os.RemoveAll(scratch)
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "stdin pipe: "+err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		os.RemoveAll(scratch)
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "stdout pipe: "+err.Error())
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		os.RemoveAll(scratch)
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "stderr pipe: "+err.Error())
	}
	c := &dbClient{
		cmd:         cmd,
		stdin:       stdin,
		stdout:      bufio.NewReaderSize(stdout, 1<<20),
		stderr:      &lockedBuffer{limit: harnessStderrLimit},
		timeout:     h.timeout(),
		scratch:     scratch,
		confinement: confinement,
	}
	if err := cmd.Start(); err != nil {
		for _, f := range extraFiles {
			_ = f.Close()
		}
		os.RemoveAll(scratch)
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "spawn: "+err.Error(),
			"the data foreign is spawned once at run start")
	}
	// The child holds its own descriptor; the parent's copy is no longer needed.
	for _, f := range extraFiles {
		_ = f.Close()
	}
	go func() { _, _ = io.Copy(c.stderr, stderrPipe) }()

	// Handshake: a child that cannot open or initialize the database exits
	// before any body runs, so the failure is reported at startup rather than
	// surfacing as a mysterious missing row later.
	if _, cerr := c.call(dbRequest{Op: "health"}); cerr != nil {
		_ = c.Close()
		return nil, belayerr.ForeignFailure(1, 1, decl.Name,
			"the data foreign did not start: "+cerr.Error(),
			"the child opens and seeds the database before the run body executes",
			"check the db path, its permissions, and that the binary is the audited build")
	}
	return c, nil
}

func (c *dbClient) call(req dbRequest) (dbResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return dbResponse{}, fmt.Errorf("belay-db is not running")
	}
	c.nextID++
	req.ID = c.nextID
	payload, err := json.Marshal(req)
	if err != nil {
		return dbResponse{}, fmt.Errorf("encode request: %w", err)
	}
	if _, err := c.stdin.Write(append(payload, '\n')); err != nil {
		c.shutdownLocked()
		return dbResponse{}, c.failure("write request: " + err.Error())
	}

	type result struct {
		line []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := c.stdout.ReadBytes('\n')
		ch <- result{line: line, err: err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			c.shutdownLocked()
			return dbResponse{}, c.failure("connection lost: " + r.err.Error())
		}
		var resp dbResponse
		if err := json.Unmarshal(r.line, &resp); err != nil {
			c.shutdownLocked()
			return dbResponse{}, c.failure("protocol violation: " + err.Error())
		}
		if !resp.OK {
			msg := resp.Error
			if msg == "" {
				msg = "the foreign reported failure without an error message"
			}
			return resp, fmt.Errorf("%s", msg)
		}
		return resp, nil
	case <-time.After(c.timeout):
		c.shutdownLocked()
		return dbResponse{}, c.failure(fmt.Sprintf("call exceeded its %s timeout and was killed", c.timeout))
	}
}

// failure appends the child's stderr tail, but never response data.
func (c *dbClient) failure(prefix string) error {
	if tail := strings.TrimSpace(c.stderr.String()); tail != "" {
		return fmt.Errorf("%s: %s", prefix, truncate(tail, 400))
	}
	return fmt.Errorf("%s", prefix)
}

// shutdownLocked closes the pipes, kills the child, and waits. The caller holds
// c.mu; c.waitOnce makes a later Close idempotent.
func (c *dbClient) shutdownLocked() {
	c.closed = true
	_ = c.stdin.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	c.waitOnce.Do(func() { _ = c.cmd.Wait() })
}

func (c *dbClient) Close() error {
	c.mu.Lock()
	if !c.closed {
		// A clean child exits when stdin closes; the timeout is the backstop
		// for one that ignores EOF.
		c.closed = true
		_ = c.stdin.Close()
		done := make(chan struct{})
		go func() {
			c.waitOnce.Do(func() { _ = c.cmd.Wait() })
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			if c.cmd.Process != nil {
				_ = c.cmd.Process.Kill()
			}
			<-done
		}
	}
	c.mu.Unlock()
	os.RemoveAll(c.scratch)
	return nil
}
