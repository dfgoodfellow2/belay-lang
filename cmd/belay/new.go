package main

// SC-1: `belay new <name>` — the scaffolder. It emits the golden path as a
// working app: roles + scopes, one CRUD resource (scoped reads + a body-schema
// create), a minimal pinned Timer/entity runloop, one proven law and one honest
// unproven row, the project manifest with the toolchain pin, a sample trace, a
// README, and the agent cards (AGENTS.md with the project's rules, CLAUDE.md
// as the one-line pointer to it). Then it GENERATES THE PIN and CHECKS ITS
// OWN OUTPUT in-process: the generated project is check-green and run-green
// before the verb returns 0.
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
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// ToolchainVersion is the compiler's version label, stamped into a generated
// project's manifest at birth. It mirrors the `(M44)` label in usage, which is
// the milestone the README status line reports.
const ToolchainVersion = "M44"

const newUsage = `usage: belay new <name>

Create <name>/ with the golden-path skeleton, generate its replay pin, and check
it. The generated project is check-green and run-green; the command exits nonzero
if it is not (the generator verifies its own output).

The name must start with a letter or '_' and use only lowercase letters, digits,
and '_' — it becomes the module name and the source file's basename.
`

// scaffoldPolicy is the zero-grant .belay-policy shipped at the project root.
// It is the boundary artifact: a governed flag is refused with E_POLICY until
// the human adds a matching `grant` line. The header is adapted from the
// compiler repository's own policy; the file is human-owned and agents must
// not edit it — grants are added by the human, never by an agent.
const scaffoldPolicy = `# .belay-policy — this project's policy: zero governed grants.
#
# A governed flag only SELECTS among the grants below. Passing a flag without a
# matching ` + "`grant`" + ` line is E_POLICY: the command line cannot create authority.
# This file is human-owned: agents and tools must not edit it. It lives above
# the source (this project root), exactly like .belay-audit.
#
# Zero grants are shipped: grants are added by the human (the owner approves
# every authority). To grant one, add a line below:
#
#   grant <flag>              # one of the six governed flags
#   argon_max_mib <19..1024>  # the auth core's memory ceiling, if overridden
#
# Governed flags: --allow-unaudited-trusted, --fs-real, --foreign-env, --as,
# --no-enforce, --listen.
#
# See docs/GRAMMAR.md in the compiler repository for the policy grammar.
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

	if _, err := os.Stat(name); err == nil {
		fmt.Fprintf(stderr, "belay new: %q already exists; choose a new name or remove it\n", name)
		return 1
	}
	// F-K: stage-and-rename. Build the tree in a hidden temp dir and rename it
	// into place only after pin+check both exit 0, so a failing pin/check leaves
	// NO <name>/ directory on disk (a poisoned name would block retry).
	stage, serr := os.MkdirTemp(".", ".belay-new-")
	if serr != nil {
		fmt.Fprintf(stderr, "belay new: stage: %v\n", serr)
		return 1
	}
	defer os.RemoveAll(stage)
	root := filepath.Join(stage, name)

	srcPath := filepath.Join(root, "src", name+".belay")
	eventsPath := filepath.Join(root, "events", name+".sample.jsonl")
	files := []struct {
		path string
		data string
	}{
		{filepath.Join(root, "belay.toml"), manifestTemplate(name)},
		{srcPath, skeletonSource(name)},
		{eventsPath, sampleEvents},
		{filepath.Join(root, check.PolicyFile), scaffoldPolicy},
		{filepath.Join(root, "README.md"), readmeTemplate(name)},
		{filepath.Join(root, "AGENTS.md"), agentsTemplate(name)},
		{filepath.Join(root, "CLAUDE.md"), claudeTemplate()},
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

	// F-serve: the empirical policy boundary. The policy resolver refuses a
	// grant when no ancestor holds .git (NoRepo): the repository root is the
	// trust boundary that makes "above the source" mean human-owned territory,
	// so a scaffold without it would ship an inert .belay-policy. The
	// scaffolder runs git init itself; a missing or failing git is fatal, and
	// the staged tree is removed (nothing is renamed into place half-built).
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		fmt.Fprintf(stderr, "belay new: git init: %v\n%s", err, out)
		return 1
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

	// Pin+check passed: move the staged tree into place atomically.
	if rerr := os.Rename(root, name); rerr != nil {
		fmt.Fprintf(stderr, "belay new: commit staged tree: %v\n", rerr)
		return 1
	}
	fmt.Fprintf(stdout, "created %s/ (check-green, pinned)\n\n", name)
	fmt.Fprintf(stdout, "next steps:\n")
	fmt.Fprintf(stdout, "  belay check %s/src/%s.belay\n", name, name)
	fmt.Fprintf(stdout, "  belay run --events %s/events/%s.sample.jsonl %s/src/%s.belay\n", name, name, name, name)
	fmt.Fprintf(stdout, "  belay pin --update --events %s/events/%s.sample.jsonl %s/src/%s.belay\n", name, name, name, name)
	fmt.Fprintf(stdout, "\nthe spine pattern this skeleton follows: https://github.com/belay-lang/belay/blob/main/docs/TOUR.md\n")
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
	// F-K: a Belay KEYWORD is a valid identifier but not a valid module name (the
	// parser's namespace). Dry-parse a module header to reject `when`, `route`,
	// etc. — a poisoned name on disk would block retry.
	if _, err := syntax.Parse(name+".belay", []byte("module "+name+" exposing ()\n")); err != nil {
		return fmt.Errorf("project name %q is a reserved word or invalid module name; choose another", name)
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
		"trace. `docs/TOUR.md` in the compiler repository is this program, expanded:\n" +
		"read it next (https://github.com/belay-lang/belay — the docs are mirrored at\n" +
		"https://belay-lang.dev after the public flip). `docs/SKILLS.md` is the agent\n" +
		"card.\n\n" +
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
		"writer, and it can fail (`E_PIN_ENSURES`). Determinism is language-enforced.\n\n" +
		"## Authority\n\n" +
		"`.belay-policy` at this project root is the human-owned grant file: it\n" +
		"ships with zero grants and agents must not edit it. A governed flag\n" +
		"(`--allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`,\n" +
		"`--no-enforce`, `--listen`) is refused with `E_POLICY` until the human\n" +
		"adds a matching `grant` line — grants are added by the human, never by an\n" +
		"agent. The project is its own git repository: the repository root is the\n" +
		"trust boundary the policy resolver walks up to.\n"
}

// agentsTemplate is the generated project's agent-facing card (the AGENTS.md
// convention). It carries THIS project's rules, not the compiler's: the
// law/contract discipline, the secrets rule, the verdict-diff discipline, and
// the pointer set. The docs live in the compiler repository, so the links are
// absolute URLs that go live at the public flip (the repo is private until
// then); they are pinned to main on purpose — agents read the current rules.
func agentsTemplate(name string) string {
	return "# AGENTS.md — " + name + "\n\n" +
		"Rules for agents working in this repository. They are this project's\n" +
		"discipline, not the compiler's; the compiler's rules live in the\n" +
		"references at the bottom.\n\n" +
		"## Claims live on signatures\n\n" +
		"- Contracts and laws sit on the signature, where a reviewer reads them.\n" +
		"  If a guarantee is not stated there, it does not exist.\n" +
		"- Strengthen freely: add a law, add a `requires`, prove an `ensures`.\n" +
		"- Weakening is gated: a claim that stops being proven needs a named\n" +
		"  soundness retraction and a pinned test. Never bury it.\n" +
		"- UNKNOWN is an honest verdict. Never count undecided as proven, and\n" +
		"  never weaken a claim to silence a diagnostic.\n\n" +
		"## The pin is committed, not edited\n\n" +
		"`belay run` compares against the `.pin` beside the source and never\n" +
		"rewrites it; `belay pin --update` is the only writer and it can fail\n" +
		"(`E_PIN_ENSURES`). Regenerate with review; never hand-edit the record.\n\n" +
		"## Secrets are the human's\n\n" +
		"The human runs `belay secrets` (init/set/list/get/generate). **Agents\n" +
		"never invoke secrets commands** — not to read, not to list, not to\n" +
		"\"just check\". In source, secrets are `Secret<T>` values and taint sinks;\n" +
		"a secret value never appears in code, tests, pins, events, or logs.\n\n" +
		"## The verdict-diff discipline\n\n" +
		"Before claiming anything landed: `belay check`, `belay run`, and — when\n" +
		"the claim is symbolic — `belay proof`. If a verdict changes (PROVEN →\n" +
		"UNKNOWN or VIOLATED, a new check refusal, a pin divergence), name the\n" +
		"change in the summary and justify it. A quiet verdict change is the bug\n" +
		"class this rule exists to prevent.\n\n" +
		"## Authority\n\n" +
		"`belay.toml` is the project manifest. `.belay-policy` (at the project\n" +
		"root) and `.belay-audit` files are human-owned: agents request authority,\n" +
		"never grant it, and a dangerous flag only selects among grants the files\n" +
		"already authorize. Do not edit `.belay-policy`; ask the human for the\n" +
		"grant you need.\n\n" +
		"## References (the compiler repository)\n\n" +
		"- Design rules: https://github.com/belay-lang/belay/blob/main/docs/RULES.md\n" +
		"- Grammar (the truth): https://github.com/belay-lang/belay/blob/main/docs/GRAMMAR.md\n" +
		"- The agent golden path: https://github.com/belay-lang/belay/blob/main/docs/SKILLS.md\n" +
		"- The worked tour: https://github.com/belay-lang/belay/blob/main/docs/TOUR.md\n"
}

// claudeTemplate is the one-line pointer the Claude convention expects: the
// card is AGENTS.md, and there is exactly one card.
func claudeTemplate() string {
	return "See AGENTS.md for the rules of this repository.\n"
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
