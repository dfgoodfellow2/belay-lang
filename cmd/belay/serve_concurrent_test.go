package main

// The program-identity harness (design-concurrency §9.5 + §4.4): the
// concurrency arc's PROOF. The program-identity property (§4.1) says
// `eval(P, R, state) → response` is a pure function — the schedule (which
// requests run concurrently, in what order) enters only through the store
// state R observes, never through how P evaluates R. This file pins it at the
// REAL serve door: a real loopback listener, N concurrent clients, and a
// DETERMINISTIC ADMISSION FIFO owned by the harness — not the OS goroutine
// lottery.
//
// The FIFO (§4.4.2): the harness fixes an admission order σ (a deterministic
// shuffle, logged below) and enforces it by witnessing each request's mint on
// the door's guarded admission counter (`rt.admissionNext`, minted under
// rt.mu in the same hold as the harness clock step, BEFORE the inflight
// gate — the counter the pin is about is the counter that witnesses it).
// The harness dispatches σ(k), waits until the counter reads k+1, then
// dispatches σ(k+1); between a dispatch and its mint exactly one request is
// outstanding, so position k's mint IS σ(k)'s. The bodies still overlap —
// admission only pins the mint order, never the body interleaving — so the
// concurrent serve runs with real parallelism under a pinned order.
//
// The assertions (§4.4.3): (a) each per-request response equals the serial
// serve's response for the same request in the same order σ (a fresh runtime
// served one request at a time in σ order — serial admission order ≡
// execution order, so request at position k carries seq k in both runs);
// (b) the store's final state equals the serial final state (the db phase's
// owner scopes are disjoint, so the settled per-owner counts are the final
// state and are write-order independent — last-write-wins reproduced
// trivially and the tenancy belt decides what each request observes, never
// the schedule); (c) the random/clock observations are the per-admission-
// order seeded values (I4's pinned formula — a /tick at position k observes
// epoch+(k+1)·1000), which is also the determinism self-test the risk
// register demands: the logged σ is verifiably the fixed input.
// The whole file runs under `go test -race` — any race is a
// HOST-OWNS-MUTATION violation and fails the pin (§4.4.4).
//
// The five breakers (§4.2), each demonstrated in this harness's evidence:
//
//   - B1 shared interp state — CLOSED (d8a942a): the gym's back-pointer is
//     dead; every request evaluates on its own fresh Interp armed with its
//     own admission seq. The streams phase is the demonstration: 96
//     concurrent bodies, each pinned to its position's stream, byte-identical
//     to the serial serve; a shared pump would splice streams and fail (a).
//   - B2 lazy init — ABSENT: every lazy surface (ScratchDB materialize, the
//     db.key auto-generation, the child spawn) is load-time, before the
//     socket opens. The db phase asserts rt.dbMapped BEFORE serving and that
//     the first db-observing request answers from a live, already-mapped
//     child (the startup-banner contract, serve.go's load path).
//   - B3 caches — ABSENT: the interpreter has no memoization; the streams
//     phase additionally asserts the per-position random draws are distinct
//     (no shared-stream continuation, no cache hit could produce them).
//   - B4 telemetry ordering — BOUNDED: the counts are per-outcome tallies
//     flushed once at shutdown, read by no program value. The db phase
//     asserts the concurrent serve's final telemetry map EQUALS the serial
//     serve's — order-independent counts converge identically.
//   - B5 the runloop trace — BOUNDED: the loop runs on its own goroutine
//     over its own gym and meets requests only at the synchronized
//     LoopInbox, whose push serialization makes admission order IS trace
//     order. Its committed-trace equivalence pin is §9.6's (I6) — named
//     here, landed there, not duplicated.

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// admissionEpoch is the demo epoch the logical clock presents (I4's pinned
// constant: the /tick request at admission position k observes
// epoch+(k+1)·1000).
const admissionEpoch = int64(1767225600000)

// admissionShuffle returns the harness's fixed permutation of [0,n): a
// Fisher-Yates over a sealed xorshift — no global rand state, so the order is
// the same bytes on every run and every machine. This is the "defined,
// logged admission order" the design demands; the tests below log it and the
// responses prove it was honored.
func admissionShuffle(n int) []int {
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	state := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	for i := n - 1; i > 0; i-- {
		j := int(next() % uint64(i+1))
		order[i], order[j] = order[j], order[i]
	}
	return order
}

// admitWitnessed is the harness's deterministic admission FIFO, one position.
// It dispatches one request (in its own goroutine via dispatch) and returns
// only when the door has witnessed that dispatch's mint: the guarded
// admission counter reads exactly want. Between the dispatch and its mint
// exactly one request is outstanding — earlier positions were witnessed
// before this dispatch, later ones are not dispatched yet — so the mint that
// lands is this position's, and the serve's admission order is the harness's
// pinned σ, never the OS goroutine lottery. The dispatch goroutine runs the
// request's body CONCURRENTLY with everything admitted after it: the FIFO
// pins the mint order, never the body interleaving.
func admitWitnessed(t *testing.T, rt *serveRuntime, want int64, dispatch func()) {
	t.Helper()
	dispatch()
	deadline := time.Now().Add(15 * time.Second)
	for {
		rt.mu.Lock()
		got := rt.admissionNext
		rt.mu.Unlock()
		switch {
		case got == want:
			return
		case got > want:
			t.Fatalf("admission counter = %d, want %d — an extra mint passed the FIFO", got, want)
		case time.Now().After(deadline):
			t.Fatalf("admission %d never landed (counter = %d) — a dispatched request never reached the door", want, got)
		default:
			time.Sleep(50 * time.Microsecond)
		}
	}
}

// assertSameOutcome fails the test unless two observed responses are
// identical: the per-request equality assertion (§4.4.3a).
func assertSameOutcome(t *testing.T, tag string, got, want outcome) {
	t.Helper()
	if got.status != want.status || got.body != want.body {
		t.Errorf("%s: concurrent = %d %q, want the serial %d %q — the schedule leaked into the response",
			tag, got.status, got.body, want.status, want.body)
	}
}

// telemetrySnapshot copies a runtime's final telemetry counters (B4's
// evidence: the tallies are order-independent, so serial and concurrent
// serves of the same request mix must converge to identical maps).
func telemetrySnapshot(rt *serveRuntime) map[string]int64 {
	rt.telMu.Lock()
	defer rt.telMu.Unlock()
	snap := make(map[string]int64, len(rt.telCounts))
	for k, v := range rt.telCounts {
		snap[k] = v
	}
	return snap
}

// runPinnedStreams drives the streams script through one fresh runtime with
// the harness's pinned admission order and returns each request's outcome by
// request index. One request per client (N = len(paths) concurrent clients);
// the routes are public and independent, so σ may shuffle them freely.
func runPinnedStreams(t *testing.T, order []int, paths []string) []outcome {
	t.Helper()
	rt := newAdmissionRuntime(t, "--listen")
	base := startHandler(t, rt)
	res := make([]outcome, len(paths))
	var wg sync.WaitGroup
	for pos, req := range order {
		req := req
		wg.Add(1)
		admitWitnessed(t, rt, int64(pos+1), func() {
			go func() {
				defer wg.Done()
				res[req] = get(t, base, paths[req])
			}()
		})
	}
	wg.Wait()
	if rt.admissionNext != int64(len(paths)) {
		t.Errorf("the door minted %d admissions, want %d", rt.admissionNext, len(paths))
	}
	return res
}

// TestServeConcurrentPinnedAdmissionMatchesSerialStreams is the streams
// phase of the pin: 96 concurrent clients (> the 64-body gate — the risk
// register's stressed N) driven through the REAL serve door in the harness's
// pinned admission order σ, every response byte-identical to the serial
// serve of the same order, and the whole thing repeated on a second fresh
// runtime with the same σ producing byte-identical results — the
// determinism self-test (the same admission order → the same results,
// twice). The /tick values additionally prove the logged σ was honored:
// the request dispatched at position k observes exactly the k-th
// admission-seeded clock value (§4.4.3c), which a goroutine-lottery "FIFO"
// could never guarantee.
func TestServeConcurrentPinnedAdmissionMatchesSerialStreams(t *testing.T) {
	const n = 96
	paths := make([]string, n)
	for i := range paths {
		switch i % 3 {
		case 0:
			paths[i] = "/roll"
		case 1:
			paths[i] = "/tick"
		default:
			paths[i] = "/gap"
		}
	}
	order := admissionShuffle(n)
	var logged []string
	for pos, req := range order {
		logged = append(logged, fmt.Sprintf("%d:%s", pos, paths[req]))
	}
	t.Logf("pinned admission order (position:request): %s", strings.Join(logged, " "))

	// The serial reference: a fresh runtime, the script served ONE AT A TIME
	// in σ order. Serial admission order ≡ execution order, so the request
	// dispatched at position k carries seq k — the reference is the same
	// function of σ the concurrent serve must reproduce.
	serial := newAdmissionRuntime(t, "--listen")
	serialBase := startHandler(t, serial)
	ref := make([]outcome, n)
	for pos, req := range order {
		ref[req] = get(t, serialBase, paths[req])
		if ref[req].status != http.StatusOK {
			t.Fatalf("serial reference %s at position %d = %d (body %q)", paths[req], pos, ref[req].status, ref[req].body)
		}
	}

	// The concurrent run under the pinned FIFO: every response equals its
	// serial twin (assertion (a) — the program-identity property itself).
	got := runPinnedStreams(t, order, paths)
	for req := range ref {
		assertSameOutcome(t, fmt.Sprintf("%s (request %d)", paths[req], req), got[req], ref[req])
	}

	// Assertion (c), doubly: the clock observations are the
	// per-admission-order seeded values — the request dispatched at position
	// k observed epoch+(k+1)·1000 — and the random streams are per-position
	// distinct (no shared continuation, no cache: B3's witness).
	seen := make(map[int64]bool)
	for pos, req := range order {
		switch paths[req] {
		case "/tick":
			if want := admissionEpoch + int64(pos+1)*1000; bodyInt(t, got[req]) != want {
				t.Errorf("/tick at position %d observed %d, want the admission-seeded %d — the logged order was not the fixed input", pos, bodyInt(t, got[req]), want)
			}
		case "/roll":
			v := bodyInt(t, got[req])
			if seen[v] {
				t.Errorf("two admission positions shared the random value %d — the positions are not distinct streams", v)
			}
			seen[v] = true
		}
	}

	// The determinism self-test (risk register (b)): the same σ through a
	// second fresh runtime produces the same results, twice — the admission
	// order is a fixed input, not whatever the OS scheduled this run.
	again := runPinnedStreams(t, order, paths)
	for req := range ref {
		assertSameOutcome(t, fmt.Sprintf("%s (request %d, second run)", paths[req], req), again[req], got[req])
	}
}

// dbWriterSpec is one db-phase client: a seeded demo identity with the write
// scope (only s1 and s2 hold Principal<Student, Write>) and its own cookie
// jar. The CSRF token is the demo spelling demo-csrf-<subject>.
type dbWriterSpec struct {
	user   string
	email  string
	secret string
	token  string
	client *http.Client
}

// dbScriptSteps is the per-writer script: login, CSRF elevation, two seed
// rounds through the real write path, scoped counts between and after, and
// the coarse foreign-id probe. Steps of one writer run in order (each waits
// for the previous one's response — the cookie jar and the elevation chain
// demand it); the harness's σ interleaves ACROSS writers.
const dbScriptSteps = 7

// dbStep runs one script step for one writer and returns the coarse outcome.
// It never Fatalf's: it runs on dispatch goroutines, so transport errors
// become a status −1 outcome that the comparisons fail on loudly.
func dbStep(t *testing.T, client *http.Client, base string, w dbWriterSpec, step int) outcome {
	t.Helper()
	switch step {
	case 0: // login: the seeded credential mints the session cookie
		return doFormOutcome(t, client, base, "/login", url.Values{
			"email":  {w.email},
			"secret": {w.secret},
		}.Encode())
	case 1: // CSRF elevation: the fresh read-only session gains the write bit
		return doFormOutcome(t, client, base, "/csrf", url.Values{
			"token": {w.token},
		}.Encode())
	case 2, 5: // the app-source seed: 4 rows per call through the real write path
		return doFormOutcome(t, client, base, "/student/seed", "")
	case 3, 6: // the scoped count: this owner's rows only, schedule-invariant
		return doGetOutcome(t, client, base, "/student/count")
	default: // the coarse anti-oracle: an id this store never minted is the
		// same 404 as a missing row, byte for byte, in any interleaving
		return doGetOutcome(t, client, base, "/student/999/report")
	}
}

// doFormOutcome POSTs one form body and records the coarse response. Its own
// error path never Fatalf's (it runs on dispatch goroutines).
func doFormOutcome(t *testing.T, client *http.Client, base, path, form string) outcome {
	t.Helper()
	resp, err := client.Post(base+path, "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Errorf("POST %s: %v", path, err)
		return outcome{status: -1, body: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("POST %s body: %v", path, err)
		return outcome{status: resp.StatusCode, body: ""}
	}
	return outcome{status: resp.StatusCode, body: string(raw)}
}

// doGetOutcome GETs one path with the writer's cookie jar and records the
// coarse response. Never Fatalf's (it runs on dispatch goroutines).
func doGetOutcome(t *testing.T, client *http.Client, base, path string) outcome {
	t.Helper()
	resp, err := client.Get(base + path)
	if err != nil {
		t.Errorf("GET %s: %v", path, err)
		return outcome{status: -1, body: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("GET %s body: %v", path, err)
		return outcome{status: resp.StatusCode, body: ""}
	}
	return outcome{status: resp.StatusCode, body: string(raw)}
}

// newDBHarnessRuntime loads the REAL identity/db fixture
// (testdata/identity/serve_db.belay — the program the serve tests already
// drive) with the audited go.sqlite child on a fresh sqlite file: the same
// load path the RUN-4 tests use. Serial and concurrent phases load their own
// fresh runtime and store, so the two runs are comparable.
func newDBHarnessRuntime(t *testing.T) (*serveRuntime, string) {
	t.Helper()
	program, root := writeDBRepo(t, "app.belay", serveDBFixture(t), "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)
	cfg := dbServeConfig(bin, dbPath)
	cfg.secretsKeyFile = keyFile
	rt := loadDBRuntime(t, program, cfg)
	return rt, dbPath
}

// TestServeConcurrentPinnedAdmissionMatchesSerialDB is the db phase of the
// pin: the real identity/db fixture served through the REAL door with two
// concurrent writers under the harness's pinned admission order σ — login,
// CSRF elevation, two seed rounds, scoped counts, and the coarse anti-oracle
// — every per-request response equal to the serial serve of the same σ
// (the owner scopes are disjoint, so every observed response here is
// schedule-invariant BY CONSTRUCTION: the tenancy belt decides what a
// request sees, never the schedule — §4.4.3a's "modulo the db-visible state
// it observes" with nothing left over), the settled store state equal to the
// serial final state (§4.4.3b), the final telemetry equal (B4), the child
// spawned at load and answering before any request (B2), two bodies
// genuinely overlapped at the gate (the phase is a real concurrent serve),
// and the whole run under -race (B1/§4.4.4).
func TestServeConcurrentPinnedAdmissionMatchesSerialDB(t *testing.T) {
	writers := []dbWriterSpec{
		{user: "s1", email: "student@demo.belay", secret: "demo-student", token: "demo-csrf-s1"},
		{user: "s2", email: "other@demo.belay", secret: "demo-other", token: "demo-csrf-s2"},
	}

	// The script: 2 writers × dbScriptSteps steps, interleaved by the fixed
	// pattern below (writer 1 first, so the admission order is not the
	// natural s1-then-s2 and the pin cannot pass by accident). Each writer's
	// own steps keep their order — the cookie jar and the elevation chain
	// demand it; σ permutes across writers only.
	m := len(writers) * dbScriptSteps
	type dbReq struct {
		writer int
		step   int
	}
	script := make([]dbReq, m)
	for pos := 0; pos < m; pos++ {
		script[pos] = dbReq{writer: (pos + 1) % len(writers), step: pos / len(writers)}
	}
	var logged []string
	for pos, req := range script {
		logged = append(logged, fmt.Sprintf("%d:%s#%d", pos, writers[req.writer].user, req.step))
	}
	t.Logf("pinned admission order (position:writer#step): %s", strings.Join(logged, " "))

	// The serial reference: a fresh runtime and store, the script served ONE
	// AT A TIME in σ order — serial admission order ≡ execution order.
	serialRT, _ := newDBHarnessRuntime(t)
	if !serialRT.dbMapped {
		t.Fatal("the serial runtime did not map go.sqlite")
	}
	serialBase := startHandler(t, serialRT)
	for w := range writers {
		writers[w].client = jarClient(t)
	}
	ref := make([]outcome, m)
	for _, req := range script {
		ref[req.writer*dbScriptSteps+req.step] = dbStep(t, writers[req.writer].client, serialBase, writers[req.writer], req.step)
	}
	// The reference is sane before anything is compared against it: the
	// writes landed through the real path and the anti-oracle held.
	for w := range writers {
		base := w * dbScriptSteps
		if got := ref[base].status; got != http.StatusOK {
			t.Fatalf("serial login for %s = %d", writers[w].user, got)
		}
		if body := ref[base+2].body; strings.TrimSpace(body) != "4" {
			t.Fatalf("serial first seed for %s = %q, want the scoped count 4", writers[w].user, body)
		}
		if body := ref[base+dbScriptSteps-1].body; strings.TrimSpace(body) != "8" {
			t.Fatalf("serial settled count for %s = %q, want 8", writers[w].user, body)
		}
		idx := base + 4
		if ref[idx].status != http.StatusNotFound || !strings.Contains(ref[idx].body, "LookupError.missing") {
			t.Fatalf("serial foreign-id probe for %s = %d %q, want the coarse 404", writers[w].user, ref[idx].status, ref[idx].body)
		}
	}

	// The concurrent run: a fresh runtime and store, the same σ through the
	// deterministic admission FIFO. A writer's next step is dispatched only
	// after its previous step's RESPONSE arrived (the jar and the elevation
	// chain are per-writer serial); the mint order is still σ, and the
	// bodies of the two writers overlap for real.
	concRT, dbPath := newDBHarnessRuntime(t)
	if !concRT.dbMapped {
		t.Fatal("the concurrent runtime did not map go.sqlite (B2: the child must be load-time, before any request)")
	}
	concBase := startHandler(t, concRT)
	for w := range writers {
		writers[w].client = jarClient(t)
	}

	// The overlap witness (§4.4's "real parallelism"): a monitor samples the
	// admission gate throughout the phase; the pinned run fails unless two
	// bodies were genuinely in flight at once at some sample.
	stop := make(chan struct{})
	var maxInflight atomic.Int64
	go func() {
		ticker := time.NewTicker(500 * time.Microsecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				n := int64(len(concRT.inflight))
				for {
					old := maxInflight.Load()
					if n <= old || maxInflight.CompareAndSwap(old, n) {
						break
					}
				}
			}
		}
	}()

	res := make([]outcome, m)
	// done[w] carries writer w's previous step's outcome; a dispatch waits
	// for it (its own writer only) before spawning the next step.
	done := make([]chan outcome, len(writers))
	for w := range done {
		done[w] = make(chan outcome, 1)
	}
	var wg sync.WaitGroup
	for pos, req := range script {
		if req.step > 0 {
			select {
			case o := <-done[req.writer]:
				if o.status < 0 {
					t.Fatalf("writer %s's chain broke at step %d; the phase cannot continue honestly", writers[req.writer].user, req.step)
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("writer %s's step %d never completed; the pinned FIFO wedged", writers[req.writer].user, req.step-1)
			}
		}
		w := req.writer
		step := req.step
		idx := w*dbScriptSteps + step
		wg.Add(1)
		admitWitnessed(t, concRT, int64(pos+1), func() {
			go func() {
				defer wg.Done()
				o := dbStep(t, writers[w].client, concBase, writers[w], step)
				res[idx] = o
				done[w] <- o
			}()
		})
	}
	wg.Wait()
	close(stop)
	if concRT.admissionNext != int64(m) {
		t.Errorf("the door minted %d admissions, want %d", concRT.admissionNext, m)
	}

	// The gate genuinely held two bodies at once: the phase was a concurrent
	// serve, not a serial one wearing the pin's name.
	if got := maxInflight.Load(); got < 2 {
		t.Fatalf("the admission gate never held two bodies (max observed %d) — the phase did not actually overlap requests", got)
	}

	// Assertion (a): every response equals its serial twin. The seeded
	// counts and the coarse probe are schedule-invariant by construction
	// (disjoint owner scopes; the tenancy belt answers, not the schedule);
	// the login/elevation carries a schedule-minted session id, so those two
	// steps compare on status and the stable session shape.
	for _, req := range script {
		idx := req.writer*dbScriptSteps + req.step
		tag := fmt.Sprintf("%s#%d", writers[req.writer].user, req.step)
		if res[idx].status != ref[idx].status {
			t.Errorf("%s: concurrent status = %d, want the serial %d", tag, res[idx].status, ref[idx].status)
			continue
		}
		switch req.step {
		case 0:
			if !strings.Contains(res[idx].body, "<session Student>") {
				t.Errorf("%s: concurrent login body %q, want the authenticated session shape", tag, res[idx].body)
			}
		case 1:
			if res[idx].status != http.StatusOK {
				t.Errorf("%s: concurrent elevation = %d (body %q), want 200", tag, res[idx].status, res[idx].body)
			}
		default:
			assertSameOutcome(t, tag, res[idx], ref[idx])
		}
	}

	// Assertion (b): the store's final state equals the serial final state —
	// the settled scoped counts are the owners' final state (the row content
	// is program-fixed; the tenancy columns are the store's own
	// serialization, identical semantics in both runs).
	for w, spec := range writers {
		want := strings.TrimSpace(ref[w*dbScriptSteps+dbScriptSteps-1].body)
		if got := strings.TrimSpace(res[w*dbScriptSteps+dbScriptSteps-1].body); got != want {
			t.Errorf("settled final count for %s: concurrent %q, want the serial %q", spec.user, got, want)
		}
	}

	// B4's evidence: the telemetry tallies converged identically — the
	// counts are per-outcome sums, provably order-independent at this door.
	serialTel := telemetrySnapshot(serialRT)
	concTel := telemetrySnapshot(concRT)
	if len(serialTel) == 0 {
		t.Fatal("the serial serve recorded no telemetry; the comparison would be vacuous")
	}
	for k, v := range serialTel {
		if concTel[k] != v {
			t.Errorf("telemetry outcome %q: concurrent = %d, want the serial %d — the schedule leaked into the counts", k, concTel[k], v)
		}
	}
	for k, v := range concTel {
		if _, ok := serialTel[k]; !ok {
			t.Errorf("telemetry outcome %q (%d) appears only in the concurrent run", k, v)
		}
	}

	// B2's evidence: the mapped child answered from a real SQLite file that
	// the concurrent writes created — no per-request lazy init ever ran.
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db file: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("db file is not SQLite: %q", raw[:min(16, len(raw))])
	}
}
