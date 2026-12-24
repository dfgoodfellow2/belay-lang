package main

// The I2 cutover's door pins (design-concurrency §9.2 + the §9.9 resolution).
// Since this cutover the serve runs route bodies CONCURRENTLY, bounded by the
// serveMaxInFlight admission gate, with rt.mu narrowed to the adapter's shared
// maps and the preflight. These tests pin the three behaviors the cutover must
// not break: the gate saturates at exactly 64 held slots and a queued request
// waits there (release → proceeds); 65 concurrent requests all complete and
// the gate drains; the login budget's check-then-update records failures
// correctly under concurrent attempts; and a pure fixture produces identical
// per-request responses serial and concurrent — the small local form of the
// §4.3 program-identity pin. The race detector witnesses the whole file.

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/interp"
)

// concurrencyProgram is the pure fixture: public routes whose responses
// derive only from the request itself (parameter binding and a constant
// return). No capability is bound — db is identity-bound (R7) and the
// fixture avoids every census cell (fs, audit, chans/regions, timeLast,
// ScratchDB, principalNext are I3/I4's; clock/random are I4's) — so every
// response is schedule-invariant today.
const concurrencyProgram = `role Student

route GET /echo/:id public
  (id: Int) -> Int
{
  id
}
`

// newConcurrencyRuntime loads concurrencyProgram with the requested grants.
func newConcurrencyRuntime(t *testing.T, grants ...string) *serveRuntime {
	return newConcurrencyRuntimeCfg(t, nil, grants...)
}

// newConcurrencyRuntimeCfg is newConcurrencyRuntime with a config hook, so the
// I6 flag tests pass --max-in-flight values through the exact same door
// (loadServe) the CLI's parsed flags land in.
func newConcurrencyRuntimeCfg(t *testing.T, mutate func(*serveConfig), grants ...string) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "concurrency.belay", concurrencyProgram, grants...)
	var out, errText bytes.Buffer
	cfg := serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}
	if mutate != nil {
		mutate(&cfg)
	}
	rt, code := loadServe(oneSourceFile(path), path, cfg, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

// type outcome is one request's observed response.
type outcome struct {
	status int
	body   string
}

// get issues one GET and records the coarse response. It uses its own client
// so concurrent goroutines never share connection state.
func get(t *testing.T, base, path string) outcome {
	t.Helper()
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(base + path)
	if err != nil {
		t.Errorf("GET %s: %v", path, err)
		return outcome{}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("GET %s body: %v", path, err)
		return outcome{}
	}
	return outcome{status: resp.StatusCode, body: string(body)}
}

// TestServeInFlightGateHoldsAt64AndAdmitsOnRelease is the gate-saturation pin.
// All serveMaxInFlight slots are held; a request whose body would run WAITS at
// the admission gate (it must not fail, complete, or fall through unbounded).
// Releasing one slot admits exactly the queued request.
func TestServeInFlightGateHoldsAt64AndAdmitsOnRelease(t *testing.T) {
	rt := newConcurrencyRuntime(t, "--listen")
	base := startHandler(t, rt)

	// Hold every admission slot. The gate's capacity IS the named constant:
	// exactly serveMaxInFlight tokens, no more.
	for i := 0; i < serveMaxInFlight; i++ {
		rt.inflight <- struct{}{}
	}
	select {
	case rt.inflight <- struct{}{}:
		t.Fatalf("gate admitted slot %d; the capacity is not serveMaxInFlight=%d", serveMaxInFlight+1, serveMaxInFlight)
	default:
	}

	done := make(chan outcome, 1)
	go func() {
		resp, err := http.Get(base + "/echo/1")
		if err != nil {
			done <- outcome{}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		done <- outcome{status: resp.StatusCode, body: string(b)}
	}()

	// While every slot is held, the queued request does not complete.
	select {
	case o := <-done:
		t.Fatalf("a request completed while all %d slots were held (status %d body %q) — the serve is not bounded", serveMaxInFlight, o.status, o.body)
	case <-time.After(250 * time.Millisecond):
	}

	// Release one slot: the queued request proceeds through the door.
	<-rt.inflight
	select {
	case o := <-done:
		if o.status != http.StatusOK {
			t.Fatalf("released request = %d, want 200 (body %q)", o.status, o.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a released slot did not admit the queued request")
	}
}

// TestServeInFlightGateDrainsSixtyFive pins the bound's honesty under load:
// serveMaxInFlight+1 concurrent requests through the real door all complete
// with identical responses, and when they do, every admission token has been
// released — the gate drained, nothing leaked.
func TestServeInFlightGateDrainsSixtyFive(t *testing.T) {
	rt := newConcurrencyRuntime(t, "--listen")
	base := startHandler(t, rt)

	// The reference response, taken serially first.
	ref := get(t, base, "/echo/1")
	if ref.status != http.StatusOK {
		t.Fatalf("serial /echo/1 = %d, want 200 (body %q)", ref.status, ref.body)
	}

	const n = serveMaxInFlight + 1
	results := make([]outcome, n)
	var start sync.WaitGroup
	start.Add(n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			start.Done()
			start.Wait()
			results[i] = get(t, base, "/echo/1")
		}(i)
	}
	wg.Wait()

	for i, r := range results {
		if r.status != ref.status || r.body != ref.body {
			t.Fatalf("concurrent request %d = %d %q, want the serial %d %q", i, r.status, r.body, ref.status, ref.body)
		}
	}
	if len(rt.inflight) != 0 {
		t.Fatalf("the gate leaked tokens: %d still held after %d requests drained", len(rt.inflight), n)
	}
}

// TestServeLoginBudgetUnderConcurrency is the budget pin under the cutover:
// concurrent wrong-credential logins from one client trip the budget, and the
// check-then-update under rt.mu records EXACTLY the saturated count — no lost
// update, no over-count. Every attempt sees the same uniform coarse 401, the
// operator log names the trip, and the correct credential afterward is
// refused with byte-identical treatment (no oracle).
func TestServeLoginBudgetUnderConcurrency(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	var log bytes.Buffer
	rt.log = &log
	base := startHandler(t, rt)

	const n = serveLoginAttemptBudget + 10
	results := make([]outcome, n)
	var start sync.WaitGroup
	start.Add(n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			start.Done()
			start.Wait()
			client := &http.Client{Timeout: 15 * time.Second}
			resp, err := client.PostForm(base+"/login", url.Values{
				"email":  {"student@demo.belay"},
				"secret": {"wrong"},
			})
			if err != nil {
				t.Errorf("wrong login %d: %v", i, err)
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Errorf("read wrong login %d body: %v", i, err)
				return
			}
			results[i] = outcome{status: resp.StatusCode, body: string(body)}
		}(i)
	}
	wg.Wait()

	for i, r := range results {
		if r.status != http.StatusUnauthorized {
			t.Fatalf("wrong login %d = %d, want the uniform 401 (body %q)", i, r.status, r.body)
		}
		if !strings.Contains(r.body, "AuthError.denied") {
			t.Fatalf("wrong login %d body = %q, want the coarse denied outcome", i, r.body)
		}
	}

	// The counter recorded exactly the budget: saturated, never lost, never
	// over-counted — the check-then-update under rt.mu held.
	rt.mu.Lock()
	failures := 0
	if e := rt.loginFail["127.0.0.1"]; e != nil {
		failures = e.failures
	}
	rt.mu.Unlock()
	if failures != serveLoginAttemptBudget {
		t.Fatalf("recorded failures = %d, want exactly %d (a lost or duplicated update)", failures, serveLoginAttemptBudget)
	}

	// The budget is now deterministically spent, so ONE more wrong attempt
	// trips it: the operator log names the trip, and the uniform 401 follows
	// (the concurrent wave may already have tripped it — schedule-dependent
	// and honest either way, since pre-trip and post-trip refusals are the
	// same bytes by design).
	o := postLogin(t, base, "student@demo.belay", "wrong")
	if o.status != http.StatusUnauthorized {
		t.Fatalf("post-wave wrong login = %d, want the uniform 401 (body %q)", o.status, o.body)
	}
	want := "login attempt budget " + strconv.Itoa(serveLoginAttemptBudget)
	if !strings.Contains(log.String(), want) {
		t.Fatalf("operator log does not name the budget %q: %q", want, log.String())
	}

	// The budget tripped: a correct credential is the SAME uniform 401, no
	// cookie, byte-identical to a wrong credential (no oracle).
	correct := postLogin(t, base, "student@demo.belay", "demo-student")
	if correct.status != http.StatusUnauthorized {
		t.Fatalf("over-budget correct login = %d, want the uniform 401 (body %q)", correct.status, correct.body)
	}
	if correct.body != o.body {
		t.Fatalf("over-budget body = %q, wrong-credential body = %q (an oracle)", correct.body, o.body)
	}
}

// postLogin posts one credential pair as a URL-encoded form and records the
// coarse response. Its own client, so concurrent goroutines never share
// connection state.
func postLogin(t *testing.T, base, email, secret string) outcome {
	t.Helper()
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.PostForm(base+"/login", url.Values{
		"email":  {email},
		"secret": {secret},
	})
	if err != nil {
		t.Errorf("POST /login: %v", err)
		return outcome{}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("read login body: %v", err)
		return outcome{}
	}
	return outcome{status: resp.StatusCode, body: string(body)}
}

// TestServeConcurrentMatchesSerialOnPureFixture is the small local form of
// the §4.3 program-identity pin: the same requests driven serially and
// concurrently produce IDENTICAL per-request responses. The fixture is pure —
// every response derives from the seeded store and the request itself — so
// the schedule must not be observable in any response byte.
func TestServeConcurrentMatchesSerialOnPureFixture(t *testing.T) {
	paths := []string{"/echo/1", "/nope"}

	// The serial reference: one fresh runtime, the same requests in order.
	serial := newConcurrencyRuntime(t, "--listen")
	serialBase := startHandler(t, serial)
	ref := make(map[string]outcome, len(paths))
	for _, p := range paths {
		o := get(t, serialBase, p)
		ref[p] = o
	}
	if ref["/echo/1"].status != http.StatusOK {
		t.Fatalf("serial /echo/1 = %d, want 200 (body %q)", ref["/echo/1"].status, ref["/echo/1"].body)
	}
	if ref["/nope"].status != http.StatusNotFound {
		t.Fatalf("serial /nope = %d, want 404 (body %q)", ref["/nope"].status, ref["/nope"].body)
	}

	// The concurrent run: a fresh runtime, each request its own goroutine and
	// client, repeats interleaved so admission order never equals request
	// order. Every response must equal the serial response for its path.
	concurrent := newConcurrencyRuntime(t, "--listen")
	base := startHandler(t, concurrent)
	const repeats = 12
	type record struct {
		path string
		o    outcome
	}
	var mu sync.Mutex
	var got []record
	var start sync.WaitGroup
	start.Add(repeats * len(paths))
	var wg sync.WaitGroup
	for r := 0; r < repeats; r++ {
		for _, p := range paths {
			wg.Add(1)
			go func(p string, r int) {
				defer wg.Done()
				start.Done()
				start.Wait()
				o := get(t, base, p)
				mu.Lock()
				got = append(got, record{path: p, o: o})
				mu.Unlock()
			}(p, r)
		}
	}
	wg.Wait()
	if len(got) != repeats*len(paths) {
		t.Fatalf("collected %d responses, want %d", len(got), repeats*len(paths))
	}
	for _, rec := range got {
		want := ref[rec.path]
		if rec.o.status != want.status || rec.o.body != want.body {
			t.Errorf("concurrent %s = %d %q, want the serial %d %q — the schedule leaked into the response",
				rec.path, rec.o.status, rec.o.body, want.status, want.body)
		}
	}
}
