package main

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// MF-2/D-MF-6: the multi-file pins. Each case is a project the checker
// accepts, executed through the real doors. They are the committed form of the
// self-qualified claim that was manual verification before this arc.

// writeProject lays out several .belay files in one temporary directory. Each
// body may declare its own module header; when it does not, writeProject adds
// the basename header via withModuleHeader.
func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(withModuleHeader(name, content)), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return dir
}

// writeProjectRepo is writeProject inside a fake repository whose human-owned
// .belay-policy grants the requested flags. Serve resolves the policy upward
// from the source, exactly as a deployment does.
func writeProjectRepo(t *testing.T, files map[string]string, grants ...string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	var policy strings.Builder
	policy.WriteString("# .belay-policy — human-owned (multi-file test fixture)\n")
	for _, grant := range grants {
		policy.WriteString("grant " + grant + "\n")
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-policy"), []byte(policy.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(src, name)
		if err := os.WriteFile(path, []byte(withModuleHeader(name, content)), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return src
}

const selfQualifiedProgram = `module selfq exposing (main)

fn double(n: Int) -> Int
{
  n + n
}

fn main() -> Int
{
  selfq.double(21)
}
`

// TestSelfQualifiedRunAndBuild pins the claim that was manual verification: a
// module may qualify a call to its own fn, and that program runs and builds.
func TestSelfQualifiedRunAndBuild(t *testing.T) {
	requireCCCLI(t)
	dir := writeProject(t, map[string]string{"selfq.belay": selfQualifiedProgram})
	path := filepath.Join(dir, "selfq.belay")

	code, stdout, stderr := runCLI(t, "", "run", "--seed", "1", path)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.TrimSpace(stdout) != "42" {
		t.Fatalf("run stdout = %q, want 42", stdout)
	}

	out := filepath.Join(t.TempDir(), "selfq")
	code, _, stderr = runCLI(t, "", "build", "--seed", "1", path, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stderr %q)", code, stderr)
	}
	got, err := exec.Command(out).Output()
	if err != nil {
		t.Fatalf("run compiled binary: %v", err)
	}
	if string(got) != stdout {
		t.Fatalf("compiled output diverged:\n--- run ---\n%s\n--- compiled ---\n%s", stdout, got)
	}
}

const crossFileMath = `module math exposing (double)

fn double(n: Int) -> Int
{
  n + n
}
`

const crossFileApp = `module app exposing (main)

use math

fn main() -> Int
{
  math.double(21)
}
`

// TestCrossFileQualifiedRunAndBuild: module app calls math's exposed fn. The
// runtime tables are project-wide, so the qualified call executes, and the
// native binary agrees byte-for-byte with the interpreter.
func TestCrossFileQualifiedRunAndBuild(t *testing.T) {
	requireCCCLI(t)
	dir := writeProject(t, map[string]string{
		"math.belay": crossFileMath,
		"app.belay":  crossFileApp,
	})
	math := filepath.Join(dir, "math.belay")
	app := filepath.Join(dir, "app.belay")

	code, stdout, stderr := runCLI(t, "", "run", "--seed", "1", math, app)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.TrimSpace(stdout) != "42" {
		t.Fatalf("run stdout = %q, want 42", stdout)
	}

	out := filepath.Join(t.TempDir(), "app")
	code, _, stderr = runCLI(t, "", "build", "--seed", "1", math, app, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stderr %q)", code, stderr)
	}
	got, err := exec.Command(out).Output()
	if err != nil {
		t.Fatalf("run compiled binary: %v", err)
	}
	if string(got) != stdout {
		t.Fatalf("compiled output diverged:\n--- run ---\n%s\n--- compiled ---\n%s", stdout, got)
	}
}

const crossFileData = `module data exposing (answer)

fn answer() -> Int
{
  42
}
`

const crossFileRoutes = `module routes exposing ()

use data

route GET /value public () -> Int
{
  data.answer()
}
`

// TestCrossFileRouteServe: a route declared in routes.belay calls a fn declared
// in data.belay. Serve builds its dispatch from the project route table, so the
// cross-file body executes over HTTP.
func TestCrossFileRouteServe(t *testing.T) {
	dir := writeProjectRepo(t, map[string]string{
		"data.belay":   crossFileData,
		"routes.belay": crossFileRoutes,
	}, "--listen")
	sources, err := readSources([]string{dir}, strings.NewReader(""))
	if err != nil {
		t.Fatalf("read sources: %v", err)
	}
	var out, errText strings.Builder
	rt, code := loadServe(sources, filepath.Join(dir, "routes.belay"), serveConfig{
		seed: 1, fuel: interp.DefaultFuel, world: "demo",
	}, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d (stderr %q)", code, errText.String())
	}
	base := startHandler(t, rt)
	resp, err := http.Get(base + "/value")
	if err != nil {
		t.Fatalf("GET /value: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body %q", resp.StatusCode, body)
	}
	if strings.TrimSpace(string(body)) != "42" {
		t.Fatalf("body = %q, want 42", body)
	}
}

const crossFileTasks = `module tasks exposing (worker)

fn worker(out: PrintCapability, n: Int) -> Int
{
  let u: Unit = out.print("cross")
  n
}
`

const crossFileSpawn = `module spawnapp exposing (main)

use tasks

fn main(spawner: SpawnCapability, out: PrintCapability) -> Int
{
  let t: task = spawner.spawn("worker", out, 7)
  let s: TaskStatus = spawner.poll(t)
  0
}
`

// TestCrossFileSpawnRunAndBuildRefused: a task declared in another module
// starts under the seeded scheduler. The C backend still refuses tasks, and the
// refusal is honest (a cross-file project does not make tasks emittable).
func TestCrossFileSpawnRunAndBuildRefused(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"tasks.belay":    crossFileTasks,
		"spawnapp.belay": crossFileSpawn,
	})
	tasks := filepath.Join(dir, "tasks.belay")
	app := filepath.Join(dir, "spawnapp.belay")

	code, stdout, stderr := runCLI(t, "", "run", "--seed", "3", tasks, app)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "cross") {
		t.Fatalf("run stdout = %q, want the cross-file task's print", stdout)
	}

	out := filepath.Join(t.TempDir(), "spawn")
	code, _, stderr = runCLI(t, "", "build", "--seed", "3", tasks, app, "-o", out)
	if code == 0 {
		t.Fatal("build exit = 0, want the task refusal")
	}
	for _, want := range []string{"later chain link", "task use"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("build stderr = %q, want the task refusal naming %q", stderr, want)
		}
	}
}

// The two spawn tasks live in separate modules. A cross-file spawn resolves the
// task name through the project-wide Fns table; the scheduler starts it by
// declaration (the project Order table), not by a per-file table.
const spawnTaskA = `module tasks_a exposing (alpha)

fn alpha(out: PrintCapability, n: Int) -> Int
{
  let _ = out.print("a:" ++ n.to_str())
  n
}
`

const spawnTaskB = `module tasks_b exposing (beta)

fn beta(out: PrintCapability, n: Int) -> Int
{
  let _ = out.print("b:" ++ n.to_str())
  n
}
`

const spawnBoth = `module spawnboth exposing (main)

fn main(spawner: SpawnCapability, out: PrintCapability) -> Int
{
  let ta: task = spawner.spawn("alpha", out, 7)
  let tb: task = spawner.spawn("beta", out, 8)
  let sa: TaskStatus = spawner.poll(ta)
  let sb: TaskStatus = spawner.poll(tb)
  0
}
`

// TestCrossFileSpawnDeterministic pins the scheduler across a project boundary:
// two tasks declared in two modules resolve from the project tables, and the
// same seed produces byte-identical output across repeated runs. Both tasks
// ran (the run drains the ready queue), so no task was silently dropped.
func TestCrossFileSpawnDeterministic(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"tasks_a.belay":   spawnTaskA,
		"tasks_b.belay":   spawnTaskB,
		"spawnboth.belay": spawnBoth,
	})

	// The resolved project carries both tasks in the shared Fns table, and the
	// project Order lists them in declaration order (sorted file order, then
	// declaration order), which is the deterministic start table.
	sources, err := readSources([]string{dir}, strings.NewReader(""))
	if err != nil {
		t.Fatalf("read sources: %v", err)
	}
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	for _, name := range []string{"alpha", "beta"} {
		if prog.Fns[name] == nil {
			t.Fatalf("project Fns missing cross-file task %q", name)
		}
	}
	if len(prog.Order) != 3 {
		t.Fatalf("project Order = %d functions, want 3", len(prog.Order))
	}
	if prog.Order[0].Name != "main" || prog.Order[1].Name != "alpha" || prog.Order[2].Name != "beta" {
		t.Fatalf("project Order = [%s %s %s], want the deterministic declaration order main, alpha, beta",
			prog.Order[0].Name, prog.Order[1].Name, prog.Order[2].Name)
	}

	for _, seed := range []string{"1", "42"} {
		code, want, stderr := runCLI(t, "", "run", "--seed", seed, dir)
		if code != 0 {
			t.Fatalf("seed %s: run exit = %d (stderr %q)", seed, code, stderr)
		}
		if !strings.Contains(want, "a:7") || !strings.Contains(want, "b:8") {
			t.Fatalf("seed %s: stdout = %q, want both cross-file task prints", seed, want)
		}
		for i := 0; i < 3; i++ {
			code, got, stderr := runCLI(t, "", "run", "--seed", seed, dir)
			if code != 0 {
				t.Fatalf("seed %s repeat %d: exit = %d (stderr %q)", seed, i, code, stderr)
			}
			if got != want {
				t.Fatalf("seed %s repeat %d diverged:\n--- first ---\n%s\n--- again ---\n%s", seed, i, want, got)
			}
		}
	}
}

// RUN-5 split across modules: the role, scope, foreign, capability, and world
// live in domain.belay; the routes live in app.belay. The runtime tables are
// project-wide, so serve must select the world, map the foreign, dispatch the
// routes, and enforce the scope exactly as if one file declared them.
const crossFileDomain = `module domain exposing ()

role Student
scope Student(id: Int) for Student

# I3: the mapped foreign names its engine, and the CRUD route's shape is a
# declared table (create-empty at declare — I5, ruling 5: no demo seed; the
# app's own seed route fills it).
rows Students {
  name: String
  value: Int
}

foreign trusted go.sqlite
  (op: String) -> Row
  engine: go.sqlite

capability DbReadCapability: DbRead

world local {
  fs_root: "./data"
  capability DbReadCapability: DbRead
  capability IdentityCapability: Identity
}
`

const crossFileServeApp = `module app exposing ()

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

# I5 (ruling 5): the store opens EMPTY — declare is create-empty, and the only
# seeding is app source. The seed's Principal<Student, Write> needs a
# CSRF-verified write session, so POST /csrf elevates the fresh login session
# with the documented test-tier token (the login template's shape) before the
# seed route runs.
route POST /csrf public
  (session: Session<Guest>, token: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R, Write>, AuthError>
{
  identity.verify_csrf(session, token)
}

# The app-source seed (the same shape belay new --seed emits): the store
# stamps id, owner, and created_at from the calling principal's write scope.
# The rows schema lives in domain.belay; the runtime tables are project-wide.
# A batch of rows is ONE bulk call — the collections form of insert_for,
# never a run of per-row inserts (the record-surface arc's one idiom).
route POST /student/seed
  (p: Principal<Student, Write>, db: DbReadCapability) -> Int
{
  let _ = db.insert_for(p, [Students(name: "Ada", value: 10), Students(name: "Babbage", value: 20), Students(name: "Curie", value: 30), Students(name: "Dijkstra", value: 40)])
  let s = db.scoped(p)
  s.count()
}

route GET /student/:id/report
  (p: Principal<Student>, db: DbReadCapability, id: Int) -> Result<Row, LookupError>
{
  db.row_for(p, id)
}

route GET /student/count
  (p: Principal<Student>, db: DbReadCapability) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`

// writeCrossFileAudit pins the go.sqlite foreign declared in domain.belay. The
// human-owned .belay-audit lives above src/, exactly as the deployment resolves
// it.
func writeCrossFileAudit(t *testing.T, root, domainSrc string) {
	t.Helper()
	f, err := syntax.Parse("domain.belay", []byte(domainSrc))
	if err != nil {
		t.Fatalf("parse domain fixture: %v", err)
	}
	audit := ""
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.sqlite" {
			audit = "trusted go.sqlite hash " + check.ForeignHash(fd) + "\n"
		}
	}
	if audit == "" {
		t.Fatal("domain fixture has no go.sqlite declaration")
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"), []byte(audit), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCrossFileServeProjectDB is the cross-file serve E2E: domain.belay's
// world/interface/capability/foreign/scope and app.belay's routes form one
// program, the listener selects world `local`, maps the audited go.sqlite
// foreign, and serves the scoped read over HTTP.
func TestCrossFileServeProjectDB(t *testing.T) {
	src := writeProjectRepo(t, map[string]string{
		"domain.belay": crossFileDomain,
		"app.belay":    crossFileServeApp,
	}, "--listen")
	root := filepath.Dir(src)
	writeCrossFileAudit(t, root, crossFileDomain)
	dataDir := filepath.Join(src, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := belayDBBinary(t)
	keyFile := dbSealStore(t, root)

	sources, err := readSources([]string{src}, strings.NewReader(""))
	if err != nil {
		t.Fatalf("read sources: %v", err)
	}
	var out, errText strings.Builder
	rt, code := loadServe(sources, filepath.Join(src, "app.belay"), serveConfig{
		seed:           1,
		fuel:           interp.DefaultFuel,
		world:          "local",
		foreigns:       foreignFlag{"go.sqlite": bin},
		dbPath:         "app.sqlite",
		secretsKeyFile: keyFile,
	}, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d (stderr %q)", code, errText.String())
	}
	t.Cleanup(rt.gym.Close)
	if !rt.dbMapped {
		t.Fatal("runtime did not map go.sqlite from the cross-file declaration")
	}
	if got, want := filepath.Clean(rt.dbPath), filepath.Clean(filepath.Join(dataDir, "app.sqlite")); got != want {
		t.Fatalf("db path = %q, want %q beneath the cross-file world root", got, want)
	}

	base := startHandler(t, rt)
	client := jarClient(t)
	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	sessionCookie(t, resp)
	// I5 (ruling 5): the store is EMPTY at declare — the app-source seed route
	// fills it through the real identity/write path (CSRF-elevated first).
	elevateAndSeed(t, client, base)

	resp, err = client.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET own row: %v", err)
	}
	own, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("own row status = %d, body %q", resp.StatusCode, own)
	}
	if !strings.Contains(string(own), "id: 1") || !strings.Contains(string(own), "owner: .s1") {
		t.Fatalf("own row = %q, want row 1 owned by s1", own)
	}

	// The anti-oracle survives the module split: another scope's row is the
	// same 404 as a missing row.
	resp, err = client.Get(base + "/student/5/report")
	if err != nil {
		t.Fatalf("GET other row: %v", err)
	}
	other, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(other), "LookupError.missing") {
		t.Fatalf("other row = %d %q, want the coarse missing outcome", resp.StatusCode, other)
	}

	resp, err = client.Get(base + "/student/count")
	if err != nil {
		t.Fatalf("GET count: %v", err)
	}
	countBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(countBody)) != "4" {
		t.Fatalf("count = %d %q, want 200 and 4", resp.StatusCode, countBody)
	}
}
