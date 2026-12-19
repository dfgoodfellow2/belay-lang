package interp

import (
	"io"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// SE-1 layers 1–5 at the interpreter: determinism at both the store and run
// layers, the run door refusing at every entry point, the anti-oracle belt at
// every render boundary, the declared-sink flow into identity.verify, and the
// runtime half of the undeclared-name refusal.

// secretsWorld is the common fixture world: two declared secret names (so an
// undeclared citation has a did-you-mean candidate) and the print capability
// the belt tests route the secret through.
const secretsWorld = `world local {
  deployment: local
  secrets: "student_key"
  secrets: "other_key"
  capability PrintCapability: Print
}
`

// doorWorld is the door-fixture world: two declared names the test store can
// partially provision, plus the DbRead capability the runloop variant binds
// and the print capability the door-before-body probe uses.
const doorWorld = `world local {
  deployment: local
  secrets: "stripe_api_key"
  secrets: "session_key"
  capability DbCapability: DbRead
  capability PrintCapability: Print
}
`

// sinkWorld declares only what the sink flow needs: one secret and the
// Identity capability whose verify is the declared sink.
const sinkWorld = `world local {
  deployment: local
  secrets: "student_key"
  capability IdentityCapability: Identity
}
`

// tableStore is a test SecretStore over an explicit table; a name absent from
// the table is a store miss (the human never provisioned it).
type tableStore struct{ values map[string]string }

func (s tableStore) Lookup(name string) (string, bool) {
	v, ok := s.values[name]
	return v, ok
}

// loadWorld parses and loads src bound to the named capability world.
func loadWorld(t *testing.T, src, world string) *Program {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prog, lerr := LoadInWorld([]byte(src), f, world)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	return prog
}

// runInWorldStore loads and runs src in the named world with a gym bound to
// that world, installing store as the secret store (nil keeps the gym's
// scripted default). It returns the run's stdout, final value, and error.
func runInWorldStore(t *testing.T, src, world string, seed int64, store SecretStore) (string, Value, *belayerr.Err) {
	t.Helper()
	prog := loadWorld(t, src, world)
	var buf strings.Builder
	gym := NewGymInWorld(seed, &buf, world)
	if store != nil {
		gym.SetSecrets(store)
	}
	in := New(prog, gym, Options{})
	v, rerr := in.RunEntry()
	return buf.String(), v, rerr
}

// TestSecretsDeterministicAtBothLayers pins determinism at both layers the
// belt spans: (a) the store — a scripted lookup resolves a declared name to
// `fake-<name>-seed<N>`, byte-identical across lookups and across whole
// ScriptedSecrets instances with the same seed, and different under a
// different seed; (b) the run — two RunEntry runs of the same program with the
// same seed are byte-identical on stdout, and both outputs show
// `secret(student_key)`: the belt's redaction is the guarantee, so the
// provisioned value NEVER reaches stdout — that is the run working, not
// failing.
func TestSecretsDeterministicAtBothLayers(t *testing.T) {
	// (a) store layer: same seed → same value, stable across instances.
	a, okA := ScriptedSecrets(7).Lookup("student_key")
	b, okB := ScriptedSecrets(7).Lookup("student_key")
	if !okA || !okB {
		t.Fatalf("scripted lookup ok = %v/%v, want true/true", okA, okB)
	}
	if a != b {
		t.Fatalf("same seed resolved %q and %q, want byte-identical values", a, b)
	}
	if a != "fake-student_key-seed7" {
		t.Fatalf("scripted value = %q, want fake-student_key-seed7", a)
	}
	// A different seed resolves differently: replay discipline covers secrets.
	if c, _ := ScriptedSecrets(8).Lookup("student_key"); c == a {
		t.Fatalf("different seed resolved %q, want a different value than %q", c, a)
	}
	// Every declared name is provisioned by the gym tier, not only some.
	for _, name := range []string{"student_key", "other_key", "anything"} {
		if _, ok := ScriptedSecrets(1).Lookup(name); !ok {
			t.Fatalf("scripted store refused %q, want every name provisioned", name)
		}
	}

	// (b) run layer: two runs of the same program agree byte for byte, and
	// the belt redacts in the run output.
	src := secretsWorld + `
fn main(out: PrintCapability) -> Secret<String>
{
  let _ = out.print(secrets.student_key)
  secrets.student_key
}
`
	out1, v, err1 := runInWorldStore(t, src, "local", 1, nil)
	out2, _, err2 := runInWorldStore(t, src, "local", 1, nil)
	if err1 != nil || err2 != nil {
		t.Fatalf("runs = %v / %v, want clean", err1, err2)
	}
	if out1 == "" || out1 != out2 {
		t.Fatalf("runs diverged:\n%q\n%q", out1, out2)
	}
	if !strings.Contains(out1, "secret(student_key)") {
		t.Fatalf("output = %q, want the redacted secret(name) spelling", out1)
	}
	if strings.Contains(out1, "fake-student_key-seed1") {
		t.Fatalf("output = %q, leaked the provisioned value", out1)
	}
	if got := Render(v); got != "secret(student_key)" {
		t.Fatalf("final value rendered %q, want secret(student_key)", got)
	}
}

// TestSecretDoorRefusesAtEveryEntry pins the run door at all three entry
// points: a declared secret the store cannot provision refuses with
// E_SECRET_MISSING, naming the human repair (`belay secrets set <name>`),
// BEFORE any body runs — the run never discovers the gap mid-body.
func TestSecretDoorRefusesAtEveryEntry(t *testing.T) {
	entrySrc := doorWorld + `
fn main() -> Secret<String>
{
  secrets.stripe_api_key
}
`

	// RunEntry: a partial store (stripe_api_key provisioned, session_key not)
	// refuses the missing one by name, with the repair hint.
	_, _, err := runInWorldStore(t, entrySrc, "local", 1, tableStore{values: map[string]string{"stripe_api_key": "sk-1"}})
	if err == nil || err.Code != belayerr.ESecretMissing {
		t.Fatalf("partial store RunEntry = %v, want E_SECRET_MISSING", err)
	}
	if !strings.Contains(err.Msg, "session_key") {
		t.Errorf("message = %q, want it to name the missing secret", err.Msg)
	}
	hinted := false
	for _, h := range err.Hints {
		if strings.Contains(h, "belay secrets set session_key") {
			hinted = true
		}
	}
	if !hinted {
		t.Errorf("hints %v, want the `belay secrets set session_key` repair hint", err.Hints)
	}

	// Fail-closed: an explicitly nil store refuses too — without a store NO
	// declared name has a provisioned value. The helper keeps the scripted
	// default on a nil argument, so this case sets nil through the gym.
	dprog := loadWorld(t, entrySrc, "local")
	dgym := NewGymInWorld(1, io.Discard, "local")
	dgym.SetSecrets(nil)
	if _, err := New(dprog, dgym, Options{}).RunEntry(); err == nil || err.Code != belayerr.ESecretMissing {
		t.Fatalf("nil-store RunEntry = %v, want E_SECRET_MISSING", err)
	}

	// The door is admission, not resolution: it runs before ANY body effect,
	// so a body whose print precedes the citation never prints.
	outOfOrder := doorWorld + `
fn main(out: PrintCapability) -> Secret<String>
{
  let _ = out.print("door ran after this")
  secrets.stripe_api_key
}
`
	out3, _, err3 := runInWorldStore(t, outOfOrder, "local", 1, tableStore{values: nil})
	if err3 == nil || err3.Code != belayerr.ESecretMissing {
		t.Fatalf("empty store run = %v, want E_SECRET_MISSING", err3)
	}
	if out3 != "" {
		t.Errorf("body effect observed (%q) before the door refused", out3)
	}

	// RunRouteAuth: a route body is a fn body, so the same admission rule
	// holds before the route handler runs.
	routeSrc := doorWorld + `
route GET /home public (n: Int) -> Int
{
  n
}
`
	rprog := loadWorld(t, routeSrc, "local")
	var rbuf strings.Builder
	rgym := NewGymInWorld(1, &rbuf, "local")
	rgym.SetSecrets(tableStore{values: nil})
	rin := New(rprog, rgym, Options{})
	_, rerr := rin.RunRouteAuth("GET", "/home", map[string]string{"n": "1"}, nil)
	if rerr == nil || rerr.Code != belayerr.ESecretMissing {
		t.Fatalf("RunRouteAuth door = %v, want E_SECRET_MISSING", rerr)
	}

	// RunLoop: a runloop handler body is a body like any other. The door
	// runs before runloopInit, so the refusal arrives even with no events.
	loopSrc := doorWorld + `
enum OrderMsg
{
  Placed(p: Int)
}

type OrderDesk
{
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn open(p: Int) -> Int
{
  p
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open(p)
}
`
	lprog := loadWorld(t, loopSrc, "local")
	var lbuf strings.Builder
	lgym := NewGymInWorld(1, &lbuf, "local")
	lgym.SetSecrets(tableStore{values: nil})
	lin := New(lprog, lgym, Options{})
	_, lerr := lin.RunLoop(lprog, lprog.Runloops[0], nil)
	if lerr == nil {
		t.Fatal("RunLoop door = nil, want E_SECRET_MISSING")
	}
	serr, ok := lerr.(*belayerr.Err)
	if !ok {
		t.Fatalf("RunLoop error type = %T, want *belayerr.Err", lerr)
	}
	if serr.Code != belayerr.ESecretMissing {
		t.Fatalf("RunLoop door code = %s, want E_SECRET_MISSING", serr.Code)
	}
	if !strings.Contains(serr.Msg, "stripe_api_key") {
		t.Errorf("message = %q, want it to name the missing secret", serr.Msg)
	}
}

// TestSecretRenderNeverShowsValue pins the belt's core render contract
// directly, at the value boundary: a SecretValue renders — text and JSON —
// as `secret(<name>)`, and neither render path can surface the provisioned
// value.
func TestSecretRenderNeverShowsValue(t *testing.T) {
	sv := SecretValue{Name: "x", value: "hunter2"}
	if got := Render(sv); got != "secret(x)" {
		t.Fatalf("Render = %q, want secret(x)", got)
	}
	if strings.Contains(Render(sv), "hunter2") {
		t.Fatal("Render leaked the provisioned value")
	}
	if got := RenderJSON(sv); got != `"secret(x)"` {
		t.Fatalf("RenderJSON = %q, want the redacted JSON string", got)
	}
	if strings.Contains(RenderJSON(sv), "hunter2") {
		t.Fatal("RenderJSON leaked the provisioned value")
	}
}

// TestSecretSinkIdentityVerify pins the one legitimate flow: the provisioned
// value leaves the SecretValue ONLY through the declared sink — the
// credential index of identity.verify — and the run then behaves as if the
// human's real credential had been passed by hand.
func TestSecretSinkIdentityVerify(t *testing.T) {
	src := `role Student

` + sinkWorld + `
fn main(identity: IdentityCapability) -> Result<Principal<Student>, AuthError>
{
  identity.verify("student@demo.belay", secrets.student_key)
}
`
	// The store provisions the declared name with the seeded demo
	// credential, so verify resolves the pair (gym verify, identity.go).
	_, v, err := runInWorldStore(t, src, "local", 1, tableStore{values: map[string]string{"student_key": "demo-student"}})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if v == nil {
		t.Fatal("run returned no value, want the verify Result")
	}
	cse, payload := resultOf(t, v)
	if cse != "ok" {
		t.Fatalf("verify resolved %q, want ok (the provisioned credential is the demo pair)", cse)
	}
	p, ok := payload.(PrincipalValue)
	if !ok {
		t.Fatalf("ok payload = %T, want PrincipalValue", payload)
	}
	if p.Role != "Student" {
		t.Fatalf("principal role = %q, want Student", p.Role)
	}

	// Control: a provisioned but WRONG credential is the denied VALUE
	// (rule 10), which is exactly what a hand-typed wrong secret would
	// produce — the sink flow changes nothing about verify's contract.
	_, v2, err2 := runInWorldStore(t, src, "local", 1, tableStore{values: map[string]string{"student_key": "demo-wrong"}})
	if err2 != nil {
		t.Fatalf("wrong-credential run: %v", err2)
	}
	cse2, payload2 := resultOf(t, v2)
	if cse2 != "err" {
		t.Fatalf("wrong-credential verify = %q, want the denied value", cse2)
	}
	ae, ok := payload2.(EnumValue)
	if !ok || ae.Case != "denied" {
		t.Fatalf("error payload = %v, want AuthError.denied", payload2)
	}
}

// TestSecretUndeclaredRuntime pins the runtime half of the undeclared-name
// rule (defense in depth: the checker refuses first, the runtime repeats it):
// a citation outside the world's declared list is E_SECRET_UNDECLARED with a
// did-you-mean over the declared names — `other` is a prefix of `other_key`,
// so the hint fires — plus the full declared list.
func TestSecretUndeclaredRuntime(t *testing.T) {
	src := secretsWorld + `
fn main() -> Secret<String>
{
  secrets.other
}
`
	_, _, err := runInWorldStore(t, src, "local", 1, nil)
	if err == nil || err.Code != belayerr.ESecretUndeclared {
		t.Fatalf("undeclared citation = %v, want E_SECRET_UNDECLARED", err)
	}
	if !strings.Contains(err.Msg, "other") {
		t.Errorf("message = %q, want it to name the cited secret", err.Msg)
	}
	dym := false
	declared := false
	for _, h := range err.Hints {
		if strings.Contains(h, "did you mean `other_key`?") {
			dym = true
		}
		if strings.Contains(h, "declared secrets:") {
			declared = true
		}
	}
	if !dym {
		t.Errorf("hints %v, want the did-you-mean over other_key (prefix match)", err.Hints)
	}
	if !declared {
		t.Errorf("hints %v, want the declared-secrets listing", err.Hints)
	}
}

// TestSecretBeltAtBoundaries pins the belt where values leave a run: a secret
// routed through print and through a route's return (the JSON boundary)
// shows `secret(<name>)` in both paths, never the provisioned value.
func TestSecretBeltAtBoundaries(t *testing.T) {
	src := secretsWorld + `
fn main(out: PrintCapability) -> Secret<String>
{
  let _ = out.print(secrets.student_key)
  secrets.student_key
}

route GET /home public (n: Int) -> Secret<String>
{
  secrets.student_key
}
`
	// A deliberately recognizable store value: if any boundary leaks, the
	// marker shows up in the output. Every declared name is provisioned —
	// the door is not under test here, the belt is.
	store := tableStore{values: map[string]string{
		"student_key": "hushhush-marker-value",
		"other_key":   "also-hushhush",
	}}
	out, v, err := runInWorldStore(t, src, "local", 1, store)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out, "secret(student_key)") {
		t.Fatalf("print path = %q, want the redacted secret(name) spelling", out)
	}
	if got := Render(v); got != "secret(student_key)" {
		t.Fatalf("return path rendered %q, want secret(student_key)", got)
	}
	if got := RenderJSON(v); got != `"secret(student_key)"` {
		t.Fatalf("JSON return rendered %q, want the redacted JSON string", got)
	}
	for _, got := range []string{out, Render(v), RenderJSON(v)} {
		if strings.Contains(got, "hushhush-marker-value") {
			t.Fatalf("boundary leaked the provisioned value: %q", got)
		}
	}

	// The route boundary: the returned secret rides out of a declared route
	// with the same redaction.
	prog := loadWorld(t, src, "local")
	var rbuf strings.Builder
	rgym := NewGymInWorld(1, &rbuf, "local")
	rgym.SetSecrets(store)
	rin := New(prog, rgym, Options{})
	rv, rerr := rin.RunRouteAuth("GET", "/home", map[string]string{"n": "1"}, nil)
	if rerr != nil {
		t.Fatalf("route run: %v", rerr)
	}
	if got := Render(rv); got != "secret(student_key)" {
		t.Fatalf("route return rendered %q, want secret(student_key)", got)
	}
	if got := RenderJSON(rv); got != `"secret(student_key)"` {
		t.Fatalf("route JSON return rendered %q, want the redacted JSON string", got)
	}
	if strings.Contains(Render(rv)+RenderJSON(rv)+rbuf.String(), "hushhush-marker-value") ||
		strings.Contains(Render(rv)+RenderJSON(rv)+rbuf.String(), "also-hushhush") {
		t.Fatal("route boundary leaked the provisioned value")
	}
}
