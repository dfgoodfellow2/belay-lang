# Dissent — pass 13: the law-conformance, SECRETS, policy-swap, and falsifiable-thesis surface (2026-12-18)

**Model/lineage:** opencode-go/glm-5.3-flash (distinct from the lead's pin — same model family as pass 12's security lane; noted per dissent.md's diversity rule).
**Verification availability:** `git rev-parse/log/show --stat/status`, repo + vault greps and file reads — executed. `go test ./...` (default timeout) — executed, result observed: **FAIL** (`backend` package timeout at 600.191s; `check`'s `TestDivGuardIsEntailedNotAssumed` failed under suite load and **passes in isolation** — re-run executed: `go test ./check -run TestDivGuardIsEntailedNotAssumed -count=1` → PASS, 3.63s; classification: z3-budget flake under suite concurrency, not a deterministic regression). `go run ./cmd/belay test` — executed: **counts pass:146, fail:0** (the README's 146/146 claim survives). Findings 1's absence-reproduction was executed (`ls .github/workflows/`, `grep -rn verdict-diff`). Findings 2–6 are document/code-grounded `[unreproduced]`. HEAD audited: `da69553` (9 commits ahead of origin; tree clean).

## Residual risk (suspected critical-shape)

**Build door × secrets — suspected: critical-shape (~40%).** The C backend has no secrets handling at all (`grep -rn "Secret|secret" backend/*.go` → one comment in foreign.go; nothing in build.go, emit.go, or the E_BUILD gate list). The fail-closed unlock exists only on the run and serve doors (`cmd/belay/run.go:414-427`, `serve.go:582-602`). If `belay build` accepts a secrets-declaring program and the compiled binary resolves `secrets.NAME` without the fail-closed store unlock — or bakes the gym's `ScriptedSecrets` fakes — that is exactly the silent-fake-credential class SE-2b exists to prevent. **Attempted reproduction blocked:** no non-leaking secrets fixture exists anywhere in `testdata/` (all five corpus secrets fixtures pin E_SECRET_LEAK at check; none reach build), and dissent boundaries forbid creating fixtures outside `.redteam/dissent/` and the vault private archive. **Recommended reproduction for a lane with testdata write access:** a minimal `world local { secrets: "api_key" }` program with a declared sink, then `belay build` + run the binary; hypothesized outcome classes: (a) honest E_BUILD (fine), (b) compiled fake/scripted credential (critical), (c) compiled binary missing the door entirely (critical).

## Findings

**1. The public docs claim the verdict-diff gate "enforces" the north star; the gate does not exist.**
- **claim:** `README.md:154` — "'No silent security regressions' is enforced by a verdict-diff gate, not by convention." `site/index.html` (d5aae8c, falsifiable-thesis section) — "no security regression lands without a named retraction. **Enforced by the verdict-diff gate** over the pinned corpus."
- **ground truth (executed):** `.github/workflows/` → only `ci.yml`, `release.yml`, `site.yml`, `wiki.yml`. `grep -rn "verdict-diff" --include=*.go --include=*.yml --include=*.md` → hits only in README.md, `cmd/belay/new.go` + the emitted AGENTS.md (which state a *discipline*, not enforcement), and a prior dissent file. No gate code, no workflow. The owner's own working record, `launch/todo-dec18.md:68`: "**Verdict-diff gate (P3, highest priority)** — CI job that diffs proof/test verdicts base→head… without it **the retraction ledger is a convention**."
- **gap:** `belay test` pins 146 verdicts (any pin change fails CI), but nothing ties a pin update to a named retraction ledger entry — precisely the linkage both public surfaces call "enforced." The front door and the launch site assert enforcement the repo's own record declares unbuilt.
- **severity:** high (executed absence-reproduction).
- **smallest repair:** land `verdict-diff.yml` before the flip, or reword both surfaces to the honest form: "the pinned corpus makes every verdict change a failing test; the gate tying an update to a named retraction is planned (P3)."

**2. README's "Law conformance" row still carries the refuted stage-1 wording — unmarked supersession.** `[unreproduced]`
- **claim:** `README.md:22` — "Stage-1 scope is direct callees only: a callee's proven ensures is assumed at its call site, one level; **transitive closure is future work**."
- **ground truth:** `docs/GRAMMAR.md:624-635` (rewritten in `8cc05ca`, whose message says the stage-1 note was "**refuted by v2 and rewritten**"): "a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers… **forward references included, in any declaration order**." The ratified decision record (todo-dec18, decision 4 "NOT transitive") was superseded same-day by the fixpoint amendment; README (edited later in `da69553`) never caught up.
- **gap:** front door contradicts the canonical grammar on a just-landed mechanism; per dissent.md the contradiction is a finding against the staler document, and the supersession is marked only in a commit message, not in either doc.
- **severity:** medium. **smallest repair:** update the README row's last sentence to the fixpoint wording (cycles + contract-less intermediaries as the honest gaps) and drop "transitive closure is future work."

**3. L5's landing claim overstates: "pinned corpus fixtures" were never added to the corpus.** `[unreproduced]`
- **claim:** todo-dec18 L5 — "LANDED in `36afcd4` — the quadrants are **pinned corpus fixtures** at L3-landing" (plan: "in `.redteam/` + corpus").
- **ground truth (executed):** `git show 36afcd4 --stat` → only `check/law_conformance_test.go`, `check/project.go`, `check/proof.go`, `docs/REFERENCES.md`. No `testdata/redteam` file; the quadrant pins are Go tests run under `go test ./check`, not `belay test` corpus pins.
- **gap:** the corpus-validity probe — the new diagnostics (conformance UNKNOWN advisory, conformance VIOLATED hard error) have zero redteam corpus coverage; the corpus an adopting team can run does not exercise the headline L3 behavior.
- **severity:** medium. **smallest repair:** add the four quadrant sources as `testdata/redteam` `.belay`+`.expect` pins, or correct the L5 claim to "pinned Go tests."

**4. Secrets arc: only the leak refusal is corpus-pinned; E_SECRET_MISSING, E_SECRET_UNDECLARED, and the happy path have no corpus fixtures; the build door is untested for secrets.** `[unreproduced]` (see residual-risk item for the build-door shape).
- **ground truth:** `grep -rln "secrets \[" testdata/` → no matches; the five new fixtures all end at check-time `E_SECRET_LEAK`. Fail-closed unlock (`E_SECRET_MISSING` "never a fake credential") lives only in Go tests.
- **severity:** medium. **smallest repair:** corpus pins for missing-store, undeclared-name, and one provisioned-run fixture.

**5. Site claims "Measured monthly by a fresh-agent onboarding test" — no monthly mechanism exists.** `[unreproduced]`
- **ground truth:** the onboarding test ran once, informally (`a0c0dbf` "the fresh-agent onboarding test findings"); the monthly cadence is an unchecked TODO (todo-dec18 automation section; no scheduler exists).
- **severity:** medium. **smallest repair:** "measured by a fresh-agent onboarding test (monthly cadence planned)" — or schedule the automation before the flip.

**6. The vault's canonical `## Current positions` end at session 120 (2026-12-08); the audited surface has no recorded position.** `[unreproduced]`
- **ground truth:** newest "Positions updated" is session 120 (`security-first-agent-first-language-design.md:2101`); the law-conformance arc, SECRETS arc, policy swap, adoption layer, and falsifiable thesis exist only in the working archive (`launch/todo-dec18.md`, INDEX updated 2026-12-18). The librarian's "never drift >1 day" rule is itself an open TODO; drift is 10 days on launch week.
- **severity:** medium. **smallest repair:** a session-121+ Current positions entry reconciling the four arcs before the flip.

**7. The status line's unqualified "go test ./... is green" fails at HEAD on the dev host, and the suite-load z3 flake is unticketed.** [executed, caveat-qualified]
- **claim:** `README.md:11` — "`go test ./...` is green."
- **ground truth (executed):** `go test ./...` at `da69553` → `FAIL github.com/belay-lang/belay/backend 600.191s` (default 10m package timeout; the goroutine dump shows `os/exec` writer goroutines mid-copy — the C-compile parity tail), plus `--- FAIL: TestDivGuardIsEntailedNotAssumed` in `check` with reason "bitblast: unrecognized z3 output: timeout" where the test wanted the guard-not-entailed reason and a proven count of 1. Isolation re-run of that test PASSES (3.63s), so it is a z3-budget flake under suite concurrency.
- **gap:** partially caveated — the README's own Run-it section says "add `-timeout 30m` on a slow host" and `ci.yml` uses it, so the backend timeout is anticipated for slow hosts; but the status line is unqualified, and the `check` z3-under-load flake is a **second, unticketed instance of the ticketed suite-concurrency flake class** (cf. the datatier fd-flake, ci.yml caveat 4). A adopting team's first `go test ./...` on ordinary hardware gets a red suite the front door called green.
- **severity:** medium. **smallest repair:** qualify the status line ("green with `-timeout 30m` on slow hosts; see ci.yml") and ticket the z3-suite-concurrency flake beside the fd-flake.

## What the lead got right

- **The GRAMMAR rewrite itself is honest in direction:** the refuted "grand-callee" wording was rewritten same-day with four composition variants pinned in `check/proof_fixpoint_test.go` (direct chain, forward chain, contract-less intermediary → UNKNOWN, cycle → both members UNKNOWN and terminating), and the refutation is named explicitly in the commit record.
- **No corpus verdict was silently changed anywhere in the audited arc** — none of `548210c, 4adba5b, 36afcd4, 62e8b7a, e3832ed, 81efc29, f9441ad, 8c5bd4f` touched a `testdata/redteam/*.expect`; the five secrets pins are new, all refusals.
- **The policy swap is clean at the files:** shipped `.belay-policy` carries zero grants; `.belay-policy.dev` is loudly labeled "TEST-ONLY… NOT shipped for public use"; refs were regenerated (`3fcab46`) rather than tests re-granted by hand.
- **The secrets design note's AMENDED header is present and dated** (`.redteam/secrets-design.md:5`) — the encryption-at-rest supersession the probe asked about is marked; and the key-file reader enforces owner-only permissions (refuses group/other-readable), with the systemd-creds pattern documented end-to-end.
- **The corpus count claim survived an executed check:** `go run ./cmd/belay test` at HEAD → `counts: pass 146, fail 0` — the "146/146 pinned verdicts pass" row is exactly what the corpus delivers, leak pins included.
- **The three-verdict honesty survived its own failure mode:** even the z3-timeout flake degraded to an honestly-labeled UNKNOWN reason ("a satisfiable model is not a counterexample"), never to a PROVEN — the undecided-claim-never-proven rule held under load.

**Counts by severity:** 0 critical · 1 high · 6 medium · 1 suspected critical-shape (~40%).

## The one unreconciled gap for the owner

**Finding 1 — the "enforced by a verdict-diff gate" claim.** It is the north star's enforcement sentence, it appears on the two surfaces a adopting team reads first (README front door, launch site), and the owner's own working record says the gate is unbuilt and "without it the retraction ledger is a convention." It outranks the rest because the repair decision is binary and pre-flip: build `verdict-diff.yml`, or reword two public claims — either is small; shipping the false "enforced" wording is the exact comfortable-story failure this lane exists to catch.

---

**Completed after the initial draft (2026-12-18 continuation):** observed the background `go test ./...` (finding 7); classified the `check` failure as a load-sensitive z3 flake via an isolation re-run; executed `go run ./cmd/belay test` (146/146 confirmed).

**Remaining tasks not completed:** (1) executed CLI verification of the quadrant conformance fixtures through `belay proof`/`check` (the Go-test pins ran inside the suite, not via the CLI); (2) the build-door secrets reproduction — blocked on a fixtures-writable lane (see residual risk); (3) second-pass shelf reads of `.redteam/AUDITS.md`/`docs/RULES.md` in depth (only sizes taken); (4) the working-record copy of this report to `~/Obsidian/Brain/projects/belay/private/` per the three-homes rule.
