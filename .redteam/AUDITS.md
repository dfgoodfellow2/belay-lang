# AUDITS — the findings digest

The findings digest: the 80% lookup for the audit corpus. What was audited, what was found, what changed because of it. The complete file listing lives in [AUDITS-INDEX](AUDITS-INDEX) (generated); every entry here links its source.

Mechanical facts only in this skeleton. Anything that needs a verdict, a severity read, or a remediation claim was a `TODO-DEC18` slot; the registers were read and the slots populated 2026-12-18 from the `.redteam/` corpus. The source of truth is the `.redteam/` corpus in the repository at HEAD `1a07a88` (the consolidation commit); the wiki is only a projection of it.

## The audit ledger

One row per audit artifact (one audit generation entry), built from each file's own header: date, HEAD-under-audit, scope, model/lanes. `—` means the header does not state the field — it is not a guess. The headline verdict count is transcribed where the file states one (register verdict totals, explicitly numbered findings, or a verdict-count line); otherwise `—`.

| generation | source file | when | HEAD audited | lanes/models | headline verdict count |
|---|---|---|---|---|---|
| pass 6 | [`pass6-a-consolidated.md`](AUDITS/pass6-a-consolidated) | — | `646a728` (+ `7067962` Phase B / Lane D addenda) | A1 seaglass-alpha-free · A2 iceman (model not stated) · B1 beam-free · B2 nemotron-3.5-super-vl-free · C1 deepseek-v4.1-flash-free · C2 beam-free · Phase B deepseek-v4-pro | 28 unique findings → 29 rows at close |
| pass 6 | [`findings-security-seaglass-pass6.md`](AUDITS/findings-security-seaglass-pass6) | — | `646a728` | A1 — seaglass-alpha-free (transport & identity) | — |
| pass 6 | [`findings-security-iceman-pass6.md`](AUDITS/findings-security-iceman-pass6) | — | `646a728` | A2 — iceman (model not stated in file) | — |
| pass 6 | [`findings-security-beam-pass6.md`](AUDITS/findings-security-beam-pass6) | — | `646a728` | B1 — beam-free (belay-db foreign) | — |
| pass 6 | [`findings-security-nemotron-pass6.md`](AUDITS/findings-security-nemotron-pass6) | — | `646a728` | B2 — nemotron-3.5-super-vl-free (db foreign + served db) | — |
| pass 6 | [`findings-security-deepseek-flash-pass6.md`](AUDITS/findings-security-deepseek-flash-pass6) | 2026-11-30 | `646a728` | C1 — deepseek-v4.1-flash-free (D-RESP / oracle / banner) | — |
| pass 6 | [`findings-security-mimo-pass6.md`](AUDITS/findings-security-mimo-pass6) | — | `646a728` | C2 — beam-free (oracle & consent) | — |
| pass 6 | [`findings-security-flint-pass6.md`](AUDITS/findings-security-flint-pass6) | — | `7067962` | D1 — flint (iceman-contributor pairing lane; taint/login/TTL/grants) | — |
| pass 6 | [`findings-security-nemotron-lightning-pass6-d2.md`](AUDITS/findings-security-nemotron-lightning-pass6-d2) | — | — | D2 — nemotron-lightning (session TTL) | — |
| pass 6 | [`findings-security-deepseek-pro-pass6-phaseb.md`](AUDITS/findings-security-deepseek-pro-pass6-phaseb) | — | `7067962` | Phase B — deepseek-v4-pro (strong-model fallback) | 6 DECIDED |
| pass 7 | [`pass7-a-consolidated.md`](AUDITS/pass7-a-consolidated) | — | `0ebb616` | A1/A2/B1/B2/C1/C2/D1/D2 — seaglass, nemotron-super-vl, beam, deepseek-flash, iceman-contributor, flint-40b, iceman, mimo-v2.6-flash | 24 unique findings |
| pass 7 | [`pass7-wave1-register.md`](AUDITS/pass7-wave1-register) | — | `0ebb616` | wave 1 — A1/B1/C1 | 14 unique findings |
| pass 7 | [`pass7-b4-design-lane.md`](AUDITS/pass7-b4-design-lane) | — | `0ebb616` | B4 — design-note-first lane | — |
| pass 7 | [`findings-security-seaglass-pass7.md`](AUDITS/findings-security-seaglass-pass7) | 2026-12-01 | `0ebb616` | A1 — seaglass-alpha-free (memory) | — |
| pass 7 | [`findings-security-nemotron-super-vl-pass7.md`](AUDITS/findings-security-nemotron-super-vl-pass7) | — | `0ebb616` | A2 — nemotron-3.5-super-vl-free (memory) | — |
| pass 7 | [`findings-security-beam-pass7.md`](AUDITS/findings-security-beam-pass7) | — | `0ebb616` | B1 — beam-free (transport) | 11 verdicts (1 CONFIRMED · 1 UNDECIDED · 6 DEFENSE-HELD · 3 not probed) |
| pass 7 | [`findings-security-deepseek-flash-pass7.md`](AUDITS/findings-security-deepseek-flash-pass7) | — | `0ebb616` | B2 — deepseek-v4.1-flash-free (transport) | — |
| pass 7 | [`findings-security-iceman-contributor-pass7.md`](AUDITS/findings-security-iceman-contributor-pass7) | — | `0ebb616` | C1 — iceman-contributor-free (iteration) | — |
| pass 7 | [`findings-security-flint-pass7.md`](AUDITS/findings-security-flint-pass7) | — | `0ebb616` | C2 — flint-40b-free (iteration) | — |
| pass 7 | [`findings-security-iceman-pass7.md`](AUDITS/findings-security-iceman-pass7) | 2026-12-01 | `0ebb616` | D1 — iceman-free (cross-cutting) | — |
| pass 7 | [`findings-security-mimo-pass7.md`](AUDITS/findings-security-mimo-pass7) | — | `0ebb616` | D2 — mimo-v2.6-flash-free (cross-cutting) | — |
| wave 2 | [`findings-design-deepseek-v4-pro-wave2.md`](AUDITS/findings-design-deepseek-v4-pro-wave2) | — | `9503d37` (M25) | design #01 — deepseek-v4-pro (cold read) | — |
| wave 2 | [`findings-spec-claude-haiku-5-5-wave2.md`](AUDITS/findings-spec-claude-haiku-5-5-wave2) | — | `9503d37` (M25) | spec #04 — claude-haiku-5-5 (all reproductions UNEXECUTED) | — |
| wave 2 | [`findings-spec-minimax-m3.1-flash-wave2.md`](AUDITS/findings-spec-minimax-m3.1-flash-wave2) | 2026-11-26 | `9503d37` (M25) | spec #06 — minimax-m3.1-flash | 11 [static] |
| wave 2 | [`findings-security-grok-4.7.md`](AUDITS/findings-security-grok-4.7) | 2026-11-26 | `9503d37` (M25) | security #03 — grok-4.7 slot (second lineage) | — |
| wave 2 | [`findings-security-kimi-k3.1-pro.md`](AUDITS/findings-security-kimi-k3.1-pro) | — | `9503d37` (M25) | security — kimi-k3.1-pro | — |
| wave 2 | [`findings-spec-glm-5.3-flash.md`](AUDITS/findings-spec-glm-5.3-flash) | — | `9503d37` (contract `9b6925f`) | spec #05 — glm-5.3-flash | — |
| wave 2 | [`findings-spec-minimax-m3.1-flash.md`](AUDITS/findings-spec-minimax-m3.1-flash) | — | `9503d37` (contract `9b6925f`) | spec #06 — minimax-m3.1-flash (state mismatch report) | — |
| wave 3 | [`findings-design-deepseek-v4-pro-wave3.md`](AUDITS/findings-design-deepseek-v4-pro-wave3) | 2026-11-27 | `d1470f7` | design #01 — deepseek-v4-pro | 3 |
| wave 3 | [`findings-security-kimi-k3.1-pro-wave3.md`](AUDITS/findings-security-kimi-k3.1-pro-wave3) | 2026-11-26 | `d1470f7` | security #02 — kimi-k3.1-pro | — |
| wave 3 | [`findings-security-deepseek-v41-flash-wave3.md`](AUDITS/findings-security-deepseek-v41-flash-wave3) | 2026-11-27 | `d1470f7` | security #03 — deepseek-v4.1-flash (grok-4.7 substitute) | — |
| wave 3 | [`findings-spec-minimax-m3-wave3.md`](AUDITS/findings-spec-minimax-m3-wave3) | 2026-11-26 | `d1470f7` | spec #04 — minimax-m3 (haiku-5.5 substitute) | — |
| wave 3 | [`findings-spec-glm-5.3-flash-wave3.md`](AUDITS/findings-spec-glm-5.3-flash-wave3) | 2026-11-26 | `d1470f7` | spec #05 — glm-5.3-flash | — |
| wave 3 | [`findings-spec-minimax-m3.1-flash-wave3.md`](AUDITS/findings-spec-minimax-m3.1-flash-wave3) | 2026-11-26 | `d1470f7` | spec #06 — minimax-m3.1-flash | — |
| wave 5 | [`findings-design-deepseek-v4-pro-wave5.md`](AUDITS/findings-design-deepseek-v4-pro-wave5) | 2026-11-27 | `b6bae57` | design #1 — deepseek-v4-pro | 1 |
| wave 5 | [`findings-security-deepseek-v41-flash-wave5.md`](AUDITS/findings-security-deepseek-v41-flash-wave5) | 2026-11-27 | — | security S1 — deepseek-v4.1-flash | — |
| wave 5 | [`findings-security-deepseek-v41-flash-wave5b.md`](AUDITS/findings-security-deepseek-v41-flash-wave5b) | 2026-11-27 | `b6bae57` | security #2 — deepseek-v4.1-flash | — |
| wave 5 | [`findings-security-qwen38max-wave5.md`](AUDITS/findings-security-qwen38max-wave5) | 2026-11-29 | `b6bae57` | security #3 — qwen3.8-max | — |
| wave 5 | [`findings-impl-kimi-k27-code-wave5.md`](AUDITS/findings-impl-kimi-k27-code-wave5) | 2026-11-27 | `b6bae57` | impl #4 — kimi-k2.7-code | — |
| wave 5 | [`findings-spec-glm-5.3-flash-wave5.md`](AUDITS/findings-spec-glm-5.3-flash-wave5) | 2026-11-27 | `bc767cf` | spec S2 — glm-5.3-flash | — |
| wave 5 | [`findings-spec-glm-53flash-wave5.md`](AUDITS/findings-spec-glm-53flash-wave5) | 2026-11-27 | `b6bae57` | spec #5 — glm-5.3-flash | — |
| wave 5 | [`findings-spec-minimax-m3-wave5.md`](AUDITS/findings-spec-minimax-m3-wave5) | 2026-11-28 | `b6bae57` | spec #6 — minimax-m3 | — |
| pass 8 | [`pass8-a-consolidated.md`](AUDITS/pass8-a-consolidated) | — | `612e662` | S1 pack trust · S2 admission · S3 construct · S4 auth pack · S5 time surface | — |
| pass 8 | [`pass8-s1-pack-trust.md`](AUDITS/pass8-s1-pack-trust) | — | `612e662` | S1 — pack trust machinery | — |
| pass 8 | [`pass8-s2-admission.md`](AUDITS/pass8-s2-admission) | — | `612e662` | S2 — pack admission/citation | — |
| pass 8 | [`pass8-s3-construct.md`](AUDITS/pass8-s3-construct) | — | `612e662` | S3 — construct / multi-file core | — |
| pass 8 | [`pass8-s4-auth-pack.md`](AUDITS/pass8-s4-auth-pack) | — | `612e662` | S4 — auth pack enforcement | — |
| pass 8 | [`pass8-s5-time-lexer.md`](AUDITS/pass8-s5-time-lexer) | — | `612e662` | S5 — time surface (duration literals + formatting verb) | — |
| pass 8 | [`pass8-b5-confirmations.md`](AUDITS/pass8-b5-confirmations) | — | `612e662` | B5 — cheap confirmations (settling SUSPECTEDs) | — |
| pass 9 | [`pass9-a-consolidated.md`](AUDITS/pass9-a-consolidated) | — | `fc5e68b7` | runloop-laws · trace-pin · ergonomics · report chain arcs | — |
| pass 10 | [`pass10-a-consolidated.md`](AUDITS/pass10-a-consolidated) | — | `d44c47d` | Tier 0 · taint seam · numeric pair · collections/Map · enum payloads/rows_since · showcase | — |
| pass 11 | [`pass11-a-consolidated.md`](AUDITS/pass11-a-consolidated) | — | `efd7684` | A auth · B net · C collections · D Tier 0 · E dissent — all five lanes on default `glm-5.3-flash` | — |
| pass 11 | [`findings-auth-pass11.md`](AUDITS/findings-auth-pass11) | — | `efd7684` | A — auth arc (AP-1..4) + pass-10 fix verification | — |
| pass 11 | [`findings-net-pass11.md`](AUDITS/findings-net-pass11) | — | `efd7684` | B — NET arc (NET-1..3) | — |
| pass 11 | [`findings-collections-pass11.md`](AUDITS/findings-collections-pass11) | — | `efd7684` | C — collection family + Map semantic + RK-1 | — |
| pass 11 | [`findings-tier0-pass11.md`](AUDITS/findings-tier0-pass11) | — | `efd7684` | D — Tier 0 + scaffold (PARTIAL — step budget expired) | — |
| pass 11 | [`findings-dissenter-pass11.md`](AUDITS/findings-dissenter-pass11) | 2026-12-06 | `efd7684` | E — dissenter | — |
| pass 12 | [`findings-security-glm-5.3-flash-pass12.md`](AUDITS/findings-security-glm-5.3-flash-pass12) | 2026-12-11 | `d6465c5` | glm-5.3-flash security (one panel member, independent pass) — net arc · numeric tier · SECRETS design · public-flip mechanics | 4 new CONFIRMED (Med ×3, Low ×1) · 2 re-verification CONFIRMED (Med ×2) · 1 Low-Med design · 2 DEFENSE-HELD rows (8 pinned behaviors) |
| pass 13 | [`findings-security-pass13-secrets.md`](AUDITS/findings-security-pass13-secrets) | — | `da69553` | secrets kernel — the SECRETS trust surface landed after pass 12 (`81efc29`/`f9441ad`/`8c5bd4f`): `Secret<T>` anti-oracle, door resolution, hardened store, unlock path | 1 High (executed) · 1 Medium `[static]` · 1 Low `[static]` · 1 lane-B cross-ref |
| pass 13 | [`findings-security-pass13-lawfixpoint.md`](AUDITS/findings-security-pass13-lawfixpoint) | — | `da69553` | law mechanism (lane B) — `conformanceVC`/`conformanceClaims` two-query entailment, the L3 bounded fixpoint, `guardsEntailed`, the conformance-quadrant fixtures | 3 High-class reproductions · 1 silent-drop confirmed · 1 negative control held · the guard asymmetry confirmed · the doubled-rows artifact noted |
| pass 13 | [`findings-security-pass13-parser.md`](AUDITS/findings-security-pass13-parser) | — | `da69553` | parser/formatter robustness — fmt fixed-point, paren-receiver spelling parity, adversarial parse chains (landed in-tree at `939a299`) | 3 High (executed) · 1 Medium-High (executed) |
| pass 13 | [`findings-security-pass13-interp.md`](AUDITS/findings-security-pass13-interp) | — | `da69553` | interpreter/gym core — the deterministic gym, runloop, scheduler, value system, pin replay, capability tables | 3 findings: 1 Medium `[executed]` · 2 Low `[static]`; verdict: the deterministic core holds |
| pass 13 | [`findings-security-pass13-cbackend.md`](AUDITS/findings-security-pass13-cbackend) | 2026-12-19 | `da69553` | C backend + trust perimeter — the C emitter, `bel_rt` runtime (vendored monocypher), Landlock confinement, differential parity, RC reclamation | 3 findings, all Medium, all executed; the perimeter's integrity/FS core holds |
| pass 13 | [`findings-design-pass13.md`](AUDITS/findings-design-pass13) | 2026-12-19 | `da69553` | design/spec — the front-door README, site thesis, policy files, GRAMMAR spec surface (CLOSED 2026-12-19 — probes 1–3 executed, 4–5 as spot-checks with the deferred remainder itemized in the file; the file records the lane's ledger) | 3 findings, all closed: F1 FIXED `a1b0817` · F2 reworded (the `.belay-policy` header overclaim; the shipped policy is the canonical grant set, `.belay-policy.dev` is illustrative-only) · F3 RESOLVED `8254aa5` (the verdict-diff gate) · 19 HELD cross-checks across the five probes |
| pass 13 | [`findings-philosophy-pass13.md`](AUDITS/findings-philosophy-pass13) | 2026-12-19 | `da69553` | philosophy drift — doctrine vs the week's rapid build (29 commits `43b1d26` → `da69553`): the law-conformance arc, the SECRETS arc, the policy swap, the adoption layer | 6 findings: 3 MATERIAL (F1 the verdict-diff gate claim, F2 the email-scrub recipe, F3 the secrets docs gap) · 3 MINOR |
| pass 13 | [`dissent/dissent-2026-12-18-pass13.md`](AUDITS/dissent/dissent-2026-12-18-pass13) | 2026-12-18 | `da69553` | dissent — the law-conformance, SECRETS, policy-swap, and falsifiable-thesis surface (glm-5.3-flash) | 0 critical · 1 high · 6 medium · 1 suspected critical-shape (~40%) |
| fit analysis | `git show 43b1d26:.redteam/belay-fit-skiracing-2026-12-06.md` (retired at `1a07a88`) | 2026-12-06 | — | — (static fit; Apps Script/V8 SkiRacing-scoring) | — |
| fit analysis | `git show 43b1d26:.redteam/belay-fit-skiracing-scoring-2026-12-06.md` (retired at `1a07a88`) | 2026-12-06 | — | — (static fit; Ruby 3.4/Sinatra Refactored-skiracing-scoring) | — |
| fit analysis | [`belay-fit-hexainsight-2026-12-06.md`](AUDITS/belay-fit-hexainsight-2026-12-06) | 2026-12-06 | — | — (static fit; HexaInsight — Phoenix 1.7.21/LiveView/Elixir) | — |
| repo audit | [`findings-hungerg-repo-audit-b6bae57.md`](AUDITS/findings-hungerg-repo-audit-b6bae57) | 2026-11-27 | `b6bae57` | HungerG — repository + Obsidian-spec audit | — |
| repo audit | [`findings-spec-hungerg-free-b6bae57.md`](AUDITS/findings-spec-hungerg-free-b6bae57) | 2026-11-27 | `b6bae57` | HungerG — spec review (shell-restricted session) | — |
| repo audit | [`findings-beam-agent-review-2026-11-28.md`](AUDITS/findings-beam-agent-review-2026-11-28) | 2026-11-28 | `b6bae57` | Beam — independent agent review | — |
| repo audit | [`findings-repo-exploration-2026-11-28.md`](AUDITS/findings-repo-exploration-2026-11-28) | 2026-11-28 | — | repository exploration | — |
| repo audit | [`findings-impl-kimi-k2.7-code.md`](AUDITS/findings-impl-kimi-k2.7-code) | — | `82d30f7` (M20) | spec/impl — kimi-k2.7-code | — |
| repo audit | [`findings-spec-minimax-m2.7.md`](AUDITS/findings-spec-minimax-m2.7) | — | `82d30f7` (M20) | spec — minimax-m2.7 | — |
| repo audit | [`findings-design-deepseek-v4-pro.md`](AUDITS/findings-design-deepseek-v4-pro) | 2026-11-26 | `82d30f7` (M18b/M19/M20) | design cold read #01 — deepseek-v4-pro | — |
| repo audit | [`findings-spec-claude-haiku-5-5.md`](AUDITS/findings-spec-claude-haiku-5-5) | — | — | spec #04 — claude-haiku-5-5 (wave 1; UNEXECUTED source traces) | — |
| repo audit | [`c1-audit.md`](AUDITS/c1-audit) | — | — | compiled TCB — identity, scheduler, runloop, foreign, serve (FINAL C1-4, extended through C3-5) | — |
| dissent | [`dissent/dissent-2026-11-28-gate-and-trust-boundary.md`](AUDITS/dissent/dissent-2026-11-28-gate-and-trust-boundary) | 2026-11-28 | `b6bae57` | dissent — gate agreement and trust boundary | — |
| dissent | [`dissent/dissent-2026-11-30-run-arc.md`](AUDITS/dissent/dissent-2026-11-30-run-arc) | 2026-11-30 | — | dissent — run arc (RUN-1..RUN-5) | — |
| archived m18-20 | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) | — | `82d30f7` (M18-20) | archived security — grok-4.7 slot (gemini-4-argon substitution) | — |
| archived m18-20 | [`findings-spec-glm-5.3-flash-m18-20.md`](AUDITS/findings-spec-glm-5.3-flash-m18-20) | 2026-11-26 | `82d30f7` (M18-20) | archived spec #05 — glm-5.3-flash | — |

Archived generation note: the two `-m18-20` audits above are earlier-generation audits of the same models (security grok-4.7 slot / spec GLM-5.3-Flash at `82d30f7`, M18–20), superseded as canonical by the M25 audits and preserved per the history-as-data doctrine.

The two SkiRacing fit analyses are not in the tree at `1a07a88` — they were retired by the consolidation commit; they are recovered read-only from their parent `43b1d26` and marked as such in the source-file cell. **Three** fit analyses exist: the two recovered from `43b1d26` (SkiRacing-scoring on V8/Apps Script, and Refactored-skiracing-scoring on Ruby 3.4/Sinatra) plus the third 2026-12-06 fit analysis — `belay-fit-hexainsight-2026-12-06.md` (HexaInsight) — restored into the corpus from the vault archive 2026-12-18 (the consolidation's `git add -A` missed it); the earlier "only two" reading is corrected.

## Findings by class

The five classes below are the lookup shape for findings. Each row carries the verdict, the one-line what (from the finding's own text), and the verified status. Status vocabulary: `FIXED <sha>` / `RETRACTED` / `LATENT` / `FALSIFIED`; P6-era fixes without a findable commit read `FIXED (pre-consolidation; see docs/HISTORY.md)` — no sha is invented.

### Soundness holes

| finding | what | status | source |
|---|---|---|---|
| `g13_map_dup_key_false_len_proof` | a duplicate-key map literal deduplicates at runtime (last-wins, so `["a":1,"a":2].len()` is 1) while `vc.go:mapLitTerm` encodes `len` as the literal entry count — `belay proof` reports PROVEN for a claim the run refutes | FIXED `fe303e9` (M22 batch A — honest map len, entailed-not-assumed) | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — finding 9.1 |
| `g14_int_overflow_unsound_proof` | the fast `modeInt` path models `Int` as unbounded mathematical integers while the runtime wraps int64 — `ensures smt.gt(result, n)` on `n + 1` is marked PROVEN, and `next_val(9223372036854775807)` wraps to `INT64_MIN` at run | FIXED `4e7ff8c` (M22 batch B — overflow guards on the fast Int path; claims conditional on no-overflow) | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — finding 9.2 |
| P9-RL-1 | `in_range`'s argument order is split: the implementation (interp runtime, all three provers) computes `a <= b < c` while conditions.go/GRAMMAR teach `(value, lo, hi)` — doc-conformant invariants are silently weaker predicates, proven at check AND belt-passed at run, with NO backstop | FIXED `3974e3d` (pass-9 remediation — the proof door consumes claims, `in_range` reconciled to the documented order, the pin path validated) | [`pass9-a-consolidated.md`](AUDITS/pass9-a-consolidated) — finding 2 |

### Taint bypasses

| finding | what | status | source |
|---|---|---|---|
| `g01_generic_taint_launder` | the generic type-parameter laundering attack — `Tainted<String>` into `fn identity<T>(x: T) -> T`: `T` binds `Tainted<String>` and the return into `String` is refused `E_TAINT` | DEFENSE-HELD (negative control — returns `E_TAINT`, never a hole; pinned in [attack-taxonomy.md](attack-taxonomy.md) §2, `testdata/redteam/g01_generic_taint_launder.belay`) | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — finding 13.1 |
| m18-20 finding #4 | taint laundering via the `Unknown` fallback: method calls, field access, and compound receivers on `Tainted<T>` fall through to `UnknownType()`, which `Flow` admits into any clean type — plus capability-method arguments checked against `Unknown` | FIXED `8caa514` (M22 fix 3 — taint propagates through field/method/capability/generic access; the laundering family closed) | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — finding 4 |
| P11-NET-6 | the `Response` record is untyped in the checker — a reserved Base name with no field table, so `resp.body` (a hostile foreign body) and `resp.status` are opaque `Unknown`s: the body echoes into a clean `String` route return with no `E_TAINT`, and an Int binds a String silently | OPEN (re-verified open at pass 12, HEAD `d6465c5` — fix batch F-G never landed) | [`findings-net-pass11.md`](AUDITS/findings-net-pass11) — finding 6; re-verification [`findings-security-glm-5.3-flash-pass12.md`](AUDITS/findings-security-glm-5.3-flash-pass12) — finding 2 |

### Trust boundary & authority

| finding | what | status | source |
|---|---|---|---|
| `g11_self_granted_trusted_foreign` | any `.belay` file declares `foreign trusted ...` with no audited-foreigns gate in the code — `ResultType()` treats the trusted result as clean, laundering arbitrary taint with zero compiler diagnostics | FIXED `aad5485` (M22 fix 4 — the audited-foreigns gate: `trusted` requires a human-owned audit grant) | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — finding 8.1, fixture `g11_self_granted_trusted_foreign.belay` |
| P11-A-1 | bind-for-email: `identity.bind(evidence)` matches the evidence against the PUBLIC `u.Email` and returns a verified Principal — `bind(email) → identity.login(p)` mints a full authenticated session for any seeded user with no credential check | FIXED `39b808c` (F-A-1 — bind's credential becomes a device secret; email alone is denied, the login password is not the device secret) | [`findings-auth-pass11.md`](AUDITS/findings-auth-pass11) — finding 1 |
| P6-001 | scope is asserted, not attested: the foreign trusts `{kind,owner,school,expires_at,now}` from the caller — a second consumer asserts `Admin` or `now:0` to resurrect an expired scope | FIXED (pre-consolidation; see docs/HISTORY.md) | [`pass6-a-consolidated.md`](AUDITS/pass6-a-consolidated) — P6-001 (two lineages: B1/B2) |
| P6-002 | raw `row`/`rows`/`count` carry no scope at all — any second consumer dumps the full table | FIXED (pre-consolidation; see docs/HISTORY.md) | [`pass6-a-consolidated.md`](AUDITS/pass6-a-consolidated) — P6-002 (two lineages: B1/B2) |

### Door divergences (check vs run vs build)

| finding | what | status | source |
|---|---|---|---|
| `grok47_f6_foreign_fs_escape` | the sandboxed foreign's filesystem confinement is cwd-only — absolute paths read/write the host with zero bounds, and the harness audit line prints `fs=scratch`, overclaiming to a reviewer | FIXED `c610256` (M28b — real-fs worlds: declared-root confinement, the audit-gated real tier; the absolute-path hole closed) | [`findings-security-grok-4.7.md`](AUDITS/findings-security-grok-4.7) — finding 6, `w2-03/g2/probe.belay`: `fs=scratch` audit line overclaims, absolute paths unconfined |
| `dissent-2026-11-28-f1_build_gate_bypass` | `runBuild` skipped `gateProject` (`cmd/belay/build.go:55-87`); on the dissent's own fixture `testdata/m34/discharge_undecided.belay` check/run/test exited 2 while `build` exited 0 and shipped a binary printing `balance: -2` — the M34 runtime guard silently omitted from the deployable artifact | FIXED ddf5c14 (M40 batch 1, Nov 29 — one day after the dissent; the dissent's own fixture pinned by TestBuildRejectsWhatTheGateRejects + TestWave3FourDoorsAgree; re-verified empirically 2026-12-18: check exit 2, build exit 2, no binary) | [`dissent/dissent-2026-11-28-gate-and-trust-boundary.md`](AUDITS/dissent/dissent-2026-11-28-gate-and-trust-boundary) — finding 1 |
| P11-NET-5 | every net program is check-green but RUN-RED through the CLI: `capabilityMethods` has no `case "net"`, so `VerifyWorld` refuses any world providing a Net capability (`E_WORLD-1`) — the d79dd04 class recurring: the kind mapping landed, the runtime method table was never extended | FIXED `85b000a` (F-F — `case "net": return []string{"host"}` in the runtime method table; re-verified at pass 12: interp → declared `go.net` surface → production foreign → real TLS fetch green end-to-end) | [`findings-net-pass11.md`](AUDITS/findings-net-pass11) — finding 5 |

### Ergonomics & agent loop

| finding | what | status | source |
|---|---|---|---|
| `s09_unmatched_contract_verb` | `E_UNMATCHED_WORD` specified with two legal next moves, implemented nowhere for contract lines | FIXED `3288395` (M23 batch 1 — `E_UNMATCHED_WORD` wired for contract/when citations; typos are errors, not silent UNKNOWNs) | [`findings-spec-minimax-m2.7.md`](AUDITS/findings-spec-minimax-m2.7) — finding 5 |
| P11-SC-1 | `belay new` writes all four skeleton files BEFORE running pin/check — a Belay-keyword module name (`when`, `module`, `route`) leaves a broken partial project on disk with no cleanup, retry refused (`already exists`) | FIXED `97e7cc7` (F-K — `belay new` is atomic and keyword-safe) | [`findings-tier0-pass11.md`](AUDITS/findings-tier0-pass11) |
| P11-HI-1 | the expected-type annotation does not propagate into a `[:]` receiver of a `.set(...)` chain under `let` — the refusal's hint names the wrong repair ("annotate the binding" on an annotated binding) | OPEN (0403f07 records it as named notes, not changed) | [`findings-collections-pass11.md`](AUDITS/findings-collections-pass11) |

## The outcomes ledger

<!-- the remediation chain and banked rules; the proof the corpus changed the language. -->

| finding → action | what changed | where it lives |
|---|---|---|
| pass-11 remediation batch F-A..F-L (`39b808c` → `0403f07`, 2026-12-06) | nine commits: `39b808c` F-A-1 (bind's credential becomes a device secret — the pass-11 HIGH closes), `0fe0508` F-C (the freshness check refusal), `30b9758` F-D (the session fixes — stale → 403), `b858145` F-E (the serve zero-record branch), `85b000a` F-F/F-L (the runtime net method table + the polish), `a2a9b1b` F-B/F-I (the net checker hardening), `7a782d6` F-H/F-J (the net boundary fixes), `97e7cc7` F-K (`belay new` atomic and keyword-safe), `0403f07` F-L (the `BEL_SET` rc case; the remaining F-L items named notes, not changed). F-G (NET-6, the opaque `Response` record) never landed — P11-NET-6 stays open | [`pass11-a-consolidated.md`](AUDITS/pass11-a-consolidated) — the fix-batch section; docs/HISTORY.md |
| M40 doors-close (`ddf5c14`, 2026-11-29) | the DbScope/spawn escape + the build-gate bypass close — check/run/test/build agree on the gate; the dissent's own fixture pinned by `TestBuildRejectsWhatTheGateRejects` + `TestWave3FourDoorsAgree`; re-verified empirically 2026-12-18 (check exit 2, build exit 2, no binary) | [`dissent/dissent-2026-11-28-gate-and-trust-boundary.md`](AUDITS/dissent/dissent-2026-11-28-gate-and-trust-boundary) — finding 1; the Door-divergences row above |
| the law-conformance arc (`548210c` / `4adba5b` / `36afcd4`, landed in the fixpoint `8cc05ca`, 2026-12-18) | direct-call results recover their sort from the callee; a direct callee's PROVEN `ensures` is assumed at the call result (over-claims stay UNKNOWN, stripped guarantees regress to UNKNOWN); central laws demand per-binding conformance (two-query entailment — VIOLATED only on genuine contradiction, UNKNOWN advisory otherwise); proofs compose through the bounded fixpoint over the declaration graph — forward references compose, cycles stay honestly UNKNOWN | [`pass9-a-consolidated.md`](AUDITS/pass9-a-consolidated) — the law-conformance arc; docs/HISTORY.md |
| the SECRETS arc (`81efc29` / `f9441ad` / `8c5bd4f`, 2026-12-18) | SE-1 the kernel capability (world-declared secrets, the `Secret<T>` anti-oracle, door resolution with `E_SECRET_LEAK`/`E_SECRET_MISSING`/`E_SECRET_UNDECLARED`); SE-2a the hardened store (XChaCha20-Poly1305-sealed at rest, Argon2id passphrase KDF, the human-only CLI); SE-2b the unlock at serve/run. The five `secret_*_leak` fixtures (`render`, `print`, `error_embed`, `return`, `route_json` — each trips `E_SECRET_LEAK` at its own door arm) are the SE-1 strengthening additions in `testdata/redteam/` | [`secrets-design.md`](AUDITS/secrets-design); `testdata/redteam/secret_*_leak.belay` |
| pass-13 remediation chain (`a1b0817` → `c085c9f` / `18b0474` / `9cb1129` / `8254aa5` + the playbook recipe amendment, 2026-12-19) | `c085c9f` the vacuity fix — UNSAT assumption sets honest-downgrade PROVEN to UNKNOWN across `lawVC`, `conformance`, and the fn-ensures pass (the M26 laundering class closed at the law VC, the vacuous-conformance seam, and the fn-ensures pass in one evaluate-seam check); `18b0474` the AEAD AAD binding + the era discrimination — the entry name rides as AAD (the entry-splicing High closes) and pre-AAD v1 stores open with an honest era-mismatch error, not `ErrCorrupt`; `9cb1129` the paren-receiver desugar — a `.field` postfix on a symbol/atom receiver folds into the dotted name so both spellings parse to the same node (the parser-lane F2 evasion High closes; parity pinned), plus the secrets composite-leak `secretCarrier` walk (fix priority 1) and the three composite-leak pins; `a1b0817` the build door's honest secrets refusal + the README law-row updated to the fixpoint wording (the design-lane F1 doc contradiction); `8254aa5` the verdict-diff gate — the pinned corpus runs on every push, every PR, and a nightly cron (`.github/workflows/verdict-diff.yml`), the JSON verdict artifact is scanned with jq, and any verdict change fails the run loudly, with README:154 and site:122 reworded to name the mechanism that runs (this closes the dissent's high and the philosophy lane's F1, and with it the design lane's F3); `939a299` the formatter's missing body-decl case fixed (the parser-lane F1 silent-drop data-loss bug); and the email-scrub recipe amendment (`--email-callback`/mailmap so the personal email leaves the author/committer identity of all 334 commits) landed in the playbook. Also closed at the pass-13 close-out: the design lane's F2 — the shipped `.belay-policy` header's overclaim about `.belay-policy.dev` reworded to the truth (the shipped policy is the canonical grant set; the corpus's governed-flag fixtures pin the refusal path). Remaining open from the lanes: the guard asymmetry (H2, advisory false-negative leak), the accounting/table invisibility for conformance UNKNOWN rows, the `Map<Unknown, _>` key-shadowing checking gap (interp Medium), and the C-backend triad (net outside confinement, the coarse `"."` scratch grant, the `monoTypeIdent` collision) | [`findings-security-pass13-lawfixpoint.md`](AUDITS/findings-security-pass13-lawfixpoint) · [`findings-security-pass13-secrets.md`](AUDITS/findings-security-pass13-secrets) · [`findings-security-pass13-parser.md`](AUDITS/findings-security-pass13-parser) · [`findings-design-pass13.md`](AUDITS/findings-design-pass13) · [`findings-philosophy-pass13.md`](AUDITS/findings-philosophy-pass13) · [`dissent/dissent-2026-12-18-pass13.md`](AUDITS/dissent/dissent-2026-12-18-pass13) |

## Pass 13 — the five-lane consolidation (2026-12-18/19)

Pass 13 ran as five lanes plus three security sub-lanes against HEAD `da69553`; this section is the digest row set for the generation. The five lanes' scopes:

1. **The secrets kernel** — the SECRETS trust surface landed after pass 12: the `Secret<T>` anti-oracle, door resolution, the hardened store, the unlock path ([`findings-security-pass13-secrets.md`](AUDITS/findings-security-pass13-secrets)).
2. **The law mechanism** — the two-query entailment / fixpoint seam: `conformanceVC`/`conformanceClaims`, the L3 bounded fixpoint, `guardsEntailed` ([`findings-security-pass13-lawfixpoint.md`](AUDITS/findings-security-pass13-lawfixpoint)).
3. **The design/spec** — what the DOCS claim vs what the TREE does, front-door README through GRAMMAR ([`findings-design-pass13.md`](AUDITS/findings-design-pass13); recorded PARTIAL at consolidation, closed 2026-12-19 — see the ledger row).
4. **The philosophy drift** — doctrine vs the week's rapid build, 29 commits `43b1d26` → `da69553` ([`findings-philosophy-pass13.md`](AUDITS/findings-philosophy-pass13)).
5. **The dissent** — the law-conformance, SECRETS, policy-swap, and falsifiable-thesis surface ([`dissent/dissent-2026-12-18-pass13.md`](AUDITS/dissent/dissent-2026-12-18-pass13)).

Three further security sub-lanes completed the generation: the parser/formatter robustness lane ([`findings-security-pass13-parser.md`](AUDITS/findings-security-pass13-parser)), the interpreter/gym-core lane ([`findings-security-pass13-interp.md`](AUDITS/findings-security-pass13-interp)), and the C-backend/trust-perimeter lane ([`findings-security-pass13-cbackend.md`](AUDITS/findings-security-pass13-cbackend)).

**The headline findings:**

- **The exit-0 laundering High** — contradictory `requires` on a law claim make the law VC's assumption set UNSAT, so the law claim is PROVEN for an arbitrary claim and `belay check` exits 0 with "0 vacuous": the M26 class (a vacuous law is not a proof) unfixed at the law VC itself (law-fixpoint lane, h1c/h1i). **Fix landed `c085c9f`** — UNSAT assumption sets honest-downgrade PROVEN → UNKNOWN across `lawVC`, `conformance`, and the fn-ensures pass.
- **The composite leak path Medium** — `IsSecret()` is top-level-only; a `Secret<T>` nested in a `List`, record field, or enum payload reaches render/log/JSON with the checker green; the runtime belt held (secrets lane, Probe 1). **Fix landed `9cb1129`** — the `secretCarrier` walk + the three composite-leak pins.
- **The entry-splicing High (executed)** — write access alone cross-maps store entries without the passphrase; missing AEAD AAD (secrets lane, Probe 3). **Fix landed `18b0474`** — the AEAD AAD binding (entry name as AAD) + the era discrimination (pre-AAD v1 stores open with an honest era-mismatch error, not `ErrCorrupt`).
- **The paren-receiver evasion High (executed)** — `(fs).write(...)` passes check while the canonical `fs.write(...)` is refused: capability-method enforcement evaded by redundant parenthesization (parser lane, F2). **Fix landed `9cb1129`** — the desugar folds both spellings to one node; `capability_paren_parity_test.go` pins the parity.
- **The guard asymmetry confirmed** — a PROVEN compound guarantee's guards are entailed by the fn's requires at its own VC but not re-entailed in the conformance context: a false-negative honesty leak, advisory not soundness (law-fixpoint lane, H2). OPEN at consolidation.
- **The email-scrub recipe correction** — the recorded flip recipe scrubs blob contents and commit messages but not author/committer identity; all 334 commits carry the personal email (philosophy lane, F2 — the one finding touching the irreversible choice). **Recipe amendment landed in the playbook** (the `--email-callback`/mailmap step + post-filter sweep over `%an/%ae/%cn/%ce`).

Also from the lanes, dispositions at consolidation: the parser-lane F1 formatter silent-drop fixed `939a299` and F3/F4 (the stack-overflow DoS, the shallow-parse discrepancy) recorded; the design-lane F1 README law-row contradiction fixed `a1b0817` (the README now carries the fixpoint wording); the build door × secrets suspected-critical-shape from the dissent answered by `a1b0817`'s honest secrets refusal; the interp-lane `Map<Unknown, _>` key-shadowing Medium and the C-backend triad OPEN (see the outcomes-ledger row).


## Falsified & corrected

<!-- one seeded row; verify-Dec-18 marks the honesty-thread cross-check to verify on Dec 18. -->

| finding | claim | corrected outcome | source file |
|---|---|---|---|
| pass-11 recon CRITICAL — "build ships the PWNED binary" via unaudited `go.net` | earlier pass-11 recon recorded build exit 0 and a compiled binary printing `PWNED-BY-UNAUDITED-FOREIGN` | REFUTED by reproduction at HEAD `efd7684`: the build door hardcodes the demo world (`E_WORLD`), and run's gym net family registers no methods (`E_WORLD`); only the CHECK leg (tier-only audit keying) is verified. Recorded per the README honesty thread; verify-Dec-18 done 2026-12-18 at HEAD `76ef5a8`: the build gate also refuses the dissent's own fixture (`check` exit 2, `build` exit 2, no binary emitted) — see the dissent-2026-11-28-f1 row in Door divergences | [`findings-dissenter-pass11.md`](AUDITS/findings-dissenter-pass11) |

## The decisions register

Status and "what" are transcribed from each design note's own Status header. `DRAFT` means the note itself says so — these are not yet public claims.

| note name | status (RATIFIED/DRAFT/PENDING) | one-line what (from its own summary line) |
|---|---|---|
| [`net-capability-design.md`](AUDITS/net-capability-design) | DRAFT (not yet public claims) | the net capability is LANGUAGE surface (kernel, like `db`) — the pack is small; architecture ruled in session, note pending ratification |
| [`auth-pack-v1-design.md`](AUDITS/auth-pack-v1-design) | RATIFIED | all four forks ruled (A-S1 runtime store, A-S2 90% core + freshness window, A-S3 Principal-complete handlers, A-S4 kernel/pack split); AP-1 in flight |
| [`scaffolder-design.md`](AUDITS/scaffolder-design) | DRAFT (not yet public claims) | five forks ratified in session (F-S1 built-in verb, F-S2 compiling auth slice + catch-up obligation, F-S3 manifest rides scaffold, F-S4/S5 pinned fixtures + one default skeleton); note pending ratification |
| [`typed-foreigns-design.md`](AUDITS/typed-foreigns-design) | RATIFIED | all four forks ruled (F1 three-tier verification, F2 structured taint, F3 Row-honest first, F4 reference foreigns + governance gate); TF-1..TF-3 in flight, TF-4 depends on NT-1 |
| [`numeric-tier-design.md`](AUDITS/numeric-tier-design) | DRAFT (not yet public claims) | structural forks ratified (D-N1 type-level scale, D-N2 quantities recon, D-N3 hardware-IEEE Float named future) and the CHOSEN PAIR `Decimal<scale>` + Decimal-endpoint intervals ratified 2026-12-04; the Status line also reads 'note RATIFIED 2026-12-04' — preserved verbatim |
| [`composite-keys-design.md`](AUDITS/composite-keys-design) | DRAFT (not yet public claims) | the demand is ratified (student × course × day); the OPTION fork is presented for ruling |
| [`time-followon-design.md`](AUDITS/time-followon-design) | DRAFT (not yet public claims) | NOT APPROVED — design note only, 2026-12-01; duration literals, one formatting verb, nothing else |
| [`pack-ecosystem-redesign.md`](AUDITS/pack-ecosystem-redesign) | DRAFT (not yet public claims) | REDESIGN, PENDING RATIFICATION — one pack kind, content-addressed, under the construct; replaces `pack-ecosystem-design.md` |
| [`mf-arc-design.md`](AUDITS/mf-arc-design) | DRAFT (not yet public claims) | NOT APPROVED — one construct, three consumers; §4 and §6 to be ratified before any batch starts |
| [`iteration-arc-design.md`](AUDITS/iteration-arc-design) | DRAFT (not yet public claims) | NOT APPROVED — loops and aggregation as provable verbs; §5 to be ratified before any batch starts |
| [`trace-pin-design.md`](AUDITS/trace-pin-design) | RATIFIED | all decisions ratified in session 2026-12-04 (D1 unpinned runloop check-refused, D2 `ensures <law>` rides in the arc, D3 distinct `belay pin --update`); TP-1..TP-3 complete, arc complete 2026-12-04 |
| [`transport-arc-design.md`](AUDITS/transport-arc-design) | DRAFT (not yet public claims) | NOT APPROVED — JSON request binding and a typed response surface; §3 and §6 to be ratified |
| [`trust-arc-design.md`](AUDITS/trust-arc-design) | DRAFT (not yet public claims) | NOT APPROVED — attesting grants and scopes; trusted-consumer boundary vs attestation fork still open |
| [`c1-identity-design.md`](AUDITS/c1-identity-design) | DRAFT (not yet public claims) | NOT APPROVED — compiling the sealed mint without a constructor; no C identity emission, `bel_rt` principal table, or foreign-spawn port until §13 is ratified |
| [`c2-memory-design.md`](AUDITS/c2-memory-design) | DRAFT (not yet public claims) | NOT APPROVED — Perceus-style RC in the codegen over a tracing GC; no decrement emission, two-pool change, or RC in `belay_rt` until §15 is ratified |
| [`c3-serve-design.md`](AUDITS/c3-serve-design) | DRAFT (not yet public claims) | DRAFT — for decisions; how `serve` becomes a pure-C binary; read-only recon, no code written by this note |
| [`ergonomics-arc-design.md`](AUDITS/ergonomics-arc-design) | RATIFIED | RATIFIED in session — three items, sequenced behind the trace-pin arc (TP-1..TP-3); kit and compiler only, no new authority surface |
| [`memory-arc-design.md`](AUDITS/memory-arc-design) | DRAFT (not yet public claims) | NOT APPROVED — confined regions and an opt-in arena; §3 and §6 to be ratified before any batch starts |
| [`report-tier-design.md`](AUDITS/report-tier-design) | RATIFIED | RATIFIED 2026-12-04 — the v1 projector stays deployment-side (D-R1); the freshness marker is deployment-owned with a parity test asserting marker == pin-record digest (D-R2) |
| [`identity-arc-design.md`](AUDITS/identity-arc-design) | PENDING (M36a/M36b LANDED; M36c design + plan) | M36a and M36b landed 2026-11-27; M36c remains design + plan |

---

This page is committed in-repo at `.redteam/AUDITS.md` and mirrored to the wiki as `AUDITS/AUDITS` by `.github/workflows/wiki.yml` (Pattern B: the wiki is a projection, the repository is the source). Edit here, never the wiki shadow; `AUDITS-INDEX.md` is generated at sync from the first `#` heading of every `.redteam/**/*.md`.
