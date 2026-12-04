author: agent:lead-architect (GLM-5.3-Flash), 2026-12-04

# Attendance hypothetical — Belay evaluation record

Context — origin: evaluation of Belay against the Black Mountain attendance app spec (Rails 8, `attendance_app` repo: attendance_records with codes P I L A C E, teacher-enterable P I L A C, admin-only E, daily_attendance_rollups, reconcile rake tasks, Google Classroom sync, legacy CSV import). Evaluation only; nothing built.

## 1. Verdict history

- **Whole-app rewrite: NO.** The cost center is the integration tail (Google OAuth + Classroom sync) and the CRUD/UI tax (forms, ERB, 19-table data layer) — ecosystem gaps, not language gaps. A dormant, feature-complete Rails app makes any rewrite strictly worse.
- **Spine carve-out: credible.** The attendance core (record → fold → rollup → report) is spine-shaped.
- **Greenfield-from-scratch: shortlisted but not selected.** It loses at the integration chapter.

## 2. Where Belay wins structurally (vs Rails)

- **Authority at the signature.** Role rules that Rails enforces by convention (admin-only E code) become checked structure. Refined honesty: identity MINTING is typed (Principal sealed, no constructor), but authorization decisions are explicit per-handler badge checks (`p.role()` readback — “a receipt is not a boundary”). The compiler guarantees the receipt exists and is examined.
- **Tainted request strings; bounded loops** (fail-closed `E_RUNTIME` above the declared cap); `db.scoped(p)` as the only row view; anti-oracle rule (missing ≡ not-yours); opaque rows (no fabrication); `public_write` requires `at_most` + tainted inputs.
- **Governance:** `belay check --headline` byte-identical consent surface; agents request authority via `obligations.json`, never grant.
- **Trace-pinned runloops:** arm coverage, per-event invariant, digest compare naming the first differing event, `ensures` over final state (`E_PIN_ENSURES`). A changed transition, dropped payload, or reordered fold fails CI.
- **Memory receipt:** 1M transitions / 2 mallocs / 999,999 reuse hits / 12,856 KB flat vs 501,784 KB unbounded (docs/MEMORY-AUDIT.md).
- **Deployment:** compiled binary, Landlock confinement after `bind` before `accept`.
- The Rails app's rollups are a mutable second source of truth kept honest by backfill/reconcile rake tasks; the pinned spine makes that bug class a CI failure instead.

## 3. The gap list (unchanged by the new material)

- **Google OAuth + Classroom API:** no HTTP client / JSON / JWT / OAuth ecosystem. Dominant effort share.
- **Forms-heavy UI + CRUD data layer:** no template story, no ORM/migrations/associations; 53 views + 630-line controller in the spec.
- **Compiled-tier JSON body binder missing** (`E_BUILD`; interpreter-tier `body NewClaim` exists — the gap is “one feature away,” not absent).
- **Scheduler absent BY DESIGN:** `Timer(now)` is data; deployment owns the clock. Nightly sync needs an external event source.
- **`identity.login` not compiled** (named limitation).
- **Onboarding economics + stability promise** (adoption multipliers).

## 4. The packs question (what would flip the decision)

Order: (1) net/http + JSON — everything else sits on them; (2) OAuth/auth pack; (3) CRUD ergonomics LAST — soundness-risky: ergonomics against opaque rows pulls against the security position; the rule is to add malleability without reopening fabrication/mass-assignment holes.

Effect: the packs flip greenfield attendance from clear-no to contested; they change the decision from “does the language fit” to “do I want to own a platform” (each pack = permanent maintenance liability; Rails' moat is accumulated patching). Post-packs: packs make Belay VIABLE, the spine makes it DISTINCTIVE. Remaining non-pack gaps: onboarding (second developer ships a route in a day?) and the stability/versioning promise.

Origin context worth recording: Belay was born to prevent the author's common web-backend security mistakes on gather-and-view data backends, and morphed into a real security position. The useful test: what fraction of the author's real backend work is spine-shaped? Attendance rollups: yes. Apsis: yes. Google sync: no. Generic CRUD: no.

## 5. The sketch: attendance event grammar + invariants (UNCHECKED SKETCH)

Spec source: the `attendance_records` unique index (student, course, school_day) + the check constraint on codes + daily rollups. Codes are mapped P=0 I=1 L=2 A=3 C=4 E=5 (A is the only non-present-like code; “excused is present”). The blocks are deliberately a sketch, not check-green.

```belay
// ---- attendance spine sketch — UNCHECKED (paper exercise) ----
// Codes as validated Ints: P=0 I=1 L=2 A=3 C=4 E=5.
// FRICTION-1: payload vocabulary is wire-bindable primitives only, so the
// domain's sealed code set degrades to Int + handler validation. A
// payload-typed enum would move this check into the grammar.

role Teacher
role Therapist
role Admin

type Cell {
  student: Int
  course: Int
  day: Int
  code: Int
  recorded_by: String
  seq: Int
}

type Attendance {
  cells: List<Cell>
  sealed_days: List<Int>   // FRICTION-2: keyed domain wants a map/set verb;
                           // List means O(n) membership scans charging fuel.
  seq: Int
}

fn boot() -> Attendance
{
  Attendance(cells: [], sealed_days: [], seq: 0)
}

// Invariant — evaluated after every ok transition by the pin.
fn consistent(a: Attendance) -> Bool
{
  is_at_least(a.seq, 0)
}
```

```belay
// Authority note: per-event Principals are runtime-minted, so code-value
// authority (E = admin-only) lands at the badge check, not the signature.
// The compile-time version of this rule lives one layer up: the HTTP layer
// exposes TWO routes with different Principal<Role> types —
//   POST /attendance-records (p: Principal<Teacher>, ...)
//   POST /excused-absences   (p: Principal<Admin>,  ...)
// and the runloop inbox only ever sees already-authorized events. The badge
// check is defense-in-depth, not the primary boundary.

enum AttendanceError {
  Forbidden
  Duplicate
  Sealed
  BadCode
}

fn on_recorded(p: Principal<Teacher>, a: Attendance,
               student: Int, course: Int, day: Int, code: Int)
  -> Result<Attendance, AttendanceError>
{
  let role: String = p.role()
  when is_not_equal(role, "Admin") and is_equal(code, 5) {
    Result.err(AttendanceError.Forbidden)   // E is admin-only
  } else {
    when member(a.sealed_days, day) {
      Result.err(AttendanceError.Sealed)
    } else {
      // replace-or-append the (student, course, day) cell; err(Duplicate) on
      // an unsealed double-record is the (student,course,day) unique index.
      // Sketch only — exact membership/replace verbs come from `belay verbs`.
      Result.ok({ a | seq = a.seq + 1 })
    }
  }
}

fn on_sealed(p: Principal<Admin>, a: Attendance, day: Int)
  -> Result<Attendance, AttendanceError>
{
  Result.ok({ a | sealed_days = append(a.sealed_days, day), seq = a.seq + 1 })
}

fn on_timer(a: Attendance, now: Int) -> Result<Attendance, AttendanceError>
{
  // special-Friday rules / term rollover — the spec's single open TODO.
  Result.ok(a)
}
```

```belay
enum AttendanceMsg {
  Recorded(student: Int, course: Int, day: Int, code: Int)
  Corrected(student: Int, course: Int, day: Int, code: Int)
  Sealed(day: Int)
  Timer(now: Int)
}

runloop attendance
  on inbox(AttendanceMsg)
  capacity 256
  drain at_most(1024)
  state Attendance
  init boot()
  invariant consistent
  pin "attendance.pin"
{
  when AttendanceMsg.Recorded(student, course, day, code) -> on_recorded(attendance, student, course, day, code)
  when AttendanceMsg.Corrected(student, course, day, code) -> on_corrected(attendance, student, course, day, code)
  when AttendanceMsg.Sealed(day) -> on_sealed(attendance, day)
  when AttendanceMsg.Timer(now) -> on_timer(attendance, now)
}
```

Laws paragraph: the law worth stating is the reconciliation identity — every rollup equals the fold of its events (“excused is present” as a counting law). This is an induction over the log, beyond the prover's arithmetic core; it lands at the RIGHT tier anyway: pin `ensures` over the final replayed state, verified on every replay. Arithmetic invariants (seq >= 0, counts non-negative) are prover/checker tier. Calendar realism (holidays, day_type) is deployment tier, outside the grammar.

## Checker's verdict on the sketch (one honest pass)

### Pass 1 (sketch syntax error — ours, not the language's): E_PARSE, `//` comments and missing module line

Invocation: `belay check /tmp/opencode/attendance_sketch.belay`, using the binary on PATH at `~/.local/bin/belay` (the M5b build), run from the repository root. One pass only; not fixed, not re-run.

Verbatim output (stderr, exit 2):

```json
{"code":"E_PARSE","line":1,"col":1,"message":"expected a declaration","hints":["expected one of: module, use, fn, route, foreign, verb, law, scope, type, enum, interface, impl, capability, world","found path `//`"]}
```

This pass is a self-inflicted sketch syntax error, not language friction. The leading `//` is not a comment in the current grammar (`#` is — docs/GRAMMAR.md, “Lexical rules”), and the file carries no `module ... exposing (...)` header, which M19 requires (module name = file basename). The parser reported the `//` token as a path and stopped at line 1. Recorded for honesty only; it is not evidence about Belay.

### Toolchain note for pass 2

Preparing pass 2 exposed an environment inconsistency: the PATH binary above is stale relative to the repo. It rejects the repo's own green reference program, `testdata/redteam/apsis_spine/src/apsis_spine.belay`, at its `role Student` line with the same “expected a declaration … found identifier `role`” shape, even though `role` is valid in docs/GRAMMAR.md and that file is the reference spine. The repo-built `./belay` (identical output to `go run ./cmd/belay`) checks `apsis_spine` `"ok":true`. Pass 2 therefore uses the repo compiler, not the stale PATH binary.

### Pass 2 (syntax corrected; semantics untouched)

Correction applied to the temp copy only: `//` → `#`, and `module attendance_sketch exposing ()` prepended. Nothing semantic changed — same roles, types, enums, handlers, runloop, pin declaration. A diff of pass 1 vs pass 2 shows only those edits.

Invocation: `./belay check /tmp/opencode/attendance_sketch.belay`, run from the repository root. Exit 2.

Verbatim output (stderr; three diagnostics in one JSON array):

```json
[{"id":"E_PARSE-1","code":"E_PARSE","line":60,"col":8,"message":"a when condition must be a Bool citation, not an expression","hints":["if/else was replaced by when/dispatch; run `belay migrate` to rewrite it","move the computation to a `let` or a condition verb","name the predicate so it can be reviewed: `let a_first = a < b`","cite a Bool verb, e.g. `when is_positive(n) { ... }`, or a Bool symbol"]},{"id":"E_RUNLOOP_HANDLER-1","code":"E_RUNLOOP_HANDLER","line":102,"col":8,"message":"invalid runloop handler `handler `on_corrected``: not declared","hints":["a handler is an ordinary named fn: `(state: S, payload...) -> Result<S, E>`","an identity-bearing handler puts an optional `p: Principal<...>` first","capability parameters must be covered by the loop's `with` clause"]},{"id":"E_PIN_MALFORMED-1","code":"E_PIN_MALFORMED","line":92,"col":1,"message":"runloop `attendance` pin record `attendance.pin` does not exist","hints":["generate it with `belay pin --update --events <trace>` beside the source","a pin is a committed sidecar: check it in with the source","the record is generated, never hand-written"]}]
```

Error classes: `E_PARSE`, `E_RUNLOOP_HANDLER`, `E_PIN_MALFORMED`.

Honest readout:

- `E_PARSE` (line 60) — the sketch wrote `when is_not_equal(role, "Admin") and is_equal(code, 5) {...}`. `when` wants a Bool citation, not an inline expression. This is expected sketch-shape incompleteness plus a small genuine ergonomic point: the role/code predicate has to be named or bound with `let`. The hints are explicit about the fix; not opaque.
- `E_RUNLOOP_HANDLER` (line 102) — `on_corrected` is referenced by the `Corrected` arm but never declared. Expected sketch incompleteness; not language friction.
- `E_PIN_MALFORMED` (line 92) — the `attendance.pin` sidecar does not exist. Expected and by design: a pin is a committed, generated record, and check refuses an absent one. This confirms the fail-closed pin requirement rather than contradicting anything.
- Not reached: unknown builtins (`member`, `append`) and unknown verbs. The pass produced no diagnostics for them, so it neither confirms nor denies them. No claim is made.

One-line read: the diagnostics were instructive — each names a line and a concrete fix — not opaque.

## 6. Where the guarantees land

| Layer | What it carries |
|---|---|
| Compiler/checker | sealed Principal minting, tainted strings, closed arm set, drain bounds, unpinned-loop refusal |
| Prover | arithmetic invariants (counts non-negative), proven min/max |
| Runtime belt | trip counts fail-closed, badge role readback, `E_RUNTIME` |
| Pin | determinism, arm coverage, per-event invariant, digest (first differing event), `ensures` over final state |
| NOT CHECKED | code-to-char mapping, calendar realism, Google sync, form/UI correctness |

## 7. Friction list (the real deliverable)

- **FRICTION-1** — payload vocabulary is primitives-only, so the domain's sealed code set degrades to validated Ints.
- **FRICTION-2** — keyed state: attendance is keyed by student×course×day, but List-only state means O(n) scans charging fuel; the domain wants a map/set verb.
- **FRICTION-3** — code-value authority is a runtime badge-check at the loop; compile-time only at a split-route boundary (document the pattern).
- **FRICTION-4** — the reconciliation law is induction; it correctly lands as pin `ensures`, but be honest that this is runtime-verified-per-replay, not proven.
- **FRICTION-5** — corrected pass (pass 2), verbatim; not fixed. Pass 1's `E_PARSE` was self-inflicted sketch syntax (`//` comments, no `module` line), not language friction, and is excluded from this finding. Pass 2 (syntax only; semantics untouched) produced three classes: `E_PARSE` (line 60 — inline `when` expression; `when` wants a Bool citation, and the hints name the fix), `E_RUNLOOP_HANDLER` (line 102 — `on_corrected` undeclared, expected sketch incompleteness), and `E_PIN_MALFORMED` (line 92 — `attendance.pin` sidecar absent, the expected fail-closed pin requirement). The pass reported nothing about `member`/`append`/unknown verbs, so it neither confirms nor denies them.

  Verbatim pass-2 output:

```json
[{"id":"E_PARSE-1","code":"E_PARSE","line":60,"col":8,"message":"a when condition must be a Bool citation, not an expression","hints":["if/else was replaced by when/dispatch; run `belay migrate` to rewrite it","move the computation to a `let` or a condition verb","name the predicate so it can be reviewed: `let a_first = a < b`","cite a Bool verb, e.g. `when is_positive(n) { ... }`, or a Bool symbol"]},{"id":"E_RUNLOOP_HANDLER-1","code":"E_RUNLOOP_HANDLER","line":102,"col":8,"message":"invalid runloop handler `handler `on_corrected``: not declared","hints":["a handler is an ordinary named fn: `(state: S, payload...) -> Result<S, E>`","an identity-bearing handler puts an optional `p: Principal<...>` first","capability parameters must be covered by the loop's `with` clause"]},{"id":"E_PIN_MALFORMED-1","code":"E_PIN_MALFORMED","line":92,"col":1,"message":"runloop `attendance` pin record `attendance.pin` does not exist","hints":["generate it with `belay pin --update --events <trace>` beside the source","a pin is a committed sidecar: check it in with the source","the record is generated, never hand-written"]}]
```

## 8. Filing note

Aspires to the same treatment as `testdata/redteam/apsis_spine` (`check.expect` + `run.expect`) once the friction closes. Stored as README only, deliberately — a non-green `.belay` in `testdata` would pollute harness globs.
