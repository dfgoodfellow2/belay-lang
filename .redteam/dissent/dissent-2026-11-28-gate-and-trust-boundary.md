# Dissent — gate agreement and the trust boundary (2026-11-28)

**Verification availability:** `git status`; `git log --oneline -5`; `go test ./...`; `go vet ./...`; `go test ./cmd/belay -run M34 -v`; `go test -overlay=... -run TestDissentBuildBypassProbe -v ./cmd/belay` (a temporary probe test injected into package `main` via Go's `-overlay`, written only under `.redteam/dissent/` — see verification note below); `belay check/proof/test/--help` against the repo-root binary. `echo …`, `go run …`, and compound commands were permission-denied by the dissent agent's shell allowlist (`git log *`, `git status`, `git diff *`, `go test *`, `go vet *`, `belay *` only).

> *Verification note.* Cold reconstruction was completed before any consolidation artifact was opened; the second-pass comparison is labeled as such. **The repo-root `belay` binary is stale** — its help says "M5b" and it has no `test` subcommand — so its verdicts were not used as evidence about HEAD `b6bae57`. To exercise current source without editing source, I used `go test -overlay` with a probe file kept in `.redteam/dissent/` (`build_probe_test.go`, `overlay.json`); it calls the same in-process `run`/`runCLI` harness the project's own tests use. No source, vault, policy, audit, or other agent file was modified.

## 1. `belay build` bypasses the shared gate — the wave-5 critical is still reachable through the fourth door

- **claim:** `cmd/belay/build.go:17-19`: "The check pipeline is identical to `belay run`: a program that would not run must not build." `.redteam/lead-architect-brief-2026-11-28.md:56` makes this a definition of trustworthy: "every command door agrees (`check`, `run`, `test`, `build`)."
- **ground truth:** `runBuild` at `cmd/belay/build.go:55-87` calls `syntax.Parse`, `syntax.CheckRoutes`, `syntax.CheckRegistry`, then `check.CheckWithOptions(...)` with `AllowUnauditedTrusted: true`. It never calls `gateProject`. `gateProject` is called in exactly three places: `cmd/belay/main.go:360` (check), `cmd/belay/run.go:181` (run), `cmd/belay/test.go:217` (test). `check.CheckWithOptions` (`check/check.go:216`) is single-file body checking; it does not evaluate `Project.CallObligations` (`check/project.go:1268`) and does not apply M34's undecided-discharge promotion (`cmd/belay/gate.go:43-50`). `build.go:89` then emits C from `fieldObligations(res)`, so a field claim discharged by a `requires` emits **no** runtime guard. **Executed against current source** with the overlay probe on `testdata/m34/discharge_undecided.belay`: `CHECK exit=2` with one `E_UNKNOWN` carrying the M34 hints; `RUN exit=2` with the same `E_UNKNOWN`; `BUILD exit=0` with no diagnostics; executing the emitted binary printed `Account{owner: "ada", balance: -2}\n-2\nWidget{size: 73}\n-2\n`. `go test ./cmd/belay -run M34 -v` also passes, including `TestM34UndecidedDischargeCallerRejected`, which asserts check/run exit 2 on this exact fixture. `go test ./...` and `go vet ./...` are clean at HEAD `b6bae57` (confirmed by `git log --oneline -5`).
- **gap:** The claim "identical pipeline" is false at the exact edge the P3 ledger calls the wave-5 critical, and this is now observed, not predicted: the same source is rejected by check and run, compiled successfully by build, and the resulting binary prints a negative `balance` — the invariant the ledger says is pinned "at every door." The deploy door is not among them. This is the north star's own failure mode: an invariant silently disappears from the artifact while every claim and diagnostic the human reviews stays green.
- **severity:** critical
- **smallest repair:** Have `runBuild` call `gateProject` before `backend.EmitWithInstantiations` and derive `fieldObligations` from the gated project, as `run` does; add a pin that `belay build testdata/m34/discharge_undecided.belay` exits 2 and emits nothing.

## 2. The human-owned trust files are owned by convention only

- **claim:** Manifest line 64: "`.belay-policy` — LANDED (M39, belay b6bae57) … only *select* among the five governed grants pre-authorized in a human-owned `.belay-policy` file … an agent-created policy is refused." Vault design note line 1542: "agent-created policy refused." Rule S2 (manifest:56): "the binding that grants trust is a human-owned file, never an agent-passable flag."
- **ground truth:** `check/policy.go:12-17` states the file is "human-owned by convention: agents and tools must not create or edit it." `ResolvePolicy` (`check/policy.go:193-237`) refuses a `.belay-policy` in the source's own directory and otherwise selects the outermost ancestor inside the git root using `os.Stat`/`os.ReadFile` — no owner check, no mode check, no signature, no git-authorship check, no read-only mount. `check/audit.go:14-20` says the same for `.belay-audit`. The canonical root files themselves are ordinary repo files: `.belay-policy:20-24` grants all five dangerous flags (`--allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`, `--no-enforce`); `.belay-audit:15` grants `go.auth_core` by declaration hash with no binary pin.
- **gap:** "Flags cannot create authority" is true only relative to a file an agent cannot write. Here the human-ness of the grant is an instruction in a comment, not an enforced property. An agent with ordinary repository write access can add a grant line at the canonical root and thereby self-authorize the escape flags, or compute and pin a hash for its own trusted foreign; the resolver will honor it identically to a human-written line. The claim and S2 describe a boundary; the code implements a path convention. For an owner who directs agents rather than writing code, this is the mission's load-bearing assumption, and it is unenforced.
- **severity:** high
- **smallest repair:** Store canonical grant files outside the agent-writable tree (or require a signed/owner-verified grant) and refuse any resolved grant file inside the working repo; at minimum verify file ownership/mode and fail closed when it is agent-writable.

## 3. Two "not yet landed" statements about the policy flag were never reconciled in the shipped docs

- **claim:** `README.md:319-321`: "`--allow-unaudited-trusted` is the documented escape (decided, not yet landed: the flag will only select a grant pre-authorized in a human-owned `.belay-policy` file — S2, session 88)." `docs/GRAMMAR.md:1637-1638`: "(Decided, not landed: this flag will only select a grant pre-authorized in a human-owned `.belay-policy` file — S2, session 88.)"
- **ground truth:** `.git/logs/HEAD:96` — `b6bae57` "M39 batch 2: the `.belay-policy` file (human grants are files, not flags — five governed grants)". `check/policy.go:193-237`, `cmd/belay/policy.go:19-31`, and `cmd/belay/main.go:352-359` implement it. Manifest line 64 says LANDED. The vault *does* reconcile this explicitly: design note line 1552: "The session-88 status … is superseded by this entry: the file is landed."
- **gap:** The reconciliation lives only in the vault. The two reference documents an agent actually reads at the trust boundary still assert the opposite status, with no "superseded by M39" marker. The reader is told the dangerous-operation gate does not exist while the binary on disk enforces it — and `README.md:1233-1265` in the same file describes M39 as landed. The documents disagree with themselves about the one mechanism that governs dangerous flags.
- **severity:** medium
- **smallest repair:** Append "(superseded by M39 — landed at `b6bae57`)" to both sentences, following the vault's append-only convention rather than deleting the history.

## 4. README's "What does not exist yet" section is a stale limitation ledger with no supersession markers

- **claim:** `README.md:2089` "### What does not exist yet"; `README.md:2111-2114`: "**Channels (M27) are the substrate, not concurrency**: there is no `spawn` or closure/task substrate yet, so a channel is a sequential buffered FIFO, and an unbuffered rendezvous is `E_RUNTIME` until a scheduler lands in M28." The same section at 2109-2110 retains "capability dispatch reads the declared world tables with a name-based fallback for undeclared heads," and 2097-2100 retains "capability method results are opaque … a tainted argument into a capability *method* is not checked in M8."
- **ground truth:** `README.md:494-548` and `README.md:1412-1418` record M28a `spawn`, `poll`, and unbuffered rendezvous as done; `README.md:252-262` records M26 retiring the name fallback and making undeclared heads `E_UNKNOWN_TYPE`; `README.md:307-311` records M22 capability-argument flow checks; `cmd/belay/gate.go:9-24` documents spawn as a call edge. The file marks the very milestones landed that the later section says have not landed.
- **gap:** This is where hidden debt lives: a load-bearing "does not exist" claim recorded only in prose, with no "superseded by" tag, in the document an agent is most likely to read. It inverts the truth in both directions — an agent may avoid mechanisms that exist and may assume limits that were closed. A status section that is knowingly stale is worse than no status section, because it is cited as authority.
- **severity:** medium
- **smallest repair:** Tag each retired item `SUPERSEDED by M26/M28a/M30` in place (append-only), or regenerate the section from the machine-readable milestone table used for the status rows.

## 5. `belay proof` is a fourth door with a different obligation policy, and the P3 ledger says "every door"

- **claim:** `docs/GRAMMAR.md:1472` (M34 retraction): "Since M34 an UNDECIDED requirement at such a call site is an error, exit 2, at every door." `README.md:1040`: "an **undecided** obligation is now `E_UNKNOWN` with M34 hints (exit 2 at both `check` and `run`)." `README.md:685-693`: "One gate, three doors" — check, run, and test consume one `gateProject`.
- **ground truth:** M34's unknown→error promotion exists only in `cmd/belay/gate.go:36-53`, which evaluates call obligations with `check.NewZ3(2 * time.Second)` and `evaluate(vc, solver, false)` — the fast, non-bitblast path. `cmd/belay/main.go:555,574` (proof) instead calls `check.LoadProjectInWorldWithOptions` and `project.Prove(solver, check.ProofOptions{Verdict: *verdict, Bitblast: *bitblast})`; bitblast defaults on (`README.md:66-68`). `check/project.go:1305-1349` re-evaluates the same call VCs through that path, with no `RequiresDischargeFor` promotion. **Observed** on the disputed fixture: `PROOF exit=3` (`0 proven, 1 unknown, 0 violated, 0 vacuous`) where check/run exit 2 — both refuse the program, but with different codes and no M34 hints ("the callee's field claim was discharged by assuming this call's `requires`") in proof's diagnostic.
- **gap:** "At every door" is not literally true: proof is a separate obligation evaluator with a different solver tier and a different exit code. The stronger possibility — an obligation UNKNOWN on the fast path but PROVEN under BV64, making proof exit 0 where check exits 2 — is **code-grounded but not demonstrated** by this fixture; I did not find a reproducer and do not claim one. What is demonstrated is that the enforcing gate does not consume the shared gate and that the ledger's coverage wording is inaccurate. This is a smaller gap than finding 1: both doors refuse the program here, so nothing silently passes.
- **severity:** medium (downgraded from high after runtime verification: the observed divergence is exit 2 vs exit 3, not green vs red)
- **smallest repair:** Route proof through one shared obligation evaluator (the same one `gateProject` uses), add the M34 hints to proof's `E_UNKNOWN`, and amend the ledger entry to name the doors it actually covers.

## 6. The corpus count is wrong at the user surface and the expectation pins only a diagnostic code

- **claim:** `README.md:2166`: "`go run ./cmd/belay test` … # the red-team corpus: 46 pinned verdicts". `cmd/belay/test.go:139` comment: "so testing one scratch file does not run 45". `README.md:1432`: "Generation pass verified all 68 corpus sidecars".
- **ground truth:** A glob of `testdata/redteam/**/*.expect` returns 68 sidecars, including the nested `w3_audit_sibling/prog.belay.expect`. `cmd/belay/test.go:425-443` (`runCorpusEntry`) compares the tool's outcome against `exp.Expect`; `cmd/belay/test.go:474-487` (`firstErrorCode`) extracts only the first `Err.Code` from structured stderr. Message, line/column, hints, and all later diagnostics are discarded.
- **gap:** The number in the quickstart is stale by 22, and "content-anchored expectation" is weaker than it reads: a sidecar stays green while the diagnostic's text, surface, and secondary errors change. A corpus that CI treats as a security bar is exactly the artifact agents can optimize against — matching a code is cheaper than fixing the finding. The inventory count also disagrees inside the code comment, so no single source answers "how many verdicts pin this language."
- **severity:** medium
- **smallest repair:** Correct `46` → `68` and the `45` comment; extend the sidecar format to hash the full structured diagnostic (at minimum `code + message + surface`) and compare that.

## 7. M37's binary pin is a mechanism, not a state — the production-shaped path is still declaration-only and unsigned

- **claim:** `README.md:1207-1209`: "The trust boundary's one MEDIUM finding is closed: the audit grant can now bind the **executable**, not just the declaration text." Manifest S2: "including the executing artifact." Design note line 1526: "The re-audit verdict: all 11 checklist items PASS; fixes A–F PASS."
- **ground truth:** `check/audit.go:32-37`: "`binary_sha256` field (M37) … is optional … A grant without the field still works, but the run preamble says loudly that the binary is not pinned." `.belay-audit:15` has no `binary_sha256`. `README.md:1226-1231`: "The repository's `.belay-audit` line stays **declaration-only** on purpose … The human sign-off on this fixed code is still open." Design note line 1526: "The human sign-off checklist gained the binary-pin item and remains **UNCHECKED** — the sign-off is the user's." `testdata/identity/auth_core.belay:29-32,36-41` declares the trusted production foreign and `apsis_web` world.
- **gap:** The capability exists; the trust path does not use it. In the only production-shaped configuration shipped, the trusted foreign's executing binary is unpinned and the human sign-off the audit depends on is outstanding. Marking the finding "closed" conflates "the compiler can enforce this" with "this is enforced here." The preamble is loud, so it is not a silent runtime event — but the milestone ledger presents a mechanism as a completed security state, which is the comfortable story the north star exists to prevent.
- **severity:** high
- **smallest repair:** Change the M37 status row to "mechanism landed; deployment binary pin and human sign-off open," and add a production-world fixture whose grant includes `binary_sha256`, with a test that refuses declaration-only grants outside the demo world.

## 8. Apsis spine test: the first real application has not been built

- **claim:** Design note line 1503 (M36b plan): "the Apsis full-stack example"; manifest line 101: "**Apsis student-report route** — eleven mechanisms, one function"; `.redteam/lead-architect-brief-2026-11-28.md:28`: "prove it with a real application"; `:30`: "The first customer should be an auth-to-SQL backend."
- **ground truth:** A glob of `testdata/**/*apsis*` returns no files. The only identity fixtures are `testdata/identity/no_auth.belay` (13 lines; `db.count()`), `login_gym.belay` (19 lines), and `auth_core.belay` (70 lines; login + `db.row_for(p, id)`). Vault `projects/curriculum-catalog/apsis-boundary.md:25-35` defines the real loop: machine-readable item-bank YAML, a mastery store, a retention queue (3d/1w/3w/9w), a verbatim standards graph, and FERPA-grade student data (pseudonymous `S-nnn`). None of these appear in any fixture or in the checker/runtime surface. M27–M35 (channels, scheduler, real-fs, corpus, gate unification, ergonomics, Landlock, obligations, telemetry, discharge) contribute nothing to that loop; M36a–c cover login and scoped reads only. `README.md:2109-2111` still says routes are not runnable entry points and only `demo` has a runtime.
- **gap:** Measured against the mission's first application, the repo has a 13-line negative fixture and a 70-line auth seam, not the spine of Apsis. The product line "Executes like a backend" is aspirational: there is no runnable route, no real net, no real data binding, and C refuses identity. This is a gap between a claim of product shape and an artifact that can carry a real app — and it is the gap that would most change the owner's next decision.
- **severity:** high
- **smallest repair:** Land one end-to-end Apsis fixture: item bank → mastery event → 3d/1w/3w/9w due queue → scoped student report, with identity and CSRF on writes, and record which milestone each step exercises.

## 9. A fixture still advertises a boundary that M36a batch 3 retired

- **claim:** `testdata/identity/login_gym.belay:6-10`: "**BATCH-3 BOUNDARY**: … Until then this fixture is check-only: `belay run` does not execute route handlers, and a direct call to `identity.login` fails honestly ('the identity runtime lands in M36a batch 3')."
- **ground truth:** `.git/logs/HEAD:84-86` records M36a batch 1/2/3 landed. `README.md:1107-1126` records the gym's `SeededIdentity`, constant-time login, `--as` delegation, and session store as done. The fixture's own header lines 1-4 describe a positive control that checks green.
- **gap:** An agent reading this fixture sees an "until M##" gate that no longer exists, with no supersession note. It is a small instance of the same failure as finding 4, but at a file an agent is likely to copy when building the first real endpoint.
- **severity:** low
- **smallest repair:** Replace the header with the current boundary ("M36a batch 3 landed: identity runtime is live in the gym; routes are still not runnable entry points") or delete the stale paragraph.

## 10. The P3 ratchet is a maintained document, not a check

- **claim:** Design note line 83: "**P3 — Provability only grows.** … the one permitted regression is a mandatory, named soundness retraction." `docs/GRAMMAR.md:1434-1439`: "This is the maintained ledger. It is append-only … 'Provability only grows' is therefore checkable here, not re-derived from milestone prose."
- **ground truth:** A glob of `.github/**/*` returns no files — there is no CI configuration in the repository. The ledger (`docs/GRAMMAR.md:1430-1479`) is hand-written prose with hand-written test names, and the same agents that write the code maintain it. No mechanism in the repo compares verdicts between commits; `cmd/belay/test.go` pins per-fixture expectations against a fixed expectation, not against the previous commit's verdict.
- **gap:** The strongest cultural artifact in the project is enforced by memory. A verdict can weaken without a named retraction and nothing fails — which is the definition of the north star's forbidden event. The ledger records three past retractions honestly; it cannot detect the fourth. This is a convention presented as a check.
- **severity:** low
- **smallest repair:** Add a CI job that diffs proof/test verdicts for the pinned corpus between base and head and fails when any verdict weakens unless the diff also adds a ledger entry naming that retraction.

## second pass — where the consolidation artifacts differ from my independent view

Read only after the reconstruction above. I am labeling these as borrowed comparisons, not independent findings.

- `.redteam/agent-review-handoff.md:67-79` independently reached the same README drift, the all-five-grants TEST-ONLY policy, the missing verdict-diff gate, and the non-programmer review-surface gap. It did **not** name `belay build`'s bypass of `gateProject` as a finding, nor the proof/gate divergence, nor the first-code-only corpus pin. Its §1 praises "trust as artifacts" (line 18); my finding 2 is that the artifacts are human-owned only by convention — a direct challenge to that praise.
- `.redteam/lead-architect-brief-2026-11-28.md:70` lists "`build` bypassing the shared project gate" among findings from another audit, and line 56 demands check/run/test/build agreement. I reached the build bypass independently from `cmd/belay/build.go:17-19,55-89` and the `gateProject` call sites, and I add the concrete reachable path (the wave-5 fixture) and the missing repair. The brief's "definition of trustworthy" is therefore not met at HEAD, by its own criterion.
- Handoff §1 reports `go test ./...`/`go vet` clean, 765 tests, and 68 passing corpus verdicts. I verified `go test ./...` and `go vet ./...` at HEAD — both clean — and the 68-sidecar inventory by file glob. I did **not** verify a passing `belay test` corpus run: the repo-root binary is stale and has no `test` command, and `go run` is outside this agent's shell allowlist. The number 765 and the passing corpus verdicts remain borrowed, not independently observed.
- Handoff §§8–9 and the brief frame the "one real endpoint" question as a product decision. My Apsis finding was reached through the Apsis spine test on primary sources (vault boundary note + fixture inventory), and is sharper: the named first application does not exist in the repo at all, and none of the recent milestones feed its loop.
- Both artifacts treat the vault as the authority and the repo docs as drift. I agree the vault's session-89 reconciliation is explicit (design note:1552), but the repo is the surface an agent coding here reads; my findings 3 and 4 are about that divergence, not about the vault being wrong.

## What the lead got right

- **The soundness-retraction ledger is real and survives challenge.** `docs/GRAMMAR.md:1430-1479` names M22, M26, and M34 with the narrowed guarantee, why the old green was unsound, and pinned tests. I found no fabricated retraction and no silent reword. This is the project's best artifact; my finding 10 is about its missing enforcement, not its content.
- **The test suite is genuinely green at HEAD.** `go test ./...` and `go vet ./...` both succeeded on `b6bae57`, and `go test ./cmd/belay -run M34 -v` confirms the check/run side of the wave-5 fix. The build-door bypass (finding 1) is not a stale-test artifact — it is a gap the green suite does not cover.
- **IDOR is made inexpressible at the type level.** The sealed `DbScope<S>`, `E_SCOPE` for unscoped row verbs, and `LookupError.missing` as an anti-oracle (`README.md:1095-1104`, `testdata/identity/auth_core.belay:55-59`) hold in the fixtures I read. The Apsis no-auth hole fixture (`no_auth.belay:9-13`) is a genuine compile-time rejection.
- **`check`, `run`, and `test` really do share `gateProject`.** `cmd/belay/main.go:360`, `cmd/belay/run.go:181`, and `cmd/belay/test.go:217` confirm the M30 "three doors" claim. I found the divergence at the fourth door (`build`) and at `proof`, not among those three.
- **`docs/AUTH-AUDIT.md` is a plain-language review surface.** Its checklist (lines 43-140) renders Argon2 parameters, key handling, revocation limits, CSRF derivation, and OIDC checks in language a non-programmer can question. The sign-off is open (finding 7), but the artifact that makes review possible exists and is honest about what the checker cannot prove (lines 9-15).
- **The vault's reconciliation discipline is sound.** Design note line 1552 records the session-88 → 89 supersession explicitly and keeps the old text as history. Where the vault reconciles, I found no unmarked contradiction; the drift is confined to the repo docs.
- **The Apsis/Curriculum Catalog boundary is respected.** `apsis-boundary.md:19-49` declares no shared format and no student data in Catalog; the belay repo contains no SKU, exporter, or Catalog artifacts. No drift into that lane was found — a negative result recorded as such.

## Counts by severity

| Severity | Count | Findings |
|---|---|---|
| critical | 1 | 1 |
| high | 3 | 2, 7, 8 |
| medium | 4 | 3, 4, 5, 6 |
| low | 2 | 9, 10 |
| **total** | **10** | |

## The one unreconciled gap to put in front of the owner first

**Finding 1 — `belay build` bypasses the shared gate.** It outranks the rest because it is the only finding that yields a *shipped artifact* violating an invariant that every other command refuses to run, using a fixture already checked into the repo. The source (`testdata/m34/discharge_undecided.belay`) is rejected at check/run/test precisely because an undecided precondition must not stand in for a dropped runtime guard; `build` never evaluates that obligation and emits a binary with the guard omitted. Every claim, every status row, and the P3 ledger stay green while the negative `balance` prints. That is a silent security regression in the exact sense of the north star, and it defeats the mission rather than merely describe it imperfectly. Finding 2 is worse in principle but is a boundary convention with no demonstrated exploit here; findings 3, 4, 6, and 9 are drift; findings 7 and 8 are honest-but-unfinished states. Finding 1 is a documented, closed critical that is still executable through the deploy door.

This is now verified, not predicted: the overlay probe produced `CHECK exit=2`, `BUILD exit=0`, and a binary printing `balance: -2`. The reproduction is kept in `.redteam/dissent/build_probe_test.go` + `overlay.json` and can be re-run with:

```
go test -overlay=~/Projects/Personal/belay/.redteam/dissent/overlay.json -run TestDissentBuildBypassProbe -v ./cmd/belay
```

No source, vault, policy, or audit file was changed to obtain this evidence; the probe is injected only at compile time and writes its binary to `/tmp/opencode/`.

## Verification addendum — different session, shell available (2026-11-28)

**Provenance.** This addendum was appended by a different session that had broader shell access (`go run` available) and independently reproduced finding 1. It agrees with the overlay-probe reproduction recorded in finding 1 above, which used current source through the in-process CLI harness in this session. Two independent executions, same result. The top-of-report verification note describes this session's narrower allowlist; it does not deny the other session's commands.

Commands and actual output:

```text
$ go run ./cmd/belay check testdata/m34/discharge_undecided.belay
[{"id":"E_UNKNOWN-1","code":"E_UNKNOWN","line":31,"col":14,
  "message":"cannot decide claim: call open_account requires smt.ge(d, 0)", ...
  "the callee's field claim was discharged by assuming this call's `requires`,
   so a runtime guard was omitted", ...
  "an undecided precondition is not trusted when a declared invariant depends
   on it (M34)"]}
exit status 2

$ go run ./cmd/belay build testdata/m34/discharge_undecided.belay -o /tmp/opencode/m34-discharge-x
build exit=0

$ /tmp/opencode/m34-discharge-x
Account{owner: "ada", balance: -2}
-2
Widget{size: 73}
-2
binary exit=0
```

**Result: finding 1 is reproduced.** `check` refuses at exit 2 with `E_UNKNOWN`, `build` exits 0 and emits a binary, and the emitted binary prints `balance: -2`. The invariant silently disappears from the deployable artifact while the reviewing doors stay green. This is the north star's forbidden event, demonstrated end to end.

Findings 2–10 were not runtime-verified here; they remain code/document-grounded as originally stated.
