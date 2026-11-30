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
package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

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

func intWire(n int64) wireValue     { return wireValue{I: &n} }
func stringWire(s string) wireValue { return wireValue{S: &s} }
func atomWire(s string) wireValue   { return wireValue{A: &s} }

// wireScope is the scope filter a scoped verb carries. Owner and School are
// bare ids (the ScopeValue fields); ExpiresAt/Now are the gym's logical clock.
type wireScope struct {
	Kind      string `json:"kind"`
	Owner     string `json:"owner,omitempty"`
	School    string `json:"school,omitempty"`
	Write     bool   `json:"write,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Now       int64  `json:"now,omitempty"`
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
		fields TEXT NOT NULL DEFAULT '{}'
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

func main() {
	fs := flag.NewFlagSet("belay-db", flag.ContinueOnError)
	dbPath := fs.String("db", os.Getenv("BELAY_DB_PATH"), "path to the SQLite database file (defaults to BELAY_DB_PATH)")
	seed := fs.Int64("seed", envSeed(), "seed for the demo rows created on an empty file")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db:", err)
		os.Exit(2)
	}
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "belay-db: --db PATH is required")
		os.Exit(2)
	}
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

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 8<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	for in.Scan() {
		line := in.Bytes()
		if strings.TrimSpace(string(line)) == "" {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			emit(out, response{Error: "protocol: invalid request"})
			continue
		}
		if req.Op == "close" {
			emit(out, response{ID: req.ID, OK: true})
			return
		}
		resp := dispatch(db, req)
		emit(out, resp)
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "belay-db: read stdin:", err)
		os.Exit(1)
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
	var n int64
	if err := db.QueryRow("SELECT COUNT(*) FROM students").Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO students (id, owner, school, fields) VALUES (?, ?, ?, ?)")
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
		if _, err := stmt.Exec(id, owner, school, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func dispatch(db *sql.DB, req request) response {
	resp := response{ID: req.ID}
	switch req.Op {
	case "row":
		row, found, sqlText, err := queryOne(db, "id = ?", []any{req.RowID})
		return fill(resp, row, found, sqlText, err)
	case "rows":
		rows, sqlText, err := queryMany(db, "", nil)
		return fillRows(resp, rows, sqlText, err)
	case "count":
		count, sqlText, err := queryCount(db, "", nil)
		return fillCount(resp, count, sqlText, err)
	case "rows_for":
		where, args, live := scopeWhere(req.Scope)
		if !live {
			return fillRows(resp, nil, "", nil)
		}
		rows, sqlText, err := queryMany(db, where, args)
		return fillRows(resp, rows, sqlText, err)
	case "count_for":
		where, args, live := scopeWhere(req.Scope)
		if !live {
			count := int64(0)
			return fillCount(resp, &count, "", nil)
		}
		count, sqlText, err := queryCount(db, where, args)
		return fillCount(resp, count, sqlText, err)
	case "row_for":
		where, args, live := scopeWhere(req.Scope)
		if !live {
			return fill(resp, nil, false, "", nil)
		}
		where, args = combine("id = ?", req.RowID, where, args)
		row, found, sqlText, err := queryOne(db, where, args)
		return fill(resp, row, found, sqlText, err)
	case "update_for":
		return updateFor(db, resp, req)
	case "delete_for":
		return deleteFor(db, resp, req)
	case "health":
		resp.OK = true
		return resp
	default:
		resp.Error = "protocol: unknown op " + req.Op
		return resp
	}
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

// scopeWhere renders the scope's pushdown predicate. live=false means the scope
// sees nothing (expired, unknown kind, or a non-Admin/Student/School scope), and
// the caller answers without touching SQL: a missing row is not an oracle and a
// denial stays a denial.
func scopeWhere(sc *wireScope) (where string, args []any, live bool) {
	if sc == nil {
		return "", nil, false
	}
	if sc.ExpiresAt > 0 && sc.Now > sc.ExpiresAt {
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

func updateFor(db *sql.DB, resp response, req request) response {
	where, args, live := scopeWhere(req.Scope)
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
	stored := make(map[string]wireValue, len(req.Row))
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

func deleteFor(db *sql.DB, resp response, req request) response {
	where, args, live := scopeWhere(req.Scope)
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
