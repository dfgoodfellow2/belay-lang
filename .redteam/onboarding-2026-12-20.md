<!-- fresh-agent onboarding test record #2 (the launch checklist's monthly onboarding test). Measured against HEAD 7ccdedef2ce7d29213476c7d3298f2d43308421b (tag v0.1.0), the first PUBLIC-surface reading. Archived 2026-12-20; canonical measurement receipt for the falsifiable thesis's 'ease of use for an agent' criterion. -->
<!-- Simulated adopter context and workspace were ephemeral (/tmp/opencode/onboard2/); this file is the preserved record. -->
# Onboarding Test #2 — Public Surface — RECORD

**Adopter:** `agent:implementation-specialist` (fresh, simulated — public clone only)
**Date:** 2026-12-19
**Repo:** https://github.com/dfgoodfellow2/belay-lang.git
**HEAD:** `7ccdedef2ce7d29213476c7d3298f2d43308421b` — "public-launch: the filter commit-map — the authority record's hash citations stay resolvable" (2026-12-19 15:16:34 -0500), tag `v0.1.0`.
**Constraints honored:** knowledge from README.md, docs/*, `--help`, `belay verbs` only. No `.redteam/**`, no `.go` source, no workflows, no private vault. Clone left unmodified; project in the clone's parent (`/tmp/opencode/onboard2/`).

## The three timings

| Metric | Value | Note |
|---|---|---|
| **Time-to-first-green-check** | **~0s** (T0 = `2026-12-19T20:45:39Z`) | `belay new notes` exits 0 "check-green, pinned" on the first attempt — the scaffolder verifies its own output. |
| **Time-to-serve** | **≈ 6m08s** (first curl response `20:51:47Z`) | Included reading docs + resolving insert/htmx. Serve-specific cost: one `grant --listen` line + one `--loop-events` discovery (E_RUNLOOP_RUNTIME). |
| **Time-to-complete** | **≈ 6m49s** (`20:52:28Z`) | RECORD.md finalized. |

## What was built (all check-green, exit 0)

- `belay new notes` scaffold: pinned runloop + scoped CRUD + badge-checked routes.
- **Insert path (probe):** `rows Notes { title: String }` + route `POST /note (p: Principal<User, Write>, db: DbCapability) body NewNote -> Result<Row, DbError>` calling `db.insert_for(p, Notes(title: body.title.html()))` — **ran end-to-end**: `belay run --as student --route 'POST /note' --json-body '{"title":"hello & <x>"}'` → `Row{id: 11, owner: .s1, school: ., title: "hello &amp; &lt;x&gt;"}`.
- **htmx door (probe):** `route POST /note public_write (id: Int) body NewNote -> Hx` returning `Hx.fragment(html: ...)` with `Tainted<String>.html()` — ran: `<script>` → `&lt;script&gt;`, `&` → `&amp;`.
- **Composed run (scaffold):** `belay run --as student --events events/notes.sample.jsonl --route 'GET /records/count'` — replayed the loop (`AppState{seen: 1, due_at: 2}`), then dispatched the route → `4`.
- **Serve smoke (scaffold):** `grant --listen` in `.belay-policy`; `belay serve --listen 127.0.0.1:8765 --loop-events events/notes.sample.jsonl` → Landlock ABI 11 banner, 4 dispatchable routes; curl → `401 AuthError.denied` on all identity routes (correct rail, no session).

## The deltas vs test #1 — verdicts

- **(a) db insert path — WORKS END-TO-END, but undocumented.** `db.insert_for` ships (BUILTINS.md + `belay verbs`), the `rows` declaration creates the memberwise `Notes(...)` Row constructor, and it inserts into the demo ScratchDb at run (row id 11 appended after the 10 seeded rows). **The gap is documentation**: GRAMMAR.md still claims "an insert verb is a **named future extension**" (L1734/L4388) and "no in-language `Row` constructor" (L1731/L4386) and "the seam owns the **eight verbs**" (L4346, omitting insert_for). No worked example of `rows` + constructor + `insert_for` exists anywhere in docs. A fresh adopter cannot learn the insert path from prose — only from `belay verbs` + experiment.
- **(b) htmx door — CONFIRMED, exercised end-to-end.** `String.html` (BUILTINS documents the 5-metachar escape + idempotence + "the escape IS the decontamination"), `Hx.fragment(html: ...)` renders `text/html`, and a `Tainted<String>` body field escapes through `.html()` structurally (verified `<script>` and `&` escaping on the wire).
- **(c) composed runs (runloop + route dispatch) — GAP GONE.** `belay run --events FILE --route 'METHOD /path'` replays the loop, settles, then dispatches the route with a `--as` principal. Confirmed on the scaffold. (Test #1's F5 blocker is closed.)
- **(d) serve grant flow — CONFIRMED, one step.** The scaffold ships `.belay-policy` (zero grants) and a pre-initialized `.git`; the entire human step for serving is one `grant --listen` line. `--listen` then pre-authorizes loudly in the banner. (Still requires `--loop-events` when a runloop is present — that's a distinct rail, below.)
- **(e) F3/F4/F6 fixes — DOCUMENTED / TAUGHT.** F3 naming rule: taught (E_PARSE module==basename; README "lowercase letters, digits, _"). F4 flag ordering: taught (SKILLS.md "Flags precede the source"). F6 validate-verb: now an **honest named absence** — DIAGNOSTICS/GRAMMAR state "no in-language sanitize verb exists; the taint boundary is a trusted foreign whose declared return type is the validated shape", with `String.html` as the one in-language taint-consuming escape.

## What the rails caught (refusals that taught the fix)

1. `E_PARSE` "module name `ins` does not match the file basename `ins2`" → rename.
2. `E_WORLD` "`DbWrite` is not provided by world `demo` … capabilities in world `demo`: … DbCapability …" → use `db: DbCapability` (+ `Principal<R, Write>`), or declare a `world` with `capability DbCapability: DbRead, DbWrite` and `--world NAME`.
3. `E_TYPE` "arithmetic `+` is defined over Int; use `++` for string concatenation" → `++`.
4. `E_RUNLOOP_RUNTIME` "runloop `record_loop`: serve needs a durable input stream, but --loop-events was not given" → add `--loop-events`.
5. `E_POLICY` (implicit): `--listen`/`--as` refused until `grant` lines added to `.belay-policy` — the command line cannot create authority.

## Friction log (deduplicated, exact quotes)

1. **GRAMMAR.md L1734/L4388** "an insert verb is a **named future extension**" — stale vs shipped `db.insert_for`.
2. **GRAMMAR.md L1731/L4386** "there is deliberately **no in-language `Row` constructor**" — stale; the `rows` schema constructs.
3. **GRAMMAR.md L4346** "the seam owns the eight verbs (… `update_for`, `delete_for`)" — omits `insert_for`.
4. **No worked insert example** anywhere — the signature exists in BUILTINS, but nothing shows `rows` + `Notes(...)` + `insert_for` together; resolving it required experiment (and would otherwise have required reading source).
5. `E_WORLD` did not tell me the write surface is `db: DbCapability` + a `Principal<R, Write>` — the demo-world "read-only" prose (HISTORY "the demo world provides only DbRead") misled me; the demo ScratchDb actually accepts inserts now.
6. `E_RUNLOOP_RUNTIME` was the only signal that `serve` needs `--loop-events` for a runloop program (SKILLS table shows it, but the refusal is what teaches it).
7. `+` is Int-only; `++` is concat — a `belay verbs`-level statement of the operators is absent from the card (the E_TYPE hint is good, but you hit the wall first).

## What was skipped and why

- **`belay proof`** (z3 4.13.4 present): not run against my probes — the scaffold's laws are z3-free check-green, and proof was not needed to settle any of the five deltas. (Budget discipline.)
- **`belay build`** (C tier) and the **auth pack login flow**: out of scope; serve smoke used the interpreter, and routes correctly refused unauthenticated calls (`401`).
- **A full law/conformance claim beyond the scaffold's shipped laws** — the scaffold already carries `seen_reflexive`/`seen_nonnegative`; I did not add a new symbolic law (would have pulled in the proof gate for marginal delta value).

## The verdict

**Agent-usability: 4 / 5.**

A fresh adopter with only the public clone can go from `belay new` to a served, identity-enforced backend with CRUD + the htmx door in **~7 minutes**, and every wrong turn was caught by a loud, teaching diagnostic (E_PARSE/E_WORLD/E_TYPE/E_RUNLOOP_RUNTIME/E_POLICY) that named the next move. That is the language's agent-first thesis working as claimed. It is not 5/5 because the docs have visibly rotted against the shipped surface on exactly the newest, most-tested surface (the insert verb), forcing experiment where a worked example should be.

**Top-3 adoption blockers as of the public launch:**

1. **Doc-freshness regression on the insert path.** GRAMMAR.md (the "truth" document) contradicts the shipped `db.insert_for` in three places and still asserts "no in-language Row constructor"; there is no worked example. An agent keys on "insert verb is a named future extension" and either abandons the feature or resorts to source. **Fix: update GRAMMAR §RUN-3 + §S3 and add a SKILLS insert example.**
2. **The write surface is only discoverable by experiment.** `E_WORLD` names capabilities but doesn't say "for writes use `db: DbCapability` + `Principal<R, Write>`"; the "demo world is read-only" prose is now wrong for inserts. A one-line write example in SKILLS §3 closes this.
3. **Operator/string-operator knowledge is under-documented.** `+` is Int-only and `++` is concatenation, but no card states the operator surface up front; you learn it from an E_TYPE refusal. (Low severity, but it is the kind of cheap friction a fresh agent hits in the first minute of body-writing.)

**Net delta signal for the scoreboard:** the three test-#1 top blockers are closed at the *implementation* level — insert works, the htmx door works, composed runs work, and the serve grant is one step — but the *documentation* has not kept pace with the insert verb's landing, which is the single most likely thing to misdirect the next public adopter.
