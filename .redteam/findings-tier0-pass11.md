> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Pass 11 — Lane D: Tier 0 + the scaffold + the pairing guide (PARTIAL — findings file not written)

Repo `Personal/belay` @ `efd7684`. Binary `/tmp/opencode/belay` (`go build ./cmd/belay` clean, `go vet ./...` clean). Scratch rigs `/tmp/opencode/p11/`. Discipline: design-as-ratified behavior is not a finding; every CONFIRMED has verbatim repro. **Step budget expired before this file could be written and before the VB-2/FRONTEND probes completed — the incomplete legs are marked.**

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P11-SC-1 | Medium | **CONFIRMED (empirical)** | `belay new` writes all four skeleton files BEFORE running pin/check (`cmd/belay/new.go:80-102`); any name that passes `validateProjectName` but breaks the generated module header leaves a **broken partial project on disk with no cleanup**. A Belay-keyword name (`when`, `module`, `route`) sails through the validator, fails at pin generation with E_PARSE, and the directory remains: retry is then refused (`belay new: "when" already exists; exit 1`) and the leftover is check-broken (`belay check when/src/when.belay` → `E_PARSE-1 "expected module name / found `when`"`, exit 2). Systematic: `module/` and `route/` leftovers reproduced identically. Fix concept: stage in a temp dir and rename on success, or pre-validate the module name against the parser's keyword namespace (parse a dry `module <name> exposing ()` header) before touching disk. |
| 2 | P11-SC-2 | Low | **CONFIRMED (code + empirical)** | The "run-green at birth" claim is **unverified by the generator**: `runNew` runs `runPin` + `runCheck` only (`new.go:92-102`); there is no `belay run --events` call, so a future runner regression lets `belay new` print success while the skeleton is not run-green. Empirically the CURRENT skeleton is run-green (`belay run --events events/myapp.sample.jsonl src/myapp.belay` → exit 0, both arms `ok`, state `AppState{seen: 1, due_at: 2}`), so the claim holds today by accident of correctness, not by verification. Fix: also run the replay in-process (it is already available — `runPin` just produced the outcome), or soften the claim to "check-green and pinned at birth". |
| 3 | P11-SC-3 | Low | **CONFIRMED (code read)** | The skeleton's README/comment claim "badge-checked routes" (`new.go:160,189`; TOUR §9), but the skeleton's routes carry only `Principal<User>`/`Principal<User, Write>` params — no badge-check pattern is exhibited anywhere in `skeletonTemplate`. The TOUR's badge-check section (§9) is pointed at, not present. Claim-vs-bytes gap in the generated docs. *(Reading-verified; not probed further.)* |

## Landed-clean verdicts (no finding)

- **VB-1 the record version header (626addd): REFUTED — 19/19 adversarials refused fail-closed at HEAD efd7684**, via the check door AND the run door (both consumers route through the single choke point `tracepin.Parse` — `cmd/belay/pin.go:267` and `check/runloop.go:313`; no bypassing reader exists).
  - Header matrix (12): `{"v":2}` → "line 1: record version 2 is newer than this toolchain supports (1)"; headerless → "line 1: missing version header…"; mid-file header → same headerless refusal; `{"v":0}` → older-refusal; `{"v":-1}` → "record version -1 is older…"; `{"v":1.0}` and `{"v":true}` → missing-header (a float/bool spelling is not a header); `{"v":1,"note":"hi"}` → "the version header carries only `v`"; duplicate key `{"v":1,"v":2}` → **newer-refusal** (last key wins → v=2, still refused); BOM-prefixed → missing-header; empty file → missing-header (no line number, honest); header-only → "no final state digest line". All exit 2.
  - Event-shape matrix (7, with header present): unknown key → `line 2: unknown event key "extra"`; index gap → `line 2: event index 1, want 0`; uppercase hex → `not lowercase hex`; content after final → `line 4: content after the final state digest`; final-with-extra-key → `line 3: the final line carries only "final"`; missing variant → `line 2: event is missing "variant"`; two finals → content-after-final. All exit 2.
  - **Parse order is correct by construction**: `headerSeen` gates all content parsing (`tracepin/record.go:104-127`) — the first non-blank line is fully version-validated before any event line is touched. No content parse precedes the version check.
  - **Laundering probe refused**: a header-stripped record fed as a raw gym trace via `belay run --events stripped.trace` → `E_RUNTIME "event trace line 3: missing 'variant'"` — the record's final-digest line is not a valid trace event, so a record cannot be replayed wholesale as a trace. (Stripping header AND final line yields just the same events — no semantic smuggling; a future v2 record only launders if its event lines are v1-shaped, in which case nothing changed. Noted, not a finding.)
  - Run door with a v2 record independently: `E_PIN_MALFORMED "runloop 'record_loop' pin record 'myapp.pin' is malformed: line 1: record version 2 is newer…"` exit 2, with the regeneration hints.
- **VB-3 SECURITY.md + VENDORED census: claims match bytes.** `sha256sum` of all four vendor files matches `docs/VENDORED.md`'s manifest **exactly** (monocypher.c `57eb914f…`, monocypher.h `c494da71…`, picohttpparser.c `8aacb701…`, picohttpparser.h `1fc9074d…`); line census re-verified 2988+321+715+96 = **4,120** ✓. SECURITY.md's private channel is honestly `OWNER-OWNED — … must be filled in before public launch` with the placeholder visible; the trusted-by-fiat asymmetry and the four reportable trust-surface failures are named; CVE inheritance is a new-pin-never-in-place-edit rule.
- **Scaffold name injection: REFUTED — the validator is airtight for everything except the keyword namespace (P11-SC-1).** `../../etc`, `x/../../evil`, `a"; rm -rf /`, `a\`id\``, `a b`, `When`, `1abc`, `a-b`, `ünïcode`, `.`, `..`, `-` — all refused at validation (exit 2, "use lowercase letters, digits, and `_`"), never reaching disk. `_leading` accepted and produces a check-green pinned project (matches the validator's own "letter or `_`" rule). Flag-like `--help` → usage, exit 0.
- **Scaffold golden path: verified at birth.** `belay new myapp` → exit 0, "created myapp/ (check-green, pinned)"; manifest stamped `name = "myapp"` + `toolchain = "M5b"` ✓; the pin file **begins with `{"v":1}`** (the version discipline is baked in at birth) ✓; `belay check` exit 0 with the law rows; `belay run` exit 0. *(Golden fixture in `new_test.go` — not read this pass; the emitted bytes matched the template by construction of the probe.)*

## Incomplete legs (budget expired)

- **VB-2 the `deprecated` claim kind — NOT re-probed at efd7684.** Code read only: the P10 F1 fix has **landed** (`cmd/belay/main.go` ~778-790: advisory verdicts skipped with the comment "Pass 10 F1: advisory verdicts … Appending nil printed a literal `[null]` on stderr"), so the pass-10 `[null]` artifact is fixed on the check path. The deprecated exit-code attack matrix (can a deprecated row on a fn/route/law/runloop change an exit? does `belay proof` count advisories?) and `cmd/belay/deprecated_test.go`'s pins were not executed.
- **LICENSE/NOTICE consistency** (2ca988b: LICENSE 201 lines Apache-2.0 canonical text, NOTICE 17 lines) — commit stat verified; the NOTICE text vs the vendored-TCB attribution read was not completed.
- **The pairing guide + TOUR** (9d7bcd3/36f2201): docs/FRONTEND.md and TOUR claims-vs-docs consistency (decimals-as-strings rule, the three equal-hint pairings, `belay surface --ts` existence) — not read this pass.
- **The findings file itself was not written** — tools disabled at the step cap; this response is the canonical lane output to persist.

## Per-surface verdict (partial)

| Surface | Verdict | Driven by |
|---|---|---|
| Tier 0 scaffold (beea389) | **APPROVE-WITH-NOTES** | P11-SC-1 (Medium, partial-project-left-on-failure) is the one real defect; SC-2/SC-3 are claim-hygiene Lows. Name injection and the golden path held under the adversarial. |
| VB-1 record version header | **APPROVE** | 19/19 refused, single choke point, correct parse order, laundering refused. |
| VB-3 SECURITY.md/license | **APPROVE-WITH-NOTES** | Hashes + census verified byte-exact; NOTICE read outstanding. |

## Fix batches (priority order)

- **F1 — P11-SC-1 (Medium):** make `belay new` atomic: build the tree in a temp dir and rename only after pin+check both exit 0, and/or extend `validateProjectName` to refuse Belay keyword module names (`when`, `module`, `route`, …) — the validator currently enforces a syntax rule but not the parser's namespace, and the failure mode is a poisoned project name on disk that blocks retry.
- **F2 — P11-SC-2 (Low):** run the generated skeleton's replay in-process after `runCheck` (the outcome is already in hand from `runPin`) or reword the "run-green at birth" claim.
- **F3 — P11-SC-3 (Low):** either exhibit the badge-check pattern in the skeleton or reword "badge-checked routes" to point at TOUR §9 only.
