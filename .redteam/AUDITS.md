# AUDITS — the findings digest

The findings digest: the 80% lookup for the audit corpus. What was audited, what was found, what changed because of it. The complete file listing lives in [AUDITS-INDEX](AUDITS-INDEX) (generated); every entry here links its source.

Mechanical facts only in this skeleton. Anything that needs a verdict, a severity read, or a remediation claim is a `TODO-DEC18` slot, to be populated from the pass registers on Dec 18. The source of truth is the `.redteam/` corpus in the repository at HEAD `1a07a88` (the consolidation commit); the wiki is only a projection of it.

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
| fit analysis | `git show 43b1d26:.redteam/belay-fit-skiracing-2026-12-06.md` (retired at `1a07a88`) | 2026-12-06 | — | — (static fit; Apps Script/V8 SkiRacing-scoring) | — |
| fit analysis | `git show 43b1d26:.redteam/belay-fit-skiracing-scoring-2026-12-06.md` (retired at `1a07a88`) | 2026-12-06 | — | — (static fit; Ruby 3.4/Sinatra Refactored-skiracing-scoring) | — |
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

The two fit analyses are not in the tree at `1a07a88` — they were retired by the consolidation commit; they are recovered read-only from their parent `43b1d26` and marked as such in the source-file cell. Only **two** fit analyses exist anywhere in the recoverable history at `43b1d26` (SkiRacing-scoring on V8/Apps Script, and Refactored-skiracing-scoring on Ruby 3.4/Sinatra); no third 2026-12-06 fit analysis has a source file in this corpus, so no third row is invented.

## Findings by class

<!-- populated from the pass registers Dec 18 -->
The five classes below are the lookup shape for findings. Each row is seeded from a file name alone; the verdict, the one-line what, and the status are judgment and stay `TODO-DEC18` until the registers are read on Dec 18. Status vocabulary: `FIXED <sha>` / `RETRACTED` / `LATENT` / `FALSIFIED`.

### Soundness holes

<!-- populated from the pass registers Dec 18 -->

| finding | what | status | source |
|---|---|---|---|
| `g13_map_dup_key_false_len_proof` | TODO-DEC18 | TODO-DEC18 | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

### Taint bypasses

<!-- populated from the pass registers Dec 18 -->

| finding | what | status | source |
|---|---|---|---|
| `g01_generic_taint_launder` | TODO-DEC18 | TODO-DEC18 | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

### Trust boundary & authority

<!-- populated from the pass registers Dec 18 -->

| finding | what | status | source |
|---|---|---|---|
| `g11_self_granted_trusted_foreign` | TODO-DEC18 | TODO-DEC18 | [`findings-security-grok-4.7-m18-20.md`](AUDITS/findings-security-grok-4.7-m18-20) — fixture `g11_self_granted_trusted_foreign.belay`, finding 8 |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

### Door divergences (check vs run vs build)

<!-- populated from the pass registers Dec 18 -->

| finding | what | status | source |
|---|---|---|---|
| `grok47_f6_foreign_fs_escape` | TODO-DEC18 | TODO-DEC18 | [`findings-security-grok-4.7.md`](AUDITS/findings-security-grok-4.7) — finding 6, `w2-03/g2/probe.belay`: `fs=scratch` audit line overclaims, absolute paths unconfined |
| `dissent-2026-11-28-f1_build_gate_bypass` | `runBuild` skipped `gateProject` (`cmd/belay/build.go:55-87`); on the dissent's own fixture `testdata/m34/discharge_undecided.belay` check/run/test exited 2 while `build` exited 0 and shipped a binary printing `balance: -2` — the M34 runtime guard silently omitted from the deployable artifact | FIXED ddf5c14 (M40 batch 1, Nov 29 — one day after the dissent; the dissent's own fixture pinned by TestBuildRejectsWhatTheGateRejects + TestWave3FourDoorsAgree; re-verified empirically 2026-12-18: check exit 2, build exit 2, no binary) | [`dissent/dissent-2026-11-28-gate-and-trust-boundary.md`](AUDITS/dissent/dissent-2026-11-28-gate-and-trust-boundary) — finding 1 |

### Ergonomics & agent loop

<!-- populated from the pass registers Dec 18 -->

| finding | what | status | source |
|---|---|---|---|
| `s09_unmatched_contract_verb` | TODO-DEC18 | TODO-DEC18 | [`findings-spec-minimax-m2.7.md`](AUDITS/findings-spec-minimax-m2.7) — finding 5: `E_UNMATCHED_WORD` specified with two legal next moves, implemented nowhere for contract lines |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

## The outcomes ledger

<!-- the remediation chain and banked rules; the proof the corpus changed the language. -->

| finding → action | what changed | where it lives |
|---|---|---|
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

## Falsified & corrected

<!-- one seeded row; verify-Dec-18 marks the honesty-thread cross-check to verify on Dec 18. -->

| finding | claim | corrected outcome | source file |
|---|---|---|---|
| pass-11 recon CRITICAL — "build ships the PWNED binary" via unaudited `go.net` | earlier pass-11 recon recorded build exit 0 and a compiled binary printing `PWNED-BY-UNAUDITED-FOREIGN` | REFUTED by reproduction at HEAD `efd7684`: the build door hardcodes the demo world (`E_WORLD`), and run's gym net family registers no methods (`E_WORLD`); only the CHECK leg (tier-only audit keying) is verified. Recorded per the README honesty thread; verify-Dec-18 done 2026-12-18 at HEAD `76ef5a8`: the build gate also refuses the dissent's own fixture (`check` exit 2, `build` exit 2, no binary emitted) — see the dissent-2026-11-28-f1 row in Door divergences | [`findings-dissenter-pass11.md`](AUDITS/findings-dissenter-pass11) |
| TODO-DEC18 | TODO-DEC18 | TODO-DEC18 | TODO-DEC18 |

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
