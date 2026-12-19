<!-- generated — run `go run ./cmd/belay refs` to regenerate. Do not edit by hand. -->

# Citation references

This file is generated. It indexes every rule, milestone, and design-arc
citation found in Go comment text and `docs/*.md`, so that a token in a
comment resolves to a location a reader can open. It is not a
specification, and it is never hand-edited: change the source and run
`go run ./cmd/belay refs`.

- Distinct citation tokens: **151**
- Citations: **2468** occurrences (Go comments and docs)
- Resolved in-repo: **96** tokens
- Defined outside the repository by design: **55** tokens

## Summary by family

| Family | Tokens | Citations | In-repo |
| --- | ---: | ---: | ---: |
| Pillars and passes (P) | 11 | 147 | 5 |
| Safety rules and sessions (S) | 4 | 69 | 3 |
| Agent-first rules (A) | 2 | 24 | 2 |
| Milestones (M) | 62 | 1474 | 53 |
| Typed foreign seam (TF) | 4 | 37 | 4 |
| Net capability (NET) | 4 | 74 | 3 |
| Auth pack (AP) | 4 | 60 | 4 |
| Scaffolder (SC) | 1 | 4 | 0 |
| Map record keys (RK) | 1 | 11 | 1 |
| Iteration arc (IT) | 5 | 119 | 5 |
| Multi-file project (MF) | 4 | 31 | 3 |
| Deployment transport (RUN) | 5 | 81 | 4 |
| Trace pins (TP) | 3 | 34 | 1 |
| Trust arc (TR) | 5 | 130 | 5 |
| C backend and memory (C) | 3 | 27 | 2 |
| Auth findings (F) | 9 | 33 | 1 |
| Design decisions (D) | 24 | 113 | 0 |
| **Total** | **151** | **2468** | **96** |

## Index

Citations are grouped by family and sorted naturally. A line range is
collapsed only when the cited lines are consecutive.

### Pillars and passes (P)

#### `P1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/check.go`: 1029
- `docs/GRAMMAR.md`: 1683, 5440, 5802
- `docs/RULES.md`: 5, 13

#### `P2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/main.go`: 811
- `cmd/belay/policy_test.go`: 236
- `docs/GRAMMAR.md`: 1683
- `docs/RULES.md`: 17, 53

#### `P3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/m43_ledger_test.go`: 12, 18, 20, 78
- `docs/GRAMMAR.md`: 559, 1684, 1716, 1718, 1730, 5181, 5278, 5617, 5622, 6034
- `docs/RULES.md`: 21, 57, 69
- `syntax/eg2_test.go`: 185

#### `P4`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 11
- `docs/GRAMMAR.md`: 1686, 1705, 5633
- `docs/RULES.md`: 5, 25

#### `P6`

In-repo: [docs/DATA-PLANE-AUDIT.md § P6-B2 mechanics verified and adopted](docs/DATA-PLANE-AUDIT.md#p6-b2-mechanics-verified-and-adopted)

Cited at:

- `authcore/claim.go`: 65
- `cmd/belay-db/main_test.go`: 519
- `cmd/belay/serve.go`: 1412
- `cmd/belay/serve_test.go`: 237, 984, 1016
- `docs/DATA-PLANE-AUDIT.md`: 81, 239
- `docs/GRAMMAR.md`: 4508, 4513, 4547, 4607
- `interp/identity.go`: 350

#### `P7`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/collections.go`: 64
- `backend/loop_test.go`: 161, 200
- `backend/region_element_test.go`: 12
- `check/arena_test.go`: 107, 124
- `check/check.go`: 875, 1218, 3146
- `check/defaults.go`: 75
- `check/region.go`: 209
- `cmd/belay/p7_b4a_test.go`: 16
- `cmd/belay/route_bounds_test.go`: 12
- `cmd/belay/serve.go`: 956
- `cmd/belay/serve_test.go`: 1085
- `docs/GRAMMAR.md`: 3721, 5576
- `interp/arena_test.go`: 55
- `interp/gym.go`: 45, 357, 412
- `interp/interp.go`: 338, 364, 380
- `interp/loop_test.go`: 212, 231
- `interp/route_auth_test.go`: 91
- `interp/route_bounds_test.go`: 10

#### `P8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/emit_test.go`: 803, 856
- `check/admission_test.go`: 409, 448, 536, 595, 624
- `check/check.go`: 2087, 2181
- `cmd/belay/packs.go`: 80
- `cmd/belay/packs_test.go`: 497, 544
- `construct/construct_test.go`: 18, 51, 74, 140, 380
- `construct/load.go`: 108, 256, 313, 476
- `construct/packlaw_scope_test.go`: 12
- `construct/program.go`: 292, 550
- `errors/errors.go`: 464, 1556, 1576, 1589, 1759, 1777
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
- `check/project.go`: 997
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

- `.redteam/p12/goprobe/net_test.go`: 16, 82, 160
- `docs/GRAMMAR.md`: 3411

#### `P12`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/closure_test.go`: 8, 32
- `.redteam/p12/goprobe/interval_test.go`: 8, 32
- `.redteam/p12/goprobe/net_test.go`: 16, 81, 160
- `.redteam/p12/goprobe/pack_test.go`: 8
- `.redteam/p12/goprobe/probe_test.go`: 8, 31, 50
- `.redteam/p12/goprobe/response_test.go`: 10

### Safety rules and sessions (S)

#### `S1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `authcore/authcore.go`: 93
- `authcore/authcore_test.go`: 188
- `authcore/evidence.go`: 43
- `check/interfaces_test.go`: 497
- `check/m34_test.go`: 9
- `check/project.go`: 1202, 1331
- `check/vc.go`: 1812
- `cmd/auth-core/main.go`: 83
- `cmd/belay/m34_test.go`: 10
- `cmd/belay/policy.go`: 148
- `docs/GRAMMAR.md`: 1688, 2472, 2665, 2769, 3141, 4895, 5302
- `docs/RULES.md`: 5, 31, 33, 53

#### `S2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/grants.go`: 106, 222
- `check/grants_scope_test.go`: 10
- `check/interfaces_test.go`: 526
- `check/policy.go`: 14
- `check/project.go`: 1049, 1205
- `check/proof.go`: 1007
- `cmd/belay/m34_test.go`: 43
- `cmd/belay/m42_grant_test.go`: 39
- `cmd/belay/m43_verdict_test.go`: 12
- `cmd/belay/main.go`: 428, 695, 739, 839
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19
- `cmd/belay/run.go`: 246, 505
- `cmd/belay/run_test.go`: 221
- `docs/GRAMMAR.md`: 1688, 1696, 1971, 2416, 2552, 2670, 3097, 4499, 4865, 5303, 5605
- `docs/RULES.md`: 35, 51, 72
- `errors/errors.go`: 280, 313, 1338, 1374

#### `S3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/interfaces_test.go`: 544
- `construct/construct_test.go`: 196
- `docs/GRAMMAR.md`: 1692
- `docs/RULES.md`: 5, 39, 72

#### `S11`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/namedarg_test.go`: 80
- `construct/namedarg.go`: 30
- `errors/errors.go`: 2261

### Agent-first rules (A)

#### `A1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `authcore/authcore.go`: 93
- `authcore/evidence.go`: 43
- `check/loop_test.go`: 160
- `cmd/auth-core/main.go`: 83
- `cmd/belay/policy.go`: 148
- `cmd/belay/run_route_test.go`: 146
- `docs/DATA-PLANE-AUDIT.md`: 325
- `docs/GRAMMAR.md`: 1693, 4581
- `docs/RULES.md`: 5, 45
- `errors/errors.go`: 894, 1467, 1505

#### `A2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](docs/GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 10
- `cmd/belay/m44_telemetry_test.go`: 83
- `docs/GRAMMAR.md`: 1694, 4005, 4890, 5633, 5751
- `docs/RULES.md`: 5, 49
- `telemetry/telemetry.go`: 21

### Milestones (M)

#### `M1`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](docs/GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `docs/GRAMMAR.md`: 1538, 1838, 1842, 1848, 1851, 1856, 1860, 1863, 1866, 1897, 1901, 1903, 1912, 1920, 1923
- `interp/arena_test.go`: 138
- `syntax/ast.go`: 110, 636, 656
- `syntax/parse.go`: 510, 2034
- `syntax/tok.go`: 2

#### `M2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/interval_test.go`: 32
- `check/check.go`: 1819, 1822, 2133, 2398, 2464, 2827
- `check/check_test.go`: 286, 319, 355, 567
- `check/construct.go`: 462
- `check/env.go`: 51
- `check/proof.go`: 158
- `check/proof_test.go`: 187
- `check/summary.go`: 4, 15
- `check/typename.go`: 132
- `check/value_position_test.go`: 112
- `check/vc.go`: 2752
- `check/worlds.go`: 132
- `construct/interfaces.go`: 347, 358, 818
- `docs/GRAMMAR.md`: 369, 372, 538, 1116, 1843, 2174
- `interp/gym.go`: 474
- `interp/interp.go`: 170
- `syntax/ast.go`: 72
- `syntax/parse.go`: 2159

#### `M3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 386
- `check/check_test.go`: 181
- `check/contractclaim.go`: 310
- `check/law_conformance_test.go`: 146
- `check/proof.go`: 92, 453, 500, 550
- `check/selfhost_test.go`: 24, 344
- `check/summary.go`: 17
- `check/vc.go`: 10, 158, 181, 838, 2533
- `cmd/belay/main.go`: 28
- `cmd/belay/run.go`: 110
- `docs/GRAMMAR.md`: 2055, 3267
- `errors/errors.go`: 53
- `syntax/conditions.go`: 66
- `syntax/parse.go`: 380

#### `M3.5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/foreign_test.go`: 155
- `interp/interp.go`: 1474

#### `M4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 157, 2551, 2621
- `check/project.go`: 67, 497
- `check/proof.go`: 844
- `check/summary.go`: 50, 86
- `check/valuecall.go`: 23
- `cmd/belay/run.go`: 463
- `construct/interfaces.go`: 347
- `construct/types.go`: 522
- `docs/GRAMMAR.md`: 44, 308, 1125, 1827, 3266
- `errors/errors.go`: 82, 87

#### `M5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 1857
- `errors/errors.go`: 72
- `interp/program.go`: 55
- `interp/value.go`: 25
- `syntax/ast.go`: 111

#### `M5a`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 2952
- `interp/foreign.go`: 77, 125, 462
- `interp/foreign_test.go`: 265

#### `M5b`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/differential_test.go`: 369
- `backend/emit.go`: 3
- `cmd/belay/new.go`: 33
- `docs/GRAMMAR.md`: 5076

#### `M7`

In-repo: [docs/GRAMMAR.md § M7 body rules (historical; branch forms retired by M9a)](docs/GRAMMAR.md#m7-body-rules-historical-branch-forms-retired-by-m9a)

Cited at:

- `check/check.go`: 1888, 1990
- `docs/GRAMMAR.md`: 19, 179, 201, 204, 302, 371, 641, 782, 1843
- `fmt/fmt_test.go`: 327
- `interp/collections.go`: 62
- `syntax/ast.go`: 867, 1128, 1164
- `syntax/body_test.go`: 155

#### `M7.1`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](docs/GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `docs/GRAMMAR.md`: 304, 329, 333, 3250, 3252, 3277
- `syntax/ops.go`: 6

#### `M7.2`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](docs/GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `check/check_test.go`: 409
- `check/vc.go`: 1243
- `check/vc_test.go`: 188
- `docs/GRAMMAR.md`: 304, 3271
- `syntax/ops.go`: 39

#### `M8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 31, 637
- `check/construct.go`: 455
- `check/taint_test.go`: 12
- `check/vc.go`: 1944
- `construct/taint.go`: 12
- `docs/GRAMMAR.md`: 309, 3208, 3240, 3266
- `interp/records_test.go`: 190

#### `M9`

In-repo: [docs/GRAMMAR.md § M9a body grammar](docs/GRAMMAR.md#m9a-body-grammar)

Cited at:

- `migrate/migrate.go`: 1
- `syntax/ast.go`: 936, 1051
- `syntax/body.go`: 14, 1401
- `syntax/conditions.go`: 38

#### `M9a`

In-repo: [docs/GRAMMAR.md § M9a body grammar](docs/GRAMMAR.md#m9a-body-grammar)

Cited at:

- `check/value_position_test.go`: 11
- `check/valuecall.go`: 15
- `check/vc_test.go`: 257
- `check/z3_test.go`: 143
- `docs/GRAMMAR.md`: 215, 228, 259, 302, 306, 329, 333, 936, 2132, 2981, 3272
- `interp/valuecall_test.go`: 7
- `syntax/body_test.go`: 480
- `syntax/conditions.go`: 3
- `syntax/ops.go`: 13

#### `M9b`

In-repo: [docs/GRAMMAR.md § M9b dispatch and migration](docs/GRAMMAR.md#m9b-dispatch-and-migration)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279, 299
- `docs/GRAMMAR.md`: 267, 409, 3272

#### `M10`

In-repo: [docs/GRAMMAR.md § M10 strings and builtin methods](docs/GRAMMAR.md#m10-strings-and-builtin-methods)

Cited at:

- `builtins/builtins.go`: 2
- `check/bitblast_test.go`: 224
- `check/check.go`: 1488, 2463
- `check/check_test.go`: 564
- `check/selfhost_test.go`: 39
- `check/vc.go`: 162, 591
- `docs/GRAMMAR.md`: 20, 36, 191, 497, 527, 559, 926, 1004, 1005, 3273
- `interp/interp_test.go`: 885
- `interp/strmethods.go`: 11
- `interp/value.go`: 694
- `syntax/ops.go`: 43

#### `M11`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/selfhost_test.go`: 16, 32, 203
- `check/vc.go`: 80
- `check/z3.go`: 128

#### `M12`

In-repo: [docs/GRAMMAR.md § M12 law claim terms](docs/GRAMMAR.md#m12-law-claim-terms)

Cited at:

- `check/bitblast_test.go`: 224
- `check/proof.go`: 79, 452, 553, 633
- `check/vc.go`: 181, 1066, 1085
- `check/vc_test.go`: 358
- `check/z3_test.go`: 173
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 22, 95, 559, 565, 606, 1636, 2125
- `fmt/fmt.go`: 515
- `syntax/ast.go`: 828, 836
- `syntax/lex.go`: 32
- `syntax/parse.go`: 636
- `syntax/parse_test.go`: 546

#### `M13`

In-repo: [docs/GRAMMAR.md § Operator precedence (pinned)](docs/GRAMMAR.md#operator-precedence-pinned)

Cited at:

- `check/bitblast_test.go`: 10, 76
- `check/proof.go`: 95
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 24, 95, 599, 1568, 1576, 3212, 3273, 3277
- `interp/aggregate_test.go`: 37
- `syntax/conditions.go`: 40
- `syntax/ops.go`: 47

#### `M14`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](docs/GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `check/bitblast_test.go`: 234
- `check/check.go`: 2100
- `docs/GRAMMAR.md`: 3273
- `docs/TOUR.md`: 74

#### `M14a`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](docs/GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 267, 289
- `check/check.go`: 51, 2144, 2437
- `check/dispatch.go`: 130
- `check/fieldclaim.go`: 11
- `check/summary.go`: 63, 100
- `check/types_test.go`: 29
- `construct/decltypes.go`: 10
- `docs/GRAMMAR.md`: 309, 415, 422, 2981, 3151, 3253
- `errors/errors.go`: 206
- `migrate/migrate.go`: 549
- `syntax/ast.go`: 177, 336, 1025

#### `M14b`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](docs/GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `backend/emit.go`: 1555
- `backend/records.go`: 12
- `check/check.go`: 2453
- `check/construct.go`: 150
- `check/summary.go`: 63
- `check/types_test.go`: 268
- `construct/dispatch.go`: 98
- `docs/GRAMMAR.md`: 3195, 3242
- `errors/errors.go`: 206
- `interp/interp.go`: 788, 1381
- `interp/outcome.go`: 10
- `interp/records.go`: 11
- `interp/types.go`: 9
- `interp/value.go`: 231, 240

#### `M15`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](docs/GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `backend/collections.go`: 10
- `builtins/builtins.go`: 2, 15
- `check/check.go`: 1864
- `check/collections_test.go`: 10
- `check/construct.go`: 439
- `check/result_test.go`: 73
- `construct/taint.go`: 146
- `docs/GRAMMAR.md`: 26, 242, 527, 624, 809, 832, 1005, 2126, 3273
- `docs/TOUR.md`: 40
- `interp/collections.go`: 13
- `interp/interp.go`: 1523
- `syntax/ast.go`: 1102

#### `M15.5`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](docs/GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `check/selfhost_test.go`: 32

#### `M16`

In-repo: [docs/GRAMMAR.md § M16 Result and the error philosophy](docs/GRAMMAR.md#m16-result-and-the-error-philosophy)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279
- `backend/emit.go`: 1434
- `builtins/builtins.go`: 36, 99, 124, 179
- `check/check.go`: 693, 2100, 2439
- `check/collections_test.go`: 51, 89
- `check/construct.go`: 326
- `check/project.go`: 470
- `check/result_test.go`: 10, 207, 241
- `construct/decltypes.go`: 110
- `construct/types.go`: 99
- `docs/GRAMMAR.md`: 28, 415, 422, 680, 812, 2165, 2317, 2604, 3168, 3216
- `errors/errors.go`: 216, 1297, 1303
- `interp/collections.go`: 155
- `interp/collections_test.go`: 84
- `interp/fsreal.go`: 24
- `interp/gym.go`: 1293
- `interp/interp.go`: 1302
- `interp/outcome.go`: 3
- `interp/result_test.go`: 10, 91
- `interp/types.go`: 83
- `syntax/ast.go`: 347
- `syntax/base.go`: 3, 24, 85, 217

#### `M17`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](docs/GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/selfhost_test.go`: 105, 351
- `docs/GRAMMAR.md`: 31, 898, 900, 965, 2126
- `migrate/migrate.go`: 72, 143, 190, 212

#### `M17.5`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](docs/GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/selfhost_test.go`: 29, 55, 350

#### `M17a`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](docs/GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/check.go`: 4066
- `docs/GRAMMAR.md`: 900
- `fmt/fmt_test.go`: 404, 460
- `migrate/migrate.go`: 65, 142
- `migrate/migrate_test.go`: 132
- `syntax/ast.go`: 962, 993
- `syntax/body.go`: 466, 1632, 1816, 1834
- `syntax/body_test.go`: 776, 860
- `syntax/lex.go`: 446, 456, 622, 745
- `syntax/lex_test.go`: 408
- `syntax/tok.go`: 336, 365, 370

#### `M17b`

In-repo: [docs/GRAMMAR.md § M17b method surface](docs/GRAMMAR.md#m17b-method-surface)

Cited at:

- `backend/emit.go`: 1325
- `backend/emit_test.go`: 616
- `check/check.go`: 1589, 3865
- `check/check_test.go`: 675, 746
- `check/proof_test.go`: 297
- `check/vc.go`: 1311, 2365
- `docs/GRAMMAR.md`: 528, 529, 671, 901, 934, 958, 970, 1002
- `fmt/fmt_test.go`: 484
- `interp/collections.go`: 206
- `interp/interp.go`: 1681
- `interp/interp_test.go`: 1010, 1037
- `interp/strmethods.go`: 137, 164, 181

#### `M18`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](docs/GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `docs/GRAMMAR.md`: 1314

#### `M18a`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](docs/GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 224
- `check/check.go`: 56, 612, 2823, 2832
- `check/check_test.go`: 283, 319, 337
- `check/construct.go`: 25
- `check/interfaces.go`: 62
- `check/interfaces_test.go`: 572
- `check/project.go`: 470, 495, 1010
- `check/typename.go`: 132
- `check/worlds.go`: 135
- `cmd/belay/main_test.go`: 570
- `construct/interfaces.go`: 12, 474, 813, 917
- `construct/types.go`: 522
- `docs/GRAMMAR.md`: 40, 221, 1048, 1170, 1178, 1510, 1827, 1832, 2181, 2192
- `errors/errors.go`: 226, 2190
- `fmt/fmt_test.go`: 536
- `syntax/ast.go`: 383, 428, 458, 575
- `syntax/base.go`: 288, 300, 321
- `syntax/parse_test.go`: 654
- `syntax/tok.go`: 97, 146

#### `M18b`

In-repo: [docs/GRAMMAR.md § M18b capability worlds](docs/GRAMMAR.md#m18b-capability-worlds)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225
- `check/audit.go`: 15
- `check/check.go`: 2835
- `cmd/belay/main_test.go`: 1042
- `cmd/belay/run.go`: 344
- `docs/GRAMMAR.md`: 45, 72, 221, 1177, 1179, 1180, 1189
- `errors/errors.go`: 230
- `fmt/fmt_test.go`: 604
- `interp/gym.go`: 136, 493
- `interp/program.go`: 74, 118, 379, 591
- `syntax/ast.go`: 492
- `syntax/base.go`: 300, 790
- `syntax/parse.go`: 1307
- `syntax/parse_test.go`: 771
- `syntax/tok.go`: 102, 153

#### `M19`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](docs/GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `backend/emit.go`: 1421, 1668, 1864
- `check/admission.go`: 24
- `check/admission_test.go`: 15
- `check/check.go`: 60, 2070, 2151, 2313, 2427
- `check/summary.go`: 22
- `check/testutil_test.go`: 67
- `check/vc.go`: 2770
- `cmd/belay/main_test.go`: 1470
- `construct/program.go`: 19
- `docs/GRAMMAR.md`: 49, 67-69, 222, 490, 1266, 1330, 1345, 1538, 2063
- `errors/errors.go`: 238, 2446, 2459, 2472, 2484, 2496, 2512, 2529, 2546
- `fmt/fmt.go`: 60
- `interp/interp.go`: 1292, 1369
- `interp/program.go`: 167
- `migrate/migrate.go`: 691
- `migrate/migrate_test.go`: 228, 257
- `syntax/ast.go`: 10, 24, 37
- `syntax/module_test.go`: 12
- `syntax/parse.go`: 59, 185, 232, 250
- `syntax/tok.go`: 104, 155

#### `M20`

In-repo: [docs/GRAMMAR.md § M20 parametric verbs and functions](docs/GRAMMAR.md#m20-parametric-verbs-and-functions)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225, 257, 262, 267, 300
- `backend/emit.go`: 63, 851, 1880
- `backend/emit_test.go`: 85, 141
- `check/baseimpl_test.go`: 12
- `check/check.go`: 26, 526, 531, 552, 737, 1500, 2564, 2725
- `check/check_test.go`: 494
- `check/generics_test.go`: 107
- `check/interfaces.go`: 124, 194
- `check/project.go`: 1044, 1202, 1210, 1232
- `check/proof.go`: 986, 996
- `check/vc.go`: 855, 1872, 2710
- `check/vocabulary.go`: 90
- `cmd/belay/build.go`: 248
- `construct/fnlike.go`: 9
- `construct/interfaces.go`: 97, 238, 620, 837
- `construct/types.go`: 27, 40, 342
- `docs/GRAMMAR.md`: 53, 78, 89, 1462, 1512, 1780, 1782, 2034, 2181, 2185, 2284
- `errors/errors.go`: 746, 758
- `interp/interp.go`: 640
- `interp/program.go`: 16
- `syntax/ast.go`: 569, 637, 842
- `syntax/base.go`: 306, 312, 518, 614, 674, 682
- `syntax/generics_test.go`: 11, 150, 198
- `syntax/lex.go`: 235
- `syntax/parse.go`: 1623, 2032, 2376
- `syntax/tok.go`: 48

#### `M22`

In-repo: [docs/GRAMMAR.md § M22 the soundness arc](docs/GRAMMAR.md#m22-the-soundness-arc)

Cited at:

- `backend/emit.go`: 184
- `backend/missing_data_test.go`: 10
- `check/audit.go`: 16
- `check/audit_test.go`: 42
- `check/bitblast_test.go`: 106, 148, 188
- `check/check.go`: 20, 76, 259, 498, 535, 654, 1612, 1674, 1829, 2692, 2710, 2926
- `check/construct.go`: 457
- `check/contractclaim.go`: 15, 65
- `check/contractclaim_test.go`: 10, 33
- `check/fieldclaim.go`: 131, 451
- `check/project.go`: 42
- `check/taint_regression_test.go`: 10
- `check/types_test.go`: 117
- `check/vc.go`: 730
- `cmd/belay/gate.go`: 18
- `cmd/belay/main_test.go`: 1125
- `docs/GRAMMAR.md`: 58, 1734, 1738, 1834, 1927, 1929, 1996, 2085, 2604, 2750, 5278
- `docs/TOUR.md`: 67, 74
- `interp/fsreal.go`: 24, 390
- `interp/gym.go`: 858, 887, 961
- `interp/interp_test.go`: 100
- `interp/real_fs_test.go`: 91
- `interp/redteam_missing_test.go`: 9
- `syntax/base.go`: 23, 218

#### `M23`

In-repo: [docs/GRAMMAR.md § M23 the tooling arc](docs/GRAMMAR.md#m23-the-tooling-arc)

Cited at:

- `check/check.go`: 68, 541, 1238
- `check/check_test.go`: 142, 772, 818
- `check/contractclaim.go`: 195
- `check/vocabulary.go`: 24, 89
- `docs/GRAMMAR.md`: 60, 2028, 2030, 2085, 2743

#### `M24`

In-repo: [docs/GRAMMAR.md § M24 the cleanup batch](docs/GRAMMAR.md#m24-the-cleanup-batch)

Cited at:

- `check/baseimpl_test.go`: 73
- `check/check.go`: 71, 488
- `check/interfaces.go`: 127
- `check/namedarg.go`: 8
- `check/typename.go`: 11, 74
- `check/valuecall.go`: 29
- `check/worlds_test.go`: 109
- `docs/GRAMMAR.md`: 92, 149, 1099, 1508, 1905, 2083, 2085, 2140, 3259
- `errors/errors.go`: 247, 253
- `syntax/conditions.go`: 31

#### `M25`

In-repo: [docs/GRAMMAR.md § M25 Base condition verbs in value position](docs/GRAMMAR.md#m25-base-condition-verbs-in-value-position)

Cited at:

- `backend/emit.go`: 1213, 1293, 1694
- `check/check.go`: 1818, 2548
- `check/value_position_test.go`: 10, 111, 159
- `check/valuecall.go`: 12, 16
- `docs/GRAMMAR.md`: 297, 298, 2000, 2130, 2132, 2161, 2164, 2168
- `errors/errors.go`: 702
- `interp/interp.go`: 864, 1432
- `interp/valuecall_test.go`: 7, 76

#### `M26`

In-repo: [docs/GRAMMAR.md § M26 the wave-2 fix arc](docs/GRAMMAR.md#m26-the-wave-2-fix-arc)

Cited at:

- `backend/records.go`: 63, 140
- `check/audit.go`: 16, 86
- `check/audit_test.go`: 25, 81
- `check/chan_test.go`: 117
- `check/check.go`: 341, 381, 684, 817, 1280, 2522, 2948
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
- `check/project.go`: 1044, 1047, 1198, 1200, 1214, 1235
- `check/proof.go`: 996, 1005, 1131
- `check/proof_test.go`: 13
- `check/redteam_wave2_test.go`: 10
- `check/typename.go`: 132
- `check/vc.go`: 1202
- `check/worlds_test.go`: 146
- `check/z3_test.go`: 163
- `cmd/belay/main.go`: 658
- `cmd/belay/main_test.go`: 643, 658
- `construct/dispatch.go`: 18
- `construct/interfaces.go`: 474, 616, 916, 918
- `construct/namedarg.go`: 41
- `docs/GRAMMAR.md`: 160, 1109, 1240, 1750, 1753, 1973, 2176, 2178, 2335, 2596, 2734, 2770, 2979, 5278
- `errors/errors.go`: 734, 2001, 2260
- `interp/gym.go`: 473, 496
- `interp/interp_test.go`: 308
- `interp/program.go`: 621
- `interp/records.go`: 37, 164, 351
- `interp/records_test.go`: 215, 240
- `migrate/migrate.go`: 47, 460
- `migrate/migrate_test.go`: 462, 516

#### `M27`

In-repo: [docs/GRAMMAR.md § M27 typed channels](docs/GRAMMAR.md#m27-typed-channels)

Cited at:

- `backend/channels.go`: 5, 21
- `backend/emit.go`: 131
- `check/chan_test.go`: 12, 14, 84, 202, 206
- `check/check.go`: 2897, 3048, 3060, 3073
- `construct/types.go`: 113
- `docs/GRAMMAR.md`: 2238, 2240, 2342, 2351, 2360, 2364, 2373, 2497
- `interp/gym.go`: 81, 1255, 1291
- `interp/outcome.go`: 46
- `interp/value.go`: 274
- `syntax/base.go`: 82, 173, 227, 512, 796
- `syntax/chan_test.go`: 11

#### `M28`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](docs/GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `check/chan_test.go`: 210
- `interp/chan_test.go`: 29

#### `M28a`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](docs/GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `backend/channels.go`: 5, 6, 33
- `backend/emit.go`: 144
- `check/check.go`: 2907, 3208, 3214, 3224
- `construct/types.go`: 160, 164
- `docs/GRAMMAR.md`: 2329, 2356, 2360, 2371, 2373, 2526, 2532, 2698
- `errors/errors.go`: 261
- `interp/chan_test.go`: 82, 88
- `interp/gym.go`: 77, 96, 1252, 1291, 1298, 1472
- `interp/interp.go`: 36, 89
- `interp/sched.go`: 10
- `interp/value.go`: 283
- `syntax/base.go`: 145, 179, 560, 797

#### `M28b`

In-repo: [docs/GRAMMAR.md § M28b real-fs worlds: declared roots](docs/GRAMMAR.md#m28b-real-fs-worlds-declared-roots)

Cited at:

- `backend/channels.go`: 94
- `backend/emit.go`: 183
- `cmd/belay/run.go`: 343
- `cmd/belay/run_test.go`: 181
- `cmd/belay/serve.go`: 518
- `construct/worlds.go`: 26
- `docs/GRAMMAR.md`: 72, 1201, 1216, 1263, 1984, 2376, 2523, 2528, 2530, 2596, 2615, 2910
- `errors/errors.go`: 265, 950
- `fmt/fmt.go`: 388
- `fmt/fmt_test.go`: 626
- `interp/fsreal.go`: 3, 390
- `interp/gym.go`: 74, 856
- `interp/osconfine_other.go`: 6, 75
- `interp/program.go`: 94, 529
- `interp/real_fs_test.go`: 3
- `syntax/ast.go`: 512, 531
- `syntax/parse.go`: 1307, 1341, 1434
- `syntax/parse_test.go`: 817

#### `M29`

In-repo: [docs/GRAMMAR.md § M29 belay test](docs/GRAMMAR.md#m29-belay-test)

Cited at:

- `cmd/belay/test.go`: 20
- `docs/GRAMMAR.md`: 2625, 2627, 2658
- `interp/lawsample.go`: 12

#### `M30`

In-repo: [docs/GRAMMAR.md § M30 the wave-3 fix arc: one gate, three doors](docs/GRAMMAR.md#m30-the-wave-3-fix-arc-one-gate-three-doors)

Cited at:

- `check/audit.go`: 58, 87, 220
- `check/audit_root_test.go`: 31, 131, 158
- `check/check.go`: 88, 340, 3360
- `check/contractclaim.go`: 65, 175, 194
- `check/contractclaim_test.go`: 33
- `check/interfaces.go`: 36
- `check/policy.go`: 236
- `check/project.go`: 649
- `check/summary.go`: 36
- `check/vc.go`: 2796
- `cmd/belay/audit_root_test.go`: 48
- `cmd/belay/build.go`: 95
- `cmd/belay/gate.go`: 12, 17
- `cmd/belay/main_test.go`: 1125
- `cmd/belay/run.go`: 313, 319
- `cmd/belay/test.go`: 50, 81, 227, 331, 356
- `cmd/belay/wave3_gate_test.go`: 10
- `cmd/belay/wave3_sampler_test.go`: 9
- `construct/namedarg.go`: 32, 33
- `docs/GRAMMAR.md`: 2659, 2704, 2718
- `errors/errors.go`: 2036
- `interp/fsreal.go`: 494
- `migrate/migrate.go`: 482, 484
- `migrate/migrate_test.go`: 286, 382, 462

#### `M31`

In-repo: [docs/GRAMMAR.md § M31 the ergonomic slice](docs/GRAMMAR.md#m31-the-ergonomic-slice)

Cited at:

- `backend/emit.go`: 1056
- `backend/emit_test.go`: 637
- `check/check.go`: 833, 1104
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
- `docs/GRAMMAR.md`: 243, 246, 277, 446, 447, 864, 865, 1997, 1998, 2164, 2166, 2168, 2794, 2796, 2801, 2902, 3019
- `errors/errors.go`: 830
- `fmt/fmt_test.go`: 169
- `interp/foreign.go`: 75
- `interp/interp.go`: 319
- `interp/interp_test.go`: 1085
- `syntax/ast.go`: 732, 1080
- `syntax/body.go`: 24, 27, 60, 73, 117, 134, 443, 521, 1180
- `syntax/body_test.go`: 110, 575, 613, 642, 704, 899, 915
- `syntax/tok.go`: 24

#### `M32`

In-repo: [docs/GRAMMAR.md § M32 OS-level confinement: Landlock foreigns and openat2 real fs](docs/GRAMMAR.md#m32-os-level-confinement-landlock-foreigns-and-openat2-real-fs)

Cited at:

- `cmd/belay/main.go`: 131
- `cmd/belay/shim_test.go`: 11
- `docs/GRAMMAR.md`: 1973, 1974, 1984, 2231, 2866, 2868, 2875, 2911, 4421
- `errors/errors.go`: 985
- `interp/foreign.go`: 56, 129
- `interp/fsreal.go`: 31, 42, 397
- `interp/m32_test.go`: 3
- `interp/osconfine_linux.go`: 5
- `interp/osconfine_other.go`: 5
- `interp/real_fs_test.go`: 309, 355
- `interp/sandbox_exec.go`: 3
- `interp/selfconfine.go`: 5
- `interp/selfconfine_linux.go`: 5
- `interp/shim_test.go`: 8

#### `M33`

In-repo: [docs/GRAMMAR.md § M33 the work list and caller-context proofs](docs/GRAMMAR.md#m33-the-work-list-and-caller-context-proofs)

Cited at:

- `backend/emit_test.go`: 497
- `check/check.go`: 516
- `check/construct.go`: 288
- `check/contractclaim.go`: 353
- `check/interfaces.go`: 38
- `check/obligations.go`: 13, 25
- `check/obligations_test.go`: 35
- `check/summary.go`: 103
- `check/types_test.go`: 40, 364, 382, 403
- `cmd/belay/m34_test.go`: 74
- `cmd/belay/m40_discharge_test.go`: 30, 74
- `cmd/belay/main.go`: 547, 558, 594
- `cmd/belay/main_test.go`: 1149, 1170, 1238, 1336, 1363
- `docs/GRAMMAR.md`: 2955, 2957, 3003, 3021, 3046, 3077, 3147, 3190, 5381
- `errors/errors.go`: 499
- `errors/errors_test.go`: 154

#### `M34`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](docs/GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `backend/emit_test.go`: 82, 526
- `check/check.go`: 522, 799, 2670
- `check/construct.go`: 296, 310
- `check/project.go`: 1318, 1367
- `check/summary.go`: 25, 103
- `check/vc.go`: 1796, 2779, 2780
- `cmd/belay/build.go`: 98
- `cmd/belay/gate.go`: 21, 44
- `cmd/belay/m40_discharge_test.go`: 29
- `cmd/belay/main.go`: 233
- `cmd/belay/test.go`: 107
- `docs/GRAMMAR.md`: 1762, 1766, 2692, 3004, 3037, 3048, 3065, 3095, 3106, 3108, 3136, 5247, 5278
- `interp/types.go`: 151

#### `M36`

In-repo: [docs/GRAMMAR.md § M36a identity types](docs/GRAMMAR.md#m36a-identity-types)

Cited at:

- `construct/scope.go`: 111
- `docs/TOUR.md`: 24

#### `M36a`

In-repo: [docs/GRAMMAR.md § M36a identity types](docs/GRAMMAR.md#m36a-identity-types)

Cited at:

- `backend/differential_test.go`: 24
- `backend/missing_data_test.go`: 21
- `check/chan_test.go`: 50
- `check/check.go`: 90, 301, 359, 445, 2402
- `check/interfaces.go`: 32
- `check/project.go`: 406
- `check/proof.go`: 914
- `check/scope.go`: 22
- `check/scope_test.go`: 116
- `check/typename.go`: 248, 259
- `check/worlds.go`: 144
- `cmd/belay/run.go`: 211
- `cmd/belay/run_test.go`: 266
- `construct/interfaces.go`: 24, 83, 431, 465
- `construct/roles.go`: 5
- `docs/GRAMMAR.md`: 2254, 2255, 3285, 3312, 3319, 3336, 3360
- `errors/errors.go`: 289, 298, 302, 309, 2333, 2403, 2439
- `interp/gym.go`: 115, 182, 249, 675, 750
- `interp/identity.go`: 11
- `interp/interp.go`: 100
- `interp/program.go`: 392
- `interp/value.go`: 344, 370
- `syntax/ast.go`: 90, 145, 156, 166, 408, 412, 485, 488, 1009
- `syntax/base.go`: 96, 183, 377, 442, 821
- `syntax/body.go`: 303, 1990
- `syntax/parse.go`: 456, 693, 723, 1165, 1495
- `syntax/parse_test.go`: 905

#### `M36b`

In-repo: [docs/GRAMMAR.md § M36b scoped authority, the blanket, and CSRF-by-type](docs/GRAMMAR.md#m36b-scoped-authority-the-blanket-and-csrf-by-type)

Cited at:

- `check/check.go`: 95, 288, 314, 450, 756, 1742, 2500, 2639, 2859
- `check/identity.go`: 40
- `check/obligations.go`: 59, 86
- `check/project.go`: 40, 682
- `check/scope.go`: 22, 1020, 1170
- `check/scope_test.go`: 116, 144, 228
- `check/summary.go`: 108, 153
- `check/typename.go`: 171, 260, 299, 346
- `cmd/belay/main_test.go`: 1118
- `cmd/belay/run_test.go`: 40
- `construct/interfaces.go`: 471, 488
- `construct/scope.go`: 9
- `docs/GRAMMAR.md`: 3290, 3300, 3319, 3327, 3336, 3347, 3357, 3358, 3457, 3459, 4791, 5309
- `errors/errors.go`: 302, 309, 2381, 2404, 2440
- `interp/gym.go`: 124, 185, 249, 518
- `interp/interp.go`: 1541
- `interp/program.go`: 519
- `interp/rowstore.go`: 100
- `interp/scope.go`: 10
- `interp/scope_test.go`: 8
- `interp/scratchdb.go`: 7
- `interp/value.go`: 344, 357, 374
- `syntax/ast.go`: 91, 96, 153, 168
- `syntax/base.go`: 131, 183, 245, 266
- `syntax/parse.go`: 725

#### `M36c`

In-repo: [docs/GRAMMAR.md § M36c the production auth foreign](docs/GRAMMAR.md#m36c-the-production-auth-foreign)

Cited at:

- `check/auth_core_audit_test.go`: 37
- `check/identity.go`: 57, 86
- `check/identity_test.go`: 170
- `cmd/belay/run.go`: 441
- `docs/GRAMMAR.md`: 3446, 4814, 4816
- `interp/foreign.go`: 356
- `interp/gym.go`: 130
- `interp/identity.go`: 14, 114
- `interp/identity_core.go`: 11
- `interp/value.go`: 390
- `syntax/base.go`: 382

#### `M37`

In-repo: [docs/AUTH-AUDIT.md § The M37 re-audit verdict](docs/AUTH-AUDIT.md#the-m37-re-audit-verdict)

Cited at:

- `authcore/authcore_test.go`: 341, 427
- `authcore/evidence.go`: 32, 212
- `authcore/oidc.go`: 73, 152
- `backend/foreign.go`: 20
- `check/audit.go`: 40
- `check/audit_test.go`: 135
- `check/defaults.go`: 38, 46, 51
- `docs/AUTH-AUDIT.md`: 38, 41, 98, 119, 124, 144, 199, 265, 295, 297
- `docs/GRAMMAR.md`: 4921
- `errors/errors.go`: 2016
- `interp/foreign.go`: 96, 228, 293, 506
- `interp/identity_core.go`: 237
- `interp/m37_test.go`: 14, 79, 103

#### `M38`

In-repo: [docs/AUTH-AUDIT.md § Constraints on the Verify boundary (M38)](docs/AUTH-AUDIT.md#constraints-on-the-verify-boundary-m38)

Cited at:

- `authcore/authcore_test.go`: 80, 106, 225
- `cmd/belay/policy_test.go`: 160
- `docs/AUTH-AUDIT.md`: 56, 75, 164, 322
- `docs/GRAMMAR.md`: 5220

#### `M39`

In-repo: [docs/GRAMMAR.md § M39 the policy file (human grants are files, not flags)](docs/GRAMMAR.md#m39-the-policy-file-human-grants-are-files-not-flags)

Cited at:

- `authcore/authcore.go`: 85
- `authcore/authcore_test.go`: 188
- `authcore/evidence.go`: 43
- `check/defaults.go`: 21, 38
- `check/policy.go`: 14
- `cmd/auth-core/main.go`: 83
- `cmd/auth-core/main_test.go`: 13
- `cmd/belay/main.go`: 428, 695, 811
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19, 236
- `cmd/belay/run.go`: 246, 505
- `cmd/belay/run_test.go`: 206, 221, 239
- `docs/GRAMMAR.md`: 1696, 1702, 4890, 5177, 5179, 5419, 5648
- `errors/errors.go`: 280, 1338

#### `M39b`

In-repo: [docs/GRAMMAR.md § M39 the policy file (human grants are files, not flags)](docs/GRAMMAR.md#m39-the-policy-file-human-grants-are-files-not-flags)

Cited at:

- `docs/GRAMMAR.md`: 4896

#### `M40`

In-repo: [docs/GRAMMAR.md § M40 the trust root is bounded by the repository (final)](docs/GRAMMAR.md#m40-the-trust-root-is-bounded-by-the-repository-final)

Cited at:

- `check/audit.go`: 201, 226
- `check/audit_root_test.go`: 54
- `check/check.go`: 390, 415, 3377
- `check/m40_discharge_test.go`: 10
- `check/m40_scope_decl_test.go`: 10
- `check/m40_scope_spawn_test.go`: 10
- `check/policy.go`: 93, 242
- `check/policy_test.go`: 101
- `check/project.go`: 1327
- `check/scope.go`: 580, 1134, 1195
- `check/vc.go`: 1808
- `check/w40_fixtures_test.go`: 12, 57
- `cmd/belay/build.go`: 95
- `cmd/belay/build_test.go`: 303, 305
- `cmd/belay/m40_discharge_test.go`: 13
- `cmd/belay/policy_test.go`: 53, 113
- `cmd/belay/test.go`: 102
- `cmd/belay/w40_gate_test.go`: 12
- `cmd/belay/wave3_gate_test.go`: 10, 15, 62
- `construct/interfaces.go`: 105, 158, 242, 269, 642
- `docs/GRAMMAR.md`: 2686, 3108, 5233, 5242, 5244, 5291, 5293, 5419
- `errors/errors.go`: 487, 1343, 1984

#### `M41`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](docs/GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `docs/GRAMMAR.md`: 1681, 1971, 3039

#### `M42`

In-repo: [docs/GRAMMAR.md § M42 the request artifact: authority needs are legible](docs/GRAMMAR.md#m42-the-request-artifact-authority-needs-are-legible)

Cited at:

- `check/check.go`: 82, 502
- `check/defaults.go`: 3
- `check/defaults_test.go`: 12
- `check/grants.go`: 13
- `check/headline.go`: 11
- `check/obligations.go`: 37, 62, 181
- `check/policy.go`: 78, 196
- `cmd/belay/main.go`: 456, 520, 526
- `cmd/belay/main_test.go`: 1218
- `cmd/belay/policy.go`: 21, 48
- `cmd/belay/run.go`: 493
- `cmd/belay/run_test.go`: 238
- `cmd/belay/serve.go`: 758
- `construct/worlds.go`: 27
- `docs/GRAMMAR.md`: 3714, 5370, 5372, 5435, 5499, 5626, 5628, 5672, 5690, 5697
- `errors/errors.go`: 1391, 1444

#### `M43`

In-repo: [docs/GRAMMAR.md § M43 the ledger is structural and the verdict is content-bound](docs/GRAMMAR.md#m43-the-ledger-is-structural-and-the-verdict-is-content-bound)

Cited at:

- `cmd/belay/main.go`: 739, 839
- `docs/GRAMMAR.md`: 1727, 5597, 5599, 5604, 5743
- `errors/errors.go`: 313, 1374
- `telemetry/telemetry_test.go`: 10

#### `M44`

In-repo: [docs/GRAMMAR.md § Status: M44 (telemetry — the tool that checks everything sends nothing)](docs/GRAMMAR.md#status-m44-telemetry--the-tool-that-checks-everything-sends-nothing)

Cited at:

- `cmd/belay/main.go`: 148
- `cmd/belay/run.go`: 127
- `cmd/belay/serve.go`: 140, 962
- `cmd/belay/shim_test.go`: 15
- `docs/GRAMMAR.md`: 4, 5699, 5701, 5764
- `telemetry/telemetry.go`: 1

### Typed foreign seam (TF)

#### `TF-1`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](docs/DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `check/audit.go`: 375
- `check/check.go`: 353
- `check/contractclaim.go`: 34, 136
- `check/z3.go`: 40
- `cmd/belay/refs.go`: 363
- `docs/DATA-PLANE-AUDIT.md`: 45
- `docs/GRAMMAR.md`: 1870
- `syntax/ast.go`: 119
- `syntax/parse.go`: 558

#### `TF-2`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](docs/GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `check/check.go`: 109, 461
- `check/construct.go`: 507
- `check/project.go`: 247
- `check/runloop.go`: 436
- `construct/taint.go`: 276
- `docs/GRAMMAR.md`: 1881
- `docs/SKILLS.md`: 161
- `interp/foreign.go`: 703
- `interp/foreign_shape_test.go`: 10
- `interp/interp.go`: 1489
- `syntax/ast.go`: 124
- `syntax/parse.go`: 552

#### `TF-3`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](docs/DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `cmd/belay/foreign_conformance_test.go`: 13
- `docs/DATA-PLANE-AUDIT.md`: 45

#### `TF-4`

In-repo: [docs/GRAMMAR.md § NT-1: Decimal<scale> — exact fixed point, type-level scale](docs/GRAMMAR.md#nt-1-decimalscale--exact-fixed-point-type-level-scale)

Cited at:

- `check/bodydecl.go`: 118
- `docs/GRAMMAR.md`: 1888, 4178
- `docs/TOUR.md`: 49, 89
- `interp/decimal_capture_test.go`: 12, 47, 79
- `interp/foreign.go`: 797
- `interp/interp.go`: 1489
- `interp/net.go`: 116
- `interp/route.go`: 499

### Net capability (NET)

#### `NET-1`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](docs/GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 157
- `backend/net_build_test.go`: 3
- `check/check.go`: 2509, 2646, 2651, 2868
- `check/net.go`: 3
- `check/net_test.go`: 3
- `cmd/belay/net_decode_hook_test.go`: 3
- `cmd/belay/serve.go`: 1461
- `construct/hosts_test.go`: 9
- `construct/interfaces.go`: 74, 78, 1010
- `docs/GRAMMAR.md`: 5089, 5104, 5122, 5129, 5138, 5175
- `docs/SKILLS.md`: 251
- `fmt/net_hosts_test.go`: 5
- `interp/gym.go`: 780, 782
- `interp/interp.go`: 47, 55, 1549, 1557
- `interp/interp_test.go`: 299
- `interp/net.go`: 3, 28, 118
- `interp/net_decode_test.go`: 3
- `interp/net_test.go`: 3
- `syntax/ast.go`: 470, 477
- `syntax/base.go`: 115, 482
- `syntax/net_base_test.go`: 5
- `syntax/net_hosts_test.go`: 8
- `syntax/parse.go`: 1503, 1545

#### `NET-2`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](docs/GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 158, 163, 860, 1413, 1532, 2208
- `backend/net_build_test.go`: 4, 41
- `backend/net_evidence_test.go`: 3
- `backend/net_lower_test.go`: 3, 196, 198, 224
- `check/net_audit_test.go`: 3
- `cmd/belay-net/main.go`: 1
- `docs/GRAMMAR.md`: 5093, 5125, 5139, 5143, 5175
- `interp/gym.go`: 150
- `interp/interp_test.go`: 300
- `interp/net.go`: 6, 150
- `interp/net_harness_test.go`: 3

#### `NET-3`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](docs/GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `.redteam/p12/goprobe/pack_test.go`: 8
- `check/net_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5167
- `interp/net_pack_test.go`: 3

#### `NET-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/gym.go`: 679
- `interp/net_test.go`: 85

### Auth pack (AP)

#### `AP-1`

In-repo: [docs/GRAMMAR.md § The kernel session store (AP-1)](docs/GRAMMAR.md#the-kernel-session-store-ap-1)

Cited at:

- `backend/asan_session_test.go`: 3
- `docs/GRAMMAR.md`: 4959, 4990, 6744
- `interp/gym.go`: 124
- `interp/identity.go`: 360
- `interp/session_ap1_test.go`: 32, 59, 75, 89, 107, 117, 130
- `interp/value.go`: 381

#### `AP-2`

In-repo: [docs/GRAMMAR.md § The named limitation — CLOSED (AP-2)](docs/GRAMMAR.md#the-named-limitation--closed-ap-2)

Cited at:

- `authcore/evidence.go`: 106, 128
- `authcore/verify_principal_test.go`: 5
- `backend/asan_test.go`: 86
- `backend/identity_login_test.go`: 3
- `backend/serve_parity_test.go`: 11
- `backend/verify_parity_test.go`: 3
- `cmd/auth-core/main.go`: 111
- `docs/GRAMMAR.md`: 3364, 3367, 3379, 4994, 6719, 6728, 6767
- `docs/SKILLS.md`: 224
- `interp/authcore_mint_test.go`: 5
- `interp/identity.go`: 131, 230, 304, 308
- `interp/identity_core.go`: 59
- `interp/login_principal_test.go`: 8
- `interp/verify_test.go`: 8
- `syntax/base.go`: 388, 397

#### `AP-3`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](docs/GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `backend/identity_ap3_test.go`: 3
- `backend/route_emit.go`: 99
- `docs/GRAMMAR.md`: 4994, 4998, 5000, 6755, 6757
- `interp/ap3_test.go`: 8
- `interp/freshness.go`: 3
- `interp/identity.go`: 179, 190
- `interp/identity_core.go`: 178
- `interp/route.go`: 97, 803
- `syntax/base.go`: 428
- `syntax/conditions.go`: 86

#### `AP-4`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](docs/GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `check/belay_auth_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5034, 5060
- `interp/belay_auth_pack_test.go`: 3

### Scaffolder (SC)

#### `SC-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 3
- `cmd/belay/new_test.go`: 3
- `docs/GRAMMAR.md`: 5069
- `docs/SKILLS.md`: 232

### Map record keys (RK)

#### `RK-1`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](docs/GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `check/check.go`: 1962
- `check/record_keys_test.go`: 10, 39, 65
- `check/typename.go`: 189
- `docs/GRAMMAR.md`: 726
- `interp/collections.go`: 414, 502, 542
- `interp/record_key_test.go`: 5, 30

### Iteration arc (IT)

#### `IT-1`

In-repo: [docs/GRAMMAR.md § IT-1 the collection loop (the default iteration shape)](docs/GRAMMAR.md#it-1-the-collection-loop-the-default-iteration-shape)

Cited at:

- `backend/collections.go`: 55
- `backend/loop_test.go`: 16
- `check/check.go`: 910
- `check/loop_test.go`: 10, 128, 130
- `docs/GRAMMAR.md`: 5773, 6024
- `errors/errors.go`: 346, 353, 862, 875
- `interp/interp.go`: 326
- `interp/loop_test.go`: 79
- `syntax/ast.go`: 896, 902
- `syntax/body.go`: 689, 690
- `syntax/parse.go`: 49

#### `IT-2`

In-repo: [docs/GRAMMAR.md § IT-2 the counted loop's bound (at_most is the contract)](docs/GRAMMAR.md#it-2-the-counted-loops-bound-at_most-is-the-contract)

Cited at:

- `backend/collections.go`: 60, 88
- `backend/loop_test.go`: 124
- `check/check.go`: 917, 946, 1026
- `check/loop_test.go`: 129, 158
- `check/project.go`: 994
- `check/proof.go`: 121, 224
- `check/summary.go`: 117, 128
- `docs/GRAMMAR.md`: 5784, 6025
- `errors/errors.go`: 359, 892, 907, 923
- `interp/interp.go`: 334, 359, 374
- `interp/loop_test.go`: 80, 184
- `syntax/ast.go`: 897, 905
- `syntax/body.go`: 691, 695

#### `IT-3`

In-repo: [docs/GRAMMAR.md § IT-3 the aggregate verbs (count and its siblings)](docs/GRAMMAR.md#it-3-the-aggregate-verbs-count-and-its-siblings)

Cited at:

- `builtins/builtins.go`: 104
- `check/aggregate_test.go`: 10
- `check/check.go`: 99, 454, 3817
- `check/scope.go`: 490, 503, 521, 660, 666, 805, 816
- `cmd/belay-db/aggregate_test.go`: 8
- `cmd/belay-db/main.go`: 145, 163, 803
- `construct/scope.go`: 64
- `docs/GRAMMAR.md`: 4382, 5828, 5855, 5907, 6026
- `errors/errors.go`: 366, 2344, 2354
- `interp/aggregate_test.go`: 10, 72
- `interp/collections.go`: 266
- `interp/dbcore.go`: 138, 158, 449
- `interp/gym.go`: 1015, 1034
- `interp/rowstore.go`: 74
- `interp/scope.go`: 86, 101
- `interp/scratchdb.go`: 227
- `syntax/ast.go`: 221

#### `IT-4`

In-repo: [docs/GRAMMAR.md § IT-4 the iteration arc's honesty pass (the bounded forms are the tested truth)](docs/GRAMMAR.md#it-4-the-iteration-arcs-honesty-pass-the-bounded-forms-are-the-tested-truth)

Cited at:

- `docs/GRAMMAR.md`: 5998, 6000, 6027

#### `IT-5`

In-repo: [docs/GRAMMAR.md § IT-5 the runloop](docs/GRAMMAR.md#it-5-the-runloop)

Cited at:

- `backend/runloop_test.go`: 67
- `backend/scheduler_test.go`: 9
- `check/runloop.go`: 16, 153
- `check/runloop_test.go`: 113
- `check/runlooplaw.go`: 11
- `cmd/belay/serve.go`: 1037
- `docs/GRAMMAR.md`: 6028, 6039, 6042, 6698
- `docs/SKILLS.md`: 377
- `docs/TOUR.md`: 32, 58
- `interp/loopinbox.go`: 48, 61
- `interp/runloop.go`: 19, 57, 62, 159, 176, 310, 356, 394, 401, 462, 487
- `interp/runloop_test.go`: 297, 321
- `interp/sched.go`: 204

### Multi-file project (MF)

#### `MF-1`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](docs/GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `docs/GRAMMAR.md`: 1318, 1333, 1345, 1393, 1451

#### `MF-2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 3316
- `check/spawn_test.go`: 246
- `cmd/belay/multifile_test.go`: 17
- `cmd/belay/test.go`: 158
- `docs/GRAMMAR.md`: 1345, 1393, 1452
- `interp/program_construct_test.go`: 12

#### `MF-3`

In-repo: [docs/GRAMMAR.md § MF-3 — multi-file execution and the one translation unit](docs/GRAMMAR.md#mf-3--multi-file-execution-and-the-one-translation-unit)

Cited at:

- `backend/differential_test.go`: 61, 122, 392
- `backend/emit_test.go`: 855
- `construct/digest.go`: 26
- `construct/digest_test.go`: 5
- `construct/load.go`: 19
- `docs/GRAMMAR.md`: 1342, 1344, 1346, 1394, 1453

#### `MF-4`

In-repo: [docs/GRAMMAR.md § The multi-file project format (MF-4)](docs/GRAMMAR.md#the-multi-file-project-format-mf-4)

Cited at:

- `cmd/belay/test.go`: 361
- `docs/GRAMMAR.md`: 1333, 1390, 1395, 1454, 2677

### Deployment transport (RUN)

#### `RUN-1`

In-repo: [docs/GRAMMAR.md § RUN-1: route execution (no sockets)](docs/GRAMMAR.md#run-1-route-execution-no-sockets)

Cited at:

- `backend/emit.go`: 26
- `check/scope.go`: 898, 1029
- `cmd/belay/run.go`: 533
- `cmd/belay/run_route_test.go`: 8, 92
- `cmd/belay/serve.go`: 9, 1572
- `cmd/belay/serve_test.go`: 22
- `docs/GRAMMAR.md`: 4, 3559, 3676, 3728
- `interp/route.go`: 12, 39, 48
- `syntax/ast.go`: 100

#### `RUN-2`

In-repo: [docs/GRAMMAR.md § RUN-2: the HTTP listener (deployment transport)](docs/GRAMMAR.md#run-2-the-http-listener-deployment-transport)

Cited at:

- `backend/emit.go`: 26
- `check/defaults.go`: 30
- `check/defaults_test.go`: 82
- `cmd/belay/main.go`: 12
- `cmd/belay/run.go`: 619
- `cmd/belay/run_route_test.go`: 181
- `cmd/belay/serve.go`: 3, 359, 446
- `cmd/belay/serve_test.go`: 21
- `docs/GRAMMAR.md`: 1698, 3625, 3630, 3632, 5197, 5648
- `interp/identity.go`: 330
- `interp/route.go`: 32, 54, 107, 149, 193, 638
- `interp/route_auth_test.go`: 8

#### `RUN-3`

In-repo: [docs/GRAMMAR.md § RUN-3: real data (the RowStore seam + belay-db)](docs/GRAMMAR.md#run-3-real-data-the-rowstore-seam--belay-db)

Cited at:

- `cmd/belay-db/main.go`: 2, 47
- `cmd/belay/run.go`: 370, 452, 473
- `docs/GRAMMAR.md`: 1714, 3728, 4268, 4270, 4397
- `errors/errors.go`: 967
- `interp/dbcore.go`: 3
- `interp/dbpath.go`: 3
- `interp/dbpath_test.go`: 8
- `interp/gym.go`: 32
- `interp/osconfine_linux.go`: 314
- `interp/rowstore.go`: 3

#### `RUN-4`

In-repo: [docs/GRAMMAR.md § RUN-4: confinement + consent (serve reads real data under self-Landlock)](docs/GRAMMAR.md#run-4-confinement--consent-serve-reads-real-data-under-self-landlock)

Cited at:

- `backend/emit.go`: 26
- `cmd/belay/serve.go`: 119, 307, 446, 535
- `cmd/belay/serve_db_test.go`: 15, 54
- `docs/GRAMMAR.md`: 3, 4, 3729, 3731, 4387, 4392, 4395, 4397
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

In-repo: [docs/GRAMMAR.md § The pinned replay record (TP-1)](docs/GRAMMAR.md#the-pinned-replay-record-tp-1)

Cited at:

- `backend/runloop_test.go`: 162
- `check/check.go`: 112, 467, 470
- `check/project.go`: 257
- `check/runloop.go`: 252, 262, 447
- `check/testutil_test.go`: 130
- `cmd/belay/pin.go`: 25
- `docs/GRAMMAR.md`: 6152, 6192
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
- `docs/GRAMMAR.md`: 6192
- `interp/lawstate.go`: 10
- `interp/program.go`: 253
- `interp/runloop.go`: 82

#### `TP-3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_minmax_test.go`: 3, 7
- `backend/runloop.go`: 246, 359
- `backend/runloop_test.go`: 303
- `cmd/belay/build.go`: 157
- `cmd/belay/pin_build_test.go`: 11

### Trust arc (TR)

#### `TR-1`

In-repo: [docs/GRAMMAR.md § TR-1: the trust arc opens (document-and-confine)](docs/GRAMMAR.md#tr-1-the-trust-arc-opens-document-and-confine)

Cited at:

- `check/grants.go`: 222
- `check/grants_signed_test.go`: 288
- `cmd/belay/m42_grant_test.go`: 39
- `docs/DATA-PLANE-AUDIT.md`: 213, 241
- `docs/GRAMMAR.md`: 4370, 4457, 4588, 4690, 5508

#### `TR-2`

In-repo: [docs/GRAMMAR.md § TR-2: the signing primitive (canonical claims + HMAC-SHA256)](docs/GRAMMAR.md#tr-2-the-signing-primitive-canonical-claims--hmac-sha256)

Cited at:

- `authcore/claim.go`: 3
- `authcore/signkey.go`: 3
- `check/grants.go`: 79
- `cmd/belay/datatier.go`: 6, 284
- `docs/DATA-PLANE-AUDIT.md`: 173, 186, 298
- `docs/GRAMMAR.md`: 4460, 4516, 4518, 4584, 4593, 4602, 4624, 4662, 5588, 5591
- `errors/errors.go`: 320, 327, 1503, 1521
- `interp/dbcore.go`: 588
- `pack/manifest.go`: 369
- `pack/pack.go`: 36

#### `TR-3`

In-repo: [docs/GRAMMAR.md § TR-3: the attested scope (wire v2)](docs/GRAMMAR.md#tr-3-the-attested-scope-wire-v2)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 20, 81
- `cmd/belay-db/main.go`: 114, 281
- `cmd/belay-db/main_test.go`: 492
- `cmd/belay/datatier.go`: 3
- `cmd/belay/run.go`: 281
- `cmd/belay/serve.go`: 465, 628
- `docs/DATA-PLANE-AUDIT.md`: 9, 83, 100, 168, 234, 276, 298, 302
- `docs/GRAMMAR.md`: 4015, 4372, 4460, 4488, 4496, 4514, 4520, 4585, 4591, 4593, 4665
- `errors/errors.go`: 1403
- `interp/dbcore.go`: 43, 107, 227
- `interp/gym.go`: 37, 385
- `interp/time_test.go`: 85
- `syntax/base.go`: 365

#### `TR-4`

In-repo: [docs/GRAMMAR.md § TR-4: the signed grant (BELAY_GRANTS v2)](docs/GRAMMAR.md#tr-4-the-signed-grant-belay_grants-v2)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 18
- `cmd/belay/datatier_test.go`: 106
- `cmd/belay/main.go`: 447, 714
- `cmd/belay/policy.go`: 72
- `cmd/belay/run.go`: 281
- `cmd/belay/serve.go`: 465
- `docs/DATA-PLANE-AUDIT.md`: 13, 197, 300, 308
- `docs/GRAMMAR.md`: 4372, 4521, 4635, 4643, 4645, 5508, 5510, 5588
- `errors/errors.go`: 1402, 1421

#### `TR-5`

In-repo: [docs/DATA-PLANE-AUDIT.md § TR-5 status: the deployment matrix and the honesty pass](docs/DATA-PLANE-AUDIT.md#tr-5-status-the-deployment-matrix-and-the-honesty-pass)

Cited at:

- `authcore/signkey.go`: 212
- `check/worlds.go`: 33, 323
- `check/worlds_test.go`: 45
- `cmd/belay/datatier.go`: 128
- `cmd/belay/main.go`: 435, 474, 702
- `cmd/belay/run.go`: 268, 482
- `cmd/belay/serve.go`: 459
- `cmd/belay/test.go`: 675
- `cmd/belay/tr5_test.go`: 3
- `construct/worlds.go`: 23
- `docs/DATA-PLANE-AUDIT.md`: 16, 107, 126, 151, 316, 342
- `docs/GRAMMAR.md`: 4373, 4484, 4589, 4700, 4702
- `errors/errors.go`: 336, 1402, 1464, 1489
- `fmt/fmt.go`: 388
- `fmt/fmt_test.go`: 650
- `syntax/ast.go`: 523
- `syntax/parse.go`: 1308, 1341, 1412
- `syntax/parse_test.go`: 855

### C backend and memory (C)

#### `C-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_test.go`: 9, 15, 46, 341
- `backend/loop_host_test.go`: 23
- `backend/serve_test.go`: 717
- `docs/GRAMMAR.md`: 6695
- `docs/RC-SOUNDNESS.md`: 225, 249
- `interp/gym.go`: 174, 263

#### `C-2`

In-repo: [docs/GRAMMAR.md § C-2 the memory model (Perceus RC in the codegen)](docs/GRAMMAR.md#c-2-the-memory-model-perceus-rc-in-the-codegen)

Cited at:

- `docs/GRAMMAR.md`: 6559, 6561
- `docs/RC-SOUNDNESS.md`: 1, 236, 238, 302, 310

#### `C-3`

In-repo: [docs/GRAMMAR.md § C-3 the compiled serve tier (a Belay web backend compiled to C)](docs/GRAMMAR.md#c-3-the-compiled-serve-tier-a-belay-web-backend-compiled-to-c)

Cited at:

- `backend/runloop.go`: 16, 403
- `docs/GRAMMAR.md`: 6028, 6674, 6676, 6695
- `docs/RC-SOUNDNESS.md`: 96, 273, 315

### Auth findings (F)

#### `F-A`

In-repo: [docs/GRAMMAR.md § The gym tier (deterministic users)](docs/GRAMMAR.md#the-gym-tier-deterministic-users)

Cited at:

- `docs/GRAMMAR.md`: 3398, 3409
- `interp/bind_device_test.go`: 3
- `interp/identity.go`: 26, 418
- `interp/identity_core.go`: 104
- `syntax/base.go`: 407

#### `F-B`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 663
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
- `interp/route.go`: 803

#### `F-F`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/gym.go`: 679
- `interp/net_test.go`: 85

#### `F-H`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 124
- `cmd/belay-net/main_test.go`: 136
- `syntax/net_hosts_test.go`: 97
- `syntax/parse.go`: 1466, 1575

#### `F-I`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/net_hardening_test.go`: 3, 56, 70, 82
- `check/scope.go`: 1247, 1258

#### `F-J`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 204
- `cmd/belay-net/main_test.go`: 117

#### `F-K`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 69, 150
- `cmd/belay/new_test.go`: 110

### Design decisions (D)

#### `D-CONFINE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 307

#### `D-DBGRANT`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 535

#### `D-DISPATCH`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/route_emit.go`: 10
- `check/scope.go`: 1152
- `cmd/belay/run.go`: 533
- `docs/GRAMMAR.md`: 3600
- `interp/program.go`: 27
- `interp/route.go`: 30
- `syntax/parse.go`: 2610

#### `D-NET`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/defaults.go`: 31
- `check/defaults_test.go`: 82
- `cmd/belay/serve.go`: 4, 446
- `cmd/belay/serve_test.go`: 395
- `docs/GRAMMAR.md`: 3635, 3644, 3715
- `interp/selfconfine_other.go`: 7

#### `D-RESP`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/serve_test.go`: 15
- `cmd/belay/run.go`: 618
- `cmd/belay/run_route_test.go`: 35
- `cmd/belay/serve.go`: 1851, 1857
- `cmd/belay/serve_test.go`: 220
- `docs/GRAMMAR.md`: 3606, 3683, 3849, 3870
- `interp/route.go`: 637, 702, 744
- `interp/route_response_test.go`: 5, 49

#### `D-ROUTE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/bodydecl.go`: 12
- `docs/GRAMMAR.md`: 3577, 3700, 3771
- `docs/TOUR.md`: 89
- `errors/errors.go`: 2163
- `interp/route.go`: 16, 54
- `interp/route_auth_test.go`: 111

#### `D-SESS`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/session_runtime_test.go`: 14
- `cmd/belay/serve.go`: 12, 1493
- `cmd/belay/serve_test.go`: 356, 395
- `docs/GRAMMAR.md`: 3649, 3705, 3715, 6693, 6734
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

- `cmd/belay/serve.go`: 627
- `docs/GRAMMAR.md`: 4008, 4032
- `interp/gym.go`: 67, 373, 1141
- `interp/time_test.go`: 14
- `syntax/base.go`: 361

#### `D-T-c`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 4034, 4104, 5576
- `interp/gym.go`: 45, 359, 412

#### `D-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/p7_b4a_test.go`: 64

#### `D-M-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 6491

#### `D-T1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/main.go`: 148
- `cmd/belay/telemetry.go`: 151
- `docs/GRAMMAR.md`: 5701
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
- `check/vc.go`: 1896
- `check/z3.go`: 36
- `docs/GRAMMAR.md`: 1788
- `syntax/ast.go`: 618

#### `D-MF-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/test.go`: 158

#### `D-P-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/admission_test.go`: 574
- `construct/load.go`: 567
- `errors/errors.go`: 482, 1968
- `pack/manifest.go`: 47

#### `D-M-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `syntax/base.go`: 603

#### `D-MF-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 3316
- `check/spawn_test.go`: 246

#### `D-MF-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/multifile_test.go`: 17

#### `D-P-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/auth_pack_test.go`: 22
- `check/check.go`: 136, 508
- `check/contractclaim.go`: 294
- `check/packlaw_test.go`: 12, 51, 64, 126, 175
- `errors/errors.go`: 1607, 1628, 1651, 1815, 1948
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
- **Milestones (M):** `M2`, `M3`, `M3.5`, `M4`, `M5`, `M5a`, `M5b`, `M8`, `M11`
- **Net capability (NET):** `NET-5`
- **Scaffolder (SC):** `SC-1`
- **Multi-file project (MF):** `MF-2`
- **Deployment transport (RUN):** `RUN-5`
- **Trace pins (TP):** `TP-2`, `TP-3`
- **C backend and memory (C):** `C-1`
- **Auth findings (F):** `F-B`, `F-C`, `F-D`, `F-F`, `F-H`, `F-I`, `F-J`, `F-K`
- **Design decisions (D):** `D-CONFINE`, `D-DBGRANT`, `D-DISPATCH`, `D-NET`, `D-RESP`, `D-ROUTE`, `D-SESS`, `D-T-a`, `D-T-b`, `D-T-c`, `D-1`, `D-M-1`, `D-T1`, `D-V1`, `D-R2`, `D-V2`, `D-MF-4`, `D-P-4`, `D-M-5`, `D-MF-5`, `D-MF-6`, `D-P-6`, `D-M-8`, `D-MF-9`

