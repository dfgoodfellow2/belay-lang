# Pass 13 — design/spec red team (hy4-flash), RELAUNCHED

**Date:** 2026-12-19
**HEAD under audit:** `da6955318520c693c9c38a418178d57535b86636` (main; pass 12 `d6465c5` is an ancestor)
**Model/lineage:** Hy4 Flash (provider `opencode-go`, model id `hy4-flash`) — design/spec lane, independent pass
**Level:** design/spec — what the DOCS claim vs what the TREE does
**Scope:** the front-door README, site thesis, policy files, falsifiable-thesis mechanisms, GRAMMAR spec surface, and the new-adopter design debt. Probes run in the mandated order (1 → 5); every finding appended as it was confirmed. **Close-out state:** probe 1 executed (F1 verified FIXED); probes 2–3 executed; probe 4 executed as spot-checks; probe 5 executed as a light doc-surface pass; the deferred remainder is itemized with its intended method at the end of this file.

## Discipline

- A doc claim that the tree **contradicts** is **High**; a stated measurement with **no mechanism** is a finding; pure design debt is **Medium/Low**.
- Evidence is `file:line` from the audited tree, plus verbatim CLI output where the probe was cheap.
- Claims that **HELD** are recorded too (a green cross-check is not silence).
- Prior-corpus discipline: `.redteam/AUDITS.md` and the pass-11/12 registers were consulted; already-ruled positions are cited and not re-litigated.
- The repo-root `belay` binary is prebuilt; probes that need current bytes use `go build ./cmd/belay` into `/tmp/opencode/` as needed. The target tree is not written to except this findings file.

## Ranked findings

_(closed out at HEAD `be5f9b1`, 2026-12-19. Full per-finding sections in probe order below.)_

1. **F1 (High) — FIXED by `a1b0817`.** The README law-conformance honest-limit row denied the transitive composition GRAMMAR documents and `check/proof_fixpoint_test.go` pins. The row now carries the fixpoint wording with the two honest gaps (cycle, contract-less intermediary) and cites the pin; the stale "transitive closure is future work" sentence is gone (`grep -n "transitive closure" README.md` → no matches at close-out). See probe 1.
2. **F2 (High, narrow blast radius) — OPEN.** The shipped `.belay-policy` header claims the demo corpus runs its governed-flag fixtures against `.belay-policy.dev`; no mechanism reads that file (`check/policy.go:35` pins the canonical name; zero consumers repo-wide), and the corpus's governed-flag fixture pins the *refusal* path against the zero-grant default. One-line rewording closes it. See probe 2.
3. **F3 (High) — RESOLVED by `8254aa5` (2026-12-19, post-close-out).** The verdict-diff gate landed: `.github/workflows/verdict-diff.yml` runs the pinned corpus on every push, every PR, and a nightly cron, and README:154/site:122 now name the mechanism that runs. At the lane's own close-out (`be5f9b1`) it was still open — the gate was under construction in a parallel lane. See probe 3 and its dated addendum (cross-ref: philosophy-lane F1 — same finding, not re-litigated).

No new Medium/Low design-debt findings were confirmed; probes 4–5 turned up only HELD cross-checks and scope notes.

## Claims that HELD

_(closed out. Probe-1 green cross-checks are in the probe-1 section; probes 2–5 recorded theirs inline. The summary:)_

- **Probe 1 (six)**: 146→154 corpus pinned-verdict structure; the deploy-guide `[today]` row; DEPLOY.md flags vs the CLI (incl. the byte-exact secrets help block); the secrets hints vs real CLI verbs; `belay new` stage-and-rename atomicity; the site status section carrying no counts.
- **Probe 2 (four)**: the shipped `.belay-policy` is exactly zero-grant and its six governed flags match the code one-for-one; flag-without-grant → `E_POLICY` at `cmd/belay/policy.go:12-14` + `check/policy.go:279`; the S2 sibling-refusal rule implemented at `check/policy.go:293-309`; the dev variant is loudly labeled TEST-ONLY (its flaw is the stale header sentence, F2 — not a hidden grant).
- **Probe 3 (four)**: the front-door count claim (`README.md:11`, 154/154) is empirically true at close-out; `ci.yml:88` genuinely runs the pinned corpus in CI; the falsification statement is a commitment, not a mechanism claim; the scaffold's AGENTS.md teaches discipline without claiming tools.
- **Probe 4 (three)**: BUILTINS.md carries the generated marker and is pinned; `TestSkillsSnippets` machine-checks SKILLS.md's fenced programs; GRAMMAR's call-result rule and the fixed README law row now agree.
- **Probe 5 (two)**: every deferred adopter-facing capability is labeled (`[planned]`/deferred Q1), not hidden; `editors/` exists and is correctly described.

One deliberate non-verdict: the monthly fresh-agent measurement mechanism (thesis property 1) was not probed — recorded as deferred, not as HELD.

## The three most damaging

_(closed out.)_

1. **F3 — the verdict-diff gate claimed in present tense on the two public-facing surfaces while the gate is not in the tree** (`README.md:154`, `site/index.html:122` vs `.github/workflows/`). Most damaging because it touches the north star and the falsifiable thesis itself, on the documents a public reader reads first, one day before the flip; and because the honest statement of what exists today (the pinned corpus catches accidental weakening) is available in one sentence if the gate doesn't land in time.
2. **F1 — the front-door honest-limit row under-reporting a shipped, pinned capability** (README vs GRAMMAR + `proof_fixpoint_test.go`). Damaging in a different direction: it told a fresh agent the compositional proof was future work, so they would not use it. **Fixed by `a1b0817`** and verified at both ends at close-out.
3. **F2 — a false sentence in the shipped policy's header** about a fixture mechanism that doesn't exist. Least damaging of the three (test-only file, fails in the safe direction) but a verbatim doc-vs-tree contradiction, and it sits in the file that teaches the S2 trust model.

**None of the three is a soundness hole in the language**: F1 is fixed; F2 and F3 are claims-layer defects. The tree's enforcement core — the pinned corpus, the zero-grant policy default, the sibling refusal, the six-flag exactness — held at every cross-check.

---

## Probe 1 — The docs claims vs the tree

### F1 (High) — README's law-conformance honest-limit row is stale: it denies a transitive composition that GRAMMAR documents and the tree implements & pins

- **surface:** `README.md:22` (the `Law conformance [today]` row) vs `docs/GRAMMAR.md:624-634`, `check/proof_fixpoint_test.go:11-16,221-397`, `check/project.go`+`check/proof.go` (landed in `8cc05ca`), `README.md:41` ("Every `[today]` row is exercised by the test suite or the pinned corpus").
- **claim:** README line 22: *"Stage-1 scope is direct callees only: a callee's proven ensures is assumed at its call site, one level; **transitive closure is future work**."*
- **tree:** GRAMMAR line 624-634 ("The call-result rule: proofs compose through the call chain") states the opposite outright: *"a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers, so a guarantee earned at the leaf reaches every call above it in the chain — forward references included, in any declaration order."* `check/proof_fixpoint_test.go` pins five scenarios (direct chain, forward-order chain, contract-less intermediary → UNKNOWN, cycle → UNKNOWN+terminates, conformance in both orders). Verified at HEAD: `go test ./check/ -run 'Fixpoint' -count=1 -v` → all five PASS (`TestProofFixpointDirectChain`, `...ForwardChain`, `...NoContractIntermediary`, `...CycleStaysUnknownAndTerminates`, `...ConformanceBothOrders`). Commit `8cc05ca` touched exactly `check/project.go`, `check/proof.go`, `check/proof_fixpoint_test.go`, `docs/GRAMMAR.md` — the README was **not** updated.
- **verdict:** CONFIRMED (verbatim contradiction + passing tests). The front-door honest-limit row under-reports the shipped capability; the spec (GRAMMAR) and the implementation agree with each other and disagree with the README. A fresh agent reading "transitive closure is future work" will not use the compositional proof, will reproduce work, and will misjudge the maturity of the conformance tier.
- **fix:** Rewrite `README.md:22`'s Stage-1 sentence to match GRAMMAR §"The call-result rule": proven guarantees compose through the call chain by a bounded fixpoint (forward refs included), with the *two real* honest gaps — a call-graph cycle and a contract-less intermediary both stay UNKNOWN. Cite `check/proof_fixpoint_test.go` as the pin. Keep the per-binding entailment / two-query / three-verdict parts (those held).

### HELD (probe 1 cross-checks)

- **146/146 corpus** (`README.md:11,25,136`): CONFIRMED — `/tmp/opencode/belay-p13 test` emitted `"counts":{"pass":146,"fail":0,"total":146}`; every row `verdict:"pass"`. The count and the pinned-verdict claim hold exactly.
- **Deploy-guide `[today]` row** (`README.md:38`): HELD — `.github/workflows/release.yml`, `Dockerfile`, `nfpm.yaml` all exist; DEPLOY.md:8-13 describes the smoke job. (The earlier `a0c0dbf` "reconcile the deploy-docs row" landed.)
- **DEPLOY.md flags vs CLI** (`docs/DEPLOY.md:28,62,89,127`): HELD — `belay serve` declares `--listen` (`cmd/belay/serve.go:214`), `--secrets-key-file` (`serve.go:230`, help = `secretsKeyFileHelp`); the DEPLOY.md:92-102 verbatim help block matches `cmd/belay/secrets_unlock.go:37` byte-for-byte. `--tpm2-device` and `ImportCredential` are correctly attributed to systemd-creds, not to a belay flag. `Dockerfile` builds `./cmd/belay` CGO-off on `distroless/static-debian12:nonroot` — matches DEPLOY.md:19-21.
- **Secrets hints vs real CLI verbs** (`README.md:160`, `docs/DEPLOY.md:143-145`, `cmd/belay/main.go:129`): HELD — the help says `secrets init|set|list|get|generate`; `cmd/belay/secrets_cli.go:59-76` dispatches exactly `init/set/list/get/generate` (no more, no fewer). The "agents must never invoke" rule is repeated consistently in `main.go:131-132`, `new.go:237-239`, `secrets_cli.go:42`.
- **`belay new` "stage-and-rename atomic"** (`README.md:29`): HELD — `cmd/belay/new.go:72-121` builds in `os.MkdirTemp(".",".belay-new-")`, runs pin+check inside the staged tree, and only then `os.Rename(root,name)`; `defer os.RemoveAll(stage)`. The pass-11 `P11-SC-1` partial-project defect was fixed in `97e7cc7`.
- **Site status claim** (`site/index.html:93-99`): HELD — the status section deliberately carries no counts/benchmarks; the thesis section is the one that carries falsifiable-measurement claims (developed in probe 3).

---

## Probe 2 — The policy files: the shipped zero-grant `.belay-policy` vs the dev variant

### F2 (High — doc-contradiction; narrow blast radius) — the shipped policy's header claims the demo corpus runs its governed-flag fixtures against `.belay-policy.dev`; no mechanism reads that file

- **surface:** `.belay-policy:12` (the shipped zero-grant default, git-tracked) — *"The demo corpus runs its governed-flag fixtures against .belay-policy.dev, a development policy kept out of the shipped default."*
- **tree:** No code path can resolve a `.dev`-named policy. The canonical filename is a constant — `check/policy.go:35` `const PolicyFile = ".belay-policy"` — and resolution walks only for that exact name (`check/policy.go:226,293-309`). Repo-wide grep over Go/YAML/shell/Makefile sources finds **zero** consumers of `.belay-policy.dev` (the only hits are the policy's own header, the philosophy-lane record, the dissent, and `.git/index`). Tests write their own policy fixtures inline (`cmd/belay/main_test.go:203-231`); nothing copies the dev variant into place. The corpus itself (`testdata/redteam`) runs in-process via `runCorpusTool` (`cmd/belay/test.go:688-708`) against the standing zero-grant repo-root `.belay-policy`, and its governed-flag fixture `w3_audit_sibling` pins the **refusal** path (`expect: E_FOREIGN`, no grant honored — confirmed in the 154/154 corpus run).
- **verdict:** CONFIRMED contradiction. The sentence describes a fixture mechanism that does not exist; `.belay-policy.dev` is dead weight — a fully-granted (all six governed flags) policy file tracked at the repo root that nothing reads. Honest calibration: the false sentence lives in a comment of a test-only file, and the miss is in the *safe* direction (nothing is secretly granted; the shipped default is genuinely zero-grant), so the blast radius is small — but per the lane discipline a doc claim the tree contradicts is High, and a fresh reader would wrongly believe the corpus exercises the granted path.
- **fix:** Either reword the `.belay-policy` header to the truth (the corpus pins the *refusal* path against the zero-grant default; `.belay-policy.dev` is a format example only), or wire the mechanism the sentence describes (corpus fixtures that copy the dev policy into a temp root as `.belay-policy`). The first is one line and removes the contradiction.

### HELD (probe 2 cross-checks)

- **Zero-grant shipped default is exactly zero-grant:** `.belay-policy` contains no `grant` lines; its header's list of six governed flags matches the code exactly — `--allow-unaudited-trusted` (`cmd/belay/main.go:419,451,684,718`), `--fs-real`/`--as` (`cmd/belay/run.go:159-160`), `--foreign-env`/`--no-enforce` (`cmd/belay/build.go:100-103`), `--listen` (`cmd/belay/serve.go:214`, recorded in probe 1). No seventh flag, no stale name.
- **Flag-without-grant → E_POLICY** (`README.md:76`, both policy headers): HELD — `cmd/belay/policy.go:12-14` refuses a governed flag without a matching grant with one `E_POLICY`; `check/policy.go:279` extends the refusal to flags passed via stdin.
- **Sibling refusal (S2, "a policy beside the source is agent-writable territory and is refused")** (`README.md:76,151`, both policy headers): HELD — `check/policy.go:293-309` implements exactly that, with the diagnostic at `check/policy.go:125`.
- **The dev variant is loud, not hidden:** `.belay-policy.dev:1-6` declares "DEVELOPMENT POLICY … NOT shipped for public use" and labels its grants TEST-ONLY. The failure recorded above is a stale sentence, not a concealed grant.

---

## Probe 3 — The falsifiable-thesis mechanisms: the site's measured-property claims vs the enforcement that exists

### F3 (High — measurement-without-mechanism, carried and re-confirmed) — the verdict-diff gate is still claimed in present tense on two public surfaces while the gate is not in the tree at close-out

- **surface:** `README.md:154` — *"'No silent security regressions' is enforced by a verdict-diff gate, not by convention."* `site/index.html:122` — *"Enforced by the verdict-diff gate over the pinned corpus."* These are the north star and one of the three measured properties of the falsifiable thesis (`site/index.html:113-125`).
- **tree at close-out (HEAD `be5f9b1`, checked immediately before writing):** `.github/workflows/` contains `ci.yml`, `release.yml`, `site.yml`, `wiki.yml` — **no `verdict-diff.yml`**. Repo-wide grep: "verdict-diff" appears only in the two claim surfaces, the scaffold's discipline card (`cmd/belay/new.go:241`, which teaches the verdict-diff *discipline* — named retraction + pinned test — and claims no tool), the dissent, and the audit records. No base→head diff job, no fail-on-weakening-unless-ledgered mechanism exists.
- **what DOES exist (recorded honestly, per the priority brief):** the mechanism under the claim is real and now stronger than at audit time — `ci.yml:88` runs the pinned corpus (`go run ./cmd/belay test`), every verdict is asserted by a `.expect` sidecar, and the corpus is 154/154 pass at close-out (re-verified empirically). An *accidental* verdict change is red in CI today. What does not exist is the diff that catches a weakening **bundled with a regenerated pin** — the exact path the claim's "not by convention" clause forswears.
- **status of the parallel lane:** the philosophy lane's F1 (`findings-philosophy-pass13.md:22-26,103-119`) and the AUDITS.md remediation row both name the corrective ("build `verdict-diff.yml` or reword README:154/site:122"); the lane is under construction as of this close-out. **Recorded honestly: at the moment this file was written, no gate commit exists in the tree. This is "under construction, not absent, and not yet landed" — the two claim surfaces still outrun the tree.** If the gate lands before the flip, this finding closes by inspection (the diff job exists and fails on unledgered weakening); if the flip happens first, the surfaces must be reworded to the pinned-corpus truth.
- **verdict:** CONFIRMED at close-out. Same class as the philosophy lane's F1 (cross-referenced, not re-litigated): a stated measurement whose named enforcement mechanism is not in the tree. High, because it touches the north star and the falsification statement's own failure mode ("a guarantee breaks silently").
- **fix (unchanged, either branch closes it):** land `verdict-diff.yml` (the design is already written: fetch-depth 0, prove the corpus at base and head, fail on any weakening without a named retraction ledger entry + pinned test), or reword README:154 and site:122 to "enforced by the pinned corpus in CI; the regeneration-diff gate is a named follow-up."

### F3 addendum (2026-12-19, post-close-out) — RESOLVED by `8254aa5`

The gate landed. `.github/workflows/verdict-diff.yml` runs the pinned corpus on every push, every PR, and a nightly cron, emits the JSON verdict artifact, and a jq scan fails the run on any verdict change. `README.md:154` and `site/index.html:122` now name the mechanism that actually runs — the workflow file, the cadence, and the fail-loudly behavior — so the two claim surfaces no longer outrun the tree. The mechanism this probe verified as real at close-out (the pinned corpus, 154/154, every verdict asserted by an `.expect` sidecar) is the same mechanism the gate wraps. F3 moves from OPEN to RESOLVED.

### HELD (probe 3 cross-checks)

- **The front-door count claim is now true** (`README.md:11` — "the red-team corpus is **154/154 pinned verdicts pass**"): CONFIRMED empirically at close-out — `go run ./cmd/belay test` emitted `"counts":{"pass":154,"fail":0,"sampled":0,"unproven":0,"unsampleable":0,"total":154}`. At audit time the README said 146/146 and that was true; the count moved with the fix batch and the README moved with it (see the post-audit note below). The count claim has been accurate at every point checked.
- **`ci.yml` runs the corpus** (`ci.yml:1-2` names it "the pinned red-team corpus"; `ci.yml:88` runs `go run ./cmd/belay test`): HELD — the corpus is genuinely in CI, not a local-only ritual.
- **The falsification statement itself** (`site/index.html:125`): HELD as a statement — it is a design commitment, not a mechanism claim; its only mechanism claim is the verdict-diff sentence carried in F3.
- **The remaining two measured properties** ("cold agent builds a working backend, measured monthly"; "human-governed"): the monthly fresh-agent measurement mechanism was NOT probed this close-out (budget — listed under deferred probes). No verdict is recorded on it here.

---

## Probe 4 — GRAMMAR spec-surface claims (spot-checks executed)

### HELD (probe 4 cross-checks)

- **"The canonical verb list is `belay verbs`; `docs/BUILTINS.md` is generated … and must not be edited by hand"** (`docs/GRAMMAR.md:3-6`): HELD — `docs/BUILTINS.md:1` carries the generated marker ("run `belay verbs --markdown` to regenerate"); the verb dispatch exists (`cmd/belay/main.go:193`); the generation is pinned by `cmd/belay/verbs_test.go`.
- **"`docs/SKILLS.md` is the agent-facing golden path; its fenced programs are machine-checked by `TestSkillsSnippets`"** (`docs/GRAMMAR.md:6-8`): HELD — `TestSkillsSnippets` exists and does exactly that (`cmd/belay/skills_test.go:34-40`: "keeps the agent-facing skills card from lying").
- **The call-result rule now agrees with the front door** (`docs/GRAMMAR.md:624-634` vs the fixed `README.md` law row): HELD — both now state the bounded fixpoint with the same two honest gaps (cycle, contract-less intermediary). The F1 contradiction is resolved at both ends; the spec was never the wrong side.

### Probe-4 scope note (honest)

Probe 4 was executed as spot-checks on the GRAMMAR header's meta-claims plus the F1-adjacent spec section, **not** as a full read of GRAMMAR's ~6800 lines against the dispatch tables. No new GRAMMAR contradiction was found in the sampled surface; the full-surface sweep remains available as follow-up (method: walk each EBNF block and "pinned" sentence in GRAMMAR against `syntax/` and the `belay verbs` output).

---

## Probe 5 — New-adopter design debt (light pass; largely deferred)

### HELD (probe 5 cross-checks)

- **Deferred things are labeled, not hidden** (`README.md:34,96-99`, the table's `[planned]` rows): HELD — remote pack fetch and the curated index are explicitly "deferred (Q1)" in two places; the foreign harness deferrals (virtual-tree view, per-endpoint net grants, generic in-process trusted tier), `?`/unwrap, plain-language claim rendering, and LSP Tier 4 are all named as not-built. `editors/` exists (`code`, `textmate`, README) and is correctly described as carrying the TextMate grammar and the extension, with the LSP still Tier 4.
- **The scaffold teaches discipline, not tools** (`cmd/belay/new.go:213-241`): HELD — the generated `AGENTS.md` states the verdict-diff *discipline* (named retraction + pinned test, P3) and the secrets rule; it claims no enforcement tool, so it stays true regardless of when the gate lands.

### Probe-5 scope note (honest)

Probe 5 was a doc-surface pass only. The intended full method — walk the fresh-adopter path end-to-end (`belay new` into a temp dir, follow the README 60-second example through `check`/`run`/`test`, record every point the docs send the adopter somewhere nonexistent) — was NOT executed (budget; listed under deferred probes).

---

## Post-audit note — the corpus-count drift

The HELD section of probe 1 records "146/146," true at audit HEAD `da69553`. At close-out the count is **154/154** (verified empirically; see probe 3). The eight records moved in with the pass-13 fix batch — the F2 graduations (the paren-receiver parity pin, e.g. `g03b_taint_field_paren_recv`) and the secrets composite-leak pins (`secret_record_route_leak`, `secret_enum_payload_leak`, `secret_error_embed_leak`, and the rest of the `secret_*_leak` family). The claim structure held throughout the move: every record stays verdict-pinned, the batch strengthened expectations only (no weakening, no retraction), and the front-door count sentence was updated in the same batch, so `README.md:11` is accurate at close-out. The count drift is growth by graduation (P3), not drift.

---

## Deferred probes (what was NOT executed, with the intended method)

- **Probe 3 partial — the monthly fresh-agent onboarding measurement** (thesis property 1, `site/index.html:120`). Intended method: locate the measurement's record (the fresh-agent test runs and their findings), check whether "measured monthly" is backed by a dated record or is an aspiration, and record measurement-without-mechanism if the latter. Not executed (budget went to F3's gate check and probes 2/4).
- **Probe 4 partial — the full GRAMMAR surface sweep.** Intended method: walk each EBNF block and each "pinned by a test" sentence in `docs/GRAMMAR.md` against `syntax/`, the dispatch tables, and `belay verbs` output. Only the header meta-claims and the F1-adjacent call-result section were checked. Not executed as a sweep (budget).
- **Probe 5 partial — the end-to-end fresh-adopter walk.** Intended method: `belay new` into a temp dir, follow the README 60-second example through `check`/`run`/`test`, record every point the docs send the adopter somewhere nonexistent. Only the doc-surface deferral labels were checked. Not executed as a walk (budget).

## Overall design verdict

The design/spec lane closes **green-with-two-open-claims**. The F1 contradiction — the lane's original High — is fixed and verified at both ends (`a1b0817`; README and GRAMMAR now agree; the pin is cited). The mechanism layer held everywhere it was probed: the corpus is 154/154 pinned verdicts with the fix batch's graduations riding in cleanly, the shipped policy is exactly zero-grant with the six governed flags matching code one-for-one, the sibling-refusal and `E_POLICY` rules are implemented as documented, the generated docs carry their markers and pins, and every deferred capability is labeled rather than hidden. The two open findings (F2, F3) are both in the claims layer, not the mechanism layer: a stale header sentence in a test-only policy file, and the verdict-diff gate asserted in present tense while its commit does not yet exist (under construction in a parallel lane — recorded as of `be5f9b1`, honestly, not as landed). The pattern from the philosophy lane repeats — the landing prose runs one gate ahead of the mechanism — and the same two-branch correction closes both: land the gate, or say exactly what is true today.

---

## Close-out addendum (2026-12-19) — the two OPEN findings disposed

Both findings from the lane's own close-out (recorded at `be5f9b1`) are now disposed; the verdict above describes the state at that close-out and is superseded on these two points by this dated addendum.

- **F3 — RESOLVED by `8254aa5`.** The verdict-diff gate exists (see the probe-3 addendum): push/PR/nightly cron, the JSON verdict artifact, the jq scan. `README.md:154` and `site/index.html:122` name the mechanism that runs.
- **F2 — RESOLVED by reword, not a mechanism build.** The `.belay-policy` header sentence was edited to state what is true: the shipped policy is the canonical grant set, `.belay-policy.dev` is an illustrative variant that no mechanism reads (`check/policy.go:35` pins the canonical name; zero consumers repo-wide), and the corpus's governed-flag fixtures pin the *refusal* path against the zero-grant default (`w3_audit_sibling` expects `E_FOREIGN` — no grant honored). Pin check before the edit: no test or corpus artifact reads the shipped file's bytes — tests write their own policy fixtures inline or copy them from `testdata/**/.belay-policy`, no `.expect` sidecar names a policy path, and no consumer of `.belay-policy.dev` exists outside the audit records — so no pin broke. The edit is comment-only, zero-grant-preserving, honest-strengthening (it removes a false claim; it adds no authority).
