# Pass 10 — consolidated register (surfaces landed since pass 9's remediation)

Repo `Personal/belay` @ `d44c47d` (main). Scope: the deltas since pass 9's remediation (3974e3d → d44c47d): Tier 0 (VB-1 the record version header, VB-2 the deprecated claim kind, VB-3 SECURITY.md/positioning, 2ca988b the license), the taint seam (TF-1..TF-5, TF-4b), the numeric pair (NT-1, NT-2a/2b), the collection family + Map semantic (R3a/b/c, 372cb9c, RK-1, 270785d), R1/R2 (enum payloads, rows_since), the showcase + migrations + skills (b396c05, 711c715, d44c47d), and EG-2's carried-over deep pass (fde3e85). Discipline: design-as-ratified behavior is not a finding; every CONFIRMED has an exact repro or exact file:line evidence. Named futures (sort_by, intersect, merge_with, insertion_order, recursion, Option 3) are noted, not audited.

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P10-PD-1 | Low/Med | **CONFIRMED (empirical, x2)** | Every advisory proof row (DEPRECATED, AUDIT-VERIFIED) appends a NIL diagnostic to the proof door's stderr list: `ClaimResult.Err()` returns nil for advisory verdicts (`check/proof.go:30-48`, `default: return nil`), `cmd/belay/main.go:782-786` appends it anyway, `writeDiagnostics` (main.go:950) JSON-renders the nil → stderr prints literally `[null]` on EVERY program carrying an advisory row. Exit codes are honest (advisories never counted, exit 0). Repro verbatim in §Empirical. |
| 2 | P10-CO-1 | Low | **CONFIRMED (empirical, x2)** | `errors.NameCollision` (errors/errors.go:2088-2093) renders the "first declared as %s" hint with the SECOND (reporting) declaration's kind and the FIRST declaration's position: a route-vs-runloop collision printed "first declared as route `probe` at 31:1" when the first declaration is the RUNLOOP; a foreign-vs-runloop collision printed "first declared as runloop `probe` at 3:1" when the first declaration was the FOREIGN. The message kind is correct; the hint kind is always wrong for cross-kind collisions — an agent following the hint re-audits the wrong surface. Fix: pass prev.kind. |
| 3 | P10-ASAN | Low | **CONFIRMED (empirical gate + code analysis)** | The ASan gate is GREEN (`BELAY_ASAN=1 go test ./backend/ -run TestASan` → ok 304.298s, ten surfaces incl. the P9 minmax fix) but the NEW pass-10 C paths have NO sanitizer presence: BEL_DECIMAL arithmetic, BEL_INTERVAL outward ops (`bel_interval`/`bel_wide_div`, runtime.c:2650+), BEL_SET, `bel_key_cmp` (runtime.c:3752-3790), `bel_list_sort` (3829+), `bel_map_merge` (4201) — differential-test coverage only. This is the P9-ASAN class RECURRING: each arc's new C paths shipped without extending the gate. |
| — | P10-TF-1 | — | **CONFIRMED-POSITIVE** | The contract-in-the-audit-hash is real and loud: `CanonicalForeignText` appends contract lines to the hashed canonical text (`check/audit.go`, 8966a7d), so a post-audit `ensures` edit invalidates the grant; empirically the mismatch is fail-closed with the hash pair named: `E_FOREIGN-1 "audit grant for `probe` does not match the foreign declaration"` (declaration: 3ff1d92e… / pinned hash: 0000…) + "re-audit the declaration and update `trusted probe hash <sha256>`" — exit 2. |

## Landed-clean verdicts (no finding)

- **P10-KM-1 the claims-kind mislabel: REFUTED — unreachable on all paths.** Runloop names are in the shared top-level namespace (IT5-1b) and E_COLLISION refuses fn/foreign/route collisions before `checkContractClaims`'s runloop-first kind case can mislabel. The route `as name` override joins the SAME check (`collectDecls` registers routes under `EffectiveRouteName`, check/proof.go:626-633; one `seen` map, check/project.go:445-448) — the aliased route colliding with the runloop fired E_COLLISION verbatim (§Empirical).
- **VB-1 the record version header (626addd): REFUTED — 5/5 header adversarials refused fail-closed** (v2, headerless, mid-file header, v0, `{"v":1.0}`), each naming line 1, the rule, and the regeneration verb. Encode emits `{"v":1}` as line 1 (observed in `belay pin --update` output).
- **TF-4b the exact Decimal capture (3116c6c): REFUTED as a finding — every edge fails closed** with the field path named; negatives and zero-pad exact; overflow (fraction-digits and 64-bit) is refusal, never truncation or wrap on the capture path.
- **R1 enum payloads bind from the wire (3f6cc84): landed-clean.** Unknown variant, wrong case, bad case-name, non-string wire value, missing field, payload-less — every class refused with the declared variants enumerated or the concrete wire type named.
- **(g) the Map semantic (372cb9c): canonicality held under the adversarial.** Three construction paths of the same content (literal a-b-c; `set()` built c-b-a; `merge` of overlapping maps) render BYTE-IDENTICAL `["a": 1, "b": 2, "c": 3]`; merge-with-collisions right-wins at sorted positions; keys()/values()/contains/get aligned; duplicate literals last-wins.
- **(h) NT-2 Interval containment: all legs verified, no finding.** Outward on negatives (`[-0.34, -0.33]` for -1/3), mul exact at the composed scale (exact Int math — structurally incapable of narrowing), div outward (`[1.65, 3.40]`), +/- componentwise exact; symbolic `lo > hi` → runtime E_CLAIM exit 4; literal `lo > hi` → check-time E_CLAIM exit 2; zero-straddle division → run-time E_TYPE exit 4 naming the v1 enclosure rule. The unsound direction (a computed interval NARROWER than justified) never reproduced.
- **(i) NT-1 overflow: ratified-note, not a finding.** The `Decimal<18>` garbage (mul → `380301220395011.2769`, div → `-422337203685477.59`, `1/3@18` → `-0.000000000000000002`) is the DOCUMENTED ring wrap: "Overflow follows the language's existing ring semantics (two's-complement wrap through uint64_t); refusing arithmetic on overflow remains named future work" (GRAMMAR NT-1). Disclosed in-repo; recorded here because it is the one Decimal behavior an auditor must know.
- **Half-up rounding: doc-conformant, REFUTED as a finding.** Forced halfway cases at scale 2 — `-1.00/8.00` → `-0.13`, `1.00/8.00` → `0.13`, `-2.50/1.00` → `-2.50` — away-from-zero on BOTH signs, exactly as GRAMMAR states ("half_up (away from zero)"). The earlier `-1/3` → `-0.33` suspicion was a misread (nearest, not halfway); noted honestly.
- **R2 rows_since (fb9d022): landed-clean (probe k).** The scope belt is re-applied after the wire decode (pushdown preserved, interp/dbcore.go:418-443); the tier-clock deviation (gym logical spread vs foreign wall clock) is disclosed TWICE — in the parity test's own comment ("the parity claim is about the FILTER SEMANTICS on the same operations": since=0 same rows, future sees none, expired sees none) and in GRAMMAR. `TestSQLiteRowsSinceParity` ran PASS (0.67s).
- **RK-1 record keys (bb88eb9): landed-clean, three legs.** (1) The cells acceptance: structural `contains`, upsert at the sorted position (`[CellKey{row: 1, col: 2}: …, CellKey{row: 2, col: 1}: …]`). (2) The one-level refusal: a nested record key field → `E_TYPE "got Inner, want a scalar key field"` naming the field and the boundary, exit 2. (3) Cross-type keys: `KeyB(x: 1)` against `Map<KeyA, Cell>` → `E_TYPE` at the type layer, exit 2. No nested key slips any path.
- **EG-2 (fde3e85): the three-position claim SURVIVES; the fourth position is pre-existing and benign.** The language has two lexer modes: declaration-level parsing uses the default lexer (newlines are whitespace globally — fn signatures, route headers, and foreign decls have always parsed across lines pre-EG-2; EG-2's diff touched only `parseRunloopCall` + `parseEnumCases`); body statements use `NewBodyLexerAt` (bodyMode) where the continuation rule (`continuesLine()`: an operator or an open paren continues; a trailing comma does NOT) is exactly where the three positions live and where `min(1,⏎2)` is refused. The premature-break refusal names the rule and the three permitted places. More permissive in the declaration grammar, never a silent refusal gap.
- **VB-3 SECURITY.md (ee87970): claims match bytes.** The private channel is honestly `OWNER-OWNED — … must be filled in before public launch` (the placeholder is disclosed, not hidden); the trusted-by-fiat asymmetry is named with the four reportable trust-surface failures; `docs/VENDORED.md`'s line census matches the bytes exactly (monocypher.c 2,988 + monocypher.h 321 = 3,309; picohttpparser.c 715 + picohttpparser.h 96 = 811; total 4,120 — the 16db7c7 erratum is correct).
- **The skills card (711c715): `TestSkillsSnippets` PASS** — every snippet check-green, entry programs run, named errors pinned; the card cannot drift from the compiler.
- **The migrations worked example (d44c47d): reading-consistent.** Docs-only + testdata (322 insertions; no compiler/interp/backend file touched), so the "the kernel and the `go.sqlite` foreign are unchanged" claim is consistent with the diff; the migrations/ directory (001_init, 002_add_rating, 003_backfill_rating, 004_mirror_rating + README) matches the documented manifest/re-run-safety pattern. NOT empirically applied (no sqlite applier run) — noted as reading-verified only.
- **The showcase (b396c05): a working corpus fixture** — check-green, pinned, runs on `belay test --corpus`; exercises R1 enum payloads, the sorted Map built in reverse, Decimal<2>, and the runloop form (observed indirectly through the corpus green).

## Empirical section (verbatim)

All probes at HEAD d44c47d, binary `/tmp/opencode/belay` (built clean: `go build ./...` exit 0, `go vet ./...` exit 0). Scratch rigs under /tmp/opencode/p10/.

### P10-PD-1 — the `[null]` stderr artifact (CONFIRMED x2)

```
$ belay proof testdata/redteam/vb2_deprecated.belay
DEPRECATED old_total deprecated deprecated "use new_total(n); old_total is removed at the next major"
proof: 0 proven, 0 unknown, 0 violated, 0 vacuous
stderr: [null]                                   <- the artifact
exit: 0

$ belay proof testdata/redteam/tf1_foreign_contract/src/tf1_foreign_contract.belay   (run from the repo root)
AUDIT-VERIFIED go.json foreign ensures is_positive(1)
proof: 0 proven, 0 unknown, 0 violated, 0 vacuous
stderr: [null]
exit: 0
```

Mechanism chain: `ClaimResult.Err()` (`check/proof.go:30-48`) `default: return nil` for VerdictDeprecated/VerdictAuditVerified → `errs = append(errs, c.Err())` (`cmd/belay/main.go:782-786`, no nil check) → `writeDiagnostics` (`main.go:950`) JSON-encodes the nil-containing list → `[null]`. Exit unaffected: the switch counts only Violated/Unknown/Vacuous.

### P10-KM-1 — E_COLLISION on both collision paths (REFUTED)

```
foreign named `probe` + runloop `probe`:
[{"id":"E_COLLISION-1","code":"E_COLLISION","line":29,"col":1,"message":"name collision: runloop `probe`","hints":["first declared as runloop `probe` at src/km1.belay:3:1","rename one declaration, or give a route an explicit `as name` override"]}]  exit 2

route POST /probe public_write as probe + runloop `probe`:
[{"id":"E_COLLISION-1","code":"E_COLLISION","line":43,"col":1,"message":"name collision: route `probe`","hints":["first declared as route `probe` at src/km1.belay:31:1","rename one declaration, or give a route an explicit `as name` override"]}]  exit 2
```

(The hints' kind mislabels are P10-CO-1.)

### P10-CO-1 — the hint-kind misattribution

Both verbatim blocks above show it: in the first, the first declaration is the FOREIGN (3:1) and the hint says "as runloop"; in the second, the first declaration is the RUNLOOP (31:1) and the hint says "as route". `NameCollision` renders kind = the reporting (second) declaration's kind with the first declaration's position (errors/errors.go:2088-2093).

### P10-TF-1 — the contract-in-hash is loud

```
$ belay check (grant hash replaced with 0000…)
[{"id":"E_FOREIGN-1","code":"E_FOREIGN","line":3,"col":1,"message":"audit grant for `probe` does not match the foreign declaration","hints":["declaration:  3ff1d92e74c8e039494243a930e2aba16a0a2371429becf89de1777395b97421","pinned hash:  0000000000000000000000000000000000000000000000000000000000000000","a grant binds the audited declaration, not just its name","re-audit the declaration and update `trusted probe hash <sha256>` in `.belay-audit`","or use --allow-unaudited-trusted to accept it with …"]}]  exit 2
```

And outside a repository root the grant boundary itself is fail-closed: `E_FOREIGN-1 … "no repository root — no human-owned grant boundary"`.

### VB-1 — the header adversarial matrix (5/5 refused, exit 2 each)

| variant | refusal (verbatim core) |
|---|---|
| `{"v":2}` | "line 1: record version 2 is newer than this toolchain supports (1)" |
| headerless | "line 1: missing version header: the record must begin with {\"v\":1}; regenerate it with `belay pin --update`" |
| header mid-file | same headerless refusal (the first non-blank line must be the header) |
| `{"v":0}` | "line 1: record version 0 is older than this toolchain supports (1); regenerate…" |
| `{"v":1.0}` | "missing version header…" (a float spelling is not a header) |

### TF-4b — the Decimal capture edge matrix (route-body path)

| input → schema | verdict (verbatim core) | exit |
|---|---|---|
| `"1.0"` (string) → Decimal<0> | "JSON body field `amount` must be a JSON number" | 4 |
| `1.0` (number) → Decimal<0> | "does not fit `Decimal<0>`: \"1.0\" … the fractional digits must fit the declared scale; a fractional number is refused, never truncated" | 4 |
| `007.50` → Decimal<2> | refused at the CLI's own JSON layer ("malformed: invalid character '0'…") — never reaches the Decimal path | 2 |
| `-0.50` → Decimal<2> | exact: `-0.50` | 0 |
| `-1250.50` → Decimal<2> | exact: `-1250.50` | 0 |
| `99999999999999999999.99` → Decimal<2> | "does not fit `Decimal<2>`" (64-bit overflow refused) | 4 |
| `1250.504` → Decimal<2> | "does not fit `Decimal<2>`: \"1250.504\"" (fraction overflow, field path named) | 4 |
| `1250.5` → Decimal<2> | exact zero-pad: `1250.50` | 0 |
| `0.5` → Decimal<2> | `0.50` | 0 |

### R1 — the enum-payload wire matrix (payload `v: Verdict`)

| event line | refusal (verbatim core) | exit |
|---|---|---|
| `{"variant":"Nope",…}` | "event trace line 1: variant `Nope` is not a `probe` event" | 2 |
| `{"variant":"bump",…}` (wrong case) | same refusal (case-sensitive variant names) | 2 |
| `v: "Ugly"` | "runloop event payload `Ugly` is not a variant of enum `Verdict`; declared variants: Good, Bad" | 4 |
| `v: 5` | "runloop event payload for enum `Verdict` must be a variant-name string, got float64" | 4 |
| `v` missing | "…must be a variant-name string, got <nil>" | 4 |
| `n` missing (payloadless Bump) | "runloop event payload is not an Int: <nil>" | 4 |

### (g) — Map canonicality: three construction paths, one byte rendering

```
lit      = ["a": 1, "b": 2, "c": 3]                       (literal, a-b-c)
via_set  = [:].set("c", 3).set("b", 2).set("a", 1)         (built c-b-a)
via_merge = ["a": 1, "b": 99, "d": 4].merge(["b": 2, "c": 3, "a": 7])
dup      = ["a": 9, "a": 1]                               (duplicate literals)

output:
["a": 1, "b": 2, "c": 3]      <- lit        (byte-identical)
["a": 1, "b": 2, "c": 3]      <- via_set    (byte-identical)
["a": 7, "b": 2, "c": 3, "d": 4]  <- via_merge (right-wins at sorted positions)
["a": 1]                      <- dup        (last-wins)
["a", "b", "c"]               <- lit.keys() / via_set.keys()  (sorted, identical)
[1, 2, 3]                     <- via_merge.values() (sorted-key-aligned)
family verbs: [3,1,2,1].sort() -> [1, 1, 2, 3]; {1,3,3}.union({3,2}) -> Set{1, 2, 3}; [1,2].concat([3,4]) -> [1, 2, 3, 4]
```

### (h) — Interval legs

```
wide_div(1.00, 3.00)        -> [0.33, 0.34]      (contains 1/3)
wide_div(0.00 - 1.00, 3.00) -> [-0.34, -0.33]    (OUTWARD on negatives)
interval(0.33,0.34) * interval(0.10,0.20) -> [0.0330, 0.0680]  (scale 4, exact Int math)
interval(0.33,0.34) / interval(0.10,0.20) -> [1.65, 3.40]      (outward, extremes attainable)
interval(0.33,0.34) + interval(0.10,0.20) -> [0.43, 0.54]      (componentwise exact)
interval(0.33,0.34) - interval(0.10,0.20) -> [0.13, 0.24]

symbolic belt:  interval(pick(0), pick(1))  lo=1.00 hi=0.00
{"id":"E_CLAIM-1","code":"E_CLAIM","message":"interval lower bound 1.00 exceeds upper bound 0.00","hints":["an interval is `interval(lo, hi)` with lo <= hi; v1 intervals are never empty by construction",…,"swap the endpoints,…"]}  exit 4

literal refusal: interval(0.34, 0.33) -> E_CLAIM-1 (same message shape) at CHECK, exit 2
zero-straddle: interval(1.00,2.00) / interval(0.00-0.10, 0.10)
{"id":"E_TYPE-1","code":"E_TYPE","message":"interval division by a divisor containing zero is refused","hints":["a divisor interval [lo, hi] with lo <= 0 <= hi has no v1 enclosure","narrow the divisor so it does not straddle zero, or divide pointwise with Decimal",…]}  exit 4 (check green — the documented tier split)
```

### (i) — the documented ring wrap at Decimal<18>

```
let big = 999999999999999.99
big * big        -> 380301220395011.2769     (true ≈ 1e30; SILENT Int64 wrap)
big / 2.00       -> -422337203685477.59      (true 500000000000000.00; wrap)
1.000000000000000000 / 3.000000000000000000 -> -0.000000000000000002  (wrap in the scale-composition step)
```

GRAMMAR NT-1: "Overflow follows the language's existing ring semantics (two's-complement wrap through `uint64_t`); refusing arithmetic on overflow remains named future work." Ratified + disclosed → a note, not a finding.

### Half-up — the halfway parity probes (REFUTED as a finding)

```
rounding half_up
(0.00 - 1.00) / 8.00 -> -0.13     (away from zero on negatives)
1.00 / 8.00          ->  0.13
(0.00 - 2.50) / 1.00 -> -2.50
(0.00 - 2.50) / 10.00 -> -0.25    (exact)
(0.000 - 0.125).to_scale(2) -> -0.13 ; 0.125.to_scale(2) -> 0.13
```

Matches GRAMMAR: "half_up (away from zero)".

### RK-1 — record keys, three legs

```
(1) cells acceptance: [CellKey(row: 2, col: 1): Cell(present: false), CellKey(row: 1, col: 2): Cell(present: true)]
    contains(CellKey(row: 1, col: 2)) -> true ; contains(CellKey(row: 9, col: 9)) -> false
    set upsert -> [CellKey{row: 1, col: 2}: Cell{present: true}, CellKey{row: 2, col: 1}: Cell{present: true}]  len 2
(2) nested key: Map<Outer, Cell> with Outer(inner: Inner(x: 1))
    [{"id":"E_TYPE-1","code":"E_TYPE","message":"type mismatch: got Inner, want a scalar key field","hints":[…,"record key `Outer` field `inner` is `Inner`","a key record is ONE level of scalars (Int/String/Bool/Atom/Unit/Decimal)…"]}]  check exit 2
(3) cross-type: KeyB(x: 1) against Map<KeyA, Cell> -> E_TYPE-1 "got KeyB, want KeyA"  check exit 2
```

### EG-2 (l) — premature-break verbatim + the fourth position

```
$ belay check eg2_premature_break.belay        (min(1,
      2) inside a body)
[{"id":"E_PARSE-1","code":"E_PARSE","message":"a line break is not allowed here","hints":["single-line expressions: a newline ends a statement unless the line continues with an operator or an open paren","multi-line spellings are allowed inside enum payload lists, record-constructor argument lists, and `when`-arm event declarations",…]}]

statement position also refused (a broken let RHS) — same refusal, exit 2.
FOURTH position (pre-existing): fn f(
 a: Int,
 b: Int
) -> Int parses GREEN (exit 0) —
declaration-level lexing has newlines as whitespace globally (syntax/lex.go bodyMode=false);
the body lexer (NewBodyLexerAt) owns the continuation rule and the three EG-2 positions.
```

### P10-ASAN — the gate run and the coverage gap

```
$ GOTMPDIR=… BELAY_ASAN=1 go test ./backend/ -run 'TestASan' -v
TestASanMinMaxAndEnsuresSurface PASS ; TestASanIdentitySurface ; TestASanForeignSurface ;
TestASanRCSurface ; TestASanSessionSurface ; TestASanLoopHost ; TestASanServeTick ;
TestASanRouteDispatch ; TestASanSchedulerSurface ; TestASanServeSurface
ok  github.com/belay-lang/belay/backend  304.298s
```

No BEL_DECIMAL/BEL_INTERVAL/BEL_SET/bel_key_cmp/bel_list_sort/bel_map_merge harness exists; those paths are differential-test-covered only.

### R2 (k) — rows_since parity

`TestSQLiteRowsSinceParity` PASS (0.67s). The test comment: "the store's clock differs by tier (logical in the gym, wall in the foreign), so the parity claim is about the FILTER SEMANTICS on the same operations: `since=0` sees exactly the same visible rows as the ScratchDB (scope pushdown preserved), a future bound sees none, and an expired scope sees none." GRAMMAR discloses the same deviation. `RowsSince` re-applies `scopeVisible` after the wire decode.

### Security docs — claims vs bytes

```
$ wc -l backend/runtime/vendor/*
  2988 monocypher.c ; 321 monocypher.h ; 715 picohttpparser.c ; 96 picohttpparser.h ; 4120 total
docs/VENDORED.md: "4,120 lines total — Monocypher 3,309 (2,988 + 321); picohttpparser 811 (715 + 96)"   MATCH
SECURITY.md: the channel placeholder is marked OWNER-OWNED (disclosed); the trusted-by-fiat asymmetry named; governance carved out honestly.
$ go test ./cmd/belay/ -run TestSkillsSnippets -> PASS (0.02s)
```

## Per-surface verdicts

| Surface | Verdict | Driven by |
|---|---|---|
| 1 — Tier 0 (VB-1/2/3, license, SECURITY.md) | **APPROVE-WITH-NOTES** | The header discipline and the deprecated-kind flow are honest and fail-closed; the notes are P10-PD-1 (the `[null]`) and P10-CO-1 (the hint kind); SECURITY.md claims verified against bytes. |
| 2 — the taint seam (TF-1..TF-5, TF-4b) | **APPROVE** | audit-verified never ClaimProven; the contract-in-hash enforcement real and loud; the shape belt and the exact Decimal capture fail closed at every adversarial edge. |
| 3 — the numeric pair (NT-1, NT-2a/2b) | **APPROVE-WITH-NOTES** | Outward intervals on every leg (the containment law held); half-up doc-conformant on both signs; the notes are the DOCUMENTED ring wrap (ratified, named future) and P10-ASAN (the sanitizer gap). |
| 4 — the collection family + Map semantic + RK-1 | **APPROVE** | Canonicality held under the adversarial (byte-identical across construction paths); the family verbs match the documented table; record keys refuse at the one-level boundary and the type layer. |
| 5 — R1/R2 (enum payloads, rows_since) | **APPROVE** | Every wire-binding refusal class fires with the variants enumerated; the rows_since deviation is disclosed twice and the scope belt is preserved. |
| 6 — EG-2 (the deep pass) | **APPROVE** | The three-position claim holds at the statement level; the premature-break refusal names rule and places; the fn-signature fourth position is pre-existing and benign (noted). |
| 7 — the showcase + migrations + skills | **APPROVE** | A working pinned corpus fixture; migrations docs-only with the unchanged-kernel claim consistent (reading-verified, noted); the skills snippets pinned green. |

## Final verdict

**APPROVE-WITH-NO-BLOCKING-FINDINGS.** The pass-10 deltas — the version-header discipline, the deprecated/audit-verified claim kinds, the structured-taint seam with its shape belt, the numeric pair, the sorted-key Map semantic and its family, the enum-payload wire binding, rows_since, the showcase, the migrations pattern, and EG-2 — survived adversarial probing with **zero soundness findings**: no door disagreement, no laundering path, no narrowing interval, no canonicality break, no claim kind that changes exit semantics dishonestly. The design-as-ratified line ("design-as-ratified behavior is not a finding") carried exactly two judgments this pass — the Decimal ring wrap and the rows_since tier-clock deviation — and both are disclosed in-repo (GRAMMAR, the parity test's own comment), which is the honesty the audits exist to test. The three real findings are cosmetic/observability: the `[null]` stderr artifact on every advisory-bearing proof (P10-PD-1, Low/Med), the cross-kind collision hint naming the wrong surface (P10-CO-1, Low), and the recurring sanitizer-coverage gap on each arc's new C paths (P10-ASAN, Low — the one process lesson: each arc should extend the ASan gate in the same increment, not a later round). The entire fix batch is three small diffs (F1/F2/F3 below); none blocks.

## Fix batches (priority order)

- **F1 — P10-PD-1 (Low/Med):** at `cmd/belay/main.go:782-786`, skip appending when `c.Err()` returns nil (or exclude VerdictDeprecated/VerdictAuditVerified from the errs build). Kills the `[null]` on every advisory-bearing proof. Pin with a corpus assertion that a deprecated-bearing proof's stderr is empty.
- **F2 — P10-CO-1 (Low):** `errors.NameCollision` (errors/errors.go:2088-2093) must take the FIRST declaration's kind for the "first declared as %s" hint — pass `prev.kind` from both call paths. Pin both collision shapes (foreign-vs-runloop, route-as-vs-runloop).
- **F3 — P10-ASAN (Low):** extend the ASan gate with the six new C surfaces — BEL_DECIMAL arithmetic (add/mul wrap paths included), BEL_INTERVAL outward ops (`bel_interval`, `bel_wide_div`, the zero-straddle refusal), BEL_SET (insert/union), `bel_key_cmp` (Int/String/Bool/record-key orders), `bel_list_sort` (the insertion sort), `bel_map_merge` (right-wins) — mirroring `asan_minmax_test.go`'s C-harness pattern.
