// Command belay-db-pg is Belay's Postgres data foreign, the dialect twin of
// `belay-db` (`go.sqlite`) for the RUN-3 RowStore seam on `go.postgres`. It
// speaks the SAME persistent, newline-framed JSON protocol over stdio:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"owner","owner":"s1",...}}
//	{"id":1,"ok":true,"rows":[{"fields":{"id":{"i":1},...}}]}
//
// The wire vocabulary (Request/Response, the i/s/a/b tagged-value codec, the
// framing, the op names, the `protocol:` error text) is internal/dbproto,
// imported unchanged. Same wire, same ops, same belt semantics — different
// SQL: `github.com/jackc/pgx/v5/pgxpool` (pgx's native API, not the
// database/sql adapter), so this command is to Postgres exactly what
// cmd/belay-db is to SQLite, the single dialect importer.
//
// The pool (spec §1.3, ruling 4.3): the child holds a SMALL BOUNDED pgxpool
// (MaxConns 4, MinConns 1, MaxConnLifetime 30m, MaxConnIdleTime 5m,
// HealthCheckPeriod 1m — pinned in poolConfig and unit-pinned in the tests).
// Its job is RECONNECTION RESILIENCE, not concurrency: a dropped or
// server-restarted connection is re-established by the pool instead of
// killing the child, so the long-lived interpreter session survives database
// churn, and MinConns keeps one connection warm so the next request does not
// pay the handshake. v1's serve is serialized under the shared-runtime lock —
// one request at a time — so the pool never carries more than one in-flight
// query in practice; the extra conns are warm spares with a narrow blast
// radius, and a lifetime/idle bound means a silently-dead connection cannot
// outlive a health check. THE POOL IS CONNECTION RESILIENCE; REQUEST
// HANDLING STAYS SERIAL IN V1 — THE CONCURRENCY ARC RE-OPENS POOL SIZING
// (the rider is recorded in the spec). The pool is the CONNECTION layer
// only; the loop below takes one request frame at a time and answers it
// before reading the next, exactly as the sqlite twin does on its single
// connection.
//
// Dialect quarantine: this command is the ONLY place in the repository that
// imports a Postgres driver. The interpreter and the language surface never
// see SQL. Every value crosses as a $n bind parameter — never interpolated —
// so injection is inexpressible, the same rule the sqlite twin holds. The ONE
// interpolation is the table name in `FROM <table>` — an identifier cannot be
// a bind parameter — and it is gated twice: the selector crosses the wire
// MAC-bound (the verified claim is built with exactly the request's Table) and
// the child refuses any name outside its declared allowlist before any
// interpolation (dbproto's identifier pattern, §11.5 — the same refusal TEXT
// as the twin, byte-for-byte, because the parity harness compares it).
//
// Tables: the child serves EXACTLY the tables its declare ops name
// (storage-generalization I3, the sqlite twin's shape): the registry starts
// EMPTY — there is no built-in demo table and no empty-selector default; a
// CRUD op on an undeclared name refuses. A declared table is created EMPTY
// (storage-generalization I5, ruling 5): the child-side demo seed is GONE —
// the only seeding is the app's own inserts (the scaffold's `--seed` route is
// app source through the real identity/write path). Declare
// is ONCE, the metadata rides the MAC'd op stream after the handshake, and a
// re-declaration is refused.
//
// The DSN contract (spec §1.3, ruling 4.2): the child reads its connect
// string from BELAY_DB_DSN (or --dsn). Absent, the child refuses to start,
// naming the variable — no silent empty-connect. The DSN is never on the
// wire, never in argv, never logged here; the secrets-store DELIVERY (the
// interpreter emitting BELAY_DB_DSN from the unlocked store handle) is
// pack-ization increment 4 — this child only reads the env, like
// BELAY_DB_PATH already does for the sqlite twin. (BELAY_DB_SEED died with
// the child-side demo seed — storage-generalization I5, ruling 5.)
//
// Schema: the child owns the DDL, idempotently, at first connection (spec
// §1.2, ruling 4.1 — shared-table + scope-columns, the same logical shape as
// the sqlite child's `students` table):
//
//	CREATE TABLE IF NOT EXISTS students (
//	    id         BIGSERIAL PRIMARY KEY,
//	    owner      TEXT NOT NULL,
//	    org     TEXT NOT NULL,
//	    fields     JSONB NOT NULL DEFAULT '{}',
//	    created_at BIGINT NOT NULL DEFAULT 0
//	)
//
// `fields` is JSONB rather than TEXT-holding-JSON, but the WIRE SHAPE IS
// IDENTICAL: the child scans it back into the same tagged-value map
// (`fields::text`, then the i/s/a/b codec) and re-adds the leading-dot atom
// spelling for owner/org on read-back, so `db.row_for` is
// dialect-identical across engines. There is no migration framework: an
// evolved database is brought forward by idempotent, additive DDL here
// (`ensureCreatedAt`, via Postgres's `ADD COLUMN IF NOT EXISTS`) — never by a
// migration runner.
//
// Frame discipline: one accepted request frame is at most 1 MiB (the shared
// dbproto bound). A longer frame is discarded and answered with a protocol
// error; the child keeps serving. The codec contract is enforced at
// unmarshal: exactly one of i/s/a/b, so no tagged value decodes lossily.
//
// Scope pushdown (increment 3b): a scoped verb carries the scope
// {kind,owner,org}. The generated WHERE clause binds `owner = $1` or
// `org = $1`; an out-of-scope id matches zero rows, exactly like a missing
// row. The claim is verified ONCE per request (the wire generation and the
// downgrade rule, identical error text with the sqlite twin) before any
// predicate; the verified scope replaces the request's. The interpreter's
// in-memory belt is mirrored here as rowVisible on every read-back, so a
// pushdown bug cannot widen a scope.
//
// Increment status (pack-ization increment 3c): this child completes the
// scoped *_for family — the scope verification (v1/v2, the MAC, the foreign
// clock), the $n pushdown, the reads (rows_for/rows_since/count_for/row_for),
// the aggregates (sum/avg/min/max_for, folded in Go over the scoped rows per
// IT-3 — never SUM(), so a non-Int field is BadField, not a skipped NULL),
// and the writes (update_for MERGE, insert_for's COALESCE(MAX(id),0)+1
// transaction, delete_for) with the belt on every read-back — and moves the
// connection layer from a one-connection database/sql handle to the bounded
// pgxpool (ruling 4.3): the poolConfig values are pinned by test, the
// DDL path runs once at declare time on the pool, and every op thereafter
// serves through the same pool. The op set is byte-for-byte the sqlite
// twin's — there are no count_by children ops; the grouped folds are the
// interpreter's, over rows_for. The live-Postgres tests (initSchema and the
// op→SQL bodies against a real server) are increment 6 per spec §3.1;
// everything testable without a server is tested here against the pure
// SQL-rendering functions, the fold, the pool config, and canned rows.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/internal/dbseal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// envSeed is GONE (storage-generalization I5, ruling 5): the child-side demo
// seed died with the increment, so BELAY_DB_SEED has no reader here and the
// --seed flag no longer exists.

// demoTable is the pre-I3 built-in table name. It is kept ONLY as the
// test suite's declared-table anchor: the startup demo table is GONE
// (storage-generalization I3) — the registry starts EMPTY, the empty selector
// refuses as undeclared, and a declared table is created EMPTY (I5, ruling 5
// — the app seeds itself) by its declare op. No op resolves a table the
// registry never declared. The name stays the sqlite twin's, so the parity
// matrix's selector semantics are identical across dialects.
const demoTable = "students"

// createTableSQL is the deterministic, documented DDL a child derives for a
// table (§11.4), the Postgres dialect of the sqlite twin's derivation: id is
// BIGSERIAL (the sequence default exists so a future writer can use it, but
// this child stamps ids itself), the tenancy columns are real columns, and
// the declared fields live in the JSONB fields blob exactly as an inserted
// row does. `table` has already passed the identifier allowlist by the time
// this string is built, which is what makes the interpolation safe (§11.5).
func createTableSQL(table string) string {
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
	id         BIGSERIAL PRIMARY KEY,
	owner      TEXT NOT NULL,
	org     TEXT NOT NULL,
	fields     JSONB NOT NULL DEFAULT '{}',
	created_at BIGINT NOT NULL DEFAULT 0
)`, table)
}

// createdAtColumnSQL is the idempotent column add for the R2 evolution on an
// already-populated table (Postgres has ADD COLUMN IF NOT EXISTS, so the
// sqlite twin's duplicate-column-error matching is unnecessary here).
func createdAtColumnSQL(table string) string {
	return "ALTER TABLE " + table + " ADD COLUMN IF NOT EXISTS created_at BIGINT NOT NULL DEFAULT 0"
}

// uniqueKeyIndexSQL derives the natural key's UNIQUE constraint (record-
// surface arc I1, design-record-surface §4.2), the Postgres dialect of the
// sqlite twin's derivation: the key field lives INSIDE the JSONB fields blob
// (no per-field columns), so the uniqueness is an EXPRESSION INDEX over the
// key extraction — `(fields->>'<key>')` — never a column constraint. The
// metadata carries `KeyFields` composite-ready (single = length 1 today; a
// later composite key is a validation relaxation, not a plumbing change), so
// the derivation walks the slice and joins the parenthesized extractions:
// one index, one constraint, however many key fields. `table` and every key
// name have passed the identifier allowlist by the time this string is built
// (validateSchemaKeys), which is what makes the interpolation safe (§11.5).
// The index name is quoted and dotted on purpose — `ukey:<table>.<key>` —
// because a declared table name is an allowlist identifier (no dot, no
// colon), so the name provably cannot collide with any declared table or
// its objects. Empty keys (a keyless table, the pre-arc shape) derive
// nothing, byte-identically with the pre-arc DDL.
func uniqueKeyIndexSQL(table string, keyFields []string) string {
	if len(keyFields) == 0 {
		return ""
	}
	exprs := make([]string, 0, len(keyFields))
	for _, key := range keyFields {
		exprs = append(exprs, "(fields->>'"+key+"')")
	}
	name := `"ukey:` + table + "." + strings.Join(keyFields, ".") + `"`
	return "CREATE UNIQUE INDEX IF NOT EXISTS " + name + " ON " + table + " (" + strings.Join(exprs, ", ") + ")"
}

// keyExtraction is the Postgres key-extraction expression ONE declared key
// field compiles to: `(fields->>'<key>')`. It is the exact expression the
// UNIQUE index was created over (uniqueKeyIndexSQL uses it), so the upsert's
// ON CONFLICT target — which Postgres infers against the expression indexes —
// names the very constraint the declare built.
func keyExtraction(key string) string {
	return "(fields->>'" + key + "')"
}

// keyJSONExtraction is the SEMANTIC form of one key field's extraction —
// `(fields->'<key>')`, the JSONB value itself rather than its text — used by
// the keyed verbs' predicates so the comparison is jsonb-to-jsonb (bind cast
// ::jsonb): Postgres jsonb equality is canonical, so the comparison never
// depends on the engine's JSON text rendering. The conflict target in the
// upsert stays the index's own `->>` expression; only the value comparisons
// read the semantic form (correctness over index-usage micro-tuning — a keyed
// table is app-sized, and the honest comparison must not depend on text
// normalization).
func keyJSONExtraction(key string) string {
	return "(fields->'" + key + "')"
}

// keyWhereAndArgs renders the keyed verbs' key predicate over the table's
// declared key fields, joined in declaration order (composite-ready: single =
// one term today), the Postgres dialect of the sqlite twin's. The bind is the
// key value's TAGGED wire encoding — the encoding the fields blob stores per
// field (dbseal.StoreRow marshals every field's tagged value) — cast ::jsonb
// and compared against the JSONB extraction, so both sides of the comparison
// are jsonb values the engine canonicalizes itself. base is the $n number the
// first key bind takes (the caller's already-numbered predicates — the scope
// fragment — come first in the combined WHERE, so the key binds shift past
// them).
func keyWhereAndArgs(keyFields []string, key map[string]dbproto.Value, base int) (string, []any, error) {
	terms := make([]string, 0, len(keyFields))
	args := make([]any, 0, len(keyFields))
	for i, k := range keyFields {
		text, err := dbproto.KeyWireText(key[k])
		if err != nil {
			return "", nil, err
		}
		terms = append(terms, keyJSONExtraction(k)+" = $"+strconv.Itoa(base+i)+"::jsonb")
		args = append(args, text)
	}
	return strings.Join(terms, " AND "), args, nil
}

// tableAndIndexDDL is the declare response's SQL diagnostic: the full
// deterministic DDL the declare executed — the table and, for a keyed table,
// its UNIQUE expression index (the SQL field is the one dialect-specific
// field; the parity harness deletes it before compare).
func tableAndIndexDDL(table string, keyFields []string) string {
	ddl := createTableSQL(table)
	if idx := uniqueKeyIndexSQL(table, keyFields); idx != "" {
		ddl += "\n" + idx
	}
	return ddl
}

// insertSQLFor is the one row-insert shape the child performs, per table:
// insert_for stamps the verified scope's identity through it. Every value is
// a $n bind; the fields record crosses as the ::jsonb cast of a bound string,
// never interpolated. `table` is allowlist-vetted by every caller.
func insertSQLFor(table string) string {
	return "INSERT INTO " + table + " (id, owner, org, fields, created_at) VALUES ($1, $2, $3, $4::jsonb, $5)"
}

// dataPlane is the foreign's declared trust configuration (TR-3), identical
// to the sqlite twin's. tier is operator configuration (never sniffed); key
// is the verification key (attested only); clock is the foreign's
// authoritative liveness clock in unix ms. A caller can never supply `now`
// on the MAC'd wire. tables is the declared-table allowlist (the selector
// resolves against it; declare registers into it). There is no seed: the
// child creates declared tables EMPTY (storage-generalization I5, ruling 5)
// and the app's own inserts populate them. seal is the resolved at-rest mode
// (sealed-at-rest I6 §9; the I7 field-layer evolution), identical to the
// sqlite twin's: a zero Mode is the fully plaintext posture (legal only for
// a schema with no Secret field — the declare gate enforces that),
// Mode.Fields non-nil carries the dual-era keyring the field envelopes
// derive from, and Mode.Blob seals the whole fields blob per row (false
// under the declared `plain` — the fields-only mode still envelopes Secret
// fields); startup resolved it fail-closed.
type dataPlane struct {
	tier   authcore.Tier
	key    []byte
	clock  func() int64
	admin  bool
	tables *tableSet
	seal   dbseal.Mode
}

func (dp dataPlane) attested() bool { return dp.tier.Attested() }

// nowMS is the foreign's authoritative liveness clock, taken once per request
// and handed to scopeWhere. A nil clock (the zero dataPlane) is the no-server
// test seam 3a established — the loop tests drive dispatch with an empty
// dataPlane and every frame they send is answered before the clock matters;
// main always wires the real wall/fixed clock.
func (dp dataPlane) nowMS() int64 {
	if dp.clock == nil {
		return 0
	}
	return dp.clock()
}

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func envIntDefault(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func envInt64Default(name string, def int64) int64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return def
	}
	return n
}

// resolveDSN is the DSN env contract (ruling 4.2) as a pure function: the
// explicit --dsn flag wins, then BELAY_DB_DSN. Empty means refuse.
func resolveDSN(flagDSN string) string {
	if strings.TrimSpace(flagDSN) != "" {
		return strings.TrimSpace(flagDSN)
	}
	return strings.TrimSpace(os.Getenv("BELAY_DB_DSN"))
}

// missingDSNError is the honest startup refusal, naming the variable the
// interpreter (increment 4) and the operator both know.
func missingDSNError() string {
	return "belay-db-pg: no DSN: set BELAY_DB_DSN (or --dsn) to a Postgres connection string"
}

// The ruling-4.3 pool sizing: a small bounded pool for RECONNECTION
// RESILIENCE, not concurrency. v1's serve is serialized under the
// shared-runtime lock — one request at a time — so the pool never carries
// more than one in-flight query in practice; the extra connections are warm
// spares, not workers. The concurrency arc re-opens pool sizing later (the
// rider is recorded in the spec).
const (
	// MaxConns: bounded small. Four is warm spares and dead-connection
	// replacement headroom; it is not a worker pool, because the loop is
	// serial.
	poolMaxConns = int32(4)
	// MinConns: one connection kept warm so the next request does not pay
	// the handshake, and so the health check has a live connection to
	// maintain between requests (reconnection warmth).
	poolMinConns = int32(1)
	// MaxConnLifetime: connections are recycled well inside any plausible
	// outage window, so a silently-dead connection cannot survive forever
	// between health checks.
	poolMaxConnLifetime = 30 * time.Minute
	// MaxConnIdleTime: an idle spare older than this is dropped; MinConns
	// re-warms one on demand, so the child is never holding dead weight.
	poolMaxConnIdleTime = 5 * time.Minute
	// HealthCheckPeriod: pgxpool's background liveness probe cadence —
	// the built-in reconnection behavior ruling 4.3 cites, on a one-minute
	// heartbeat.
	poolHealthCheckPeriod = time.Minute
)

// poolConfig parses the DSN and applies the ruling-4.3 sizing on top. Pure
// over the DSN string: ParseConfig connects nothing, so the values are
// unit-testable without a server, exactly like resolveDSN and the SQL
// renderers.
func poolConfig(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = poolMaxConns
	cfg.MinConns = poolMinConns
	cfg.MaxConnLifetime = poolMaxConnLifetime
	cfg.MaxConnIdleTime = poolMaxConnIdleTime
	cfg.HealthCheckPeriod = poolHealthCheckPeriod
	return cfg, nil
}

// tableSet is the child's table registry: the declared-name allowlist the
// selector resolves against, plus the declare-ONCE gate — the same shape the
// sqlite twin holds, so the selector semantics are identical across dialects.
// Each name carries its declared Secret fields (the secrecy set the metadata
// rode in, I7 §9.2.3): the write path envelopes exactly those fields inside
// the row's fields payload. The registry starts EMPTY (storage-
// generalization I3): a declare registers one new name, a second declare for
// any registered name is refused, and every selector must name a registered
// table.
type tableSet struct {
	mu      sync.Mutex
	secrets map[string][]string
	keys    map[string][]string
}

// newTableSet builds the empty registry. There is no built-in table.
func newTableSet() *tableSet {
	return &tableSet{secrets: map[string][]string{}, keys: map[string][]string{}}
}

// declare registers a new table name with its declared Secret fields and its
// natural-key fields (record-surface arc I1: the insert path needs the key
// field to name the record in the duplicate-key refusal, §4.5). It reports
// false when the name is already registered — the declare-ONCE refusal. Both
// sets are copied so a later mutation of the declare payload cannot reach a
// registered table.
func (t *tableSet) declare(name string, secrets, keys []string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.secrets[name]; ok {
		return false
	}
	set := make([]string, len(secrets))
	copy(set, secrets)
	t.secrets[name] = set
	t.keys[name] = append([]string(nil), keys...)
	return true
}

// allows reports whether name is a declared table (the selector allowlist).
func (t *tableSet) allows(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.secrets[name]
	return ok
}

// secretsOf reports a declared table's Secret field names, in declaration
// order (nil for a table with none — the write rule treats nil as no
// envelopes). An undeclared name is not a caller here (the selector resolved
// first), so it answers nil like a secretless table.
func (t *tableSet) secretsOf(name string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.secrets[name]
}

// keysOf reports a declared table's natural-key field names, in declaration
// order (nil for a keyless table — the pre-arc shape; the duplicate-key
// refusal only exists for keyed tables). An undeclared name is not a caller
// here (the selector resolved first), so it answers nil like a keyless table.
func (t *tableSet) keysOf(name string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.keys[name]
}

// openBatch is one in-flight bulk call (record-surface arc I3, design-record-
// surface §2.3), the pgx dialect of the sqlite twin's: the transaction the
// call's frames write through, plus the batch-relative count of rows already
// inserted — the count is what lets the all-or-nothing refusal name the failed
// record by its position in the CALLER'S list (index 0 = the first record of
// frame 1), independent of how the parent happened to chunk the call.
type openBatch struct {
	tx   pgx.Tx
	rows int
}

// batchSet is the child's per-call-ID transaction table, byte-for-byte the
// sqlite twin's posture: a bulk call's frames write through ONE transaction
// held open across frames, keyed by the call's Batch id — the first frame
// begins it, every frame inserts inside it, the Final frame commits it, and
// ANY failing frame rolls the whole call back and forgets it (abort). There
// is deliberately no mutex: the write loop is serial (one request frame at a
// time, one response at a time), so the loop IS the guard.
type batchSet struct {
	batches map[string]*openBatch
}

// newBatchSet builds the empty transaction table.
func newBatchSet() *batchSet {
	return &batchSet{batches: map[string]*openBatch{}}
}

// put stores one call's open transaction.
func (b *batchSet) put(batch string, ob *openBatch) { b.batches[batch] = ob }

// drop forgets one call's transaction WITHOUT rolling back — the caller has
// already committed (or already rolled back through ob.tx) when it drops.
func (b *batchSet) drop(batch string) { delete(b.batches, batch) }

// abort rolls one call's transaction back and forgets it — the all-or-nothing
// failure path (ruling 2: any failing frame ends the whole call). A tx that
// already ended rolls back as a no-op; an unknown batch is a no-op, so a
// denial before any frame of the call arrived is safe.
func (b *batchSet) abort(ctx context.Context, batch string) {
	if ob, ok := b.batches[batch]; ok {
		_ = ob.tx.Rollback(ctx)
		delete(b.batches, batch)
	}
}

// busy reports any currently-open batch id — the one-open-batch guard's input
// (a second call's transaction cannot begin while one is open; see
// insertForBulk).
func (b *batchSet) busy() (string, bool) {
	for id := range b.batches {
		return id, true
	}
	return "", false
}

// pgQueryer is the *pgxpool.Pool / pgx.Tx intersection the bulk read-back
// needs: the same $n-parameterized Query both transaction shapes answer.
type pgQueryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// queryManyOn is queryMany against any pgQueryer — the pool or an open
// transaction (pgx.Tx satisfies it). The bulk call's read-back runs INSIDE
// the call's open transaction: the tx's own snapshot is what the stamped rows
// read from, mid-call frames included.
func queryManyOn(dp dataPlane, ctx context.Context, q pgQueryer, table, where string, args []any) ([]dbproto.Row, string, error) {
	sqlText := selectSQL(table, where)
	rows, err := q.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, sqlText, err
	}
	defer rows.Close()
	var out []dbproto.Row
	for rows.Next() {
		row, err := scanRow(rows, table, dp.seal)
		if err != nil {
			return nil, sqlText, err
		}
		out = append(out, *row)
	}
	return out, sqlText, rows.Err()
}

// resolveTable resolves the request's table selector to the SQL table the op
// touches — the sqlite twin's rule byte-for-byte: there is no built-in table
// and no empty-selector default (storage-generalization I3); the selector
// must pass the identifier allowlist AND be a declared name, or the op is
// refused loudly before any SQL. The resolved name is the only string ever
// interpolated into SQL; the identifier gate is what makes that safe (§11.5).
func resolveTable(selector string, dp dataPlane) (string, error) {
	name := selector
	if !dbproto.ValidIdentifier(name) {
		return "", fmt.Errorf("%s", dbproto.ErrorBadTableName(name))
	}
	if !dp.tables.allows(name) {
		return "", fmt.Errorf("%s", dbproto.ErrorUndeclaredTable(name))
	}
	return name, nil
}

// tableOp reports whether the op's dispatch path resolves a table selector:
// every SQL-touching op. The declare is NOT in the set (storage-generalization
// I3): its table is the SCHEMA's table (meta.Table), validated inside the
// declare handler — identifier gate, allowlist-registry take, and the
// interpolated DDL — so an empty request selector cannot block a declare.
// Health, close, and an unknown op are answered without consulting the
// allowlist, so an unknown op keeps its unknown-op diagnostic rather than a
// table error. The set is exactly the sqlite twin's.
func tableOp(op string) bool {
	switch op {
	case dbproto.OpRow, dbproto.OpRows, dbproto.OpCount,
		dbproto.OpRowsFor, dbproto.OpRowsSince, dbproto.OpCountFor, dbproto.OpRowFor,
		dbproto.OpUpdateFor, dbproto.OpInsertFor, dbproto.OpDeleteFor,
		dbproto.OpUpsertFor, dbproto.OpRowForKey, dbproto.OpDeleteForKey,
		dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		return true
	}
	return false
}

// declareTable is the OpDeclare handler (§11.4, RESOLVED), the pg dialect of
// the sqlite twin's: the schema metadata arrives inside the MAC'd op stream,
// the child validates every name and type itself, and the DDL is derived
// deterministically from the metadata (createTableSQL). Declare-ONCE: the
// registry takes the name exactly once, so a re-declaration — of the same
// shape or a different one — is refused. The declared table is created EMPTY
// (storage-generalization I5, ruling 5 — the app seeds itself through its
// own inserts).
func declareTable(ctx context.Context, pool *pgxpool.Pool, resp dbproto.Response, req dbproto.Request, dp dataPlane) dbproto.Response {
	meta := req.Schema
	if meta == nil {
		resp.Error = dbproto.ErrorNoSchema()
		return resp
	}
	if err := validateSchemaMeta(meta); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The fields-key rule (I7, §9.2.3), byte-identically with the sqlite
	// twin: a schema carrying a Secret<String> field into a KEYLESS plaintext
	// posture is refused before the registry take — the keyless child could
	// never envelope the field, so the first write would be a plaintext store
	// of a value the type promises to seal. The refusal leaves the name
	// unregistered (declare-once does not consume it); `plain` WITH a key is
	// the legal fields-only mode and passes.
	secrets := dbseal.SecretFieldNames(meta)
	if len(secrets) > 0 && dp.seal.Fields == nil {
		resp.Error = dbproto.ErrorSecretFieldNoKey(meta.Table, secrets[0])
		return resp
	}
	// The natural-key seal rule (record-surface arc I1), byte-identically
	// with the sqlite twin: the key's UNIQUE expression index extracts from
	// the PLAINTEXT blob, so a keyed table under the sealed default (the
	// whole blob is ciphertext per row) is refused before the registry take
	// — every extraction would answer NULL and the key would silently stop
	// being a key. The fields-only mode (`plain` plus the key) keeps the
	// non-Secret fields plaintext, so the index reads exactly what the
	// record carries.
	if len(meta.KeyFields) > 0 && dp.seal.Blob {
		resp.Error = dbproto.ErrorKeyFieldSealedBlob(meta.Table, meta.KeyFields[0])
		return resp
	}
	if !dp.tables.declare(meta.Table, secrets, meta.KeyFields) {
		resp.Error = dbproto.ErrorRedeclaredTable(meta.Table)
		return resp
	}
	if err := initSchema(ctx, pool, meta.Table, meta.KeyFields); err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.SQL = tableAndIndexDDL(meta.Table, meta.KeyFields)
	return resp
}

// validateSchemaMeta enforces the declare metadata's contract before the
// child does anything with it, byte-identically with the sqlite twin: the
// table name is a legal identifier, every field name is a legal non-reserved
// identifier, no name is declared twice, every field type is in the closed
// 4-tag wire vocabulary, the secrecy metadata is well-formed (I7 §9.2.3 —
// no orphan flags, a flagged field is exactly String), and the natural-key
// metadata is well-formed (record-surface arc I1 — legal identifiers,
// declared fields only, no entry twice). Every failure text comes from
// dbproto, so both dialect children refuse byte-identically on the wire.
func validateSchemaMeta(meta *dbproto.SchemaMeta) error {
	if meta.Table == "" || !dbproto.ValidIdentifier(meta.Table) {
		return fmt.Errorf("%s", dbproto.ErrorBadTableName(meta.Table))
	}
	seen := make(map[string]bool, len(meta.Fields))
	for _, f := range meta.Fields {
		if f.Name == "" || !dbproto.ValidIdentifier(f.Name) {
			return fmt.Errorf("%s", dbproto.ErrorBadFieldName(f.Name))
		}
		if dbproto.IsTenancyField(f.Name) {
			return fmt.Errorf("%s", dbproto.ErrorReservedField(f.Name))
		}
		if seen[f.Name] {
			return fmt.Errorf("%s", dbproto.ErrorDuplicateField(f.Name))
		}
		seen[f.Name] = true
		if !dbproto.ValidFieldType(f.Type) {
			return fmt.Errorf("%s", dbproto.ErrorBadFieldType(f.Name, f.Type))
		}
	}
	if err := dbproto.ValidateSchemaSecrecy(meta); err != nil {
		return err
	}
	if err := dbproto.ValidateSchemaKeys(meta); err != nil {
		return err
	}
	return nil
}

func main() {
	fs := flag.NewFlagSet("belay-db-pg", flag.ContinueOnError)
	dsnFlag := fs.String("dsn", os.Getenv("BELAY_DB_DSN"), "postgres connection string (defaults to BELAY_DB_DSN)")
	admin := fs.Bool("admin", os.Getenv("BELAY_DB_ADMIN") == "1", "enable the unscoped raw row/rows/count ops in the LOCAL tier (the trusted interpreter sets BELAY_DB_ADMIN=1)")
	deployment := fs.String("deployment", envOr("BELAY_DB_TIER", string(authcore.TierLocal)), "declared data tier: local | ci | shared (defaults to BELAY_DB_TIER, then local)")
	keyFD := fs.Int("key-fd", envIntDefault("BELAY_DB_KEY_FD", authcore.SupervisorKeyFD), "supervisor key descriptor (attested tiers); -1 means unconfigured")
	keyMount := fs.String("key-mount", os.Getenv("BELAY_DB_KEY_MOUNT"), "read-only key mount (attested tiers); empty means unconfigured")
	clockMS := fs.Int64("clock-ms", envInt64Default("BELAY_DB_CLOCK_MS", 0), "TEST-ONLY fixed liveness clock in unix ms; 0 uses the wall clock")
	// Sealed-at-rest I6 (§9): the at-rest mode resolves at startup exactly as
	// the sqlite twin's, fail-closed. The interpreter delivers the mode as
	// spawn env (the same channel contract as BELAY_DB_DSN); the flags exist
	// so a hand-run child can name the same surface. `--seal` accepts only
	// the literal `plain` (the declared opt-out, §9.2.2); the keys are the
	// `db.key` / `db.key.prev` secret values, `era=<n>:<64 hex>` or a bare
	// 64-hex key.
	sealMode := fs.String("seal", os.Getenv(dbseal.EnvMode), "plaintext at-rest opt-out: the literal `plain` (defaults to "+dbseal.EnvMode+"; the interpreter delivers the declared `plain` word)")
	sealKey := fs.String("seal-key", os.Getenv(dbseal.EnvKey), "current-era seal key: `era=<n>:<64 hex>` or a bare 64-hex key (defaults to "+dbseal.EnvKey+")")
	sealKeyPrev := fs.String("seal-key-prev", os.Getenv(dbseal.EnvKeyPrev), "previous-era seal key of the dual-era read window, era exactly current−1 (defaults to "+dbseal.EnvKeyPrev+")")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db-pg:", err)
		os.Exit(2)
	}
	dsn := resolveDSN(*dsnFlag)
	if dsn == "" {
		// The honest refusal: no silent empty-connect, the same loud failure
		// the interpreter's DSN-less spawn path gets in increment 4.
		fmt.Fprintln(os.Stderr, missingDSNError())
		os.Exit(2)
	}
	tier, terr := authcore.ParseTier(*deployment)
	if terr != nil {
		fmt.Fprintf(os.Stderr, "belay-db-pg: %v\n", terr)
		os.Exit(2)
	}
	var key []byte
	if tier.Attested() {
		loaded, lerr := authcore.LoadSigningKey(authcore.KeyConfig{
			Tier:      tier,
			FD:        *keyFD,
			MountPath: *keyMount,
		})
		if lerr != nil {
			// Fail closed: an attested tier with no verifiable key refuses to
			// start. The ladder is named in the diagnostic (fd / mount /
			// keyring; env is local-only).
			fmt.Fprintf(os.Stderr, "belay-db-pg: %v\n", lerr)
			os.Exit(2)
		}
		key = loaded.Key
		for _, w := range loaded.Warnings {
			fmt.Fprintln(os.Stderr, "belay-db-pg: note: "+w)
		}
		if *admin {
			fmt.Fprintln(os.Stderr, "belay-db-pg: note: --admin/BELAY_DB_ADMIN is ignored in the attested tier; raw row/rows/count are absent from the attested wire (Q16)")
		}
	} else if strings.TrimSpace(*keyMount) != "" {
		fmt.Fprintln(os.Stderr, "belay-db-pg: note: a key mount is configured but the declared local tier uses v1 (unattested); the key is unused")
	}
	clock := func() int64 {
		if *clockMS > 0 {
			return *clockMS
		}
		return time.Now().UnixMilli()
	}
	// The at-rest mode resolves BEFORE the pool connects (sealed-at-rest I6,
	// §9), byte-for-byte the sqlite twin's rule: a child started with neither
	// the declared `plain` opt-out nor a seal key refuses loudly (exit 2,
	// fail-closed), a contradictory delivery refuses, and a malformed key
	// refuses with the grammar. ResolveMode returns a nil keyring exactly for
	// the declared plaintext mode.
	if raw := strings.TrimSpace(*sealMode); raw != "" && raw != dbseal.ModePlain {
		fmt.Fprintf(os.Stderr, "belay-db-pg: bad --seal %q: the only plaintext opt-out is the literal %q (the declared `plain` word)\n", raw, dbseal.ModePlain)
		os.Exit(2)
	}
	seal, serr := dbseal.ResolveMode(strings.TrimSpace(*sealMode) == dbseal.ModePlain, *sealKey, *sealKeyPrev)
	if serr != nil {
		fmt.Fprintf(os.Stderr, "belay-db-pg: %v\n", serr)
		os.Exit(2)
	}
	dp := dataPlane{tier: tier, key: key, clock: clock, admin: *admin, tables: newTableSet(), seal: seal}

	// Ruling 4.3: the small bounded pool. poolConfig is pure; NewWithConfig
	// is where the child actually connects (and refuses loudly, exit 1, if
	// it cannot — no silent empty-connect). The loop below stays strictly
	// serial; the pool is the CONNECTION layer only — resilience, not
	// concurrency.
	ctx := context.Background()
	cfg, err := poolConfig(dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "belay-db-pg: parse DSN:", err)
		os.Exit(1)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "belay-db-pg: connect:", err)
		os.Exit(1)
	}
	defer pool.Close()
	// There is NO startup DDL/seed (storage-generalization I3): the registry
	// is empty and the declare op is the ONLY DDL path; every op thereafter
	// serves through the same pool.

	// The bulk calls' per-call-ID transaction table (record-surface arc I3,
	// design-record-surface §2.3), the sqlite twin's shape: one batchSet for
	// the process's lifetime, touched only from dispatch under the serial
	// loop — no lock.
	batches := newBatchSet()

	respond := func(req dbproto.Request) dbproto.Response {
		return dispatch(ctx, pool, batches, req, dp)
	}
	runLoop(bufio.NewReaderSize(os.Stdin, 64<<10), bufio.NewWriter(os.Stdout), respond)
}

// runLoop is the newline-JSON loop, shared shape with the sqlite twin: one
// request frame per line, one response per line, frames over the 1 MiB cap
// discarded with a protocol error, and the child never exiting on an
// oversized or malformed frame. The responder is injected so the loop is
// testable without a server; main wires the SQL dispatch into it. OpClose
// flushes and returns; stdin EOF returns likewise.
func runLoop(in *bufio.Reader, out *bufio.Writer, respond func(dbproto.Request) dbproto.Response) {
	defer out.Flush()
	for {
		line, tooLong, rerr := dbproto.ReadFrame(in, dbproto.MaxFrameBytes)
		if rerr == io.EOF {
			return
		}
		if rerr != nil {
			fmt.Fprintln(os.Stderr, "belay-db-pg: read stdin:", rerr)
			os.Exit(1)
		}
		if tooLong {
			emit(out, dbproto.Response{Error: dbproto.ErrorFrameTooLong(dbproto.MaxFrameBytes)})
			continue
		}
		if strings.TrimSpace(string(line)) == "" {
			continue
		}
		var req dbproto.Request
		if err := json.Unmarshal(line, &req); err != nil {
			emit(out, dbproto.Response{Error: dbproto.ErrorInvalidRequest(err)})
			continue
		}
		if req.Op == dbproto.OpClose {
			emit(out, dbproto.Response{ID: req.ID, OK: true})
			return
		}
		emit(out, respond(req))
	}
}

func emit(w *bufio.Writer, resp dbproto.Response) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(resp)
	_ = w.Flush()
}

// initSchema creates one table idempotently — and NOTHING else. It runs ONCE
// per table, at declare time — the declare op is the ONLY DDL path
// (storage-generalization I3: no startup demo table). The declared table
// starts EMPTY (storage-generalization I5, ruling 5): the child-side demo
// seed is GONE, so a fresh Postgres answers zero rows and every number a run
// prints came through the belt — the scaffold's `--seed` route (app source
// through the real identity/write path) or the app's own inserts.
// pgx auto-caches statements, so nothing here needs an explicit Prepare.
// `table` is allowlist-vetted by every caller.
func initSchema(ctx context.Context, pool *pgxpool.Pool, table string, keyFields []string) error {
	if _, err := pool.Exec(ctx, createTableSQL(table)); err != nil {
		return err
	}
	// The natural key's UNIQUE expression index (record-surface arc I1,
	// §4.2), byte-identically with the sqlite twin's rule: a keyed table's
	// uniqueness is derived from the declare metadata, created at declare
	// time alongside the table, idempotently (IF NOT EXISTS) exactly as the
	// table itself. A keyless table derives nothing (a no-op),
	// byte-identically with the pre-arc shape.
	if idx := uniqueKeyIndexSQL(table, keyFields); idx != "" {
		if _, err := pool.Exec(ctx, idx); err != nil {
			return err
		}
	}
	// R2: created_at is the store-maintained creation stamp. A pre-R2
	// database has no column, so add it idempotently (a no-op on a fresh
	// schema) and backfill rows that predate it with the migration wall
	// time. A fresh database backfills nothing (no rows yet); inserts stamp
	// their rows through insertFor.
	return ensureCreatedAt(ctx, pool, table)
}

// ensureCreatedAt adds the R2 created_at column to a pre-existing table
// and backfills rows that predate it. Postgres's ADD COLUMN IF NOT EXISTS
// makes the ALTER idempotent (the sqlite twin matches the duplicate-column
// error instead). The backfill stamps the migration wall time on legacy rows
// (created_at = 0); a re-run finds none.
func ensureCreatedAt(ctx context.Context, pool *pgxpool.Pool, table string) error {
	if _, err := pool.Exec(ctx, createdAtColumnSQL(table)); err != nil {
		return err
	}
	if _, err := pool.Exec(ctx, "UPDATE "+table+" SET created_at = $1 WHERE created_at = 0", time.Now().UnixMilli()); err != nil {
		return err
	}
	return nil
}

func dispatch(ctx context.Context, pool *pgxpool.Pool, batches *batchSet, req dbproto.Request, dp dataPlane) dbproto.Response {
	resp := dbproto.Response{ID: req.ID}
	// The schema metadata belongs to the declare op alone: any other op that
	// carries one is refused rather than guessed at, byte-identically with
	// the sqlite twin (the parity harness compares this text).
	if req.Schema != nil && req.Op != dbproto.OpDeclare {
		resp.Error = fmt.Sprintf("protocol: op %s does not carry schema metadata (the declare op does)", req.Op)
		return resp
	}
	// A scoped op's claim is verified ONCE, before any predicate. The claim is
	// built with exactly the request's table selector, so the selector is
	// INSIDE the MAC input: a scope token minted for one table cannot be
	// verified or replayed against another (§3.2). A bad MAC (or a v1 claim
	// outside local) is a refusal; the foreign never falls back to unverified
	// fields. The verified scope replaces the request's scope.
	if scopedOp(req.Op) {
		scope, verr := verifyScope(req.Scope, req.Table, dp)
		if verr != nil {
			resp.Error = verr.Error()
			return resp
		}
		req.Scope = scope
	}
	// The selector resolves after the claim is verified (the MAC binds the
	// selector as SENT, then the child resolves it) — the sqlite twin's rule
	// byte-for-byte. The resolved name is the only string interpolated into
	// SQL, and it is gated on the declared allowlist (§11.5). Only
	// SQL-touching ops resolve: health, close, and an unknown op are
	// answered on their own protocol terms.
	var table string
	if tableOp(req.Op) {
		var terr error
		table, terr = resolveTable(req.Table, dp)
		if terr != nil {
			resp.Error = terr.Error()
			return resp
		}
	}
	nowMS := dp.nowMS()
	switch req.Op {
	case dbproto.OpDeclare:
		return declareTable(ctx, pool, resp, req, dp)
	case dbproto.OpRow:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRow)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRow)
		}
		row, found, sqlText, err := queryOne(dp, ctx, pool, table, "id = $1", []any{req.RowID})
		return fill(resp, row, found, sqlText, err)
	case dbproto.OpRows:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRows)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRows)
		}
		rows, sqlText, err := queryMany(dp, ctx, pool, table, "", nil)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpCount:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpCount)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpCount)
		}
		count, sqlText, err := queryCount(ctx, pool, table, "", nil)
		return fillCount(resp, count, sqlText, err)
	case dbproto.OpRowsFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		rows, sqlText, err := queryMany(dp, ctx, pool, table, where, args)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpRowsSince:
		// R2: the scoped range query. The SAME scopeWhere predicate as rows_for
		// is preserved; created_at >= $n is the only addition, bound (never
		// interpolated). An expired/unknown scope sees nothing, exactly as
		// rows_for.
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		sinceClause := sinceSQL(len(args) + 1)
		if where == "" {
			where = sinceClause
		} else {
			where = where + " AND " + sinceClause
		}
		args = append(args, req.Since)
		rows, sqlText, err := queryMany(dp, ctx, pool, table, where, args)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpCountFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			count := int64(0)
			return fillCount(resp, &count, "", nil)
		}
		count, sqlText, err := queryCount(ctx, pool, table, where, args)
		return fillCount(resp, count, sqlText, err)
	case dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		value, empty, bad, sqlText, err := queryAggregate(dp, ctx, pool, table, req.Scope, nowMS, req.Op, req.Field)
		return fillAggregate(resp, value, empty, bad, sqlText, err)
	case dbproto.OpRowFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fill(resp, nil, false, "", nil)
		}
		where, args = combine("id = $1", req.RowID, where, args)
		row, found, sqlText, err := queryOne(dp, ctx, pool, table, where, args)
		return fill(resp, row, found, sqlText, err)
	case dbproto.OpUpdateFor:
		return updateFor(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpInsertFor:
		if req.Rows != nil || req.Batch != "" {
			return insertForBulk(dp, ctx, pool, batches, table, resp, req, nowMS)
		}
		return insertFor(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpDeleteFor:
		return deleteFor(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpUpsertFor:
		return upsertFor(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpRowForKey:
		return rowForKey(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpDeleteForKey:
		return deleteForKey(dp, ctx, pool, table, resp, req, nowMS)
	case dbproto.OpHealth:
		resp.OK = true
		return resp
	default:
		resp.Error = dbproto.ErrorUnknownOp(req.Op)
		return resp
	}
}

// scopedOp reports whether an op carries a scope claim that must be verified.
// The set is exactly the sqlite twin's closed set — there are no count_by
// children ops: the grouped folds are the interpreter's, over rows_for.
func scopedOp(op string) bool {
	switch op {
	case dbproto.OpRowsFor, dbproto.OpRowsSince, dbproto.OpCountFor, dbproto.OpRowFor, dbproto.OpUpdateFor, dbproto.OpDeleteFor, dbproto.OpInsertFor,
		dbproto.OpUpsertFor, dbproto.OpRowForKey, dbproto.OpDeleteForKey,
		dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		return true
	}
	return false
}

// verifyScope enforces the wire generation and the downgrade rule, byte-for-
// byte the sqlite twin's semantics and error text. A MAC'd claim (the scope/v3
// generation, wire Version 3) carries no caller clock; v1 is the plain local
// claim and is refused outside a declared `local` tier. The claim is built
// with exactly the
// request's table selector (the MAC-bound Table field), so the selector is
// inside the MAC input and a cross-table replay fails verification before
// any predicate is built (§3.2). A bad MAC (or a MAC'd claim in a tier with no
// key) is a refusal, never a fallback.
func verifyScope(sc *dbproto.Scope, table string, dp dataPlane) (*dbproto.Scope, error) {
	if sc == nil {
		return nil, fmt.Errorf("scope: scoped op requires a scope claim")
	}
	if sc.Version >= 2 {
		// `now` is structurally absent from the attested path: a v2 claim that
		// carries one is refused rather than silently ignored.
		if sc.Now != 0 {
			return nil, fmt.Errorf("scope: a MAC'd claim must not carry a caller `now`; the foreign clock is authoritative")
		}
		if len(dp.key) == 0 {
			return nil, fmt.Errorf("scope: E_KEY: no signing key loaded, so a MAC'd claim cannot be verified")
		}
		claim := authcore.ScopeClaim{
			Kind:      sc.Kind,
			Owner:     sc.Owner,
			Org:       sc.Org,
			Write:     sc.Write,
			ExpiresAt: sc.ExpiresAt,
			ScopeID:   sc.ScopeID,
			Table:     table,
		}
		if err := authcore.VerifyScopeMAC(dp.key, claim, sc.MAC); err != nil {
			return nil, fmt.Errorf("scope: claim refused: %v", err)
		}
		return sc, nil
	}
	// v1: the plain trusted-consumer claim. Accepted only in a declared local
	// tier; any other tier refuses the downgrade rather than honouring it.
	if dp.attested() {
		return nil, fmt.Errorf("scope: E_SCOPE: v1/unkeyed claim refused in the declared %s tier; the attested wire is v3 (an unkeyed tier must declare deployment: local)", dp.tier)
	}
	return sc, nil
}

// unscopedRefused is the loud protocol error for a raw, unscoped op when the
// process was not started as the trusted consumer. Scoped `*_for` verbs
// remain available; this refusal makes the unscoped surface explicit and
// opt-in rather than a default capability any second consumer can call.
func unscopedRefused(resp dbproto.Response, op string) dbproto.Response {
	resp.Error = dbproto.ErrorUnscopedOp(op)
	return resp
}

// attestedRawRefused is the attested tier's answer to a raw op: the surface is
// ABSENT there, not merely admin-gated. `--admin` is a local trusted-consumer
// switch, and a flag a second consumer can pass is not attestation (Q16).
func attestedRawRefused(resp dbproto.Response, op string) dbproto.Response {
	resp.Error = dbproto.ErrorAttestedRawOp(op)
	return resp
}

func fill(resp dbproto.Response, row *dbproto.Row, found bool, sqlText string, err error) dbproto.Response {
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Found = found
	resp.Row = row
	resp.SQL = sqlText
	return resp
}

func fillRows(resp dbproto.Response, rows []dbproto.Row, sqlText string, err error) dbproto.Response {
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Rows = rows
	resp.SQL = sqlText
	return resp
}

func fillCount(resp dbproto.Response, count *int64, sqlText string, err error) dbproto.Response {
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Count = count
	resp.SQL = sqlText
	return resp
}

// fillAggregate answers a scoped aggregate, byte-for-byte the sqlite twin's
// shape. Empty and BadField are value-shaped facts (OK=true): the interpreter
// maps them to LookupError.empty and a fail-closed runtime field stop. Only a
// SQL/transport error is a protocol failure.
func fillAggregate(resp dbproto.Response, value *int64, empty bool, badField, sqlText string, err error) dbproto.Response {
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Value = value
	resp.Empty = empty
	resp.BadField = badField
	resp.SQL = sqlText
	return resp
}

// placeholderRe matches one $n bind placeholder in a rendered WHERE fragment.
var placeholderRe = regexp.MustCompile(`\$(\d+)`)

// shiftPlaceholders renumbers every $n placeholder in a rendered fragment by
// adding off, so a fragment composed under an earlier predicate keeps its
// binds aligned with the argument slice order. Only the placeholder tokens
// are rewritten; no value is ever interpolated into SQL.
func shiftPlaceholders(where string, off int) string {
	return placeholderRe.ReplaceAllStringFunc(where, func(tok string) string {
		n, err := strconv.Atoi(tok[1:])
		if err != nil {
			return tok
		}
		return "$" + strconv.Itoa(n+off)
	})
}

// scopeWhere renders the scope's pushdown predicate with $n placeholders.
// live=false means the scope sees nothing (expired, unknown kind, or a non-
// owner/org/admin scope), and the caller answers without touching SQL: a
// missing row is not an oracle and a denial stays a denial.
//
// Liveness uses the FOREIGN's clock for a MAC'd claim (`nowMS`, taken once per
// request); a v1 local claim still carries its own `Now`, exactly as the
// sqlite twin.
func scopeWhere(sc *dbproto.Scope, nowMS int64) (where string, args []any, live bool) {
	if sc == nil {
		return "", nil, false
	}
	at := sc.Now
	if sc.Version >= 2 {
		at = nowMS
	}
	if sc.ExpiresAt > 0 && at > sc.ExpiresAt {
		return "", nil, false
	}
	switch sc.Kind {
	case "admin":
		return "", nil, true
	case "owner":
		return "owner = $1", []any{sc.Owner}, true
	case "org":
		return "org = $1", []any{sc.Org}, true
	}
	return "", nil, false
}

// combine joins one mandatory predicate with the scope predicate. The id bind
// is always $1; the scope fragment's placeholders shift up one number so the
// argument slice order matches, matching the sqlite twin's id-first combine.
func combine(idClause string, id int64, where string, args []any) (string, []any) {
	if where == "" {
		return idClause, []any{id}
	}
	out := idClause + " AND " + shiftPlaceholders(where, 1)
	return out, append([]any{id}, args...)
}

// selectSQL renders the SELECT for a WHERE shape built only from $n
// placeholders. fields is cast to text so the JSONB column scans into the
// same string the codec unmarshals on the sqlite twin — identical wire shape,
// different column type. `table` is allowlist-vetted by every caller.
func selectSQL(table, where string) string {
	q := "SELECT id, owner, org, fields::text FROM " + table
	if where != "" {
		q += " WHERE " + where
	}
	return q + " ORDER BY id"
}

// countSQL renders the COUNT for a $n-placeholder WHERE shape.
func countSQL(table, where string) string {
	q := "SELECT COUNT(*) FROM " + table
	if where != "" {
		q += " WHERE " + where
	}
	return q
}

func queryMany(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table, where string, args []any) ([]dbproto.Row, string, error) {
	sqlText := selectSQL(table, where)
	rows, err := pool.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, sqlText, err
	}
	defer rows.Close()
	var out []dbproto.Row
	for rows.Next() {
		row, err := scanRow(rows, table, dp.seal)
		if err != nil {
			return nil, sqlText, err
		}
		out = append(out, *row)
	}
	return out, sqlText, rows.Err()
}

func queryOne(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table, where string, args []any) (*dbproto.Row, bool, string, error) {
	sqlText := selectSQL(table, where)
	row := pool.QueryRow(ctx, sqlText, args...)
	wr, err := scanRow(row, table, dp.seal)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, sqlText, nil
	}
	if err != nil {
		return nil, false, sqlText, err
	}
	return wr, true, sqlText, nil
}

func queryCount(ctx context.Context, pool *pgxpool.Pool, table, where string, args []any) (*int64, string, error) {
	sqlText := countSQL(table, where)
	var n int64
	if err := pool.QueryRow(ctx, sqlText, args...).Scan(&n); err != nil {
		return nil, sqlText, err
	}
	return &n, sqlText, nil
}

// updateSQLText renders the MERGE update for a WHERE shape built from $n
// placeholders. fields is bound as $1 (the ::jsonb cast of a JSON string, the
// same shape the seed uses), the id as $2, and the scope fragment's
// placeholders shift up two to stay aligned with the argument slice.
func updateSQLText(table, where string) string {
	sqlText := "UPDATE " + table + " SET fields = $1 WHERE id = $2"
	if where != "" {
		sqlText += " AND " + shiftPlaceholders(where, 2)
	}
	return sqlText
}

// deleteSQLText renders the scoped delete. The id bind is $1 and the scope
// fragment's placeholders shift up one.
func deleteSQLText(table, where string) string {
	sqlText := "DELETE FROM " + table + " WHERE id = $1"
	if where != "" {
		sqlText += " AND " + shiftPlaceholders(where, 1)
	}
	return sqlText
}

// sinceSQL renders the R2 rows_since range clause with the n-th bind, so the
// lower time bound crosses as a parameter, never interpolated.
func sinceSQL(n int) string {
	return "created_at >= $" + strconv.Itoa(n)
}

// queryAggregate folds an Int field over a scope's rows (IT-3). It pushes the
// SAME scopeWhere predicate rows_for uses, then re-applies the in-memory
// rowVisible belt to every returned row before folding — an aggregate must not
// see a row outside the scope. The FIELD is never interpolated into SQL: the
// row's `fields` JSONB column is folded in Go, so a bad field is reported as
// BadField and fails closed at the verb layer.
func queryAggregate(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, sc *dbproto.Scope, nowMS int64, op, field string) (*int64, bool, string, string, error) {
	where, args, live := scopeWhere(sc, nowMS)
	if !live {
		return nil, true, "", "", nil
	}
	rows, sqlText, err := queryMany(dp, ctx, pool, table, where, args)
	if err != nil {
		return nil, false, "", sqlText, err
	}
	value, empty, bad := aggregateFold(sc, op, field, rows)
	return value, empty, bad, sqlText, nil
}

// aggregateFold is queryAggregate's post-query computation, pure so it is
// testable without a server (3a's seam pattern): the rowVisible belt
// re-applied per row, then the fold of the named field.
//
// The arithmetic matches interp.foldScopedRows byte for byte: sum wraps in
// uint64 (like List.sum), avg is truncating int64 division toward zero (Go's
// `/`, Q6), min/max are signed comparisons.
func aggregateFold(sc *dbproto.Scope, op, field string, rows []dbproto.Row) (*int64, bool, string) {
	field = strings.TrimPrefix(field, ".")
	if field == "" {
		return nil, false, "field name is empty"
	}
	var count int64
	var total uint64
	var best int64
	for i := range rows {
		row := &rows[i]
		if !rowVisible(sc, row) {
			// The pushdown and the belt disagree: honour the belt, never widen.
			continue
		}
		fv, ok := row.Fields[field]
		if !ok {
			// The aggregate skip-absent (record-surface arc I4, §3.6): a
			// nullable field's omitted key is the field's ABSENCE, not a type
			// error — the row is skipped, never folded as a missing value. A
			// present non-Int still refuses BadField below.
			continue
		}
		if fv.I == nil {
			return nil, false, "field ." + field + " is not Int on row " + rowIDText(row)
		}
		n := *fv.I
		if count == 0 || (op == dbproto.OpMinFor && n < best) || (op == dbproto.OpMaxFor && n > best) {
			best = n
		}
		total += uint64(n)
		count++
	}
	if count == 0 {
		return nil, true, ""
	}
	var value int64
	switch op {
	case dbproto.OpSumFor:
		value = int64(total)
	case dbproto.OpAvgFor:
		value = int64(total) / count
	case dbproto.OpMinFor, dbproto.OpMaxFor:
		value = best
	default:
		return nil, false, "unknown aggregate " + op
	}
	return &value, false, ""
}

// rowIDText renders a row's id for a field-stop message, or "?" when absent.
func rowIDText(row *dbproto.Row) string {
	if row == nil {
		return "?"
	}
	if id, ok := row.Fields["id"]; ok && id.I != nil {
		return strconv.FormatInt(*id.I, 10)
	}
	return "?"
}

// rowScanner is the *pgx.Row / pgx.Rows intersection Scan needs.
type rowScanner interface {
	Scan(dest ...any) error
}

// sealedFromStored normalizes one scanned fields::text value into the stored
// blob the at-rest rule reads: a sealed blob lives in the JSONB column as a
// QUOTED JSON string (the bare `sealed:` text is not JSON, so `$n::jsonb`
// would refuse it — sealed-at-rest I6, §9), and `fields::text` returns that
// string literal with its quotes on. The function reports ok=true exactly
// when the stored value unquotes to a sealed blob; every other stored shape
// (a JSON object — legacy plaintext or a plain-mode row) is the caller's cue
// to decode as-is.
func sealedFromStored(raw string) (string, bool) {
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return "", false
	}
	return s, dbseal.IsSealed(s)
}

// quotedJSON renders s as a JSON string literal — the JSONB framing for a
// sealed blob on write. The blob's own bytes (hex digits and colons) never
// need escaping, so the stored form is exactly `"sealed:<era>:<nonce>:<ct>"`.
func quotedJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		// Marshal of a plain string cannot fail; the branch keeps the helper
		// total without inventing a framing.
		return `"` + s + `"`
	}
	return string(b)
}

// scanRow decodes one scanned row into the wire Row shape, the sqlite twin's
// at-rest read rule adapted to the JSONB framing: a sealed blob (stored as a
// quoted JSON string) has its framing unquoted first, then the shared
// dbseal.Mode.OpenRow read rule applies — the blob unseals against the
// dual-era window, every field envelope inside the payload opens against the
// same window, and a legacy plaintext JSON-object row reads as-is (the
// migration-on-write pattern; the row's next write seals and envelopes it).
// In a keyless posture a sealed row is the loud ErrPlainMode canary and an
// envelope is the loud ErrFieldNoKey canary — the sealed store is unreadable
// without the key, by design — never silent garbage.
func scanRow(s rowScanner, table string, seal dbseal.Mode) (*dbproto.Row, error) {
	var (
		id    int64
		owner string
		org   string
		raw   string
	)
	if err := s.Scan(&id, &owner, &org, &raw); err != nil {
		return nil, err
	}
	// The JSONB framing comes off a sealed blob before the read rule sees it
	// (`fields::text` returns the string literal with its quotes on); a JSON
	// object row — legacy plaintext or a fields-only/plain-mode payload —
	// rides as-is.
	stored := raw
	if blob, sealed := sealedFromStored(raw); sealed {
		stored = blob
	}
	fields, err := seal.OpenRow(table, stored)
	if err != nil {
		return nil, fmt.Errorf("decode fields for id %d: %w", id, err)
	}
	fields["id"] = dbproto.NewInt(id)
	fields["owner"] = dbproto.NewAtom("." + owner)
	fields["org"] = dbproto.NewAtom("." + org)
	return &dbproto.Row{Fields: fields}, nil
}

func updateFor(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned: an update that tries to change owner or
	// org is a denial, matching ScratchDB.Update's provider guard.
	existing, found, _, err := queryOne(dp, ctx, pool, table, "id = $1", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || !rowVisible(req.Scope, existing) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	for _, key := range []string{"owner", "org"} {
		if got, ok := req.Row[key]; ok {
			want := existing.Fields[key]
			if !sameWire(got, want) {
				resp.OK = true
				resp.Denied = true
				return resp
			}
		}
	}
	// MERGE, never replace: start from the stored non-identity fields and
	// overlay the fields the request names. A partial update therefore cannot
	// silently drop a field it did not mention. Identity columns are owned by
	// the row and were pinned above.
	stored := make(map[string]dbproto.Value, len(existing.Fields)+len(req.Row))
	for k, v := range existing.Fields {
		switch k {
		case "id", "owner", "org":
			continue
		}
		stored[k] = v
	}
	for k, v := range req.Row {
		switch k {
		case "id", "owner", "org":
			continue
		}
		stored[k] = v
	}
	// Sealed-at-rest I6 §9 plus the Secret field layer (I7, §9.2.3): the
	// row's fields always write through the resolved Mode — the declared
	// Secret fields envelope FIRST (always, so ciphertext survives the
	// engine-level `plain` opt-out), then the whole blob seals unless the
	// mode is the fields-only/plaintext posture. A legacy plaintext row is
	// sealed by its next write (the migration-on-write pattern) and a merged
	// sealed row re-seals whole. Under the blob seal the payload crosses as a
	// QUOTED JSON string so `$1` (the ::jsonb-cast JSON the column holds)
	// accepts it — the bare `sealed:` framing is not JSON; a fields-only or
	// plain-mode payload is a JSON object and rides bare. The sqlite twin
	// binds the bare blob into its TEXT column.
	payload, serr := dp.seal.StoreRow(table, stored, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	if dp.seal.Blob {
		payload = quotedJSON(payload)
	}
	sqlText := updateSQLText(table, where)
	sqlArgs := []any{payload, req.RowID}
	sqlArgs = append(sqlArgs, args...)
	tag, err := pool.Exec(ctx, sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	// pgx v5's CommandTag carries the affected count without an error.
	affected := tag.RowsAffected()
	if affected == 0 {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	updated, _, _, err := queryOne(dp, ctx, pool, table, "id = $1", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Found = true
	resp.Row = updated
	resp.SQL = sqlText
	return resp
}

// insertFor adds a NEW row owned by the scope's identity, the layer-4
// go.postgres half of `db.insert_for`. It mirrors updateFor's write gate —
// liveness (scopeWhere, the foreign clock) and the Write bit, else a denial —
// then stamps the identity columns from the VERIFIED scope claim (Owner and
// Org as bare ids), never from the request, so an inserted row is always
// the scope's own. The id is `COALESCE(MAX(id),0)+1` and created_at is the
// foreign's own clock, both assigned inside one transaction so the id read and
// the write are atomic (the seed inserts explicit ids through the same
// insertSQL shape, so the BIGSERIAL sequence stays untouched by this child's
// own writes). The read-back re-applies the rowVisible belt before returning
// the row, so a bug that widened the scope cannot hand back a row the scope
// must not see.
// isUniqueViolation reports whether an insert error is a UNIQUE constraint
// firing (the Postgres dialect's SQLSTATE 23505, through pgconn's typed
// error). The caller gates on the table being keyed, so this only ever
// normalizes the natural key's expression-index refusal (record-surface arc
// I1, §4.5).
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func insertFor(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	_, _, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned out of the request: id/owner/org come from
	// the store and the scope, exactly as ScratchDB.Insert stamps them. Only
	// the record's own fields cross into the `fields` JSONB column.
	fields := make(map[string]dbproto.Value, len(req.Row))
	for k, v := range req.Row {
		switch k {
		case "id", "owner", "org":
			continue
		}
		fields[k] = v
	}
	// Sealed-at-rest I6 §9 plus the Secret field layer (I7, §9.2.3): an
	// inserted row's fields write through the resolved Mode — the declared
	// Secret fields envelope FIRST (always, so ciphertext survives the
	// engine-level `plain` opt-out; the write rule — there is no plaintext
	// write of a Secret field in any mode), then the whole blob seals unless
	// the mode is the fields-only/plaintext posture. Under the blob seal the
	// payload crosses as a QUOTED JSON string so `$4::jsonb` accepts it; a
	// fields-only or plain-mode payload is a JSON object and rides bare.
	payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	if dp.seal.Blob {
		payload = quotedJSON(payload)
	}
	// The loop is serial (one request at a time), so two inserts cannot
	// race — the pool exists for connection resilience, not concurrency
	// (ruling 4.3); the transaction still keeps the MAX(id)+1 read and the
	// write atomic as a matter of course rather than as the only
	// correctness line.
	tx, err := pool.Begin(ctx)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer tx.Rollback(ctx)
	insertSQL := insertSQLFor(table)
	var newID int64
	if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(id), 0) + 1 FROM "+table).Scan(&newID); err != nil {
		resp.Error = err.Error()
		return resp
	}
	if _, err := tx.Exec(ctx, insertSQL, newID, req.Scope.Owner, req.Scope.Org, payload, nowMS); err != nil {
		// The duplicate-key refusal (record-surface arc I1, §4.5): on a keyed
		// table a UNIQUE violation IS the natural key's expression index
		// firing (the id is MAX+1 — it cannot collide) — so the driver's
		// dialect error is normalized into the dbproto text that names the
		// record, the byte-identical answer the parity harness compares. A
		// keyless table has no key index; any violation there is a store
		// anomaly and keeps the driver's raw text.
		if keys := dp.tables.keysOf(table); len(keys) > 0 && isUniqueViolation(err) {
			resp.Error = dbproto.ErrorDuplicateKey(table, keys[0], dbproto.ValueText(req.Row[keys[0]]))
			return resp
		}
		resp.Error = err.Error()
		return resp
	}
	if err := tx.Commit(ctx); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// Re-read the stamped row and return it. rowVisible is the belt: even
	// though the insert stamped the scope's own identity, a foreign bug cannot
	// hand back a row the scope must not see.
	inserted, found, _, err := queryOne(dp, ctx, pool, table, "id = $1", []any{newID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || inserted == nil || !rowVisible(req.Scope, inserted) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	resp.OK = true
	resp.Found = true
	resp.Row = inserted
	resp.SQL = insertSQL
	return resp
}

// insertForBulk is the collections form of insert_for (record-surface arc I3,
// design-record-surface §2.3), the layer-4 go.postgres half of
// `db.insert_for(p, [r1, r2, …])` — the pgx dialect of the sqlite twin's
// handler, byte-for-byte the same WIRE behavior (the parity harness compares
// every response after deleting only the `sql` diagnostic): the frame
// validations, the write gate with abort-on-denial, the one-open-batch guard,
// the per-call transaction held across frames (batches), the commit on Final,
// the all-or-nothing rollback with the record-naming refusal, and the
// rowVisible belt on the read-back. The dialect differences are exactly
// insertFor's: the pgx.Tx transaction (pool.Begin), the `quotedJSON` payload
// under the blob seal (a sealed row crosses as the ::jsonb cast of a bound
// JSON string), $n placeholders in the read-back's `id >= $1 AND id <= $2`
// range (queryManyOn against the tx — the tx's own snapshot is what the
// stamped rows read from), and the driver's text on stderr, never the wire
// (the SQLSTATE rendering would break the parity comparison).
func insertForBulk(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, batches *batchSet, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	// The frame validations are protocol, pre-SQL, byte-identically with the
	// sqlite twin (dbproto's shared texts).
	if req.Batch == "" {
		resp.Error = dbproto.ErrorBulkNoBatch()
		return resp
	}
	if len(req.Rows) == 0 {
		resp.Error = dbproto.ErrorBulkNoRows()
		return resp
	}
	// The write gate is insertFor's: liveness and the Write bit, else a
	// denial. A denial mid-call also ABORTS the call's transaction — the
	// parent stops sending frames on the first denial (callFrames), and the
	// child makes the same fact structural: nothing of the call survives.
	_, _, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		batches.abort(ctx, req.Batch)
		resp.OK = true
		resp.Denied = true
		return resp
	}
	ob, open := batches.batches[req.Batch]
	if !open {
		// The one-open-batch guard (ErrorBulkBusy): a second call's
		// transaction cannot begin while another is open. The trusted
		// parent's round-trip lock means frames never interleave; the guard
		// makes the same fact structural against a buggy parent — and the
		// pool's spare connections must never widen it into two concurrent
		// batch transactions (the pool is the CONNECTION layer, not a
		// concurrency license).
		if openID, busy := batches.busy(); busy {
			resp.Error = dbproto.ErrorBulkBusy(openID, req.Batch)
			return resp
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		ob = &openBatch{tx: tx}
		// The call's tx is registered BEFORE the first insert: a frame is
		// either entirely inside the call's transaction or answered before
		// any of it, never half-outside.
		batches.put(req.Batch, ob)
	}
	sqlText := insertSQLFor(table)
	keys := dp.tables.keysOf(table)
	// base records the id the frame's FIRST insert takes — the read-back
	// names exactly this frame's contiguous range (ids are MAX+1 sequential
	// inside the tx, so the frame's rows are base..base+len(Rows)-1). The
	// BIGSERIAL sequence stays untouched by this child's own writes, exactly
	// as insertFor keeps it.
	base := int64(0)
	for i, wire := range req.Rows {
		// Identity columns are pinned out of the request, exactly as
		// insertFor pins them: id/owner/org come from the store and the
		// verified scope; only the record's own fields cross into the
		// `fields` JSONB column.
		fields := make(map[string]dbproto.Value, len(wire))
		for k, v := range wire {
			switch k {
			case "id", "owner", "org":
				continue
			}
			fields[k] = v
		}
		// The at-rest write rule is insertFor's (I6/I7): Secret fields
		// envelope first, then the blob seals under the resolved mode —
		// and under the blob seal the payload crosses as a QUOTED JSON
		// string so `$4::jsonb` accepts it.
		payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
		if serr != nil {
			batches.abort(ctx, req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db-pg: batch %s record %d: %v\n", req.Batch, ob.rows+i, serr)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
		if dp.seal.Blob {
			payload = quotedJSON(payload)
		}
		var newID int64
		if err := ob.tx.QueryRow(ctx, "SELECT COALESCE(MAX(id), 0) + 1 FROM "+table).Scan(&newID); err != nil {
			batches.abort(ctx, req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db-pg: batch %s record %d: %v\n", req.Batch, ob.rows+i, err)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
		if i == 0 {
			base = newID
		}
		if _, err := ob.tx.Exec(ctx, sqlText, newID, req.Scope.Owner, req.Scope.Org, payload, nowMS); err != nil {
			// The all-or-nothing refusal: the whole call rolls back and the
			// failure names the record. The driver's dialect text (pgconn's
			// SQLSTATE rendering included — the duplicate-key normalization
			// is a single-row-path concern; here a dup key IS one failing
			// record among the call's) goes to stderr, never the wire.
			batches.abort(ctx, req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db-pg: batch %s record %d: %v\n", req.Batch, ob.rows+i, err)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
	}
	ob.rows += len(req.Rows)

	// The read-back: this frame's contiguous id range, INSIDE the call's tx
	// (the $n dialect of the twin's BETWEEN).
	stamped, _, err := queryManyOn(dp, ctx, ob.tx, table, "id >= $1 AND id <= $2", []any{base, base + int64(len(req.Rows)) - 1})
	if err != nil {
		batches.abort(ctx, req.Batch)
		resp.Error = err.Error()
		return resp
	}
	// rowVisible is the belt, per row, exactly as insertFor's read-back is —
	// a bug that widened the scope cannot hand back a row the scope must not
	// see, and a row the belt refuses (or a row that failed to come back)
	// ends the whole call.
	if len(stamped) != len(req.Rows) {
		batches.abort(ctx, req.Batch)
		resp.OK = true
		resp.Denied = true
		return resp
	}
	for i := range stamped {
		if !rowVisible(req.Scope, &stamped[i]) {
			batches.abort(ctx, req.Batch)
			resp.OK = true
			resp.Denied = true
			return resp
		}
	}
	resp.OK = true
	resp.Found = true
	resp.Rows = stamped
	resp.SQL = sqlText
	if req.Final {
		// The commit frame: the call's work becomes visible atomically and
		// the call is forgotten. A failed commit is the loud store error —
		// the abort's Rollback is a no-op on the already-ended tx, and the
		// entry leaves the map either way.
		if err := ob.tx.Commit(ctx); err != nil {
			batches.abort(ctx, req.Batch)
			resp.Error = err.Error()
			return resp
		}
		batches.drop(req.Batch)
	}
	return resp
}

func deleteFor(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	existing, found, _, err := queryOne(dp, ctx, pool, table, "id = $1", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || !rowVisible(req.Scope, existing) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	sqlText := deleteSQLText(table, where)
	sqlArgs := []any{req.RowID}
	sqlArgs = append(sqlArgs, args...)
	tag, err := pool.Exec(ctx, sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	affected := tag.RowsAffected()
	resp.OK = true
	resp.Denied = affected == 0
	resp.SQL = sqlText
	return resp
}

// upsertFor inserts OR REPLACES ALL FIELDS by the table's declared natural
// key (record-surface arc I2, design-record-surface §4.3), the layer-4
// go.postgres half of `db.upsert_for` — the sqlite twin's shape in the $n
// dialect. The design's load-bearing shape is NATIVE ATOMIC: ONE statement —
// the id assignment rides a scalar subquery inside the VALUES list, so there
// is no check-then-act window anywhere in the child either (no
// SELECT-then-INSERT two-step exists on this path):
//
//	INSERT INTO t (id, owner, org, fields, created_at)
//	VALUES ((SELECT COALESCE(MAX(id), 0) + 1 FROM t), $1, $2, $3::jsonb, $4)
//	ON CONFLICT ((fields->>'<key>'))
//	DO UPDATE SET fields = excluded.fields WHERE <scopeWhere, shifted>
//
// The conflict target is the UNIQUE expression index the declare created
// (keyExtraction — the index's own expression, byte for byte), so the race
// the researched parent-side SELECT+INSERT carries is structurally closed.
// REPLACE, never MERGE: `fields = excluded.fields` swaps the WHOLE fields
// blob, so a field the source dropped is dropped from the record (the record
// is what the source says now); the identity columns and created_at are the
// existing row's own, untouched. The DO UPDATE's WHERE is the scoped-keyed-
// verbs belt (§4.4): an out-of-scope conflicting row is LEFT UNTOUCHED (the
// predicate fails, the statement succeeds with zero updated rows) and the
// read-back — key predicate AND scope predicate, then the rowVisible belt —
// answers denied, exactly like an out-of-scope id. The $n numbering is
// statement-global: the DO UPDATE's WHERE fragment is shifted past the four
// VALUES binds with the shared shiftPlaceholders, so the argument slice order
// stays the truth. The keyless table is a loud protocol refusal
// (ErrorNoKeyField), never a silent plain insert; the checker refuses it
// first (the child re-derives the gate — the checker is not the child's trust
// boundary).
func upsertFor(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, scopeArgs, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	keys := dp.tables.keysOf(table)
	if len(keys) == 0 {
		resp.Error = dbproto.ErrorNoKeyField(table)
		return resp
	}
	// The key rides the record itself (the checker demands the key field on
	// every record); the child re-derives the shape gate from its registry.
	keyValues := make(map[string]dbproto.Value, len(keys))
	for _, k := range keys {
		if v, ok := req.Row[k]; ok {
			keyValues[k] = v
		}
	}
	if err := dbproto.ValidateRequestKey(table, keys, keyValues); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The read-back's key predicate is numbered from $1 — it is the FIRST
	// fragment of its own statement, so the base is 1.
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, keyValues, 1)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	// Identity columns are pinned out of the request, exactly as insertFor:
	// only the record's own fields cross into the `fields` JSONB column.
	fields := make(map[string]dbproto.Value, len(req.Row))
	for k, v := range req.Row {
		switch k {
		case "id", "owner", "org":
			continue
		}
		fields[k] = v
	}
	// The at-rest write rule is insertFor's (I6/I7): Secret fields envelope
	// FIRST, then the blob seals unless the mode is the fields-only posture —
	// which a keyed table is REQUIRED to be (ErrorKeyFieldSealedBlob at
	// declare), so the payload the conflict target extracts is plaintext
	// JSON. Under the blob seal the payload crosses as a QUOTED JSON string
	// so `$3::jsonb` accepts it — the bare `sealed:` framing is not JSON; a
	// fields-only or plain-mode payload is a JSON object and rides bare.
	payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	if dp.seal.Blob {
		payload = quotedJSON(payload)
	}
	// The VALUES binds are $1..$4; the DO UPDATE's WHERE fragment shifts
	// past them so the argument slice order stays the truth (the sqlite twin
	// needs no shift — its binds are anonymous `?`). The fragment is also
	// TABLE-QUALIFIED: inside the DO UPDATE's WHERE an unqualified `owner`
	// is AMBIGUOUS (Postgres resolves it against both the existing row and
	// the proposed `excluded` row — SQLSTATE 42702), so the scope predicate
	// must name the table. The fragment's shape is the closed scopeWhere set
	// (owner = $n | org = $n | ""), so the qualification is a prefix on the
	// one column reference; the sqlite twin needs no qualification (no
	// excluded namespace exists there).
	sqlText := "INSERT INTO " + table + " (id, owner, org, fields, created_at) VALUES ((SELECT COALESCE(MAX(id), 0) + 1 FROM " + table + "), $1, $2, $3::jsonb, $4)" +
		" ON CONFLICT (" + keyExtraction(keys[0]) + ") DO UPDATE SET fields = excluded.fields"
	sqlArgs := []any{req.Scope.Owner, req.Scope.Org, payload, nowMS}
	if where != "" {
		sqlText += " WHERE " + shiftPlaceholders(table+"."+where, len(sqlArgs))
		sqlArgs = append(sqlArgs, scopeArgs...)
	}
	if _, err := pool.Exec(ctx, sqlText, sqlArgs...); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The belt read-back: the key under the scope predicate. An in-scope key
	// reads the inserted-or-replaced row; a key that exists only on another
	// owner's row reads nothing — the same denial shape as an out-of-scope
	// id, and the scope stays no-existence-oracle. The scope fragment shifts
	// past the key binds (the key fragment is this statement's $1..$k).
	readWhere := keyWhere
	readArgs := append([]any{}, keyArgs...)
	if where != "" {
		readWhere += " AND " + shiftPlaceholders(where, len(readArgs))
		readArgs = append(readArgs, scopeArgs...)
	}
	updated, found, _, err := queryOne(dp, ctx, pool, table, readWhere, readArgs)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || updated == nil || !rowVisible(req.Scope, updated) {
		resp.OK = true
		resp.Denied = true
		resp.SQL = sqlText
		return resp
	}
	resp.OK = true
	resp.Found = true
	resp.Row = updated
	resp.SQL = sqlText
	return resp
}

// rowForKey reads the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, the keyed READ — the owner's
// flag ruling 1), the layer-4 go.postgres half of `db.row_for_key` — the
// sqlite twin's shape in the $n dialect. The key predicate rides beside the
// SAME scopeWhere predicate rows_for applies (the fragment shifted past the
// key binds), and an expired scope answers the honest miss without touching
// SQL. An absent key, an out-of-scope key, and a keyless table are the shapes
// below: absent and out-of-scope are the same answer (no existence oracle),
// keyless is a loud protocol refusal. The store re-applies the rowVisible
// belt on the way back, as for every read.
func rowForKey(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live {
		return fill(resp, nil, false, "", nil)
	}
	keys := dp.tables.keysOf(table)
	if len(keys) == 0 {
		resp.Error = dbproto.ErrorNoKeyField(table)
		return resp
	}
	if err := dbproto.ValidateRequestKey(table, keys, req.Key); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The key fragment is this statement's $1..$k; the scope fragment shifts
	// past it.
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, req.Key, 1)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	readWhere, readArgs := keyWhere, keyArgs
	if where != "" {
		readWhere += " AND " + shiftPlaceholders(where, len(readArgs))
		readArgs = append(readArgs, args...)
	}
	row, found, sqlText, err := queryOne(dp, ctx, pool, table, readWhere, readArgs)
	return fill(resp, row, found, sqlText, err)
}

// deleteForKey removes the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, §4.4), the layer-4
// go.postgres half of `db.delete_for_key` — the sqlite twin's shape in the
// $n dialect. ONE DELETE carrying the key predicate AND the scope predicate
// (the fragment shifted past the key binds) — no check-then-act: an absent
// key and an out-of-scope key both affect zero rows and answer the same
// denial shape as `delete_for` on an absent id. The keyless table is a loud
// protocol refusal.
func deleteForKey(dp dataPlane, ctx context.Context, pool *pgxpool.Pool, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	keys := dp.tables.keysOf(table)
	if len(keys) == 0 {
		resp.Error = dbproto.ErrorNoKeyField(table)
		return resp
	}
	if err := dbproto.ValidateRequestKey(table, keys, req.Key); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The key fragment is this statement's $1..$k; the scope fragment shifts
	// past it.
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, req.Key, 1)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	sqlText := "DELETE FROM " + table + " WHERE " + keyWhere
	sqlArgs := append([]any{}, keyArgs...)
	if where != "" {
		sqlText += " AND " + shiftPlaceholders(where, len(sqlArgs))
		sqlArgs = append(sqlArgs, args...)
	}
	tag, err := pool.Exec(ctx, sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	// pgx v5's CommandTag carries the affected count without an error.
	affected := tag.RowsAffected()
	resp.OK = true
	resp.Denied = affected == 0
	resp.SQL = sqlText
	return resp
}

// rowVisible is the foreign-side belt for an identity/visibility check, kept
// byte-for-byte identical with the sqlite twin: the SQL WHERE is the
// authority, and this re-check refuses to touch a row whose returned
// owner/org disagrees with the scope. The scoped family (3b) applies it on
// every read-back and inside aggregateFold; the aggregates' caller (the
// serial loop, 3c) rides the same proven belt.
func rowVisible(sc *dbproto.Scope, row *dbproto.Row) bool {
	if sc == nil || row == nil {
		return false
	}
	switch sc.Kind {
	case "admin":
		return true
	case "owner":
		return atomString(row.Fields["owner"]) == "."+sc.Owner
	case "org":
		return atomString(row.Fields["org"]) == "."+sc.Org
	}
	return false
}

func atomString(v dbproto.Value) string {
	if v.A != nil {
		return *v.A
	}
	return ""
}

// sameWire is the wire-value equality the identity-pinning update path uses:
// an update that names owner or org must match the stored row exactly, or
// it is a denial.
func sameWire(a, b dbproto.Value) bool {
	switch {
	case a.A != nil || b.A != nil:
		return a.A != nil && b.A != nil && *a.A == *b.A
	case a.S != nil || b.S != nil:
		return a.S != nil && b.S != nil && *a.S == *b.S
	case a.I != nil || b.I != nil:
		return a.I != nil && b.I != nil && *a.I == *b.I
	case a.B != nil || b.B != nil:
		return a.B != nil && b.B != nil && *a.B == *b.B
	}
	return true
}
