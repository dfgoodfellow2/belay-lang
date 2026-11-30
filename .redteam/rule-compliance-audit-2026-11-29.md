# Full rule-compliance audit — Belay @ `b6bae57`

- **Date:** 2026-11-29
- **Target:** `~/Projects/Personal/belay`, HEAD `b6bae57` (clean tracked tree; untracked `.redteam/*`, `README.draft.md`, `scratch/*` treated as user work and left untouched)
- **Normative rule source:** Obsidian vault `topics/programming/security-first-agent-first-language-design.md` → `## Design rules (the distilled book)` (session 88; nine rules P1–P4, S1–S3, A1–A2). Mirrors checked: `security-first-agent-first-language-manifest.md` § `The distilled rules (the book)`; repo `README.md` § `Design rules (the distilled book)`; `docs/GRAMMAR.md` §§ 1410–1428.
- **Prior art integrated:** the M39 compliance audit (4 violations closed, 8 near-misses — journal `2026-11-27-m39-policy-file-landed.md`), and the independent `b6bae57` audits in `.redteam/findings-*-b6bae57.md` and `.redteam/agent-review-handoff.md`.
- **Method:** three read-only parallel rule-cluster audits (SAFE / PROVABLE / AGENT-FIRST+honesty) plus independent empirical re-verification by the lead of every High/Critical finding. A finding marked **R** was reproduced at HEAD in this pass; **S** is a primary-source static trace. No source file was modified by this audit.

---

## 1. Executive summary

**Baseline:** `go test ./...` green; targeted P3 retraction tests green; `go vet`/`gofmt` were not re-run here (prior audit: clean).

The M39 fixes are real and mostly held. But the repository does **not** currently comply with the distilled book. Two rules are in outright violation, seven are partial, one passes with near-misses:

| Rule | Verdict | One-line basis |
|---|---|---|
| **P1** signature is the review surface | **PASS (near-misses)** | Authority/bounds are declared in signatures (`binds_identity`, `Principal<Role>`, field claims); generated obligations hidden from default output; a law's PROVEN does not bind the body. |
| **P2** undecided teaches, refuted rejects | **PARTIAL — one violating door** | check/run/test/proof enforce refutation, but `belay build` emits a binary for a program check rejects with `E_COUNTEREXAMPLE` (**R**). |
| **P3** provability only grows | **PARTIAL** | Ledger with three named retractions exists, but M30's `pass`→`sampled` downgrade is missing from it (**R**) and monotonicity is convention, not a check. |
| **P4** policies provable, mechanisms auditable | **PARTIAL** | Seam is explicit and audited, but session-lifetime policy is an ambient foreign env var and the shipped grant is declaration-only. |
| **S1** fail closed | **PARTIAL** | `build` is a silently green fourth door; invalid `argon_max_mib` silent at check/proof (**R**); `test` exits 0 on `sampled`-only. |
| **S2** bind trust to content, never spelling | **VIOLATION** | The human-grant root is forgeable (any `.git` marker); binary pin is optional; `--fs-real` roots are agent-writable; `--allow-vacuous` is ungoverned. Root-level source escape reproduced (**R**). |
| **S3** scoping is total | **VIOLATION** | `DbScope` escapes via `spawn` with `check: ok` (**R**); a single `--fs-real` grant authorizes any source-declared root, including `/`. |
| **A1** local, cheap, next-move rejection | **PARTIAL** | Structured diagnostics, did-you-mean, typed holes and concrete models are real; counterexamples do not trace the failing flow, and "cheap" is unmeasured. |
| **A2** knobs declared, not ambient | **PARTIAL** | Argon ceiling is a clean instance; `BELAY_AUTH_TTL_SECONDS` silently changes authority lifetime; `--allow-vacuous` weakens a gate with no grant. |

**Counts (consolidated, deduplicated):** 1 Critical, 9 High, 8 Medium, 4 Low.

**The single most important fact:** S2's trust root is enforced by path convention, not by anything an agent cannot write. Every gate-weakening grant hangs from that convention. This is a larger hole than any individual checker bug, because it makes the human-authorship story false at HEAD.

**Where the prior audit was wrong:** M39 recorded P2 and S3 as PASS outright. Both are refuted here (F1, F3, F4).

**Exact locations for every PARTIAL / VIOLATION:** see the companion index [`rule-compliance-partials-violations-index-2026-11-29.md`](rule-compliance-partials-violations-index-2026-11-29.md), which maps each non-passing rule and finding ID to the precise `file:line` evidence and reproduction status (**R** = reproduced at HEAD, **S** = static trace).

---

## 2. Findings register

Ordered by severity. Rule tags use the distilled book's pillar+letter citations.

### F1 — CRITICAL [S3][P1] `DbScope` escapes its request lifetime via `spawn` (**R**)

A scope is documented as not a return type, record field, channel payload, or spawn argument (`docs/GRAMMAR.md:3052-3060`). The checker only rejects returns and widening; same-typed scopes pass ordinary flow checking.

- **Evidence:** `check/scope.go:831-876` (return/widen only); `check/check.go:2397-2399` (channel sends as ordinary flow); `check/check.go:2618-2626` (spawn args as ordinary flow); `interp/sched.go:253-289` (scope copied into a task with no guard).
- **Reproduced:** minimal program with `fn worker(s: DbScope<Student>)` called via `spawner.spawn("worker", s)` → `belay check` returned `{"ok":true}`.
- **Impact:** request-scoped authority outlives its request; R6/S3 defeated.
- **Fix:** one contextual scope-escape predicate applied to record fields, construction/update, channel element types, and spawn args; runtime refusal as defence in depth; one regression per forbidden position.
- **Also:** declared scope key types are collected but never enforced (`check/scope.go:24-33,559-569`; runtime `argInt` only) — a String-key scope checks clean and fails at run (prior spec finding #4, **S**).

### F2 — HIGH [S2] The "human-owned" grant root is forgeable (**R** for the root-level variant)

`ResolvePolicy`/`ResolveAuditConfig` only check that the grant file is not *beside* the source and that an ancestor contains an entry named `.git`. There is no HEAD verification, signature, ownership, mode, or tracked-file check.

- **Evidence:** `check/policy.go:193-236` (`findRepoRoot` stop at `.git`); `check/audit.go:201-250,273-286`; sibling-only refusal `check/policy.go:206-209`; the code itself says "human-owned **by convention**" at `check/policy.go:12-17`.
- **Reproduced (root-level escape):** a source directly at repo root with a no-grant root `.belay-policy` and an outer `/tmp/.../.belay-policy` containing `grant --allow-unaudited-trusted` → `belay run --allow-unaudited-trusted` exited 0 with `policy: grant ... pre-authorized by /tmp/.../.belay-policy`. The same source moved into `src/` correctly returned `E_POLICY` (exit 2). So root-level sources skip the repository's own grant.
- **Static variant (S):** an agent with write access can create `<dir>/.git` (a bare directory is enough), write its own `.belay-policy` and `.belay-audit`, and compute the `ForeignHash` of its own `foreign trusted` declaration (`check/audit.go:332-335`). The test suite itself performs this impersonation: `cmd/belay/main_test.go:41-67` (`writeRepoProgram`). This collapses the "agent cannot grant itself trust" claim at `check/audit.go:20`.
- **Fix:** require a valid `.git/HEAD` and a grant identity bound outside agent write scope (signed/keyed MAC, or tracked-and-verified artifact); treat `srcDir == repoRoot` as the canonical root case and never walk above it; downgrade the wording everywhere to "location-restricted convention" if the stronger claim is not implemented.

### F3 — HIGH [S3][S2] `--fs-real` grants a flag, not a scope

One human `grant --fs-real` authorizes whatever `fs_root` the agent writes in the source world; `ResolveFSRoots` accepts absolute roots subject only to existence and directory-ness.

- **Evidence:** `cmd/belay/run.go:214-218,239,296-301`; `interp/fsreal.go:93-142`; policy format `check/policy.go:19-33` has flags + argon only, no roots. `docs/GRAMMAR.md:2230-2234` claims no self-service widening — false.
- **Static repro (S):** change a world's `fs_root` from `./data` to `/`; the same grant now authorizes host-wide I/O; the preamble records the widening but does not prevent it.
- **Fix:** put allowed roots (or hashes/prefixes) in `.belay-policy` and verify `ResolveFSRoots` output is a subset before `gym.SetRealFS`.

### F4 — HIGH [S1][P2] `belay build` bypasses the shared gate (**R**)

`cmd/belay/build.go:17-19` claims "The check pipeline is identical to `belay run`", but `runBuild` calls `check.CheckWithOptions` + `AllowUnauditedTrusted: true` directly and never calls `gateProject` (`cmd/belay/gate.go:9-24,36-66`), which is used by check (`main.go:360`), run (`run.go:181`) and test (`test.go:217`). The bare check explicitly refuses to enforce capability requirements (`check/check.go:1945-1949`), so call obligations, M34 discharge, GET-route write safety and E_NO_CAP are not enforced at build.

- **Reproduced:** `go run ./cmd/belay check testdata/redteam/w3_call_requires.belay` → `E_COUNTEREXAMPLE`, exit 2; `go run ./cmd/belay build ... -o /dev/null` → exit 0.
- **Fix:** route `runBuild` through `gateProject` before lowering (C-backend foreign refusal stays as the backend-specific check); add `build` to `TestWave3ThreeDoorsAgree`, which currently tests three doors (`cmd/belay/wave3_gate_test.go:8-58`).

### F5 — HIGH [P2][S1] `Validated<T>` can be minted from `Unknown` (**R**)

An ordinary function declaring `Validated<Sql>` can return an unresolved capitalized call; the call becomes `Unknown` and flows into every type, laundering taint without a proof or audited validator.

- **Evidence:** `check/check.go:1991-1994` (`Unknown` for unresolved type-namespace calls); `check/taint.go:142-145` (`Unknown` accepted anywhere); `testdata/taint/sanitized.belay:11-13` uses the same shape.
- **Reproduced:** minimal `fake_sanitize` + `sink` program returned `check: ok: true`.
- **Fix:** ordinary functions must not mint `Validated<T>` through `Unknown`; require a proof-bearing validator contract or audited foreign sink.

### F6 — HIGH [S2][P4] The executing artifact is not bound by the grant

`binary_sha256` is optional in `.belay-audit`; enforcement only runs when present (`interp/foreign.go:93-98,227-236,283-291`). The repo's own `.belay-audit:15` is declaration-only, and `--foreign NAME=path` (`cmd/belay/run.go:63-64`) is not governed by policy. S2 explicitly requires the hash to cover the binary that executes.

- **Evidence:** `check/audit.go:24-37`; `docs/GRAMMAR.md:3282-3284`; `docs/AUTH-AUDIT.md:246-248,260-270` calls the shipped grant "declaration-only"; `interp/m37_test.go:26-42` proves a mismatch is refused only when a pin exists.
- **Fix:** make `binary_sha256` mandatory for `foreign trusted` (E_FOREIGN when absent), or require a distinct human grant to accept a declaration-only seam.

### F7 — HIGH [P3] M30's `pass`→`sampled` downgrade is missing from the P3 ledger (**R**)

The ledger defines a retraction as a green claim honestly weakened because the old green was unsound (`docs/GRAMMAR.md:1432-1439`). `README.md:638-639`, `:734-738` and `docs/GRAMMAR.md:2416-2421` record exactly such a downgrade (M29 `pass` → M30 `sampled`), but the maintained ledger lists only M22, M26 and M34 (`docs/GRAMMAR.md:1441-1480`; README `:2550-2564`). "Provability only grows ... checkable here, not re-derived from milestone prose" is therefore false for this change.

- **Fix:** add an M30 entry naming the narrowed guarantee, why sampling-as-pass was unsound, and pins (`cmd/belay/test.go:274-284`, `interp/lawsample.go:30-39`), and update "three retractions" to four — or explicitly narrow the ledger to proof verdicts only.

### F8 — HIGH [A2][P4] Session lifetime — a policy decision — is an ambient env read

`authcore.TTLFromEnv()` reads `BELAY_AUTH_TTL_SECONDS` with a silent default (`authcore/session.go:266-282`), used on both login and OIDC paths (`cmd/auth-core/main.go:17,97,128`). The declared-knob surface names only `BELAY_ARGON_MAX_MIB` (`README.md:1849-1855`; `check/policy.go:39-45`) and `--foreign-env` is a single blanket grant (`.belay-policy:22`). A deployment can silently change authority lifetime from the operator shell with no grant, preamble, or human artifact.

- **Related (A2, Medium):** `authcore/authcore.go:86` reads `BELAY_ARGON_MAX_MIB` at package init in every importing process. Mitigated for policy-gated `belay run` (`run.go:165,246-253`) but a bare `cmd/auth-core` remains ambient-only. Other ambient reads: `BELAY_AUTH_KEY`, `BELAY_AUTH_STATE_DIR`, `BELAY_AUTH_USERS`, OIDC vars (`authcore/session.go:109,113`; `cmd/auth-core/main.go:86,123-126`).
- **Fix:** add `session_ttl_seconds` to `.belay-policy` (or the declared world), forward it from the driver, and remove the direct env read from the foreign's authority path — or record it as a named accepted risk with an owner.

### F9 — HIGH [honesty/P2] The repo cannot answer "what is true now"

No `docs/STATUS.md` exists; the newest status lives in a vault outside the repo. Stale, load-bearing claims at the agent's entry point:

| Stale claim | Contradicting primary source |
|---|---|
| `README.md:8` "M32 implementation"; `docs/GRAMMAR.md:1-3` "Status: M28b" | M33–M39 status sections through `README.md:1265` |
| `README.md:2111-2114` "no `spawn` … until M28"; `:2097-2100` capability args unchecked; `:2120-2122` fs paths unconfined | `README.md:494-554`, `:307-329`, `:824-884` |
| `README.md:319-321`, `docs/GRAMMAR.md:1637-1638` policy "decided, not landed" | `README.md:1233-1265`; vault session 89 reconciled, repo docs never did |
| `README.md:2187` "no third-party dependencies" | `go.mod:5,7` (`x/crypto`, `x/sys`) |
| `README.md:2166` "46 pinned verdicts"; `cmd/belay/test.go:139` "45" | 68 sidecars; `README.md:1432` says 68 |
| `cmd/belay/build.go:17-19` "identical to `belay run`" | F4 above |

The vault has a good append-only "superseded by session N" convention (`security-first-agent-first-language-design.md:1552`); it stops at the vault boundary. **Fix:** generated status block + verify-only drift check; "superseded by M##" markers at the four sites; correct counts and dependency line.

### F10 — HIGH [S2][A2] `--allow-vacuous` weakens a gate with no grant (Medium→High by principle)

M26 made vacuity exit 3; `--allow-vacuous` converts that to exit 0 (`cmd/belay/main.go:509,624`). A2: "a knob that weakens a gate is a grant (S2), not tuning." The flag is absent from `GovernedFlags` (`check/policy.go:39-45`) and `enforcePolicy`; `cmd/belay/main_test.go:618-625` passes it with no policy grant and expects exit 0. **Fix:** add it to the governed inventory and require a grant.

### F11 — MEDIUM [P2] The assumption/guarantee asymmetry is undocumented and the doors disagree

Canonical P2 (`design.md:82`) lumps all undecided obligations together; S1 (`:88`) says every obligation is enforced or a check-time error — literally contradicted by advisory guarantees. The implemented matrix is narrower and door-dependent:

| Obligation | check/run/test | proof | build |
|---|---|---|---|
| undecided call obligation | advisory unless `RequiresDischargeFor` (`gate.go:43-50`) | exit 3 (`main.go:621-627`) | not checked (F4) |
| undecided field guard | INFO (`check/summary.go:62-66`) | — | not checked |
| undecided ensures/law | non-fatal INFO | non-pass verdict | not checked |

`docs/GRAMMAR.md:1472` claims "exit 2 at every door"; the only pin checks check and run (`cmd/belay/m34_test.go:43-71`). Stale comments: `check/check.go:19-23` ("violated claim is a warning here") and `check/project.go:1265-1267` ("check surfaces only definite violations"). **Fix:** write the real class × door × exit matrix into P2/S1 and refresh the comments.

### F12 — MEDIUM [A1] Counterexamples do not trace the failing flow

Canonical A1 (`design.md:94`) requires "counterexamples tracing the failing flow." `errors/errors.go:477-488` emits claim + model values + two repairs; call sites `check/proof.go:40`, `check/contractclaim.go:108` pass only claim and model. No path/constraint chain exists. **Fix:** optional trace field on `Counterexample`, populated from the VC assumption chain.

### F13 — MEDIUM [A1] "Cheap" is asserted, not measured

`README.md:1072-1076` claims feedback in hundreds of ms; `cmd/belay/main.go:402-406` explicitly leaves recovery outcomes to the caller's loop; no first-shot/recovery metric exists. `design-rule-review.md:91` says friction claims are measured, not asserted. **Fix:** label as an assessment or add opt-in local loop telemetry.

### F14 — MEDIUM [S1][A2] Invalid/duplicate `argon_max_mib` silent at check and proof (**R**)

`check/policy.go:68-74,134-143` records `InvalidArgon`/`DuplicateArgon`; the only consumer is `cmd/belay/main.go:156-161` (run). Reproduced: policy `argon_max_mib 16` → `check` and `proof` clean, `run` prints `policy: argon_max_mib "16" is invalid … using the 128 MiB default`. M39's "fallback is never silent" holds only at run. **Fix:** call the existing line helpers from `runCheck` and `runProof`.

### F15 — MEDIUM [P2] `belay test` exits 0 on sampled/unproven/unsampleable records

`cmd/belay/test.go:166-176` exits 0 unless a record is `fail`; the JSON is honest (`:54-60,79-89,274-284`) and docs admit the distinction (`docs/GRAMMAR.md:2348-2352`), but docs also claim an "all-pass CI bar cannot be satisfied by sampled" (`README.md:733-738`) with no tool-side bar. **Fix:** add `--require-pass`.

### F16 — MEDIUM [process] Red-team loop does not persist the newest attacks as fixtures

`.redteam/fixtures/README.md:1-6,15-17` says every agent-authored attack becomes a fixture and graduates to `testdata/redteam/` on fix. The confirmed `b6bae57` attacks exist only as inline prose in `.redteam/findings-hungerg-repo-audit-b6bae57.md` and `.redteam/findings-spec-hungerg-free-b6bae57.md`: DbScope→spawn (F1), `Validated<T>` laundering (F5), migration no-`else`, scope key type, migration dotted fields. Unfixed attacks have no fix to graduate from, so the current rule silently drops them. **Fix:** add a raw probe per finding now; relax the graduation rule to "probe on discovery, sidecar on fix."

### F17 — MEDIUM [P1] A law's PROVEN verdict does not bind the body

`lawTargets` matches parameter *types* (`check/proof.go:418-457`); `lawVC` declares constants and uses contracts as assumptions but never translates the function body (`check/proof.go:459-479`). P1's gloss says "the machine proves the body respects them" — that work is done by the separate body checker, not by the law proof. This is a documented M3 heuristic, so it is a near-miss rather than a hidden bug, but the two surfaces are easy to conflate. **Fix:** name the boundary in P1 and in proof output.

### F18 — MEDIUM [drift] Stale normative grammar and code comments

`docs/GRAMMAR.md:60-94` calls itself the normative one-page production set but omits landed `role`, `scope ... for ROLE`, `public`/`public_write`, `binds_identity`, and reserves no `true`/`false` (`syntax/parse.go:94-106,590-600,664,950-955`; `syntax/tok.go:133-134`). Also `testdata/redteam/w3_call_requires.belay:1-2` and `w3_get_safety.belay:1-3` still describe pre-M30 run behavior. **Fix:** mark historical or regenerate from parser/AST.

### F19 — LOW [P1] Default check output hides generated obligations

`cmd/belay/main.go:129-137` `summary` carries `FieldChecks` and `Claims` but not `LiveObligations` or `RequiresDischarge`; those appear only under `--obligations` (`:379-400`). A reviewer on the default surface cannot see them.

### F20 — LOW [A2] Hardcoded solver budget at the shared gate

`cmd/belay/gate.go:36` uses `check.NewZ3(2 * time.Second)` while `proof` exposes `--timeout` (`main.go:506`). Declared in code, but a magic constant at the gate.

### F21 — LOW [P4] P3 monotonicity is convention, not enforcement

No test replays previously-PROVEN claims across commits; the ledger is append-only by convention (`docs/GRAMMAR.md:1432-1439`). S2's trust artifacts are convention-only (F2). **Fix:** CI gate requiring a named retraction and a pin for any verdict change (handoff §5 question 5).

### F22 — LOW [A1/P1] Formatter drops comments outside bodies

`README.md:2573-2574` admits it; AST does not retain them. Documented limit; listed here for completeness.

---

## 3. M39 fix disposition (re-verified at HEAD)

| M39 fix (from journal) | Disposition | Evidence |
|---|---|---|
| `--fs-real` loud in run preamble | **CONFIRMED HELD** | `cmd/belay/run.go:296-301`; `cmd/belay/run_test.go:221-224`. But see F3 — loud ≠ bounded. |
| Named soundness-retraction ledger | **CONFIRMED HELD, INCOMPLETE** | `docs/GRAMMAR.md:1430-1480`; three named entries with pins. Missing M30 (F7). |
| Argon2 ceiling loud, no silent fallback | **CONFIRMED AT RUN, PARTIAL ELSEWHERE** | `authcore/authcore.go:95-118`; `cmd/belay/policy.go:65-70`; `run.go:156-161`. Check/proof silent (F14). |
| `BELAY_ARGON_MAX_MIB` ambient → declared | **CONFIRMED for `belay run`** | `run.go:165,246-253` overwrites from policy; `interp/foreign.go:336-356` scrubs env. Standalone auth-core still ambient (F8). |
| `.belay-policy` file, five grants, `E_POLICY` | **LANDED and functional** | `check/policy.go:33-45,114-236`; reproduced E_POLICY on the control case. Human-ownership claim too strong (F2); `--allow-vacuous` missing (F10). |
| Three Low items (unavailable reason, demo-csrf doc, claim-free proof record) | **CONFIRMED HELD** | `authcore/evidence.go:38-56,162-176`; `main.go:613-619`; tests pass. |

---

## 4. P3 ledger status

| Retraction | Ledger | Pins | Test run this pass |
|---|---|---|---|
| M22 overflow claims conditional | `docs/GRAMMAR.md:1441-1454` | `check/bitblast_test.go:197`, `check/proof_test.go:17` | **PASS** (`go test` targeted) |
| M26 vacuous law exit 0→3 | `docs/GRAMMAR.md:1456-1466` | `cmd/belay/main_test.go:490`, `check/proof_test.go:56` | **PASS** |
| M34 undecided discharge exit 2 | `docs/GRAMMAR.md:1468-1480` | `cmd/belay/m34_test.go:47`, `check/m34_test.go:85` | **PASS** |
| **M30 pass→sampled** | **missing (F7)** | `cmd/belay/test.go:274-284`, `interp/lawsample.go:30-39` | docs confirmed |

---

## 5. Carried findings from prior audits at this commit (not re-reproduced in this pass)

These were confirmed at `b6bae57` by `.redteam/findings-hungerg-repo-audit-b6bae57.md` and `.redteam/findings-spec-hungerg-free-b6bae57.md`; mapped here to the rule book for completeness. They remain open unless a later commit fixed them:

- **H4** impl-local `requires` can discharge guards callers never establish — S1/P2 (`check/interfaces.go:906-915`, `check/construct.go:295-314`, `check/vc.go:1819-1840`).
- **H5** M34 discharge depends on impl declaration order (`check/project.go:1576-1585`) — S1/P2.
- **H7** `migrate` turns a legal no-`else` `if` skip into a runtime crash — A1/S1 (`migrate/migrate.go:303-369`, `interp/interp.go:415-467`).
- **M1** applied unknown `Capability` schemes pass check but fail at run — P2/S1 (`check/typename.go:107-179`, `interp/gym.go:310-336`).
- **M2** migration mis-types declared record fields — A1 (`migrate/migrate.go:559-631`).
- **M3** proof verdicts trust ambient `z3` — A2/S2.
- **M6** human ownership is convention-only — S2 (F2 above).
- **M7** no CI mode requiring critical claims proven — P2/S1 (F15).
- **M8** formatter drops comments outside bodies — A1 (F22).
- **M9** no fuzz/benchmark/incremental-validation infrastructure — process.

---

## 6. Recommended remediation order

1. **Close S2's trust root (F2)** — verify a real git root and bind grants outside agent write scope; fix root-level resolution. Everything else rests on this.
2. **Close the S3 escape (F1)** and the `Validated<T>` laundering (F5) — these are the two "checker says ok" soundness holes.
3. **Unify the four doors (F4)** — route `build` through `gateProject`; add build to the three-door test.
4. **Bind the executing artifact and the fs roots (F6, F3)**.
5. **Make the ledger complete and the status honest (F7, F9)** — add the M30 retraction, generate `docs/STATUS.md`, verify-only drift check, supersession markers.
6. **Govern the remaining gate-weakening knobs (F8, F10, F14)**.
7. **Persist the current attacks as fixtures (F16)** and measure A1's claims (F12, F13).

---

## 7. What the audit confirms is working

- The **P3 retraction mechanism** is an artifact, not a slogan: three named retractions with reasons and passing pins (`docs/GRAMMAR.md:1430-1480`); `E_UNKNOWN` is a distinct exit 3.
- **A1's core diagnostics** are implemented: structured JSON on stderr, ranked did-you-mean candidates (`errors/errors.go:1203`), typed holes with expected type and repairs (`:451-469`), concrete counterexamples (`:477-488`).
- **The Argon ceiling** is the clean A2 instance: declared knob, floor/ceiling, loud fallback, and policy overriding ambient env on the `run` path.
- **No-egress telemetry** is structurally honored (`cmd/belay/main.go:402-412`); no egress in compiler/checker code.
- **Type-level identity/scoping** (R3/R5/R6, sealed `Principal`, `Session<Guest>` typestate, `live(p)`) is real and pinned by `go test ./check -run 'TestR5...|TestR6...|TestSealedPrincipal...'`.
- The **P4 seam boundary** is honest in code (`authcore/authcore.go:1-9`: "Nothing here is proved by Belay's checker. That is the point") and `docs/AUTH-AUDIT.md` is a real audit surface.

---

*Audit produced 2026-11-29. All High/Critical findings were independently reproduced at HEAD by the lead; Medium/Low findings are primary-source static findings unless marked **R**. No repository source, vault note, policy, or audit file was modified by this audit.*
