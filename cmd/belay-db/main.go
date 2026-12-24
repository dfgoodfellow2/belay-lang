// Command belay-db is Belay's production data foreign, `go.sqlite`, for the
// RUN-3 RowStore seam. It speaks a persistent, newline-framed JSON protocol
// over stdio:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"owner","owner":"s1",...}}
//	{"id":1,"ok":true,"rows":[{"fields":{"id":{"i":1},...}}]}
//
// Unlike the one-shot auth-core foreign, belay-db is spawned ONCE per run (or
// serve) and keeps the SQLite connection open until stdin closes or a `close`
// op arrives. The interpreter owns the process lifetime.
//
// Dialect quarantine: this command is the ONLY place in the repository that
// imports modernc.org/sqlite. The interpreter and the language surface never
// see SQL. A program speaks the dialect-neutral db verbs; this foreign turns
// them into parameterized SQLite statements. SQL text is never built from
// program data: every value crosses as a bind parameter, so injection is
// inexpressible. The ONE interpolation is the table name in `FROM <table>` —
// an identifier cannot be a bind parameter — and it is gated twice: the
// selector crosses the wire MAC-bound (the verified claim is built with
// exactly the request's Table, so a scope token minted for one table cannot
// be verified or replayed against another) and the child refuses any name
// outside its declared allowlist before any interpolation (dbproto's
// identifier pattern, §11.5).
//
// Tables: the child serves EXACTLY the tables its declare ops name
// (storage-generalization I3): the registry starts EMPTY — there is no
// built-in demo table and no empty-selector default; a CRUD op on an
// undeclared name refuses. A declared table is created EMPTY (storage-
// generalization I5, ruling 5): the child-side demo seed is GONE — the only
// seeding is the app's own inserts (the scaffold's `--seed` route is app
// source through the real identity/write path), so a fresh store answers
// zero rows and the first numbers the run prints came through the belt.
// Declare is ONCE: the metadata (table name, field names/types, secrecy/
// queryable flags) arrives inside the MAC'd op stream after the health
// handshake, the child validates every name and type itself, and a
// re-declaration is refused rather than merged or re-derived.
//
// Scope pushdown: a scoped verb carries the scope {kind,owner,org}. The
// generated WHERE clause binds `owner = ?` or `org = ?`; an out-of-scope id
// matches zero rows, exactly like a missing row. The interpreter re-applies the
// same filter in memory as a belt, so a pushdown bug cannot widen a scope.
//
// Schema: the command creates no table at startup (the registry is empty).
// A declare creates the declared table (id, owner, org, fields) EMPTY —
// no rows are ever inserted behind the app's back (storage-generalization
// I5, ruling 5). `fields` is a JSON
// object of tagged values: {"i":int} / {"s":string} / {"a":atom} / {"b":bool}.
// The `owner` and `org` columns hold bare ids ("s1", "sch1"); the row codec
// adds the language's leading-dot atom spelling when it reads them back.
//
// Frame discipline: one accepted request frame is at most 1 MiB. A longer
// frame is discarded and answered with a protocol error, and the child keeps
// serving (it never exits on an oversized or malformed frame). The codec
// enforces the tagged-value contract at unmarshal: exactly one of i/s/a/b, so a
// multi-pointer value cannot be decoded lossily and a zero-pointer value is a
// loud protocol error.
//
// Write semantics: `update_for` MERGES the fields a request names into the
// stored row. A partial update preserves every field it did not mention; it is
// never a whole-row replace. `insert_for` adds a NEW row whose identity columns
// (id, owner, org) and created_at are stamped by the foreign from the
// VERIFIED scope claim — never from the request — so an inserted row is always
// the scope's own.
//
// Trusted consumer: the interpreter is the trusted consumer of this foreign.
// The unscoped raw `row`/`rows`/`count` ops are available only with `--admin`
// (or BELAY_DB_ADMIN=1, which the interpreter sets when it maps the foreign);
// a second consumer without that opt-in is refused. That gate makes the
// unscoped surface explicit, not secret: the real confidentiality boundary is
// the SQLite file itself (see GRAMMAR RUN-3, "the file is the trust boundary").
// Shared protocol (pack-ization increment 2): the wire types, the op names,
// the framing, and the `protocol:` error vocabulary live in
// internal/dbproto and are imported by both this child and the interpreter's
// client (interp). This command keeps the sqlite dialect itself: the dispatch,
// the scope verification and pushdown, and the declared-table DDL.
package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/internal/dbseal"
	_ "modernc.org/sqlite"
)

const (
	// demoTable is the pre-I3 built-in table name. It is kept ONLY as the
	// test suite's declared-table anchor: the startup demo table is GONE
	// (storage-generalization I3, ruling 6's table thesis) — the registry
	// starts EMPTY, the empty selector refuses as undeclared, and a declared
	// table is created EMPTY (I5, ruling 5 — the app seeds itself) by its
	// declare op. No op resolves a table the registry never declared.
	demoTable = "students"
)

// createTableSQL is the deterministic, documented DDL a child derives for a
// table (§11.4): the tenancy columns (id/owner/org/created_at) are real
// columns; the declared fields live in the fields blob exactly as an
// inserted row does. The derivation is the same for every declared table —
// `table` has already passed the identifier allowlist by the time this
// string is built, which is what makes the interpolation safe (§11.5).
func createTableSQL(table string) string {
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		id     INTEGER PRIMARY KEY,
		owner  TEXT NOT NULL,
		org TEXT NOT NULL,
		fields TEXT NOT NULL DEFAULT '{}',
		created_at INTEGER NOT NULL DEFAULT 0
	)`, table)
}

// uniqueKeyIndexSQL derives the natural key's UNIQUE constraint (record-
// surface arc I1, design-record-surface §4.2): the key field lives INSIDE the
// fields blob (the model is tenancy columns + JSONB fields; no per-field
// columns), so the uniqueness is an EXPRESSION INDEX over the key extraction
// — `json_extract(fields, '$.<key>')` — never a column constraint. The
// metadata carries `KeyFields` composite-ready (single = length 1 today; a
// later composite key is a validation relaxation, not a plumbing change), so
// the derivation walks the slice and joins the extractions: one index, one
// constraint, however many key fields. `table` and every key name have
// passed the identifier allowlist by the time this string is built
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
		exprs = append(exprs, keyExtraction(key))
	}
	name := `"ukey:` + table + "." + strings.Join(keyFields, ".") + `"`
	return "CREATE UNIQUE INDEX IF NOT EXISTS " + name + " ON " + table + " (" + strings.Join(exprs, ", ") + ")"
}

// keyExtraction is the sqlite key-extraction expression ONE declared key
// field compiles to: `json_extract(fields, '$.<key>')`. It is the exact
// expression the UNIQUE index was created over (uniqueKeyIndexSQL uses it),
// so the upsert's ON CONFLICT target — which SQLite infers against the
// indexes — names the very constraint the declare built, and every keyed
// predicate reads the same extraction the index reads.
func keyExtraction(key string) string {
	return "json_extract(fields, '$." + key + "')"
}

// keyWhereAndArgs renders the keyed verbs' key predicate over the table's
// declared key fields, joined in declaration order (composite-ready: single =
// one term today). The bind is the key value's TAGGED wire encoding — the
// encoding the fields blob stores per field (dbseal.StoreRow marshals every
// field's tagged value), normalized on the sqlite side by `json(?)` so the
// comparison is the extraction's own minified JSON against the same form:
// text-to-text, no storage-class mismatch, no hand-built quoting. The
// predicate is semantically exact; the ON CONFLICT target is what must (and
// does) match the index expression byte for byte.
func keyWhereAndArgs(keyFields []string, key map[string]dbproto.Value) (string, []any, error) {
	terms := make([]string, 0, len(keyFields))
	args := make([]any, 0, len(keyFields))
	for _, k := range keyFields {
		text, err := dbproto.KeyWireText(key[k])
		if err != nil {
			return "", nil, err
		}
		terms = append(terms, keyExtraction(k)+" = json(?)")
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

// tableSet is the child's table registry: the declared-name allowlist the
// selector resolves against, plus the declare-ONCE gate. The registry starts
// EMPTY (storage-generalization I3): a declare registers one new name, a
// second declare for any registered name is refused, and every selector must
// name a registered table — an undeclared one (including the empty selector)
// is the child-side face of declare-first, a loud refusal, never a guessed
// table. Each name carries its declared Secret fields (the secrecy set the
// metadata rode in, I7 §9.2.3): the write path envelopes exactly those fields
// inside the row's fields payload. The loop is serial, so the mutex is a
// formality kept for the same reason the transport is.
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
// surface §2.3): the transaction the call's frames write through, plus the
// batch-relative count of rows already inserted — the count is what lets the
// all-or-nothing refusal name the failed record by its position in the
// CALLER'S list (index 0 = the first record of frame 1), independent of how
// the parent happened to chunk the call.
type openBatch struct {
	tx   *sql.Tx
	rows int
}

// batchSet is the child's per-call-ID transaction table: a bulk call's frames
// write through ONE transaction held open across frames, keyed by the call's
// Batch id — the first frame begins it, every frame inserts inside it, the
// Final frame commits it, and ANY failing frame rolls the whole call back and
// forgets it (abort). There is deliberately no mutex: the write loop is serial
// (one request frame at a time, one response at a time), so the loop IS the
// guard — the same posture tableSet's comment records; here even the
// formality is absent, because the map is only ever touched from dispatch
// under that loop.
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
// already ended (ErrTxDone) rolls back as a no-op; an unknown batch is a
// no-op, so a denial before any frame of the call arrived is safe.
func (b *batchSet) abort(batch string) {
	if ob, ok := b.batches[batch]; ok {
		_ = ob.tx.Rollback()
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

// dataPlane is the foreign's declared trust configuration (TR-3). tier is
// operator configuration (never sniffed); key is the verification key (attested
// only); clock is the foreign's authoritative liveness clock in unix ms. A
// caller can never supply `now` on the MAC'd wire. tables is the declared-table
// allowlist (the selector resolves against it; declare registers into it).
// There is no seed: the child creates declared tables EMPTY (storage-
// generalization I5, ruling 5) and the app's own inserts populate them.
// seal is the resolved at-rest mode (sealed-at-rest I6 §9; the I7 field-layer
// evolution): a zero Mode is the fully plaintext posture (legal only for a
// schema with no Secret field — the declare gate enforces that), Mode.Fields
// non-nil carries the dual-era keyring the field envelopes derive from, and
// Mode.Blob seals the whole fields blob per row (false under the declared
// `plain` — the fields-only mode still envelopes Secret fields). Startup
// resolved it fail-closed — a child with neither mode never reaches the loop.
type dataPlane struct {
	tier   authcore.Tier
	key    []byte
	clock  func() int64
	admin  bool
	tables *tableSet
	seal   dbseal.Mode
}

func (dp dataPlane) attested() bool { return dp.tier.Attested() }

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

func main() {
	fs := flag.NewFlagSet("belay-db", flag.ContinueOnError)
	dbPath := fs.String("db", os.Getenv("BELAY_DB_PATH"), "path to the SQLite database file (defaults to BELAY_DB_PATH)")
	admin := fs.Bool("admin", os.Getenv("BELAY_DB_ADMIN") == "1", "enable the unscoped raw row/rows/count ops in the LOCAL tier (the trusted interpreter sets BELAY_DB_ADMIN=1)")
	deployment := fs.String("deployment", envOr("BELAY_DB_TIER", string(authcore.TierLocal)), "declared data tier: local | ci | shared (defaults to BELAY_DB_TIER, then local)")
	keyFD := fs.Int("key-fd", envIntDefault("BELAY_DB_KEY_FD", authcore.SupervisorKeyFD), "supervisor key descriptor (attested tiers); -1 means unconfigured")
	keyMount := fs.String("key-mount", os.Getenv("BELAY_DB_KEY_MOUNT"), "read-only key mount (attested tiers); empty means unconfigured")
	clockMS := fs.Int64("clock-ms", envInt64Default("BELAY_DB_CLOCK_MS", 0), "TEST-ONLY fixed liveness clock in unix ms; 0 uses the wall clock")
	// Sealed-at-rest I6 (§9): the at-rest mode is resolved at startup,
	// fail-closed. The interpreter delivers the mode as spawn env (the same
	// channel contract as BELAY_DB_PATH); the flags exist so a hand-run child
	// can name the same surface. `--seal` accepts only the literal `plain`
	// (the declared opt-out, §9.2.2); the keys are the `db.key` /
	// `db.key.prev` secret values, `era=<n>:<64 hex>` or a bare 64-hex key.
	sealMode := fs.String("seal", os.Getenv(dbseal.EnvMode), "plaintext at-rest opt-out: the literal `plain` (defaults to "+dbseal.EnvMode+"; the interpreter delivers the declared `plain` word)")
	sealKey := fs.String("seal-key", os.Getenv(dbseal.EnvKey), "current-era seal key: `era=<n>:<64 hex>` or a bare 64-hex key (defaults to "+dbseal.EnvKey+")")
	sealKeyPrev := fs.String("seal-key-prev", os.Getenv(dbseal.EnvKeyPrev), "previous-era seal key of the dual-era read window, era exactly current−1 (defaults to "+dbseal.EnvKeyPrev+")")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db:", err)
		os.Exit(2)
	}
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "belay-db: --db PATH is required")
		os.Exit(2)
	}
	tier, terr := authcore.ParseTier(*deployment)
	if terr != nil {
		fmt.Fprintf(os.Stderr, "belay-db: %v\n", terr)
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
			fmt.Fprintf(os.Stderr, "belay-db: %v\n", lerr)
			os.Exit(2)
		}
		key = loaded.Key
		for _, w := range loaded.Warnings {
			fmt.Fprintln(os.Stderr, "belay-db: note: "+w)
		}
		if *admin {
			fmt.Fprintln(os.Stderr, "belay-db: note: --admin/BELAY_DB_ADMIN is ignored in the attested tier; raw row/rows/count are absent from the attested wire (Q16)")
		}
	} else if strings.TrimSpace(*keyMount) != "" {
		fmt.Fprintln(os.Stderr, "belay-db: note: a key mount is configured but the declared local tier uses v1 (unattested); the key is unused")
	}
	clock := func() int64 {
		if *clockMS > 0 {
			return *clockMS
		}
		return time.Now().UnixMilli()
	}
	// The at-rest mode resolves BEFORE the loop opens (sealed-at-rest I6,
	// §9): a child started with neither the declared `plain` opt-out nor a
	// seal key refuses loudly (exit 2, the fail-closed rule — a missing
	// delivery must never become a silent plaintext store), a contradictory
	// delivery (both) refuses, and a malformed key refuses with the grammar.
	// ResolveMode returns a nil keyring exactly for the declared plaintext
	// mode; a non-nil one seals every write and reads both eras.
	if raw := strings.TrimSpace(*sealMode); raw != "" && raw != dbseal.ModePlain {
		fmt.Fprintf(os.Stderr, "belay-db: bad --seal %q: the only plaintext opt-out is the literal %q (the declared `plain` word)\n", raw, dbseal.ModePlain)
		os.Exit(2)
	}
	seal, serr := dbseal.ResolveMode(strings.TrimSpace(*sealMode) == dbseal.ModePlain, *sealKey, *sealKeyPrev)
	if serr != nil {
		fmt.Fprintf(os.Stderr, "belay-db: %v\n", serr)
		os.Exit(2)
	}
	dp := dataPlane{tier: tier, key: key, clock: clock, admin: *admin, tables: newTableSet(), seal: seal}

	db, err := sql.Open("sqlite", "file:"+*dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		fmt.Fprintln(os.Stderr, "belay-db: open:", err)
		os.Exit(1)
	}
	// A single connection is the whole process's model: the loop is serial.
	db.SetMaxOpenConns(1)
	defer db.Close()

	// The bulk calls' per-call-ID transaction table (record-surface arc I3,
	// design-record-surface §2.3): one batchSet for the process's lifetime,
	// touched only from dispatch under the serial loop — no lock.
	batches := newBatchSet()

	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	for {
		line, tooLong, rerr := dbproto.ReadFrame(in, dbproto.MaxFrameBytes)
		if rerr == io.EOF {
			return
		}
		if rerr != nil {
			fmt.Fprintln(os.Stderr, "belay-db: read stdin:", rerr)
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
		resp := dispatch(db, batches, req, dp)
		emit(out, resp)
	}
}

func emit(w *bufio.Writer, resp dbproto.Response) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(resp)
	_ = w.Flush()
}

// initSchema creates one table idempotently — and NOTHING else. It runs ONCE
// per table, at declare time, and the declare op is the ONLY DDL path
// (storage-generalization I3: no startup demo table). The declared table
// starts EMPTY (storage-generalization I5, ruling 5): the child-side demo
// seed is GONE, so a fresh store answers zero rows and every number a run
// prints came through the belt — the scaffold's `--seed` route (app source
// through the real identity/write path) or the app's own inserts. `table` is
// allowlist-vetted by every caller; a declared table's DDL is the same
// deterministic derivation (createTableSQL), documented per §11.4.
func initSchema(db *sql.DB, table string, keyFields []string) error {
	if _, err := db.Exec(createTableSQL(table)); err != nil {
		return err
	}
	// The natural key's UNIQUE expression index (record-surface arc I1,
	// §4.2): a keyed table's uniqueness is derived from the declare
	// metadata, created at declare time alongside the table, idempotently
	// (IF NOT EXISTS) exactly as the table itself. A keyless table derives
	// nothing (a no-op), byte-identically with the pre-arc shape.
	if idx := uniqueKeyIndexSQL(table, keyFields); idx != "" {
		if _, err := db.Exec(idx); err != nil {
			return err
		}
	}
	// R2: created_at is the store-maintained creation stamp. A pre-R2 database
	// has no column, so add it (a no-op on a fresh schema) and backfill existing
	// rows with the migration wall time. A fresh database backfills nothing (no
	// rows yet); inserts stamp their rows through insertFor.
	return ensureCreatedAt(db, table)
}

// ensureCreatedAt adds the R2 created_at column to a pre-existing table and
// backfills rows that predate it. A fresh table already has the column
// (createTableSQL), so the ALTER is a duplicate-column no-op. The backfill
// stamps the migration wall time on legacy rows (created_at = 0); a re-run
// finds none.
func ensureCreatedAt(db *sql.DB, table string) error {
	if _, err := db.Exec("ALTER TABLE " + table + " ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0"); err != nil {
		if !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}
	if _, err := db.Exec("UPDATE "+table+" SET created_at = ? WHERE created_at = 0", time.Now().UnixMilli()); err != nil {
		return err
	}
	return nil
}

// resolveTable resolves the request's table selector to the SQL table the op
// touches. There is no built-in table and no empty-selector default
// (storage-generalization I3): the selector must be a legal identifier AND a
// declared name — an undeclared one, including the empty selector, is the
// child-side face of declare-first, a loud refusal, never a guessed table.
// The resolved name is the only string ever interpolated into SQL; the
// identifier gate is what makes the interpolation safe (§11.5).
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
// table error.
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

// declareTable is the OpDeclare handler (§11.4, RESOLVED): the schema
// metadata arrives inside the MAC'd op stream, the child validates every
// name and type itself (the checker is not the child's trust boundary), and
// the DDL is derived deterministically from the metadata. Declare-ONCE: the
// registry takes the name exactly once, so a re-declaration — of the same
// shape or a different one — is refused. The declared table is created EMPTY
// (storage-generalization I5, ruling 5 — the app seeds itself through its
// own inserts). This is the ONLY DDL path in the child
// (storage-generalization I3): nothing is created at startup.
func declareTable(db *sql.DB, resp dbproto.Response, req dbproto.Request, dp dataPlane) dbproto.Response {
	meta := req.Schema
	if meta == nil {
		resp.Error = dbproto.ErrorNoSchema()
		return resp
	}
	if err := validateSchemaMeta(meta); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The fields-key rule (I7, §9.2.3): a schema carrying a Secret<String>
	// field into a KEYLESS plaintext posture is refused before the registry
	// take — the keyless child could never envelope the field, so the first
	// write would be a plaintext store of a value the type promises to seal.
	// The refusal leaves the name unregistered (declare-once does not consume
	// it); `plain` WITH a key is the legal fields-only mode and passes.
	secrets := dbseal.SecretFieldNames(meta)
	if len(secrets) > 0 && dp.seal.Fields == nil {
		resp.Error = dbproto.ErrorSecretFieldNoKey(meta.Table, secrets[0])
		return resp
	}
	// The natural-key seal rule (record-surface arc I1): the key's UNIQUE
	// expression index extracts from the PLAINTEXT blob, so a keyed table
	// under the sealed default (the whole blob is ciphertext per row) is
	// refused before the registry take — every extraction would answer NULL
	// and the key would silently stop being a key. The fields-only mode
	// (`plain` plus the key) keeps the non-Secret fields plaintext, so the
	// index reads exactly what the record carries. Fail-closed, byte-
	// identically with the pg twin.
	if len(meta.KeyFields) > 0 && dp.seal.Blob {
		resp.Error = dbproto.ErrorKeyFieldSealedBlob(meta.Table, meta.KeyFields[0])
		return resp
	}
	if !dp.tables.declare(meta.Table, secrets, meta.KeyFields) {
		resp.Error = dbproto.ErrorRedeclaredTable(meta.Table)
		return resp
	}
	if err := initSchema(db, meta.Table, meta.KeyFields); err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.SQL = tableAndIndexDDL(meta.Table, meta.KeyFields)
	return resp
}

// validateSchemaMeta enforces the declare metadata's contract before the
// child does anything with it: the table name is a legal identifier, every
// field name is a legal non-reserved identifier, no name is declared twice,
// every field type is in the closed 4-tag wire vocabulary, the secrecy
// metadata is well-formed (I7 §9.2.3 — no orphan flags, a flagged field is
// exactly String), and the natural-key metadata is well-formed (record-
// surface arc I1 — legal identifiers, declared fields only, no entry twice).
// Every failure text comes from dbproto so both dialect children refuse
// byte-identically.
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

func dispatch(db *sql.DB, batches *batchSet, req dbproto.Request, dp dataPlane) dbproto.Response {
	resp := dbproto.Response{ID: req.ID}
	// The schema metadata belongs to the declare op alone: any other op that
	// carries one is refused rather than guessed at (the wire field exists so
	// the channel has one shape, not so non-declare ops can smuggle DDL).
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
	// selector as SENT, then the child resolves it). An unknown or illegal
	// selector is a loud refusal before any SQL: the table allowlist is the
	// child's own surface, and the interpolation is gated on it (§11.5).
	// Only SQL-touching ops resolve: health, close, and an unknown op are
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
	nowMS := dp.clock()
	switch req.Op {
	case dbproto.OpDeclare:
		return declareTable(db, resp, req, dp)
	case dbproto.OpRow:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRow)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRow)
		}
		row, found, sqlText, err := queryOne(dp, db, table, "id = ?", []any{req.RowID})
		return fill(resp, row, found, sqlText, err)
	case dbproto.OpRows:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRows)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRows)
		}
		rows, sqlText, err := queryMany(dp, db, table, "", nil)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpCount:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpCount)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpCount)
		}
		count, sqlText, err := queryCount(db, table, "", nil)
		return fillCount(resp, count, sqlText, err)
	case dbproto.OpRowsFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		rows, sqlText, err := queryMany(dp, db, table, where, args)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpRowsSince:
		// R2: the scoped range query. The SAME scopeWhere predicate as rows_for
		// is preserved; created_at >= ? is the only addition, bound (never
		// interpolated). An expired/unknown scope sees nothing, exactly as
		// rows_for.
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		if where == "" {
			where = "created_at >= ?"
		} else {
			where = where + " AND created_at >= ?"
		}
		args = append(args, req.Since)
		rows, sqlText, err := queryMany(dp, db, table, where, args)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpCountFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			count := int64(0)
			return fillCount(resp, &count, "", nil)
		}
		count, sqlText, err := queryCount(db, table, where, args)
		return fillCount(resp, count, sqlText, err)
	case dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		value, empty, bad, sqlText, err := queryAggregate(dp, db, table, req.Scope, nowMS, req.Op, req.Field)
		return fillAggregate(resp, value, empty, bad, sqlText, err)
	case dbproto.OpRowFor:
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fill(resp, nil, false, "", nil)
		}
		where, args = combine("id = ?", req.RowID, where, args)
		row, found, sqlText, err := queryOne(dp, db, table, where, args)
		return fill(resp, row, found, sqlText, err)
	case dbproto.OpUpdateFor:
		return updateFor(dp, db, table, resp, req, nowMS)
	case dbproto.OpInsertFor:
		if req.Rows != nil || req.Batch != "" {
			return insertForBulk(dp, db, batches, table, resp, req, nowMS)
		}
		return insertFor(dp, db, table, resp, req, nowMS)
	case dbproto.OpDeleteFor:
		return deleteFor(dp, db, table, resp, req, nowMS)
	case dbproto.OpUpsertFor:
		return upsertFor(dp, db, table, resp, req, nowMS)
	case dbproto.OpRowForKey:
		return rowForKey(dp, db, table, resp, req, nowMS)
	case dbproto.OpDeleteForKey:
		return deleteForKey(dp, db, table, resp, req, nowMS)
	case dbproto.OpHealth:
		resp.OK = true
		return resp
	default:
		resp.Error = dbproto.ErrorUnknownOp(req.Op)
		return resp
	}
}

// scopedOp reports whether an op carries a scope claim that must be verified.
func scopedOp(op string) bool {
	switch op {
	case dbproto.OpRowsFor, dbproto.OpRowsSince, dbproto.OpCountFor, dbproto.OpRowFor, dbproto.OpUpdateFor, dbproto.OpDeleteFor, dbproto.OpInsertFor,
		dbproto.OpUpsertFor, dbproto.OpRowForKey, dbproto.OpDeleteForKey,
		dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		return true
	}
	return false
}

// verifyScope enforces the wire generation and the downgrade rule. A MAC'd
// claim (the scope/v3 generation, wire Version 3) carries no caller clock; v1
// is the plain local claim and is refused outside a declared `local` tier.
// The claim is built with exactly the request's table selector (the MAC-bound
// Table field), so the selector is inside the MAC input and a cross-table
// replay fails verification before any predicate is built (§3.2 — risk
// register (b), made structural). A bad MAC (or a MAC'd claim in a tier with
// no key) is a refusal, never a fallback.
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
// process was not started as the trusted consumer. Scoped `*_for` verbs remain
// available; this refusal makes the unscoped surface explicit and opt-in
// rather than a default capability any second consumer can call.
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

// fillAggregate answers a scoped aggregate. Empty and BadField are value-shaped
// facts (OK=true): the interpreter maps them to LookupError.empty and a
// fail-closed runtime field stop. Only a SQL/transport error is a protocol
// failure.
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

// scopeWhere renders the scope's pushdown predicate. live=false means the scope
// sees nothing (expired, unknown kind, or a non-owner/org/admin scope), and
// the caller answers without touching SQL: a missing row is not an oracle and a
// denial stays a denial.
//
// Liveness uses the FOREIGN's clock for a MAC'd claim (`nowMS`, taken once per
// request); a v1 local claim still carries its own `Now`, exactly as before.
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
		return "owner = ?", []any{sc.Owner}, true
	case "org":
		return "org = ?", []any{sc.Org}, true
	}
	return "", nil, false
}

// combine joins one mandatory predicate with the scope predicate. idFirst keeps
// the id bind before the scope binds, matching the argument slice order.
func combine(idClause string, id int64, where string, args []any) (string, []any) {
	if where == "" {
		return idClause, []any{id}
	}
	out := idClause + " AND " + where
	return out, append([]any{id}, args...)
}

func selectSQL(table, where string) string {
	q := "SELECT id, owner, org, fields FROM " + table
	if where != "" {
		q += " WHERE " + where
	}
	return q + " ORDER BY id"
}

func queryMany(dp dataPlane, db *sql.DB, table, where string, args []any) ([]dbproto.Row, string, error) {
	return queryManyOn(dp, db, table, where, args)
}

// queryManyOn is queryMany against any queryer — the pool (*sql.DB) or an
// open transaction (*sql.Tx). The bulk call's read-back runs INSIDE the
// call's open transaction (record-surface arc I3): the store is single-
// connection, so a db.Query while the tx holds the connection would block on
// itself, and the tx's own snapshot is what the stamped rows read from.
func queryManyOn(dp dataPlane, q queryer, table, where string, args []any) ([]dbproto.Row, string, error) {
	sqlText := selectSQL(table, where)
	rows, err := q.Query(sqlText, args...)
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

func queryOne(dp dataPlane, db *sql.DB, table, where string, args []any) (*dbproto.Row, bool, string, error) {
	sqlText := selectSQL(table, where)
	row := db.QueryRow(sqlText, args...)
	wr, err := scanRow(row, table, dp.seal)
	if err == sql.ErrNoRows {
		return nil, false, sqlText, nil
	}
	if err != nil {
		return nil, false, sqlText, err
	}
	return wr, true, sqlText, nil
}

func queryCount(db *sql.DB, table, where string, args []any) (*int64, string, error) {
	sqlText := "SELECT COUNT(*) FROM " + table
	if where != "" {
		sqlText += " WHERE " + where
	}
	var n int64
	if err := db.QueryRow(sqlText, args...).Scan(&n); err != nil {
		return nil, sqlText, err
	}
	return &n, sqlText, nil
}

// queryAggregate folds an Int field over a scope's rows (IT-3). It pushes the
// SAME scopeWhere predicate rows_for uses, then re-applies the in-memory
// rowVisible belt to every returned row before folding — an aggregate must not
// see a row outside the scope. The FIELD is never interpolated into SQL: the
// row's `fields` column is JSON, so the typed values are folded in Go. That is
// both injection-proof and exact: SQL SUM/MIN would skip a NULL (missing or
// non-Int) field, silently turning a type error into a wrong number, so a bad
// field is reported as BadField and fails closed at the verb layer.
//
// The arithmetic matches interp.foldScopedRows byte for byte: sum wraps in
// uint64 (like List.sum), avg is truncating int64 division toward zero (Go's
// `/`, Q6), min/max are signed comparisons.
func queryAggregate(dp dataPlane, db *sql.DB, table string, sc *dbproto.Scope, nowMS int64, op, field string) (*int64, bool, string, string, error) {
	where, args, live := scopeWhere(sc, nowMS)
	if !live {
		return nil, true, "", "", nil
	}
	rows, sqlText, err := queryMany(dp, db, table, where, args)
	if err != nil {
		return nil, false, "", sqlText, err
	}
	field = strings.TrimPrefix(field, ".")
	if field == "" {
		return nil, false, "field name is empty", sqlText, nil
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
			return nil, false, "field ." + field + " is not Int on row " + rowIDText(row), sqlText, nil
		}
		n := *fv.I
		if count == 0 || (op == dbproto.OpMinFor && n < best) || (op == dbproto.OpMaxFor && n > best) {
			best = n
		}
		total += uint64(n)
		count++
	}
	if count == 0 {
		return nil, true, "", sqlText, nil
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
		return nil, false, "unknown aggregate " + op, sqlText, nil
	}
	return &value, false, "", sqlText, nil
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

// rowScanner is the *sql.Row / *sql.Rows intersection Scan needs.
type rowScanner interface {
	Scan(dest ...any) error
}

// queryer is the *sql.DB / *sql.Tx intersection the bulk read-back needs.
type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// scanRow decodes one scanned row into the wire Row shape. `table` and
// `seal` are the at-rest read rule (sealed-at-rest I6 §9; the I7 field-layer
// evolution, applied by the shared dbseal.Mode.OpenRow): a sealed blob
// unseals against the dual-era window, every field envelope inside the
// payload opens against the same window, and a legacy plaintext row reads
// as-is — the migration-on-write pattern (the row's next write seals and
// envelopes it). In a keyless posture a sealed row is the loud ErrPlainMode
// canary and an envelope is the loud ErrFieldNoKey canary — the sealed store
// is unreadable without the key, by design — never silent garbage.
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
	fields, err := seal.OpenRow(table, raw)
	if err != nil {
		return nil, fmt.Errorf("decode fields for id %d: %w", id, err)
	}
	fields["id"] = dbproto.NewInt(id)
	fields["owner"] = dbproto.NewAtom("." + owner)
	fields["org"] = dbproto.NewAtom("." + org)
	return &dbproto.Row{Fields: fields}, nil
}

func updateFor(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned: an update that tries to change owner or
	// org is a denial, matching ScratchDB.Update's provider guard.
	existing, found, _, err := queryOne(dp, db, table, "id = ?", []any{req.RowID})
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
	// silently drop a field it did not mention (the wire's old whole-row
	// replace clobbered `tag`/`value` from a second consumer). Identity
	// columns are owned by the row and were pinned above.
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
	// sealed row re-seals whole. StoreRow marshals the map itself, so the
	// stored bytes are exactly the canonical sorted-key JSON the wire carried.
	payload, serr := dp.seal.StoreRow(table, stored, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	sqlText := "UPDATE " + table + " SET fields = ? WHERE id = ?"
	sqlArgs := []any{payload, req.RowID}
	if where != "" {
		sqlText += " AND " + where
		sqlArgs = append(sqlArgs, args...)
	}
	res, err := db.Exec(sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	affected, err := res.RowsAffected()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if affected == 0 {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	updated, _, _, err := queryOne(dp, db, table, "id = ?", []any{req.RowID})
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

// insertFor adds a NEW row owned by the scope's identity, the layer-4 sqlite
// half of `db.insert_for`. It mirrors updateFor's write gate — liveness and the
// Write bit, else a denial — then stamps the identity columns from the VERIFIED
// scope claim (Owner/Org bare ids), never from the request, so an inserted
// row is always the scope's own. The id is `COALESCE(MAX(id),0)+1` and
// created_at is the foreign's own clock, both assigned inside one transaction
// so the id read and the write are atomic. The read-back re-applies the
// rowVisible belt before returning the row, so a bug that widened the scope
// cannot hand back a row the scope must not see.
// isUniqueViolation reports whether an insert error is a UNIQUE constraint
// firing (the sqlite dialect's marker text — the modernc driver renders
// `constraint failed: UNIQUE constraint failed: … (2067)`). The caller gates
// on the table being keyed, so this only ever normalizes the natural key's
// expression-index refusal (record-surface arc I1, §4.5).
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func insertFor(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	_, _, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned out of the request: id/owner/org come from
	// the store and the scope, exactly as ScratchDB.Insert stamps them. Only the
	// record's own fields cross into the `fields` JSON column.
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
	// the mode is the fields-only/plaintext posture. StoreRow marshals the
	// map itself, so the stored bytes are exactly the canonical sorted-key
	// JSON the wire carried.
	payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	// The store is single-connection and the loop serial, so two inserts cannot
	// race; the transaction still keeps the MAX(id)+1 read and the write
	// atomic as a matter of course rather than as the only correctness line.
	tx, err := db.Begin()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	defer tx.Rollback()
	var newID int64
	if err := tx.QueryRow("SELECT COALESCE(MAX(id), 0) + 1 FROM " + table).Scan(&newID); err != nil {
		resp.Error = err.Error()
		return resp
	}
	sqlText := "INSERT INTO " + table + " (id, owner, org, fields, created_at) VALUES (?, ?, ?, ?, ?)"
	if _, err := tx.Exec(sqlText, newID, req.Scope.Owner, req.Scope.Org, payload, nowMS); err != nil {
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
	if err := tx.Commit(); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// Re-read the stamped row and return it. rowVisible is the belt: even
	// though the insert stamped the scope's own identity, a foreign bug cannot
	// hand back a row the scope must not see.
	inserted, found, _, err := queryOne(dp, db, table, "id = ?", []any{newID})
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
	resp.SQL = sqlText
	return resp
}

// insertForBulk is the collections form of insert_for (record-surface arc I3,
// design-record-surface §2.3), the layer-4 sqlite half of
// `db.insert_for(p, [r1, r2, …])`. The trusted parent chunks the caller's list
// by MEASURED size against MaxFrameBytes and sends ONE call's frames
// back-to-back under its round-trip lock, each frame carrying Rows plus the
// call's Batch id (+ Final on the last). This child holds ONE transaction per
// call across frames — batches is the table, openBatch one call's tx plus the
// batch-relative count of rows already inserted — and commits on the Final
// frame; ANY failing frame rolls the WHOLE call back (ruling 2), so the caller
// never sees a partial batch, and the refusal NAMES the record: the
// batch-relative index (the record's position in the caller's list,
// independent of how the parent chunked it) plus dbproto.RecordText's
// deterministic rendering. The driver's dialect text never crosses the wire —
// the named-record refusal is shared vocabulary (the parity harness compares
// it byte-for-byte); the driver's text goes to stderr for the operator.
//
// The two protocol validations, the write gate, the one-open-batch guard, and
// the per-row write rule are insertFor's exact shapes: identity columns pinned
// out of the request, the id MAX(id)+1 inside the tx, the at-rest StoreRow
// rule, and the rowVisible belt on the read-back — this frame's contiguous id
// range, read INSIDE the call's tx (queryManyOn: the single-connection store
// would block a plain Query behind the held tx, and the tx's own snapshot is
// what the stamped rows read from).
func insertForBulk(dp dataPlane, db *sql.DB, batches *batchSet, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	// The frame validations are protocol, pre-SQL: a chunk without its call id
	// belongs to nothing, and an empty chunk is corruption (the parent's
	// measured chunking never emits one — the empty collection sends no
	// frames at all).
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
	// child makes the same fact structural: nothing of the call survives,
	// including a call whose first frame was denied before it ever began.
	_, _, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		batches.abort(req.Batch)
		resp.OK = true
		resp.Denied = true
		return resp
	}
	ob, open := batches.batches[req.Batch]
	if !open {
		// The one-open-batch guard (ErrorBulkBusy): a second call's
		// transaction cannot begin while another is open. The trusted
		// parent's round-trip lock means frames never interleave; the guard
		// makes the same fact structural against a buggy parent (the
		// single-connection store would deadlock on a second Begin — the
		// child refuses instead).
		if openID, busy := batches.busy(); busy {
			resp.Error = dbproto.ErrorBulkBusy(openID, req.Batch)
			return resp
		}
		tx, err := db.Begin()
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
	sqlText := "INSERT INTO " + table + " (id, owner, org, fields, created_at) VALUES (?, ?, ?, ?, ?)"
	keys := dp.tables.keysOf(table)
	// base records the id the frame's FIRST insert takes — the read-back
	// names exactly this frame's contiguous range (ids are MAX+1 sequential
	// inside the tx, so the frame's rows are base..base+len(Rows)-1).
	base := int64(0)
	for i, wire := range req.Rows {
		// Identity columns are pinned out of the request, exactly as
		// insertFor pins them: id/owner/org come from the store and the
		// verified scope; only the record's own fields cross into the
		// `fields` JSON column.
		fields := make(map[string]dbproto.Value, len(wire))
		for k, v := range wire {
			switch k {
			case "id", "owner", "org":
				continue
			}
			fields[k] = v
		}
		// The at-rest write rule is insertFor's (I6/I7): Secret fields
		// envelope first, then the blob seals under the resolved mode.
		payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
		if serr != nil {
			batches.abort(req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db: batch %s record %d: %v\n", req.Batch, ob.rows+i, serr)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
		var newID int64
		if err := ob.tx.QueryRow("SELECT COALESCE(MAX(id), 0) + 1 FROM " + table).Scan(&newID); err != nil {
			batches.abort(req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db: batch %s record %d: %v\n", req.Batch, ob.rows+i, err)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
		if i == 0 {
			base = newID
		}
		if _, err := ob.tx.Exec(sqlText, newID, req.Scope.Owner, req.Scope.Org, payload, nowMS); err != nil {
			// The all-or-nothing refusal: the whole call rolls back and the
			// failure names the record. The driver's dialect text (sqlite's
			// UNIQUE phrasing included — the duplicate-key normalization is
			// a single-row-path concern; here a dup key IS one failing
			// record among the call's) goes to stderr, never the wire.
			batches.abort(req.Batch)
			fmt.Fprintf(os.Stderr, "belay-db: batch %s record %d: %v\n", req.Batch, ob.rows+i, err)
			resp.Error = dbproto.ErrorBulkRecord(table, req.Batch, ob.rows+i, dbproto.RecordText(keys, wire))
			return resp
		}
	}
	ob.rows += len(req.Rows)

	// The read-back: this frame's contiguous id range, INSIDE the call's tx.
	stamped, _, err := queryManyOn(dp, ob.tx, table, "id BETWEEN ? AND ?", []any{base, base + int64(len(req.Rows)) - 1})
	if err != nil {
		batches.abort(req.Batch)
		resp.Error = err.Error()
		return resp
	}
	// rowVisible is the belt, per row, exactly as insertFor's read-back is —
	// a bug that widened the scope cannot hand back a row the scope must not
	// see, and a row the belt refuses (or a row that failed to come back)
	// ends the whole call.
	if len(stamped) != len(req.Rows) {
		batches.abort(req.Batch)
		resp.OK = true
		resp.Denied = true
		return resp
	}
	for i := range stamped {
		if !rowVisible(req.Scope, &stamped[i]) {
			batches.abort(req.Batch)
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
		if err := ob.tx.Commit(); err != nil {
			batches.abort(req.Batch)
			resp.Error = err.Error()
			return resp
		}
		batches.drop(req.Batch)
	}
	return resp
}

func deleteFor(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	existing, found, _, err := queryOne(dp, db, table, "id = ?", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || !rowVisible(req.Scope, existing) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	sqlText := "DELETE FROM " + table + " WHERE id = ?"
	sqlArgs := []any{req.RowID}
	if where != "" {
		sqlText += " AND " + where
		sqlArgs = append(sqlArgs, args...)
	}
	res, err := db.Exec(sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	affected, err := res.RowsAffected()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Denied = affected == 0
	resp.SQL = sqlText
	return resp
}

// upsertFor inserts OR REPLACES ALL FIELDS by the table's declared natural
// key (record-surface arc I2, design-record-surface §4.3), the layer-4 sqlite
// half of `db.upsert_for`. The design's load-bearing shape is NATIVE ATOMIC:
// ONE statement — the id assignment rides a scalar subquery inside the VALUES
// list, so there is no check-then-act window anywhere in the child either
// (no SELECT-then-INSERT two-step exists on this path):
//
//	INSERT INTO t (id, owner, org, fields, created_at)
//	VALUES ((SELECT COALESCE(MAX(id), 0) + 1 FROM t), ?, ?, ?, ?)
//	ON CONFLICT (json_extract(fields, '$.<key>'))
//	DO UPDATE SET fields = excluded.fields WHERE <scopeWhere>
//
// The conflict target is the UNIQUE expression index the declare created
// (keyExtraction — the index's own expression), so the race the researched
// parent-side SELECT+INSERT carries is structurally closed. REPLACE, never
// MERGE: `fields = excluded.fields` swaps the WHOLE fields blob, so a field
// the source dropped is dropped from the record (the record is what the
// source says now); the identity columns and created_at are the existing
// row's own, untouched. The DO UPDATE's WHERE is the scoped-keyed-verbs belt
// (§4.4): an out-of-scope conflicting row is LEFT UNTOUCHED (the predicate
// fails) and the read-back — key predicate AND scope predicate, then the
// rowVisible belt — answers denied, exactly like an out-of-scope id. The
// keyless table is a loud protocol refusal (ErrorNoKeyField), never a silent
// plain insert; the checker refuses it first (the child re-derives the gate —
// the checker is not the child's trust boundary).
func upsertFor(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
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
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, keyValues)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	// Identity columns are pinned out of the request, exactly as insertFor:
	// only the record's own fields cross into the `fields` JSON column.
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
	// which a keyed table is REQUIRED to be (ErrorKeyFieldSealedBlob), so the
	// payload the conflict target extracts is plaintext JSON.
	payload, serr := dp.seal.StoreRow(table, fields, dp.tables.secretsOf(table))
	if serr != nil {
		resp.Error = serr.Error()
		return resp
	}
	sqlText := "INSERT INTO " + table + " (id, owner, org, fields, created_at) VALUES ((SELECT COALESCE(MAX(id), 0) + 1 FROM " + table + "), ?, ?, ?, ?)" +
		" ON CONFLICT (" + keyExtraction(keys[0]) + ") DO UPDATE SET fields = excluded.fields"
	sqlArgs := []any{req.Scope.Owner, req.Scope.Org, payload, nowMS}
	if where != "" {
		sqlText += " WHERE " + where
		sqlArgs = append(sqlArgs, scopeArgs...)
	}
	if _, err := db.Exec(sqlText, sqlArgs...); err != nil {
		resp.Error = err.Error()
		return resp
	}
	// The belt read-back: the key under the scope predicate. An in-scope key
	// reads the inserted-or-replaced row; a key that exists only on another
	// owner's row reads nothing — the same denial shape as an out-of-scope
	// id, and the scope stays no-existence-oracle.
	readWhere := keyWhere
	readArgs := append([]any{}, keyArgs...)
	if where != "" {
		readWhere += " AND " + where
		readArgs = append(readArgs, scopeArgs...)
	}
	updated, found, _, err := queryOne(dp, db, table, readWhere, readArgs)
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
// flag ruling 1), the layer-4 sqlite half of `db.row_for_key`. The key
// predicate rides beside the SAME scopeWhere predicate rows_for applies, and
// an expired scope answers the honest miss without touching SQL. An absent
// key, an out-of-scope key, and a keyless table are the shapes below: absent
// and out-of-scope are the same answer (no existence oracle), keyless is a
// loud protocol refusal. The store re-applies the scopeVisible belt on the
// way back, as for every read.
func rowForKey(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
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
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, req.Key)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	readWhere, readArgs := keyWhere, keyArgs
	if where != "" {
		readWhere += " AND " + where
		readArgs = append(readArgs, args...)
	}
	row, found, sqlText, err := queryOne(dp, db, table, readWhere, readArgs)
	return fill(resp, row, found, sqlText, err)
}

// deleteForKey removes the in-scope row whose declared key field holds the
// request's key value (record-surface arc I2, §4.4), the layer-4 sqlite half
// of `db.delete_for_key`. ONE DELETE carrying the key predicate AND the scope
// predicate — no check-then-act: an absent key and an out-of-scope key both
// affect zero rows and answer the same denial shape as `delete_for` on an
// absent id. The keyless table is a loud protocol refusal.
func deleteForKey(dp dataPlane, db *sql.DB, table string, resp dbproto.Response, req dbproto.Request, nowMS int64) dbproto.Response {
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
	keyWhere, keyArgs, err := keyWhereAndArgs(keys, req.Key)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	sqlText := "DELETE FROM " + table + " WHERE " + keyWhere
	sqlArgs := append([]any{}, keyArgs...)
	if where != "" {
		sqlText += " AND " + where
		sqlArgs = append(sqlArgs, args...)
	}
	res, err := db.Exec(sqlText, sqlArgs...)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	affected, err := res.RowsAffected()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Denied = affected == 0
	resp.SQL = sqlText
	return resp
}

// rowVisible is the foreign-side belt for an identity/visibility check. The
// SQL WHERE is the authority; this re-check refuses to touch a row whose
// returned owner/org disagrees with the scope.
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
