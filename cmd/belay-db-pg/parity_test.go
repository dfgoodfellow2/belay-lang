// parity_test.go is pack-ization increment 6: the differential parity harness
// that drives the SAME request sequence against BOTH data children — the
// bundled sqlite twin (`belay-db`) and this postgres child (`belay-db-pg`) —
// and asserts the wire responses match byte-for-byte on the RowStore contract
// (spec §3.3).
//
// THE CONTRACT. The two children are dialect twins, not cousins: for the same
// request sequence they must emit the same responses, field for field. The
// comparison is JSON-normalized over exactly one field:
//
//   - EXPECTED IDENTICAL (everything the interpreter consumes): id, ok, error,
//     row, rows, count, found, denied, value, empty, bad_field. This includes
//     every refusal text (the `scope:`/`protocol:` vocabulary is duplicated
//     per-child but must stay byte-identical — a drift is a divergence the
//     matrix catches).
//   - EXPECTED DIALECT-SPECIFIC (deleted before compare): `sql` — the
//     child-side WHERE text differs by dialect on purpose (`?` vs `$n`
//     placeholders, `fields` vs `fields::text`), is a diagnostic the
//     interpreter never receives, and is pinned per-dialect by each child's
//     own unit tests (TestScopedSQLShapes there, TestSQLShapesUsePlaceholders
//     here).
//   - OFF-WIRE (never compared, cannot diverge into the wire): `created_at` —
//     each foreign stamps its own wall clock at insert time (the child-side
//     demo seed is GONE — storage-generalization I5, ruling 5 — so only app
//     inserts stamp), so the
//     two stores legitimately hold different stamps. The stamps drive
//     `rows_since`, and the matrix coordinates through since=0 (everything
//     matches) and since=1<<62 (nothing matches) bounds, so both dialects
//     answer identically without needing equal stamps.
//
// THE MATRIX (one subtest per op family, the same request sequence to both):
// rows_for, row_for, rows_since, count_for, update_for (MERGE + identity
// pinning), insert_for (store-stamped identity, MAX(id)+1), delete_for, the
// aggregates (sum/avg/min/max_for with Empty and BadField), scope
// verification (the v2 MAC tier: valid claim, tampered, wrong-key, caller
// `now`, foreign-clock expiry, the v1 downgrade refusal, the attested raw-op
// absence), the admin path (raw row/rows/count with and without
// BELAY_DB_ADMIN), and the shared protocol vocabulary (unknown op, scopeless
// scoped op, keyless v2).
//
// THE LEGACY SHAPE (post-I3/I5, the honest reading): every request in the
// legacy subtests below (rows_for through protocol) carries the EMPTY table
// selector — the hidden demo table those request shapes were written against
// is GONE (declare = create-empty, ruling 5), and the empty selector is the
// loud bad-identifier refusal on both dialects (resolveTable refuses before
// any predicate; verification refusals still fire first for a bad claim).
// Those subtests therefore survive as REFUSAL-parity cells — each compared
// pair is the byte-identical empty-selector (or verification) refusal — and
// their per-request comments record the historical demo-table shape they
// were written against, not the answers the wire carries today. The
// LIVE-shape coverage on declared tables is the newer cells: table_selector,
// table_org_scope, and secret_field.
//
// The belt (rowVisible) is exercised on the declared-table write-path
// read-backs (table_org_scope's insert, secret_field's update) and inside
// secret_field's read paths; a belt refusal cannot be induced through the
// wire on a healthy pushdown (the SQL WHERE already filters), so the matrix
// pins the belt's OBSERVABLE contract — identical rows, counts, and denials —
// which is exactly what a belt divergence would break. The raw-admin gate
// itself is pinned per-child (each child's own tests); over the empty
// selector the raw ops refuse at table resolution before the gate is
// consulted, so the raw_admin_gate cell pins refusal parity, not the gate.
//
// THE ISOLATION APPROACH (documented per the increment): schema-per-subtest.
// The harness appends `search_path=<schema>` to the test DSN as a runtime
// parameter (pgx passes any non-libpq connection parameter to the server in
// the startup packet, so every connection the child opens — including the
// ruling-4.3 pool's warm spares — lands in that schema), creates the schema
// up front on the base DSN, and drops it CASCADE on cleanup. This is the
// minimal honest isolation: no throwaway database, no server-level state, no
// cross-test collision (each child's connections carry the schema in their
// connect options), and reruns are clean (any stale schema is dropped before
// CREATE). The cost is one privilege: the DSN's role needs CREATE on the
// database — ruling 4.4 leaves the instance (docker or homelab) to the owner.
//
// THE SKIP-CLEAN BEHAVIOR (spec §3.1): with no BELAY_TEST_POSTGRES_DSN the
// whole matrix skips with the ruling named, so `go test ./cmd/belay-db-pg/`
// and `go run ./cmd/belay test` (169) stay green on a machine without
// Postgres. The sqlite twin is always available (it is bundled), so the
// matrix never skips for ITS half.
//
// THE SPAWN PATTERN: both children are configured EXCLUSIVELY through their
// env contract — BELAY_DB_PATH/BELAY_DB_ADMIN for the sqlite
// twin, BELAY_DB_DSN/BELAY_DB_ADMIN for this child (ruling 4.2:
// the DSN is env-delivered, never argv, never the wire) — with empty argv,
// exactly how the interpreter drives them through the Landlock shim. (There
// is no BELAY_DB_SEED since I5: the child-side demo seed died, a declared
// table starts EMPTY, and the parity matrix runs over EMPTY declared tables —
// child-vs-child parity, so zero rows compare equal.) The
// attested-tier subtest passes the shared key on fd 3 the same way
// startTestDBKey does for the sqlite child.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/jackc/pgx/v5/pgxpool"
)

// parityDSNEnv is the live-Postgres gate (spec §3.1): the owner provides the
// instance (docker or homelab) and its DSN in this variable. The child
// receives the (schema-scoped) DSN through ITS contract, BELAY_DB_DSN — the
// test variable is the harness's, not the children's.
const parityDSNEnv = "BELAY_TEST_POSTGRES_DSN"

// parityDSN returns the owner-provided base DSN or skips the test clean,
// naming the ruling that put the instance in the owner's hands.
func parityDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(parityDSNEnv))
	if dsn == "" {
		t.Skipf("live Postgres required (%s) — ruling 4.4: the owner installs one", parityDSNEnv)
	}
	return dsn
}

// parityEnv builds a child environment: the parent's environment with every
// override applied LAST and any same-named parent value dropped first, so the
// children see exactly the declared configuration no matter what the parent
// process carried. The test DSN variable is scrubbed unconditionally: the
// children have no business seeing the harness's base DSN.
func parityEnv(overrides ...string) []string {
	drop := make(map[string]bool, len(overrides)+1)
	for _, kv := range overrides {
		name, _, _ := strings.Cut(kv, "=")
		drop[name] = true
	}
	drop[parityDSNEnv] = true
	out := make([]string, 0, len(overrides)+8)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !drop[name] {
			out = append(out, kv)
		}
	}
	return append(out, overrides...)
}

// dsnWithSearchPath appends a session search_path to a DSN in either libpq
// form. pgx treats any connection parameter outside its known set as a
// runtime parameter (pgconn's notRuntimeParams does not list search_path), so
// `search_path=<schema>` rides the startup packet: every connection the child
// opens — the pool's first, warm spares, and reconnects — lands in the
// schema, with no server-side state and no second database.
func dsnWithSearchPath(dsn, schema string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "search_path=" + schema
	}
	return dsn + " search_path=" + schema
}

// dsnPasswordRe matches the password component of either DSN form.
var (
	dsnURLPasswordRe = regexp.MustCompile(`//[^/@]+:[^@]+@`)
	dsnKWPasswordRe  = regexp.MustCompile(`password=[^ \t]+`)
)

// redactDSN masks a DSN's password before it may reach a test failure
// message: the harness never prints a secret, mirroring the child's
// no-DSN-on-the-wire rule (ruling 4.2).
func redactDSN(dsn string) string {
	out := dsnURLPasswordRe.ReplaceAllString(dsn, "//REDACTED@")
	return dsnKWPasswordRe.ReplaceAllString(out, "password=REDACTED")
}

// paritySchemaName derives one stable schema identifier from the test path
// (lowercased, foreign characters collapsed), capped so the pid suffix stays
// inside Postgres's 63-byte identifier limit. The pid suffix keeps reruns on
// other checkouts from colliding.
func paritySchemaName(t *testing.T, parts ...string) string {
	name := t.Name()
	for _, p := range parts {
		name += "_" + p
	}
	var b strings.Builder
	b.WriteString("belay_parity_")
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	return out + "_" + strconv.Itoa(os.Getpid())
}

// paritySchema prepares one fresh Postgres namespace for one subtest (the
// isolation approach documented in the file header) and returns the child
// DSN: base DSN + search_path runtime parameter. Any stale schema from a
// crashed earlier run is dropped before CREATE, so the child always sees an
// empty database: the child creates its declared tables EMPTY (storage-
// generalization I5, ruling 5 — no seed, so child-vs-child parity needs
// nothing more than an empty store).
func paritySchema(t *testing.T, baseDSN string, parts ...string) string {
	t.Helper()
	schema := paritySchemaName(t, parts...)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect for schema setup (is the base DSN reachable?): %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
		t.Fatalf("drop stale schema %s: %v", schema, err)
	}
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema %s: %v (the parity DSN's role needs CREATE privilege on the database — ruling 4.4: the owner provides the instance)", schema, err)
	}
	childDSN := dsnWithSearchPath(baseDSN, schema)
	cfg, err := pgxpool.ParseConfig(childDSN)
	if err != nil {
		t.Fatalf("parse child DSN %q: %v", redactDSN(childDSN), err)
	}
	if got := cfg.ConnConfig.RuntimeParams["search_path"]; got != schema {
		t.Fatalf("child DSN %q lost the search_path runtime param (got %q)", redactDSN(childDSN), got)
	}
	t.Cleanup(func() {
		dp, derr := pgxpool.New(context.Background(), baseDSN)
		if derr != nil {
			t.Logf("parity cleanup: connect for drop: %v", derr)
			return
		}
		defer dp.Close()
		if _, derr := dp.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); derr != nil {
			t.Logf("parity cleanup: drop schema %s: %v", schema, derr)
		}
	})
	return childDSN
}

// buildBelayDBSQLite builds the bundled sqlite twin for the matrix — the same
// build the cmd/belay-db tests drive. The pg binary comes from
// buildBelayDBPG (main_test.go), so both children are the real shipped
// commands, never test doubles.
func buildBelayDBSQLite(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(wd))
	out := filepath.Join(t.TempDir(), "belay-db")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db")
	cmd.Dir = root
	if build, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v (%s)", err, build)
	}
	return out
}

// parityChild is one spawned data child (either dialect): its stdin encoder,
// stdout decoder, and captured stderr.
type parityChild struct {
	name    string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	enc     *json.Encoder
	dec     *json.Decoder
	stderr  *bytes.Buffer
	stopped bool
}

// startChild spawns one child binary with the given environment (argv is
// always empty — the Landlock pattern both children are driven by in
// production) and, for the attested-tier subtest, the shared scope key on
// fd 3 (the SupervisorKeyFD channel startTestDBKey uses for the sqlite twin).
func startChild(t *testing.T, name, bin string, env []string, key []byte) *parityChild {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if key != nil {
		pr, pw, perr := os.Pipe()
		if perr != nil {
			t.Fatal(perr)
		}
		cmd.ExtraFiles = []*os.File{pr}
		if err := cmd.Start(); err != nil {
			t.Fatalf("start %s child: %v", name, err)
		}
		go func() {
			_, _ = pw.Write(key)
			_ = pw.Close()
		}()
		_ = pr.Close()
	} else {
		if err := cmd.Start(); err != nil {
			t.Fatalf("start %s child: %v", name, err)
		}
	}
	return &parityChild{
		name:   name,
		cmd:    cmd,
		stdin:  stdin,
		enc:    json.NewEncoder(stdin),
		dec:    json.NewDecoder(bufio.NewReader(stdout)),
		stderr: &stderr,
	}
}

func (c *parityChild) send(t *testing.T, req dbproto.Request) dbproto.Response {
	t.Helper()
	if err := c.enc.Encode(req); err != nil {
		t.Fatalf("%s child: encode %s: %v", c.name, req.Op, err)
	}
	var resp dbproto.Response
	if err := c.dec.Decode(&resp); err != nil {
		t.Fatalf("%s child: decode %s: %v (stderr %q)", c.name, req.Op, err, c.stderr.String())
	}
	return resp
}

func (c *parityChild) stop(t *testing.T) {
	t.Helper()
	if c.stopped {
		return
	}
	c.stopped = true
	if err := c.enc.Encode(dbproto.Request{Op: dbproto.OpClose}); err == nil {
		var resp dbproto.Response
		_ = c.dec.Decode(&resp) // best effort: close is answered, then the child exits
	}
	_ = c.stdin.Close()
	if err := c.cmd.Wait(); err != nil {
		if t.Failed() {
			return
		}
		t.Fatalf("%s child: exited nonzero: %v (stderr %q)", c.name, err, c.stderr.String())
	}
}

// startSQLiteTwin spawns the bundled sqlite child through its env contract:
// BELAY_DB_PATH for the file — no argv, the
// channel the interpreter uses through the Landlock shim. (BELAY_DB_SEED is
// GONE since I5: the demo seed died, a declared table starts EMPTY.)
func startSQLiteTwin(t *testing.T, bin, dbPath string, key []byte, extras ...string) *parityChild {
	t.Helper()
	env := parityEnv(append([]string{
		"BELAY_DB_PATH=" + dbPath,
	}, extras...)...)
	return startChild(t, "sqlite", bin, env, key)
}

// startPostgresTwin spawns this child through its env contract (ruling 4.2):
// the schema-scoped DSN on BELAY_DB_DSN — no argv, never the wire.
func startPostgresTwin(t *testing.T, bin, dsn string, key []byte, extras ...string) *parityChild {
	t.Helper()
	env := parityEnv(append([]string{
		"BELAY_DB_DSN=" + dsn,
	}, extras...)...)
	return startChild(t, "postgres", bin, env, key)
}

// startParityPair spawns both children against fresh stores (a fresh sqlite
// file; a fresh schema via the child DSN) and handshakes health on both, so
// every subtest begins from the same EMPTY declared-table state (I5, ruling
// 5: declare = create-empty, the only seeding is app inserts).
func startParityPair(t *testing.T, sqliteBin, pgBin, childDSN string, key []byte, extras ...string) (sq, pgc *parityChild) {
	t.Helper()
	sq = startSQLiteTwin(t, sqliteBin, filepath.Join(t.TempDir(), "parity.sqlite"), key, extras...)
	pgc = startPostgresTwin(t, pgBin, childDSN, key, extras...)
	for _, c := range []*parityChild{sq, pgc} {
		if resp := c.send(t, dbproto.Request{ID: 0, Op: dbproto.OpHealth}); !resp.OK {
			t.Fatalf("%s child health = %+v (stderr %q)", c.name, resp, c.stderr.String())
		}
	}
	return sq, pgc
}

// normalizeResponse renders one wire response twice: raw (the child's actual
// output, for the failure diff) and normalized (the parity comparison form —
// the `sql` field deleted, keys sorted). Normalization deletes exactly one
// field, and the header comment records why `sql` is the only legitimate
// dialect difference on the wire.
func normalizeResponse(resp dbproto.Response) (raw, norm string) {
	rawBytes, err := json.Marshal(resp)
	if err != nil {
		return fmt.Sprintf("<unmarshalable %+v>", resp), ""
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(rawBytes))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return string(rawBytes), ""
	}
	delete(m, "sql")
	normBytes, err := json.Marshal(m)
	if err != nil {
		return string(rawBytes), ""
	}
	return string(rawBytes), string(normBytes)
}

// driveParity sends the same request sequence to both children, in order, and
// asserts every pair of responses is wire-identical after normalization. A
// divergence names BOTH children's actual outputs (raw JSON, then the
// normalized forms) so the diff is readable at the failure site.
func driveParity(t *testing.T, sq, pgc *parityChild, reqs []dbproto.Request) {
	t.Helper()
	for i, req := range reqs {
		want := sq.send(t, req)
		got := pgc.send(t, req)
		wantRaw, wantNorm := normalizeResponse(want)
		gotRaw, gotNorm := normalizeResponse(got)
		if wantNorm != gotNorm {
			t.Fatalf("parity divergence at request %d (id %d, op %s):\n--- sqlite child ---\n%s\n--- postgres child ---\n%s\n(normalized %s vs %s)",
				i, req.ID, req.Op, wantRaw, gotRaw, wantNorm, gotNorm)
		}
	}
}

// The scope claims the matrix drives. All are v1 local claims (the plain
// trusted-consumer generation); the attested v2 family has its own subtest
// with real MACs.
func studentScope(owner string) *dbproto.Scope {
	return &dbproto.Scope{Kind: "owner", Owner: owner}
}

func studentWriteScope(owner string) *dbproto.Scope {
	return &dbproto.Scope{Kind: "owner", Owner: owner, Write: true}
}

func orgScope(org string) *dbproto.Scope {
	return &dbproto.Scope{Kind: "org", Org: org}
}

func adminScope() *dbproto.Scope {
	return &dbproto.Scope{Kind: "admin"}
}

func unknownScope() *dbproto.Scope {
	return &dbproto.Scope{Kind: "Blob", Owner: "s1"}
}

// expiredScope is a v1 claim whose own clock (Now) is past its expiry — the
// foreign answers not-live without touching SQL, on both dialects.
func expiredScope(write bool) *dbproto.Scope {
	return &dbproto.Scope{Kind: "owner", Owner: "s1", Write: write, ExpiresAt: 10, Now: 11}
}

// paritySealKey is the ONE seal key both parity children receive (sealed-at-
// rest I6, §9 — risk register (a)): the matrix runs in SEALED mode, so
// sealed storage must still produce byte-identical PLAINTEXT responses after
// each child opens its own store. The value is a fixed era-1 test key (the
// `era=<n>:<64 hex>` grammar the door delivers); determinism keeps the
// failure diff readable and the children comparable.
func paritySealKey() string {
	return "era=1:" + hex.EncodeToString(bytes.Repeat([]byte{0x37}, 32))
}

// localPairEnv is the trusted-consumer posture every ordinary subtest runs
// under: the declared local tier (v1 claims accepted) with the admin opt-in
// the interpreter sets, both explicit so a variable in the parent test
// process cannot bend the posture — and the parity seal key, so every
// write/read in the matrix crosses the sealed-at-rest path on BOTH dialects.
func localPairEnv() []string {
	return []string{"BELAY_DB_TIER=local", "BELAY_DB_ADMIN=1", "BELAY_DB_SEAL_KEY=" + paritySealKey()}
}

// TestParityMatrix is increment 6's headline: the same request sequence
// produces the same wire responses from `belay-db` (sqlite) and
// `belay-db-pg` on the RowStore contract — one subtest per op family, each on
// fresh stores, each failure naming both children's actual outputs. The whole
// matrix skips clean without BELAY_TEST_POSTGRES_DSN (§3.1).
func TestParityMatrix(t *testing.T) {
	dsn := parityDSN(t)
	sqliteBin := buildBelayDBSQLite(t)
	pgBin := buildBelayDBPG(t)

	t.Run("rows_for", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRowsFor, Scope: studentScope("s1")},            // 4 rows
			{ID: 2, Op: dbproto.OpRowsFor, Scope: studentScope("s2")},            // 6 rows
			{ID: 3, Op: dbproto.OpRowsFor, Scope: orgScope("sch1")},              // 8 rows
			{ID: 4, Op: dbproto.OpRowsFor, Scope: adminScope()},                  // all 10
			{ID: 5, Op: dbproto.OpRowsFor, Scope: studentScope("nobody")},        // anti-oracle: OK, no rows key
			{ID: 6, Op: dbproto.OpRowsFor, Scope: unknownScope()},                // not live: OK, no rows key
			{ID: 7, Op: dbproto.OpRowsFor, Scope: expiredScope(false)},           // expired: OK, no rows key
			{ID: 8, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1},   // in-scope hit
			{ID: 9, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 5},   // out-of-scope miss: not found, no row key
			{ID: 10, Op: dbproto.OpRowFor, Scope: studentScope("s2"), RowID: 10}, // a different owner's hit
			{ID: 11, Op: dbproto.OpRowFor, Scope: adminScope(), RowID: 10},       // the admin path reaches any row
			{ID: 12, Op: dbproto.OpCountFor, Scope: studentScope("s1")},
			{ID: 13, Op: dbproto.OpCountFor, Scope: orgScope("sch1")},
			{ID: 14, Op: dbproto.OpCountFor, Scope: adminScope()},
			{ID: 15, Op: dbproto.OpCountFor, Scope: studentScope("nobody")}, // 0, on the wire
			{ID: 16, Op: dbproto.OpCountFor, Scope: expiredScope(false)},    // expired: 0
		})
	})

	t.Run("rows_since", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		// The two stores hold different created_at stamps (each foreign's own
		// clock), so the range bounds are chosen to be stamp-independent:
		// since=0 matches everything, since=1<<62 matches nothing.
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRowsSince, Scope: studentScope("s1"), Since: 0},     // all of s1
			{ID: 2, Op: dbproto.OpRowsSince, Scope: adminScope(), Since: 0},           // all rows
			{ID: 3, Op: dbproto.OpRowsSince, Scope: adminScope(), Since: 1 << 62},     // far-future bound: none
			{ID: 4, Op: dbproto.OpRowsSince, Scope: studentScope("nobody"), Since: 0}, // empty scope: none
			{ID: 5, Op: dbproto.OpRowsSince, Scope: expiredScope(false), Since: 0},    // expired scope: none
			{ID: 6, Op: dbproto.OpRowsSince, Scope: unknownScope(), Since: 0},         // not live: none
		})
	})

	t.Run("update_for", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1}, // the MERGE baseline
			{ID: 2, Op: dbproto.OpUpdateFor, Scope: studentWriteScope("s1"), RowID: 1,
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Renamed")}}, // MERGE, never replace
			{ID: 3, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1}, // read-back: name changed, tag/value preserved
			// A read scope cannot write.
			{ID: 4, Op: dbproto.OpUpdateFor, Scope: studentScope("s1"), RowID: 1,
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Nope")}},
			// An out-of-scope id: the belt refuses, and the foreign row is untouched.
			{ID: 5, Op: dbproto.OpUpdateFor, Scope: studentWriteScope("s1"), RowID: 5,
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Nope")}},
			{ID: 6, Op: dbproto.OpRowFor, Scope: studentScope("s2"), RowID: 5},
			// Identity pinned: renaming owner or org is a denial on both.
			{ID: 7, Op: dbproto.OpUpdateFor, Scope: studentWriteScope("s1"), RowID: 1,
				Row: map[string]dbproto.Value{"owner": dbproto.NewAtom(".s2")}},
			{ID: 8, Op: dbproto.OpUpdateFor, Scope: studentWriteScope("s1"), RowID: 1,
				Row: map[string]dbproto.Value{"org": dbproto.NewAtom(".sch2")}},
			{ID: 9, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1}, // still s1/sch1, still Renamed
		})
	})

	t.Run("insert_for", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			// The identity columns ride OUT of the request: id/owner/org are
			// stamped by the store and the verified scope (the request's 999 /
			// .s2 / .sch2 are ignored on both engines).
			{ID: 1, Op: dbproto.OpInsertFor, Scope: studentWriteScope("s1"),
				Row: map[string]dbproto.Value{
					"id":    dbproto.NewInt(999),
					"owner": dbproto.NewAtom(".s2"),
					"org":   dbproto.NewAtom(".sch2"),
					"name":  dbproto.NewString("Inserted"),
					"tag":   dbproto.NewAtom(".new"),
					"value": dbproto.NewInt(7),
				}},
			// The stamped row (id 11 = MAX(id)+1) is readable by its owner and
			// by Admin, and invisible to a foreign scope (no oracle).
			{ID: 2, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 11},
			{ID: 3, Op: dbproto.OpRowFor, Scope: adminScope(), RowID: 11},
			{ID: 4, Op: dbproto.OpRowFor, Scope: studentScope("s2"), RowID: 11},
			// A read scope cannot insert.
			{ID: 5, Op: dbproto.OpInsertFor, Scope: studentScope("s1"),
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Nope")}},
			// An expired scope cannot insert.
			{ID: 6, Op: dbproto.OpInsertFor, Scope: expiredScope(true),
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Nope")}},
			// A second insert takes MAX(id)+1 → 12, owned by the inserting scope.
			{ID: 7, Op: dbproto.OpInsertFor, Scope: studentWriteScope("s2"),
				Row: map[string]dbproto.Value{"name": dbproto.NewString("Second"), "value": dbproto.NewInt(8)}},
			{ID: 8, Op: dbproto.OpCountFor, Scope: adminScope()},      // 12
			{ID: 9, Op: dbproto.OpRowsFor, Scope: studentScope("s1")}, // 5 rows now
			{ID: 10, Op: dbproto.OpRowFor, Scope: studentScope("s2"), RowID: 12},
		})
	})

	t.Run("delete_for", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeleteFor, Scope: studentWriteScope("s2"), RowID: 1}, // out of scope → denied
			{ID: 2, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1},         // the row survives
			{ID: 3, Op: dbproto.OpDeleteFor, Scope: studentScope("s1"), RowID: 1},      // read scope → denied
			{ID: 4, Op: dbproto.OpDeleteFor, Scope: studentWriteScope("s1"), RowID: 1}, // deleted
			{ID: 5, Op: dbproto.OpRowFor, Scope: studentScope("s1"), RowID: 1},         // gone: the same answer as missing
			{ID: 6, Op: dbproto.OpDeleteFor, Scope: studentWriteScope("s1"), RowID: 1}, // already gone → denied again
			{ID: 7, Op: dbproto.OpCountFor, Scope: studentScope("s1")},                 // 3
			{ID: 8, Op: dbproto.OpDeleteFor, Scope: expiredScope(true), RowID: 2},      // expired → denied
		})
	})

	// keyed_upsert pins the keyed family's parity (record-surface arc I2):
	// upsert-insert, the keyed READ, upsert-REPLACE (a field the source
	// dropped is dropped — the whole fields blob is swapped), the scoped
	// belt on all three keyed verbs (a foreign owner's upsert of a key that
	// exists only on another owner's row is denied with the row untouched;
	// the foreign keyed read is the honest miss — no existence oracle; the
	// foreign keyed delete is denied), the keyed delete, and the keyless-
	// table refusal — every pair byte-identical after normalization. The
	// cell runs in the FIELDS-ONLY mode (`plain` + key): a keyed table is
	// REQUIRED to be fields-only (ErrorKeyFieldSealedBlob — the conflict
	// target must extract plaintext JSON), so the sealed matrix posture
	// cannot carry this cell; every other parity cell keeps the sealed run.
	t.Run("keyed_upsert", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		env := append(localPairEnv(), "BELAY_DB_SEAL=plain")
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, env...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:     "entry",
				Fields:    []dbproto.FieldMeta{{Name: "path", Type: "String"}, {Name: "n", Type: "Int"}},
				KeyFields: []string{"path"},
			}},
			{ID: 2, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "notes",
				Fields: []dbproto.FieldMeta{{Name: "title", Type: "String"}},
			}}, // a keyless table for the keyed-gate refusal
			// The upsert-INSERT face: a fresh key inserts the stamped row.
			{ID: 3, Op: dbproto.OpUpsertFor, Table: "entry", Scope: studentWriteScope("s1"),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(1)}},
			// The keyed READ hit.
			{ID: 4, Op: dbproto.OpRowForKey, Table: "entry", Scope: studentScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// The upsert-REPLACE face: the same key WITHOUT n, WITH m — the
			// dropped field is dropped (replace, never merge).
			{ID: 5, Op: dbproto.OpUpsertFor, Table: "entry", Scope: studentWriteScope("s1"),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "m": dbproto.NewInt(5)}},
			{ID: 6, Op: dbproto.OpRowForKey, Table: "entry", Scope: studentScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// A foreign owner's upsert of s1's key: the conflicting row is
			// out of scope, left untouched, and the answer is denied.
			{ID: 7, Op: dbproto.OpUpsertFor, Table: "entry", Scope: studentWriteScope("s2"),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(2)}},
			// s1's row survived un-replaced.
			{ID: 8, Op: dbproto.OpRowForKey, Table: "entry", Scope: studentScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// s2's keyed read of s1's key is the honest miss (no oracle).
			{ID: 9, Op: dbproto.OpRowForKey, Table: "entry", Scope: studentScope("s2"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// s2's keyed delete of s1's key: zero affected rows in scope →
			// denied, the row survives.
			{ID: 10, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: studentWriteScope("s2"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// s2's own key inserts fine.
			{ID: 11, Op: dbproto.OpUpsertFor, Table: "entry", Scope: studentWriteScope("s2"),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/b"), "n": dbproto.NewInt(9)}},
			// The keyed delete removes exactly its row...
			{ID: 12, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: studentWriteScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			{ID: 13, Op: dbproto.OpRowForKey, Table: "entry", Scope: studentScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// ...and the already-gone key answers denied again (the same
			// shape as delete_for on an absent id).
			{ID: 14, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: studentWriteScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// A keyless table is the loud shared refusal on both dialects.
			{ID: 15, Op: dbproto.OpRowForKey, Table: "notes", Scope: studentScope("s1"),
				Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}},
			// A read scope cannot upsert; an expired scope neither.
			{ID: 16, Op: dbproto.OpUpsertFor, Table: "entry", Scope: studentScope("s1"),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/c"), "n": dbproto.NewInt(3)}},
			{ID: 17, Op: dbproto.OpUpsertFor, Table: "entry", Scope: expiredScope(true),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("/c"), "n": dbproto.NewInt(3)}},
		})
	})

	t.Run("aggregates", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpSumFor, Scope: studentScope("s1"), Field: ".value"},
			{ID: 2, Op: dbproto.OpAvgFor, Scope: studentScope("s1"), Field: ".value"}, // truncating on both
			{ID: 3, Op: dbproto.OpMinFor, Scope: studentScope("s1"), Field: ".value"},
			{ID: 4, Op: dbproto.OpMaxFor, Scope: studentScope("s1"), Field: ".value"},
			{ID: 5, Op: dbproto.OpSumFor, Scope: orgScope("sch1"), Field: ".value"},
			{ID: 6, Op: dbproto.OpMaxFor, Scope: adminScope(), Field: ".value"},
			// A non-Int field fails closed with the same first-offender text.
			{ID: 7, Op: dbproto.OpSumFor, Scope: studentScope("s1"), Field: ".name"},
			// A zero-row scope is Empty (OK=true), an expired scope likewise.
			{ID: 8, Op: dbproto.OpSumFor, Scope: studentScope("nobody"), Field: ".value"},
			{ID: 9, Op: dbproto.OpSumFor, Scope: expiredScope(false), Field: ".value"},
			{ID: 10, Op: dbproto.OpSumFor, Scope: unknownScope(), Field: ".value"},
		})
	})

	t.Run("scope_verification", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		key := bytes.Repeat([]byte{0x42}, 32)
		clock := int64(1790000000000)
		expires := clock + 60000

		// The valid v2 Student claim everything else is derived from.
		good := signScope(t, key, authcore.ScopeClaim{
			Kind: "owner", Owner: "s1", ExpiresAt: expires, ScopeID: "owner",
		})
		// An asserted Admin whose MAC does not cover the changed kind (P6-001:
		// the second consumer can no longer assert). The OLD spelling is
		// deliberate: a v2-era `Admin` token is refused at the claim
		// construction itself (I2's fail-closed bump), so this cell covers
		// both refusal paths at the wire on both dialects.
		badAdmin := *good
		badAdmin.Kind, badAdmin.ScopeID, badAdmin.Owner = "Admin", "Admin", ""
		badAdmin.MAC = "not-a-real-mac"
		// A claim signed with a different key.
		forged := signScope(t, bytes.Repeat([]byte{0x24}, 32), authcore.ScopeClaim{
			Kind: "admin", ExpiresAt: expires, ScopeID: "admin",
		})
		// A tampered field: the MAC covers exactly the predicate.
		tampered := *good
		tampered.Owner = "s2"
		// A v2 claim carrying a caller `now`: refused, not ignored.
		withNow := *good
		withNow.Now = clock
		// An expired v2 claim: the FOREIGN clock (fixed here) decides liveness.
		expired := signScope(t, key, authcore.ScopeClaim{
			Kind: "owner", Owner: "s1", ExpiresAt: clock - 1000, ScopeID: "owner",
		})
		// v1 is the plain local claim: refused outside a declared local tier.
		v1 := &dbproto.Scope{Kind: "admin", ExpiresAt: expires, Now: clock}

		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, key,
			"BELAY_DB_TIER=shared", fmt.Sprintf("BELAY_DB_CLOCK_MS=%d", clock),
			"BELAY_DB_SEAL_KEY="+paritySealKey())
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRowsFor, Scope: good},      // 4 rows over the verified MAC
			{ID: 2, Op: dbproto.OpRowsFor, Scope: &badAdmin}, // asserted Admin: refusal
			{ID: 3, Op: dbproto.OpRowsFor, Scope: forged},    // wrong key: refusal
			{ID: 4, Op: dbproto.OpRowsFor, Scope: &tampered}, // tampered owner: refusal
			{ID: 5, Op: dbproto.OpRowsFor, Scope: &withNow},  // caller `now`: refusal
			{ID: 6, Op: dbproto.OpRowsFor, Scope: expired},   // foreign clock: zero rows
			{ID: 7, Op: dbproto.OpRowsFor, Scope: v1},        // v1 downgrade: refusal
			{ID: 8, Op: dbproto.OpRow, RowID: 1},             // raw ops are ABSENT from the attested wire
			{ID: 9, Op: dbproto.OpRows},
			{ID: 10, Op: dbproto.OpCount},
		})
	})

	t.Run("raw_admin_gate", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		// Pair A: the plain spawn — a second consumer's posture. Post-I3/I5
		// every request here (raw ops and the scoped one alike) carries the
		// empty selector and refuses at table resolution BEFORE the gate is
		// consulted — this cell pins the refusal parity, not the gate (the
		// gate itself is pinned per-child). BELAY_DB_ADMIN is pinned empty so
		// the parent test process's environment cannot widen it.
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil,
			"BELAY_DB_TIER=local", "BELAY_DB_ADMIN=", "BELAY_DB_SEAL_KEY="+paritySealKey())
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRow, RowID: 1},
			{ID: 2, Op: dbproto.OpRows},
			{ID: 3, Op: dbproto.OpCount},
			{ID: 4, Op: dbproto.OpRowsFor, Scope: studentScope("s1")}, // refused with the same empty-selector refusal
		})

		// Pair B: BELAY_DB_ADMIN=1 — the env opt-in the interpreter sets. The
		// same raw ops answer identically on both dialects (identical
		// empty-selector refusals over this shape; the gate's own behavior is
		// the per-child tests').
		childDSN = paritySchema(t, dsn, "admin")
		sq2, pgc2 := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq2.stop(t)
		defer pgc2.stop(t)
		driveParity(t, sq2, pgc2, []dbproto.Request{
			{ID: 1, Op: dbproto.OpRow, RowID: 1},
			{ID: 2, Op: dbproto.OpRows},
			{ID: 3, Op: dbproto.OpCount},
		})
	})

	t.Run("protocol", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: "frobnicate"},      // the shared unknown-op refusal
			{ID: 2, Op: dbproto.OpRowsFor}, // a scoped op with no claim
			{ID: 3, Op: dbproto.OpRowsFor, Scope: &dbproto.Scope{Version: 3, Kind: "owner", Owner: "s1"}}, // v2 in a keyless tier
			{ID: 4, Op: dbproto.OpHealth}, // the child kept serving
		})
	})

	// table_selector pins the selector surface on BOTH children (§3.2/§11.5):
	// the declare op carries the schema metadata inside the MAC'd stream and
	// the declared-name allowlist becomes the child's table surface; a v2
	// claim is MAC-bound to its table selector, so the minted table answers
	// and a replay against another table — declared or not — is refused at
	// verification, before any predicate; an undeclared name is the loud
	// allowlist refusal on both dialects, byte-identically.
	t.Run("table_selector", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		key := bytes.Repeat([]byte{0x42}, 32)
		clock := int64(1790000000000)
		expires := clock + 60000

		// Tokens minted per selector: the MAC input carries exactly the
		// request's Table (the wire scope does not carry it — the child
		// rebuilds the claim from the request, which is the binding).
		notesToken := signScope(t, key, authcore.ScopeClaim{
			Kind: "owner", Owner: "s1", ExpiresAt: expires, ScopeID: "owner", Table: "notes",
		})
		salariesToken := signScope(t, key, authcore.ScopeClaim{
			Kind: "owner", Owner: "s1", ExpiresAt: expires, ScopeID: "owner", Table: "salaries",
		})

		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, key,
			"BELAY_DB_TIER=shared", fmt.Sprintf("BELAY_DB_CLOCK_MS=%d", clock),
			"BELAY_DB_SEAL_KEY="+paritySealKey())
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			// The declare op: the metadata rides the MAC'd stream, the child
			// validates every name and derives its DDL — identically.
			{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table: "notes",
				Fields: []dbproto.FieldMeta{
					{Name: "name", Type: "String"},
					{Name: "value", Type: "Int"},
				},
			}},
			// Scoped hits on the minted table: the declared table is EMPTY
			// (storage-generalization I5, ruling 5 — declare = create-empty),
			// so the scoped family answers ZERO rows on BOTH dialects,
			// identically — the empty store is itself the parity fixture.
			{ID: 2, Op: dbproto.OpRowsFor, Table: "notes", Scope: notesToken},          // 0 rows (empty table)
			{ID: 3, Op: dbproto.OpRowFor, Table: "notes", Scope: notesToken, RowID: 1}, // miss (no rows)
			{ID: 4, Op: dbproto.OpRowFor, Table: "notes", Scope: notesToken, RowID: 5}, // miss
			{ID: 5, Op: dbproto.OpCountFor, Table: "notes", Scope: notesToken},         // 0
			// THE REPLAY: the notes token against `salaries` — never minted
			// for it — is refused at verification (claim rebuilt with the
			// request's selector), before any predicate, on both dialects.
			{ID: 6, Op: dbproto.OpRowsFor, Table: "salaries", Scope: notesToken},
			// The same refusal against the demo table (the empty selector).
			{ID: 7, Op: dbproto.OpRowsFor, Scope: notesToken},
			// A token minted for an undeclared name verifies (the MAC matches
			// the selector as sent) but the declared-name allowlist refuses it
			// loudly before any SQL — the identical unknown-table text.
			{ID: 8, Op: dbproto.OpRowsFor, Table: "salaries", Scope: salariesToken},
			// Declare-ONCE: a re-declaration — same shape or different — is
			// refused with the same text on both dialects.
			{ID: 9, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table: "notes",
				Fields: []dbproto.FieldMeta{
					{Name: "name", Type: "String"},
					{Name: "value", Type: "Int"},
				},
			}},
			{ID: 10, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "notes",
				Fields: []dbproto.FieldMeta{{Name: "body", Type: "String"}},
			}},
			// Declaring `salaries` opens it: its own token now answers, and
			// the notes token STILL cannot reach it.
			{ID: 11, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "salaries",
				Fields: []dbproto.FieldMeta{{Name: "amount", Type: "Int"}},
			}},
			{ID: 12, Op: dbproto.OpRowsFor, Table: "salaries", Scope: salariesToken}, // 0 rows (empty table)
			{ID: 13, Op: dbproto.OpRowsFor, Table: "salaries", Scope: notesToken},    // still the replay refusal
			// The empty selector stays refused throughout (I3): there is no
			// built-in demo table for it to ride, on either dialect.
			{ID: 14, Op: dbproto.OpRowsFor, Scope: signScope(t, key, authcore.ScopeClaim{
				Kind: "owner", Owner: "s1", ExpiresAt: expires, ScopeID: "owner",
			})},
		})
	})

	// table_org_scope closes the declared-table org-scope parity cell
	// (§7.8 (a), the DoD's "the CRUD sequence + the org scope"): the
	// School→Org tier had parity coverage only on the legacy empty-selector
	// subtests — which are refusal cells now — so the Org and Admin kinds
	// ride a DECLARED table here. The seed goes through the real write path
	// (a Student write token whose claim carries the org the org tier reads —
	// the insert stamps owner+org from the verified claim), then the same
	// org/admin reads through BOTH children must be byte-identical, ROWS and
	// all — a trivially-empty parity would pass with both children answering
	// nothing.
	t.Run("table_org_scope", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		key := bytes.Repeat([]byte{0x42}, 32)
		clock := int64(1790000000000)
		expires := clock + 60000

		// The seeding claim: a v2 Student WRITE token bound to `notes`, its
		// org the School the org tier reads back.
		seedToken := signScope(t, key, authcore.ScopeClaim{
			Kind: "owner", Owner: "s1", Org: "sch1", Write: true,
			ExpiresAt: expires, ScopeID: "owner", Table: "notes",
		})
		// The reads under parity: an Org claim (the School→Org teacher tier)
		// and an Admin claim, both MAC-bound to the same declared table; plus
		// a foreign-org claim for the anti-oracle shape.
		orgToken := signScope(t, key, authcore.ScopeClaim{
			Kind: "org", Org: "sch1", ExpiresAt: expires, ScopeID: "org", Table: "notes",
		})
		adminToken := signScope(t, key, authcore.ScopeClaim{
			Kind: "admin", ExpiresAt: expires, ScopeID: "admin", Table: "notes",
		})
		orgForeign := signScope(t, key, authcore.ScopeClaim{
			Kind: "org", Org: "sch2", ExpiresAt: expires, ScopeID: "org", Table: "notes",
		})

		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, key,
			"BELAY_DB_TIER=shared", fmt.Sprintf("BELAY_DB_CLOCK_MS=%d", clock),
			"BELAY_DB_SEAL_KEY="+paritySealKey())
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table: "notes",
				Fields: []dbproto.FieldMeta{
					{Name: "name", Type: "String"},
					{Name: "value", Type: "Int"},
				},
			}},
			// The seed: two inserts through the Student write path land
			// stamped owner=s1, org=sch1 — the same MAX(id)+1 ids on both
			// children (each store starts EMPTY), and each read-back is
			// itself a compared pair (the belt's rowVisible included).
			{ID: 2, Op: dbproto.OpInsertFor, Table: "notes", Scope: seedToken,
				Row: map[string]dbproto.Value{"name": dbproto.NewString("alpha"), "value": dbproto.NewInt(1)}},
			{ID: 3, Op: dbproto.OpInsertFor, Table: "notes", Scope: seedToken,
				Row: map[string]dbproto.Value{"name": dbproto.NewString("beta"), "value": dbproto.NewInt(2)}},
			// The org tier's reads on the declared table: identical ROWS,
			// counts, and hits — not just identical refusals.
			{ID: 4, Op: dbproto.OpRowsFor, Table: "notes", Scope: orgToken}, // both seeded rows
			{ID: 5, Op: dbproto.OpRowFor, Table: "notes", Scope: orgToken, RowID: 1},
			{ID: 6, Op: dbproto.OpRowFor, Table: "notes", Scope: orgToken, RowID: 2},
			{ID: 7, Op: dbproto.OpCountFor, Table: "notes", Scope: orgToken}, // 2
			// The admin read over the declared table: the same rows,
			// byte-identically.
			{ID: 8, Op: dbproto.OpRowsFor, Table: "notes", Scope: adminToken},
			{ID: 9, Op: dbproto.OpCountFor, Table: "notes", Scope: adminToken}, // 2
			// The anti-oracle: a foreign org (sch2) answers the empty shape,
			// never an error — identical on both dialects.
			{ID: 10, Op: dbproto.OpRowsFor, Table: "notes", Scope: orgForeign},
			{ID: 11, Op: dbproto.OpCountFor, Table: "notes", Scope: orgForeign}, // 0
			// The MAC binding holds for the org tier too: the org token
			// replayed against `salaries` — never minted for it — is the
			// verification refusal on both dialects.
			{ID: 12, Op: dbproto.OpRowsFor, Table: "salaries", Scope: orgToken},
		})
	})

	// secret_field pins the Secret<String> field layer's parity (I7, §9.2.3;
	// risk register (b)): a declare carrying the Secrecy flag, an insert, and
	// the read-back produce BYTE-IDENTICAL plaintext responses on both
	// dialects — each child envelopes the field inside its own store and
	// opens it before fill, so sealed+Secret answers exactly what a
	// plaintext store would. The read-back's actual value is asserted too
	// (parity alone could pass with both children echoing garbage).
	t.Run("secret_field", func(t *testing.T) {
		secretSchema := func(table string) *dbproto.SchemaMeta {
			return &dbproto.SchemaMeta{
				Table: table,
				Fields: []dbproto.FieldMeta{
					{Name: "user", Type: "String"},
					{Name: "token", Type: "String"},
					{Name: "note", Type: "Int"},
				},
				Secrecy: map[string]bool{"token": true},
			}
		}
		scope := func(owner string, write bool) *dbproto.Scope {
			return &dbproto.Scope{Kind: "owner", Owner: owner, Table: "credentials", Write: write}
		}
		secretRow := func(token string) map[string]dbproto.Value {
			return map[string]dbproto.Value{
				"user":  dbproto.NewString("ada"),
				"token": dbproto.NewString(token),
				"note":  dbproto.NewInt(7),
			}
		}
		const marker = "sk-parity-secret-marker-9f3a"

		// Sealed mode (localPairEnv carries the parity seal key): blob seal
		// plus field envelopes. The table selector rides the REQUEST (the
		// child resolves req.Table — a v1 claim's own Table field is not the
		// selector), exactly as table_selector drives it.
		childDSN := paritySchema(t, dsn, "secret")
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchema("credentials")},
			{ID: 2, Op: dbproto.OpInsertFor, Table: "credentials", Scope: scope("s1", true), Row: secretRow(marker)},
			{ID: 3, Op: dbproto.OpRowFor, Table: "credentials", Scope: scope("s1", false), RowID: 1},
			{ID: 4, Op: dbproto.OpUpdateFor, Table: "credentials", Scope: scope("s1", true), RowID: 1,
				Row: map[string]dbproto.Value{"token": dbproto.NewString("rotated-parity-2")}},
			{ID: 5, Op: dbproto.OpRowFor, Table: "credentials", Scope: scope("s1", false), RowID: 1},
			{ID: 6, Op: dbproto.OpRowsFor, Table: "credentials", Scope: scope("s1", false)},
			{ID: 7, Op: dbproto.OpCountFor, Table: "credentials", Scope: scope("s1", false)},
		})
		read := sq.send(t, dbproto.Request{ID: 8, Op: dbproto.OpRowFor, Table: "credentials", Scope: scope("s1", false), RowID: 1})
		if !read.OK || read.Row == nil || read.Row.Fields["token"].S == nil || *read.Row.Fields["token"].S != "rotated-parity-2" {
			t.Fatalf("the sealed+Secret read-back = %+v, want the rotated plaintext token", read)
		}
		sq.stop(t)
		pgc.stop(t)

		// The fields-only mode (`plain` + key): the blob is not sealed, the
		// Secret fields still envelope — the same plaintext responses.
		childDSN = paritySchema(t, dsn, "secret", "fieldsonly")
		sq, pgc = startParityPair(t, sqliteBin, pgBin, childDSN, nil,
			"BELAY_DB_TIER=local", "BELAY_DB_SEAL=plain", "BELAY_DB_SEAL_KEY="+paritySealKey())
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchema("credentials")},
			{ID: 2, Op: dbproto.OpInsertFor, Table: "credentials", Scope: scope("s1", true), Row: secretRow(marker)},
			{ID: 3, Op: dbproto.OpRowFor, Table: "credentials", Scope: scope("s1", false), RowID: 1},
		})
		sq.stop(t)
		pgc.stop(t)

		// The fields-key rule: a Secret field declared into a KEYLESS
		// plaintext posture is the byte-identical ErrorSecretFieldNoKey
		// refusal on both dialects, and the name stays unconsumed — the
		// secretless re-declare answers identically.
		childDSN = paritySchema(t, dsn, "secret", "keyless")
		sq, pgc = startParityPair(t, sqliteBin, pgBin, childDSN, nil, "BELAY_DB_TIER=local", "BELAY_DB_SEAL=plain")
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchema("credentials")},
			{ID: 2, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "credentials",
				Fields: []dbproto.FieldMeta{{Name: "user", Type: "String"}},
			}},
		})
		sq.stop(t)
		pgc.stop(t)
	})

	// two_table_wire pins the multi-table wire's parity face (I1 of the
	// indexer-prerequisites arc): N declares of N distinct names on ONE
	// child, CRUD across BOTH tables, the undeclared third name's refusal,
	// and the same-table re-declare refusal — byte-identical on both
	// dialects, with the other table's CRUD unaffected after each refusal.
	// The declares ride the same op stream (no new op, no wire change); the
	// registry is per-table on both children by construction.
	t.Run("two_table_wire", func(t *testing.T) {
		childDSN := paritySchema(t, dsn, "twotable")
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		defer sq.stop(t)
		defer pgc.stop(t)
		write := func(table string) *dbproto.Scope {
			return &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
		}
		read := studentScope("s1")
		driveParity(t, sq, pgc, []dbproto.Request{
			// Two declares, two distinct names, one child: both register.
			{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "notes",
				Fields: []dbproto.FieldMeta{{Name: "title", Type: "String"}},
			}},
			{ID: 2, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "salaries",
				Fields: []dbproto.FieldMeta{{Name: "amount", Type: "Int"}},
			}},
			// CRUD across BOTH tables: an insert each (independent id
			// sequences), then a read-back of each.
			{ID: 3, Op: dbproto.OpInsertFor, Table: "notes", Scope: write("notes"),
				Row: map[string]dbproto.Value{"title": dbproto.NewString("hello")}},
			{ID: 4, Op: dbproto.OpInsertFor, Table: "salaries", Scope: write("salaries"),
				Row: map[string]dbproto.Value{"amount": dbproto.NewInt(42)}},
			{ID: 5, Op: dbproto.OpRowFor, Table: "notes", Scope: read, RowID: 1},
			{ID: 6, Op: dbproto.OpRowFor, Table: "salaries", Scope: read, RowID: 1},
			{ID: 7, Op: dbproto.OpCountFor, Table: "notes", Scope: read},
			{ID: 8, Op: dbproto.OpCountFor, Table: "salaries", Scope: read},
			// The undeclared third name: the allowlist refusal, before any
			// SQL, byte-identically.
			{ID: 9, Op: dbproto.OpRowFor, Table: "employees", Scope: read, RowID: 1},
			// The same-table re-declare — same shape and a different one — is
			// the byte-identical declare-ONCE refusal on both dialects.
			{ID: 10, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "notes",
				Fields: []dbproto.FieldMeta{{Name: "title", Type: "String"}},
			}},
			{ID: 11, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "notes",
				Fields: []dbproto.FieldMeta{{Name: "body", Type: "String"}},
			}},
			// The refusals consumed nothing: both tables still serve.
			{ID: 12, Op: dbproto.OpRowFor, Table: "notes", Scope: read, RowID: 1},
			{ID: 13, Op: dbproto.OpRowFor, Table: "salaries", Scope: read, RowID: 1},
			// An update through each table's own belt still lands.
			{ID: 14, Op: dbproto.OpUpdateFor, Table: "notes", Scope: write("notes"), RowID: 1,
				Row: map[string]dbproto.Value{"title": dbproto.NewString("renamed")}},
			{ID: 15, Op: dbproto.OpUpdateFor, Table: "salaries", Scope: write("salaries"), RowID: 1,
				Row: map[string]dbproto.Value{"amount": dbproto.NewInt(43)}},
			{ID: 16, Op: dbproto.OpRowFor, Table: "notes", Scope: read, RowID: 1},
			{ID: 17, Op: dbproto.OpRowFor, Table: "salaries", Scope: read, RowID: 1},
		})
	})

	// keyed_declare pins the natural-key surface's parity face (record-surface
	// arc I1, design-record-surface §4.2/§4.5): a declare carrying KeyFields
	// and the keyed-table insert path answer byte-identically on BOTH
	// dialects. Three facts, each its own compared pair:
	//
	//  1. The seal rule (the shared ErrorKeyFieldSealedBlob refusal): under
	//     the sealed default the key's UNIQUE expression index extracts from
	//     the PLAINTEXT fields blob — every extraction would read ciphertext,
	//     answer NULL, and the key would silently stop being a key — so a
	//     keyed declare is refused fail-closed, before the registry take, and
	//     the refused declare registers NOTHING (the keyless re-declare
	//     answers). The fields-only mode (`plain` plus the seal key) is the
	//     legal posture: the key field — never a Secret field, the checker
	//     refuses that — stays plaintext inside the blob and the index reads
	//     exactly what the record carries.
	//  2. The keyed declare itself, in fields-only mode: the table plus its
	//     UNIQUE expression index are created identically (`sql` is the one
	//     dialect-specific field, deleted before compare), and the empty
	//     keyed store answers identically.
	//  3. The duplicate refusal (the shared ErrorDuplicateKey text):
	//     insert_for inserts only, so a record whose key value a row already
	//     carries fires the child's UNIQUE expression index — and the child
	//     answers THIS shared text, never the driver's dialect error (sqlite
	//     and pg's raw constraint texts could never match). The refusal
	//     inserts NOTHING: the count is unchanged after it, and the next
	//     distinct key inserts normally.
	t.Run("keyed_declare", func(t *testing.T) {
		keyedSchema := func(table string) *dbproto.SchemaMeta {
			return &dbproto.SchemaMeta{
				Table: table,
				Fields: []dbproto.FieldMeta{
					{Name: "path", Type: "String"},
					{Name: "note", Type: "Int"},
				},
				KeyFields: []string{"path"},
			}
		}
		scope := func(owner string, write bool) *dbproto.Scope {
			return &dbproto.Scope{Kind: "owner", Owner: owner, Table: "ledger", Write: write}
		}

		// Pair A — the SEALED default (localPairEnv carries the seal key and
		// no BELAY_DB_SEAL override, so the blob is sealed): the keyed
		// declare is the byte-identical sealed-blob refusal, and the refused
		// name stays unconsumed — the keyless re-declare answers identically
		// (the same unconsumed-name pin the secret_field keyless cell holds).
		childDSN := paritySchema(t, dsn, "keyed", "sealed")
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, localPairEnv()...)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: keyedSchema("ledger")}, // the sealed-blob refusal
			{ID: 2, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:  "ledger",
				Fields: []dbproto.FieldMeta{{Name: "path", Type: "String"}},
			}}, // keyless re-declare: the refusal registered nothing
		})
		sq.stop(t)
		pgc.stop(t)

		// Pair B — the fields-only mode: the keyed declare, an insert, the
		// read-back, the duplicate-key refusal, and proof the refusal
		// consumed nothing. `sql` rides the declare and insert responses and
		// is deleted before compare (the harness's one legitimate dialect
		// field); the refusal texts are compared BYTE for BYTE.
		childDSN = paritySchema(t, dsn, "keyed", "fieldsonly")
		sq, pgc = startParityPair(t, sqliteBin, pgBin, childDSN, nil,
			"BELAY_DB_TIER=local", "BELAY_DB_SEAL=plain", "BELAY_DB_SEAL_KEY="+paritySealKey())
		defer sq.stop(t)
		defer pgc.stop(t)
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: keyedSchema("ledger")}, // OK: table + UNIQUE index
			{ID: 2, Op: dbproto.OpInsertFor, Table: "ledger", Scope: scope("s1", true),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("alpha"), "note": dbproto.NewInt(1)}},
			{ID: 3, Op: dbproto.OpRowFor, Table: "ledger", Scope: scope("s1", false), RowID: 1}, // the read-back
			// THE DUPLICATE: the same key value again — the shared
			// ErrorDuplicateKey text names the record, identical on both.
			{ID: 4, Op: dbproto.OpInsertFor, Table: "ledger", Scope: scope("s1", true),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("alpha"), "note": dbproto.NewInt(2)}},
			{ID: 5, Op: dbproto.OpCountFor, Table: "ledger", Scope: scope("s1", false)}, // still 1
			// A distinct key inserts normally after the refusal.
			{ID: 6, Op: dbproto.OpInsertFor, Table: "ledger", Scope: scope("s1", true),
				Row: map[string]dbproto.Value{"path": dbproto.NewString("beta"), "note": dbproto.NewInt(3)}},
			{ID: 7, Op: dbproto.OpCountFor, Table: "ledger", Scope: scope("s1", false)}, // 2
		})
	})
	// bulk_insert pins the collections form's parity (record-surface arc I3,
	// design-record-surface §2): ONE `insert_for` call chunked across frames
	// — the child holds ONE transaction per Batch id across them — plus the
	// all-or-nothing rollback (a keyed table's dup key rolls the WHOLE call
	// back and the refusal NAMES the record, byte-identically), the frame
	// validations, the mid-call denial, and the reads that prove the store's
	// state. The cell runs in the FIELDS-ONLY mode (`plain` + key): the dup
	// key needs a keyed table, and a keyed table is REQUIRED to be
	// fields-only — the same posture the keyed_upsert cell runs.
	t.Run("bulk_insert", func(t *testing.T) {
		childDSN := paritySchema(t, dsn)
		env := append(localPairEnv(), "BELAY_DB_SEAL=plain")
		sq, pgc := startParityPair(t, sqliteBin, pgBin, childDSN, nil, env...)
		defer sq.stop(t)
		defer pgc.stop(t)
		entryRow := func(path string, n int64) map[string]dbproto.Value {
			return map[string]dbproto.Value{"path": dbproto.NewString(path), "n": dbproto.NewInt(n)}
		}
		driveParity(t, sq, pgc, []dbproto.Request{
			{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
				Table:     "entry",
				Fields:    []dbproto.FieldMeta{{Name: "path", Type: "String"}, {Name: "n", Type: "Int"}},
				KeyFields: []string{"path"},
			}},
			// The frame validations, before any SQL.
			{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"),
				Rows: []map[string]dbproto.Value{entryRow("/a", 1)}}, // no batch id
			{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b1",
				Rows: []map[string]dbproto.Value{}}, // the empty chunk
			// THE CALL: two frames of one batch id. Frame 1 is NOT final —
			// its transaction must still be open between frames — and the
			// Final frame commits. Fresh ids are dense 1..5 across the call.
			{ID: 4, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b1",
				Rows: []map[string]dbproto.Value{entryRow("/a", 1), entryRow("/b", 2), entryRow("/c", 3)}},
			{ID: 5, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b1", Final: true,
				Rows: []map[string]dbproto.Value{entryRow("/d", 4), entryRow("/e", 5)}},
			// The reads prove the commit: all five visible, ids stamped in
			// the call's order.
			{ID: 6, Op: dbproto.OpRowsFor, Table: "entry", Scope: studentScope("s1")},
			{ID: 7, Op: dbproto.OpRowFor, Table: "entry", Scope: studentScope("s1"), RowID: 4},
			{ID: 8, Op: dbproto.OpCountFor, Table: "entry", Scope: adminScope()},
			// THE ROLLBACK: a second call whose final frame dupes record 1's
			// key — the whole call rolls back (frame 1's insert included)
			// and the refusal NAMES record 1 (the batch-relative index) with
			// the record's rendered fields. The driver's constraint text is
			// dialect, the refusal is vocabulary: byte-identical.
			{ID: 9, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b2",
				Rows: []map[string]dbproto.Value{entryRow("/f", 6)}},
			{ID: 10, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b2", Final: true,
				Rows: []map[string]dbproto.Value{entryRow("/g", 7), entryRow("/a", 8)}},
			// The table is unchanged: all-or-nothing.
			{ID: 11, Op: dbproto.OpCountFor, Table: "entry", Scope: adminScope()}, // still 5
			{ID: 12, Op: dbproto.OpRowsFor, Table: "entry", Scope: studentScope("s1")},
			// The aborted call released the busy state: a clean call inserts.
			{ID: 13, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b3", Final: true,
				Rows: []map[string]dbproto.Value{entryRow("/clean", 9)}},
			{ID: 14, Op: dbproto.OpCountFor, Table: "entry", Scope: adminScope()}, // 6
			// The mid-call denial: an expired claim on an open call answers
			// denied and aborts the call — nothing of it survives.
			{ID: 15, Op: dbproto.OpInsertFor, Table: "entry", Scope: studentWriteScope("s1"), Batch: "b4",
				Rows: []map[string]dbproto.Value{entryRow("/torn", 10)}},
			{ID: 16, Op: dbproto.OpInsertFor, Table: "entry", Scope: expiredScope(true), Batch: "b4", Final: true,
				Rows: []map[string]dbproto.Value{entryRow("/never", 11)}},
			{ID: 17, Op: dbproto.OpCountFor, Table: "entry", Scope: adminScope()}, // still 6
		})
	})
}
