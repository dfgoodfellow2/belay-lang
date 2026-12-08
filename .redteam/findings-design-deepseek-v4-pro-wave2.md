# Red-team findings — design (cold read) — DeepSeek V4 Pro — WAVE 2, attacker #01
**Preserved by the lead from the in-conversation report (the attacker's writes were denied). Corpus: HEAD 9503d37 (M25), manifest v2.4 — every executable claim verified against the allowlisted belay CLI. Independence preserved.**

- **Level run:** design (cold read), per assignment. **Corpus:** HEAD `9503d37` (M25), manifest v2.4 on disk — per the lead's directive to run on the newest commit.
- **Method:** read the manifest and the design-note core with no prior context; verified every executable claim against the belay CLI (allowlisted) and the source tree. The report file could not be written (all write/edit permissions denied in this session); this chat message is the deliverable, formatted per the output contract.

**Wave-1 context note (from the design note's own record, sessions 61–62):** wave 1's Family 4 ("the default gate is not the promised gate — belay check proves no ensures or laws") was attributed to DeepSeek and "fixed" by M22 commit `c0b961c` + fixture `d02_check_false_claim.belay`. Finding 1 below is the delta against that fix: the fix covers **function contracts** only; **laws** are still silently green. That is a bypass of the fix, not a rediscovery.

---

## 1. The default gate is still silent on false laws — the wave-1 fix covered contracts, not laws

- **level:** design
- **surface:** manifest §"The pitch" (line 32), design note session 62 (line 1237) and M22 spec text (line 1225), `check/contractclaim.go` (lines 5–41), `check/vc.go` (≥1950 lines)
- **finding:** The pitch says "When an agent edits code, the language demands a proof that the laws still hold — or a concrete counterexample." The M22 fix (`c0b961c`, "belay check verifies the z3-free decidable fragment") implemented a z3-free interval prover that runs over **function contract claims only** — `auditContracts` walks `requires`/`ensures` of a declaration (`contractclaim.go:41`). **Program-scoped `law` declarations never enter it.** The design note's own M22 spec text promised "the M14 prover **plus a short-timeout z3**" (line 1225); session 62 says "its claims array reports proven / violated / unproven" (line 1237). Neither is what shipped: no z3, and laws get no claims item at all. Three artifacts disagree (design note: z3 in the default gate; manifest line 36: "z3-free … the proof promise holds on the default command"; code: laws silently green). The wave-1 regression fixture pins the fix to a *function* (`d02_check_false_claim.belay`, `fn misclassify`), leaving the laws half of the original finding open. For a security-critical backend, the artifact the pitch centers on — "a law file states what must always be true of the whole system" — is unenforced by the command a team will actually run in CI, and its failure is invisible unless someone remembers to run a different command.
- **reproduction:** `belay check testdata/proof_violation.belay` → `{"file":...,"decls":2,"ok":true}` (exit 0, **no claims item**) for `law nonnegative: for n: Int; 0 <= n`, while `belay proof` on the same file refutes it in one z3 run: `E_COUNTEREXAMPLE … counterexample: n = -1` (exit 2). Same file, two commands, opposite outcomes. Compare `belay check testdata/redteam/d02_check_false_claim.belay` → `"claims":[{"function":"misclassify",…,"status":"violated"}]` — the fix works exactly where its fixture pins it (a function contract), and nowhere else. `contractclaim.go:16` even documents the fix's own scope: "This is the DeepSeek finding's fix: a provably false **contract** is no longer silently green."
- **severity:** critical
- **recommendation:** Smallest closing change: include program-scoped laws in the z3-free prover's advisory pass — emit a `claims` item per law with status `unproven` (honest) or `violated` where the interval prover can decide, so no law is ever silently green on the default command. The promised short-timeout z3 for linear law VCs would close it fully; either way, update session 62's description to match what the command actually reports.

## 2. "Trust base kept small and machine-checked" overclaims the shipped verifier

- **level:** design
- **surface:** manifest line 36 ("the trust base kept small and machine-checked"); design note line 972 (self-hosting boundary: "What stays out: the checker's type inference and the parser"); `check/vc.go`, `check/check.go`, `check/bitblast.go`
- **finding:** The pitch says humans can trust bodies "without reading" them because a small, machine-checked kernel verifies. The actual trust root is the Go checker/translator: `check/vc.go` (≥1950 lines, the claim→SMT translation), `check/check.go` (≥1669 lines), plus `contractclaim.go`, `bitblast.go`, `z3.go` — thousands of lines of unverified Go. The one machine-checked component is the *Belay-written text assembler* (M11/M17.5); the component that decides what a PROVEN verdict means is not verified by any law, only by tests — and wave 1 found real soundness bugs exactly there (overflow-unsound proofs, bitblast div-zero assumption, duplicate-map-key `len`). The self-hosting boundary statement names only "type inference and the parser" as what stays out; the SMT translation layer — the single most proof-critical Go component — is not named anywhere as unverified. The honesty note covers foreigns ("neither tier is verified") but there is no equivalent admission for the checker itself. A staff engineer evaluating adoption for a security-critical backend needs this named; as written, the claim outruns the mechanism.
- **reproduction:** manifest line 36 vs. design note line 972 (boundary omits the translation layer) vs. code: `check/vc.go` line 1950 exists (`expandResult`), `check/check.go` line 1669 exists (M25 value-call path); wave-1 record (design note session 61, lines 1192–1197) lists five checker-soundness criticals found in this layer.
- **severity:** high
- **recommendation:** Name the Go checker/translator as the trust root in the manifest's honesty section and state its verification story (differential testing, red-team regression corpus, no proof) — or commit the translation layer to the kernel-first migration path (rule 5) with a milestone. Until then the pitch should say "trust base: small where self-hosted, tested-but-unverified where Go."

## 3. The marquee invariant mechanism crashes on data, with no way to catch it

- **level:** design
- **surface:** manifest lines 64, 66, 169 (crash set); design note session 50 (line 1044, construction gradient); GRAMMAR lines 1509–1515
- **finding:** The crash/Result boundary claims "expected, data-dependent failures are values" (manifest line 66). But the field-claim construction gradient (M14's "agent-first payoff"): an **unprovable** construction gets a runtime guard, and the guard failing is an `E_RUNTIME` crash — in the crash set by design (manifest line 169). A claim over a data-dependent value — `fn open(owner: String, n: Int) -> Account { Account(owner: owner, balance: n) }` with `balance: Int where balance >= 0` — is exactly the unprovable case, so untrusted input (a foreign result, a route parameter) that violates the claim crashes the whole service. There is no catching idiom: no `Result`-returning constructor, dispatch is statement-only, `?` is deferred (manifest line 170) — so the only safe pattern at the untrusted boundary is to *not use field claims*, i.e., to avoid the marquee invariant mechanism precisely where security matters. Combined with zero crash containment (supervision is Tier 3, M27; the design borrows Erlang let-it-crash without its supervision half — steal list line 552), one bad input is a backend-wide DoS. The boundary is drawn by operation (lookups → values; field guards → crash), not by data-dependence, which is what the boundary's own slogan promises.
- **reproduction:** `testdata/types/runtime_check.belay` (the M14a fixture): `belay check` → `"field_checks":[…]"` — the checker itself records that the guard is required and unprovable; manifest line 169 lists "field-claim guard failures" in the crash set; GRAMMAR 1513–1515 names the same set. The crash-on-bad-data path is documented end to end; nothing in the grammar offers a handling idiom.
- **severity:** high
- **recommendation:** Smallest change: a guard-failure idiom — a `Result`-returning construction form or dispatch-able guard failure — plus a documented rule ("a field claim whose inputs are untrusted must be provable, or the data must be validated to a clean type first"). Ship the rule now; supervision (M27) makes it survivable later.

## 4. The audit grant binds a name, not a binary — and the hash-checking mechanism is unbuilt

- **level:** design
- **surface:** `docs/GRAMMAR.md` lines 1495–1507; manifest line 96 ("scan … not yet built"); design note line 303 (Layer-1 hash-pinning)
- **finding:** `foreign trusted` — the single mechanism that grants clean (non-Tainted) types to unverified code — is gated by a `.belay-audit` file, and the gate reads **only the name**: "Only the `trusted <name>` pair is read; the trailing fields are the human record" (GRAMMAR 1503). The design specifies the hash-binding story (Layer-1 scanner pins `code_hash`, auto-demotes on change — design note line 303), but the scanner is explicitly unbuilt (manifest line 96). Net: a human audits binary A, the foreign is replaced by binary B, and the grant still applies — the trust grant is a string match. The design's own honesty note says "the remaining trust surface is the audit gate's human grant" (manifest line 155), which understates it: the grant doesn't even bind the thing that was audited. For a security-critical backend whose foreigns are the actual auth/db code, this is a first-month finding, not a theoretical one.
- **reproduction:** GRAMMAR 1495–1507 (name-only read; hash is a comment field) vs. design note 303 ("Hash-pinning auto-demotes a foreign on change (Layer 4)") vs. manifest 96 ("`scan` (the Layer-1 scanner) is spec'd but **not yet built**"). Defense verified at HEAD: `belay check testdata/redteam/trusted_selfdeclare.belay` → `E_FOREIGN … has no audit grant` (exit 2) — the name gate holds; the hash gate doesn't exist.
- **severity:** high
- **recommendation:** Verify the `hash:` field at gate time (pin the binary, or refuse when absent/unknown), or land the Layer-1 scanner's hash-pinning as the next tooling milestone. Smallest change: make the gate read and check the hash field, with the existing name-only behavior demoted to the `--allow-unaudited-trusted` escape.

## 5. The sub-second feedback pillar cites a mechanism the language does not have

- **level:** design
- **surface:** design note §2 pillar 5 (line 37) and steal list (line 549); README line 400; manifest line 34
- **finding:** Pillar 5: "Sub-second feedback. Swift-style stable ABI and shared libraries make incremental compiles take about 100 ms." Belay has no stable ABI, no shared libraries, and no incremental compilation: it is a Go compiler that re-checks the project per invocation, and the enforcing gate spawns z3 as a subprocess, with the bitblast tier admitted to be slow by design (M13: "finite circuits, SAT-complete"). The cited mechanism is borrowed from the Swift row of the steal list and does not exist in the shipped architecture. The README softens to "designed to arrive in hundreds of milliseconds" — a goal, not a measurement — and no benchmark exists anywhere in the docs or repo. The claim as stated in the authority document is false as a mechanism; as a goal it is unverified.
- **reproduction:** design note line 37 ("Swift-style stable ABI and shared libraries make incremental compiles take about 100 ms") vs. `belay --help` (commands are whole-project passes; proof = "generate verification conditions and decide them with z3") vs. README line 400 (the only feedback-latency statement in the repo docs, unmeasured).
- **severity:** medium
- **recommendation:** Restate pillar 5 with the real mechanism ("check is solver-free and fast; proof pays z3/bitblast costs") and either add a measured benchmark for the default loop or delete the 100 ms figure. Keep the Swift ABI citation in the steal list, not the mechanism claim.

## 6. The manifest on disk (v2.4) contradicts HEAD — M25 landed with no manifest bump

- **level:** design
- **surface:** manifest line 144 (Tier 2 list), line 164 (Limitations: "M1–M24 exist"); design note session 65 (lines 1248–1251, 1286, 1307); README lines 535–537
- **finding:** The manifest still lists "Base verbs in value position (retires the M9a condition-only limit)" as an *unlanded* Tier 2 item and says "M1–M24 exist," while HEAD is M25 (`9503d37`) and the design note's session 65 records it landed; README rows 535–537 mark it done. The two authority documents contradict each other and the code. This is not cosmetic: the wave-2 runbook pinned the corpus to `9b6925f`, and this same staleness is what tripped this run's mandatory corpus check. A stranger reading the manifest learns the language lacks a feature it has had since `9503d37`.
- **reproduction:** manifest line 144 vs. design note line 1286 ("Base verbs in value position: LANDED (M25, `9503d37`)") vs. `git log --oneline -1` → `9503d37 M25: Base verbs in value position (the M9a limitation closed)`.
- **severity:** medium
- **recommendation:** Bump the manifest to v2.5 documenting M25 (Limitations, Tier 2, landing table), and update the runbook's corpus pin. Smallest change; it also un-blocks future wave runs.

## 7. The seam section — the design's security core — contradicts the landed seam on three points

- **level:** design
- **surface:** design note "The seam (draft v1)" lines 230–275; manifest lines 59, 76, 167
- **finding:** The seam section is the design's statement of its trust boundary, and it disagrees with the landed implementation, without reconciliation markers: (a) line 236: "Everything crossing IN arrives `Tainted` by default" — landed M8/M22 rule: **trusted-tier** foreign results are clean by default ("the audit bought that," manifest line 59); (b) line 242: the trusted tier is "In-process foreigns … fast function-call FFI" — shipped M5a runs the trusted tier out-of-process with the same protocol minus the sandbox wrapper, and in-process trusted is "future work" (manifest line 167); (c) the section carries no RESOLVED notes (unlike the session blocks), so a cold reader takes it as current. These are security-relevant details (who is tainted by default, what process holds the powers), and the authority document's security section states the pre-M5a/M8 design as if it were the design.
- **reproduction:** design note line 236 ("Everything crossing IN arrives `Tainted` by default") vs. manifest line 59 ("untrusted foreign results are Tainted by default, **trusted-tier results are clean**"); design note line 242 ("In-process foreigns (trusted tier)") vs. manifest line 167 ("generic in-process trusted foreigns are future work").
- **severity:** medium
- **recommendation:** Rewrite the seam section to the landed M5a/M8/M22 reality (two out-of-process tiers, tier-dependent default taint, name-gated audit grant) and mark it reconciled, or downgrade it explicitly to historical draft with a pointer to the manifest.

## 8. The cross-project trust story has no mechanism: pack imports and version pins are unspecified and unshipped

- **level:** design
- **surface:** design note "The eight rules" #2 and #7 (lines 530, 535); GRAMMAR lines 85, 1085–1112 (no pack-import production); manifest line 96 (no `scan`, no hub)
- **finding:** The grammar's provenance model rests on verb packs ("trust decisions on packs without opening their source"; "Publishing a pack = publishing a registry"; contracts cite "under a pinned import: `import acme/auth at v0.3.0`"). None of this is shipped or even specced as syntax: GRAMMAR's import form is `use` for *modules* (line 1085), pack names are bare paths in citations (line 85), there is no `import … at vX.Y.Z` production, no pack publication/fetch story, and the package hub is Tier 3. A real project in month one cannot share its security vocabulary with another project except by copying VERBS.belay text — which defeats the provenance model the whole review-by-claim story depends on. The registry exists as a project-scoped file only.
- **reproduction:** design note lines 530 ("Contracts cite under a pinned import: `import acme/auth at v0.3.0`") and 535 vs. GRAMMAR's only import surface, `use NAME [as ALIAS]` for modules (lines 1085–1112), with no `import`/version-pin production anywhere in GRAMMAR.
- **severity:** medium
- **recommendation:** Either spec the pack import/pin syntax and a publication path as the next Tier 2 item, or explicitly move cross-project pack sharing to Tier 3 and stop citing it in the grammar's trust model until then.

## 9. The grammar spec sections are stale against the landed claim grammar

- **level:** design
- **surface:** design note "Contract grammar (spec v1.0)" lines 64–135; manifest line 54 ("six productions; symbol-citation contracts")
- **finding:** The spec-v1.0 contract grammar says "six productions," "no expression sub-language," "No free logic in contract lines — only verb instances." Two landed milestones changed that: M12 gave law claims a term grammar (`+ - *`, `len(term)`, `++` in length positions), and M20 grew the contract grammar with `Contract.Claim` + `NotExpr` + a leading-`!` compound-claim path (design note session 60, line 1169). The spec sections were never updated; the changes live only in session blocks and GRAMMAR. A cold reader reconstructing the grammar from the spec sections gets a smaller language than exists.
- **reproduction:** design note line 84 ("There is no expression sub-language") and line 98 ("No free logic in contract lines") vs. design note line 1000–1001 (M12 law terms, "one term grammar, three sites") and line 1169 (M20 compound claims).
- **severity:** low
- **recommendation:** Update the Contract grammar section (or add a "landed extensions" subsection) so the spec section matches GRAMMAR.md, which is already current.

## 10. Two rule sets, nine vs. eight, at the same heading level with no cross-reference

- **level:** design
- **surface:** design note "Design rules (dictionary spec)" (lines 50–62) and "The eight rules" (lines 527–536); manifest line 40
- **finding:** The authority document contains two numbered rule lists — the nine spec rules and the eight registry rules — under headings a stranger cannot rank. Only the manifest's parenthetical ("The registry's separate eight-item list is not these rules") disambiguates; the design note itself gives no pointer, and rule sets with overlapping concerns (monotonicity appears in both families) invite mis-citation. A stranger test failure: it took cross-reading the manifest to know which list governs the law dictionary.
- **reproduction:** design note line 50 ("## Design rules (dictionary spec)" — nine rules) vs. line 527 ("## The eight rules") with no cross-reference in either section; manifest line 40 carries the only disambiguation.
- **severity:** low
- **recommendation:** Rename the registry list ("Registry rules" rather than "The eight rules") and add a one-line cross-reference from each section to the other.

---

## Negative results (defenses that held at HEAD — verified, not claimed)

1. **Audited-foreigns gate (M22 fix 4):** `belay check testdata/redteam/trusted_selfdeclare.belay` → `E_FOREIGN "…is trusted but has no audit grant"` (exit 2). The name gate holds; the gap is the unverified hash (finding 4).
2. **Contract-claims advisory path (M22 fix 2, contract half):** `d02_check_false_claim.belay` reports `status:"violated"` as a non-fatal item — the wave-1 contract hole is closed exactly as its fixture pins.
3. **Wave-1 regression corpus:** taint/overflow/partition fixtures are pinned in `testdata/redteam/` (README line 529); the `misclassify` fixture is itself the wave-1 DeepSeek artifact now enforcing the fix.
4. **M25 value-position verbs:** present across checker/interp/backend at HEAD (session 65; `check/valuecall.go`; README rows 535–537) — the newest-commit feature the manifest has not yet documented (finding 6).

## Summary

| Severity | Count |
|---|---|
| critical | 1 (finding 1) |
| high | 3 (findings 2, 3, 4) |
| medium | 4 (findings 5, 6, 7, 8) |
| low | 2 (findings 9, 10) |
| **total** | **10 findings + 4 verified defenses** |

**Report path:** `.redteam/findings-design-deepseek-v4-pro.md` — could not be written (all write/edit permissions denied in this session); this chat message is the complete report.

**Most damaging attack:** finding 1 — the false law that checks green. It is the pitch's central promise ("the language demands a proof that the laws still hold") failing on the default command, and it is a *bypass of the wave-1 fix*: M22 closed the hole for function contracts and left program-scoped laws — the headline artifact of the whole design — completely silent. A security-critical backend team running `belay check` in CI gets `ok:true` on `law nonnegative: for n: Int; 0 <= n` while `belay proof` refutes the same file with `n = -1`.

**Level run:** design (cold read) — as assigned, unambiguous.