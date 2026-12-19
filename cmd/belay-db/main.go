// Command belay-db is Belay's production data foreign, `go.sqlite`, for the
// RUN-3 RowStore seam. It speaks a persistent, newline-framed JSON protocol
// over stdio:
//
//	{"id":1,"op":"rows_for","scope":{"kind":"Student","owner":"s1",...}}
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
// inexpressible.
//
// Scope pushdown: a scoped verb carries the scope {kind,owner,school}. The
// generated WHERE clause binds `owner = ?` or `school = ?`; an out-of-scope id
// matches zero rows, exactly like a missing row. The interpreter re-applies the
// same filter in memory as a belt, so a pushdown bug cannot widen a scope.
//
// Schema: on an empty database file the command creates the demo `students`
// table (id, owner, school, fields) and seeds the same ten deterministic rows
// as interp.ScratchDB for the declared seed. `fields` is a JSON object of
// tagged values: {"i":int} / {"s":string} / {"a":atom} / {"b":bool}. The
// `owner` and `school` columns hold bare ids ("s1", "sch1"); the row codec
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
// (id, owner, school) and created_at are stamped by the foreign from the
// VERIFIED scope claim — never from the request — so an inserted row is always
// the scope's own.
//
// Trusted consumer: the interpreter is the trusted consumer of this foreign.
// The unscoped raw `row`/`rows`/`count` ops are available only with `--admin`
// (or BELAY_DB_ADMIN=1, which the interpreter sets when it maps the foreign);
// a second consumer without that opt-in is refused. That gate makes the
// unscoped surface explicit, not secret: the real confidentiality boundary is
// the SQLite file itself (see GRAMMAR RUN-3, "the file is the trust boundary").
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
	_ "modernc.org/sqlite"
)

// wireValue is one tagged language value. Exactly one pointer is non-nil, so a
// zero value (0, "", false) still encodes: the pointer, not the zero, carries
// presence.
type wireValue struct {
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
func (w *wireValue) UnmarshalJSON(data []byte) error {
	type plain wireValue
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
	*w = wireValue(p)
	return nil
}

func intWire(n int64) wireValue     { return wireValue{I: &n} }
func stringWire(s string) wireValue { return wireValue{S: &s} }
func atomWire(s string) wireValue   { return wireValue{A: &s} }

// wireScope is the scope filter a scoped verb carries. Owner and School are
// bare ids (the ScopeValue fields); ExpiresAt is the scope lifetime.
//
// Version selects the wire generation (TR-3). v1 (Version 0/1) is the plain
// local trusted-consumer claim and carries the caller-supplied `Now`; it is
// accepted ONLY in a declared local tier. v2 (Version 2) carries a scope/v1
// MAC and `ScopeID`, has NO `Now`, and is the only claim an attested tier
// accepts. The foreign verifies the MAC before building any predicate and
// stamps liveness with its own clock.
type wireScope struct {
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

// wireRow is one row on the wire: the same Fields map the interpreter's
// RowValue carries, including id/owner/school.
type wireRow struct {
	Fields map[string]wireValue `json:"fields"`
}

type request struct {
	ID    int64                `json:"id"`
	Op    string               `json:"op"`
	Scope *wireScope           `json:"scope,omitempty"`
	RowID int64                `json:"row_id,omitempty"`
	Row   map[string]wireValue `json:"row,omitempty"`
	Trace bool                 `json:"trace,omitempty"`
	// Field names the row column a scoped aggregate folds (IT-3). It is a
	// field NAME, never SQL: queryAggregate folds typed values in Go.
	Field string `json:"field,omitempty"`
	// Since is the lower time bound (epoch millis) for a scoped rows_since (R2),
	// bound against the created_at column, never interpolated.
	Since int64 `json:"since,omitempty"`
}

type response struct {
	ID     int64     `json:"id"`
	OK     bool      `json:"ok"`
	Error  string    `json:"error,omitempty"`
	Row    *wireRow  `json:"row,omitempty"`
	Rows   []wireRow `json:"rows,omitempty"`
	Count  *int64    `json:"count,omitempty"`
	Found  bool      `json:"found,omitempty"`
	Denied bool      `json:"denied,omitempty"`
	SQL    string    `json:"sql,omitempty"`
	// IT-3: a scoped aggregate's value. Empty marks a zero-row scope;
	// BadField names the first row whose named field was not an Int. Both are
	// value-shaped, so the response stays OK=true and the interpreter maps
	// them to LookupError.empty / a fail-closed runtime field stop.
	Value    *int64 `json:"value,omitempty"`
	Empty    bool   `json:"empty,omitempty"`
	BadField string `json:"bad_field,omitempty"`
}

// envSeed reads BELAY_DB_SEED, the transport the interpreter uses when the
// child is launched through the Landlock shim (which drops argv beyond the
// shim's own arguments). An unparseable value falls back to 1.
func envSeed() int64 {
	if raw := os.Getenv("BELAY_DB_SEED"); raw != "" {
		var n int64
		if _, err := fmt.Sscan(raw, &n); err == nil {
			return n
		}
	}
	return 1
}

const (
	tableDDL = `CREATE TABLE IF NOT EXISTS students (
		id     INTEGER PRIMARY KEY,
		owner  TEXT NOT NULL,
		school TEXT NOT NULL,
		fields TEXT NOT NULL DEFAULT '{}',
		created_at INTEGER NOT NULL DEFAULT 0
	)`
)

var scratchNames = []string{
	"Ada", "Babbage", "Curie", "Dijkstra", "Euler", "Feynman",
	"Grace", "Hopper", "Lovelace", "Noether", "Ritchie", "Turing",
}

var scratchTags = []string{".alpha", ".beta", ".gamma", ".delta"}

// ownerSchool is the deterministic IDOR map, byte-for-byte the same as
// interp.OwnerSchool: s1 owns 1-4 (sch1), s2 owns 5-8 (sch1) and 9-10 (sch2).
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
// seeded SQLite file reproduces the sandbox rows exactly.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// maxFrameBytes bounds one accepted request frame. It is deliberately far
// below the reader's internal buffers: an oversized frame is a recoverable
// protocol error (a response, then the child keeps serving), never a reason to
// exit and never an unbounded allocation.
const maxFrameBytes = 1 << 20

// readFrame reads one newline-terminated frame, discarding any frame longer
// than max. tooLong reports a discarded frame; the caller answers with a
// protocol error and continues. A final unterminated frame is returned like a
// terminated one, then the next call reports io.EOF.
func readFrame(r *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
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
			buf = trimFrameNewline(buf)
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
			buf = trimFrameNewline(buf)
			return buf, false, nil
		default:
			return nil, false, rerr
		}
	}
}

func trimFrameNewline(buf []byte) []byte {
	if len(buf) > 0 && buf[len(buf)-1] == '\n' {
		buf = buf[:len(buf)-1]
	}
	if len(buf) > 0 && buf[len(buf)-1] == '\r' {
		buf = buf[:len(buf)-1]
	}
	return buf
}

// dataPlane is the foreign's declared trust configuration (TR-3). tier is
// operator configuration (never sniffed); key is the verification key (attested
// only); clock is the foreign's authoritative liveness clock in unix ms. A
// caller can never supply `now` on the v2 wire.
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

func main() {
	fs := flag.NewFlagSet("belay-db", flag.ContinueOnError)
	dbPath := fs.String("db", os.Getenv("BELAY_DB_PATH"), "path to the SQLite database file (defaults to BELAY_DB_PATH)")
	seed := fs.Int64("seed", envSeed(), "seed for the demo rows created on an empty file")
	admin := fs.Bool("admin", os.Getenv("BELAY_DB_ADMIN") == "1", "enable the unscoped raw row/rows/count ops in the LOCAL tier (the trusted interpreter sets BELAY_DB_ADMIN=1)")
	deployment := fs.String("deployment", envOr("BELAY_DB_TIER", string(authcore.TierLocal)), "declared data tier: local | ci | shared (defaults to BELAY_DB_TIER, then local)")
	keyFD := fs.Int("key-fd", envIntDefault("BELAY_DB_KEY_FD", authcore.SupervisorKeyFD), "supervisor key descriptor (attested tiers); -1 means unconfigured")
	keyMount := fs.String("key-mount", os.Getenv("BELAY_DB_KEY_MOUNT"), "read-only key mount (attested tiers); empty means unconfigured")
	clockMS := fs.Int64("clock-ms", envInt64Default("BELAY_DB_CLOCK_MS", 0), "TEST-ONLY fixed liveness clock in unix ms; 0 uses the wall clock")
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
	dp := dataPlane{tier: tier, key: key, clock: clock, admin: *admin}

	db, err := sql.Open("sqlite", "file:"+*dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		fmt.Fprintln(os.Stderr, "belay-db: open:", err)
		os.Exit(1)
	}
	// A single connection is the whole process's model: the loop is serial.
	db.SetMaxOpenConns(1)
	defer db.Close()
	if err := initSchema(db, *seed); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db: initialize:", err)
		os.Exit(1)
	}

	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	for {
		line, tooLong, rerr := readFrame(in, maxFrameBytes)
		if rerr == io.EOF {
			return
		}
		if rerr != nil {
			fmt.Fprintln(os.Stderr, "belay-db: read stdin:", rerr)
			os.Exit(1)
		}
		if tooLong {
			emit(out, response{Error: fmt.Sprintf("protocol: frame exceeds %d bytes", maxFrameBytes)})
			continue
		}
		if strings.TrimSpace(string(line)) == "" {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			emit(out, response{Error: "protocol: invalid request: " + err.Error()})
			continue
		}
		if req.Op == "close" {
			emit(out, response{ID: req.ID, OK: true})
			return
		}
		resp := dispatch(db, req, dp)
		emit(out, resp)
	}
}

func emit(w *bufio.Writer, resp response) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(resp)
	_ = w.Flush()
}

func initSchema(db *sql.DB, seed int64) error {
	if _, err := db.Exec(tableDDL); err != nil {
		return err
	}
	// R2: created_at is the store-maintained creation stamp. A pre-R2 database
	// has no column, so add it (a no-op on a fresh schema) and backfill existing
	// rows with the migration wall time. A fresh database backfills nothing (no
	// rows yet) and the seed inserts stamp each row explicitly below.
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
	// R2: the sqlite tier stamps WALL time at insert (the gym's ScratchDB uses
	// its logical clock). One stamp for the seed batch keeps the demo rows in a
	// single creation window; the foreign's own clock is the authority here.
	createdAt := time.Now().UnixMilli()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO students (id, owner, school, fields, created_at) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id := int64(1); id <= 10; id++ {
		owner, school := ownerSchool(id)
		fields := map[string]wireValue{
			"name":  stringWire(scratchNames[(mix(uint64(seed)^uint64(id)^0x6e616d65)>>33)%uint64(len(scratchNames))]),
			"tag":   atomWire(scratchTags[(mix(uint64(seed)^uint64(id)^0x746167)>>33)%uint64(len(scratchTags))]),
			"value": intWire(int64(mix(uint64(seed)^uint64(id)^0x76616c75) % 1000)),
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		if _, err := stmt.Exec(id, owner, school, string(raw), createdAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ensureCreatedAt adds the R2 created_at column to a pre-existing database and
// backfills rows that predate it. A fresh database already has the column
// (tableDDL), so the ALTER is a duplicate-column no-op. The backfill stamps the
// migration wall time on legacy rows (created_at = 0); a re-run finds none.
func ensureCreatedAt(db *sql.DB) error {
	if _, err := db.Exec("ALTER TABLE students ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0"); err != nil {
		if !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}
	if _, err := db.Exec("UPDATE students SET created_at = ? WHERE created_at = 0", time.Now().UnixMilli()); err != nil {
		return err
	}
	return nil
}

func dispatch(db *sql.DB, req request, dp dataPlane) response {
	resp := response{ID: req.ID}
	// A scoped op's claim is verified ONCE, before any predicate. A bad MAC (or
	// a v1 claim outside local) is a refusal; the foreign never falls back to
	// unverified fields. The verified scope replaces the request's scope.
	if scopedOp(req.Op) {
		scope, verr := verifyScope(req.Scope, dp)
		if verr != nil {
			resp.Error = verr.Error()
			return resp
		}
		req.Scope = scope
	}
	nowMS := dp.clock()
	switch req.Op {
	case "row":
		if dp.attested() {
			return attestedRawRefused(resp, "row")
		}
		if !dp.admin {
			return unscopedRefused(resp, "row")
		}
		row, found, sqlText, err := queryOne(db, "id = ?", []any{req.RowID})
		return fill(resp, row, found, sqlText, err)
	case "rows":
		if dp.attested() {
			return attestedRawRefused(resp, "rows")
		}
		if !dp.admin {
			return unscopedRefused(resp, "rows")
		}
		rows, sqlText, err := queryMany(db, "", nil)
		return fillRows(resp, rows, sqlText, err)
	case "count":
		if dp.attested() {
			return attestedRawRefused(resp, "count")
		}
		if !dp.admin {
			return unscopedRefused(resp, "count")
		}
		count, sqlText, err := queryCount(db, "", nil)
		return fillCount(resp, count, sqlText, err)
	case "rows_for":
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		rows, sqlText, err := queryMany(db, where, args)
		return fillRows(resp, rows, sqlText, err)
	case "rows_since":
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
		rows, sqlText, err := queryMany(db, where, args)
		return fillRows(resp, rows, sqlText, err)
	case "count_for":
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			count := int64(0)
			return fillCount(resp, &count, "", nil)
		}
		count, sqlText, err := queryCount(db, where, args)
		return fillCount(resp, count, sqlText, err)
	case "sum_for", "avg_for", "min_for", "max_for":
		value, empty, bad, sqlText, err := queryAggregate(db, req.Scope, nowMS, req.Op, req.Field)
		return fillAggregate(resp, value, empty, bad, sqlText, err)
	case "row_for":
		where, args, live := scopeWhere(req.Scope, nowMS)
		if !live {
			return fill(resp, nil, false, "", nil)
		}
		where, args = combine("id = ?", req.RowID, where, args)
		row, found, sqlText, err := queryOne(db, where, args)
		return fill(resp, row, found, sqlText, err)
	case "update_for":
		return updateFor(db, resp, req, nowMS)
	case "insert_for":
		return insertFor(db, resp, req, nowMS)
	case "delete_for":
		return deleteFor(db, resp, req, nowMS)
	case "health":
		resp.OK = true
		return resp
	default:
		resp.Error = "protocol: unknown op " + req.Op
		return resp
	}
}

// scopedOp reports whether an op carries a scope claim that must be verified.
func scopedOp(op string) bool {
	switch op {
	case "rows_for", "rows_since", "count_for", "row_for", "update_for", "delete_for", "insert_for",
		"sum_for", "avg_for", "min_for", "max_for":
		return true
	}
	return false
}

// verifyScope enforces the wire generation and the downgrade rule. v2 is a
// MAC'd scope/v1 claim with no caller clock; v1 is the plain local claim and is
// refused outside a declared `local` tier. A bad MAC (or a v2 claim in a tier
// with no key) is a refusal, never a fallback.
func verifyScope(sc *wireScope, dp dataPlane) (*wireScope, error) {
	if sc == nil {
		return nil, fmt.Errorf("scope: scoped op requires a scope claim")
	}
	if sc.Version >= 2 {
		// `now` is structurally absent from the attested path: a v2 claim that
		// carries one is refused rather than silently ignored.
		if sc.Now != 0 {
			return nil, fmt.Errorf("scope: v2 claim must not carry a caller `now`; the foreign clock is authoritative")
		}
		if len(dp.key) == 0 {
			return nil, fmt.Errorf("scope: E_KEY: no signing key loaded, so a v2 claim cannot be verified")
		}
		claim := authcore.ScopeClaim{
			Kind:      sc.Kind,
			Owner:     sc.Owner,
			School:    sc.School,
			Write:     sc.Write,
			ExpiresAt: sc.ExpiresAt,
			ScopeID:   sc.ScopeID,
		}
		if err := authcore.VerifyScopeMAC(dp.key, claim, sc.MAC); err != nil {
			return nil, fmt.Errorf("scope: claim refused: %v", err)
		}
		return sc, nil
	}
	// v1: the plain trusted-consumer claim. Accepted only in a declared local
	// tier; any other tier refuses the downgrade rather than honouring it.
	if dp.attested() {
		return nil, fmt.Errorf("scope: E_SCOPE: v1/unkeyed claim refused in the declared %s tier; the attested wire is v2 (an unkeyed tier must declare deployment: local)", dp.tier)
	}
	return sc, nil
}

// unscopedRefused is the loud protocol error for a raw, unscoped op when the
// process was not started as the trusted consumer. Scoped `*_for` verbs remain
// available; this refusal makes the unscoped surface explicit and opt-in
// rather than a default capability any second consumer can call.
func unscopedRefused(resp response, op string) response {
	resp.Error = "protocol: op " + op + " is unscoped and requires --admin (trusted consumer only)"
	return resp
}

// attestedRawRefused is the attested tier's answer to a raw op: the surface is
// ABSENT there, not merely admin-gated. `--admin` is a local trusted-consumer
// switch, and a flag a second consumer can pass is not attestation (Q16).
func attestedRawRefused(resp response, op string) response {
	resp.Error = "protocol: op " + op + " is absent from the attested wire (raw ops are local --admin only; Q16)"
	return resp
}

func fill(resp response, row *wireRow, found bool, sqlText string, err error) response {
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

func fillRows(resp response, rows []wireRow, sqlText string, err error) response {
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.OK = true
	resp.Rows = rows
	resp.SQL = sqlText
	return resp
}

func fillCount(resp response, count *int64, sqlText string, err error) response {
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
func fillAggregate(resp response, value *int64, empty bool, badField, sqlText string, err error) response {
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
// sees nothing (expired, unknown kind, or a non-Admin/Student/School scope), and
// the caller answers without touching SQL: a missing row is not an oracle and a
// denial stays a denial.
//
// Liveness uses the FOREIGN's clock for a v2 claim (`nowMS`, taken once per
// request); a v1 local claim still carries its own `Now`, exactly as before.
func scopeWhere(sc *wireScope, nowMS int64) (where string, args []any, live bool) {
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
	case "Admin":
		return "", nil, true
	case "Student":
		return "owner = ?", []any{sc.Owner}, true
	case "School":
		return "school = ?", []any{sc.School}, true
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

func selectSQL(where string) string {
	q := "SELECT id, owner, school, fields FROM students"
	if where != "" {
		q += " WHERE " + where
	}
	return q + " ORDER BY id"
}

func queryMany(db *sql.DB, where string, args []any) ([]wireRow, string, error) {
	sqlText := selectSQL(where)
	rows, err := db.Query(sqlText, args...)
	if err != nil {
		return nil, sqlText, err
	}
	defer rows.Close()
	var out []wireRow
	for rows.Next() {
		row, err := scanRow(rows)
		if err != nil {
			return nil, sqlText, err
		}
		out = append(out, *row)
	}
	return out, sqlText, rows.Err()
}

func queryOne(db *sql.DB, where string, args []any) (*wireRow, bool, string, error) {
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
	sqlText := "SELECT COUNT(*) FROM students"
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
func queryAggregate(db *sql.DB, sc *wireScope, nowMS int64, op, field string) (*int64, bool, string, string, error) {
	where, args, live := scopeWhere(sc, nowMS)
	if !live {
		return nil, true, "", "", nil
	}
	rows, sqlText, err := queryMany(db, where, args)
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
		if !ok || fv.I == nil {
			return nil, false, "field ." + field + " is not Int on row " + rowIDText(row), sqlText, nil
		}
		n := *fv.I
		if count == 0 || (op == "min_for" && n < best) || (op == "max_for" && n > best) {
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
	case "sum_for":
		value = int64(total)
	case "avg_for":
		value = int64(total) / count
	case "min_for", "max_for":
		value = best
	default:
		return nil, false, "unknown aggregate " + op, sqlText, nil
	}
	return &value, false, "", sqlText, nil
}

// rowIDText renders a row's id for a field-stop message, or "?" when absent.
func rowIDText(row *wireRow) string {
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

func scanRow(s rowScanner) (*wireRow, error) {
	var (
		id     int64
		owner  string
		school string
		raw    string
	)
	if err := s.Scan(&id, &owner, &school, &raw); err != nil {
		return nil, err
	}
	fields := make(map[string]wireValue)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &fields); err != nil {
			return nil, fmt.Errorf("decode fields for id %d: %w", id, err)
		}
	}
	fields["id"] = intWire(id)
	fields["owner"] = atomWire("." + owner)
	fields["school"] = atomWire("." + school)
	return &wireRow{Fields: fields}, nil
}

func updateFor(db *sql.DB, resp response, req request, nowMS int64) response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned: an update that tries to change owner or
	// school is a denial, matching ScratchDB.Update's provider guard.
	existing, found, _, err := queryOne(db, "id = ?", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || !rowVisible(req.Scope, existing) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	for _, key := range []string{"owner", "school"} {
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
	stored := make(map[string]wireValue, len(existing.Fields)+len(req.Row))
	for k, v := range existing.Fields {
		switch k {
		case "id", "owner", "school":
			continue
		}
		stored[k] = v
	}
	for k, v := range req.Row {
		switch k {
		case "id", "owner", "school":
			continue
		}
		stored[k] = v
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	sqlText := "UPDATE students SET fields = ? WHERE id = ?"
	sqlArgs := []any{string(raw), req.RowID}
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
	updated, _, _, err := queryOne(db, "id = ?", []any{req.RowID})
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
// scope claim (Owner/School bare ids), never from the request, so an inserted
// row is always the scope's own. The id is `COALESCE(MAX(id),0)+1` and
// created_at is the foreign's own clock, both assigned inside one transaction
// so the id read and the write are atomic. The read-back re-applies the
// rowVisible belt before returning the row, so a bug that widened the scope
// cannot hand back a row the scope must not see.
func insertFor(db *sql.DB, resp response, req request, nowMS int64) response {
	_, _, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	// Identity columns are pinned out of the request: id/owner/school come from
	// the store and the scope, exactly as ScratchDB.Insert stamps them. Only the
	// record's own fields cross into the `fields` JSON column.
	fields := make(map[string]wireValue, len(req.Row))
	for k, v := range req.Row {
		switch k {
		case "id", "owner", "school":
			continue
		}
		fields[k] = v
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		resp.Error = err.Error()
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
	if err := tx.QueryRow("SELECT COALESCE(MAX(id), 0) + 1 FROM students").Scan(&newID); err != nil {
		resp.Error = err.Error()
		return resp
	}
	sqlText := "INSERT INTO students (id, owner, school, fields, created_at) VALUES (?, ?, ?, ?, ?)"
	if _, err := tx.Exec(sqlText, newID, req.Scope.Owner, req.Scope.School, string(raw), nowMS); err != nil {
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
	inserted, found, _, err := queryOne(db, "id = ?", []any{newID})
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

func deleteFor(db *sql.DB, resp response, req request, nowMS int64) response {
	where, args, live := scopeWhere(req.Scope, nowMS)
	if !live || req.Scope == nil || !req.Scope.Write {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	existing, found, _, err := queryOne(db, "id = ?", []any{req.RowID})
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	if !found || !rowVisible(req.Scope, existing) {
		resp.OK = true
		resp.Denied = true
		return resp
	}
	sqlText := "DELETE FROM students WHERE id = ?"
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

// rowVisible is the foreign-side belt for an identity/visibility check. The
// SQL WHERE is the authority; this re-check refuses to touch a row whose
// returned owner/school disagrees with the scope.
func rowVisible(sc *wireScope, row *wireRow) bool {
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

func atomString(v wireValue) string {
	if v.A != nil {
		return *v.A
	}
	return ""
}

func sameWire(a, b wireValue) bool {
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
