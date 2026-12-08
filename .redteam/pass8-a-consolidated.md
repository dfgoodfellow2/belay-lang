# Pass 8 — consolidated register (wave 1: five slots)

Repo `Personal/belay` @ `612e662` (post-AUTH-1). Slots: S1 pack trust, S2 admission/citation, S3 construct core, S4 auth-pack enforcement, S5 time surface. Slot registers: pass8-s1-pack-trust.md, pass8-s2-admission.md, pass8-s3-construct.md, pass8-s4-auth-pack.md, pass8-s5-time-lexer.md. Discipline: design-as-ratified behavior is not a finding; every CONFIRMED has an exact repro.

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P8-S2-1 | **High** | CONFIRMED | Pack items citable through ordinary `use <module>` — the alias door is not the only door (transitive packs consumable without binding) |
| 2 | P8-S2-5 | Medium | CONFIRMED | Pack laws under-scope-checked: member-call claims (`r.ghost()`) and undeclared quantifier types (`NoSuchType`, and `StudentData` in the real pack) are accepted |
| 3 | P8-S1-1 | Medium | CONFIRMED | `packs lock` pins the WRONG name and deletes the human's correct pin when the store dir's manifest name ≠ the `use pack` name |
| 4 | P8-S3-1 | Medium | CONFIRMED | The construct does not sort its source set — same Digest, different diagnostics and different emitted C under permutation (falsifies the MF determinism pin) |
| 5 | P8-S2-2 | Medium | CONFIRMED (B5) | `as`-renamed duplicate route path evades E_COLLISION; serving winner consumer-first (source-reasoned, execution pending) — consumer-first, silent unreachable pack route (B5-settled) |
| 6 | P8-S4-5 | Medium | SUSPECTED | The flagship law's `proven` verdict pairs with a reflexive claim (`r == r`) — a consumer can reasonably over-read what was proved; the quantifier type is undeclared |
| 7 | P8-S3-2 | Low/Med | **DECIDED — option (b)** (doc ruling; no code) | Construct item collisions are checker-only: the construct documents first-declaration-wins in the resolved table; the checker owns E_COLLISION (one report, not two) |
| 8 | P8-S1-2 | Low | CONFIRMED | `LoadDir` silently admits zero files for a symlinked root (fail-silent instead of fail-loud) |
| 9 | P8-S2-3 | Low | CONFIRMED | Module-name collision diagnostic lacks `pack@version` (D-P-6) |
| 10 | P8-S2-4 | Low | CONFIRMED — general M19 (B5) | Unexposed pack type citable in applied type annotations; control pending (likely a general M19 gap) |
| 11 | P8-S2-6 | Low | CONFIRMED | Alias may equal another admitted pack's module name (distinct tables; decide + pin the model) |
| 12 | P8-S4-2 | Low/Doc | CONFIRMED | The law is about binding, not scoping — `requires` verbs are opaque citations; per-record scoping undischarged |
| 13 | P8-S1-3 | Info/Low | CONFIRMED | Duplicate display names after the `<pack>/<rel>` join undetected (fails closed; misleading diagnostic) |
| 14 | P8-S5-1 | Low | CONFIRMED | `3and`/`3or`/`3implies` token-stream change (keyword adjacency; typing-invalid before; message wording implies a calendar unit) |
| 15 | P8-S5-2 | Low | CONFIRMED | `1y` hint says "millisecond count", not the ratified `1d * 365` composition |
| 16 | P8-S5-4 | Info/Low | CONFIRMED | Diagnostics echo canonical millis ("found integer 259200000") instead of the source spelling `3d` |
| 17 | P8-S5-3 | Low | CONFIRMED (unreachable) | `adjacent()` compares canonical Text length, not span — latent, no current caller |
| 18 | P8-S4-1 | Info/Doc | CONFIRMED | The unbound-route refusal is the built-in blanket; the pack adds the type seam + vocabulary + re-provable core (doc honesty) |
| 19 | P8-S4-3 | Low/Info | CONFIRMED | Embedded-Principal wrapper refused E_NO_IDENTITY — fails closed, conservative false positive |
| 20 | P8-S1-4 | Info | CONFIRMED (TOCTOU) | Double-walk trust scan + project-root staging (local-attacker model; harden later) |
| 21 | P8-S1-5 | Info | CONFIRMED (design-as-ratified) | version/contents/requires outside content_hash until signature verification lands |
| 22 | P8-S4-6 | Info | CONFIRMED | Public routes are the built-in anonymous escape; the pack's guarantee is compositional (call-seam), not a sandbox |
| 23 | P8-B5-1 | Info/Low | CONFIRMED | VerbParams last-writer-wins: pack params overwrite consumer's on collision (named-arg table reads the pack list) — see pass8-b5-confirmations.md |

## Proposed fix batches (for user ratification)
- **B1 — checker fidelity (the High + the law hole):** P8-S2-1 (close the module door to pack modules), P8-S2-5 (law scope: quantifier types resolved, member-call claims refused or resolved), P8-S2-3 (PackCollision provenance for module names). Checker/construct only.
- **B2 — trust correctness:** P8-S1-1 (thread the expected name through resolve/ResolveForLock; lock never removes a requested-but-unresolved pin; refuse manifest-name ≠ requested), P8-S1-2 (refuse symlinked roots), P8-S1-3 (display-name dup refusal).
- **B3 — determinism:** P8-S3-1 (sort the construct by canonical display name; permutation tests over diagnostics + C), P8-S3-2 DECIDED option (b): documented checker ownership — the construct's `indexDeclarations` comment rules first-declaration-wins and the checker owns E_COLLISION (one report); no code change.
- **B4 — honesty/docs + error text:** P8-S4-5 (claim text says "identity-preservation core"; quantifier types must resolve — overlaps B1), P8-S4-1/2 (README/design-note boundary language), P8-S5-1/2/4 (message wording + span recovery), P8-S2-6 decision, P8-S2-4 control test.
- **B5 — confirmations (cheap, before/with B1/B2):** execute the pending probes — route-shadow serving winner (P8-S2-2), type-annotation control (P8-S2-4), law-capture, `Principal` forge, foreign hash-mismatch.
- **Deferred/not-this-pass:** P8-S1-4 (TOCTOU hardening — local-attacker model, note for the deployment tier), P8-S1-5 (signature verifier priority when PK-5+ resumes), P8-S4-3 (embedded-Principal tracking — named future), P8-S5-3 (span comparison hygiene, ride along with any lexer touch).

## Slot hygiene summary
- S5 was the cleanest slot: the ratified time semantics held everywhere (byte-identical differential, correct overflow hints at every unit, honest refusals); findings are error-text only.
- S1's hash core held (recomputation, canonicalization, pin grammar, cycle termination, install guards); the Medium is lock's name bookkeeping, not the hash.
- S4's honest headline: the pack's value is the compositional seam; the built-in route rule was already the floor — the doc/diagnostic honesty items make sure nobody over-reads it.
- Wave 2 candidates (not yet probed): spawn determinism under permutation (S3 remainder), runtime/checker grant gap for foreigns, `belay proof` verdict rendering, cmd doors' flag/usage surfaces, the auth-core/foreign-demo surfaces.
