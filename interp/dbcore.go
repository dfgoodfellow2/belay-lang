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
// the store re-applies the same owner/org filter in memory on the way back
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/internal/dbseal"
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

// attested reports whether scopes on this gym are MAC'd claims.
func (t DataTrust) attested() bool { return t.effectiveTier().Attested() }

// dbChild is ONE pipe to one persistent belay-db child process: the command,
// its stdin/stdout, its stderr sink, its scratch dir, and its confinement
// banner. A child is a PEER, never a primary: every child of a set is spawned
// with the same path, the same declared engine, and the same delivered
// environment, and each holds ALL declared tables (req b — the declare
// broadcast), so any child can serve any op the policy routes to it (req e).
//
// The child's own internal dispatch is UNCHANGED by the set (req f): inside a
// child, reads parallel in its Go loop and writes serialize against the store
// — that structure is per-child, load-bearing, and the pool is a PARENT-side
// abstraction over N copies of the same child, never a new kind of child.
//
// The child's mutable state (closed, waitOnce) is mutated only while the
// OWNING dbClient's mutex is held — the set manager owns the wire, one
// serialized round-trip at a time (§2.3).
type dbChild struct {
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	stderr      *lockedBuffer
	scratch     string
	confinement string

	closed   bool
	waitOnce sync.Once
}

// dbClient is the CHILD-SET MANAGER (design-concurrency §5.5, the
// writer-pool-ready shape): it owns 1..N child pipes, routes every data op
// through the pluggable dbRoutePolicy, and matches every response by a
// SET-WIDE Request.ID. The v1 set is size 1 (dbChildSetSize) and the v1
// policy is routeAll, so the wire traffic is byte-identical to the
// single-pipe client this replaced; the future pool (§7 I8) changes the
// set's size and the policy — nothing else. The four bake-ins §5.5(g)
// forbids are absent BY CONSTRUCTION here: the ID counter is set-wide (a),
// declare is a broadcast to every child (b), no claim carries child identity
// (c), and the framing carries no routing field (g-iv).
type dbClient struct {
	// children is the set, index-stable from startDBClient onward: the
	// declare broadcast addressed every member in this order, and the policy
	// routes over this order. The set never re-orders and never re-keys.
	children childSet
	// policy routes every data op (req e). It is fixed at construction —
	// v1's routeAll; the pool swaps the function, not the call path.
	policy  dbRoutePolicy
	timeout time.Duration
	// confinement describes the set's confinement banner (identical for
	// every member, so the first child's is the banner).
	confinement string

	mu sync.Mutex
	// nextID is the SET-WIDE Request.ID counter (req a): ONE per-CLIENT
	// counter assigns every request's ID across every pipe — never a
	// per-pipe counter, the exact bake-in §5.5(a) forbids (a collision
	// between two pipes' counters would be a correctness bug the day the set
	// grows). v1 behavior unchanged: one counter, one pipe, same wire bytes.
	nextID int64
	closed bool
}

// dbChildSetSize is the set's size (§5.5: the pool increment widens exactly
// this constant and the policy — nothing else). v1 is one child = one SQLite
// writer: the serve door is concurrent (route bodies run behind the bounded
// --max-in-flight admission gate), so the child is the single-writer
// serialization point — db throughput is one child round-trip at a time
// regardless of the flag. The writer pool is the I8 rider (the writer-gate vs
// round-robin ruling, §5.5's "what the pool does NOT solve"), named here, not
// made here.
const dbChildSetSize = 1

// childSet is the read-only view of the set a routing policy routes over:
// every member holds every declared table (req b), so any child can serve
// any op. The order is the set's stable construction order.
type childSet []*dbChild

// childRef names one child of a set for one routed op: the set index the
// manager dereferences after the policy returns. A policy that names a child
// outside the set is a programming error; the manager refuses it fail-closed
// rather than guessing a child.
type childRef int

// dbOp is one op about to cross a child pipe, as the routing policy sees it:
// the request WITH its set-wide ID already assigned (req a — the counter
// assigns before the policy runs, so an ID exists no matter which child the
// policy names) plus the write classification the pool's read/write split
// routes on.
type dbOp struct {
	req dbproto.Request
}

// write reports whether the op mutates the store: the three scoped write ops
// are the write class (the raw row/rows/count surface is admin-only and the
// v1 serve's db reads ride the *_for family); declare and health are set
// operations that never route — they ride the broadcast (req b).
func (o dbOp) write() bool {
	switch o.req.Op {
	case dbproto.OpUpdateFor, dbproto.OpInsertFor, dbproto.OpDeleteFor,
		dbproto.OpUpsertFor, dbproto.OpDeleteForKey:
		return true
	}
	return false
}

// dbRoutePolicy routes one op to one child of the set (req e). PARENT-SIDE
// only: the framing never learns which pipe carried an op (req g-iv — the
// wire carries no "which child" field; routing is policy over identical
// children), and the child protocol never gains set-awareness (req f). The
// future pool lands as a new function plus its tests, not a rewrite of the
// call path.
//
// The seam is PLUMBED for one more route than v1 serves (design-record-surface
// §5.3, I5 — plumbed, not programmed): the **rawTransport route**, the pack-SQL
// seam's transport — a child-side route that takes a high-throughput stream (a
// bulk COPY / a direct SQL batch) instead of the JSON frame loop, for PACK-OWNED
// SQL executed values-only (§5.1: the SQL text lives in the pack's audited,
// manifest-pinned body; the program passes bound values, never SQL text). The
// route is NAMED here, never implemented: no op, no wire tag, no child handler
// lands with it in this arc. The signature already admits it without change —
// the two decisions a raw-transport route needs both live inside this shape:
//
//   - WHICH CHILD: the return (childRef) — the raw-transport route is a route
//     to a child of the SAME set, never a second connection path (§5.2 (d):
//     pack SQL runs through the same child-set, the same guarded, scoped
//     request/response discipline);
//   - WHICH TRANSPORT: the policy IMPLEMENTATION is the decision point — a
//     future raw-transport policy classifies the ops it routes (dbOp is a
//     parent-side struct: it widens without changing this signature) and the
//     transport itself is that policy's child-side handler. The pluggability
//     the seam exists for (TestDBRoutePolicyPluggable) is the extension point;
//     routeAll stays transport-blind, so v1 behavior is unchanged until a
//     future policy is installed.
//
// The pack itself is NOT built here — pack-owned SQL is a future pack design
// (design-record-surface §5 is the recorded contract that arc executes
// against, §5.2 the four dangers it must carry: the re-audit step, the belt
// shifting to the pack's reviewed code, the honest-limits surface outside the
// verb guarantees, and the same-child-set concurrency rule).
type dbRoutePolicy func(op dbOp, set childSet) childRef

// routeAll is v1's policy: every op to the single child (set size 1 — the
// degenerate broadcast). It is deliberately NOT a pool policy: at any wider
// size it would pin every op to child 0, which is why widening the set
// replaces the policy (req e).
func routeAll(dbOp, childSet) childRef { return 0 }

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

// dbEngineDialects maps a declared engine name to the backend's banner label.
// The label is derived from the declaration, not a hardcoded literal, so the
// Postgres pack (increment 3) extends this table without touching the banner.
// The set opened for `go.postgres` in pack-ization increment 1: check accepts
// the name, and the run banner reads `postgres` the moment the pack's child
// exists. Until then the child seam refuses honestly (startDBClient). There is
// no default row and no default engine (ruling 6): SQLite is a pack like
// Postgres, so an engine the declaration does not name is not resolved at all.
var dbEngineDialects = map[string]string{
	"go.sqlite":   "sqlite",
	"go.postgres": "postgres",
}

// dbEngineChildren names the persistent child binary each engine resolves to
// (design-sqlite-postgres-spec §1.1: one distinct executable per engine, so a
// `binary_sha256` pin never covers two dialects). It exists so the child seam's
// not-built refusal can name the missing child honestly instead of the generic
// no-binary diagnostic. A declaration with no `engine:` clause resolves to no
// child at all: the doors refuse it with E_ENGINE_UNDECLARED (DBEngineDecl).
var dbEngineChildren = map[string]string{
	"go.sqlite":   "belay-db",
	"go.postgres": "belay-db-pg",
}

// dbEngineNeedsDSN reports whether an engine connects through a store-sourced
// DSN instead of a file path (pack-ization increment 4; ruling 4.2). Only
// `go.postgres` does today: its connection string is the secret `postgres.dsn`
// in the unlocked `.belay-secrets` store, resolved in cmd/belay at the run and
// serve doors and carried to this seam as the dbDSN parameter. The sqlite
// child owns a file path and needs no DSN.
func dbEngineNeedsDSN(engine string) bool { return engine == "go.postgres" }

// DBEngineNeedsDSN is the exported half of the DSN seam the run/serve doors
// use to decide whether the `postgres.dsn` secret must be resolved before the
// db foreign spawns (design-sqlite-postgres-spec §1.3). It resolves the engine
// exactly as the child seam does; a declaration with no `engine:` clause names
// no engine at all (ruling 6 — no default), so it never needs a DSN.
func DBEngineNeedsDSN(decl *syntax.ForeignDecl) bool {
	return decl != nil && decl.Engine != "" && dbEngineNeedsDSN(decl.Engine)
}

// DBEngineNeedsSealKey is the sealed-at-rest seam the run/serve doors use to
// decide whether the `db.key` secret must be resolved before the db foreign
// spawns (storage-generalization §9, I6): a mapped engine seals its fields
// blobs by default, and only the declaration's `plain` word opts out. A
// declaration with no `engine:` clause names no engine at all (ruling 6), so
// it never needs a key here (the doors refuse it as E_ENGINE_UNDECLARED
// before this seam is consulted).
func DBEngineNeedsSealKey(decl *syntax.ForeignDecl) bool {
	return decl != nil && decl.Engine != "" && !decl.Plain
}

// DBSeal carries the resolved at-rest seal delivery (storage-generalization
// §9, I6): the era-prefixed current key and the optional previous-era key,
// exactly as the doors read them from the unlocked secrets store (`db.key`
// and `db.key.prev`, the `postgres.dsn` pattern). The zero value means the
// DECLARED plaintext mode — reachable only when the engine declaration said
// `plain`, never when a sealed engine failed to resolve its key (the doors
// refuse that fail-closed, and startDBClient backs the refusal up).
type DBSeal struct {
	Key  string
	Prev string
}

// dialectForEngine returns the banner label for an engine name, or "unknown"
// for a name outside the table (unreachable behind the checker's closed set).
func dialectForEngine(engine string) string {
	if label, ok := dbEngineDialects[engine]; ok {
		return label
	}
	return "unknown"
}

// DBEngineDecl resolves the program's database engine declaration
// (pack-ization increment 2, storage-generalization ruling 6). The engine is
// the foreign whose `engine:` clause names one; a program with no engine
// clause resolves to NO db foreign — the sqlite privilege is gone, so an
// unmapped db-shaped declaration stays inert and the sandbox tier answers it.
// More than one engine is a refusal, never a guess.
//
// mapped is the door's `--foreign` mapping (name → mapped). A MAPPED db
// foreign with no `engine:` clause is the ruling-6 break made loud: the
// pre-pack spelling used to default to the sqlite child, and defaulting is
// exactly the privilege ruling 6 refuses — E_ENGINE_UNDECLARED names the
// foreign and the closed engine set. The declaration's NAME in the engine
// set is what marks it db-intended; a mapped foreign of any other family
// (auth, json, a probe binary) is not a db mapping and never refuses here.
func (p *Program) DBEngineDecl(mapped map[string]bool) (*syntax.ForeignDecl, *belayerr.Err) {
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
	for _, d := range p.Foreigns {
		if d == nil || d.Engine != "" || !mapped[d.Name] {
			continue
		}
		if dbEngineDialects[d.Name] == "" {
			continue
		}
		return nil, belayerr.EngineUndeclared(1, 1, d.Name)
	}
	return nil, nil
}

// SetDBForeign installs the persistent data foreign when its declaration is
// mapped. An unmapped foreign leaves ScratchDB in place, so a run without
// --foreign is byte-identical to the sandbox tier. The database path is already
// resolved and confined by the driver; this method only spawns the child and
// checks its binary pin.
//
// The dbDSN parameter is the pack-ization increment 4 seam: the connection
// string for a DSN-driven engine (go.postgres), resolved in cmd/belay from the
// unlocked secrets store (`postgres.dsn`, ruling 4.2) and carried here to the
// child's spawn env — never argv, never the wire, never logged. An engine that
// needs a DSN and gets "" fails loudly in startDBClient; go.sqlite ignores the
// value (the flat string is the chosen seam shape: one field today, a struct
// would be speculative). There is no seed parameter: the child creates the
// declared table EMPTY (storage-generalization I5, ruling 5) — the only
// seeding is the scaffold's `--seed` route or the app's own inserts.
//
// The seal parameter is the sealed-at-rest seam (§9, I6): the era-prefixed
// keys the doors resolved from the unlocked store (`db.key`, optional
// `db.key.prev`), or the zero value for the DECLARED plaintext mode. A sealed
// engine with an empty Key refuses here (the interp-side backstop of the
// doors' fail-closed resolution) — a missing key never becomes a silent
// plaintext store.
//
// The declared `rows` schemas are the run's table surface (storage-
// generalization §3.1, the multi-table wire): EVERY declared schema becomes
// its own declare op's metadata the child receives at spawn (one OpDeclare
// per table, in sorted name order), and the run's table selector is
// resolved per verb (the gym's dbTableFor, rowstore.go) — never stored on the
// client. A declared field whose type has no tagged wire representation
// (anything outside Int/String/Atom/Bool) is a loud refusal in
// buildSchemaMeta, at startup, never a silent widening mid-run — and the
// refusal names ITS table.
func (g *Gym) SetDBForeign(decl *syntax.ForeignDecl, dbPath string, dbDSN string, seal DBSeal) *belayerr.Err {
	if decl == nil || g.foreign == nil || !g.foreign.Has(decl.Name) {
		return nil
	}
	schemas, serr := dbSchemaMetas(g.prog, decl.Name)
	if serr != nil {
		return serr
	}
	client, err := startDBClient(g.foreign, decl, dbPath, dbDSN, seal, g.dataTrust, schemas)
	if err != nil {
		return err
	}
	if old, ok := g.db.(interface{ Close() error }); ok {
		_ = old.Close()
	}
	// The Secret<String> read-back layer (§9.2.3, I7), per table: EVERY
	// declared schema's name and Secret field names thread into the store so
	// every read-back wraps a secret field's value as the opaque SecretValue
	// named `<Schema>.<field>`. The names come from the construct table — the
	// same source the declare metadata was rendered from — and the map is
	// keyed by the lowered table name the verbs resolve, so a `Secret<String>`
	// field on table B echoes NOWHERE: table A's read-backs consult A's own
	// secrecy set (the dedicated cross-table no-echo test pins the shape the
	// single-schema pick would have missed).
	store := &dbForeignStore{client: client, trust: g.dataTrust}
	if g.prog != nil {
		store.schemas = make(map[string]dbTableSecrecy, len(g.prog.RowsSchemas))
		for name, rs := range g.prog.RowsSchemas {
			store.schemas[strings.ToLower(name)] = dbTableSecrecy{name: name, secrets: rs.Secrecy}
		}
	}
	g.db = store
	g.dbName = decl.Name
	g.dbDialect = dialectForEngine(decl.Engine)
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

// buildSchemaMeta renders ONE declared rows schema as its declare op's
// metadata (storage-generalization §3.1/§3.2, the multi-table wire): the
// lowercased table name and every declared field with its 4-tag wire type. A
// field whose construct type is outside the Int/String/Atom/Bool vocabulary
// cannot cross the wire, so it is refused loudly here — at startup, naming
// the field, its type, and its table — never stored, never guessed at. The
// foreignName parameter stays exactly what it was pre-wire: the failing
// foreign's name in the refusal text (the declare's Table is the schema's
// lowered name — the identical derivation the single-schema path used, so no
// renaming and no collision rule beyond the child's per-table registry).
func buildSchemaMeta(schema *construct.RowsSchema, foreignName string) (*dbproto.SchemaMeta, *belayerr.Err) {
	if schema == nil {
		return nil, nil
	}
	meta := &dbproto.SchemaMeta{
		Table:  strings.ToLower(schema.Name),
		Fields: make([]dbproto.FieldMeta, 0, len(schema.Order)),
	}
	for _, name := range schema.Order {
		t := schema.Fields[name]
		wire := t.Text
		// The Secret<String> field layer (§9.2.3, I7): a Secret field rides
		// the declare metadata as its `s`-tag payload type `String` plus the
		// per-field Secrecy flag — the 4-tag wire vocabulary is UNCHANGED.
		// Only exactly `Secret<String>` maps; any other Secret head is a
		// targeted refusal here (the belt behind the checker's declaration
		// validation), naming the admitted shape.
		if inner, ok := t.SecretInner(); ok && t.IsSecret() && inner.Text == "String" {
			wire = "String"
			if meta.Secrecy == nil {
				meta.Secrecy = map[string]bool{}
			}
			meta.Secrecy[name] = true
		} else if !dbproto.ValidFieldType(wire) {
			if t.IsSecret() {
				return nil, belayerr.ForeignFailure(1, 1, foreignName,
					"declared row field `"+name+"` has type `"+t.Text+"`; the Secret field layer seals exactly `Secret<String>`",
					"the field envelope seals the string payload the `s` tag carries, so only Secret<String> has a defined shape",
					"change the field's type to Secret<String>")
			}
			return nil, belayerr.ForeignFailure(1, 1, foreignName,
				"declared row field `"+name+"` (table "+strconv.Quote(meta.Table)+") has type `"+wire+"`, outside the wire vocabulary (Int, String, Atom, Bool)",
				"a declared table's fields cross the db wire as tagged values; only the 4-tag vocabulary has a representation",
				"change the field's type to Int, String, Atom, or Bool")
		}
		meta.Fields = append(meta.Fields, dbproto.FieldMeta{Name: name, Type: wire})
	}
	// The natural-key surface (record-surface arc I1, §4.1): the declared key
	// field names ride the declare metadata IN DECLARATION ORDER — the same
	// order the construct collected them in, so the child's UNIQUE expression
	// index is derived from exactly what the schema declared. Composite-ready
	// from day one (single = length 1); the checker is the marker's authority,
	// so a key name here is a declared field by construction.
	meta.KeyFields = append(meta.KeyFields, schema.KeyFields...)
	// The nullable surface (record-surface arc I4, §3.4): the reserved flag
	// rides the declare metadata — the child does NOT consume it (JSONB holds
	// a missing key natively; there is no DDL to derive), but the channel
	// carries it so the future field-query arc has the bit without a reshape.
	for _, name := range schema.Order {
		if schema.Nullable[name] {
			if meta.Nullable == nil {
				meta.Nullable = map[string]bool{}
			}
			meta.Nullable[name] = true
		}
	}
	return meta, nil
}

// dbSchemaMetas renders EVERY declared rows schema as its own declare op's
// metadata (the multi-table wire, I1 of the indexer-prerequisites arc): one
// OpDeclare per table, in sorted name order — the house order — so N tables
// under one child are N metas on the same MAC'd op stream (no new op, no
// wire change). The historical ≥2-schemas E_FOREIGN refusal is DEAD: a
// multi-schema foreign run is legal now, and each table registers under its
// own name in the child's per-table registry. A program with no rows schema
// yields nil: the spawn sends no declare, and the child's table registry
// stays empty (the demo table is gone, I3) — a db verb on the empty registry
// is the child's undeclared-table refusal, the child-side face of
// declare-first. The per-field vocabulary refusals stay per table (an
// illegal field names its table, buildSchemaMeta above).
func dbSchemaMetas(prog *Program, foreignName string) ([]*dbproto.SchemaMeta, *belayerr.Err) {
	if prog == nil || len(prog.RowsSchemas) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(prog.RowsSchemas))
	for name := range prog.RowsSchemas {
		names = append(names, name)
	}
	sort.Strings(names)
	metas := make([]*dbproto.SchemaMeta, 0, len(names))
	for _, name := range names {
		meta, err := buildSchemaMeta(prog.RowsSchemas[name], foreignName)
		if err != nil {
			return nil, err
		}
		metas = append(metas, meta)
	}
	return metas, nil
}

// DBEngineNeedsFieldKey is the I7 fields-key seam the run/serve doors use to
// decide whether the `db.key` secret must be resolved even for a `plain`
// engine declaration (storage-generalization §9.2.3): a program whose rows
// schema declares a `Secret<String>` field needs the key in EVERY mapped
// at-rest mode — the field envelope must be writable on insert and openable
// on read-back, and `plain` with no key is legal only for a schema with no
// Secret field. It reads the construct's secrecy map (the type decided the
// flag, never the name), so the answer is exactly the schema the child will
// receive on the declare op.
func DBEngineNeedsFieldKey(prog *Program) bool {
	if prog == nil {
		return false
	}
	for _, schema := range prog.RowsSchemas {
		for _, name := range schema.Order {
			if schema.Secrecy[name] {
				return true
			}
		}
	}
	return false
}

// schemaHasSecretField reports whether the declare metadata carries any
// Secrecy flag. It is the child-facing half of DBEngineNeedsFieldKey (the
// startDBClient backstop reads the metadata, not the construct), and the
// source of truth in both places is the same map the wire carried.
func schemaHasSecretField(schema *dbproto.SchemaMeta) bool {
	if schema == nil {
		return false
	}
	for _, flag := range schema.Secrecy {
		if flag {
			return true
		}
	}
	return false
}

// anySchemaHasSecretField is the backstop's per-run disjunction over the
// declared tables (the multi-table wire): a `plain` declaration whose run
// declares a Secret<String> field on ANY table still needs the key — the
// fields-only mode's rule is per-tables-disjunction, never per-table, so a
// secret-bearing table cannot ride a keyless plain spawn because a
// secretless sibling table existed (the single-schema read of the old
// signature would have missed it).
func anySchemaHasSecretField(schemas []*dbproto.SchemaMeta) bool {
	for _, schema := range schemas {
		if schemaHasSecretField(schema) {
			return true
		}
	}
	return false
}

// dbForeignStore implements RowStore over the persistent child. It is the
// foreign-child store, dialect-agnostic by construction: every method speaks
// the newline-JSON child protocol (ops, scopes, tagged values), never SQL, so
// the same adapter serves the bundled sqlite child and any pack-shipped child
// alike (menu 4.5: the former `sqliteStore` name was a lie the moment a second
// dialect entered the closed set). ScratchDB keeps its own name — it is the
// in-memory deterministic store, not a foreign.
//
// Every method is table-parameterized (§3.2, I3): the table is the resolved
// selector the verb addresses, and it rides EVERY request frame. In an
// attested tier it is inside the v2 scope MAC's input — the child rebuilds the
// verified claim with exactly this selector, so a token minted for one table
// cannot be verified or replayed against another. The child's allowlist is
// exactly the declared names, so a selector the declare never named refuses at
// the child, never a guessed table.
type dbForeignStore struct {
	client *dbClient
	trust  DataTrust

	// The Secret<String> read-back layer (§9.2.3, I7), per table (the
	// multi-table wire): EVERY declared schema's NAME and its Secret field
	// names, keyed by the lowered table name the verbs resolve. Every
	// read-back consults the addressed table's own secrecy set and wraps a
	// secret field's StringValue as the opaque SecretValue (the anti-oracle's
	// runtime form), so a secret row value renders `secret(<Schema>.<field>)`
	// everywhere — print, diagnostics, the run's final value, JSON bodies —
	// and no display path can echo the field's stored value. The per-table
	// keying is the cross-table no-echo guarantee: a Secret<String> on table
	// B is invisible to table A's read-backs, which consult A's (empty)
	// secrecy set.
	schemas map[string]dbTableSecrecy

	mu      sync.Mutex
	pending string
}

// dbTableSecrecy is one declared table's read-back secrecy facts: the
// schema's declared NAME (the casing the program wrote — the `<Schema>`
// half of a Secret render) and its Secret field set (the construct's Secrecy
// map — the type decided the flag, never the name).
type dbTableSecrecy struct {
	name    string
	secrets map[string]bool
}

// decodeRow is the read-back conversion every dbForeignStore read goes
// through: the tagged wire row becomes a RowValue, then the addressed
// table's Secret fields' StringValues are wrapped as SecretValues (the
// no-echo guarantee — the wire carried the plaintext the AEAD layer had to
// open; the interpreter's belt is that it is never DISPLAYED). The table is
// the request's own selector, so the secrecy set consulted is exactly that
// table's.
func (s *dbForeignStore) decodeRow(row *dbproto.Row, table string) (*RowValue, error) {
	rv, err := wireRowToValue(row)
	if err != nil {
		return nil, err
	}
	if sec, ok := s.schemas[table]; ok {
		wrapSecretReadback(sec.name, sec.secrets, rv.Fields)
	}
	return rv, nil
}

// decodeRows is decodeRow over a list of wire rows.
func (s *dbForeignStore) decodeRows(rows []dbproto.Row, table string) ([]*RowValue, error) {
	out := make([]*RowValue, 0, len(rows))
	for i := range rows {
		rv, err := s.decodeRow(&rows[i], table)
		if err != nil {
			return nil, err
		}
		out = append(out, rv)
	}
	return out, nil
}

// wrapSecretReadback is the shared no-echo wrap (both store tiers use it —
// the foreign child's read-backs and ScratchDB's identical rule): a declared
// Secret field's StringValue becomes the opaque SecretValue named
// `<Schema>.<field>`. The value rides unexported inside the wrapper, so only
// a declared sink can ever read it, and every render path sees
// `secret(<Schema>.<field>)`.
func wrapSecretReadback(schema string, secrets map[string]bool, fields map[string]Value) {
	if len(secrets) == 0 {
		return
	}
	for name, v := range fields {
		if !secrets[name] {
			continue
		}
		if str, ok := v.(StringValue); ok {
			fields[name] = SecretValue{Name: schema + "." + name, value: string(str)}
		}
	}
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

func (s *dbForeignStore) call(req dbproto.Request) (dbproto.Response, bool) {
	resp, err := s.client.call(req)
	if err != nil {
		s.setErr(err)
		return dbproto.Response{}, false
	}
	return resp, true
}

func (s *dbForeignStore) Close() error { return s.client.Close() }

func (s *dbForeignStore) Row(table string, id int64) (*RowValue, bool) {
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpRow, Table: table, RowID: id})
	if !ok || !resp.Found || resp.Row == nil {
		return nil, false
	}
	row, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return row, true
}

func (s *dbForeignStore) Rows(table string) []*RowValue {
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpRows, Table: table})
	if !ok {
		return nil
	}
	out, err := s.decodeRows(resp.Rows, table)
	if err != nil {
		s.setErr(err)
		return nil
	}
	return out
}

func (s *dbForeignStore) Count(table string) int64 {
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpCount, Table: table})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

func (s *dbForeignStore) RowsFor(table string, sv ScopeValue, nowMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil
	}
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpRowsFor, Table: table, Scope: scope})
	if !ok {
		return nil
	}
	rows, err := s.decodeRows(resp.Rows, table)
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

func (s *dbForeignStore) CountFor(table string, sv ScopeValue, nowMillis int64) int64 {
	if scopeExpiredAt(sv, nowMillis) {
		return 0
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return 0
	}
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpCountFor, Table: table, Scope: scope})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

// RowsSince is the scoped `rows_since(t)` range query (R2). The foreign pushes
// the SAME scopeWhere predicate as rows_for plus `created_at >= ?`, and the
// interpreter re-applies the scopeVisible belt before returning, so the time
// bound can never widen the scope.
func (s *dbForeignStore) RowsSince(table string, sv ScopeValue, nowMillis, sinceMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil
	}
	resp, ok := s.call(dbproto.Request{Op: dbproto.OpRowsSince, Table: table, Scope: scope, Since: sinceMillis})
	if !ok {
		return nil
	}
	rows, err := s.decodeRows(resp.Rows, table)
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
func (s *dbForeignStore) AggregateFor(table string, sv ScopeValue, nowMillis int64, op, field string) (int64, AggStatus) {
	if scopeExpiredAt(sv, nowMillis) {
		return 0, AggEmpty
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return 0, AggEmpty
	}
	resp, ok := s.call(dbproto.Request{Op: op + "_for", Table: table, Scope: scope, Field: field})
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

func (s *dbForeignStore) RowFor(table string, sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpRowFor,
		Table: table,
		Scope: scope,
		RowID: id,
	})
	if !ok || !resp.Found || resp.Row == nil {
		return nil, false
	}
	row, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, row) {
		return nil, false
	}
	return row, true
}

func (s *dbForeignStore) UpdateFor(table string, sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	existing, ok := s.RowFor(table, sv, nowMillis, id)
	if !ok {
		return nil, false
	}
	// The provider guard: identity columns are pinned.
	for _, key := range []string{"owner", "org"} {
		if got, present := row.Fields[key]; present && got != existing.Fields[key] {
			return nil, false
		}
	}
	fields, err := rowToWire(row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpUpdateFor,
		Table: table,
		Scope: scope,
		RowID: id,
		Row:   fields,
	})
	if !ok || resp.Denied || !resp.Found || resp.Row == nil {
		return nil, false
	}
	updated, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return updated, true
}

// InsertFor adds a NEW row owned by the scope's identity. It mirrors UpdateFor:
// a write-scope guard, then the request row over the wire, and the foreign
// stamps the identity columns (owner/org/id) and created_at — never from the
// request — so an inserted row is always the scope's own. A read scope, an
// expired scope, or a nil row returns false (the verb maps false to
// DbError.denied). The returned row is the store's stamped copy, re-checked
// against the scopeVisible belt so a foreign bug that widened the scope cannot
// hand back a row the scope must not see.
func (s *dbForeignStore) InsertFor(table string, sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	fields, err := rowToWire(row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpInsertFor,
		Table: table,
		Scope: scope,
		Row:   fields,
	})
	if !ok || resp.Denied || resp.Row == nil {
		return nil, false
	}
	inserted, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, inserted) {
		return nil, false
	}
	return inserted, true
}

// BulkInsertFor inserts a LIST of records as ONE call (record-surface arc I3,
// design-record-surface §2): the collections form of InsertFor. The same
// write-scope guard applies; the records then chunk across the child's 1 MiB
// frames by MEASURED size (chunkBulkRows — never a fixed row count, the
// frame's JSON length is the measurement), the call rides ONE batch id minted
// from the client's set-wide allocator, and the frames are sent back-to-back
// under the round-trip lock (callFrames — ONE logical round-trip, no other op
// can interleave onto the child mid-call). The child holds the call's
// transaction across frames and commits on the Final frame; ANY failing frame
// rolls the whole call back (ruling 2), so the caller never sees a partial
// batch. The child's named-record refusal surfaces as the parked backend
// error (dbproto.ErrorBulkRecord names the batch-relative index and the
// record's fields) — the single-row path's refusal surface exactly — and a
// mid-call denial (an expired claim) is the verb's DbError.denied value. The
// returned rows are the stamped copies, decoded through the no-echo secrecy
// layer and re-checked against the scopeVisible belt, in the caller's order.
//
// The empty collection is the legal degenerate call: a live write scope
// inserts nothing and answers an empty list — no frames cross the wire. A
// one-element list rides the same machinery; its wire form (Rows with one
// record, Batch set) is the bulk form, while the pre-arc single-row call (a
// bare Row argument, no Rows, no Batch) stays byte-identical.
func (s *dbForeignStore) BulkInsertFor(table string, sv ScopeValue, nowMillis int64, rows []*RowValue) ([]*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	if len(rows) == 0 {
		return []*RowValue{}, true
	}
	fields := make([]map[string]dbproto.Value, len(rows))
	for i, row := range rows {
		f, err := rowToWire(row)
		if err != nil {
			s.setErr(err)
			return nil, false
		}
		fields[i] = f
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	batch := s.client.mintBatch()
	chunks, err := chunkBulkRows(table, batch, scope, fields)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	frames := make([]dbproto.Request, 0, len(chunks))
	for i, chunk := range chunks {
		frames = append(frames, dbproto.Request{
			Op:    dbproto.OpInsertFor,
			Table: table,
			Scope: scope,
			Batch: batch,
			Final: i == len(chunks)-1,
			Rows:  chunk,
		})
	}
	resps, denied, err := s.client.callFrames(frames)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if denied {
		return nil, false
	}
	out := make([]*RowValue, 0, len(rows))
	for _, resp := range resps {
		decoded, err := s.decodeRows(resp.Rows, table)
		if err != nil {
			s.setErr(err)
			return nil, false
		}
		for _, row := range decoded {
			if !scopeVisible(sv, row) {
				return nil, false
			}
			out = append(out, row)
		}
	}
	return out, true
}

// chunkBulkRows packs one bulk call's records into per-frame chunks measured
// against dbproto.MaxFrameBytes (design-record-surface §2.4/§2.5): the
// boundary is computed by MEASUREMENT — a candidate frame is rendered with
// the same FrameRequest path the send uses, and a record joins the current
// chunk only while the rendered frame stays within the cap. The measurement
// always assumes the Final=true envelope (the largest frame shape), so every
// frame the call emits — middle frames included — fits. The child answers
// ErrorFrameTooLong and keeps serving if one ever slipped; measured chunking
// means it cannot.
func chunkBulkRows(table, batch string, scope *dbproto.Scope, fields []map[string]dbproto.Value) ([][]map[string]dbproto.Value, error) {
	fits := func(rows []map[string]dbproto.Value) bool {
		req := dbproto.Request{Op: dbproto.OpInsertFor, Table: table, Scope: scope, Batch: batch, Final: true, Rows: rows}
		frame, err := dbproto.FrameRequest(req)
		if err != nil {
			return false
		}
		return len(frame) <= dbproto.MaxFrameBytes
	}
	chunks := make([][]map[string]dbproto.Value, 0, 1)
	var cur []map[string]dbproto.Value
	for i := range fields {
		if len(cur) > 0 {
			cand := make([]map[string]dbproto.Value, len(cur)+1)
			copy(cand, cur)
			cand[len(cur)] = fields[i]
			if fits(cand) {
				cur = cand
				continue
			}
			chunks = append(chunks, cur)
			cur = nil
		}
		// An empty current chunk: this record must fit a frame alone — a
		// single record larger than the child's 1 MiB frame cannot cross the
		// wire as one op, and the failure names it (the parked error the run
		// surfaces), never a silent drop.
		if !fits([]map[string]dbproto.Value{fields[i]}) {
			return nil, fmt.Errorf("bulk insert: record %d alone exceeds the %d-byte frame cap; a single record cannot cross one frame", i, dbproto.MaxFrameBytes)
		}
		cur = []map[string]dbproto.Value{fields[i]}
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks, nil
}

func (s *dbForeignStore) DeleteFor(table string, sv ScopeValue, nowMillis int64, id int64) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	if _, ok := s.RowFor(table, sv, nowMillis, id); !ok {
		return false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpDeleteFor,
		Table: table,
		Scope: scope,
		RowID: id,
	})
	return ok && !resp.Denied
}

// UpsertFor adds-or-replaces by the table's declared natural key (record-
// surface arc I2, design-record-surface §4.3). It mirrors InsertFor: a
// write-scope guard, then the request row over the wire — the CHILD runs the
// native-atomic `ON CONFLICT … DO UPDATE` statement, so the parent never
// checks-then-acts (no SELECT-then-INSERT window exists on this path). The
// child's read-back answers the stamped/updated row, or a denial when the
// key exists only outside the scope (the within-scope key rule). A read
// scope, an expired scope, or a nil row returns false. The returned row is
// belt-rechecked exactly as InsertFor's.
func (s *dbForeignStore) UpsertFor(table string, sv ScopeValue, nowMillis int64, row *RowValue) (*RowValue, bool) {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) || row == nil {
		return nil, false
	}
	fields, err := rowToWire(row)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpUpsertFor,
		Table: table,
		Scope: scope,
		Row:   fields,
	})
	if !ok || resp.Denied || resp.Row == nil {
		return nil, false
	}
	updated, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, updated) {
		return nil, false
	}
	return updated, true
}

// RowForKey reads the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, the keyed READ — the owner's
// flag ruling 1). key is a RowValue whose Fields carries exactly the declared
// key fields; the child resolves the row under the scope predicate, and the
// same belt re-check as RowFor applies on the way back. Expired, keyless,
// out-of-scope, and absent are deliberately the same answer (no existence
// oracle).
func (s *dbForeignStore) RowForKey(table string, sv ScopeValue, nowMillis int64, key *RowValue) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	wire, err := rowToWire(key)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return nil, false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpRowForKey,
		Table: table,
		Scope: scope,
		Key:   wire,
	})
	if !ok || !resp.Found || resp.Row == nil {
		return nil, false
	}
	row, err := s.decodeRow(resp.Row, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	if !scopeVisible(sv, row) {
		return nil, false
	}
	return row, true
}

// DeleteForKey removes the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, §4.4). The child's DELETE
// carries the scope predicate in its WHERE clause, so an absent or
// out-of-scope key affects zero rows and answers the same denial shape as
// DeleteFor's.
func (s *dbForeignStore) DeleteForKey(table string, sv ScopeValue, nowMillis int64, key *RowValue) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	wire, err := rowToWire(key)
	if err != nil {
		s.setErr(err)
		return false
	}
	scope, ok := s.scopeWire(table, sv, nowMillis)
	if !ok {
		return false
	}
	resp, ok := s.call(dbproto.Request{
		Op:    dbproto.OpDeleteForKey,
		Table: table,
		Scope: scope,
		Key:   wire,
	})
	return ok && !resp.Denied
}

// scopeWire renders the request scope for the declared tier. Local emits the
// v1 plain claim (with the caller-supplied `now`, exactly as today); an
// attested tier emits the v3 MAC'd claim with NO `now` — the foreign's clock is
// authoritative. The table selector is threaded through BOTH arms (§3.2): on
// the v1 claim it rides the wire scope beside the identity facts (the local
// trusted consumer is the authority that binds it); on the v3 claim it enters
// the MAC input beside them, so the child — which rebuilds the claim with
// exactly the request's Table — verifies the SAME selector the requests carry.
// A signing failure parks a loud backend error and refuses the call: it never
// falls back to an unauthenticated claim.
func (s *dbForeignStore) scopeWire(table string, sv ScopeValue, nowMillis int64) (*dbproto.Scope, bool) {
	sc, err := scopeToWire(sv, nowMillis, s.trust, table)
	if err != nil {
		s.setErr(err)
		return nil, false
	}
	return sc, true
}

func scopeToWire(sv ScopeValue, nowMillis int64, trust DataTrust, table string) (*dbproto.Scope, error) {
	if !trust.attested() {
		return &dbproto.Scope{
			Version:   1,
			Kind:      sv.Scope,
			Owner:     sv.User,
			Org:       sv.Org,
			Table:     table,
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
		Org:       sv.Org,
		Write:     sv.Write,
		Table:     table,
		ExpiresAt: sv.ExpiresAt,
		ScopeID:   sv.Scope,
	}
	mac, err := claim.MAC(trust.Key)
	if err != nil {
		return nil, err
	}
	return &dbproto.Scope{
		Version:   3,
		Kind:      claim.Kind,
		Owner:     claim.Owner,
		Org:       claim.Org,
		Table:     claim.Table,
		Write:     claim.Write,
		ExpiresAt: claim.ExpiresAt,
		ScopeID:   claim.ScopeID,
		MAC:       mac,
	}, nil
}

func rowToWire(row *RowValue) (map[string]dbproto.Value, error) {
	out := make(map[string]dbproto.Value, len(row.Fields))
	for k, v := range row.Fields {
		w, err := valueToWire(v)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", k, err)
		}
		out[k] = w
	}
	return out, nil
}

func valueToWire(v Value) (dbproto.Value, error) {
	switch x := v.(type) {
	case IntValue:
		n := int64(x)
		return dbproto.Value{I: &n}, nil
	case StringValue:
		s := string(x)
		return dbproto.Value{S: &s}, nil
	case AtomValue:
		a := string(x)
		return dbproto.Value{A: &a}, nil
	case BoolValue:
		b := bool(x)
		return dbproto.Value{B: &b}, nil
	default:
		return dbproto.Value{}, fmt.Errorf("value of type %s has no db wire representation", TypeName(v))
	}
}

func wireToValue(w dbproto.Value) (Value, error) {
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

func wireRowToValue(row *dbproto.Row) (*RowValue, error) {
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

func wireRowsToValues(rows []dbproto.Row) ([]*RowValue, error) {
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

// startDBClient resolves, pins, and spawns the persistent data foreign — the
// CHILD SET (design-concurrency §5.5): dbChildSetSize identical children,
// each self-confining under the sandboxed tier's Landlock ruleset when the
// kernel supports it, with the database's directory as the one extra
// read/write grant. On hosts without Landlock the trusted declaration plus
// the interpreter's path confinement is the documented (and recorded)
// fallback.
//
// schemas are the declared rows schemas as the declare ops' metadata
// (§3.1/§3.2, the multi-table wire), nil on the no-schema shape. ONE
// OpDeclare PER TABLE is BROADCAST TO EVERY CHILD IN THE SET (req b), after
// that child's health handshake, inside the op stream (RESOLVED §11.4 — the
// metadata is NOT an unauthenticated channel): each child must hold ALL
// tables so any child can serve any op, and a child never learns "I am child
// 2 of 3, I own table B" — that is what keeps the child's tableSet registry
// self-contained under a set. At the v1 set size of one the broadcast
// degenerates to the historical single send, byte-identically. A child that
// cannot take a declared schema fails the run at startup, before any body
// runs, never as a mysterious missing row later. Declare-PER-TABLE is the
// child's gate: its table registry starts EMPTY (the built-in demo table is
// gone, storage-generalization I3) and each name registers exactly once — a
// second declare of the SAME table is refused byte-identically to the
// declare-ONCE refusal (the registry is a map keyed by table name, so
// different tables all register).
func startDBClient(h *Harness, decl *syntax.ForeignDecl, dbPath string, dbDSN string, seal DBSeal, trust DataTrust, schemas []*dbproto.SchemaMeta) (*dbClient, *belayerr.Err) {
	bin := h.Binaries[decl.Name]
	if bin == "" {
		// The not-built refusal (pack-ization increment 1): an engine whose
		// child is not in this build refuses loudly — the pack ships the
		// child, so until it is built the honest state is a loud refusal
		// naming the engine and the pack, never a silent fallback to another
		// engine's child (design-sqlite-postgres-spec §2, increment 1).
		if child := dbEngineChildren[decl.Engine]; child != "" {
			return nil, belayerr.ForeignFailure(1, 1, decl.Name,
				"the "+decl.Engine+" engine's child ("+child+") is not built — the pack ships it; see .redteam/design-sqlite-postgres-spec.md §2",
				"the engine name is already legal at check; only the child is missing",
				"map the child when it is built: --foreign "+decl.Name+"=path/to/"+child)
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

	// Pack-ization increment 4: an engine that connects through a store-sourced
	// DSN fails loudly when none was resolved. A silent empty connect string
	// would push a vaguer child-side failure later, and a DSN is never guessed,
	// never defaulted, never synthesized (design-sqlite-postgres-spec §1.3).
	if engine := decl.Engine; dbEngineNeedsDSN(engine) && dbDSN == "" {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name,
			"the "+engine+" engine resolved with no connection DSN",
			"the run and serve doors read the `postgres.dsn` secret from the unlocked .belay-secrets store before the child spawns; this refusal is the interp-side backstop",
			"provision it with `belay secrets set postgres.dsn`")
	}
	// Sealed-at-rest I6 (storage-generalization §9): the interp-side backstop
	// of the doors' fail-closed key resolution. A sealed engine (no `plain`
	// opt-out) whose door left the seal key empty refuses here — the doors
	// refuse first (E_SECRET_MISSING, naming the store and `db.key`), so this
	// arm is reachable only through a caller that bypassed them. The point is
	// the invariant, not the reachability: a missing key NEVER becomes a
	// silent plaintext store.
	if DBEngineNeedsSealKey(decl) && seal.Key == "" {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name,
			"the "+decl.Engine+" engine seals its fields at rest and resolved with no seal key",
			"the run and serve doors read the `db.key` secret (auto-generated on first sealed use) from the unlocked .belay-secrets store before the child spawns; this refusal is the interp-side backstop",
			"unlock the store at the door: answer the passphrase prompt, or pass --secrets-key-file <file> on headless hosts (the store is created by `belay secrets init`)")
	}
	// The Secret<String> field layer (§9.2.3, I7): the fields-only mode's
	// interp-side backstop, per run over the declared tables (the
	// multi-table wire). A `plain` declaration whose run declares a Secret
	// field on ANY table still needs the key — the field envelope must be
	// writable and openable — so a keyless plain spawn of a secret-bearing
	// table refuses here exactly as a sealed engine does, even when a
	// secretless sibling table exists (anySchemaHasSecretField is the
	// disjunction, never a per-table pick). The doors refuse first
	// (E_SECRET_MISSING via DBEngineNeedsFieldKey), so this arm is reachable
	// only through a caller that bypassed them; the invariant is the point:
	// a missing key NEVER becomes a silent plaintext store of an individually
	// sealed field.
	if decl.Plain && anySchemaHasSecretField(schemas) && seal.Key == "" {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name,
			"the "+decl.Engine+" engine declared `plain` but its rows schema carries a Secret<String> field and resolved with no seal key",
			"the field envelope must be written on insert and opened on read-back, so a Secret field needs the db key in every at-rest mode — the declared opt-out covers the fields blob only",
			"resolve the `db.key` secret at the door (auto-generated on first use), or declare the field plain `String` if it is not a secret")
	}

	// THE SET (§5.5): dbChildSetSize identical children, each with its own
	// scratch dir, its own confinement decision, and the same delivered
	// environment every sibling gets (req d — the seal keyring and the DSN
	// ride spawn env to EACH child identically, exactly as the DSN does
	// today; nothing about the keyring is re-opened by a set). The binary
	// was resolved and hash-checked once above: every member of the set runs
	// the same audited file.
	c := &dbClient{policy: routeAll, timeout: h.timeout()}
	for i := 0; i < dbChildSetSize; i++ {
		child, serr := spawnDBChild(h, decl, dbPath, dbDSN, seal, trust, path)
		if serr != nil {
			if len(c.children) > 0 {
				_ = c.Close()
			}
			return nil, serr
		}
		c.children = append(c.children, child)
	}
	c.confinement = c.children[0].confinement

	// THE HANDSHAKE AND THE DECLARE BROADCAST (req b): every child of the
	// set receives the health handshake and then the SAME declare sequence —
	// each child holds ALL tables, so any child can serve any op, and no
	// child ever learns "I am child 2 of 3, I own table B". The requests ride
	// callOn: the set's ID counter assigns sequentially across the whole
	// broadcast (req a), but the routing policy is bypassed — a declare is a
	// SET operation, not a routed one. At the v1 set size of one this is
	// byte-identical to the historical single send.
	for _, child := range c.children {
		if serr := c.bootstrapChild(child, schemas, decl.Name); serr != nil {
			_ = c.Close()
			return nil, serr
		}
	}
	return c, nil
}

// bootstrapChild runs ONE child of the set through its startup share of the
// declare broadcast (req b): the health handshake, then the SAME declare
// sequence every sibling gets — each child holds ALL tables, so any child can
// serve any op the policy routes to it, and a child never learns "I am child
// 2 of 3, I own table B". The requests ride callOn: the set's ID counter
// assigns sequentially across the whole broadcast (req a), and the routing
// policy is bypassed — a declare is a SET operation, not a routed one. It is
// a method of the set manager (not a free function) so the broadcast is
// drivable against a test-double set — the pin that keeps the broadcast an
// every-child operation as the set widens.
func (c *dbClient) bootstrapChild(child *dbChild, schemas []*dbproto.SchemaMeta, foreignName string) *belayerr.Err {
	// Handshake: a child that cannot open or initialize the database exits
	// before any body runs, so the failure is reported at startup rather
	// than surfacing as a mysterious missing row later.
	if _, cerr := c.callOn(child, dbproto.Request{Op: dbproto.OpHealth}); cerr != nil {
		return belayerr.ForeignFailure(1, 1, foreignName,
			"the data foreign did not start: "+cerr.Error(),
			"the child opens the database and takes the declared schema before the run body executes",
			"check the db path, its permissions, and that the binary is the audited build")
	}
	// The declared schemas ride the op stream right after the handshake
	// (RESOLVED §11.4), ONE OpDeclare PER TABLE in the sorted order
	// dbSchemaMetas built: the child validates each table and its field
	// names itself (§11.5 — the checker is not the child's trust boundary),
	// derives its DDL deterministically, and registers each name
	// declare-PER-TABLE (the registry is a map: different tables all
	// register; a same-table re-declare is refused). A refusal here — an
	// illegal name, a reserved field, a type outside the 4-tag vocabulary,
	// or a re-declared name — is a loud startup failure that names the
	// child's own refusal text and the offending table, never a silent ride
	// on a previously declared table.
	for _, schema := range schemas {
		if schema == nil {
			continue
		}
		if _, cerr := c.callOn(child, dbproto.Request{Op: dbproto.OpDeclare, Schema: schema}); cerr != nil {
			return belayerr.ForeignFailure(1, 1, foreignName,
				"the data foreign refused the declared schema for table "+strconv.Quote(schema.Table)+": "+cerr.Error(),
				"the declare op carries the declared rows schema's names and types; the child validates and derives the DDL itself",
				"check the declared rows schema: field names must not collide with the tenancy columns (id, owner, org, created_at) and types must be Int, String, Atom, or Bool")
		}
	}
	return nil
}

// spawnDBChild spawns ONE child pipe of the set: its own scratch dir, its own
// confinement decision, and the same delivered environment every sibling gets
// (req d — the seal keyring and the DSN ride spawn env to each child
// identically, exactly as the DSN does today; nothing about the keyring is
// re-opened by a set). bin is the already-resolved, hash-checked child binary
// (startDBClient validates once — every member of the set runs the same
// audited file). The child comes back RUNNING; the caller owns the health
// handshake and the declare broadcast. The child's own internal dispatch is
// per-child and untouched by the set (req f).
func spawnDBChild(h *Harness, decl *syntax.ForeignDecl, dbPath string, dbDSN string, seal DBSeal, trust DataTrust, bin string) (*dbChild, *belayerr.Err) {
	scratch, err := os.MkdirTemp("", "belay-db-")
	if err != nil {
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "create scratch dir: "+err.Error())
	}

	argv := []string{bin}
	confinement := "path-confined (trusted declaration; landlock unavailable or disabled)"
	dbRoot := filepath.Dir(dbPath)
	if h.Enforce && landlockAvailable() {
		self, exeErr := os.Executable()
		if exeErr == nil {
			argv = []string{self, ForeignSandboxArg, scratch, bin, dbRoot}
			confinement = "landlock (read/write beneath " + dbRoot + " only)"
		}
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = scratch
	// Minimal environment plus the values the protocol needs. The child is
	// launched through the Landlock shim when available, and the shim's exec
	// drops argv beyond its own arguments, so the path/tier travel as
	// environment (never as a SQL fragment, never as a caller-supplied clock).
	// BELAY_DB_SEED is GONE (storage-generalization I5, ruling 5): the
	// child-side demo seed died, so there is no seed transport to send —
	// a declared table starts EMPTY and the app's own inserts populate it.
	tier := trust.effectiveTier()
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + scratch,
		"TMPDIR=" + scratch,
		"LANG=C",
		"TZ=UTC",
		"BELAY_DB_PATH=" + dbPath,
		// The DECLARED data tier travels to the foreign through the shim's
		// inherited environment. The foreign enforces the downgrade rule: v1 is
		// accepted only in `local`; an attested tier verifies a v2 scope MAC.
		"BELAY_DB_TIER=" + string(tier),
	}
	// Pack-ization increment 4: the DSN rides the same spawn-env channel as the
	// path/tier (design-sqlite-postgres-spec §1.3) — never argv (the
	// Landlock shim drops argv beyond its own arguments, and `ps` must not show
	// a connect string) and never the wire (the child protocol has no op for
	// it). The value leaves the resolved store handle exactly once, into this
	// slice, and is never logged, recorded, or placed in an error.
	if dbDSN != "" {
		env = append(env, "BELAY_DB_DSN="+dbDSN)
	}
	// Sealed-at-rest I6 (storage-generalization §9): the at-rest mode is
	// DELIVERED, never inferred. The `plain` opt-out rides as an explicit
	// marker env (a child that guesses the mode from its env's absence would
	// turn a delivery bug into a silent plaintext store); a sealed engine
	// carries the era-prefixed key (and the optional previous-era key of the
	// dual-era read window). The values leave the resolved store exactly once,
	// into this slice, and are never logged, recorded, or placed in an error.
	// The fd-passing hardening path (the supervisor key's BELAY_DB_KEY_FD
	// mechanism) is the recorded next step for the key channel.
	if decl.Plain {
		env = append(env, dbseal.EnvMode+"="+dbseal.ModePlain)
		// The Secret<String> field layer (§9.2.3, I7): `plain` plus a
		// delivered key is the legal FIELDS-ONLY mode — the fields blob is
		// not sealed, but the declared Secret fields still envelope, so the
		// key rides WITH the plain marker when both apply. A keyless plain
		// spawn of a secret-bearing schema is refused above (the backstop),
		// so a delivered key here is exactly the fields-only posture.
		if seal.Key != "" {
			env = append(env, dbseal.EnvKey+"="+seal.Key)
			if seal.Prev != "" {
				env = append(env, dbseal.EnvKeyPrev+"="+seal.Prev)
			}
		}
	} else {
		env = append(env, dbseal.EnvKey+"="+seal.Key)
		if seal.Prev != "" {
			env = append(env, dbseal.EnvKeyPrev+"="+seal.Prev)
		}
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
	child := &dbChild{
		cmd:         cmd,
		stdin:       stdin,
		stdout:      bufio.NewReaderSize(stdout, 1<<20),
		stderr:      &lockedBuffer{limit: harnessStderrLimit},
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
	go func() { _, _ = io.Copy(child.stderr, stderrPipe) }()
	return child, nil
}

// call sends one DATA op through the set: the set-wide ID counter assigns the
// request's ID (req a), the routing policy picks the child (req e), and the
// round-trip runs on that child's pipe. Calls are serialized by the set's ONE
// mutex — the DB verbs are request/response, and the v1 set's serialized wire
// is the foreign's model (§2.3); the pool's concurrent dispatch is I8's and
// will replace exactly this lock's hold, not the shape around it.
func (c *dbClient) call(req dbproto.Request) (dbproto.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return dbproto.Response{}, fmt.Errorf("the child set is not running")
	}
	c.nextID++
	req.ID = c.nextID
	child, err := c.routeLocked(dbOp{req: req})
	if err != nil {
		return dbproto.Response{}, err
	}
	return c.roundTripLocked(child, req)
}

// callOn sends one request to one NAMED child of the set: the ID counter is
// still the set-wide one (req a), but the routing policy is bypassed. This is
// the path the declare broadcast (req b) rides — a declare must reach EVERY
// child, not the one the policy would pick — and nothing else: data ops route.
func (c *dbClient) callOn(child *dbChild, req dbproto.Request) (dbproto.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return dbproto.Response{}, fmt.Errorf("the child set is not running")
	}
	c.nextID++
	req.ID = c.nextID
	return c.roundTripLocked(child, req)
}

// mintBatch mints ONE bulk call id from the set-wide allocator (req a;
// record-surface arc I3, design-record-surface §2.2): a Batch is assigned
// exactly the way a Request.ID is — from the client's ONE counter, under the
// client's lock — so a batch id can never collide with another call's batch
// (or its request ids) on the wire.
func (c *dbClient) mintBatch() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return fmt.Sprintf("b%d", c.nextID)
}

// callFrames sends one bulk call's frames as ONE logical round-trip (record-
// surface arc I3, design-record-surface §2.4): the set's ONE lock is held
// across every frame, so no other op can interleave onto the child mid-call —
// which is load-bearing now, because the child holds the call's transaction
// open across frames and an interleaved op would block behind it on the
// single-connection store. The FIRST frame routes through the policy (req e);
// the call is then PINNED to that child — a batch's transaction lives on
// exactly one child, so a policy is never consulted again mid-call (the pool
// increment's "must not interleave a different call onto the same child
// mid-batch" rule, made structural). Each frame is its own set-wide-id'd
// request/response pair (the child matches responses by id, one per frame).
// The call STOPS at the first frame the child answers denied (an expired
// mid-call claim): the child rolled the batch back on that answer, and the
// parent must not send further frames — the denied face reports false to the
// verb (DbError.denied), exactly as a single denied write does. A transport
// or child-refusal failure shuts the set down (roundTripLocked's rule) and
// returns the error.
func (c *dbClient) callFrames(frames []dbproto.Request) (resps []dbproto.Response, denied bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, false, fmt.Errorf("the child set is not running")
	}
	child, err := c.routeLocked(dbOp{req: frames[0]})
	if err != nil {
		return nil, false, err
	}
	for i := range frames {
		req := frames[i]
		c.nextID++
		req.ID = c.nextID
		resp, err := c.roundTripLocked(child, req)
		if err != nil {
			return nil, false, err
		}
		if resp.Denied {
			return resps, true, nil
		}
		resps = append(resps, resp)
	}
	return resps, false, nil
}

// routeLocked asks the policy which child serves this op (req e) and
// dereferences its ref. A policy that names a child outside the set is a
// programming error; the manager refuses it fail-closed rather than guessing
// a child. The caller holds c.mu.
func (c *dbClient) routeLocked(op dbOp) (*dbChild, error) {
	ref := c.policy(op, c.children)
	i := int(ref)
	if i < 0 || i >= len(c.children) {
		return nil, fmt.Errorf("the routing policy named child %d outside the set's %d children", i, len(c.children))
	}
	return c.children[i], nil
}

// roundTripLocked writes one framed request to the child and reads one
// response. The caller holds c.mu — the v1 set serializes the whole
// request/response round-trip exactly as the single pipe did. Response
// matching is SET-WIDE (req a): the one outstanding request per serialized
// set owns the read, and the response's ID must be THE REQUEST'S ID — a
// foreign ID is a protocol violation, never a plausible answer. On any
// transport failure the whole set shuts down: a set with a dead member is not
// a serving set (the store's pending backend error then refuses every later
// verb loudly, per takeStoreError); per-child respawn is the pool
// increment's question, not v1's.
func (c *dbClient) roundTripLocked(child *dbChild, req dbproto.Request) (dbproto.Response, error) {
	frame, err := dbproto.FrameRequest(req)
	if err != nil {
		return dbproto.Response{}, fmt.Errorf("encode request: %w", err)
	}
	if _, err := child.stdin.Write(frame); err != nil {
		c.shutdownLocked()
		return dbproto.Response{}, child.failure("write request: " + err.Error())
	}

	type result struct {
		line []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := child.stdout.ReadBytes('\n')
		ch <- result{line: line, err: err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			c.shutdownLocked()
			return dbproto.Response{}, child.failure("connection lost: " + r.err.Error())
		}
		var resp dbproto.Response
		if err := json.Unmarshal(r.line, &resp); err != nil {
			c.shutdownLocked()
			return dbproto.Response{}, child.failure("protocol violation: " + err.Error())
		}
		if resp.ID != req.ID {
			c.shutdownLocked()
			return dbproto.Response{}, child.failure(fmt.Sprintf("protocol violation: response id %d does not match request id %d", resp.ID, req.ID))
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
		return dbproto.Response{}, child.failure(fmt.Sprintf("call exceeded its %s timeout and was killed", c.timeout))
	}
}

// failure appends THAT child's stderr tail, but never response data.
func (ch *dbChild) failure(prefix string) error {
	if tail := strings.TrimSpace(ch.stderr.String()); tail != "" {
		return fmt.Errorf("%s: %s", prefix, truncate(tail, 400))
	}
	return fmt.Errorf("%s", prefix)
}

// shutdownLocked closes every child's pipes, kills every child, and waits.
// The caller holds c.mu; the per-child waitOnce makes a later Close
// idempotent.
func (c *dbClient) shutdownLocked() {
	c.closed = true
	for _, ch := range c.children {
		ch.shutdown()
	}
}

// shutdown is one child's fail path: close the pipe, kill, wait.
func (ch *dbChild) shutdown() {
	ch.closed = true
	_ = ch.stdin.Close()
	if ch.cmd.Process != nil {
		_ = ch.cmd.Process.Kill()
	}
	ch.waitOnce.Do(func() { _ = ch.cmd.Wait() })
}

func (c *dbClient) Close() error {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		for _, ch := range c.children {
			// A clean child exits when stdin closes; the timeout is the
			// backstop for one that ignores EOF.
			_ = ch.stdin.Close()
			done := make(chan struct{})
			go func(ch *dbChild) {
				ch.waitOnce.Do(func() { _ = ch.cmd.Wait() })
				close(done)
			}(ch)
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				if ch.cmd.Process != nil {
					_ = ch.cmd.Process.Kill()
				}
				<-done
			}
		}
	}
	c.mu.Unlock()
	// Every child of the set owns its own scratch dir; each is removed.
	for _, ch := range c.children {
		os.RemoveAll(ch.scratch)
	}
	return nil
}
