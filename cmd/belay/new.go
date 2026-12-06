package main

// SC-1: `belay new <name>` — the scaffolder. It emits the golden path as a
// working app: roles + scopes, one CRUD resource (scoped reads + a body-schema
// create), a minimal pinned Timer/entity runloop, one proven law and one honest
// unproven row, the project manifest with the toolchain pin, a sample trace, and
// a README. Then it GENERATES THE PIN and CHECKS ITS OWN OUTPUT in-process: the
// generated project is check-green and run-green before the verb returns 0.
//
// CHOICES (recorded):
//   - Templates are Go string constants here, not an embedded FS. The skeleton is
//     one small unit; a constant keeps the generator self-contained and the
//     golden test compares the emitted bytes.
//   - The toolchain pin is ToolchainVersion, stamped into belay.toml at birth.
//     Enforcement (a version check on build) is a named follow-up; the pin
//     documents the toolchain that generated the project.
//   - The pin filename is "<name>.pin" beside the source; `belay new` runs the
//     real `belay pin --update --events` and then the real `belay check`, so the
//     generator proves its own output rather than asserting it.

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ToolchainVersion is the compiler's version label, stamped into a generated
// project's manifest at birth. It mirrors the `(M5b)` label in usage.
const ToolchainVersion = "M5b"

const newUsage = `usage: belay new <name>

Create <name>/ with the golden-path skeleton, generate its replay pin, and check
it. The generated project is check-green and run-green; the command exits nonzero
if it is not (the generator verifies its own output).
`

// runNew implements `belay new`.
func runNew(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), newUsage) }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	rest := fs.Args()
	if len(rest) != 1 {
		fmt.Fprint(stderr, newUsage)
		return 2
	}
	name := strings.TrimSpace(rest[0])
	if err := validateProjectName(name); err != nil {
		fmt.Fprintf(stderr, "belay new: %v\n", err)
		return 2
	}

	root := name
	if _, err := os.Stat(root); err == nil {
		fmt.Fprintf(stderr, "belay new: %q already exists; choose a new name or remove it\n", root)
		return 1
	}

	srcPath := filepath.Join(root, "src", name+".belay")
	eventsPath := filepath.Join(root, "events", name+".sample.jsonl")
	files := []struct {
		path string
		data string
	}{
		{filepath.Join(root, "belay.toml"), manifestTemplate(name)},
		{srcPath, skeletonSource(name)},
		{eventsPath, sampleEvents},
		{filepath.Join(root, "README.md"), readmeTemplate(name)},
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			fmt.Fprintf(stderr, "belay new: mkdir %s: %v\n", filepath.Dir(f.path), err)
			return 1
		}
		if err := os.WriteFile(f.path, []byte(f.data), 0o644); err != nil {
			fmt.Fprintf(stderr, "belay new: write %s: %v\n", f.path, err)
			return 1
		}
	}

	// Generate the replay pin (the trace-pin discipline baked in from birth).
	var pinLog, checkLog strings.Builder
	if code := runPin([]string{"--update", "--events", eventsPath, srcPath},
		nil, &pinLog, stderr); code != 0 {
		fmt.Fprintf(stderr, "belay new: pin generation failed:\n%s", pinLog.String())
		return code
	}
	// Check the generated project (in-process). Nonzero = the skeleton is wrong.
	if code := runCheck([]string{srcPath}, nil, &checkLog, stderr); code != 0 {
		fmt.Fprintf(stderr, "belay new: the generated skeleton is not check-green:\n%s", checkLog.String())
		return code
	}

	fmt.Fprintf(stdout, "created %s/ (check-green, pinned)\n\n", name)
	fmt.Fprintf(stdout, "next steps:\n")
	fmt.Fprintf(stdout, "  belay check %s\n", srcPath)
	fmt.Fprintf(stdout, "  belay run --events %s %s\n", eventsPath, srcPath)
	fmt.Fprintf(stdout, "  belay pin --update --events %s %s\n", eventsPath, srcPath)
	fmt.Fprintf(stdout, "\nthe spine pattern this skeleton follows: the compiler repo's docs/TOUR.md\n")
	fmt.Fprintf(stdout, "the auth slice: the data plane is identity-complete here; the session/login\n")
	fmt.Fprintf(stdout, "flow lives in the auth pack (packs/belay/auth/) — the named limitation is\n")
	fmt.Fprintf(stdout, "closed and the compiled tier runs it.\n")
	return 0
}

// validateProjectName accepts a lowercase identifier (the module name must equal
// the source file's basename, and a Belay module name is an identifier).
func validateProjectName(name string) error {
	if name == "" {
		return fmt.Errorf("a project name is required")
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return fmt.Errorf("project name %q must start with a letter or `_`", name)
			}
		case r == '_':
		default:
			return fmt.Errorf("project name %q: use lowercase letters, digits, and `_` (it becomes the module name)", name)
		}
	}
	return nil
}

// manifestTemplate is the minimal belay.toml v1: the project name and the
// toolchain pin recorded at birth. Version enforcement on build is a follow-up.
func manifestTemplate(name string) string {
	return "# belay.toml — the project manifest (v1).\n" +
		"#\n" +
		"# The toolchain pin records the compiler version that generated this\n" +
		"# project. Enforcement (a version check on build) is a follow-up; the pin\n" +
		"# is the upgrade anchor from day one (the go.mod pattern).\n" +
		"name = \"" + name + "\"\n" +
		"toolchain = \"" + ToolchainVersion + "\"\n"
}

// sampleEvents is the trace that exercises every runloop arm once, so the
// generated pin satisfies the arm-coverage row at check.
const sampleEvents = `{"variant":"Saved","fields":{"id":1}}
{"variant":"Timer","fields":{"now":2}}
`

// readmeTemplate is the generated project's README: next steps, the TOUR
// pointer, the auth-slice boundary note, and the audit one-liner.
func readmeTemplate(name string) string {
	return "# " + name + "\n\n" +
		"A Belay service skeleton: a pinned event loop, a scoped CRUD resource, and\n" +
		"badge-checked routes.\n\n" +
		"## Run it\n\n" +
		"```console\n" +
		"belay check src/" + name + ".belay\n" +
		"belay run --events events/" + name + ".sample.jsonl src/" + name + ".belay\n" +
		"belay pin --update --events events/" + name + ".sample.jsonl src/" + name + ".belay\n" +
		"```\n\n" +
		"## The spine pattern\n\n" +
		"One closed loop folds an event grammar through pure state, pinned by its\n" +
		"trace. The compiler repo's `docs/TOUR.md` is this program, expanded: read it\n" +
		"next. `docs/SKILLS.md` is the agent card.\n\n" +
		"## Auth\n\n" +
		"The data plane is identity-complete: every route takes a `Principal<Role>`,\n" +
		"scoped reads go through `db.scoped(p)`, and the loop folds already-authorized\n" +
		"events. The session/login flow lives in the auth pack\n" +
		"(`packs/belay/auth/`): the login template, the revocation flows, and the\n" +
		"remember-device exchange. The former named limitation (`identity.login` is\n" +
		"not compiled) is CLOSED — the compiled tier runs the login flow.\n\n" +
		"## Audit\n\n" +
		"The pin beside the source is the committed replay expectation: `belay run`\n" +
		"compares against it and never rewrites it; `belay pin --update` is the only\n" +
		"writer, and it can fail (`E_PIN_ENSURES`). Determinism is language-enforced.\n"
}

// skeletonSource is the golden path. __NAME__ is replaced with the project name
// (module header and the pin filename).
const skeletonTemplate = `module __NAME__ exposing ()

# The golden-path skeleton a service starts from: an event grammar, a pure state,
# a closed pinned loop, one scoped CRUD resource, and badge-checked routes.

role User
role Admin

scope User(id: Int) for User

enum AppMsg {
  Saved(id: Int)
  Timer(now: Int)
}

enum AppError {
  BadId
}

type AppState {
  seen: Int
  due_at: Int
}

body NewRecord {
  name: Tainted<String>
  value: Int
}

fn boot() -> AppState
{
  AppState(seen: 0, due_at: 0)
}

fn consistent(s: AppState) -> Bool
{
  is_at_least(s.seen, 0)
}

fn on_saved(s: AppState, id: Int) -> Result<AppState, AppError>
{
  Result.ok({ s | seen = s.seen + 1, due_at = id })
}

fn on_timer(s: AppState, now: Int) -> Result<AppState, AppError>
{
  Result.ok({ s | due_at = now })
}

law seen_reflexive:
  for s: AppState
  s.seen <= s.seen

law seen_nonnegative:
  for s: AppState
  0 <= s.seen

runloop record_loop
  on inbox(AppMsg)
  capacity 64
  drain at_most(128)
  state AppState
  init boot()
  invariant consistent
  ensures seen_reflexive
  pin "__NAME__.pin"
{
  when AppMsg.Saved(id) -> on_saved(record_loop, id)
  when AppMsg.Timer(now) -> on_timer(record_loop, now)
}

route GET /records/count
  (p: Principal<User>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}

route POST /records
  (p: Principal<User, Write>, n: Int)
  body NewRecord
  -> Int
  requires at_most(10, n)
{
  body.value
}

route GET /records/:id as record_get
  (p: Principal<User>, db: DbRead, id: Int) -> Result<Row, LookupError>
{
  db.row_for(p, id)
}

route GET /records/recent
  (p: Principal<User>, db: DbRead, since: Int) -> Int
{
  let s = db.scoped(p)
  s.rows_since(since).count()
}
`

func skeletonSource(name string) string {
	return strings.ReplaceAll(skeletonTemplate, "__NAME__", name)
}
