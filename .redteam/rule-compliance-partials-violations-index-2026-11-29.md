# Where every PARTIAL and VIOLATION was found — Belay @ `b6bae57`

- **Date:** 2026-11-29
- **Companion to:** [`rule-compliance-audit-2026-11-29.md`](rule-compliance-audit-2026-11-29.md) (the full audit report; finding IDs F1–F22 are defined there)
- **Normative rules:** Obsidian vault `topics/programming/security-first-agent-first-language-design.md` → `## Design rules (the distilled book)` (session 88, nine rules P1–P4 / S1–S3 / A1–A2)
- **Marks:** **R** = reproduced at HEAD in this audit; **S** = primary-source static trace. Nothing here was edited; all paths are relative to the repo root unless they start with the vault note name.

This file answers one question only: for each non-passing rule, exactly where in the code/docs the evidence lives.

---

## Violations (2 rules)

### S2 — Bind trust to content, never to spelling — **VIOLATION**

| Finding | Severity | Exact locations | What is there | Status |
|---|---|---|---|---|
| F2 root root is forgeable | High | `check/policy.go:12-17`, `:193-236` (`ResolvePolicy`), `:206-209` (sibling-only refusal), `:221-223` (stop at repo root); `check/audit.go:201-250`, `:273-286` (`fileExists(.git)`), `:20` ("agent cannot grant itself trust"), `:332-335` (self-computable `ForeignHash`); `cmd/belay/main_test.go:41-67` (`writeRepoProgram` — the test suite impersonates a human root); `check/policy_test.go:77-97` | Only test is "not beside source" + any `.git` entry; no HEAD, signature, owner, mode or tracked-file check. No-grant root policy + outer `grant --allow-unaudited-trusted` was honored for a root-level source. | **R** (root-level variant); **S** (faked `.git` variant) |
| F3 `--fs-real` roots are agent-writable | High | `cmd/belay/run.go:214-218`, `:239`, `:296-301`; `interp/fsreal.go:93-142`; `check/policy.go:19-33` (flags + argon only); `docs/GRAMMAR.md:2230-2234` ("no self-service widening") | `ResolveFSRoots` accepts any existing absolute directory; no policy/root cross-check. Doc claim is false. | **S** |
| F6 executing artifact not bound | High | `check/audit.go:24-37` (`binary_sha256` optional); `interp/foreign.go:93-98`, `:227-236`, `:283-291` (enforced only when present); `cmd/belay/run.go:63-64` (`--foreign NAME=path`, ungoverned); `.belay-audit:15` (no pin); `docs/AUTH-AUDIT.md:246-248`, `:260-270` ("declaration-only grant"); `interp/m37_test.go:26-42` | Declaration hash is consulted; binary hash is optional; a substituted binary runs trusted with only a loud preamble line. | **S** |
| F10 `--allow-vacuous` ungoverned | High | `cmd/belay/main.go:509`, `:624`; `check/policy.go:39-45` (`GovernedFlags` omits it); `cmd/belay/main_test.go:618-625` (expects exit 0 with no grant) | A gate-weakening flag converts proof exit 3 → 0 with no human file. | **S** |

### S3 — Scoping is total — **VIOLATION**

| Finding | Severity | Exact locations | What is there | Status |
|---|---|---|---|---|
| F1 `DbScope` escapes via `spawn` | Critical | `docs/GRAMMAR.md:3052-3060` (R6 forbids return/field/channel/spawn); `check/scope.go:831-876` (return + widen only); `check/check.go:2397-2399` (channel send = ordinary flow), `:2618-2626` (spawn arg = ordinary flow); `interp/sched.go:253-289` (scope copied into task, no guard) | `fn worker(s: DbScope<Student>)` spawned with `s` → `check: {"ok":true}`. | **R** |
| F1b scope key types unenforced | High | `check/scope.go:24-33`, `:559-569` (`checkScopeKey` vs `Unknown`); `interp/scope.go:107-119` (`argInt` only) | `scope Student(code: String)` + `s.row("abc")` checks clean, fails at run. | **S** |
| F3 fs-root widening | High | same as F3 above | One human grant authorizes a source-declared `fs_root: "/"`; the bound is structural in source, not in the human grant. | **S** |

---

## Partial rules (6)

### P1 — The signature is the review surface — **PASS with near-misses**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F17 law PROVEN does not bind the body | `check/proof.go:418-457` (`lawTargets` matches parameter *types*), `:459-479` (`lawVC` declares consts + uses contracts, never translates the body) | A law proof checks claim consistency, not the body; P1's gloss ("machine proves the body respects them") is satisfied by the separate body checker, not by the law. | **S** |
| F19 generated obligations hidden | `cmd/belay/main.go:129-137` (`summary` has `FieldChecks`/`Claims` only), `:379-400` (`--obligations` reveals `LiveObligations`/`RequiresDischarge`) | Default review surface omits two obligation classes. | **S** |
| F1 DbScope | `check/scope.go:831-876` (see S3) | A scope in a signature does not constrain where it may flow. | **R** |
| Confirmed good | `testdata/identity/auth_core.belay:29-32` (bounds/accepted_risk), `syntax/parse.go:664`, `:950-955` (`binds_identity`), `check/scope.go:681-712` (`Principal<Role>` / `Session<Guest>` typestate) | Authority really is declared where a reviewer reads it. | **S** |

### P2 — Undecided teaches, refuted rejects — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F4 build door green on refuted claim | `cmd/belay/build.go:17-19` ("identical to `belay run`"), `:61-87` (bare `CheckWithOptions` + `AllowUnauditedTrusted: true`, no `gateProject`); `cmd/belay/gate.go:9-24`, `:36-66`; `check/check.go:1945-1949` (bare check refuses capability enforcement); `cmd/belay/wave3_gate_test.go:8-58` (three doors only) | `check testdata/redteam/w3_call_requires.belay` → `E_COUNTEREXAMPLE`, exit 2; `build` → exit 0. | **R** |
| F5 `Validated<T>` minted from `Unknown` | `check/check.go:1991-1994`, `check/taint.go:142-145`, `testdata/taint/sanitized.belay:11-13` | Tainted input reaches a `Validated<Sql>` sink with `check: ok:true`. | **R** |
| F11 door asymmetry undocumented | `design.md:82` (P2 text), `:88` (S1 text); `cmd/belay/gate.go:43-50`; `cmd/belay/main.go:621-627` (proof exit 3); `check/summary.go:62-66` (field guard INFO); `cmd/belay/test.go:246-257`, `:274-284`; `docs/GRAMMAR.md:1472` ("at every door"); `cmd/belay/m34_test.go:43-71` (pins check + run only); `check/check.go:19-23`, `check/project.go:1265-1267` (stale comments) | Undecided assumptions block only under `RequiresDischargeFor`; guarantees advisory; exit codes disagree across doors. | **S** |
| F15 sampled-only `test` exits 0 | `cmd/belay/test.go:166-176`, `:181-197`; `docs/GRAMMAR.md:2348-2352`; `README.md:733-738` | JSON honest, process gate green; documented "all-pass CI bar" has no tool-side enforcement. | **S** |

### P3 — Provability only grows — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F7 M30 `pass`→`sampled` missing from ledger | `docs/GRAMMAR.md:1432-1439` (ledger definition + "maintained ledger"), `:1441-1480` (only M22/M26/M34); `README.md:638-639`, `:734-738`, `:2550-2564`; `docs/GRAMMAR.md:2416-2421` (the M30 downgrade) | A green verdict was honestly weakened because the old green was unsound — the ledger's own definition — but it has no entry. | **R** (doc cross-check) |
| F21 monotonicity not machine-checked | `docs/GRAMMAR.md:1432-1439` | Ledger append-only by convention; no replay of previously-PROVEN claims across commits. | **S** |
| Confirmed good | `docs/GRAMMAR.md:1441` (M22), `:1456` (M26), `:1468` (M34); pins `check/bitblast_test.go:197`, `check/proof_test.go:17`, `cmd/belay/main_test.go:490`, `check/proof_test.go:56`, `cmd/belay/m34_test.go:47`, `check/m34_test.go:85` | Three named retractions with narrowing, rationale and passing pins. | **R** (targeted `go test` passed) |

### P4 — Policies provable, mechanisms auditable — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F8 lifetime policy in foreign env | `authcore/session.go:266-282` (`TTLFromEnv`, silent default), `:109`, `:113`, `:116-125`; `cmd/auth-core/main.go:17`, `:97`, `:128`, `:86`, `:123-126`; `check/policy.go:39-45`; `.belay-policy:20-24` (single blanket `--foreign-env`); `cmd/belay/run.go:143-145`, `:152-155`; `interp/foreign.go:343-356`; `docs/AUTH-AUDIT.md:108-110` | Authority lifetime changes from operator shell with no policy grant or preamble. | **S** |
| F6 declaration-only grant | `check/audit.go:24-37`; `.belay-audit:15`; `docs/AUTH-AUDIT.md:246-248`, `:260-270` | Shipped grant does not content-pin the executable. | **S** |
| Confirmed good | `authcore/authcore.go:1-9`, `:95-118`; `docs/AUTH-AUDIT.md` (whole-package audit) | The seam boundary is explicit and honestly documented. | **S** |

### S1 — Fail closed — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F4 build bypass | same as P2/F4 above | A refuted assumption is green at a shipped door. | **R** |
| F14 invalid/duplicate Argon silent at static doors | `check/policy.go:68-74`, `:134-143` (records `InvalidArgon`/`DuplicateArgon`); `cmd/belay/main.go:156-161` (only consumer — run), `:350-359` (check gate), `:545-554` (proof gate); `cmd/belay/policy.go:63-79` | Policy `argon_max_mib 16`: check/proof clean; run prints the loud fallback line. | **R** |
| F15 sampled exit 0 | same as P2/F15 above | `sampled`/`unproven`/`unsampleable` pass the process gate. | **S** |

### A1 — Every rejection local, cheap, points at next move — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F12 no flow trace in counterexample | `errors/errors.go:477-488` (model values + two repairs only); `check/proof.go:40`, `check/contractclaim.go:108` (call sites pass claim + model); `design.md:94` ("counterexamples tracing the failing flow") | Witness without a route through the program. | **S** |
| F13 "cheap" unmeasured | `README.md:1072-1076`; `cmd/belay/main.go:402-406` (recovery left to caller's loop); `design-rule-review.md:91` ("friction claims are measured, not asserted") | No first-shot/recovery metric. | **S** |
| F16 newest attacks not fixtures | `.redteam/fixtures/README.md:1-6`, `:15-17`, `:60-65`; `.redteam/findings-hungerg-repo-audit-b6bae57.md:55-68`, `:109-139`; `.redteam/findings-spec-hungerg-free-b6bae57.md:15-28`, `:41-48`, `:67-77`, `:97-108` | Critical/high attacks at HEAD are inline prose only; no fixture files. | **S** |
| F18 migration semantics drift | `migrate/migrate.go:303-369` (no-`else` → `when` with no else), `:559-631` (dotted-field sort scan ignores struct bodies); `interp/interp.go:415-467`; `docs/GRAMMAR.md:265-269`, `:327-338` | Legal no-`else` `if` migrates into a runtime fallthrough crash; String fields mistyped. | **S** |
| F22 formatter drops comments | `README.md:2573-2574` | Documented limit; AST does not retain comments outside bodies. | **S** |
| Confirmed good | `errors/errors.go:1203` (did-you-mean), `:451-469` (typed holes with expected type + repairs), `:477-488` (concrete models) | Core diagnostics are implemented. | **S** |

### A2 — Knobs declared, not ambient — **PARTIAL**

| Finding | Exact locations | What is there | Status |
|---|---|---|---|
| F8 TTL ambient | `authcore/session.go:266-282`, `:269`; `cmd/auth-core/main.go:17`, `:97`, `:128`; `README.md:1849-1855` (declares only Argon); `check/policy.go:39-45` | Authority-relevant env not declared or granted. | **S** |
| F4b Argon read at package init | `authcore/authcore.go:86`; mitigated `cmd/belay/run.go:165`, `:246-253`; `interp/foreign.go:336-356` | Ambient read in every importing process; safe only on the policy-gated run path. | **S** |
| Other ambient authority reads | `authcore/session.go:109`, `:113`; `cmd/auth-core/main.go:86`, `:123-126`; `interp/foreign.go:337` (`PATH`) | Key/state dir/users/OIDC all ambient in the foreign. | **S** |
| F10 `--allow-vacuous` | `cmd/belay/main.go:509`, `:624`; `check/policy.go:39-45` | Gate-weakening knob absent from grant inventory. | **S** |
| F14 Argon silent at check/proof | same as S1/F14 above | Declared knob's invalid value unreported at two doors. | **R** |
| F20 hardcoded solver budget | `cmd/belay/gate.go:36` (`2 * time.Second`); `cmd/belay/main.go:506` (`--timeout` on proof only) | Magic constant at the shared gate. | **S** |
| Confirmed good | `README.md:1849-1855`; `check/policy.go:29-32`, `:130-162`; `cmd/belay/run.go:165`, `:252` | Argon ceiling is the clean A2 instance: declared, bounded, loud, policy-over-ambient. | **S** |

---

## Status-honesty locations (not a numbered rule, but load-bearing)

| Stale claim | Contradicting source | Supersession marker in repo? |
|---|---|---|
| `README.md:8` "M32 implementation"; `docs/GRAMMAR.md:1-3` "Status: M28b" | M33–M39 sections through `README.md:1265` | No |
| `README.md:2111-2114` "no `spawn` … until M28"; `:2097-2100` capability args unchecked; `:2120-2122` fs unconfined | `README.md:494-554`, `:307-311`, `:252-262`, `:824-884` | No |
| `README.md:319-321`, `docs/GRAMMAR.md:1637-1638` policy "decided, not landed" | `README.md:1233-1265`; vault session 89 `:1551` | Vault yes (`:1552`); repo no |
| `README.md:2187` "no third-party dependencies" | `go.mod:5`, `:7` | No |
| `README.md:2166` "46 pinned verdicts"; `cmd/belay/test.go:139` "45" | 68 sidecars; `README.md:1432` | No |
| `cmd/belay/build.go:17-19` "identical to `belay run`" | `build.go:61-87` (no `gateProject`) | No |

---

## Quick reading guide

- Want the shortest proof that S2 is broken → `check/policy.go:221-223` + the root-level reproduction in F2.
- Want the shortest proof that S3 is broken → `check/scope.go:831-876` + the `spawn` reproduction in F1.
- Want the shortest proof that P2/S1 has a fourth door → `cmd/belay/build.go:61-87` + the check-vs-build reproduction in F4.
- Want the shortest proof that P3's ledger is incomplete → `docs/GRAMMAR.md:1432-1440` beside `README.md:638-639`.
- Want the shortest proof that A2 leaks authority → `authcore/session.go:266-282` beside `check/policy.go:39-45`.

*All locations are from HEAD `b6bae57`. No file cited here was modified by this audit.*
