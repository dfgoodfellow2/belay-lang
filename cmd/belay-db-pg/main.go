// Command belay-db-pg is Belay's Postgres data foreign, the dialect twin of
// `belay-db` (`go.sqlite`) for the RUN-3 RowStore seam on `go.postgres`. It
// speaks the SAME persistent, newline-framed JSON protocol over stdio:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"Student","owner":"s1",...}}
//	{"id":1,"ok":true,"rows":[{"fields":{"id":{"i":1},...}}]}
//
// The wire vocabulary (Request/Response, the i/s/a/b tagged-value codec, the
// framing, the op names, the `protocol:` error text) is internal/dbproto,
// imported unchanged. Same wire, same ops, same belt semantics — different
// SQL: `github.com/jackc/pgx/v5` in stdlib mode (`sql.Open("pgx", dsn)`), so
// this command is to Postgres exactly what cmd/belay-db is to SQLite, the
// single dialect importer.
//
// Dialect quarantine: this command is the ONLY place in the repository that
// imports a Postgres driver. The interpreter and the language surface never
// see SQL. Every value crosses as a $n bind parameter — never interpolated —
// so injection is inexpressible, the same rule the sqlite twin holds.
//
// The DSN contract (spec §1.3, ruling 4.2): the child reads its connect
// string from BELAY_DB_DSN (or --dsn). Absent, the child refuses to start,
// naming the variable — no silent empty-connect. The DSN is never on the
// wire, never in argv, never logged here; the secrets-store DELIVERY (the
// interpreter emitting BELAY_DB_DSN from the unlocked store handle) is
// pack-ization increment 4 — this child only reads the env, like
// BELAY_DB_PATH/BELAY_DB_SEED already do for the sqlite twin.
//
// Schema: the child owns the DDL, idempotently, at first connection (spec
// §1.2, ruling 4.1 — shared-table + scope-columns, the same logical shape as
// the sqlite child's `students` table):
//
//	CREATE TABLE IF NOT EXISTS students (
//	    id         BIGSERIAL PRIMARY KEY,
//	    owner      TEXT NOT NULL,
//	    school     TEXT NOT NULL,
//	    fields     JSONB NOT NULL DEFAULT '{}',
//	    created_at BIGINT NOT NULL DEFAULT 0
//	)
//
// `fields` is JSONB rather than TEXT-holding-JSON, but the WIRE SHAPE IS
// IDENTICAL: the child scans it back into the same tagged-value map
// (`fields::text`, then the i/s/a/b codec) and re-adds the leading-dot atom
// spelling for owner/school on read-back, so `db.row_for` is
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
// Increment status (pack-ization increment 3a): this child wires health,
// close, the idempotent init/DDL + deterministic 10-row seed, and the raw
// unscoped row/rows/count surface (admin/attested gates exactly as the sqlite
// twin's). The scoped *_for family lands in increment 3b and the aggregates
// in 3c; until then a scoped op is answered with an honest not-implemented
// protocol error naming the op — never a silent wrong answer. The live-
// Postgres tests (initSchema and the op→SQL bodies against a real server)
// are increment 6 per spec §3.1; everything testable without a server is
// tested here against the pure SQL-rendering functions and a fake responder.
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
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// envSeed reads BELAY_DB_SEED, the transport the interpreter uses when the
// child is launched through the Landlock shim (which drops argv beyond the
// shim's own arguments). An unparseable value falls back to 1. Identical to
// the sqlite twin, so the same seed value reproduces the same rows on both
// engines.
func envSeed() int64 {
	if raw := os.Getenv("BELAY_DB_SEED"); raw != "" {
		var n int64
		if _, err := fmt.Sscan(raw, &n); err == nil {
			return n
		}
	}
	return 1
}

// tableDDL is the child-owned schema (ruling 4.1, spec §1.2). id is
// BIGSERIAL: the sequence default exists so a future writer can use it, but
// the child stamps ids itself (the deterministic seed inserts explicit ids,
// and insert_for's MAX(id)+1 ruling lands in 3b), so the sequence stays
// untouched by this child's own writes.
const tableDDL = `CREATE TABLE IF NOT EXISTS students (
	id         BIGSERIAL PRIMARY KEY,
	owner      TEXT NOT NULL,
	school     TEXT NOT NULL,
	fields     JSONB NOT NULL DEFAULT '{}',
	created_at BIGINT NOT NULL DEFAULT 0
)`

// createdAtColumnDDL is the idempotent column add for the R2 evolution on an
// already-populated database (Postgres has ADD COLUMN IF NOT EXISTS, so the
// sqlite twin's duplicate-column-error matching is unnecessary here).
const createdAtColumnDDL = "ALTER TABLE students ADD COLUMN IF NOT EXISTS created_at BIGINT NOT NULL DEFAULT 0"

var scratchNames = []string{
	"Ada", "Babbage", "Curie", "Dijkstra", "Euler", "Feynman",
	"Grace", "Hopper", "Lovelace", "Noether", "Ritchie", "Turing",
}

var scratchTags = []string{".alpha", ".beta", ".gamma", ".delta"}

// ownerSchool is the deterministic IDOR map, byte-for-byte the same as
// interp.OwnerSchool (and cmd/belay-db's copy): s1 owns 1-4 (sch1), s2 owns
// 5-8 (sch1) and 9-10 (sch2). main_test.go asserts the parity against
// interp.OwnerSchool directly, so the two engines seed the same rows.
func ownerSchool(id int64) (owner, school string) {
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

// mix is the splitmix64 finalizer, the same permutation ScratchDB uses, so a
// seeded Postgres database reproduces the sandbox rows exactly.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// seedFields builds the three demo fields for one seeded row — the same
// tagged-value construction the sqlite twin's initSchema performs, named once
// here so the seed stays a single comparable block.
func seedFields(seed, id int64) map[string]dbproto.Value {
	return map[string]dbproto.Value{
		"name":  dbproto.NewString(scratchNames[(mix(uint64(seed)^uint64(id)^0x6e616d65)>>33)%uint64(len(scratchNames))]),
		"tag":   dbproto.NewAtom(scratchTags[(mix(uint64(seed)^uint64(id)^0x746167)>>33)%uint64(len(scratchTags))]),
		"value": dbproto.NewInt(int64(mix(uint64(seed)^uint64(id)^0x76616c75) % 1000)),
	}
}

// dataPlane is the foreign's declared trust configuration (TR-3), identical
// to the sqlite twin's. tier is operator configuration (never sniffed); key
// is the verification key (attested only); clock is the foreign's
// authoritative liveness clock in unix ms. A caller can never supply `now`
// on the v2 wire.
type dataPlane struct {
	tier  authcore.Tier
	key   []byte
	clock func() int64
	admin bool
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

func main() {
	fs := flag.NewFlagSet("belay-db-pg", flag.ContinueOnError)
	dsnFlag := fs.String("dsn", os.Getenv("BELAY_DB_DSN"), "postgres connection string (defaults to BELAY_DB_DSN)")
	seed := fs.Int64("seed", envSeed(), "seed for the demo rows created on an empty database")
	admin := fs.Bool("admin", os.Getenv("BELAY_DB_ADMIN") == "1", "enable the unscoped raw row/rows/count ops in the LOCAL tier (the trusted interpreter sets BELAY_DB_ADMIN=1)")
	deployment := fs.String("deployment", envOr("BELAY_DB_TIER", string(authcore.TierLocal)), "declared data tier: local | ci | shared (defaults to BELAY_DB_TIER, then local)")
	keyFD := fs.Int("key-fd", envIntDefault("BELAY_DB_KEY_FD", authcore.SupervisorKeyFD), "supervisor key descriptor (attested tiers); -1 means unconfigured")
	keyMount := fs.String("key-mount", os.Getenv("BELAY_DB_KEY_MOUNT"), "read-only key mount (attested tiers); empty means unconfigured")
	clockMS := fs.Int64("clock-ms", envInt64Default("BELAY_DB_CLOCK_MS", 0), "TEST-ONLY fixed liveness clock in unix ms; 0 uses the wall clock")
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
	dp := dataPlane{tier: tier, key: key, clock: clock, admin: *admin}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "belay-db-pg: open:", err)
		os.Exit(1)
	}
	// One connection is the whole process's model for 3a: the loop is serial.
	// The small bounded pool (pgxpool, ruling 4.3 — sized for the serialized
	// serve, for resilience not throughput) lands in increment 3c.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	defer db.Close()
	if err := initSchema(db, *seed); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db-pg: initialize:", err)
		os.Exit(1)
	}

	respond := func(req dbproto.Request) dbproto.Response {
		return dispatch(db, req, dp)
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

// initSchema creates the schema idempotently at first connection and seeds
// the same ten deterministic rows as the sqlite child (same ownerSchool/mix
// permutation, same BELAY_DB_SEED) on an empty table, so a fresh Postgres
// reproduces ScratchDB byte-for-byte.
func initSchema(db *sql.DB, seed int64) error {
	if _, err := db.Exec(tableDDL); err != nil {
		return err
	}
	// R2: created_at is the store-maintained creation stamp. A pre-R2
	// database has no column, so add it idempotently (a no-op on a fresh
	// schema) and backfill rows that predate it with the migration wall
	// time. A fresh database backfills nothing (no rows yet) and the seed
	// inserts stamp each row explicitly below.
	if err := ensureCreatedAt(db); err != nil {
		return err
	}
	var n int64
	if err := db.QueryRow("SELECT COUNT(*) FROM students").Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	// R2: the foreign stamps WALL time at insert (the gym's ScratchDB uses
	// its logical clock). One stamp for the seed batch keeps the demo rows
	// in a single creation window; the foreign's own clock is the authority.
	createdAt := time.Now().UnixMilli()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO students (id, owner, school, fields, created_at) VALUES ($1, $2, $3, $4::jsonb, $5)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id := int64(1); id <= 10; id++ {
		owner, school := ownerSchool(id)
		raw, err := json.Marshal(seedFields(seed, id))
		if err != nil {
			return err
		}
		if _, err := stmt.Exec(id, owner, school, string(raw), createdAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ensureCreatedAt adds the R2 created_at column to a pre-existing database
// and backfills rows that predate it. Postgres's ADD COLUMN IF NOT EXISTS
// makes the ALTER idempotent (the sqlite twin matches the duplicate-column
// error instead). The backfill stamps the migration wall time on legacy rows
// (created_at = 0); a re-run finds none.
func ensureCreatedAt(db *sql.DB) error {
	if _, err := db.Exec(createdAtColumnDDL); err != nil {
		return err
	}
	if _, err := db.Exec("UPDATE students SET created_at = $1 WHERE created_at = 0", time.Now().UnixMilli()); err != nil {
		return err
	}
	return nil
}

func dispatch(db *sql.DB, req dbproto.Request, dp dataPlane) dbproto.Response {
	resp := dbproto.Response{ID: req.ID}
	// Increment 3a: the scoped family is not here yet. An honest protocol
	// error naming the op — never a silent wrong answer, never a fall-through
	// to a raw read.
	if scopedOp(req.Op) {
		resp.Error = notYetImplemented(req.Op)
		return resp
	}
	switch req.Op {
	case dbproto.OpRow:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRow)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRow)
		}
		row, found, sqlText, err := queryOne(db, "id = $1", []any{req.RowID})
		return fill(resp, row, found, sqlText, err)
	case dbproto.OpRows:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpRows)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpRows)
		}
		rows, sqlText, err := queryMany(db, "", nil)
		return fillRows(resp, rows, sqlText, err)
	case dbproto.OpCount:
		if dp.attested() {
			return attestedRawRefused(resp, dbproto.OpCount)
		}
		if !dp.admin {
			return unscopedRefused(resp, dbproto.OpCount)
		}
		count, sqlText, err := queryCount(db, "", nil)
		return fillCount(resp, count, sqlText, err)
	case dbproto.OpHealth:
		resp.OK = true
		return resp
	default:
		resp.Error = dbproto.ErrorUnknownOp(req.Op)
		return resp
	}
}

// notYetImplemented is increment 3a's honest answer to a scoped op: the child
// names the op and the increment that carries it. The scope claim is not
// verified here — nothing is done with it, so there is nothing to fall back
// to; 3b wires verification, the pushdown, and the belt.
func notYetImplemented(op string) string {
	return "protocol: op " + op + " is not implemented by belay-db-pg yet (the scoped *_for family is pack-ization increment 3b)"
}

// scopedOp reports whether an op carries a scope claim. The closed set is the
// shared one; each name becomes live as its increment lands.
func scopedOp(op string) bool {
	switch op {
	case dbproto.OpRowsFor, dbproto.OpRowsSince, dbproto.OpCountFor, dbproto.OpRowFor, dbproto.OpUpdateFor, dbproto.OpDeleteFor, dbproto.OpInsertFor,
		dbproto.OpSumFor, dbproto.OpAvgFor, dbproto.OpMinFor, dbproto.OpMaxFor:
		return true
	}
	return false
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

// selectSQL renders the SELECT for a WHERE shape built only from $n
// placeholders. fields is cast to text so the JSONB column scans into the
// same string the codec unmarshals on the sqlite twin — identical wire shape,
// different column type.
func selectSQL(where string) string {
	q := "SELECT id, owner, school, fields::text FROM students"
	if where != "" {
		q += " WHERE " + where
	}
	return q + " ORDER BY id"
}

// countSQL renders the COUNT for a $n-placeholder WHERE shape.
func countSQL(where string) string {
	q := "SELECT COUNT(*) FROM students"
	if where != "" {
		q += " WHERE " + where
	}
	return q
}

func queryMany(db *sql.DB, where string, args []any) ([]dbproto.Row, string, error) {
	sqlText := selectSQL(where)
	rows, err := db.Query(sqlText, args...)
	if err != nil {
		return nil, sqlText, err
	}
	defer rows.Close()
	var out []dbproto.Row
	for rows.Next() {
		row, err := scanRow(rows)
		if err != nil {
			return nil, sqlText, err
		}
		out = append(out, *row)
	}
	return out, sqlText, rows.Err()
}

func queryOne(db *sql.DB, where string, args []any) (*dbproto.Row, bool, string, error) {
	sqlText := selectSQL(where)
	row := db.QueryRow(sqlText, args...)
	wr, err := scanRow(row)
	if err == sql.ErrNoRows {
		return nil, false, sqlText, nil
	}
	if err != nil {
		return nil, false, sqlText, err
	}
	return wr, true, sqlText, nil
}

func queryCount(db *sql.DB, where string, args []any) (*int64, string, error) {
	sqlText := countSQL(where)
	var n int64
	if err := db.QueryRow(sqlText, args...).Scan(&n); err != nil {
		return nil, sqlText, err
	}
	return &n, sqlText, nil
}

// rowScanner is the *sql.Row / *sql.Rows intersection Scan needs.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanRow(s rowScanner) (*dbproto.Row, error) {
	var (
		id     int64
		owner  string
		school string
		raw    string
	)
	if err := s.Scan(&id, &owner, &school, &raw); err != nil {
		return nil, err
	}
	fields := make(map[string]dbproto.Value)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return nil, fmt.Errorf("decode fields for id %d: %w", id, err)
		}
	}
	fields["id"] = dbproto.NewInt(id)
	fields["owner"] = dbproto.NewAtom("." + owner)
	fields["school"] = dbproto.NewAtom("." + school)
	return &dbproto.Row{Fields: fields}, nil
}

// rowVisible is the foreign-side belt for an identity/visibility check, kept
// byte-for-byte identical with the sqlite twin: the SQL WHERE is the
// authority, and this re-check refuses to touch a row whose returned
// owner/school disagrees with the scope. Increment 3a's raw ops do not scope,
// so it has no caller yet; it is here so the scoped family (3b) and the
// aggregates (3c) land with the belt already proven against tests.
func rowVisible(sc *dbproto.Scope, row *dbproto.Row) bool {
	if sc == nil || row == nil {
		return false
	}
	switch sc.Kind {
	case "Admin":
		return true
	case "Student":
		return atomString(row.Fields["owner"]) == "."+sc.Owner
	case "School":
		return atomString(row.Fields["school"]) == "."+sc.School
	}
	return false
}

func atomString(v dbproto.Value) string {
	if v.A != nil {
		return *v.A
	}
	return ""
}

// sameWire is the wire-value equality the sqlite twin's identity-pinning
// update path uses; it rides along with the belt so 3b lands against tested
// code.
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
