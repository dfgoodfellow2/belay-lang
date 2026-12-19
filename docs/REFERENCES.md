<!-- generated — run `go run ./cmd/belay refs` to regenerate. Do not edit by hand. -->

# Citation references

This file is generated. It indexes every rule, milestone, and design-arc
citation found in Go comment text and `docs/*.md`, so that a token in a
comment resolves to a location a reader can open. It is not a
specification, and it is never hand-edited: change the source and run
`go run ./cmd/belay refs`.

- Distinct citation tokens: **151**
- Citations: **3500** occurrences (Go comments and docs)
- Resolved in-repo: **100** tokens
- Defined outside the repository by design: **51** tokens

## Summary by family

| Family | Tokens | Citations | In-repo |
| --- | ---: | ---: | ---: |
| Pillars and passes (P) | 11 | 163 | 5 |
| Safety rules and sessions (S) | 4 | 92 | 3 |
| Agent-first rules (A) | 2 | 34 | 2 |
| Milestones (M) | 62 | 2234 | 56 |
| Typed foreign seam (TF) | 4 | 37 | 4 |
| Net capability (NET) | 4 | 74 | 3 |
| Auth pack (AP) | 4 | 61 | 4 |
| Scaffolder (SC) | 1 | 4 | 0 |
| Map record keys (RK) | 1 | 11 | 1 |
| Iteration arc (IT) | 5 | 171 | 5 |
| Multi-file project (MF) | 4 | 48 | 4 |
| Deployment transport (RUN) | 5 | 131 | 4 |
| Trace pins (TP) | 3 | 34 | 1 |
| Trust arc (TR) | 5 | 201 | 5 |
| C backend and memory (C) | 3 | 41 | 2 |
| Auth findings (F) | 9 | 33 | 1 |
| Design decisions (D) | 24 | 131 | 0 |
| **Total** | **151** | **3500** | **100** |

## Index

Citations are grouped by family and sorted naturally. A line range is
collapsed only when the cited lines are consecutive.

### Pillars and passes (P)

#### `P1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/check.go`: 1092
- `docs/GRAMMAR.md`: 1706, 5492, 5854
- `docs/HISTORY.md`: 3765
- `docs/RULES.md`: 5, 13
- `docs/SKILLS.md`: 689

#### `P2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/main.go`: 923
- `cmd/belay/policy_test.go`: 236
- `docs/GRAMMAR.md`: 1706
- `docs/HISTORY.md`: 3765
- `docs/RULES.md`: 17, 53

#### `P3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/m43_ledger_test.go`: 12, 18, 20, 78
- `docs/GRAMMAR.md`: 562, 1707, 1739, 1741, 1753, 5233, 5330, 5669, 5674, 6086
- `docs/HISTORY.md`: 1394, 1403, 1630, 1638, 1639, 2968, 3766, 3786, 3788
- `docs/RULES.md`: 21, 57, 69
- `syntax/eg2_test.go`: 185

#### `P4`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 11
- `docs/GRAMMAR.md`: 1709, 1728, 5685
- `docs/HISTORY.md`: 3769
- `docs/RULES.md`: 5, 25
- `docs/SKILLS.md`: 689

#### `P6`

In-repo: [docs/DATA-PLANE-AUDIT.md § P6-B2 mechanics verified and adopted](DATA-PLANE-AUDIT.md#p6-b2-mechanics-verified-and-adopted)

Cited at:

- `authcore/claim.go`: 65
- `cmd/belay-db/main_test.go`: 519
- `cmd/belay/serve.go`: 1506
- `cmd/belay/serve_test.go`: 237, 984, 1016
- `docs/DATA-PLANE-AUDIT.md`: 81, 239
- `docs/GRAMMAR.md`: 4560, 4565, 4599, 4659
- `docs/HISTORY.md`: 1668
- `interp/identity.go`: 350

#### `P7`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/collections.go`: 64
- `backend/loop_test.go`: 161, 200
- `backend/region_element_test.go`: 12
- `check/arena_test.go`: 107, 124
- `check/check.go`: 938, 1281, 3476
- `check/defaults.go`: 75
- `check/region.go`: 209
- `cmd/belay/p7_b4a_test.go`: 16
- `cmd/belay/route_bounds_test.go`: 12
- `cmd/belay/serve.go`: 1026
- `cmd/belay/serve_test.go`: 1085
- `docs/GRAMMAR.md`: 3758, 5628
- `interp/arena_test.go`: 55
- `interp/gym.go`: 48, 376, 431
- `interp/interp.go`: 344, 370, 386
- `interp/loop_test.go`: 212, 231
- `interp/route_auth_test.go`: 91
- `interp/route_bounds_test.go`: 10

#### `P8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/emit_test.go`: 803, 856
- `check/admission_test.go`: 409, 448, 536, 595, 624
- `check/check.go`: 2321, 2422
- `cmd/belay/packs.go`: 80
- `cmd/belay/packs_test.go`: 646, 693
- `construct/construct_test.go`: 18, 51, 74, 140, 383
- `construct/load.go`: 108, 256, 313, 476
- `construct/packlaw_scope_test.go`: 12
- `construct/program.go`: 292, 550
- `docs/DIAGNOSTICS.md`: 1147
- `errors/errors.go`: 467, 1605, 1625, 1638, 1808, 1826
- `pack/pack.go`: 152
- `pack/pack_test.go`: 466
- `pack/resolve.go`: 113, 230
- `pack/resolve_test.go`: 284
- `pack/resolvelock_test.go`: 116

#### `P9`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_minmax_test.go`: 3
- `backend/runloop.go`: 510, 527
- `check/inrange_order_test.go`: 12
- `check/project.go`: 1050
- `check/runloop.go`: 276
- `check/runlooplaw.go`: 163
- `cmd/belay/pin.go`: 214
- `cmd/belay/pin_build_test.go`: 216
- `cmd/belay/pin_escape_test.go`: 10
- `cmd/belay/proof_claims_test.go`: 3
- `interp/inrange_test.go`: 10
- `tracepin/record.go`: 151

#### `P10`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_season2_test.go`: 3
- `check/pass10_f2_test.go`: 3
- `cmd/belay/pass10_f1_test.go`: 3

#### `P11`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/net_test.go`: 16, 82, 164
- `docs/GRAMMAR.md`: 3438

#### `P12`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/closure_test.go`: 8, 32
- `.redteam/p12/goprobe/interval_test.go`: 8, 32
- `.redteam/p12/goprobe/net_test.go`: 16, 81, 164
- `.redteam/p12/goprobe/pack_test.go`: 8
- `.redteam/p12/goprobe/probe_test.go`: 8, 31, 50
- `.redteam/p12/goprobe/response_test.go`: 10

### Safety rules and sessions (S)

#### `S1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `authcore/authcore.go`: 93
- `authcore/authcore_test.go`: 188
- `authcore/evidence.go`: 43
- `check/interfaces_test.go`: 497
- `check/m34_test.go`: 9
- `check/project.go`: 1276, 1408
- `check/vc.go`: 1812
- `cmd/auth-core/main.go`: 83
- `cmd/belay/m34_test.go`: 10
- `cmd/belay/policy.go`: 148
- `docs/GRAMMAR.md`: 1711, 2495, 2688, 2792, 3164, 4947, 5354
- `docs/HISTORY.md`: 483, 658, 772, 1101, 1395, 1430, 3770
- `docs/RULES.md`: 5, 31, 33, 53
- `docs/SKILLS.md`: 689

#### `S2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/grants.go`: 106, 222
- `check/grants_scope_test.go`: 10
- `check/interfaces_test.go`: 526
- `check/policy.go`: 14
- `check/project.go`: 1104, 1279
- `check/proof.go`: 1224
- `cmd/belay/m34_test.go`: 43
- `cmd/belay/m42_grant_test.go`: 39
- `cmd/belay/m43_verdict_test.go`: 12
- `cmd/belay/main.go`: 540, 807, 851, 951
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19
- `cmd/belay/run.go`: 247, 532
- `cmd/belay/run_test.go`: 222
- `docs/DIAGNOSTICS.md`: 1370, 2292
- `docs/GRAMMAR.md`: 1711, 1719, 1994, 2439, 2575, 2693, 3120, 4551, 4917, 5355, 5657
- `docs/HISTORY.md`: 355, 539, 607, 685, 1093, 1394, 1396, 1434, 1670, 3770, 3778
- `docs/RULES.md`: 35, 51, 72
- `errors/errors.go`: 283, 316, 1387, 1423

#### `S3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/interfaces_test.go`: 544
- `construct/construct_test.go`: 196
- `docs/GRAMMAR.md`: 1715
- `docs/HISTORY.md`: 3774
- `docs/RULES.md`: 5, 39, 72
- `docs/SKILLS.md`: 689

#### `S11`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/namedarg_test.go`: 80
- `construct/namedarg.go`: 30
- `errors/errors.go`: 2316

### Agent-first rules (A)

#### `A1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `authcore/authcore.go`: 93
- `authcore/evidence.go`: 43
- `check/loop_test.go`: 160
- `cmd/auth-core/main.go`: 83
- `cmd/belay/policy.go`: 148
- `cmd/belay/run_route_test.go`: 146
- `docs/DATA-PLANE-AUDIT.md`: 325
- `docs/GRAMMAR.md`: 1716, 4633
- `docs/HISTORY.md`: 811, 1766, 3775
- `docs/RULES.md`: 5, 45
- `docs/SKILLS.md`: 689
- `errors/errors.go`: 943, 1516, 1554

#### `A2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 10
- `cmd/belay/m44_telemetry_test.go`: 83
- `docs/GRAMMAR.md`: 1717, 4057, 4942, 5685, 5803
- `docs/HISTORY.md`: 1395, 1402, 1654, 2908, 3776
- `docs/RULES.md`: 5, 49
- `docs/SKILLS.md`: 689
- `telemetry/telemetry.go`: 21

### Milestones (M)

#### `M1`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `docs/GRAMMAR.md`: 1561, 1861, 1865, 1871, 1874, 1879, 1883, 1886, 1889, 1920, 1924, 1926, 1935, 1943, 1946
- `docs/HISTORY.md`: 3, 307, 1977, 2550, 3966
- `interp/arena_test.go`: 138
- `syntax/ast.go`: 110, 658, 678
- `syntax/parse.go`: 510, 2166
- `syntax/tok.go`: 2

#### `M2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/interval_test.go`: 32
- `check/check.go`: 2000, 2003, 2367, 2639, 2712, 3113
- `check/check_test.go`: 286, 319, 355, 567
- `check/construct.go`: 544
- `check/env.go`: 51
- `check/proof.go`: 158
- `check/proof_test.go`: 187
- `check/summary.go`: 4, 15
- `check/typename.go`: 132
- `check/value_position_test.go`: 112
- `check/vc.go`: 2756
- `check/worlds.go`: 132
- `construct/interfaces.go`: 347, 358, 818
- `docs/GRAMMAR.md`: 369, 372, 541, 1139, 1866, 2197
- `docs/HISTORY.md`: 242, 2550, 2741, 3839, 3966
- `interp/gym.go`: 493
- `interp/interp.go`: 176
- `syntax/ast.go`: 72
- `syntax/parse.go`: 2291

#### `M3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 395
- `check/check_test.go`: 181
- `check/contractclaim.go`: 310
- `check/law_conformance_test.go`: 146
- `check/proof.go`: 92, 611, 665, 715
- `check/selfhost_test.go`: 24, 344
- `check/summary.go`: 17
- `check/vc.go`: 10, 158, 181, 838, 2537
- `cmd/belay/main.go`: 32
- `cmd/belay/run.go`: 110
- `docs/DIAGNOSTICS.md`: 2145, 2161
- `docs/GRAMMAR.md`: 2078, 3294
- `docs/HISTORY.md`: 82, 2553, 2852, 2905, 3811
- `errors/errors.go`: 53
- `syntax/conditions.go`: 66
- `syntax/parse.go`: 380

#### `M3.5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/HISTORY.md`: 2555
- `interp/foreign_test.go`: 155
- `interp/interp.go`: 1499

#### `M4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/bare_callee_len_test.go`: 186
- `check/check.go`: 164, 2799, 2856, 2871, 2907
- `check/project.go`: 67, 510
- `check/proof.go`: 1061
- `check/summary.go`: 50, 86
- `check/valuecall.go`: 23
- `check/wrapper_head_ctor_test.go`: 11
- `cmd/belay/run.go`: 490
- `construct/interfaces.go`: 347
- `construct/types.go`: 522
- `docs/DIAGNOSTICS.md`: 647, 918
- `docs/GRAMMAR.md`: 44, 308, 1148, 1850, 3293
- `docs/HISTORY.md`: 60, 248, 2559, 2845, 3091, 3912
- `errors/errors.go`: 82, 87

#### `M5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/DIAGNOSTICS.md`: 477
- `docs/GRAMMAR.md`: 1880
- `docs/HISTORY.md`: 3964
- `errors/errors.go`: 72
- `interp/program.go`: 55
- `interp/value.go`: 25
- `syntax/ast.go`: 111

#### `M5a`

In-repo: [docs/HISTORY.md § The sandboxed foreign harness (M5a)](HISTORY.md#the-sandboxed-foreign-harness-m5a)

Cited at:

- `docs/GRAMMAR.md`: 2975
- `docs/HISTORY.md`: 926, 2562, 2766, 3011, 3049, 3076, 3087, 3857
- `interp/foreign.go`: 77, 125, 462
- `interp/foreign_test.go`: 265

#### `M5b`

In-repo: [docs/HISTORY.md § belay build and the C backend (M5b)](HISTORY.md#belay-build-and-the-c-backend-m5b)

Cited at:

- `backend/differential_test.go`: 369
- `backend/emit.go`: 3
- `docs/HISTORY.md`: 2569, 2970

#### `M7`

In-repo: [docs/GRAMMAR.md § M7 body rules (historical; branch forms retired by M9a)](GRAMMAR.md#m7-body-rules-historical-branch-forms-retired-by-m9a)

Cited at:

- `check/check.go`: 2069, 2211
- `docs/GRAMMAR.md`: 19, 179, 201, 204, 302, 371, 657, 798, 1866
- `docs/HISTORY.md`: 142, 152
- `fmt/fmt_test.go`: 344
- `interp/collections.go`: 62
- `syntax/ast.go`: 889, 1150, 1186
- `syntax/body_test.go`: 155

#### `M7.1`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `docs/GRAMMAR.md`: 304, 329, 333, 3277, 3279, 3304
- `docs/HISTORY.md`: 3441, 3686, 3687
- `syntax/ops.go`: 6

#### `M7.2`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `check/check_test.go`: 409
- `check/vc.go`: 1243
- `check/vc_test.go`: 188
- `docs/GRAMMAR.md`: 304, 3298
- `docs/HISTORY.md`: 3685, 3698, 3707
- `syntax/ops.go`: 39

#### `M8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 31, 652
- `check/construct.go`: 537
- `check/taint_test.go`: 12
- `check/vc.go`: 1948
- `construct/taint.go`: 12
- `docs/GRAMMAR.md`: 309, 3231, 3267, 3293
- `docs/HISTORY.md`: 63, 115, 2575, 3160, 3924
- `interp/records_test.go`: 190

#### `M9`

In-repo: [docs/GRAMMAR.md § M9a body grammar](GRAMMAR.md#m9a-body-grammar)

Cited at:

- `migrate/migrate.go`: 1
- `syntax/ast.go`: 958, 1073
- `syntax/body.go`: 14, 1422
- `syntax/conditions.go`: 38

#### `M9a`

In-repo: [docs/GRAMMAR.md § M9a body grammar](GRAMMAR.md#m9a-body-grammar)

Cited at:

- `check/value_position_test.go`: 11
- `check/valuecall.go`: 15
- `check/vc_test.go`: 257
- `check/z3_test.go`: 143
- `docs/GRAMMAR.md`: 215, 228, 259, 302, 306, 329, 333, 952, 2155, 3004, 3299
- `docs/HISTORY.md`: 67, 409, 2266, 2267, 2592, 2666, 3683, 3962
- `interp/valuecall_test.go`: 7
- `syntax/body_test.go`: 480
- `syntax/conditions.go`: 3
- `syntax/ops.go`: 13

#### `M9b`

In-repo: [docs/GRAMMAR.md § M9b dispatch and migration](GRAMMAR.md#m9b-dispatch-and-migration)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279, 299
- `docs/GRAMMAR.md`: 267, 409, 3299
- `docs/HISTORY.md`: 69, 2268, 2269, 2677, 2688, 3709

#### `M10`

In-repo: [docs/GRAMMAR.md § M10 strings and builtin methods](GRAMMAR.md#m10-strings-and-builtin-methods)

Cited at:

- `builtins/builtins.go`: 2
- `check/bitblast_test.go`: 224
- `check/check.go`: 1551, 2711
- `check/check_test.go`: 564
- `check/selfhost_test.go`: 39
- `check/vc.go`: 162, 591
- `docs/GRAMMAR.md`: 20, 36, 191, 497, 527, 562, 942, 1020, 1021, 3300
- `docs/HISTORY.md`: 72, 212, 2270-2273, 2734, 3007, 3310, 3441, 3690, 3691
- `interp/interp_test.go`: 885
- `interp/strmethods.go`: 11
- `interp/value.go`: 705
- `syntax/ops.go`: 43

#### `M11`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 16, 32, 203
- `check/vc.go`: 80
- `check/z3.go`: 128
- `docs/HISTORY.md`: 77, 222, 2274, 2276, 2277, 2500, 2502, 2530, 2966, 3549, 3552, 3702, 3704, 3833, 3945, 3948

#### `M12`

In-repo: [docs/GRAMMAR.md § M12 law claim terms](GRAMMAR.md#m12-law-claim-terms)

Cited at:

- `check/bitblast_test.go`: 224
- `check/proof.go`: 79, 610, 718, 798
- `check/vc.go`: 181, 1066, 1085
- `check/vc_test.go`: 358
- `check/z3_test.go`: 173
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 22, 95, 562, 568, 609, 1659, 2148
- `docs/HISTORY.md`: 82, 406, 2279-2282, 2539, 3314, 3439, 3453, 3546, 3697, 3944, 3953
- `fmt/fmt.go`: 558
- `syntax/ast.go`: 850, 858
- `syntax/lex.go`: 32
- `syntax/parse.go`: 659
- `syntax/parse_test.go`: 577

#### `M13`

In-repo: [docs/GRAMMAR.md § Operator precedence (pinned)](GRAMMAR.md#operator-precedence-pinned)

Cited at:

- `check/bitblast_test.go`: 10, 76
- `check/proof.go`: 95
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 24, 95, 602, 1591, 1599, 3239, 3300, 3304
- `docs/HISTORY.md`: 89, 94, 2283-2288, 3441, 3699-3701, 3706
- `interp/aggregate_test.go`: 37
- `syntax/conditions.go`: 40
- `syntax/ops.go`: 47

#### `M14`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `check/bitblast_test.go`: 234
- `check/check.go`: 2334
- `docs/GRAMMAR.md`: 3300
- `docs/TOUR.md`: 74

#### `M14a`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 267, 289
- `check/check.go`: 51, 2385, 2678
- `check/dispatch.go`: 130
- `check/fieldclaim.go`: 11
- `check/summary.go`: 63, 100
- `check/types_test.go`: 29
- `construct/decltypes.go`: 10
- `docs/DIAGNOSTICS.md`: 200
- `docs/GRAMMAR.md`: 309, 415, 422, 3004, 3174, 3280
- `docs/HISTORY.md`: 102, 2289-2292, 2294-2297, 3490, 3656
- `errors/errors.go`: 209
- `migrate/migrate.go`: 549
- `syntax/ast.go`: 185, 344, 1047

#### `M14b`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `backend/emit.go`: 1555
- `backend/records.go`: 12
- `check/check.go`: 2701
- `check/construct.go`: 150
- `check/summary.go`: 63
- `check/types_test.go`: 268
- `construct/dispatch.go`: 98
- `docs/DIAGNOSTICS.md`: 200
- `docs/GRAMMAR.md`: 3218, 3269
- `docs/HISTORY.md`: 111, 116, 2293, 2298-2303, 3417, 3566, 3714
- `errors/errors.go`: 209
- `interp/interp.go`: 794, 1400
- `interp/outcome.go`: 10
- `interp/records.go`: 11
- `interp/types.go`: 9
- `interp/value.go`: 231, 240

#### `M15`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `backend/collections.go`: 10
- `builtins/builtins.go`: 2, 15
- `check/check.go`: 2045
- `check/collections_test.go`: 10
- `check/construct.go`: 521
- `check/result_test.go`: 73
- `construct/taint.go`: 180
- `docs/GRAMMAR.md`: 26, 242, 527, 640, 825, 848, 1021, 2149, 3300
- `docs/HISTORY.md`: 135, 406, 2304-2312, 2531, 2536, 3195, 3418, 3567, 3692, 3716, 3917
- `docs/TOUR.md`: 40
- `interp/collections.go`: 13
- `interp/interp.go`: 1548
- `syntax/ast.go`: 1124

#### `M15.5`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 32
- `docs/HISTORY.md`: 221, 2274, 2529, 3948

#### `M16`

In-repo: [docs/GRAMMAR.md § M16 Result and the error philosophy](GRAMMAR.md#m16-result-and-the-error-philosophy)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279
- `backend/emit.go`: 1434
- `builtins/builtins.go`: 36, 111, 136, 191
- `check/check.go`: 741, 2334, 2680
- `check/collections_test.go`: 51, 89
- `check/construct.go`: 326
- `check/project.go`: 483
- `check/result_test.go`: 10, 207, 241
- `construct/decltypes.go`: 110
- `construct/types.go`: 99
- `docs/DIAGNOSTICS.md`: 1596
- `docs/GRAMMAR.md`: 28, 415, 422, 696, 828, 2188, 2340, 2627, 3191, 3243
- `docs/HISTORY.md`: 165, 825, 2313-2321, 3442, 3568, 3717
- `errors/errors.go`: 219, 1346, 1352
- `interp/collections.go`: 155
- `interp/collections_test.go`: 84
- `interp/fsreal.go`: 24
- `interp/gym.go`: 1331
- `interp/interp.go`: 1321
- `interp/outcome.go`: 3
- `interp/result_test.go`: 10, 91
- `interp/types.go`: 83
- `syntax/ast.go`: 355
- `syntax/base.go`: 3, 24, 122, 254

#### `M17`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/selfhost_test.go`: 105, 351
- `docs/GRAMMAR.md`: 31, 914, 916, 981, 2149
- `docs/HISTORY.md`: 194, 407, 2322-2330, 2955, 3423, 3693-3695, 3718, 3720
- `migrate/migrate.go`: 72, 143, 190, 212

#### `M17.5`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 29, 55, 350
- `docs/HISTORY.md`: 219, 2275-2278, 2331, 2332, 2502, 2507, 2529, 2532, 2544, 3553, 3702, 3945, 3948

#### `M17a`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/check.go`: 4418
- `docs/GRAMMAR.md`: 916
- `fmt/fmt_test.go`: 421, 477
- `migrate/migrate.go`: 65, 142
- `migrate/migrate_test.go`: 132
- `syntax/ast.go`: 984, 1015
- `syntax/body.go`: 487, 1653, 1837, 1855
- `syntax/body_test.go`: 776, 860
- `syntax/lex.go`: 446, 456, 622, 745
- `syntax/lex_test.go`: 408
- `syntax/tok.go`: 336, 365, 370

#### `M17b`

In-repo: [docs/GRAMMAR.md § M17b method surface](GRAMMAR.md#m17b-method-surface)

Cited at:

- `backend/emit.go`: 1325
- `backend/emit_test.go`: 616
- `check/check.go`: 1652, 4217
- `check/check_test.go`: 675, 746
- `check/proof_test.go`: 297
- `check/vc.go`: 1311, 2369
- `docs/GRAMMAR.md`: 528, 529, 538, 687, 917, 950, 974, 986, 1018, 3934
- `fmt/fmt_test.go`: 501
- `interp/collections.go`: 206
- `interp/interp.go`: 1706
- `interp/interp_test.go`: 1010, 1037
- `interp/strmethods.go`: 139, 166, 183

#### `M18`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `docs/GRAMMAR.md`: 1337

#### `M18a`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 224
- `check/check.go`: 56, 627, 3109, 3118
- `check/check_test.go`: 283, 319, 337
- `check/construct.go`: 25
- `check/interfaces.go`: 62
- `check/interfaces_test.go`: 572
- `check/project.go`: 483, 508, 1063
- `check/typename.go`: 132
- `check/worlds.go`: 135
- `cmd/belay/main_test.go`: 570
- `construct/interfaces.go`: 12, 474, 813, 917
- `construct/types.go`: 522
- `docs/DIAGNOSTICS.md`: 746
- `docs/GRAMMAR.md`: 40, 221, 1071, 1193, 1201, 1533, 1850, 1855, 2204, 2215
- `docs/HISTORY.md`: 231, 257, 323, 2333-2340, 2487, 2489, 2631, 2651, 2838, 3141, 3193, 3443, 3536, 3542, 3673, 3910
- `errors/errors.go`: 229, 2245
- `fmt/fmt_test.go`: 553
- `syntax/ast.go`: 391, 436, 466, 597
- `syntax/base.go`: 325, 337, 358
- `syntax/parse_test.go`: 685
- `syntax/tok.go`: 97, 146

#### `M18b`

In-repo: [docs/GRAMMAR.md § M18b capability worlds](GRAMMAR.md#m18b-capability-worlds)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225
- `check/audit.go`: 15
- `check/check.go`: 3121
- `cmd/belay/main_test.go`: 1042
- `cmd/belay/run.go`: 345
- `docs/DIAGNOSTICS.md`: 2315
- `docs/GRAMMAR.md`: 45, 72, 221, 1200, 1202, 1203, 1212
- `docs/HISTORY.md`: 254, 269, 2341-2348, 2640, 2881, 2931, 3541, 3676, 3840
- `errors/errors.go`: 233
- `fmt/fmt_test.go`: 621
- `interp/gym.go`: 145, 512
- `interp/program.go`: 79, 129, 392, 636
- `syntax/ast.go`: 500
- `syntax/base.go`: 337, 827
- `syntax/parse.go`: 1330
- `syntax/parse_test.go`: 802
- `syntax/tok.go`: 102, 153

#### `M19`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `backend/emit.go`: 1421, 1668, 1864
- `check/admission.go`: 24
- `check/admission_test.go`: 15
- `check/check.go`: 60, 2291, 2392, 2554, 2668
- `check/summary.go`: 22
- `check/testutil_test.go`: 67
- `check/vc.go`: 2774
- `cmd/belay/main_test.go`: 1470
- `construct/program.go`: 19
- `docs/DIAGNOSTICS.md`: 1430
- `docs/GRAMMAR.md`: 49, 67-69, 222, 490, 1289, 1353, 1368, 1561, 2086
- `docs/HISTORY.md`: 297, 307, 315, 377, 2224, 2350-2357, 3454, 3457, 3537, 3539, 3669
- `errors/errors.go`: 241, 2501, 2514, 2527, 2539, 2551, 2567, 2584, 2601
- `fmt/fmt.go`: 60
- `interp/interp.go`: 1311, 1388
- `interp/program.go`: 180
- `migrate/migrate.go`: 691
- `migrate/migrate_test.go`: 228, 257
- `syntax/ast.go`: 10, 24, 37
- `syntax/module_test.go`: 12
- `syntax/parse.go`: 59, 185, 232, 250
- `syntax/tok.go`: 104, 155

#### `M20`

In-repo: [docs/GRAMMAR.md § M20 parametric verbs and functions](GRAMMAR.md#m20-parametric-verbs-and-functions)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225, 257, 262, 267, 300
- `backend/emit.go`: 63, 851, 1880
- `backend/emit_test.go`: 85, 141
- `check/baseimpl_test.go`: 12
- `check/check.go`: 26, 541, 546, 567, 785, 1563, 2812, 3011
- `check/check_test.go`: 494
- `check/generics_test.go`: 107
- `check/interfaces.go`: 124, 194
- `check/project.go`: 1099, 1276, 1284, 1306
- `check/proof.go`: 1203, 1213
- `check/vc.go`: 855, 1876, 2714
- `check/vocabulary.go`: 90
- `cmd/belay/build.go`: 308
- `construct/fnlike.go`: 9
- `construct/interfaces.go`: 97, 238, 620, 837
- `construct/types.go`: 27, 40, 342
- `docs/GRAMMAR.md`: 53, 78, 89, 1485, 1535, 1803, 1805, 2057, 2204, 2208, 2307
- `docs/HISTORY.md`: 318, 437, 2358-2370, 3410, 3440, 3445, 3456, 3459, 3467, 3474, 3482, 3484, 3548, 3555
- `errors/errors.go`: 795, 807
- `interp/interp.go`: 646
- `interp/program.go`: 16
- `syntax/ast.go`: 591, 659, 864
- `syntax/base.go`: 343, 349, 555, 651, 711, 719
- `syntax/generics_test.go`: 11, 150, 198
- `syntax/lex.go`: 235
- `syntax/parse.go`: 1755, 2164, 2508
- `syntax/tok.go`: 48

#### `M22`

In-repo: [docs/GRAMMAR.md § M22 the soundness arc](GRAMMAR.md#m22-the-soundness-arc)

Cited at:

- `backend/emit.go`: 184
- `backend/missing_data_test.go`: 10
- `check/audit.go`: 16
- `check/audit_test.go`: 42
- `check/bitblast_test.go`: 106, 148, 188
- `check/check.go`: 20, 76, 267, 513, 550, 702, 1697, 1759, 2010, 2978, 2996, 3212
- `check/construct.go`: 539
- `check/contractclaim.go`: 15, 65
- `check/contractclaim_test.go`: 10, 33
- `check/fieldclaim.go`: 131, 451
- `check/project.go`: 42
- `check/taint_regression_test.go`: 10
- `check/types_test.go`: 117
- `check/vc.go`: 730
- `cmd/belay/gate.go`: 18
- `cmd/belay/main_test.go`: 1125
- `cmd/belay/packs_test.go`: 464
- `docs/GRAMMAR.md`: 58, 1757, 1761, 1857, 1950, 1952, 2019, 2108, 2627, 2773, 5330
- `docs/HISTORY.md`: 338, 387, 433, 783, 1403, 1638, 2371-2381, 2433, 3491, 3506, 3647, 3794
- `docs/TOUR.md`: 67, 74
- `interp/fsreal.go`: 24, 390
- `interp/gym.go`: 878, 907, 981
- `interp/interp_test.go`: 100
- `interp/real_fs_test.go`: 91
- `interp/redteam_missing_test.go`: 9
- `syntax/base.go`: 23, 255

#### `M23`

In-repo: [docs/GRAMMAR.md § M23 the tooling arc](GRAMMAR.md#m23-the-tooling-arc)

Cited at:

- `check/check.go`: 68, 556, 1301
- `check/check_test.go`: 142, 772, 818
- `check/contractclaim.go`: 195
- `check/vocabulary.go`: 24, 89
- `docs/GRAMMAR.md`: 60, 2051, 2053, 2108, 2766
- `docs/HISTORY.md`: 365, 387, 2382-2386, 3464, 3495, 3638

#### `M24`

In-repo: [docs/GRAMMAR.md § M24 the cleanup batch](GRAMMAR.md#m24-the-cleanup-batch)

Cited at:

- `check/baseimpl_test.go`: 73
- `check/check.go`: 71, 503
- `check/interfaces.go`: 127
- `check/namedarg.go`: 8
- `check/typename.go`: 11, 74
- `check/valuecall.go`: 29
- `check/worlds_test.go`: 109
- `docs/DIAGNOSTICS.md`: 887, 2180
- `docs/GRAMMAR.md`: 92, 149, 1122, 1531, 1928, 2106, 2108, 2163, 3286
- `docs/HISTORY.md`: 387, 414, 3498, 3502
- `errors/errors.go`: 250, 256
- `syntax/conditions.go`: 31

#### `M25`

In-repo: [docs/GRAMMAR.md § M25 Base condition verbs in value position](GRAMMAR.md#m25-base-condition-verbs-in-value-position)

Cited at:

- `backend/emit.go`: 1213, 1293, 1694
- `check/check.go`: 1999, 2796
- `check/value_position_test.go`: 10, 111, 159
- `check/valuecall.go`: 12, 16
- `docs/GRAMMAR.md`: 297, 298, 2023, 2153, 2155, 2184, 2187, 2191
- `docs/HISTORY.md`: 409, 421, 423, 433, 2387-2389, 2597, 2674, 3516, 3519
- `errors/errors.go`: 751
- `interp/interp.go`: 870, 1457
- `interp/valuecall_test.go`: 7, 76

#### `M26`

In-repo: [docs/GRAMMAR.md § M26 the wave-2 fix arc](GRAMMAR.md#m26-the-wave-2-fix-arc)

Cited at:

- `backend/records.go`: 63, 140
- `check/audit.go`: 16, 86
- `check/audit_test.go`: 25, 81
- `check/chan_test.go`: 117
- `check/check.go`: 349, 390, 732, 865, 1343, 2770, 3266
- `check/check_test.go`: 319, 636
- `check/construct.go`: 245
- `check/contractclaim.go`: 254
- `check/contractclaim_test.go`: 85
- `check/dispatch.go`: 151, 152
- `check/dispatch_test.go`: 32
- `check/interfaces.go`: 37, 60
- `check/interfaces_test.go`: 483, 497, 526, 544, 554
- `check/namedarg.go`: 15, 47
- `check/namedarg_test.go`: 80
- `check/project.go`: 1099, 1102, 1272, 1274, 1288, 1309
- `check/proof.go`: 1213, 1222, 1348
- `check/proof_test.go`: 13
- `check/redteam_wave2_test.go`: 10
- `check/typename.go`: 132
- `check/vc.go`: 1202
- `check/worlds_test.go`: 146
- `check/z3_test.go`: 163
- `cmd/belay/main.go`: 770
- `cmd/belay/main_test.go`: 643, 658
- `construct/dispatch.go`: 18
- `construct/interfaces.go`: 474, 616, 916, 918
- `construct/namedarg.go`: 41
- `docs/GRAMMAR.md`: 160, 1132, 1263, 1773, 1776, 1996, 2199, 2201, 2358, 2619, 2757, 2793, 3002, 5330
- `docs/HISTORY.md`: 243, 285, 430, 507, 728, 795, 1015, 1403, 1638, 2349, 2390-2396, 2637, 2935, 3501, 3507, 3556, 3559, 3561, 3798
- `errors/errors.go`: 783, 2050, 2315
- `interp/gym.go`: 492, 515
- `interp/interp_test.go`: 308
- `interp/program.go`: 666
- `interp/records.go`: 37, 205, 392
- `interp/records_test.go`: 215, 240
- `migrate/migrate.go`: 47, 460
- `migrate/migrate_test.go`: 462, 516

#### `M27`

In-repo: [docs/GRAMMAR.md § M27 typed channels](GRAMMAR.md#m27-typed-channels)

Cited at:

- `backend/channels.go`: 5, 21
- `backend/emit.go`: 131
- `check/chan_test.go`: 12, 14, 84, 202, 206
- `check/check.go`: 3183, 3378, 3390, 3403
- `construct/types.go`: 113
- `docs/GRAMMAR.md`: 2261, 2263, 2365, 2374, 2383, 2387, 2396, 2520
- `docs/HISTORY.md`: 474, 476, 514, 523, 530, 561, 2397-2404, 3002, 3179, 3412, 3413, 3416, 3446, 3449, 3470, 3476, 3479, 3569, 3573, 3579, 3589, 3645, 3886, 3893
- `interp/gym.go`: 84, 1293, 1329
- `interp/outcome.go`: 46
- `interp/value.go`: 274
- `syntax/base.go`: 119, 210, 264, 549, 833
- `syntax/chan_test.go`: 11

#### `M28`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `check/chan_test.go`: 210
- `docs/HISTORY.md`: 479, 3182, 3899
- `interp/chan_test.go`: 29

#### `M28a`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `backend/channels.go`: 5, 6, 33
- `backend/emit.go`: 144
- `check/check.go`: 3193, 3538, 3544, 3554
- `construct/types.go`: 160, 164
- `docs/DIAGNOSTICS.md`: 377
- `docs/GRAMMAR.md`: 2352, 2379, 2383, 2394, 2396, 2549, 2555, 2721
- `docs/HISTORY.md`: 505, 519, 521, 528, 530, 588, 690, 2405-2411, 3413, 3416, 3442, 3471, 3476, 3477, 3564, 3573, 3574, 3577, 3581, 3589
- `errors/errors.go`: 264
- `interp/chan_test.go`: 82, 88
- `interp/gym.go`: 80, 99, 1290, 1329, 1336, 1510
- `interp/interp.go`: 36, 89
- `interp/sched.go`: 10
- `interp/value.go`: 283
- `syntax/base.go`: 182, 216, 597, 834

#### `M28b`

In-repo: [docs/GRAMMAR.md § M28b real-fs worlds: declared roots](GRAMMAR.md#m28b-real-fs-worlds-declared-roots)

Cited at:

- `backend/channels.go`: 94
- `backend/emit.go`: 183
- `cmd/belay/run.go`: 344
- `cmd/belay/run_test.go`: 182
- `cmd/belay/secrets_unlock_test.go`: 41
- `cmd/belay/serve.go`: 537
- `construct/worlds.go`: 26
- `docs/DIAGNOSTICS.md`: 562
- `docs/GRAMMAR.md`: 72, 1224, 1239, 1286, 2007, 2399, 2546, 2551, 2553, 2619, 2638, 2933
- `docs/HISTORY.md`: 49, 469, 586, 590, 592, 637, 640, 903, 2345, 2412-2417, 2446, 3415, 3416, 3591, 3601, 3626
- `errors/errors.go`: 268, 999
- `fmt/fmt.go`: 420
- `fmt/fmt_test.go`: 643
- `interp/fsreal.go`: 3, 390
- `interp/fsreal_other.go`: 8
- `interp/gym.go`: 77, 876
- `interp/osconfine_other.go`: 6, 78
- `interp/osconfine_windows.go`: 12
- `interp/program.go`: 99, 542
- `interp/real_fs_test.go`: 3
- `syntax/ast.go`: 520, 553
- `syntax/parse.go`: 1330, 1368, 1470
- `syntax/parse_test.go`: 848

#### `M29`

In-repo: [docs/GRAMMAR.md § M29 belay test](GRAMMAR.md#m29-belay-test)

Cited at:

- `cmd/belay/test.go`: 20
- `docs/GRAMMAR.md`: 2648, 2650, 2681
- `docs/HISTORY.md`: 51, 643, 645, 672, 709, 2418-2424, 3374, 3629, 3648
- `interp/lawsample.go`: 12

#### `M30`

In-repo: [docs/GRAMMAR.md § M30 the wave-3 fix arc: one gate, three doors](GRAMMAR.md#m30-the-wave-3-fix-arc-one-gate-three-doors)

Cited at:

- `check/audit.go`: 58, 87, 220
- `check/audit_root_test.go`: 31, 131, 158
- `check/check.go`: 88, 348, 3690
- `check/contractclaim.go`: 65, 175, 194
- `check/contractclaim_test.go`: 33
- `check/interfaces.go`: 36
- `check/policy.go`: 236
- `check/project.go`: 662
- `check/summary.go`: 36
- `check/vc.go`: 2800
- `cmd/belay/audit_root_test.go`: 49
- `cmd/belay/build.go`: 155
- `cmd/belay/gate.go`: 12, 17
- `cmd/belay/main_test.go`: 1125
- `cmd/belay/run.go`: 314, 320
- `cmd/belay/test.go`: 50, 81, 227, 331, 356
- `cmd/belay/wave3_gate_test.go`: 10
- `cmd/belay/wave3_sampler_test.go`: 9
- `construct/namedarg.go`: 32, 33
- `docs/GRAMMAR.md`: 2682, 2727, 2741
- `docs/HISTORY.md`: 652, 672, 711, 714, 738, 870, 2425-2433, 3376, 3377, 3493, 3503, 3507, 3630, 3648
- `errors/errors.go`: 2085
- `interp/fsreal.go`: 495
- `migrate/migrate.go`: 482, 484
- `migrate/migrate_test.go`: 286, 382, 462

#### `M31`

In-repo: [docs/GRAMMAR.md § M31 the ergonomic slice](GRAMMAR.md#m31-the-ergonomic-slice)

Cited at:

- `backend/emit.go`: 1056
- `backend/emit_test.go`: 637
- `check/check.go`: 896, 1167
- `check/check_test.go`: 880, 890, 925
- `check/construct.go`: 153
- `check/dispatch.go`: 107, 112, 257, 286
- `check/dispatch_test.go`: 203, 209, 355
- `check/fieldclaim.go`: 154, 435
- `check/summary.go`: 74
- `check/types_test.go`: 360
- `check/vc.go`: 37, 53, 242
- `cmd/belay/main_test.go`: 1147
- `construct/dispatch.go`: 90, 104
- `docs/GRAMMAR.md`: 243, 246, 277, 446, 447, 880, 881, 2020, 2021, 2187, 2189, 2191, 2817, 2819, 2824, 2925, 3042
- `docs/HISTORY.md`: 188, 423, 808, 810, 1013, 2434-2442, 3462, 3559, 3657-3659, 3710
- `errors/errors.go`: 879
- `fmt/fmt_test.go`: 169
- `interp/foreign.go`: 75
- `interp/interp.go`: 325
- `interp/interp_test.go`: 1085
- `syntax/ast.go`: 754, 1102
- `syntax/body.go`: 24, 27, 60, 73, 117, 134, 464, 542, 1201
- `syntax/body_test.go`: 110, 575, 613, 642, 704, 899, 915
- `syntax/tok.go`: 24

#### `M32`

In-repo: [docs/GRAMMAR.md § M32 OS-level confinement: Landlock foreigns and openat2 real fs](GRAMMAR.md#m32-os-level-confinement-landlock-foreigns-and-openat2-real-fs)

Cited at:

- `cmd/belay/main.go`: 145
- `cmd/belay/shim_test.go`: 11
- `docs/GRAMMAR.md`: 1996, 1997, 2007, 2254, 2889, 2891, 2898, 2934, 4473
- `docs/HISTORY.md`: 465, 469, 626, 630, 804, 868, 870, 915, 2443-2449, 3362, 3363, 3604, 3606, 3609, 3611, 3622, 3624, 3626, 3633
- `errors/errors.go`: 1034
- `interp/foreign.go`: 56, 129
- `interp/fsreal.go`: 31, 42, 397, 451
- `interp/fsreal_linux.go`: 8
- `interp/fsreal_other.go`: 6
- `interp/m32_test.go`: 3
- `interp/osconfine_linux.go`: 5
- `interp/osconfine_other.go`: 5
- `interp/osconfine_windows.go`: 5
- `interp/real_fs_test.go`: 309, 355
- `interp/sandbox_exec.go`: 3
- `interp/selfconfine.go`: 5
- `interp/selfconfine_linux.go`: 5
- `interp/shim_test.go`: 8

#### `M33`

In-repo: [docs/GRAMMAR.md § M33 the work list and caller-context proofs](GRAMMAR.md#m33-the-work-list-and-caller-context-proofs)

Cited at:

- `backend/emit_test.go`: 497
- `check/check.go`: 531
- `check/construct.go`: 288
- `check/contractclaim.go`: 353
- `check/interfaces.go`: 38
- `check/obligations.go`: 13, 25
- `check/obligations_test.go`: 35
- `check/summary.go`: 103
- `check/types_test.go`: 40, 364, 382, 403
- `cmd/belay/m34_test.go`: 74
- `cmd/belay/m40_discharge_test.go`: 30, 74
- `cmd/belay/main.go`: 659, 670, 706
- `cmd/belay/main_test.go`: 1149, 1170, 1238, 1336, 1363
- `docs/GRAMMAR.md`: 2978, 2980, 3026, 3044, 3069, 3100, 3170, 3213, 5433
- `docs/HISTORY.md`: 930, 932, 939, 987, 1071, 1101, 2450-2453, 2457-2459, 3307, 3520, 3641
- `errors/errors.go`: 531
- `errors/errors_test.go`: 154

#### `M34`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `backend/emit_test.go`: 82, 526
- `check/check.go`: 537, 847, 2956
- `check/construct.go`: 296, 310
- `check/project.go`: 1395, 1444
- `check/summary.go`: 25, 103
- `check/vc.go`: 1796, 2783, 2784
- `cmd/belay/build.go`: 158
- `cmd/belay/gate.go`: 21, 44
- `cmd/belay/m40_discharge_test.go`: 29
- `cmd/belay/main.go`: 345
- `cmd/belay/test.go`: 107
- `docs/GRAMMAR.md`: 1785, 1789, 2715, 3027, 3060, 3071, 3088, 3118, 3129, 3131, 3159, 5299, 5330
- `docs/HISTORY.md`: 1005, 1008, 1010, 1069, 1072, 1084, 1092, 1403, 1638, 2260, 2453-2456, 3802
- `interp/types.go`: 151

#### `M36`

In-repo: [docs/GRAMMAR.md § M36a identity types](GRAMMAR.md#m36a-identity-types)

Cited at:

- `construct/scope.go`: 111
- `docs/TOUR.md`: 24

#### `M36a`

In-repo: [docs/GRAMMAR.md § M36a identity types](GRAMMAR.md#m36a-identity-types)

Cited at:

- `backend/differential_test.go`: 24
- `backend/missing_data_test.go`: 21
- `check/chan_test.go`: 50
- `check/check.go`: 90, 309, 368, 454, 2643
- `check/interfaces.go`: 32
- `check/project.go`: 419
- `check/proof.go`: 1131
- `check/scope.go`: 22
- `check/scope_test.go`: 116
- `check/typename.go`: 248, 259
- `check/worlds.go`: 144
- `cmd/belay/run.go`: 212
- `cmd/belay/run_test.go`: 281
- `construct/interfaces.go`: 24, 83, 431, 465
- `construct/roles.go`: 5
- `docs/DIAGNOSTICS.md`: 726, 940, 1886, 1970
- `docs/GRAMMAR.md`: 2277, 2278, 3312, 3339, 3346, 3363, 3387
- `docs/HISTORY.md`: 1218
- `errors/errors.go`: 292, 301, 305, 312, 2388, 2458, 2494
- `interp/gym.go`: 118, 191, 268, 694, 770
- `interp/identity.go`: 11
- `interp/interp.go`: 100
- `interp/program.go`: 405
- `interp/value.go`: 344, 370
- `syntax/ast.go`: 90, 153, 164, 174, 416, 420, 493, 496, 1031
- `syntax/base.go`: 133, 220, 414, 479, 858
- `syntax/body.go`: 303, 2011
- `syntax/parse.go`: 456, 716, 746, 1188, 1627
- `syntax/parse_test.go`: 936

#### `M36b`

In-repo: [docs/GRAMMAR.md § M36b scoped authority, the blanket, and CSRF-by-type](GRAMMAR.md#m36b-scoped-authority-the-blanket-and-csrf-by-type)

Cited at:

- `check/check.go`: 95, 296, 322, 459, 804, 1915, 2748, 2925, 3145
- `check/identity.go`: 40
- `check/obligations.go`: 59, 86
- `check/project.go`: 40, 695
- `check/scope.go`: 22, 1110, 1260
- `check/scope_test.go`: 116, 144, 228
- `check/summary.go`: 108, 153
- `check/typename.go`: 171, 260, 299, 346
- `cmd/belay/main_test.go`: 1118
- `cmd/belay/run_test.go`: 41
- `construct/interfaces.go`: 471, 488
- `construct/scope.go`: 9
- `docs/DIAGNOSTICS.md`: 1886, 1970
- `docs/GRAMMAR.md`: 3317, 3327, 3346, 3354, 3363, 3374, 3384, 3385, 3484, 3486, 4843, 5361
- `docs/HISTORY.md`: 1153, 1164-1175, 1209, 1498, 3212
- `errors/errors.go`: 305, 312, 2436, 2459, 2495
- `interp/gym.go`: 127, 194, 268, 537
- `interp/interp.go`: 1566
- `interp/program.go`: 532
- `interp/rowstore.go`: 109
- `interp/scope.go`: 10
- `interp/scope_test.go`: 8
- `interp/scratchdb.go`: 7
- `interp/value.go`: 344, 357, 374
- `syntax/ast.go`: 91, 96, 161, 176
- `syntax/base.go`: 168, 220, 282, 303
- `syntax/parse.go`: 748

#### `M36c`

In-repo: [docs/GRAMMAR.md § M36c the production auth foreign](GRAMMAR.md#m36c-the-production-auth-foreign)

Cited at:

- `check/auth_core_audit_test.go`: 37
- `check/identity.go`: 57, 86
- `check/identity_test.go`: 170
- `cmd/belay/run.go`: 468
- `docs/GRAMMAR.md`: 3473, 4866, 4868
- `docs/HISTORY.md`: 1179, 1221, 1309, 1318-1328, 3426, 3430, 3431, 3435
- `interp/foreign.go`: 356
- `interp/gym.go`: 133
- `interp/identity.go`: 14, 114
- `interp/identity_core.go`: 11
- `interp/value.go`: 390
- `syntax/base.go`: 419

#### `M37`

In-repo: [docs/HISTORY.md § Status: M37 (the audit remediation)](HISTORY.md#status-m37-the-audit-remediation)

Cited at:

- `authcore/authcore_test.go`: 341, 427
- `authcore/evidence.go`: 32, 212
- `authcore/oidc.go`: 73, 152
- `backend/foreign.go`: 20
- `check/audit.go`: 40
- `check/audit_test.go`: 135
- `check/defaults.go`: 38, 46, 51
- `docs/AUTH-AUDIT.md`: 38, 41, 98, 119, 124, 144, 199, 265, 295, 297
- `docs/GRAMMAR.md`: 4973
- `docs/HISTORY.md`: 1363, 1372-1382, 1386, 3258, 3428, 3432, 3433, 3435, 3509, 3635
- `errors/errors.go`: 2065
- `interp/foreign.go`: 96, 228, 293, 506
- `interp/identity_core.go`: 237
- `interp/m37_test.go`: 14, 79, 103

#### `M38`

In-repo: [docs/AUTH-AUDIT.md § Constraints on the Verify boundary (M38)](AUTH-AUDIT.md#constraints-on-the-verify-boundary-m38)

Cited at:

- `authcore/authcore_test.go`: 80, 106, 225
- `cmd/belay/policy_test.go`: 160
- `docs/AUTH-AUDIT.md`: 56, 75, 164, 322
- `docs/GRAMMAR.md`: 5272

#### `M39`

In-repo: [docs/GRAMMAR.md § M39 the policy file (human grants are files, not flags)](GRAMMAR.md#m39-the-policy-file-human-grants-are-files-not-flags)

Cited at:

- `authcore/authcore.go`: 85
- `authcore/authcore_test.go`: 188
- `authcore/evidence.go`: 43
- `check/defaults.go`: 21, 38
- `check/policy.go`: 14
- `cmd/auth-core/main.go`: 83
- `cmd/auth-core/main_test.go`: 13
- `cmd/belay/main.go`: 540, 807, 923
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19, 236
- `cmd/belay/run.go`: 247, 532
- `cmd/belay/run_test.go`: 207, 222, 240
- `docs/DIAGNOSTICS.md`: 1370
- `docs/GRAMMAR.md`: 1719, 1725, 4942, 5229, 5231, 5471, 5700
- `docs/HISTORY.md`: 1391, 1393, 1400-1411, 2908, 3358, 3379, 3510, 3778, 3784
- `errors/errors.go`: 283, 1387

#### `M39b`

In-repo: [docs/GRAMMAR.md § M39 the policy file (human grants are files, not flags)](GRAMMAR.md#m39-the-policy-file-human-grants-are-files-not-flags)

Cited at:

- `docs/GRAMMAR.md`: 4948
- `docs/HISTORY.md`: 2913

#### `M40`

In-repo: [docs/GRAMMAR.md § M40 the trust root is bounded by the repository (final)](GRAMMAR.md#m40-the-trust-root-is-bounded-by-the-repository-final)

Cited at:

- `check/audit.go`: 201, 226
- `check/audit_root_test.go`: 54
- `check/check.go`: 399, 424, 3707
- `check/m40_discharge_test.go`: 10
- `check/m40_scope_decl_test.go`: 10
- `check/m40_scope_spawn_test.go`: 10
- `check/policy.go`: 93, 242
- `check/policy_test.go`: 101
- `check/project.go`: 1404
- `check/scope.go`: 581, 1224, 1285
- `check/vc.go`: 1808
- `check/w40_fixtures_test.go`: 12, 57
- `cmd/belay/build.go`: 155
- `cmd/belay/build_test.go`: 339, 341
- `cmd/belay/m40_discharge_test.go`: 13
- `cmd/belay/policy_test.go`: 53, 113
- `cmd/belay/test.go`: 102
- `cmd/belay/w40_gate_test.go`: 12
- `cmd/belay/wave3_gate_test.go`: 10, 15, 62
- `construct/interfaces.go`: 105, 158, 242, 269, 642
- `docs/GRAMMAR.md`: 2709, 3131, 5285, 5294, 5296, 5343, 5345, 5471
- `docs/HISTORY.md`: 739, 1167, 1404, 1427, 1429, 1445-1458
- `errors/errors.go`: 519, 1392, 2033

#### `M41`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `docs/GRAMMAR.md`: 1704, 1994, 3062
- `docs/HISTORY.md`: 355, 1115

#### `M42`

In-repo: [docs/GRAMMAR.md § M42 the request artifact: authority needs are legible](GRAMMAR.md#m42-the-request-artifact-authority-needs-are-legible)

Cited at:

- `check/check.go`: 82, 517
- `check/defaults.go`: 3
- `check/defaults_test.go`: 12
- `check/grants.go`: 13
- `check/headline.go`: 11
- `check/obligations.go`: 37, 62, 181
- `check/policy.go`: 78, 196
- `cmd/belay/main.go`: 568, 632, 638
- `cmd/belay/main_test.go`: 1218
- `cmd/belay/policy.go`: 21, 48
- `cmd/belay/run.go`: 520
- `cmd/belay/run_test.go`: 239
- `cmd/belay/serve.go`: 828
- `construct/worlds.go`: 27
- `docs/GRAMMAR.md`: 3751, 5422, 5424, 5487, 5551, 5678, 5680, 5724, 5742, 5749
- `docs/HISTORY.md`: 1260, 1536, 1538, 1547-1554, 1562, 1571-1577, 1583, 1593-1600, 1606, 1616-1621, 1623, 3381, 3512, 3522, 3526, 3531
- `errors/errors.go`: 1440, 1493

#### `M43`

In-repo: [docs/GRAMMAR.md § M43 the ledger is structural and the verdict is content-bound](GRAMMAR.md#m43-the-ledger-is-structural-and-the-verdict-is-content-bound)

Cited at:

- `cmd/belay/main.go`: 851, 951
- `docs/DIAGNOSTICS.md`: 2292
- `docs/GRAMMAR.md`: 1750, 5649, 5651, 5656, 5795
- `docs/HISTORY.md`: 1628, 1630, 1635-1640
- `errors/errors.go`: 316, 1423
- `telemetry/telemetry_test.go`: 10

#### `M44`

In-repo: [docs/GRAMMAR.md § Status: M44 (telemetry — the tool that checks everything sends nothing)](GRAMMAR.md#status-m44-telemetry--the-tool-that-checks-everything-sends-nothing)

Cited at:

- `cmd/belay/main.go`: 162
- `cmd/belay/new.go`: 37
- `cmd/belay/run.go`: 127
- `cmd/belay/serve.go`: 144, 1032
- `cmd/belay/shim_test.go`: 15
- `docs/GRAMMAR.md`: 4, 5128, 5751, 5753, 5816
- `docs/HISTORY.md`: 40, 1642, 1644, 1650-1657, 3364, 3365, 3367, 3369, 3372, 3373
- `telemetry/telemetry.go`: 1

### Typed foreign seam (TF)

#### `TF-1`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `check/audit.go`: 383
- `check/check.go`: 362
- `check/contractclaim.go`: 34, 136
- `check/z3.go`: 40
- `cmd/belay/refs.go`: 363
- `docs/DATA-PLANE-AUDIT.md`: 45
- `docs/GRAMMAR.md`: 1893
- `syntax/ast.go`: 127
- `syntax/parse.go`: 558

#### `TF-2`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `check/check.go`: 109, 470
- `check/construct.go`: 589
- `check/project.go`: 247
- `check/runloop.go`: 436
- `construct/taint.go`: 328
- `docs/GRAMMAR.md`: 1904
- `docs/SKILLS.md`: 161
- `interp/foreign.go`: 703
- `interp/foreign_shape_test.go`: 10
- `interp/interp.go`: 1514
- `syntax/ast.go`: 132
- `syntax/parse.go`: 552

#### `TF-3`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `cmd/belay/foreign_conformance_test.go`: 13
- `docs/DATA-PLANE-AUDIT.md`: 45

#### `TF-4`

In-repo: [docs/GRAMMAR.md § NT-1: Decimal<scale> — exact fixed point, type-level scale](GRAMMAR.md#nt-1-decimalscale--exact-fixed-point-type-level-scale)

Cited at:

- `check/bodydecl.go`: 118
- `docs/GRAMMAR.md`: 1911, 4230
- `docs/TOUR.md`: 49, 89
- `interp/decimal_capture_test.go`: 12, 47, 79
- `interp/foreign.go`: 797
- `interp/interp.go`: 1514
- `interp/net.go`: 116
- `interp/route.go`: 505

### Net capability (NET)

#### `NET-1`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 157
- `backend/net_build_test.go`: 3
- `check/check.go`: 2757, 2932, 2937, 3154
- `check/net.go`: 3
- `check/net_test.go`: 3
- `cmd/belay/net_decode_hook_test.go`: 3
- `cmd/belay/serve.go`: 1555
- `construct/hosts_test.go`: 9
- `construct/interfaces.go`: 74, 78, 1010
- `docs/GRAMMAR.md`: 5141, 5156, 5174, 5181, 5190, 5227
- `docs/SKILLS.md`: 251
- `fmt/net_hosts_test.go`: 5
- `interp/gym.go`: 800, 802
- `interp/interp.go`: 47, 55, 1574, 1582
- `interp/interp_test.go`: 299
- `interp/net.go`: 3, 28, 118
- `interp/net_decode_test.go`: 3
- `interp/net_test.go`: 3
- `syntax/ast.go`: 478, 485
- `syntax/base.go`: 152, 519
- `syntax/net_base_test.go`: 5
- `syntax/net_hosts_test.go`: 8
- `syntax/parse.go`: 1635, 1677

#### `NET-2`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 158, 163, 860, 1413, 1532, 2271
- `backend/net_build_test.go`: 4, 41
- `backend/net_evidence_test.go`: 3
- `backend/net_lower_test.go`: 3, 196, 198, 224
- `check/net_audit_test.go`: 3
- `cmd/belay-net/main.go`: 1
- `docs/GRAMMAR.md`: 5145, 5177, 5191, 5195, 5227
- `interp/gym.go`: 159
- `interp/interp_test.go`: 300
- `interp/net.go`: 6, 150
- `interp/net_harness_test.go`: 3

#### `NET-3`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `.redteam/p12/goprobe/pack_test.go`: 8
- `check/net_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5219
- `interp/net_pack_test.go`: 3

#### `NET-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/gym.go`: 698
- `interp/net_test.go`: 85

### Auth pack (AP)

#### `AP-1`

In-repo: [docs/GRAMMAR.md § The kernel session store (AP-1)](GRAMMAR.md#the-kernel-session-store-ap-1)

Cited at:

- `backend/asan_session_test.go`: 3
- `docs/GRAMMAR.md`: 5011, 5042, 6798
- `interp/gym.go`: 127
- `interp/identity.go`: 360
- `interp/session_ap1_test.go`: 32, 59, 75, 89, 107, 117, 130
- `interp/value.go`: 381

#### `AP-2`

In-repo: [docs/GRAMMAR.md § The named limitation — CLOSED (AP-2)](GRAMMAR.md#the-named-limitation--closed-ap-2)

Cited at:

- `authcore/evidence.go`: 106, 128
- `authcore/verify_principal_test.go`: 5
- `backend/asan_test.go`: 86
- `backend/identity_login_test.go`: 3
- `backend/serve_parity_test.go`: 11
- `backend/verify_parity_test.go`: 3
- `cmd/auth-core/main.go`: 111
- `docs/GRAMMAR.md`: 3391, 3394, 3406, 5046, 6773, 6782, 6821
- `docs/HISTORY.md`: 2156
- `docs/SKILLS.md`: 224
- `interp/authcore_mint_test.go`: 5
- `interp/identity.go`: 131, 230, 304, 308
- `interp/identity_core.go`: 59
- `interp/login_principal_test.go`: 8
- `interp/verify_test.go`: 8
- `syntax/base.go`: 425, 434

#### `AP-3`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `backend/identity_ap3_test.go`: 3
- `backend/route_emit.go`: 106
- `docs/GRAMMAR.md`: 5046, 5050, 5052, 6809, 6811
- `interp/ap3_test.go`: 8
- `interp/freshness.go`: 3
- `interp/identity.go`: 179, 190
- `interp/identity_core.go`: 178
- `interp/route.go`: 97, 888
- `syntax/base.go`: 465
- `syntax/conditions.go`: 86

#### `AP-4`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `check/belay_auth_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5086, 5112
- `interp/belay_auth_pack_test.go`: 3

### Scaffolder (SC)

#### `SC-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 3
- `cmd/belay/new_test.go`: 3
- `docs/GRAMMAR.md`: 5121
- `docs/SKILLS.md`: 232

### Map record keys (RK)

#### `RK-1`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `check/check.go`: 2143
- `check/record_keys_test.go`: 10, 39, 65
- `check/typename.go`: 189
- `docs/GRAMMAR.md`: 742
- `interp/collections.go`: 414, 515, 555
- `interp/record_key_test.go`: 5, 30

### Iteration arc (IT)

#### `IT-1`

In-repo: [docs/GRAMMAR.md § IT-1 the collection loop (the default iteration shape)](GRAMMAR.md#it-1-the-collection-loop-the-default-iteration-shape)

Cited at:

- `backend/collections.go`: 55
- `backend/loop_test.go`: 16
- `check/check.go`: 973
- `check/loop_test.go`: 10, 128, 130
- `docs/DIAGNOSTICS.md`: 794, 841
- `docs/GRAMMAR.md`: 5825, 6076
- `docs/HISTORY.md`: 1757, 1813, 2856
- `errors/errors.go`: 349, 356, 911, 924
- `interp/interp.go`: 332
- `interp/loop_test.go`: 79
- `syntax/ast.go`: 918, 924
- `syntax/body.go`: 710, 711
- `syntax/parse.go`: 49

#### `IT-2`

In-repo: [docs/GRAMMAR.md § IT-2 the counted loop's bound (at_most is the contract)](GRAMMAR.md#it-2-the-counted-loops-bound-at_most-is-the-contract)

Cited at:

- `backend/collections.go`: 60, 88
- `backend/loop_test.go`: 124
- `check/check.go`: 980, 1009, 1089
- `check/loop_test.go`: 129, 158
- `check/project.go`: 1047
- `check/proof.go`: 121, 244
- `check/summary.go`: 117, 128
- `docs/DIAGNOSTICS.md`: 863
- `docs/GRAMMAR.md`: 5836, 6077
- `docs/HISTORY.md`: 1755, 1758, 1766-1772, 1813, 2856
- `errors/errors.go`: 362, 941, 956, 972
- `interp/interp.go`: 340, 365, 380
- `interp/loop_test.go`: 80, 184
- `syntax/ast.go`: 919, 927
- `syntax/body.go`: 712, 716

#### `IT-3`

In-repo: [docs/GRAMMAR.md § IT-3 the aggregate verbs (count and its siblings)](GRAMMAR.md#it-3-the-aggregate-verbs-count-and-its-siblings)

Cited at:

- `builtins/builtins.go`: 116
- `check/aggregate_test.go`: 10
- `check/check.go`: 99, 463, 4169
- `check/scope.go`: 491, 504, 522, 681, 687, 879, 890
- `cmd/belay-db/aggregate_test.go`: 8
- `cmd/belay-db/main.go`: 148, 166, 808
- `construct/scope.go`: 64
- `docs/DIAGNOSTICS.md`: 108
- `docs/GRAMMAR.md`: 4434, 5880, 5907, 5959, 6078
- `docs/HISTORY.md`: 1774, 1776, 1783-1793, 1814, 1817, 2869
- `errors/errors.go`: 369, 2399, 2409
- `interp/aggregate_test.go`: 10, 72
- `interp/collections.go`: 266
- `interp/dbcore.go`: 138, 158, 506
- `interp/gym.go`: 1035, 1054
- `interp/program.go`: 63
- `interp/rowstore.go`: 83
- `interp/scope.go`: 86, 101
- `interp/scratchdb.go`: 227
- `syntax/ast.go`: 229

#### `IT-4`

In-repo: [docs/GRAMMAR.md § IT-4 the iteration arc's honesty pass (the bounded forms are the tested truth)](GRAMMAR.md#it-4-the-iteration-arcs-honesty-pass-the-bounded-forms-are-the-tested-truth)

Cited at:

- `docs/GRAMMAR.md`: 6050, 6052, 6079
- `docs/HISTORY.md`: 1794, 1796, 1798, 1804-1809, 1811, 1814

#### `IT-5`

In-repo: [docs/GRAMMAR.md § IT-5 the runloop](GRAMMAR.md#it-5-the-runloop)

Cited at:

- `backend/runloop_test.go`: 67
- `backend/scheduler_test.go`: 9
- `check/runloop.go`: 16, 153
- `check/runloop_test.go`: 113
- `check/runlooplaw.go`: 11
- `cmd/belay/serve.go`: 1107
- `docs/GRAMMAR.md`: 6080, 6091, 6094, 6752
- `docs/HISTORY.md`: 1810, 1814, 1819, 1821, 1832, 1833
- `docs/SKILLS.md`: 377
- `docs/TOUR.md`: 32, 58
- `interp/loopinbox.go`: 48, 61
- `interp/runloop.go`: 19, 57, 62, 159, 176, 316, 362, 400, 407, 468, 493
- `interp/runloop_test.go`: 297, 321
- `interp/sched.go`: 204

### Multi-file project (MF)

#### `MF-1`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `docs/GRAMMAR.md`: 1341, 1356, 1368, 1416, 1474
- `docs/HISTORY.md`: 2183, 2233

#### `MF-2`

In-repo: [docs/HISTORY.md § Status: MF (the multi-file arc — one construct, three consumers)](HISTORY.md#status-mf-the-multi-file-arc--one-construct-three-consumers)

Cited at:

- `check/check.go`: 3646
- `check/spawn_test.go`: 246
- `cmd/belay/multifile_test.go`: 17
- `cmd/belay/test.go`: 158
- `docs/GRAMMAR.md`: 1368, 1416, 1475
- `docs/HISTORY.md`: 2191, 2234
- `interp/program_construct_test.go`: 12

#### `MF-3`

In-repo: [docs/GRAMMAR.md § MF-3 — multi-file execution and the one translation unit](GRAMMAR.md#mf-3--multi-file-execution-and-the-one-translation-unit)

Cited at:

- `backend/differential_test.go`: 61, 122, 392
- `backend/emit_test.go`: 855
- `construct/digest.go`: 26
- `construct/digest_test.go`: 5
- `construct/load.go`: 19
- `docs/GRAMMAR.md`: 1365, 1367, 1369, 1417, 1476
- `docs/HISTORY.md`: 2195, 2198, 2208-2215, 2235

#### `MF-4`

In-repo: [docs/GRAMMAR.md § The multi-file project format (MF-4)](GRAMMAR.md#the-multi-file-project-format-mf-4)

Cited at:

- `cmd/belay/test.go`: 361
- `docs/GRAMMAR.md`: 1356, 1413, 1418, 1477, 2700
- `docs/HISTORY.md`: 2217, 2236

### Deployment transport (RUN)

#### `RUN-1`

In-repo: [docs/GRAMMAR.md § RUN-1: route execution (no sockets)](GRAMMAR.md#run-1-route-execution-no-sockets)

Cited at:

- `backend/emit.go`: 26
- `check/scope.go`: 988, 1119
- `cmd/belay/run.go`: 560
- `cmd/belay/run_route_test.go`: 8, 92
- `cmd/belay/serve.go`: 9, 1666
- `cmd/belay/serve_test.go`: 22
- `docs/GRAMMAR.md`: 4, 3586, 3713, 3765
- `docs/HISTORY.md`: 40, 1223, 1254, 2493, 3178, 3382, 3384, 3452, 3565, 3583, 3585, 3863
- `interp/route.go`: 12, 39, 48
- `syntax/ast.go`: 100

#### `RUN-2`

In-repo: [docs/GRAMMAR.md § RUN-2: the HTTP listener (deployment transport)](GRAMMAR.md#run-2-the-http-listener-deployment-transport)

Cited at:

- `backend/emit.go`: 26
- `check/defaults.go`: 30
- `check/defaults_test.go`: 82
- `cmd/belay/main.go`: 12
- `cmd/belay/run.go`: 794
- `cmd/belay/run_route_test.go`: 181
- `cmd/belay/serve.go`: 3, 378, 465
- `cmd/belay/serve_test.go`: 21
- `docs/GRAMMAR.md`: 1721, 3662, 3667, 3669, 5249, 5700
- `docs/HISTORY.md`: 1240, 1242, 1406, 3173, 3386, 3390, 3587, 3865
- `interp/identity.go`: 330
- `interp/route.go`: 32, 54, 113, 155, 199, 644
- `interp/route_auth_test.go`: 8

#### `RUN-3`

In-repo: [docs/GRAMMAR.md § RUN-3: real data (the RowStore seam + belay-db)](GRAMMAR.md#run-3-real-data-the-rowstore-seam--belay-db)

Cited at:

- `cmd/belay-db/main.go`: 2, 50
- `cmd/belay/run.go`: 371, 479, 500
- `docs/GRAMMAR.md`: 1737, 3765, 4320, 4322, 4449
- `docs/HISTORY.md`: 1262, 1264, 1291, 2494, 3167, 3395, 3398, 3401, 3595, 3597, 3599, 3867
- `errors/errors.go`: 1016
- `interp/dbcore.go`: 3
- `interp/dbpath.go`: 3
- `interp/dbpath_test.go`: 8
- `interp/gym.go`: 32
- `interp/osconfine_linux.go`: 314
- `interp/rowstore.go`: 3

#### `RUN-4`

In-repo: [docs/GRAMMAR.md § RUN-4: confinement + consent (serve reads real data under self-Landlock)](GRAMMAR.md#run-4-confinement--consent-serve-reads-real-data-under-self-landlock)

Cited at:

- `backend/emit.go`: 26
- `cmd/belay/serve.go`: 121, 326, 465, 554
- `cmd/belay/serve_db_test.go`: 15, 54
- `docs/DEPLOY.md`: 178
- `docs/GRAMMAR.md`: 3, 4, 3766, 3768, 4439, 4444, 4447, 4449
- `docs/HISTORY.md`: 40, 1262, 1287, 1289, 1291, 3175, 3388, 3392, 3394, 3613, 3615, 3618, 3620, 3621, 3624, 3866, 3867
- `interp/selfconfine.go`: 3
- `interp/selfconfine_linux.go`: 5
- `interp/selfconfine_linux_test.go`: 5
- `interp/selfconfine_other.go`: 5
- `interp/selfconfine_probe_test.go`: 3

#### `RUN-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/multifile_test.go`: 359
- `cmd/belay/serve_project_db_test.go`: 14, 29

### Trace pins (TP)

#### `TP-1`

In-repo: [docs/GRAMMAR.md § The pinned replay record (TP-1)](GRAMMAR.md#the-pinned-replay-record-tp-1)

Cited at:

- `backend/runloop_test.go`: 162
- `check/check.go`: 112, 476, 485
- `check/project.go`: 257
- `check/runloop.go`: 252, 262, 447
- `check/testutil_test.go`: 130
- `cmd/belay/pin.go`: 25
- `docs/GRAMMAR.md`: 6204, 6246
- `docs/TOUR.md`: 58, 97
- `interp/runloop.go`: 81
- `syntax/runloop_test.go`: 167

#### `TP-2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/runloop.go`: 270
- `check/testutil_test.go`: 131
- `cmd/belay/main_test.go`: 56, 181
- `cmd/belay/pin.go`: 26, 103, 162
- `docs/GRAMMAR.md`: 6246
- `interp/lawstate.go`: 10
- `interp/program.go`: 266
- `interp/runloop.go`: 82

#### `TP-3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_minmax_test.go`: 3, 7
- `backend/runloop.go`: 246, 359
- `backend/runloop_test.go`: 303
- `cmd/belay/build.go`: 217
- `cmd/belay/pin_build_test.go`: 11

### Trust arc (TR)

#### `TR-1`

In-repo: [docs/GRAMMAR.md § TR-1: the trust arc opens (document-and-confine)](GRAMMAR.md#tr-1-the-trust-arc-opens-document-and-confine)

Cited at:

- `check/grants.go`: 222
- `check/grants_signed_test.go`: 288
- `cmd/belay/m42_grant_test.go`: 39
- `docs/DATA-PLANE-AUDIT.md`: 213, 241
- `docs/GRAMMAR.md`: 4422, 4509, 4640, 4742, 5560
- `docs/HISTORY.md`: 1659, 1661, 1667-1672, 1726

#### `TR-2`

In-repo: [docs/GRAMMAR.md § TR-2: the signing primitive (canonical claims + HMAC-SHA256)](GRAMMAR.md#tr-2-the-signing-primitive-canonical-claims--hmac-sha256)

Cited at:

- `authcore/claim.go`: 3
- `authcore/signkey.go`: 3
- `check/grants.go`: 79
- `cmd/belay/datatier.go`: 6, 284
- `docs/DATA-PLANE-AUDIT.md`: 173, 186, 298
- `docs/DIAGNOSTICS.md`: 171, 815
- `docs/GRAMMAR.md`: 4512, 4568, 4570, 4636, 4645, 4654, 4676, 4714, 5640, 5643
- `docs/HISTORY.md`: 1600, 1663, 1673, 1675, 1677, 1684-1690, 1706, 1712
- `errors/errors.go`: 323, 330, 1552, 1570
- `interp/dbcore.go`: 685
- `pack/manifest.go`: 369
- `pack/pack.go`: 36

#### `TR-3`

In-repo: [docs/GRAMMAR.md § TR-3: the attested scope (wire v2)](GRAMMAR.md#tr-3-the-attested-scope-wire-v2)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 20, 81
- `cmd/belay-db/main.go`: 117, 284
- `cmd/belay-db/main_test.go`: 492
- `cmd/belay/datatier.go`: 3
- `cmd/belay/run.go`: 282
- `cmd/belay/serve.go`: 484, 688
- `docs/DATA-PLANE-AUDIT.md`: 9, 83, 100, 168, 234, 276, 298, 302
- `docs/GRAMMAR.md`: 4067, 4424, 4512, 4540, 4548, 4566, 4572, 4637, 4643, 4645, 4717
- `docs/HISTORY.md`: 1663, 1671, 1673, 1680, 1691, 1693, 1695, 1701-1708, 1932
- `errors/errors.go`: 1452
- `interp/dbcore.go`: 43, 107, 227
- `interp/gym.go`: 40, 404
- `interp/time_test.go`: 85
- `syntax/base.go`: 402

#### `TR-4`

In-repo: [docs/GRAMMAR.md § TR-4: the signed grant (BELAY_GRANTS v2)](GRAMMAR.md#tr-4-the-signed-grant-belay_grants-v2)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 18
- `cmd/belay/datatier_test.go`: 106
- `cmd/belay/main.go`: 559, 826
- `cmd/belay/policy.go`: 72
- `cmd/belay/run.go`: 282
- `cmd/belay/serve.go`: 484
- `docs/DATA-PLANE-AUDIT.md`: 13, 197, 300, 308
- `docs/GRAMMAR.md`: 4424, 4573, 4687, 4695, 4697, 5560, 5562, 5640
- `docs/HISTORY.md`: 1593, 1600, 1680, 1691, 1707, 1710, 1712, 1721-1729
- `errors/errors.go`: 1451, 1470

#### `TR-5`

In-repo: [docs/DATA-PLANE-AUDIT.md § TR-5 status: the deployment matrix and the honesty pass](DATA-PLANE-AUDIT.md#tr-5-status-the-deployment-matrix-and-the-honesty-pass)

Cited at:

- `authcore/signkey.go`: 212
- `check/worlds.go`: 33, 323
- `check/worlds_test.go`: 45
- `cmd/belay/datatier.go`: 128
- `cmd/belay/main.go`: 547, 586, 814
- `cmd/belay/run.go`: 269, 509
- `cmd/belay/serve.go`: 478
- `cmd/belay/test.go`: 675
- `cmd/belay/tr5_test.go`: 3
- `construct/worlds.go`: 23
- `docs/DATA-PLANE-AUDIT.md`: 16, 107, 126, 151, 316, 342
- `docs/DIAGNOSTICS.md`: 395
- `docs/GRAMMAR.md`: 4425, 4536, 4641, 4752, 4754
- `docs/HISTORY.md`: 1706, 1707, 1722, 1724, 1735, 1737, 1747-1752
- `errors/errors.go`: 339, 1451, 1513, 1538
- `fmt/fmt.go`: 420
- `fmt/fmt_test.go`: 667
- `syntax/ast.go`: 531
- `syntax/parse.go`: 1331, 1368, 1448
- `syntax/parse_test.go`: 886

### C backend and memory (C)

#### `C-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_test.go`: 9, 15, 46, 341
- `backend/loop_host_test.go`: 23
- `backend/serve_test.go`: 717
- `docs/GRAMMAR.md`: 6749
- `docs/HISTORY.md`: 2057, 2089, 2092, 2153
- `docs/RC-SOUNDNESS.md`: 225, 249
- `interp/gym.go`: 183, 282

#### `C-2`

In-repo: [docs/GRAMMAR.md § C-2 the memory model (Perceus RC in the codegen)](GRAMMAR.md#c-2-the-memory-model-perceus-rc-in-the-codegen)

Cited at:

- `docs/GRAMMAR.md`: 6613, 6615
- `docs/HISTORY.md`: 2033, 2035, 2095, 2170
- `docs/RC-SOUNDNESS.md`: 1, 236, 238, 302, 310

#### `C-3`

In-repo: [docs/GRAMMAR.md § C-3 the compiled serve tier (a Belay web backend compiled to C)](GRAMMAR.md#c-3-the-compiled-serve-tier-a-belay-web-backend-compiled-to-c)

Cited at:

- `backend/runloop.go`: 16, 403
- `docs/GRAMMAR.md`: 6080, 6728, 6730, 6749
- `docs/HISTORY.md`: 1825, 2099, 2102, 2105, 2153, 2172
- `docs/RC-SOUNDNESS.md`: 96, 273, 315

### Auth findings (F)

#### `F-A`

In-repo: [docs/GRAMMAR.md § The gym tier (deterministic users)](GRAMMAR.md#the-gym-tier-deterministic-users)

Cited at:

- `docs/GRAMMAR.md`: 3425, 3436
- `interp/bind_device_test.go`: 3
- `interp/identity.go`: 26, 418
- `interp/identity_core.go`: 104
- `syntax/base.go`: 444

#### `F-B`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 711
- `check/net_hardening_test.go`: 3, 13, 35

#### `F-C`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/fresh_test.go`: 3
- `check/vocabulary.go`: 113

#### `F-D`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/ap3_test.go`: 146
- `interp/route.go`: 888

#### `F-F`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/gym.go`: 698
- `interp/net_test.go`: 85

#### `F-H`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 124
- `cmd/belay-net/main_test.go`: 136
- `syntax/net_hosts_test.go`: 97
- `syntax/parse.go`: 1598, 1707

#### `F-I`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/net_hardening_test.go`: 3, 56, 70, 82
- `check/scope.go`: 1337, 1348

#### `F-J`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 204
- `cmd/belay-net/main_test.go`: 117

#### `F-K`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 101, 196
- `cmd/belay/new_test.go`: 153

### Design decisions (D)

#### `D-CONFINE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 326

#### `D-DBGRANT`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 554

#### `D-DISPATCH`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/route_emit.go`: 10
- `check/scope.go`: 1242
- `cmd/belay/run.go`: 560
- `docs/GRAMMAR.md`: 3637
- `docs/HISTORY.md`: 1232
- `interp/program.go`: 27
- `interp/route.go`: 30
- `syntax/parse.go`: 2742

#### `D-NET`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/defaults.go`: 31
- `check/defaults_test.go`: 82
- `cmd/belay/serve.go`: 4, 465
- `cmd/belay/serve_test.go`: 395
- `docs/GRAMMAR.md`: 3672, 3681, 3752
- `docs/HISTORY.md`: 1246, 1260
- `interp/selfconfine_other.go`: 7

#### `D-RESP`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/serve_test.go`: 15
- `cmd/belay/run.go`: 793
- `cmd/belay/run_route_test.go`: 35
- `cmd/belay/serve.go`: 1945, 1951
- `cmd/belay/serve_test.go`: 220
- `docs/GRAMMAR.md`: 3643, 3720, 3890, 3911
- `docs/HISTORY.md`: 1238, 1887, 3385, 3587
- `interp/route.go`: 643, 717, 761
- `interp/route_response_test.go`: 5, 49

#### `D-ROUTE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/bodydecl.go`: 12
- `docs/GRAMMAR.md`: 3614, 3737, 3808
- `docs/HISTORY.md`: 3585
- `docs/TOUR.md`: 89
- `errors/errors.go`: 2218
- `interp/route.go`: 16, 54
- `interp/route_auth_test.go`: 111

#### `D-SESS`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/session_runtime_test.go`: 14
- `cmd/belay/serve.go`: 12, 1587
- `cmd/belay/serve_test.go`: 356, 395
- `docs/GRAMMAR.md`: 3686, 3742, 3752, 6747, 6788
- `docs/HISTORY.md`: 1259, 1260, 2129
- `docs/VENDORED.md`: 71
- `interp/identity.go`: 335
- `interp/route_auth_test.go`: 101

#### `D-T-a`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/time_test.go`: 14

#### `D-T-b`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 687
- `docs/GRAMMAR.md`: 4060, 4084
- `docs/HISTORY.md`: 1933
- `interp/gym.go`: 70, 392, 1179
- `interp/time_test.go`: 14
- `syntax/base.go`: 398

#### `D-T-c`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 4086, 4156, 5628
- `docs/HISTORY.md`: 1934, 1945
- `interp/gym.go`: 48, 378, 431

#### `D-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/p7_b4a_test.go`: 64

#### `D-M-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 6545

#### `D-T1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/main.go`: 162
- `cmd/belay/telemetry.go`: 151
- `docs/GRAMMAR.md`: 5753
- `docs/HISTORY.md`: 1645, 3366, 3373
- `telemetry/egress_test.go`: 12

#### `D-V1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/RULES.md`: 65

#### `D-R2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/report_parity_test.go`: 28

#### `D-V2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/contractclaim.go`: 30, 92
- `check/vc.go`: 1900
- `check/z3.go`: 36
- `docs/GRAMMAR.md`: 1811
- `syntax/ast.go`: 640

#### `D-MF-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/test.go`: 158

#### `D-P-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/admission_test.go`: 574
- `construct/load.go`: 567
- `docs/DIAGNOSTICS.md`: 2349
- `errors/errors.go`: 485, 2017
- `pack/manifest.go`: 47

#### `D-M-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `syntax/base.go`: 640

#### `D-MF-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 3646
- `check/spawn_test.go`: 246

#### `D-MF-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/multifile_test.go`: 17

#### `D-P-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/auth_pack_test.go`: 22
- `check/check.go`: 136, 523
- `check/contractclaim.go`: 294
- `check/packlaw_test.go`: 12, 51, 64, 126, 175
- `errors/errors.go`: 1656, 1677, 1700, 1864, 1997
- `pack/resolve.go`: 293

#### `D-M-8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/region.go`: 576
- `docs/MEMORY-AUDIT.md`: 203

#### `D-MF-9`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `construct/digest.go`: 26
- `construct/load.go`: 19

## Defined outside the repository by design

These tokens cite material in the private design record — the distilled
rules, pass and session findings, and design decisions — and have no
in-repository definition by design. They are listed here so a reader knows
the reference is intentional rather than dangling. No private path is
reproduced in this file.

- **Pillars and passes (P):** `P7`, `P8`, `P9`, `P10`, `P11`, `P12`
- **Safety rules and sessions (S):** `S11`
- **Milestones (M):** `M2`, `M3`, `M3.5`, `M4`, `M5`, `M8`
- **Net capability (NET):** `NET-5`
- **Scaffolder (SC):** `SC-1`
- **Deployment transport (RUN):** `RUN-5`
- **Trace pins (TP):** `TP-2`, `TP-3`
- **C backend and memory (C):** `C-1`
- **Auth findings (F):** `F-B`, `F-C`, `F-D`, `F-F`, `F-H`, `F-I`, `F-J`, `F-K`
- **Design decisions (D):** `D-CONFINE`, `D-DBGRANT`, `D-DISPATCH`, `D-NET`, `D-RESP`, `D-ROUTE`, `D-SESS`, `D-T-a`, `D-T-b`, `D-T-c`, `D-1`, `D-M-1`, `D-T1`, `D-V1`, `D-R2`, `D-V2`, `D-MF-4`, `D-P-4`, `D-M-5`, `D-MF-5`, `D-MF-6`, `D-P-6`, `D-M-8`, `D-MF-9`

