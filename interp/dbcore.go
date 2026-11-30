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

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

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
type dbWireScope struct {
	Kind      string `json:"kind"`
	Owner     string `json:"owner,omitempty"`
	School    string `json:"school,omitempty"`
	Write     bool   `json:"write,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Now       int64  `json:"now,omitempty"`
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

// SetDBForeign installs the persistent data foreign when its declaration is
// mapped. An unmapped foreign leaves ScratchDB in place, so a run without
// --foreign is byte-identical to the sandbox tier. The database path is already
// resolved and confined by the driver; this method only spawns the child and
// checks its binary pin.
func (g *Gym) SetDBForeign(decl *syntax.ForeignDecl, dbPath string, seed int64) *belayerr.Err {
	if decl == nil || g.foreign == nil || !g.foreign.Has(decl.Name) {
		return nil
	}
	client, err := startDBClient(g.foreign, decl, dbPath, seed)
	if err != nil {
		return err
	}
	if old, ok := g.db.(interface{ Close() error }); ok {
		_ = old.Close()
	}
	g.db = &sqliteStore{client: client}
	g.dbName = decl.Name
	g.dbConfinement = client.confinement
	return nil
}

// DBBackend names the active data backend for the run banner.
func (g *Gym) DBBackend() string {
	if g.dbName != "" {
		return g.dbName + " (sqlite foreign, persistent)"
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

// sqliteStore implements RowStore over the persistent child.
type sqliteStore struct {
	client *dbClient

	mu      sync.Mutex
	pending string
}

func (s *sqliteStore) setErr(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	s.pending = err.Error()
	s.mu.Unlock()
}

// TakeBackendError returns and clears the parked failure.
func (s *sqliteStore) TakeBackendError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := s.pending
	s.pending = ""
	return msg
}

func (s *sqliteStore) call(req dbRequest) (dbResponse, bool) {
	resp, err := s.client.call(req)
	if err != nil {
		s.setErr(err)
		return dbResponse{}, false
	}
	return resp, true
}

func (s *sqliteStore) Close() error { return s.client.Close() }

func (s *sqliteStore) Row(id int64) (*RowValue, bool) {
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

func (s *sqliteStore) Rows() []*RowValue {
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

func (s *sqliteStore) Count() int64 {
	resp, ok := s.call(dbRequest{Op: "count"})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

func (s *sqliteStore) RowsFor(sv ScopeValue, nowMillis int64) []*RowValue {
	if scopeExpiredAt(sv, nowMillis) {
		return []*RowValue{}
	}
	resp, ok := s.call(dbRequest{Op: "rows_for", Scope: scopeToWire(sv, nowMillis)})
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

func (s *sqliteStore) CountFor(sv ScopeValue, nowMillis int64) int64 {
	if scopeExpiredAt(sv, nowMillis) {
		return 0
	}
	resp, ok := s.call(dbRequest{Op: "count_for", Scope: scopeToWire(sv, nowMillis)})
	if !ok || resp.Count == nil {
		return 0
	}
	return *resp.Count
}

func (s *sqliteStore) RowFor(sv ScopeValue, nowMillis int64, id int64) (*RowValue, bool) {
	if scopeExpiredAt(sv, nowMillis) {
		return nil, false
	}
	resp, ok := s.call(dbRequest{
		Op:    "row_for",
		Scope: scopeToWire(sv, nowMillis),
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

func (s *sqliteStore) UpdateFor(sv ScopeValue, nowMillis int64, id int64, row *RowValue) (*RowValue, bool) {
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
	resp, ok := s.call(dbRequest{
		Op:    "update_for",
		Scope: scopeToWire(sv, nowMillis),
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

func (s *sqliteStore) DeleteFor(sv ScopeValue, nowMillis int64, id int64) bool {
	if !sv.Write || scopeExpiredAt(sv, nowMillis) {
		return false
	}
	if _, ok := s.RowFor(sv, nowMillis, id); !ok {
		return false
	}
	resp, ok := s.call(dbRequest{
		Op:    "delete_for",
		Scope: scopeToWire(sv, nowMillis),
		RowID: id,
	})
	return ok && !resp.Denied
}

func scopeToWire(sv ScopeValue, nowMillis int64) *dbWireScope {
	return &dbWireScope{
		Kind:      sv.Scope,
		Owner:     sv.User,
		School:    sv.School,
		Write:     sv.Write,
		ExpiresAt: sv.ExpiresAt,
		Now:       nowMillis,
	}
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
func startDBClient(h *Harness, decl *syntax.ForeignDecl, dbPath string, seed int64) (*dbClient, *belayerr.Err) {
	bin := h.Binaries[decl.Name]
	if bin == "" {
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
	// Minimal environment plus the two values the protocol needs. The child is
	// launched through the Landlock shim when available, and the shim's exec
	// drops argv beyond its own arguments, so the path and seed travel as
	// environment (never as a SQL fragment).
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + scratch,
		"TMPDIR=" + scratch,
		"LANG=C",
		"TZ=UTC",
		"BELAY_DB_PATH=" + dbPath,
		"BELAY_DB_SEED=" + strconv.FormatInt(seed, 10),
		// The interpreter IS the trusted consumer: it owns the language's db
		// verbs, including the unscoped `db.row/rows/count` that the checker
		// admits on DbRead. The foreign flag is carried through the Landlock
		// shim's environment (the shim drops argv), so a second consumer that
		// starts the binary without --admin/this variable cannot call the raw
		// unscoped ops. This is an explicit opt-in, not a security boundary;
		// the file remains the real confidentiality boundary (see GRAMMAR
		// RUN-3).
		"BELAY_DB_ADMIN=1",
	}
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
		os.RemoveAll(scratch)
		return nil, belayerr.ForeignFailure(1, 1, decl.Name, "spawn: "+err.Error(),
			"the data foreign is spawned once at run start")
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
