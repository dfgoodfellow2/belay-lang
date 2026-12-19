<!-- fresh-agent onboarding test record (the launch checklist's monthly onboarding test). Measured against HEAD 0957d82b9ab800dd8a38294becad0e5f270f81bc. Archived 2026-12-19; canonical measurement receipt for the falsifiable thesis's 'ease of use for an agent' criterion. -->
<!-- Simulated adopter context and workspace were ephemeral (/tmp/opencode/onboard/); this file is the preserved record. -->
# Belay Monthly Onboarding Test — RECORD

- Date: Sat Dec 19 2026
- Repo HEAD: `0957d82b9ab800dd8a38294becad0e5f270f81bc`
- Simulated adopter: fresh agent, knowledge limited to README.md, docs/*, site/index.html, CHANGELOG.md, `belay --help`.
- Workspace: /tmp/opencode/onboard/ (program: notes_api/src/notes_api.belay)
- Final state: `belay check` GREEN at 20 decls / 4 routes (check5.json); `belay proof` run; **serve smoke test COMPLETED in the third session** (grant resolved after `git init`; all 4 routes dispatched, all returned the honest 401 rail); nothing committed.

## Timings (T0 = epoch 1797686538.22, Sat Dec 19 08:22:18 EST 2026)

| Milestone | T+ (s) | Wall | Status |
|---|---|---|---|
| time-to-first-green (v1 core `belay check` ok, 14 decls, replay green, pin regenerated) | ~374 | ~6.2 min | done (prior sessions) |
| green at full shape (20 decls / 4 routes, check5.json) | ~870 | ~14.5 min | done (prior sessions) |
| time-to-serve | **1404.5 raw / 1275.6 agent-active** | ~23.4 / ~21.3 min | **achieved (third session)**: grant resolved only after `git init` anchored the boundary; serve reached `listening on http://127.0.0.1:8093`; all 4 routes dispatched → 401 `AuthError.denied` (identity-gated, no login route declared — correct rail, see below). Raw includes human-wait; agent-active excludes the measured 128.8s inter-session pause |
| time-to-complete (this record finalized) | ~1500 | ~25.0 min | re-finalized in the third session (Sat Dec 19 08:47 EST 2026, epoch 1797688039.6), after the serve completion |

## Headline finding — runloop + route dispatch (F5)

A program that declares a runloop cannot dispatch a route via `belay run --route`. The command prints
the route preamble ("routes: N checked and dispatchable") + the runloop replay and exits 0 — the route
body never executes, and nothing says why. Verbatim (both artifacts saved under `rt/dispatch_*.out`):

```
$ belay run --route 'GET /ping' mini2.belay            # rt/mini2.belay declares runloop mini_loop + route GET /ping
routes: 1 checked and dispatchable [GET /ping]
runloop: mini_loop
event: Timer ok fuel 6 principal -
event: Timer ok fuel 6 principal -
drained: 0
settled: 0
state: Counter{n: 2}
# exit 0 — no route output, no diagnostic
```

```
$ belay run --route 'GET /notes' src/notes_api.belay   # notes_api: 4 routes + runloop notes_loop
routes: 4 checked and dispatchable [DELETE /notes/:id, GET /notes, GET /notes/:id, POST /notes]
runloop: notes_loop
event: Added ok fuel 19 principal -
... (replay) ...
state: NotesState{notes: [Note{id: 2, title: "second note"}], count: 1}
# exit 0 — again no route output
```

Reproduced on the minimal probe (mini2, 7 decls) and the full program, with and without `--events` — identical result. The
docs describe `--route` (RUN-1) and `--events` as two `belay run` modes but never their composition; the only documented
composition is the **compiled** door (GRAMMAR C3-4d: `belay build`'s combined main, `--serve` = live loop + routes). The
interpreter door for an event-sourced backend's routes is therefore: compile, or serve — and serve is policy-gated (see
F-serve). Net: a fresh adopter's event-sourced API cannot be exercised end-to-end on the interpreter surface.

## Findings (deduplicated)

- **F1 — naming rule undocumented.** `belay new notes-api` refused with "use lowercase letters, digits, and `_`"; no doc states the rule before the error. Diagnostic itself taught the fix (one wasted call, ~5s).
- **F3 — check ≠ run on `len`.** Bare `len(t)` passed check (and check3's advisory pass) but failed at run. A real consistency finding: the checker accepts a form the evaluator rejects.
- **F4 — flag ordering silently mis-parsed (new this session).** `belay run mini2.belay --route 'GET /ping'` (flag *after* the source, the natural authoring order) fails with `belay run: read --route: open --route: no such file or directory` (exit 1) — the flag is consumed as a source filename. Nothing in the hint or docs says flags must precede sources; the diagnostic names no ordering rule.
- **F5 — runloop + route dispatch gap (headline, above).** `--route` on a loop-declaring program replays the loop, never dispatches the route, exits 0. Silent-success shape is the worst variant: no error to learn from.
- **F6 — the promised `validate` verb is undiscoverable (new this session).** DIAGNOSTICS.md:2000 says "call `validate(...)` or a sanitizing verb first: `Tainted<T>` -> `Validated<T>`"; GRAMMAR.md:3790 likewise ("without an explicit `validate`/sanitize"). But `grep validate|sanitize docs/BUILTINS.md` → 0 hits and `belay verbs` → 0 hits (only `String.trim`, a primitive). The probe improvised the boundary as `fn sanitize_title(raw: Tainted<String>) -> Validated<String> { let t = raw.trim(); Validated(t) }` — it checked green, but the documented repair path does not exist in the registry.
- **F7 — the `List<Row>` → domain-type mapping step (new this session).** `db.rows_for(p)` yields `List<Row>`; reaching the program's typed `Note` takes a hand-written comprehension `[Note(id: r.id, title: r.name) for r in rows]`. `Row`'s field names (`id`, `name`) surface only through check-time errors — one more unguided step between the data surface and the domain type.
- **db-insert gap (corroborated as documented).** GRAMMAR.md:4345–4350: rows are db-owned, no `Row` constructor, insert is a *named future extension*. Honest gap of record, not an accidental omission. **Layer 4 landed:** the real `go.sqlite` foreign insert is wired (`interp/dbcore.go` `InsertFor` + `cmd/belay-db` `insertFor`) — an UpdateFor mirror with a transaction + belt, identity columns (id/owner/school/created_at) stamped from the verified scope, never the request. The corpus fixture `db_insert_readback.belay` pins `count_for` before/after (Row field reads are M25-opaque); the acceptance check rides that fixture.
- **Runloop-enqueue gap superseded.** `LoopHandle.send` IS documented (GRAMMAR: "enqueue-only authority", `send(message)`, admission reported as a value). Remaining open piece absorbed into F5: whether a route can receive the `LoopHandle` as a capability param is untestable while routes can't dispatch at all.
- **F-serve — resolved in the third session, with two stacked prerequisites (upgraded from a dead-end).** The human wrote `grant --listen` into `notes_api/.belay-policy` (08:44). Retry #3 *still* returned `E_POLICY` with the same hint set including "no repository root — no human-owned grant boundary" — **the grant file alone does not resolve; the resolver needs a repository root to anchor the boundary** (artifact `serve_attempt3.out`). `git init` in the project dir was **REQUIRED** and immediately advanced past `E_POLICY` (the scaffold ships no repo root and no `.belay-policy` — a fresh adopter must create both, one by hand, one by an undocumented-by-narrative `git init`). Next refusal was a different rail: `E_RUNLOOP_RUNTIME` — serve also requires `--loop-events <file>` (artifact `serve_attempt4.out`). With both, serve came up first try: banner lines verbatim —
  `policy: grant --listen pre-authorized by /tmp/opencode/onboard/notes_api/.belay-policy` · `routes: 4 checked and dispatchable [DELETE /notes/:id, GET /notes, GET /notes/:id, POST /notes]` · `serve: listening on http://127.0.0.1:8093 (loopback only; sessions are per-process)` (artifact `serve_attempt5.out`).
  Curls (transcript `curls.out`): `GET /notes`, `GET /notes/2`, `POST /notes` (body `{"title":"third note"}`) all returned verbatim `HTTP/1.1 401 Unauthorized` + `{"status":401,"error":"AuthError.denied"}`. This is the correct rail, not a defect: the banner declared `0 public, 0 public_write`, sessions are per-process in-memory, and the program declares no login route (`identity.login` exists in BUILTINS but nothing exposes it). The smoke test proves the door end-to-end: HTTP dispatch → auth rail → structured JSON error. Serve settled and exited gracefully after the curls; port released; no orphans.
  Residual findings, kept: (a) verbal approval is still not authority — only the file is, and only a human (or an agent with repo-init rights) can anchor it; (b) the prerequisite stack (grant file + `git init` + `--loop-events`) is discoverable only through error hints one refusal at a time; (c) once anchored, the grant flow resolved instantly and printed its provenance — the auditability line is exactly what the design promises.
- **Honest-unproven claims quality: good.** check5.json marks both laws and all three runloop `ensures` as `unproven` with concrete reasons; advisory: the laws "bind 4 functions; vocabulary-only — no conformance obligation" because no bound fn declares `ensures`. **`belay proof` agrees (exit 3): `proof: 0 proven, 12 unknown, 0 violated, 0 vacuous`** — the two laws come back `E_UNKNOWN` ("outside the M3 decidable fragment"; z3 rejects the encoding: "unknown constant is_at_least (Bool Int)" — "an uninterpreted predicate is the honest encoding"), matching check's honest-unproven. Check did not overclaim. Noise: each law claim is reported 4× (once per bound function). Minor: `--verdict PATH` refuses to create a new file ("open ...: no such file or directory"); after `touch`, it stays empty on the exit-3 path — the verdict record is lost exactly when it matters.
- **Hint-quality spread.** Citation/pin hints teach verbatim ("move the computation into a `let` before the when", "the record is generated: `belay pin --update`"); the `and` parse hint does not ("found `,`" — what's wrong with `good.count()`?). `E_UNMATCHED_WORD` points the right way but never states the rule plainly: `when` conditions accept contract verbs only, not user fns. F4's flag-ordering error and F5's silent exit teach nothing at all.
- **Site docs tree omits GRAMMAR.md** even though TOUR calls it "the truth" — a newcomer following the site would miss the authoritative reference.

## Refusals logged this session

1. `belay serve --listen 127.0.0.1:8093 src/notes_api.belay` → `E_POLICY` "not pre-authorized by `.belay-policy`" (exit 2) — twice in session 2; a **third `E_POLICY` in session 3 even with the grant file on disk** (no repo root to anchor it), resolved by `git init`; then one more refusal (`E_RUNLOOP_RUNTIME`, missing `--loop-events`) before serve came up. See F-serve for the full resolution.
2. `belay secrets init` (stdin `/dev/null`) → `belay secrets: no controlling terminal for interactive secret entry: open /dev/tty: no such device or address` (exit 1); `belay secrets list` (no store) → exit 1, same refusal. One try each, per budget; deeper work skipped — and correct: the store's own help says "agents must never invoke `secrets` commands."
3. `belay proof --verdict /tmp/.../proof.json` → "open ...: no such file or directory" (exit 1) until the file is touched by hand.
4. `belay run mini2.belay --route 'GET /ping'` → "read --route: open --route: no such file or directory" (exit 1) — flags-after-source mis-parse (F4).

## What the rails caught (hint-taught fixes)

- **Session-typed principal:** routes must take `Principal<Role>` (never a hand-rolled identity) — the checker refuses identity built from request data ("Principal is harness-sealed"), and the fixed form checked green.
- **`as name` route-name overrides:** `route GET /notes as notes_list` — the explicit name resolves the fn/route naming collision the checker flagged.
- **`belay pin --update`:** after changing the enum variants (Added/Removed/Timer), the hand/derived pin mismatch is refused with a hint naming the exact regeneration command; regeneration (`belay pin --update --events ...`) is the only writer and it worked first try on both notes_api and the rt/mini2 probe.
- (Earlier sessions, still standing: the let-before-`when` citation rule and the `Tainted<String>` request-binding rule were both taught by their diagnostics verbatim.)

## What was skipped (and why)

- **Compiled dispatch door (`belay build --serve`)** — the only documented runloop+route composition; skipped on time/C-toolchain budget, and it would still need the same policy grant to listen.
- **Deeper secrets work** — one attempt only (above); bypassing the tty refusal is out of bounds for an agent by the tool's own contract.
- **Forcing dispatch by editing program shape** (e.g. stripping the runloop) — out of the fresh-adopter question's scope; the gap is the finding.
- **Commits** — none, per instructions.

## Agent-usability rating: 3 / 5

Checking-in and honest diagnostics are genuinely strong (green at 6 min; hints that teach verbatim; unproven ≠ silently-passed; the serve banner prints its own policy provenance). The deployment-time picture improved with the third session: the serve door now completes — but only after a prerequisite stack (human grant file + `git init` + `--loop-events`) that the docs never narrate, one refusal at a time. Route dispatch past a runloop on the interpreter surface remains a silent no-op (F5). Two discoveries that would be one-line doc fixes (F1, F4, F6) cost real budget.

## Top-3 adoption blockers

1. **F5 — runloop+route dispatch:** `--route` silently runs only the loop (exit 0) for a loop-declaring program; the interpreter surface offers no composition, so an event-sourced backend can't be exercised without compiling or serving.
2. **F-serve — the governed grant prerequisite stack (downgraded from dead-end after the third session's resolution):** the flow *does* complete, but reaching a listening server required, in order: a human-written `.belay-policy` (verbal "Granted" did nothing), an undiscoverable-by-narrative `git init` (the E_POLICY persists without a repo root even with the grant on disk), and `--loop-events` (another refusal). Three refusals, each teaching one prerequisite — the grant flow itself then resolved instantly with full provenance output.
3. **Registry/docs drift:** the promised `validate(...)`/sanitizing verb (DIAGNOSTICS:2000) exists in neither BUILTINS.md nor `belay verbs`, and check-vs-run disagree on `len` (F3) — the two green doors of the same tool tell different stories.
