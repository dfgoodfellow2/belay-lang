package main

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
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
	if !strings.Contains(stderr, "tasks are interpreter-only") {
		t.Fatalf("build stderr = %q, want the task refusal", stderr)
	}
}
