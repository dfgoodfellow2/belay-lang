package main

// SC-1: `belay new <name>` — the scaffolder. It emits the golden path as a
// working app: roles + scopes, one CRUD resource over the app's OWN declared
// table (scoped reads through the table-bound handle + a body-schema create),
// a minimal pinned Timer/entity runloop, one proven law and one honest
// unproven row, the project manifest with the toolchain pin, a sample trace, a
// README, and the agent cards (AGENTS.md with the project's rules, CLAUDE.md
// as the one-line pointer to it). The table and the engine are DECLARED, never
// implicit (storage-generalization I4): `rows Notes` is the app's table and
// the trusted go.sqlite foreign carries an `engine: go.sqlite` clause — there
// is no default engine and no implicit demo table. `--seed` appends the demo
// seed route: seed inserts as Belay source run through the real identity/write
// path (ruling 5 — demo values only, never a credential). Then it GENERATES
// THE PIN, SHIPS THE AUDIT GRANT for its own engine declaration, and CHECKS
// ITS OWN OUTPUT in-process: the generated project is check-green and
// run-green before the verb returns 0.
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
//   - The scaffold ships ONE `.belay-audit` grant line — for the engine
//     declaration the scaffold itself emits — hashed from the EMITTED source
//     (check.ForeignHash), never a hand-maintained constant: template drift
//     re-hashes, and a drifted grant fails the scaffolder's own check. The
//     audit file is otherwise human-owned; the header states that boundary.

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

const newUsage = `usage: belay new [--seed] <name>

Create <name>/ with the golden-path skeleton, generate its replay pin, and
check it. The generated project is check-green and run-green; the command
exits nonzero if it is not (the generator verifies its own output).

--seed appends the demo seed route: seed inserts as Belay source that run
through the real identity/write path (demo values only, never a credential).
The sandbox tier is per-run memory, so seed against the persistent store —
map the engine's child and name an absolute --db-path (the README shows it).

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
	seed := fs.Bool("seed", false, "append the demo seed route: seed inserts as Belay source through the real identity/write path (demo values only, never a credential)")
	fs.Usage = func() { fmt.Fprint(fs.Output(), newUsage) }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	rest := fs.Args()
	if len(rest) != 1 {
		// F4 for the name-taking verb: a `--`-flag written after the project
		// name is not a flag (Go's flag package stops parsing at the first
		// non-flag argument), so `belay new demoapp --seed` would run without
		// the seed the command line says it has. Refuse with the corrected
		// invocation instead of the bare usage.
		if boundary, bad, ok := misplacedFlag(rest); ok {
			fmt.Fprintf(stderr, "belay new: %s comes after the project name; flags come before the name\n", bad)
			fmt.Fprintf(stderr, "  as written, parsing stops at the name and %s is dropped\n", bad)
			fmt.Fprintf(stderr, "  corrected: belay new %s\n", reorderFlagsFirst(rest, boundary))
			return 2
		}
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
	source := skeletonSource(name, *seed)
	files := []struct {
		path string
		data string
	}{
		{filepath.Join(root, "belay.toml"), manifestTemplate(name)},
		{srcPath, source},
		{eventsPath, sampleEvents},
		{filepath.Join(root, check.PolicyFile), scaffoldPolicy},
		{filepath.Join(root, "README.md"), readmeTemplate(name, *seed)},
		{filepath.Join(root, "AGENTS.md"), agentsTemplate(name)},
		{filepath.Join(root, "CLAUDE.md"), claudeTemplate()},
	}
	// Ruling 6, the audit face: the scaffold's engine declaration is `foreign
	// trusted`, and the audit gate refuses a trusted foreign with no grant.
	// The scaffolder ships the grant for its OWN emitted declaration — hashed
	// from the emitted source, never a hand-maintained constant — and the
	// file's header states the boundary: everything beyond that line is the
	// human's to grant.
	if declName, hash, ok := emittedEngineForeign(srcPath, source); ok {
		files = append(files, struct {
			path string
			data string
		}{filepath.Join(root, check.AuditFile), auditTemplate(declName, hash)})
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
// pointer, the auth-slice boundary note, the audit one-liner, and — when the
// scaffold emitted the seed route — the mapped-run recipe (demo values only).
func readmeTemplate(name string, seeded bool) string {
	s := "# " + name + "\n\n" +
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
		"scoped reads go through the declared table's handle (`Notes.scoped(p)`),\n" +
		"and the loop folds already-authorized events. The session/login flow lives\n" +
		"in the auth pack (`packs/belay/auth/`): the login template, the revocation\n" +
		"flows, and the remember-device exchange. The former named limitation\n" +
		"(`identity.login` is not compiled) is CLOSED — the compiled tier runs the\n" +
		"login flow.\n\n" +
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
		"agent. `.belay-audit` ships with exactly one grant: the engine declaration\n" +
		"the scaffold itself emitted, hashed from the emitted source at birth —\n" +
		"every further `foreign trusted` declaration needs a grant the human added.\n" +
		"The project is its own git repository: the repository root is the\n" +
		"trust boundary the policy resolver walks up to.\n"
	if seeded {
		s += "\n## Seed the demo data (demo values only)\n\n" +
			"`--seed` appended the demo seed route (`POST /demo/seed`): seed inserts\n" +
			"that run the app's own write path — a real principal's write scope, the\n" +
			"store stamping `id`/`owner`/`org`/`created_at`. The values are placeholder\n" +
			"content for a first run, never a credential or a secret.\n\n" +
			"The store seals its fields AT REST (the mapped engine's default): the\n" +
			"first mapped run unlocks `.belay-secrets` — answer the passphrase\n" +
			"prompt, or pass `--secrets-key-file <file>` on a headless host — and the\n" +
			"seal key `db.key` auto-generates into the store on that first sealed use\n" +
			"(provisioning through the store, never argv, never the log). Create the\n" +
			"store once with `belay secrets init` — it prompts twice for a\n" +
			"passphrase, and the passphrase is the root of the chain of trust (there\n" +
			"is no recovery). The sandbox tier is per-run memory, so seed against the\n" +
			"persistent store: build the `go.sqlite` child in the compiler\n" +
			"repository, map it, and name an ABSOLUTE `--db-path` (the demo world\n" +
			"refuses a relative one). The harness identity is governed — `--as` only\n" +
			"selects a grant the human pre-authorized, so the human adds one line to\n" +
			"`.belay-policy` first:\n\n" +
			"```console\n" +
			"# .belay-policy (human-owned): add the grant line  grant --as\n" +
			"belay secrets init\n" +
			"go build -o belay-db ./cmd/belay-db\n" +
			"belay run --as student \\\n" +
			"  --foreign go.sqlite=./belay-db \\\n" +
			"  --db-path /absolute/path/to/" + name + ".sqlite \\\n" +
			"  --route 'POST /demo/seed' src/" + name + ".belay\n" +
			"```\n\n" +
			"The demo world creates the db file, not its parent directory — the\n" +
			"`--db-path` parent must exist. Running the seed again adds another batch\n" +
			"of demo rows. Reads are scoped: seed as one demo org and read as another,\n" +
			"and the out-of-scope rows answer exactly like missing ones.\n"
	}
	return s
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
		"already authorize. The one exception is birth: `belay new` ships a single\n" +
		"`.belay-audit` grant for the engine declaration the scaffold itself\n" +
		"emitted, hashed from the emitted source — a drifted grant fails the\n" +
		"scaffolder's own check. Do not edit `.belay-policy` or `.belay-audit`;\n" +
		"ask the human for the grant you need.\n\n" +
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

// skeletonTemplate is the golden path. __NAME__ is replaced with the project
// name (module header and the pin filename).
const skeletonTemplate = `module __NAME__ exposing ()

# The golden-path skeleton a service starts from: an event grammar, a pure
# state, a closed pinned loop, one scoped CRUD resource over the app's own
# declared table, and badge-checked routes. The table and the engine are
# DECLARED, never implicit: rows Notes is the app's table, and the trusted
# go.sqlite foreign carries an engine: go.sqlite clause because there is no
# default engine — the scaffold's grant for this declaration ships in
# .belay-audit at the project root.

role User
role Admin

# The data plane's kinds: an owner sees the rows it created, an org sees every
# row in its org (say .acme), and admin sees all; every other scope sees none,
# and an out-of-scope read answers exactly like a missing row — never a
# distinct denial, so the scope is no existence oracle. A role with no scope
# cannot reach rows at all. The DECLARED kind is the tenancy binding
# (tenancy RFC ruling Q3): a role with a scope but no kind binding and no
# legacy mapping refuses at check the moment the program reaches the db —
# the scaffold carries the declared kind owner on the role→scope edge, so
# the honest binding is emitted, never the silent zero-row fall-through.
scope User(id: Int) for User kind owner

# The app's table. A rows declaration IS a table declaration (the table is
# the lowercased name), and the memberwise Notes(title: ...) call is the Row
# constructor, checked against this schema at check time.
rows Notes {
  title: String
}

# The store: a trusted, hash-pinned foreign, engine-declared. The engine clause
# is part of the AUDITED declaration, so a sqlite -> postgres retarget is a
# human re-audit, never an edit. SQL never crosses the seam program-ward: the
# program speaks verbs and bind values, the child owns every byte of dialect.
# At-rest mode, stated here so this generated declaration never leans on the
# sealed default: SEALED. Once this engine is mapped, the db child seals every
# fields blob (XChaCha20-Poly1305) under the db.key secret, which
# auto-generates into .belay-secrets on the first sealed run. The opt-out is
# the audited spelling: engine: go.sqlite plain.
foreign trusted go.sqlite
  (op: String) -> Row
  engine: go.sqlite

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

# The scoped reads go through the declared table: Notes.scoped(p) mints the
# table-bound handle — the same table the claim attests — and the handle's
# verbs are the scope's own. In the demo harness (--as), a student principal
# sees its own rows and a teacher principal sees its org's rows; the belt is
# the point: seed as one demo org (say .acme), read as another (say .globex),
# and the out-of-scope rows answer exactly like missing ones.
route GET /records/count
  (p: Principal<User>) -> Int
{
  Notes.scoped(p).count()
}

# The write path: a Write principal inserts through the declared table. The
# body's memberwise record is checked against the rows schema, and the store
# stamps id, owner, org, and created_at from the scope — never the request.
route POST /records
  (p: Principal<User, Write>, n: Int)
  body NewRecord
  -> Result<Row, DbError>
  requires at_most(10, n)
{
  let s = Notes.scoped(p)
  s.insert(Notes(title: body.name.html()))
}

route GET /records/:id as record_get
  (p: Principal<User>, id: Int) -> Result<Row, LookupError>
{
  Notes.scoped(p).row(id)
}

# R2: the scoped range query — the handle's rows_since(t) is the scope's
# visible rows at/after an epoch-millis lower bound, store-stamped created_at.
route GET /records/recent
  (p: Principal<User>, since: Int) -> Int
{
  let s = Notes.scoped(p)
  s.rows_since(since).count()
}
`

// skeletonSeedRoute is appended when --seed is set (ruling 5): the seed
// inserts are the app's OWN source, executed through the real identity/write
// path — the numbers came through the belt, not from a hidden INSERT. The
// values are DEMO-ONLY: placeholder content for a first run, never a
// credential or a secret (a secret is a Secret<T> the human provisions). The
// sandbox tier is per-run memory, so the seed matters against the persistent
// foreign store; the README shows the mapped run.
// The inserts ride the record-surface arc's bulk form (design-record-surface
// §2.1): a batch of rows is ONE `insert_for(p, [r…])` call — the collections
// form is THE bulk spelling, never a run of per-row inserts. The values are
// DEMO-ONLY. The sandbox tier is per-run memory, so the seed matters against
// the persistent foreign store; the README shows the mapped run.
const skeletonSeedRoute = `
# The demo seed (belay new --seed). These are DEMO VALUES ONLY — placeholder
# content for a first run, never a credential or a secret: a real value enters
# the store through the app's own routes, and a secret is a Secret<T> the human
# provisions with the secrets verb. The inserts run the REAL identity/write
# path: the calling principal's write scope, the store stamping id, owner,
# org, and created_at from the scope — nothing here touches the store behind
# the belt. A batch of rows is ONE bulk call: db.insert_for(p, [r…]) —
# all-or-nothing per call, not a run of per-row inserts. Running the route
# twice adds another batch of demo rows.
route POST /demo/seed
  (p: Principal<User, Write>, db: DbRead) -> Int
{
  let _ = db.insert_for(p, [Notes(title: "acme kickoff"), Notes(title: "acme onboarding"), Notes(title: "acme retro")])
  let s = Notes.scoped(p)
  s.count()
}
`

// skeletonSource is the golden path: the declared-table skeleton, plus the
// demo seed route when --seed is set. __NAME__ is replaced with the project
// name (module header and the pin filename).
func skeletonSource(name string, seeded bool) string {
	src := strings.ReplaceAll(skeletonTemplate, "__NAME__", name)
	if seeded {
		src += strings.ReplaceAll(skeletonSeedRoute, "__NAME__", name)
	}
	return src
}

// emittedEngineForeign finds the trusted, engine-declared foreign the scaffold
// emitted and hashes its canonical text. The .belay-audit grant pins this same
// value (check.ForeignHash), so the shipped grant always matches the emitted
// declaration byte-for-byte; a template that declares no engine foreign ships
// no grant. A malformed skeleton is a scaffolder bug — the later in-process
// check refuses it loudly, so the soft false here only skips the grant write.
func emittedEngineForeign(srcPath, source string) (declName, hash string, ok bool) {
	ast, err := syntax.Parse(srcPath, []byte(source))
	if err != nil {
		return "", "", false
	}
	for _, d := range ast.Decls {
		fd, is := d.(*syntax.ForeignDecl)
		if !is || !fd.Trusted || fd.Engine == "" {
			continue
		}
		return fd.Name, check.ForeignHash(fd), true
	}
	return "", "", false
}

// auditTemplate is the .belay-audit the scaffolder ships: ONE grant line for
// the engine declaration the scaffold itself emits (storage-generalization
// ruling 6), hashed from the emitted source by emittedEngineForeign. The
// header states the provenance and the boundary: the line is the birth grant
// for the scaffold's own audited seam; every further trusted declaration is
// the human's to grant — agents and tools never edit this file.
func auditTemplate(declName, hash string) string {
	return "# .belay-audit — the audited-foreigns grant file.\n" +
		"#\n" +
		"# The trusted line below was emitted by `belay new` at birth: it grants\n" +
		"# THIS project's own " + declName + " declaration (the scaffold's engine\n" +
		"# declaration), by the SHA-256 of that declaration's canonical text.\n" +
		"# Everything beyond it is human-owned: agents and tools must not edit this\n" +
		"# file, and every further `foreign trusted` declaration needs a grant the\n" +
		"# human added. Source alone cannot confer trust; this file is the transport\n" +
		"# for the human's decision to trust the scaffold's audited seam.\n" +
		"trusted " + declName + " hash " + hash + "\n"
}
