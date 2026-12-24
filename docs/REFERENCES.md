<!-- generated — run `go run ./cmd/belay refs` to regenerate. Do not edit by hand. -->

# Citation references

This file is generated. It indexes every rule, milestone, and design-arc
citation found in Go comment text and `docs/*.md`, so that a token in a
comment resolves to a location a reader can open. It is not a
specification, and it is never hand-edited: change the source and run
`go run ./cmd/belay refs`.

- Distinct citation tokens: **151**
- Citations: **3519** occurrences (Go comments and docs)
- Resolved in-repo: **100** tokens
- Defined outside the repository by design: **51** tokens

## Summary by family

| Family | Tokens | Citations | In-repo |
| --- | ---: | ---: | ---: |
| Pillars and passes (P) | 11 | 164 | 5 |
| Safety rules and sessions (S) | 4 | 92 | 3 |
| Agent-first rules (A) | 2 | 34 | 2 |
| Milestones (M) | 62 | 2241 | 56 |
| Typed foreign seam (TF) | 4 | 37 | 4 |
| Net capability (NET) | 4 | 74 | 3 |
| Auth pack (AP) | 4 | 61 | 4 |
| Scaffolder (SC) | 1 | 4 | 0 |
| Map record keys (RK) | 1 | 11 | 1 |
| Iteration arc (IT) | 5 | 170 | 5 |
| Multi-file project (MF) | 4 | 48 | 4 |
| Deployment transport (RUN) | 5 | 135 | 4 |
| Trace pins (TP) | 3 | 35 | 1 |
| Trust arc (TR) | 5 | 201 | 5 |
| C backend and memory (C) | 3 | 42 | 2 |
| Auth findings (F) | 9 | 33 | 1 |
| Design decisions (D) | 24 | 137 | 0 |
| **Total** | **151** | **3519** | **100** |

## Index

Citations are grouped by family and sorted naturally. A line range is
collapsed only when the cited lines are consecutive.

### Pillars and passes (P)

#### `P1`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/check.go`: 1141
- `docs/GRAMMAR.md`: 1721, 5914, 6276
- `docs/HISTORY.md`: 3768
- `docs/RULES.md`: 5, 13
- `docs/SKILLS.md`: 755

#### `P2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/main.go`: 971
- `cmd/belay/policy_test.go`: 236
- `docs/GRAMMAR.md`: 1721
- `docs/HISTORY.md`: 3768
- `docs/RULES.md`: 17, 53

#### `P3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `cmd/belay/m43_ledger_test.go`: 12, 18, 20, 78
- `docs/GRAMMAR.md`: 562, 1722, 1764, 1766, 1778, 5655, 5752, 6091, 6096, 6508
- `docs/HISTORY.md`: 1397, 1406, 1633, 1641, 1642, 2971, 3769, 3789, 3791
- `docs/RULES.md`: 21, 57, 69
- `syntax/eg2_test.go`: 185

#### `P4`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 11
- `docs/GRAMMAR.md`: 1724, 1743, 6107
- `docs/HISTORY.md`: 3772
- `docs/RULES.md`: 5, 25
- `docs/SKILLS.md`: 755

#### `P6`

In-repo: [docs/DATA-PLANE-AUDIT.md § P6-B2 mechanics verified and adopted](DATA-PLANE-AUDIT.md#p6-b2-mechanics-verified-and-adopted)

Cited at:

- `authcore/claim.go`: 84
- `cmd/belay-db-pg/parity_test.go`: 737
- `cmd/belay-db/main_test.go`: 703
- `cmd/belay/serve.go`: 1714
- `cmd/belay/serve_test.go`: 244, 991, 1023
- `docs/DATA-PLANE-AUDIT.md`: 88, 260
- `docs/GRAMMAR.md`: 4957, 4962, 5001, 5062
- `docs/HISTORY.md`: 1671
- `interp/identity.go`: 381

#### `P7`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/collections.go`: 64
- `backend/loop_test.go`: 161, 200
- `backend/region_element_test.go`: 12
- `check/arena_test.go`: 107, 124
- `check/check.go`: 987, 1330, 3595
- `check/defaults.go`: 75
- `check/region.go`: 209
- `cmd/belay/p7_b4a_test.go`: 16
- `cmd/belay/route_bounds_test.go`: 12
- `cmd/belay/serve.go`: 1223
- `cmd/belay/serve_test.go`: 1092
- `docs/GRAMMAR.md`: 3802, 6050
- `interp/arena_test.go`: 55
- `interp/gym.go`: 61, 485, 546
- `interp/interp.go`: 427, 453, 469
- `interp/loop_test.go`: 212, 231
- `interp/route_auth_test.go`: 96
- `interp/route_bounds_test.go`: 10

#### `P8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/emit_test.go`: 803, 856
- `check/admission_test.go`: 409, 448, 536, 595, 624
- `check/check.go`: 2378, 2479
- `cmd/belay/packs.go`: 80
- `cmd/belay/packs_test.go`: 646, 693
- `construct/construct_test.go`: 18, 51, 74, 140, 384
- `construct/load.go`: 109, 257, 314, 477
- `construct/packlaw_scope_test.go`: 12
- `construct/program.go`: 292, 550
- `docs/DIAGNOSTICS.md`: 1208
- `errors/errors.go`: 513, 1651, 1671, 1684, 1854, 1872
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
- `cmd/belay/pin.go`: 217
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
- `docs/GRAMMAR.md`: 3478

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
- `docs/GRAMMAR.md`: 1726, 2520, 2713, 2817, 3189, 5369, 5776
- `docs/HISTORY.md`: 486, 661, 775, 1104, 1398, 1433, 3773
- `docs/RULES.md`: 5, 31, 33, 53
- `docs/SKILLS.md`: 755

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
- `cmd/belay/main.go`: 585, 855, 899, 999
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19
- `cmd/belay/run.go`: 263, 612
- `cmd/belay/run_test.go`: 223
- `docs/DIAGNOSTICS.md`: 1431, 2447
- `docs/GRAMMAR.md`: 1726, 1734, 2019, 2464, 2600, 2718, 3145, 4948, 5339, 5777, 6079
- `docs/HISTORY.md`: 358, 542, 610, 688, 1096, 1397, 1399, 1437, 1673, 3773, 3781
- `docs/RULES.md`: 35, 51, 72
- `errors/errors.go`: 283, 316, 1433, 1469

#### `S3`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/interfaces_test.go`: 544
- `construct/construct_test.go`: 196
- `docs/GRAMMAR.md`: 1730
- `docs/HISTORY.md`: 3777
- `docs/RULES.md`: 5, 39, 72
- `docs/SKILLS.md`: 755

#### `S11`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/namedarg_test.go`: 80
- `construct/namedarg.go`: 30
- `errors/errors.go`: 2362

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
- `docs/DATA-PLANE-AUDIT.md`: 346
- `docs/GRAMMAR.md`: 1731, 5035
- `docs/HISTORY.md`: 814, 1769, 3778
- `docs/RULES.md`: 5, 45
- `docs/SKILLS.md`: 755
- `errors/errors.go`: 989, 1562, 1600

#### `A2`

In-repo: [docs/GRAMMAR.md § Design rules (the distilled book)](GRAMMAR.md#design-rules-the-distilled-book)

Cited at:

- `check/defaults.go`: 10
- `cmd/belay/m44_telemetry_test.go`: 83
- `docs/GRAMMAR.md`: 1732, 4101, 5364, 6107, 6225
- `docs/HISTORY.md`: 1398, 1405, 1657, 2911, 3779
- `docs/RULES.md`: 5, 49
- `docs/SKILLS.md`: 755
- `telemetry/telemetry.go`: 21

### Milestones (M)

#### `M1`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `docs/AGENT-INDEX.md`: 47
- `docs/GRAMMAR.md`: 1571, 1886, 1890, 1896, 1899, 1904, 1908, 1911, 1914, 1945, 1949, 1951, 1960, 1968, 1971
- `docs/HISTORY.md`: 3, 310, 1980, 2553, 3973
- `interp/arena_test.go`: 138
- `syntax/ast.go`: 110, 702, 722
- `syntax/parse.go`: 510, 2220
- `syntax/tok.go`: 2

#### `M2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `.redteam/p12/goprobe/interval_test.go`: 32
- `check/check.go`: 2057, 2060, 2424, 2696, 2796, 3209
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
- `docs/GRAMMAR.md`: 369, 372, 541, 1139, 1891, 2222
- `docs/HISTORY.md`: 242, 2553, 2744, 3842, 3973
- `interp/gym.go`: 639
- `interp/interp.go`: 259
- `syntax/ast.go`: 72
- `syntax/parse.go`: 2345

#### `M3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 403
- `check/check_test.go`: 181
- `check/contractclaim.go`: 310
- `check/law_conformance_test.go`: 146
- `check/proof.go`: 92, 611, 665, 715
- `check/selfhost_test.go`: 24, 344
- `check/summary.go`: 17
- `check/vc.go`: 10, 158, 181, 838, 2537
- `cmd/belay/main.go`: 35
- `cmd/belay/run.go`: 123
- `docs/DIAGNOSTICS.md`: 2300, 2316
- `docs/GRAMMAR.md`: 2103, 3319
- `docs/HISTORY.md`: 82, 2556, 2855, 2908, 3814
- `errors/errors.go`: 53
- `syntax/conditions.go`: 66
- `syntax/parse.go`: 380

#### `M3.5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/HISTORY.md`: 2558
- `interp/foreign_test.go`: 155
- `interp/interp.go`: 1633

#### `M4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/bare_callee_len_test.go`: 186
- `check/check.go`: 166, 2887, 2944, 2959, 2995
- `check/project.go`: 67, 510
- `check/proof.go`: 1061
- `check/summary.go`: 50, 86
- `check/valuecall.go`: 23
- `check/wrapper_head_ctor_test.go`: 11
- `cmd/belay/run.go`: 568
- `construct/interfaces.go`: 347
- `construct/types.go`: 522
- `docs/DIAGNOSTICS.md`: 679, 979
- `docs/GRAMMAR.md`: 44, 308, 1148, 1875, 3318
- `docs/HISTORY.md`: 60, 248, 2562, 2848, 3094, 3919
- `errors/errors.go`: 82, 87

#### `M5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/DIAGNOSTICS.md`: 509
- `docs/GRAMMAR.md`: 1905
- `docs/HISTORY.md`: 3971
- `errors/errors.go`: 72
- `interp/program.go`: 55
- `interp/value.go`: 25
- `syntax/ast.go`: 111

#### `M5a`

In-repo: [docs/HISTORY.md § The sandboxed foreign harness (M5a)](HISTORY.md#the-sandboxed-foreign-harness-m5a)

Cited at:

- `docs/GRAMMAR.md`: 3000
- `docs/HISTORY.md`: 929, 2565, 2769, 3014, 3052, 3079, 3090, 3860
- `interp/foreign.go`: 77, 125, 462
- `interp/foreign_test.go`: 265

#### `M5b`

In-repo: [docs/HISTORY.md § belay build and the C backend (M5b)](HISTORY.md#belay-build-and-the-c-backend-m5b)

Cited at:

- `backend/differential_test.go`: 369
- `backend/emit.go`: 3
- `docs/HISTORY.md`: 2572, 2973

#### `M7`

In-repo: [docs/GRAMMAR.md § M7 body rules (historical; branch forms retired by M9a)](GRAMMAR.md#m7-body-rules-historical-branch-forms-retired-by-m9a)

Cited at:

- `check/check.go`: 2126, 2268
- `docs/GRAMMAR.md`: 19, 179, 201, 204, 302, 371, 657, 798, 1891
- `docs/HISTORY.md`: 142, 152
- `fmt/fmt_test.go`: 363
- `interp/collections.go`: 62
- `syntax/ast.go`: 933, 1194, 1230
- `syntax/body_test.go`: 155

#### `M7.1`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `docs/GRAMMAR.md`: 304, 329, 333, 3302, 3304, 3329
- `docs/HISTORY.md`: 3444, 3689, 3690
- `syntax/ops.go`: 6

#### `M7.2`

In-repo: [docs/GRAMMAR.md § What M7.1 deliberately did not do (historical)](GRAMMAR.md#what-m71-deliberately-did-not-do-historical)

Cited at:

- `check/check_test.go`: 409
- `check/vc.go`: 1243
- `check/vc_test.go`: 188
- `docs/GRAMMAR.md`: 304, 3323
- `docs/HISTORY.md`: 3688, 3701, 3710
- `syntax/ops.go`: 39

#### `M8`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 31, 682
- `check/construct.go`: 537
- `check/taint_test.go`: 12
- `check/vc.go`: 1948
- `construct/taint.go`: 12
- `docs/GRAMMAR.md`: 309, 3256, 3292, 3318
- `docs/HISTORY.md`: 63, 115, 2578, 3163, 3931
- `interp/records_test.go`: 190

#### `M9`

In-repo: [docs/GRAMMAR.md § M9a body grammar](GRAMMAR.md#m9a-body-grammar)

Cited at:

- `migrate/migrate.go`: 1
- `syntax/ast.go`: 1002, 1117
- `syntax/body.go`: 14, 1422
- `syntax/conditions.go`: 38

#### `M9a`

In-repo: [docs/GRAMMAR.md § M9a body grammar](GRAMMAR.md#m9a-body-grammar)

Cited at:

- `check/value_position_test.go`: 11
- `check/valuecall.go`: 15
- `check/vc_test.go`: 257
- `check/z3_test.go`: 143
- `docs/GRAMMAR.md`: 215, 228, 259, 302, 306, 329, 333, 952, 2180, 3029, 3324
- `docs/HISTORY.md`: 67, 412, 2269, 2270, 2595, 2669, 3686, 3969
- `interp/valuecall_test.go`: 7
- `syntax/body_test.go`: 480
- `syntax/conditions.go`: 3
- `syntax/ops.go`: 13

#### `M9b`

In-repo: [docs/GRAMMAR.md § M9b dispatch and migration](GRAMMAR.md#m9b-dispatch-and-migration)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279, 299
- `docs/GRAMMAR.md`: 267, 409, 3324
- `docs/HISTORY.md`: 69, 2271, 2272, 2680, 2691, 3712

#### `M10`

In-repo: [docs/GRAMMAR.md § M10 strings and builtin methods](GRAMMAR.md#m10-strings-and-builtin-methods)

Cited at:

- `builtins/builtins.go`: 2
- `check/bitblast_test.go`: 224
- `check/check.go`: 1608, 2795
- `check/check_test.go`: 564
- `check/selfhost_test.go`: 39
- `check/vc.go`: 162, 591
- `docs/GRAMMAR.md`: 20, 36, 191, 497, 527, 562, 942, 1020, 1021, 3325
- `docs/HISTORY.md`: 72, 212, 2273-2276, 2737, 3010, 3313, 3444, 3693, 3694
- `interp/interp_test.go`: 909
- `interp/strmethods.go`: 11
- `interp/value.go`: 726
- `syntax/ops.go`: 43

#### `M11`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 16, 32, 203
- `check/vc.go`: 80
- `check/z3.go`: 128
- `docs/HISTORY.md`: 77, 222, 2277, 2279, 2280, 2503, 2505, 2533, 2969, 3552, 3555, 3705, 3707, 3836, 3952, 3955

#### `M12`

In-repo: [docs/GRAMMAR.md § M12 law claim terms](GRAMMAR.md#m12-law-claim-terms)

Cited at:

- `check/bitblast_test.go`: 224
- `check/proof.go`: 79, 610, 718, 798
- `check/vc.go`: 181, 1066, 1085
- `check/vc_test.go`: 358
- `check/z3_test.go`: 173
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 22, 95, 562, 568, 609, 1674, 2173
- `docs/HISTORY.md`: 82, 409, 2282-2285, 2542, 3317, 3442, 3456, 3549, 3700, 3951, 3960
- `fmt/fmt.go`: 591
- `syntax/ast.go`: 894, 902
- `syntax/lex.go`: 32
- `syntax/parse.go`: 675
- `syntax/parse_test.go`: 628

#### `M13`

In-repo: [docs/GRAMMAR.md § Operator precedence (pinned)](GRAMMAR.md#operator-precedence-pinned)

Cited at:

- `check/bitblast_test.go`: 10, 76
- `check/proof.go`: 95
- `cmd/belay/main_test.go`: 1017
- `docs/GRAMMAR.md`: 24, 95, 602, 1601, 1614, 3264, 3325, 3329
- `docs/HISTORY.md`: 89, 94, 2286-2291, 3444, 3702-3704, 3709
- `interp/aggregate_test.go`: 37
- `syntax/conditions.go`: 40
- `syntax/ops.go`: 47

#### `M14`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `check/bitblast_test.go`: 234
- `check/check.go`: 2391
- `docs/GRAMMAR.md`: 3325
- `docs/TOUR.md`: 74

#### `M14a`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 267, 289
- `check/check.go`: 51, 2442, 2750
- `check/dispatch.go`: 130
- `check/fieldclaim.go`: 11
- `check/summary.go`: 63, 100
- `check/types_test.go`: 29
- `construct/decltypes.go`: 10
- `docs/DIAGNOSTICS.md`: 204
- `docs/GRAMMAR.md`: 309, 415, 422, 3029, 3199, 3305
- `docs/HISTORY.md`: 102, 2292-2295, 2297-2300, 3493, 3659
- `errors/errors.go`: 209
- `migrate/migrate.go`: 549
- `syntax/ast.go`: 198, 388, 1091

#### `M14b`

In-repo: [docs/GRAMMAR.md § M14a user-defined types and field claims](GRAMMAR.md#m14a-user-defined-types-and-field-claims)

Cited at:

- `backend/emit.go`: 1555
- `backend/records.go`: 12
- `check/check.go`: 2775
- `check/construct.go`: 150
- `check/summary.go`: 63
- `check/types_test.go`: 268
- `construct/dispatch.go`: 98
- `docs/DIAGNOSTICS.md`: 204
- `docs/GRAMMAR.md`: 3243, 3294
- `docs/HISTORY.md`: 111, 116, 2296, 2301-2306, 3420, 3569, 3717
- `errors/errors.go`: 209
- `interp/interp.go`: 877, 1502
- `interp/outcome.go`: 10
- `interp/records.go`: 12
- `interp/types.go`: 9
- `interp/value.go`: 239, 248

#### `M15`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `backend/collections.go`: 10
- `builtins/builtins.go`: 2, 15
- `check/check.go`: 2102
- `check/collections_test.go`: 10
- `check/construct.go`: 521
- `check/result_test.go`: 73
- `construct/taint.go`: 180
- `docs/GRAMMAR.md`: 26, 242, 527, 640, 825, 848, 1021, 2174, 3325
- `docs/HISTORY.md`: 135, 409, 2307-2315, 2534, 2539, 3198, 3421, 3570, 3695, 3719, 3924
- `docs/TOUR.md`: 40
- `interp/collections.go`: 13
- `interp/interp.go`: 1682
- `syntax/ast.go`: 1168

#### `M15.5`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 32
- `docs/HISTORY.md`: 221, 2277, 2532, 3955

#### `M16`

In-repo: [docs/GRAMMAR.md § M16 Result and the error philosophy](GRAMMAR.md#m16-result-and-the-error-philosophy)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 279
- `backend/emit.go`: 1434
- `builtins/builtins.go`: 36, 111, 136, 191
- `check/check.go`: 790, 2391, 2752
- `check/collections_test.go`: 51, 89
- `check/construct.go`: 326
- `check/project.go`: 483
- `check/result_test.go`: 10, 207, 241
- `construct/decltypes.go`: 110
- `construct/types.go`: 99
- `docs/DIAGNOSTICS.md`: 1657
- `docs/GRAMMAR.md`: 28, 415, 422, 696, 828, 2213, 2365, 2652, 3216, 3268
- `docs/HISTORY.md`: 165, 828, 2316-2324, 3445, 3571, 3720
- `errors/errors.go`: 219, 1392, 1398
- `interp/collections.go`: 155
- `interp/collections_test.go`: 84
- `interp/fsreal.go`: 24
- `interp/gym.go`: 1705
- `interp/interp.go`: 1423
- `interp/outcome.go`: 3
- `interp/result_test.go`: 10, 91
- `interp/types.go`: 83
- `syntax/ast.go`: 399
- `syntax/base.go`: 3, 24, 122, 255

#### `M17`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/selfhost_test.go`: 105, 351
- `docs/GRAMMAR.md`: 31, 914, 916, 981, 2174
- `docs/HISTORY.md`: 194, 410, 2325-2333, 2958, 3426, 3696-3698, 3721, 3723
- `migrate/migrate.go`: 72, 143, 190, 212

#### `M17.5`

In-repo: [docs/HISTORY.md § Self-hosting boundary (M11, readable as of M17.5)](HISTORY.md#self-hosting-boundary-m11-readable-as-of-m175)

Cited at:

- `check/selfhost_test.go`: 29, 55, 350
- `docs/HISTORY.md`: 219, 2278-2281, 2334, 2335, 2505, 2510, 2532, 2535, 2547, 3556, 3705, 3952, 3955

#### `M17a`

In-repo: [docs/GRAMMAR.md § M17 string interpolation, multi-line literals, and the method surface](GRAMMAR.md#m17-string-interpolation-multi-line-literals-and-the-method-surface)

Cited at:

- `check/check.go`: 4537
- `docs/GRAMMAR.md`: 916
- `fmt/fmt_test.go`: 440, 496
- `migrate/migrate.go`: 65, 142
- `migrate/migrate_test.go`: 132
- `syntax/ast.go`: 1028, 1059
- `syntax/body.go`: 487, 1653, 1837, 1855
- `syntax/body_test.go`: 776, 860
- `syntax/lex.go`: 451, 461, 627, 750
- `syntax/lex_test.go`: 408
- `syntax/tok.go`: 339, 368, 373

#### `M17b`

In-repo: [docs/GRAMMAR.md § M17b method surface](GRAMMAR.md#m17b-method-surface)

Cited at:

- `backend/emit.go`: 1325
- `backend/emit_test.go`: 616
- `check/check.go`: 1709, 4336
- `check/check_test.go`: 675, 746
- `check/proof_test.go`: 297
- `check/vc.go`: 1311, 2369
- `docs/GRAMMAR.md`: 528, 529, 538, 687, 917, 950, 974, 986, 1018, 3978
- `fmt/fmt_test.go`: 520
- `interp/collections.go`: 206
- `interp/interp.go`: 1840
- `interp/interp_test.go`: 1034, 1061
- `interp/strmethods.go`: 139, 166, 183

#### `M18`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `docs/GRAMMAR.md`: 1347

#### `M18a`

In-repo: [docs/GRAMMAR.md § M18a capability interfaces](GRAMMAR.md#m18a-capability-interfaces)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 224
- `check/check.go`: 56, 657, 3205, 3214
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
- `docs/DIAGNOSTICS.md`: 807
- `docs/GRAMMAR.md`: 40, 221, 1071, 1193, 1201, 1543, 1875, 1880, 2229, 2240
- `docs/HISTORY.md`: 231, 257, 326, 2336-2343, 2490, 2492, 2634, 2654, 2841, 3144, 3196, 3446, 3539, 3545, 3676, 3917
- `errors/errors.go`: 229, 2291
- `fmt/fmt_test.go`: 572
- `syntax/ast.go`: 435, 480, 510, 641
- `syntax/base.go`: 326, 338, 359
- `syntax/parse_test.go`: 736
- `syntax/tok.go`: 98, 147

#### `M18b`

In-repo: [docs/GRAMMAR.md § M18b capability worlds](GRAMMAR.md#m18b-capability-worlds)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225
- `check/audit.go`: 15
- `check/check.go`: 3217
- `cmd/belay/main_test.go`: 1042
- `cmd/belay/run.go`: 361
- `docs/DIAGNOSTICS.md`: 2470
- `docs/GRAMMAR.md`: 45, 72, 221, 1200, 1202, 1203, 1212
- `docs/HISTORY.md`: 254, 269, 2344-2351, 2643, 2884, 2934, 3544, 3679, 3843
- `errors/errors.go`: 233
- `fmt/fmt_test.go`: 640
- `interp/gym.go`: 212, 658
- `interp/program.go`: 87, 137, 401, 645
- `syntax/ast.go`: 544
- `syntax/base.go`: 338, 828
- `syntax/parse.go`: 1362
- `syntax/parse_test.go`: 853
- `syntax/tok.go`: 103, 154

#### `M19`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `backend/emit.go`: 1421, 1668, 1864
- `check/admission.go`: 24
- `check/admission_test.go`: 15
- `check/check.go`: 60, 2348, 2449, 2611, 2725, 2740
- `check/summary.go`: 22
- `check/testutil_test.go`: 67
- `check/vc.go`: 2774
- `cmd/belay/main_test.go`: 1470
- `construct/program.go`: 19
- `docs/DIAGNOSTICS.md`: 1491
- `docs/GRAMMAR.md`: 49, 67-69, 222, 490, 1299, 1363, 1378, 1571, 2111
- `docs/HISTORY.md`: 300, 310, 318, 380, 2227, 2353-2360, 3457, 3460, 3540, 3542, 3672
- `errors/errors.go`: 241, 2680, 2693, 2706, 2718, 2730, 2746, 2763, 2780
- `fmt/fmt.go`: 60
- `interp/interp.go`: 1413, 1490
- `interp/program.go`: 189
- `migrate/migrate.go`: 691
- `migrate/migrate_test.go`: 228, 257
- `syntax/ast.go`: 10, 24, 37
- `syntax/module_test.go`: 12
- `syntax/parse.go`: 59, 185, 232, 250
- `syntax/tok.go`: 105, 156

#### `M20`

In-repo: [docs/GRAMMAR.md § M20 parametric verbs and functions](GRAMMAR.md#m20-parametric-verbs-and-functions)

Cited at:

- `.redteam/fixtures/waves/harness/harness_test.go`: 225, 257, 262, 267, 300
- `backend/emit.go`: 63, 851, 1880
- `backend/emit_test.go`: 85, 141
- `check/baseimpl_test.go`: 12
- `check/check.go`: 26, 571, 576, 597, 834, 1620, 2900, 3107
- `check/check_test.go`: 494
- `check/generics_test.go`: 107
- `check/interfaces.go`: 124, 194
- `check/project.go`: 1099, 1276, 1284, 1306
- `check/proof.go`: 1203, 1213
- `check/vc.go`: 855, 1876, 2714
- `check/vocabulary.go`: 90
- `cmd/belay/build.go`: 311
- `construct/fnlike.go`: 9
- `construct/interfaces.go`: 97, 238, 620, 837
- `construct/types.go`: 27, 40, 342
- `docs/GRAMMAR.md`: 53, 78, 89, 1495, 1545, 1828, 1830, 2082, 2229, 2233, 2332
- `docs/HISTORY.md`: 321, 440, 2361-2373, 3413, 3443, 3448, 3459, 3462, 3470, 3477, 3485, 3487, 3551, 3558
- `errors/errors.go`: 841, 853
- `interp/interp.go`: 729
- `interp/program.go`: 16
- `syntax/ast.go`: 635, 703, 908
- `syntax/base.go`: 344, 350, 556, 652, 712, 720
- `syntax/generics_test.go`: 11, 150, 198
- `syntax/lex.go`: 240
- `syntax/parse.go`: 1787, 2218, 2562
- `syntax/tok.go`: 48

#### `M22`

In-repo: [docs/GRAMMAR.md § M22 the soundness arc](GRAMMAR.md#m22-the-soundness-arc)

Cited at:

- `backend/emit.go`: 184
- `backend/missing_data_test.go`: 10
- `check/audit.go`: 16
- `check/audit_test.go`: 42
- `check/bitblast_test.go`: 106, 148, 188
- `check/check.go`: 20, 76, 270, 543, 580, 751, 1754, 1816, 2067, 3074, 3092, 3308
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
- `docs/GRAMMAR.md`: 58, 1782, 1786, 1882, 1975, 1977, 2044, 2133, 2652, 2798, 5752
- `docs/HISTORY.md`: 341, 390, 436, 786, 1406, 1641, 2374-2384, 2436, 3494, 3509, 3650, 3797
- `docs/TOUR.md`: 67, 74
- `interp/fsreal.go`: 24, 390
- `interp/gym.go`: 1036, 1069, 1157
- `interp/interp_test.go`: 100
- `interp/real_fs_test.go`: 91
- `interp/redteam_missing_test.go`: 9
- `syntax/base.go`: 23, 256

#### `M23`

In-repo: [docs/GRAMMAR.md § M23 the tooling arc](GRAMMAR.md#m23-the-tooling-arc)

Cited at:

- `check/check.go`: 68, 586, 1350
- `check/check_test.go`: 142, 772, 818
- `check/contractclaim.go`: 195
- `check/vocabulary.go`: 24, 89
- `docs/GRAMMAR.md`: 60, 2076, 2078, 2133, 2791
- `docs/HISTORY.md`: 368, 390, 2385-2389, 3467, 3498, 3641

#### `M24`

In-repo: [docs/GRAMMAR.md § M24 the cleanup batch](GRAMMAR.md#m24-the-cleanup-batch)

Cited at:

- `check/baseimpl_test.go`: 73
- `check/check.go`: 71, 533
- `check/interfaces.go`: 127
- `check/namedarg.go`: 8
- `check/typename.go`: 11, 74
- `check/valuecall.go`: 29
- `check/worlds_test.go`: 109
- `docs/DIAGNOSTICS.md`: 948, 2335
- `docs/GRAMMAR.md`: 92, 149, 1122, 1541, 1953, 2131, 2133, 2188, 3311
- `docs/HISTORY.md`: 390, 417, 3501, 3505
- `errors/errors.go`: 250, 256
- `syntax/conditions.go`: 31

#### `M25`

In-repo: [docs/GRAMMAR.md § M25 Base condition verbs in value position](GRAMMAR.md#m25-base-condition-verbs-in-value-position)

Cited at:

- `backend/emit.go`: 1213, 1293, 1694
- `check/check.go`: 2056, 2884
- `check/value_position_test.go`: 10, 111, 159
- `check/valuecall.go`: 12, 16
- `docs/GRAMMAR.md`: 297, 298, 2048, 2178, 2180, 2209, 2212, 2216
- `docs/HISTORY.md`: 412, 424, 426, 436, 2390-2392, 2600, 2677, 3519, 3522
- `errors/errors.go`: 797
- `interp/interp.go`: 972, 1560
- `interp/valuecall_test.go`: 7, 76

#### `M26`

In-repo: [docs/GRAMMAR.md § M26 the wave-2 fix arc](GRAMMAR.md#m26-the-wave-2-fix-arc)

Cited at:

- `backend/records.go`: 63, 140
- `check/audit.go`: 16, 86
- `check/audit_test.go`: 25, 81
- `check/chan_test.go`: 117
- `check/check.go`: 357, 398, 781, 914, 1400, 2858, 3385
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
- `cmd/belay/main.go`: 815
- `cmd/belay/main_test.go`: 643, 658
- `construct/dispatch.go`: 18
- `construct/interfaces.go`: 474, 616, 916, 918
- `construct/namedarg.go`: 41
- `docs/GRAMMAR.md`: 160, 1132, 1273, 1798, 1801, 2021, 2224, 2226, 2383, 2644, 2782, 2818, 3027, 5752
- `docs/HISTORY.md`: 243, 288, 433, 510, 731, 798, 1018, 1406, 1641, 2352, 2393-2399, 2640, 2938, 3504, 3510, 3559, 3562, 3564, 3801
- `errors/errors.go`: 829, 2096, 2361
- `interp/gym.go`: 638, 661
- `interp/interp_test.go`: 329
- `interp/program.go`: 675
- `interp/records.go`: 38, 212, 399
- `interp/records_test.go`: 215, 240
- `migrate/migrate.go`: 47, 460
- `migrate/migrate_test.go`: 462, 516

#### `M27`

In-repo: [docs/GRAMMAR.md § M27 typed channels](GRAMMAR.md#m27-typed-channels)

Cited at:

- `backend/channels.go`: 5, 21
- `backend/emit.go`: 131
- `check/chan_test.go`: 12, 14, 84, 202, 206
- `check/check.go`: 3279, 3497, 3509, 3522
- `construct/types.go`: 113
- `docs/GRAMMAR.md`: 2286, 2288, 2390, 2399, 2408, 2412, 2421, 2545
- `docs/HISTORY.md`: 477, 479, 517, 526, 533, 564, 2400-2407, 3005, 3182, 3415, 3416, 3419, 3449, 3452, 3473, 3479, 3482, 3572, 3576, 3582, 3592, 3648, 3893, 3900
- `interp/gym.go`: 118, 1667, 1703
- `interp/outcome.go`: 46
- `interp/value.go`: 282
- `syntax/base.go`: 119, 210, 265, 550, 834
- `syntax/chan_test.go`: 11

#### `M28`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `check/chan_test.go`: 210
- `docs/HISTORY.md`: 482, 3185, 3906
- `interp/chan_test.go`: 29

#### `M28a`

In-repo: [docs/GRAMMAR.md § M28a deterministic concurrency](GRAMMAR.md#m28a-deterministic-concurrency)

Cited at:

- `backend/channels.go`: 5, 6, 33
- `backend/emit.go`: 144
- `check/check.go`: 3289, 3657, 3663, 3673
- `construct/types.go`: 160, 164
- `docs/DIAGNOSTICS.md`: 381
- `docs/GRAMMAR.md`: 2377, 2404, 2408, 2419, 2421, 2574, 2580, 2746
- `docs/HISTORY.md`: 508, 522, 524, 531, 533, 591, 693, 2408-2414, 3416, 3419, 3445, 3474, 3479, 3480, 3567, 3576, 3577, 3580, 3584, 3592
- `errors/errors.go`: 264
- `interp/chan_test.go`: 82, 88
- `interp/gym.go`: 54, 114, 148, 150, 1664, 1703, 1710, 1887
- `interp/interp.go`: 37, 83, 172
- `interp/sched.go`: 10
- `interp/value.go`: 291
- `syntax/base.go`: 182, 216, 598, 835

#### `M28b`

In-repo: [docs/GRAMMAR.md § M28b real-fs worlds: declared roots](GRAMMAR.md#m28b-real-fs-worlds-declared-roots)

Cited at:

- `backend/channels.go`: 94
- `backend/emit.go`: 183
- `cmd/belay/run.go`: 360
- `cmd/belay/run_test.go`: 183
- `cmd/belay/secrets_unlock_test.go`: 41
- `cmd/belay/serve.go`: 634
- `construct/worlds.go`: 26
- `docs/DIAGNOSTICS.md`: 594
- `docs/GRAMMAR.md`: 72, 1224, 1239, 1296, 2032, 2424, 2571, 2576, 2578, 2644, 2663, 2958
- `docs/HISTORY.md`: 49, 472, 589, 593, 595, 640, 643, 906, 2348, 2415-2420, 2449, 3418, 3419, 3594, 3604, 3629
- `errors/errors.go`: 268, 1045
- `fmt/fmt.go`: 453
- `fmt/fmt_test.go`: 662
- `interp/fsreal.go`: 3, 390
- `interp/fsreal_other.go`: 8
- `interp/gym.go`: 111, 1034
- `interp/osconfine_other.go`: 6, 78
- `interp/osconfine_windows.go`: 12
- `interp/program.go`: 107, 551
- `interp/real_fs_test.go`: 3
- `syntax/ast.go`: 564, 597
- `syntax/parse.go`: 1362, 1400, 1502
- `syntax/parse_test.go`: 899

#### `M29`

In-repo: [docs/GRAMMAR.md § M29 belay test](GRAMMAR.md#m29-belay-test)

Cited at:

- `cmd/belay/test.go`: 20
- `docs/GRAMMAR.md`: 2673, 2675, 2706
- `docs/HISTORY.md`: 51, 646, 648, 675, 712, 2421-2427, 3377, 3632, 3651
- `interp/lawsample.go`: 12

#### `M30`

In-repo: [docs/GRAMMAR.md § M30 the wave-3 fix arc: one gate, three doors](GRAMMAR.md#m30-the-wave-3-fix-arc-one-gate-three-doors)

Cited at:

- `check/audit.go`: 58, 87, 220
- `check/audit_root_test.go`: 31, 131, 158
- `check/check.go`: 88, 356, 3809
- `check/contractclaim.go`: 65, 175, 194
- `check/contractclaim_test.go`: 33
- `check/interfaces.go`: 36
- `check/policy.go`: 236
- `check/project.go`: 662
- `check/summary.go`: 36
- `check/vc.go`: 2800
- `cmd/belay/audit_root_test.go`: 49
- `cmd/belay/build.go`: 158
- `cmd/belay/gate.go`: 12, 17
- `cmd/belay/main_test.go`: 1125
- `cmd/belay/run.go`: 330, 336
- `cmd/belay/test.go`: 50, 81, 241, 345, 370
- `cmd/belay/wave3_gate_test.go`: 10
- `cmd/belay/wave3_sampler_test.go`: 9
- `construct/namedarg.go`: 32, 33
- `docs/GRAMMAR.md`: 2707, 2752, 2766
- `docs/HISTORY.md`: 655, 675, 714, 717, 741, 873, 2428-2436, 3379, 3380, 3496, 3506, 3510, 3633, 3651
- `errors/errors.go`: 2131
- `interp/fsreal.go`: 495
- `migrate/migrate.go`: 482, 484
- `migrate/migrate_test.go`: 286, 382, 462

#### `M31`

In-repo: [docs/GRAMMAR.md § M31 the ergonomic slice](GRAMMAR.md#m31-the-ergonomic-slice)

Cited at:

- `backend/emit.go`: 1056
- `backend/emit_test.go`: 637
- `check/check.go`: 945, 1216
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
- `docs/GRAMMAR.md`: 243, 246, 277, 446, 447, 880, 881, 2045, 2046, 2212, 2214, 2216, 2842, 2844, 2849, 2950, 3067
- `docs/HISTORY.md`: 188, 426, 811, 813, 1016, 2437-2445, 3465, 3562, 3660-3662, 3713
- `errors/errors.go`: 925
- `fmt/fmt_test.go`: 188
- `interp/foreign.go`: 75
- `interp/interp.go`: 408
- `interp/interp_test.go`: 1109
- `syntax/ast.go`: 798, 1146
- `syntax/body.go`: 24, 27, 60, 73, 117, 134, 464, 542, 1201
- `syntax/body_test.go`: 110, 575, 613, 642, 704, 899, 915
- `syntax/tok.go`: 24

#### `M32`

In-repo: [docs/GRAMMAR.md § M32 OS-level confinement: Landlock foreigns and openat2 real fs](GRAMMAR.md#m32-os-level-confinement-landlock-foreigns-and-openat2-real-fs)

Cited at:

- `cmd/belay/main.go`: 158
- `cmd/belay/shim_test.go`: 11
- `docs/GRAMMAR.md`: 2021, 2022, 2032, 2279, 2914, 2916, 2923, 2959, 4860
- `docs/HISTORY.md`: 468, 472, 629, 633, 807, 871, 873, 918, 2446-2452, 3365, 3366, 3607, 3609, 3612, 3614, 3625, 3627, 3629, 3636
- `errors/errors.go`: 1080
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
- `check/check.go`: 561
- `check/construct.go`: 288
- `check/contractclaim.go`: 353
- `check/interfaces.go`: 38
- `check/obligations.go`: 13, 25
- `check/obligations_test.go`: 35
- `check/summary.go`: 103
- `check/types_test.go`: 40, 364, 382, 403
- `cmd/belay/m34_test.go`: 74
- `cmd/belay/m40_discharge_test.go`: 30, 74
- `cmd/belay/main.go`: 704, 715, 751
- `cmd/belay/main_test.go`: 1149, 1170, 1238, 1336, 1363
- `docs/GRAMMAR.md`: 3003, 3005, 3051, 3069, 3094, 3125, 3195, 3238, 5855
- `docs/HISTORY.md`: 933, 935, 942, 990, 1074, 1104, 2453-2456, 2460-2462, 3310, 3523, 3644
- `errors/errors.go`: 577
- `errors/errors_test.go`: 154

#### `M34`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `backend/emit_test.go`: 82, 526
- `check/check.go`: 567, 896, 3052
- `check/construct.go`: 296, 310, 593
- `check/project.go`: 1395, 1444
- `check/scope.go`: 1234
- `check/summary.go`: 25, 103
- `check/vc.go`: 1796, 2783, 2784
- `cmd/belay/build.go`: 161
- `cmd/belay/gate.go`: 21, 44
- `cmd/belay/m40_discharge_test.go`: 29
- `cmd/belay/main.go`: 375
- `cmd/belay/test.go`: 107
- `docs/GRAMMAR.md`: 1810, 1814, 2740, 3052, 3085, 3096, 3113, 3143, 3154, 3156, 3184, 5721, 5752
- `docs/HISTORY.md`: 1008, 1011, 1013, 1072, 1075, 1087, 1095, 1406, 1641, 2263, 2456-2459, 3805
- `interp/types.go`: 151

#### `M36`

In-repo: [docs/GRAMMAR.md § M36a identity types](GRAMMAR.md#m36a-identity-types)

Cited at:

- `construct/scope.go`: 211
- `docs/TOUR.md`: 24

#### `M36a`

In-repo: [docs/GRAMMAR.md § M36a identity types](GRAMMAR.md#m36a-identity-types)

Cited at:

- `backend/differential_test.go`: 24
- `backend/missing_data_test.go`: 21
- `check/chan_test.go`: 50
- `check/check.go`: 90, 317, 376, 477, 2700
- `check/interfaces.go`: 32
- `check/project.go`: 419
- `check/proof.go`: 1131
- `check/scope.go`: 258
- `check/scope_test.go`: 116
- `check/typename.go`: 256, 267
- `check/worlds.go`: 144
- `cmd/belay/run.go`: 225
- `cmd/belay/run_test.go`: 282
- `construct/interfaces.go`: 24, 83, 431, 465
- `construct/roles.go`: 5
- `docs/DIAGNOSTICS.md`: 787, 1001, 2010, 2094
- `docs/GRAMMAR.md`: 2302, 2303, 3337, 3364, 3386, 3403, 3427
- `docs/HISTORY.md`: 1221
- `errors/errors.go`: 292, 301, 305, 312, 2434, 2637, 2673
- `interp/gym.go`: 165, 257, 337, 840, 928
- `interp/identity.go`: 11
- `interp/interp.go`: 183
- `interp/program.go`: 414
- `interp/value.go`: 352, 383
- `syntax/ast.go`: 90, 160, 171, 181, 460, 464, 537, 540, 1075
- `syntax/base.go`: 133, 221, 415, 480, 859
- `syntax/body.go`: 303, 2011
- `syntax/parse.go`: 456, 732, 762, 1220, 1659
- `syntax/parse_test.go`: 987

#### `M36b`

In-repo: [docs/GRAMMAR.md § M36b scoped authority, the blanket, and CSRF-by-type](GRAMMAR.md#m36b-scoped-authority-the-blanket-and-csrf-by-type)

Cited at:

- `check/check.go`: 95, 299, 330, 482, 853, 1972, 2832, 3013, 3241
- `check/identity.go`: 40
- `check/obligations.go`: 59, 86
- `check/project.go`: 40, 695
- `check/scope.go`: 258, 1897, 2047
- `check/scope_test.go`: 116, 144, 228
- `check/summary.go`: 108, 153
- `check/typename.go`: 171, 268, 307, 354
- `cmd/belay/main_test.go`: 1118
- `cmd/belay/run_test.go`: 41
- `construct/interfaces.go`: 471, 488
- `construct/scope.go`: 10
- `docs/DIAGNOSTICS.md`: 2010, 2094
- `docs/GRAMMAR.md`: 3342, 3352, 3386, 3394, 3403, 3414, 3424, 3425, 3524, 3526, 5265, 5783
- `docs/HISTORY.md`: 1156, 1167-1178, 1212, 1501, 3215
- `errors/errors.go`: 305, 312, 2615, 2638, 2674
- `interp/gym.go`: 194, 260, 337, 683
- `interp/interp.go`: 1700
- `interp/program.go`: 541
- `interp/rowstore.go`: 167
- `interp/scope.go`: 10
- `interp/scope_test.go`: 8
- `interp/scratchdb.go`: 20
- `interp/value.go`: 352, 365, 387
- `syntax/ast.go`: 91, 96, 168, 183
- `syntax/base.go`: 168, 221, 283, 304
- `syntax/parse.go`: 764

#### `M36c`

In-repo: [docs/GRAMMAR.md § M36c the production auth foreign](GRAMMAR.md#m36c-the-production-auth-foreign)

Cited at:

- `check/auth_core_audit_test.go`: 37
- `check/identity.go`: 59, 89
- `check/identity_test.go`: 170
- `cmd/belay/run.go`: 540
- `docs/GRAMMAR.md`: 3513, 5288, 5290
- `docs/HISTORY.md`: 1182, 1224, 1312, 1321-1331, 3429, 3433, 3434, 3438
- `interp/foreign.go`: 356
- `interp/gym.go`: 200
- `interp/identity.go`: 14, 120
- `interp/identity_core.go`: 11
- `interp/value.go`: 403
- `syntax/base.go`: 420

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
- `docs/GRAMMAR.md`: 5395
- `docs/HISTORY.md`: 1366, 1375-1385, 1389, 3261, 3431, 3435, 3436, 3438, 3512, 3638
- `errors/errors.go`: 2111
- `interp/foreign.go`: 96, 228, 293, 506
- `interp/identity_core.go`: 237
- `interp/m37_test.go`: 14, 79, 103

#### `M38`

In-repo: [docs/AUTH-AUDIT.md § Constraints on the Verify boundary (M38)](AUTH-AUDIT.md#constraints-on-the-verify-boundary-m38)

Cited at:

- `authcore/authcore_test.go`: 80, 106, 225
- `cmd/belay/policy_test.go`: 160
- `docs/AUTH-AUDIT.md`: 56, 75, 164, 322
- `docs/GRAMMAR.md`: 5694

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
- `cmd/belay/main.go`: 585, 855, 971
- `cmd/belay/policy.go`: 13
- `cmd/belay/policy_test.go`: 19, 236
- `cmd/belay/run.go`: 263, 612
- `cmd/belay/run_test.go`: 208, 223, 241
- `docs/DIAGNOSTICS.md`: 1431
- `docs/GRAMMAR.md`: 1734, 1740, 5364, 5651, 5653, 5893, 6122
- `docs/HISTORY.md`: 1394, 1396, 1403-1414, 2911, 3361, 3382, 3513, 3781, 3787
- `errors/errors.go`: 283, 1433

#### `M39b`

In-repo: [docs/GRAMMAR.md § M39 the policy file (human grants are files, not flags)](GRAMMAR.md#m39-the-policy-file-human-grants-are-files-not-flags)

Cited at:

- `docs/GRAMMAR.md`: 5370
- `docs/HISTORY.md`: 2916

#### `M40`

In-repo: [docs/GRAMMAR.md § M40 the trust root is bounded by the repository (final)](GRAMMAR.md#m40-the-trust-root-is-bounded-by-the-repository-final)

Cited at:

- `check/audit.go`: 201, 226
- `check/audit_root_test.go`: 54
- `check/check.go`: 407, 447, 3826
- `check/m40_discharge_test.go`: 10
- `check/m40_scope_decl_test.go`: 10
- `check/m40_scope_spawn_test.go`: 10
- `check/policy.go`: 93, 242
- `check/policy_test.go`: 101
- `check/project.go`: 1404
- `check/scope.go`: 883, 2011, 2072
- `check/vc.go`: 1808
- `check/w40_fixtures_test.go`: 12, 57
- `cmd/belay/build.go`: 158
- `cmd/belay/build_test.go`: 339, 341
- `cmd/belay/m40_discharge_test.go`: 13
- `cmd/belay/policy_test.go`: 53, 113
- `cmd/belay/test.go`: 102
- `cmd/belay/w40_gate_test.go`: 12
- `cmd/belay/wave3_gate_test.go`: 10, 15, 62
- `construct/interfaces.go`: 105, 158, 242, 269, 642
- `docs/GRAMMAR.md`: 2734, 3156, 5707, 5716, 5718, 5765, 5767, 5893
- `docs/HISTORY.md`: 742, 1170, 1407, 1430, 1432, 1448-1461
- `errors/errors.go`: 565, 1438, 2079

#### `M41`

In-repo: [docs/GRAMMAR.md § M34 the discharge rule is enforced at every call site](GRAMMAR.md#m34-the-discharge-rule-is-enforced-at-every-call-site)

Cited at:

- `docs/GRAMMAR.md`: 1719, 2019, 3087
- `docs/HISTORY.md`: 358, 1118

#### `M42`

In-repo: [docs/GRAMMAR.md § M42 the request artifact: authority needs are legible](GRAMMAR.md#m42-the-request-artifact-authority-needs-are-legible)

Cited at:

- `check/check.go`: 82, 547
- `check/defaults.go`: 3
- `check/defaults_test.go`: 12
- `check/grants.go`: 13
- `check/headline.go`: 11
- `check/obligations.go`: 37, 62, 181
- `check/policy.go`: 78, 196
- `cmd/belay/main.go`: 613, 677, 683
- `cmd/belay/main_test.go`: 1218
- `cmd/belay/policy.go`: 21, 48
- `cmd/belay/run.go`: 600
- `cmd/belay/run_test.go`: 240
- `cmd/belay/serve.go`: 1009
- `construct/worlds.go`: 27
- `docs/GRAMMAR.md`: 3795, 5844, 5846, 5909, 5973, 6100, 6102, 6146, 6164, 6171
- `docs/HISTORY.md`: 1263, 1539, 1541, 1550-1557, 1565, 1574-1580, 1586, 1596-1603, 1609, 1619-1624, 1626, 3384, 3515, 3525, 3529, 3534
- `errors/errors.go`: 1486, 1539

#### `M43`

In-repo: [docs/GRAMMAR.md § M43 the ledger is structural and the verdict is content-bound](GRAMMAR.md#m43-the-ledger-is-structural-and-the-verdict-is-content-bound)

Cited at:

- `cmd/belay/main.go`: 899, 999
- `docs/DIAGNOSTICS.md`: 2447
- `docs/GRAMMAR.md`: 1775, 6071, 6073, 6078, 6217
- `docs/HISTORY.md`: 1631, 1633, 1638-1643
- `errors/errors.go`: 316, 1469
- `telemetry/telemetry_test.go`: 10

#### `M44`

In-repo: [docs/GRAMMAR.md § Status: M44 (telemetry — the tool that checks everything sends nothing)](GRAMMAR.md#status-m44-telemetry--the-tool-that-checks-everything-sends-nothing)

Cited at:

- `cmd/belay/main.go`: 175
- `cmd/belay/new.go`: 49
- `cmd/belay/run.go`: 140
- `cmd/belay/serve.go`: 190, 1229
- `cmd/belay/shim_test.go`: 15
- `docs/GRAMMAR.md`: 4, 5550, 6173, 6175, 6238
- `docs/HISTORY.md`: 40, 1645, 1647, 1653-1660, 3367, 3368, 3370, 3372, 3375, 3376
- `telemetry/telemetry.go`: 1

### Typed foreign seam (TF)

#### `TF-1`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `check/audit.go`: 391
- `check/check.go`: 370
- `check/contractclaim.go`: 34, 136
- `check/z3.go`: 40
- `cmd/belay/refs.go`: 363
- `docs/DATA-PLANE-AUDIT.md`: 52
- `docs/GRAMMAR.md`: 1918
- `syntax/ast.go`: 134
- `syntax/parse.go`: 558

#### `TF-2`

In-repo: [docs/GRAMMAR.md § Ambiguities resolved while implementing M1 surface syntax](GRAMMAR.md#ambiguities-resolved-while-implementing-m1-surface-syntax)

Cited at:

- `check/check.go`: 111, 500
- `check/construct.go`: 610
- `check/project.go`: 247
- `check/runloop.go`: 436
- `construct/taint.go`: 328
- `docs/GRAMMAR.md`: 1929
- `docs/SKILLS.md`: 161
- `interp/foreign.go`: 703
- `interp/foreign_shape_test.go`: 10
- `interp/interp.go`: 1648
- `syntax/ast.go`: 139
- `syntax/parse.go`: 552

#### `TF-3`

In-repo: [docs/DATA-PLANE-AUDIT.md § The typed foreign seam (TF-1..TF-3)](DATA-PLANE-AUDIT.md#the-typed-foreign-seam-tf-1tf-3)

Cited at:

- `cmd/belay/foreign_conformance_test.go`: 13
- `docs/DATA-PLANE-AUDIT.md`: 52

#### `TF-4`

In-repo: [docs/GRAMMAR.md § NT-1: Decimal<scale> — exact fixed point, type-level scale](GRAMMAR.md#nt-1-decimalscale--exact-fixed-point-type-level-scale)

Cited at:

- `check/bodydecl.go`: 130
- `docs/GRAMMAR.md`: 1936, 4274
- `docs/TOUR.md`: 49, 89
- `interp/decimal_capture_test.go`: 12, 47, 79
- `interp/foreign.go`: 797
- `interp/interp.go`: 1648
- `interp/net.go`: 116
- `interp/route.go`: 505

### Net capability (NET)

#### `NET-1`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 157
- `backend/net_build_test.go`: 3
- `check/check.go`: 2845, 3028, 3033, 3250
- `check/net.go`: 3
- `check/net_test.go`: 3
- `cmd/belay/net_decode_hook_test.go`: 3
- `cmd/belay/serve.go`: 1816
- `construct/hosts_test.go`: 9
- `construct/interfaces.go`: 74, 78, 1010
- `docs/GRAMMAR.md`: 5563, 5578, 5596, 5603, 5612, 5649
- `docs/SKILLS.md`: 251
- `fmt/net_hosts_test.go`: 5
- `interp/gym.go`: 958, 960
- `interp/interp.go`: 48, 100, 1708, 1716
- `interp/interp_test.go`: 320
- `interp/net.go`: 3, 28, 118
- `interp/net_decode_test.go`: 3
- `interp/net_test.go`: 3
- `syntax/ast.go`: 522, 529
- `syntax/base.go`: 152, 520
- `syntax/net_base_test.go`: 5
- `syntax/net_hosts_test.go`: 8
- `syntax/parse.go`: 1667, 1709

#### `NET-2`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `backend/emit.go`: 158, 163, 860, 1413, 1532, 2271
- `backend/net_build_test.go`: 4, 41
- `backend/net_evidence_test.go`: 3
- `backend/net_lower_test.go`: 3, 196, 198, 224
- `check/net_audit_test.go`: 3
- `cmd/belay-net/main.go`: 1
- `docs/GRAMMAR.md`: 5567, 5599, 5613, 5617, 5649
- `interp/gym.go`: 226
- `interp/interp_test.go`: 321
- `interp/net.go`: 6, 150
- `interp/net_harness_test.go`: 3

#### `NET-3`

In-repo: [docs/GRAMMAR.md § NET-1 the net capability (the host scope)](GRAMMAR.md#net-1-the-net-capability-the-host-scope)

Cited at:

- `.redteam/p12/goprobe/pack_test.go`: 8
- `check/net_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5641
- `interp/net_pack_test.go`: 3

#### `NET-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/gym.go`: 844
- `interp/net_test.go`: 85

### Auth pack (AP)

#### `AP-1`

In-repo: [docs/GRAMMAR.md § The kernel session store (AP-1)](GRAMMAR.md#the-kernel-session-store-ap-1)

Cited at:

- `backend/asan_session_test.go`: 3
- `docs/GRAMMAR.md`: 5433, 5464, 7275
- `interp/gym.go`: 194
- `interp/identity.go`: 418
- `interp/session_ap1_test.go`: 32, 59, 75, 89, 107, 117, 130
- `interp/value.go`: 394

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
- `docs/GRAMMAR.md`: 3431, 3434, 3446, 5468, 7250, 7259, 7298
- `docs/HISTORY.md`: 2159
- `docs/SKILLS.md`: 224
- `interp/authcore_mint_test.go`: 5
- `interp/identity.go`: 137, 245, 335, 339
- `interp/identity_core.go`: 59
- `interp/login_principal_test.go`: 8
- `interp/verify_test.go`: 8
- `syntax/base.go`: 426, 435

#### `AP-3`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `backend/identity_ap3_test.go`: 3
- `backend/route_emit.go`: 157
- `docs/GRAMMAR.md`: 5468, 5472, 5474, 7286, 7288
- `interp/ap3_test.go`: 8
- `interp/freshness.go`: 3
- `interp/identity.go`: 188, 199
- `interp/identity_core.go`: 178
- `interp/route.go`: 97, 888
- `syntax/base.go`: 466
- `syntax/conditions.go`: 86

#### `AP-4`

In-repo: [docs/GRAMMAR.md § The lifecycle verbs and the freshness window (AP-3)](GRAMMAR.md#the-lifecycle-verbs-and-the-freshness-window-ap-3)

Cited at:

- `check/belay_auth_pack_test.go`: 3
- `docs/GRAMMAR.md`: 5508, 5534
- `interp/belay_auth_pack_test.go`: 3

### Scaffolder (SC)

#### `SC-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 3
- `cmd/belay/new_test.go`: 3
- `docs/GRAMMAR.md`: 5543
- `docs/SKILLS.md`: 232

### Map record keys (RK)

#### `RK-1`

In-repo: [docs/GRAMMAR.md § M15 collections and comprehensions](GRAMMAR.md#m15-collections-and-comprehensions)

Cited at:

- `check/check.go`: 2200
- `check/record_keys_test.go`: 10, 39, 65
- `check/typename.go`: 197
- `docs/GRAMMAR.md`: 742
- `interp/collections.go`: 414, 515, 555
- `interp/record_key_test.go`: 5, 30

### Iteration arc (IT)

#### `IT-1`

In-repo: [docs/GRAMMAR.md § IT-1 the collection loop (the default iteration shape)](GRAMMAR.md#it-1-the-collection-loop-the-default-iteration-shape)

Cited at:

- `backend/collections.go`: 55
- `backend/loop_test.go`: 16
- `check/check.go`: 1022
- `check/loop_test.go`: 10, 128, 130
- `docs/DIAGNOSTICS.md`: 855, 902
- `docs/GRAMMAR.md`: 6247, 6498
- `docs/HISTORY.md`: 1760, 1816, 2859
- `errors/errors.go`: 349, 356, 957, 970
- `interp/interp.go`: 415
- `interp/loop_test.go`: 79
- `syntax/ast.go`: 962, 968
- `syntax/body.go`: 710, 711
- `syntax/parse.go`: 49

#### `IT-2`

In-repo: [docs/GRAMMAR.md § IT-2 the counted loop's bound (at_most is the contract)](GRAMMAR.md#it-2-the-counted-loops-bound-at_most-is-the-contract)

Cited at:

- `backend/collections.go`: 60, 88
- `backend/loop_test.go`: 124
- `check/check.go`: 1029, 1058, 1138
- `check/loop_test.go`: 129, 158
- `check/project.go`: 1047
- `check/proof.go`: 121, 244
- `check/summary.go`: 117, 128
- `docs/DIAGNOSTICS.md`: 924
- `docs/GRAMMAR.md`: 6258, 6499
- `docs/HISTORY.md`: 1758, 1761, 1769-1775, 1816, 2859
- `errors/errors.go`: 362, 987, 1002, 1018
- `interp/interp.go`: 423, 448, 463
- `interp/loop_test.go`: 80, 184
- `syntax/ast.go`: 963, 971
- `syntax/body.go`: 712, 716

#### `IT-3`

In-repo: [docs/GRAMMAR.md § IT-3 the aggregate verbs (count and its siblings)](GRAMMAR.md#it-3-the-aggregate-verbs-count-and-its-siblings)

Cited at:

- `builtins/builtins.go`: 116
- `check/aggregate_test.go`: 10
- `check/check.go`: 99, 491, 4288
- `check/scope.go`: 793, 806, 824, 1133, 1140, 1600, 1612
- `cmd/belay-db-pg/main.go`: 102, 1293
- `cmd/belay-db-pg/main_test.go`: 732
- `cmd/belay-db/aggregate_test.go`: 10
- `cmd/belay-db/main.go`: 1045
- `docs/DIAGNOSTICS.md`: 112
- `docs/GRAMMAR.md`: 4821, 6302, 6329, 6381, 6500
- `docs/HISTORY.md`: 1777, 1779, 1786-1796, 1817, 1820, 2872
- `errors/errors.go`: 369, 2445, 2455
- `internal/dbproto/dbproto.go`: 218, 271
- `interp/aggregate_test.go`: 10, 72
- `interp/collections.go`: 266
- `interp/dbcore.go`: 888
- `interp/gym.go`: 1227, 1251
- `interp/program.go`: 63
- `interp/rowstore.go`: 141
- `interp/scope.go`: 98, 117
- `interp/scratchdb.go`: 491

#### `IT-4`

In-repo: [docs/GRAMMAR.md § IT-4 the iteration arc's honesty pass (the bounded forms are the tested truth)](GRAMMAR.md#it-4-the-iteration-arcs-honesty-pass-the-bounded-forms-are-the-tested-truth)

Cited at:

- `docs/GRAMMAR.md`: 6472, 6474, 6501
- `docs/HISTORY.md`: 1797, 1799, 1801, 1807-1812, 1814, 1817

#### `IT-5`

In-repo: [docs/GRAMMAR.md § IT-5 the runloop](GRAMMAR.md#it-5-the-runloop)

Cited at:

- `backend/runloop_test.go`: 67
- `backend/scheduler_test.go`: 9
- `check/runloop.go`: 16, 153
- `check/runloop_test.go`: 113
- `check/runlooplaw.go`: 11
- `cmd/belay/serve.go`: 1304
- `docs/GRAMMAR.md`: 6502, 6513, 6516, 7216
- `docs/HISTORY.md`: 1813, 1817, 1822, 1824, 1835, 1836
- `docs/SKILLS.md`: 429
- `docs/TOUR.md`: 32, 58
- `interp/loopinbox.go`: 48, 61
- `interp/runloop.go`: 19, 57, 62, 159, 176, 323, 369, 407, 414, 475, 500
- `interp/runloop_test.go`: 297, 321
- `interp/sched.go`: 209

### Multi-file project (MF)

#### `MF-1`

In-repo: [docs/GRAMMAR.md § M19 modules and visibility](GRAMMAR.md#m19-modules-and-visibility)

Cited at:

- `docs/GRAMMAR.md`: 1351, 1366, 1378, 1426, 1484
- `docs/HISTORY.md`: 2186, 2236

#### `MF-2`

In-repo: [docs/HISTORY.md § Status: MF (the multi-file arc — one construct, three consumers)](HISTORY.md#status-mf-the-multi-file-arc--one-construct-three-consumers)

Cited at:

- `check/check.go`: 3765
- `check/spawn_test.go`: 246
- `cmd/belay/multifile_test.go`: 17
- `cmd/belay/test.go`: 172
- `docs/GRAMMAR.md`: 1378, 1426, 1485
- `docs/HISTORY.md`: 2194, 2237
- `interp/program_construct_test.go`: 12

#### `MF-3`

In-repo: [docs/GRAMMAR.md § MF-3 — multi-file execution and the one translation unit](GRAMMAR.md#mf-3--multi-file-execution-and-the-one-translation-unit)

Cited at:

- `backend/differential_test.go`: 61, 122, 392
- `backend/emit_test.go`: 855
- `construct/digest.go`: 26
- `construct/digest_test.go`: 5
- `construct/load.go`: 19
- `docs/GRAMMAR.md`: 1375, 1377, 1379, 1427, 1486
- `docs/HISTORY.md`: 2198, 2201, 2211-2218, 2238

#### `MF-4`

In-repo: [docs/GRAMMAR.md § The multi-file project format (MF-4)](GRAMMAR.md#the-multi-file-project-format-mf-4)

Cited at:

- `cmd/belay/test.go`: 375
- `docs/GRAMMAR.md`: 1366, 1423, 1428, 1487, 2725
- `docs/HISTORY.md`: 2220, 2239

### Deployment transport (RUN)

#### `RUN-1`

In-repo: [docs/GRAMMAR.md § RUN-1: route execution (no sockets)](GRAMMAR.md#run-1-route-execution-no-sockets)

Cited at:

- `backend/emit.go`: 26
- `check/scope.go`: 1775, 1906
- `cmd/belay/run.go`: 640
- `cmd/belay/run_route_test.go`: 8, 92
- `cmd/belay/serve.go`: 9, 1934
- `cmd/belay/serve_test.go`: 23
- `docs/GRAMMAR.md`: 4, 3630, 3757, 3809
- `docs/HISTORY.md`: 40, 1226, 1257, 2496, 3181, 3385, 3387, 3455, 3568, 3586, 3588, 3866
- `interp/route.go`: 12, 39, 48
- `syntax/ast.go`: 100

#### `RUN-2`

In-repo: [docs/GRAMMAR.md § RUN-2: the HTTP listener (deployment transport)](GRAMMAR.md#run-2-the-http-listener-deployment-transport)

Cited at:

- `backend/emit.go`: 26
- `check/defaults.go`: 30
- `check/defaults_test.go`: 82
- `cmd/belay/main.go`: 12
- `cmd/belay/run.go`: 894
- `cmd/belay/run_route_test.go`: 181
- `cmd/belay/serve.go`: 3, 450, 562
- `cmd/belay/serve_test.go`: 22
- `docs/GRAMMAR.md`: 1736, 3706, 3711, 3713, 5671, 6122
- `docs/HISTORY.md`: 1243, 1245, 1409, 3176, 3389, 3393, 3590, 3868
- `interp/identity.go`: 361
- `interp/route.go`: 32, 54, 113, 155, 199, 644
- `interp/route_auth_test.go`: 8

#### `RUN-3`

In-repo: [docs/GRAMMAR.md § RUN-3: real data (the RowStore seam + belay-db)](GRAMMAR.md#run-3-real-data-the-rowstore-seam--belay-db)

Cited at:

- `cmd/belay-db-pg/main.go`: 2
- `cmd/belay-db/main.go`: 2, 70
- `cmd/belay/run.go`: 387, 551, 578
- `docs/GRAMMAR.md`: 1264, 1762, 3809, 4364, 4366, 4836
- `docs/HISTORY.md`: 279, 1265, 1267, 1294, 2497, 3170, 3398, 3401, 3404, 3598, 3600, 3602, 3870
- `errors/errors.go`: 1062
- `interp/dbcore.go`: 3
- `interp/dbpath.go`: 3
- `interp/dbpath_test.go`: 8
- `interp/gym.go`: 35
- `interp/osconfine_linux.go`: 314
- `interp/rowstore.go`: 13

#### `RUN-4`

In-repo: [docs/GRAMMAR.md § RUN-4: confinement + consent (serve reads real data under self-Landlock)](GRAMMAR.md#run-4-confinement--consent-serve-reads-real-data-under-self-landlock)

Cited at:

- `backend/emit.go`: 26
- `cmd/belay/serve.go`: 138, 398, 562, 651
- `cmd/belay/serve_concurrent_test.go`: 350
- `cmd/belay/serve_db_test.go`: 15, 81
- `docs/DEPLOY.md`: 261
- `docs/GRAMMAR.md`: 3, 4, 3810, 3812, 4826, 4831, 4834, 4836
- `docs/HISTORY.md`: 40, 1265, 1290, 1292, 1294, 3178, 3391, 3395, 3397, 3616, 3618, 3621, 3623, 3624, 3627, 3869, 3870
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
- `check/check.go`: 114, 506, 515
- `check/project.go`: 257
- `check/runloop.go`: 252, 262, 447
- `check/testutil_test.go`: 130
- `cmd/belay/pin.go`: 25
- `docs/GRAMMAR.md`: 6626, 6668
- `docs/TOUR.md`: 58, 97
- `interp/runloop.go`: 81
- `sitegen/checkbridge/bridge.go`: 45
- `syntax/runloop_test.go`: 167

#### `TP-2`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/runloop.go`: 270
- `check/testutil_test.go`: 131
- `cmd/belay/main_test.go`: 56, 181
- `cmd/belay/pin.go`: 26, 106, 165
- `docs/GRAMMAR.md`: 6668
- `interp/lawstate.go`: 10
- `interp/program.go`: 275
- `interp/runloop.go`: 82

#### `TP-3`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_minmax_test.go`: 3, 7
- `backend/runloop.go`: 246, 359
- `backend/runloop_test.go`: 303
- `cmd/belay/build.go`: 220
- `cmd/belay/pin_build_test.go`: 11

### Trust arc (TR)

#### `TR-1`

In-repo: [docs/GRAMMAR.md § TR-1: the trust arc opens (document-and-confine)](GRAMMAR.md#tr-1-the-trust-arc-opens-document-and-confine)

Cited at:

- `check/grants.go`: 222
- `check/grants_signed_test.go`: 288
- `cmd/belay/m42_grant_test.go`: 39
- `docs/DATA-PLANE-AUDIT.md`: 234, 262
- `docs/GRAMMAR.md`: 4621, 4906, 5042, 5145, 5982
- `docs/HISTORY.md`: 1662, 1664, 1670-1675, 1729

#### `TR-2`

In-repo: [docs/GRAMMAR.md § TR-2: the signing primitive (canonical claims + HMAC-SHA256)](GRAMMAR.md#tr-2-the-signing-primitive-canonical-claims--hmac-sha256)

Cited at:

- `authcore/claim.go`: 3
- `authcore/signkey.go`: 3
- `check/grants.go`: 79
- `cmd/belay/datatier.go`: 6, 284
- `docs/DATA-PLANE-AUDIT.md`: 180, 207, 319
- `docs/DIAGNOSTICS.md`: 175, 876
- `docs/GRAMMAR.md`: 4909, 4965, 4967, 5038, 5047, 5056, 5079, 5117, 6062, 6065
- `docs/HISTORY.md`: 1603, 1666, 1676, 1678, 1680, 1687-1693, 1709, 1715
- `errors/errors.go`: 323, 330, 1598, 1616
- `interp/dbcore.go`: 1317
- `pack/manifest.go`: 369
- `pack/pack.go`: 36

#### `TR-3`

In-repo: [docs/GRAMMAR.md § TR-3: the attested scope (wire v3)](GRAMMAR.md#tr-3-the-attested-scope-wire-v3)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 20, 81
- `cmd/belay-db-pg/main.go`: 270
- `cmd/belay-db/main.go`: 321
- `cmd/belay-db/main_test.go`: 651
- `cmd/belay/datatier.go`: 3
- `cmd/belay/run.go`: 298
- `cmd/belay/serve.go`: 581, 854
- `docs/DATA-PLANE-AUDIT.md`: 9, 90, 107, 175, 255, 297, 319, 323
- `docs/GRAMMAR.md`: 4111, 4623, 4909, 4937, 4945, 4963, 4969, 5039, 5045, 5047, 5120
- `docs/HISTORY.md`: 1666, 1674, 1676, 1683, 1694, 1696, 1698, 1704-1711, 1935
- `errors/errors.go`: 1498
- `internal/dbproto/dbproto.go`: 93
- `interp/dbcore.go`: 47, 258
- `interp/gym.go`: 43, 519
- `interp/time_test.go`: 85
- `syntax/base.go`: 403

#### `TR-4`

In-repo: [docs/GRAMMAR.md § TR-4: the signed grant (BELAY_GRANTS v2)](GRAMMAR.md#tr-4-the-signed-grant-belay_grants-v2)

Cited at:

- `authcore/claim.go`: 10
- `check/grants.go`: 18
- `cmd/belay/datatier_test.go`: 106
- `cmd/belay/main.go`: 604, 874
- `cmd/belay/policy.go`: 72
- `cmd/belay/run.go`: 298
- `cmd/belay/serve.go`: 581
- `docs/DATA-PLANE-AUDIT.md`: 20, 218, 321, 329
- `docs/GRAMMAR.md`: 4623, 4970, 5090, 5098, 5100, 5982, 5984, 6062
- `docs/HISTORY.md`: 1596, 1603, 1683, 1694, 1710, 1713, 1715, 1724-1732
- `errors/errors.go`: 1497, 1516

#### `TR-5`

In-repo: [docs/DATA-PLANE-AUDIT.md § TR-5 status: the deployment matrix and the honesty pass](DATA-PLANE-AUDIT.md#tr-5-status-the-deployment-matrix-and-the-honesty-pass)

Cited at:

- `authcore/signkey.go`: 212
- `check/worlds.go`: 33, 323
- `check/worlds_test.go`: 45
- `cmd/belay/datatier.go`: 128
- `cmd/belay/main.go`: 592, 631, 862
- `cmd/belay/run.go`: 285, 589
- `cmd/belay/serve.go`: 575
- `cmd/belay/test.go`: 749
- `cmd/belay/tr5_test.go`: 3
- `construct/worlds.go`: 23
- `docs/DATA-PLANE-AUDIT.md`: 23, 114, 133, 158, 337, 363
- `docs/DIAGNOSTICS.md`: 399
- `docs/GRAMMAR.md`: 4624, 4933, 5043, 5155, 5157
- `docs/HISTORY.md`: 1709, 1710, 1725, 1727, 1738, 1740, 1750-1755
- `errors/errors.go`: 339, 1497, 1559, 1584
- `fmt/fmt.go`: 453
- `fmt/fmt_test.go`: 686
- `syntax/ast.go`: 575
- `syntax/parse.go`: 1363, 1400, 1480
- `syntax/parse_test.go`: 937

### C backend and memory (C)

#### `C-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/asan_body_bind_test.go`: 11
- `backend/asan_test.go`: 9, 15, 46, 350
- `backend/loop_host_test.go`: 23
- `backend/serve_test.go`: 766
- `docs/GRAMMAR.md`: 7213
- `docs/HISTORY.md`: 2060, 2092, 2095, 2156
- `docs/RC-SOUNDNESS.md`: 225, 249
- `interp/gym.go`: 250, 351

#### `C-2`

In-repo: [docs/GRAMMAR.md § C-2 the memory model (Perceus RC in the codegen)](GRAMMAR.md#c-2-the-memory-model-perceus-rc-in-the-codegen)

Cited at:

- `docs/GRAMMAR.md`: 7077, 7079
- `docs/HISTORY.md`: 2036, 2038, 2098, 2173
- `docs/RC-SOUNDNESS.md`: 1, 236, 238, 302, 310

#### `C-3`

In-repo: [docs/GRAMMAR.md § C-3 the compiled serve tier (a Belay web backend compiled to C)](GRAMMAR.md#c-3-the-compiled-serve-tier-a-belay-web-backend-compiled-to-c)

Cited at:

- `backend/runloop.go`: 16, 403
- `docs/GRAMMAR.md`: 6502, 7192, 7194, 7213
- `docs/HISTORY.md`: 1828, 2102, 2105, 2108, 2156, 2175
- `docs/RC-SOUNDNESS.md`: 96, 273, 315

### Auth findings (F)

#### `F-A`

In-repo: [docs/GRAMMAR.md § The gym tier (deterministic users)](GRAMMAR.md#the-gym-tier-deterministic-users)

Cited at:

- `docs/GRAMMAR.md`: 3465, 3476
- `interp/bind_device_test.go`: 3
- `interp/identity.go`: 26, 476
- `interp/identity_core.go`: 104
- `syntax/base.go`: 445

#### `F-B`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 760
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

- `interp/gym.go`: 844
- `interp/net_test.go`: 85

#### `F-H`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 124
- `cmd/belay-net/main_test.go`: 136
- `syntax/net_hosts_test.go`: 97
- `syntax/parse.go`: 1630, 1739

#### `F-I`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/net_hardening_test.go`: 3, 56, 70, 82
- `check/scope.go`: 2131, 2142

#### `F-J`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay-net/main.go`: 204
- `cmd/belay-net/main_test.go`: 117

#### `F-K`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/new.go`: 130, 238
- `cmd/belay/new_test.go`: 154

### Design decisions (D)

#### `D-CONFINE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 398

#### `D-DBGRANT`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 651

#### `D-DISPATCH`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/route_emit.go`: 10
- `check/scope.go`: 2029
- `cmd/belay/run.go`: 640
- `docs/GRAMMAR.md`: 3681
- `docs/HISTORY.md`: 1235
- `interp/program.go`: 27
- `interp/route.go`: 30
- `syntax/parse.go`: 2796

#### `D-NET`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/defaults.go`: 31
- `check/defaults_test.go`: 82
- `cmd/belay/serve.go`: 4, 562
- `cmd/belay/serve_test.go`: 402
- `docs/GRAMMAR.md`: 3716, 3725, 3796
- `docs/HISTORY.md`: 1249, 1263
- `interp/selfconfine_other.go`: 7

#### `D-RESP`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/parity_test.go`: 52, 63
- `backend/serve_test.go`: 15
- `cmd/belay/run.go`: 893
- `cmd/belay/run_route_test.go`: 35
- `cmd/belay/serve.go`: 2213, 2219
- `cmd/belay/serve_test.go`: 227
- `docs/GRAMMAR.md`: 3687, 3764, 3934, 3955
- `docs/HISTORY.md`: 1241, 1890, 3388, 3590
- `interp/route.go`: 643, 717, 761
- `interp/route_response_test.go`: 5, 49

#### `D-ROUTE`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/bodydecl.go`: 12
- `docs/GRAMMAR.md`: 3658, 3781, 3852
- `docs/HISTORY.md`: 3588
- `docs/TOUR.md`: 89
- `errors/errors.go`: 2264
- `interp/route.go`: 16, 54
- `interp/route_auth_test.go`: 116

#### `D-SESS`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `backend/session_runtime_test.go`: 14
- `cmd/belay/serve.go`: 12, 1852
- `cmd/belay/serve_test.go`: 363, 402
- `docs/GRAMMAR.md`: 3730, 3786, 3796, 7211, 7265
- `docs/HISTORY.md`: 1262, 1263, 2132
- `docs/VENDORED.md`: 71
- `interp/identity.go`: 366
- `interp/route_auth_test.go`: 106

#### `D-T-a`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `interp/time_test.go`: 14

#### `D-T-b`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/serve.go`: 853
- `docs/GRAMMAR.md`: 4104, 4128
- `docs/HISTORY.md`: 1936
- `interp/gym.go`: 99, 502, 1532
- `interp/time_test.go`: 14
- `syntax/base.go`: 399

#### `D-T-c`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 4130, 4200, 6050
- `docs/HISTORY.md`: 1937, 1948
- `interp/admission_streams_test.go`: 111
- `interp/gym.go`: 61, 66, 488, 546, 587
- `interp/interp.go`: 73

#### `D-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/p7_b4a_test.go`: 64

#### `D-M-1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `docs/GRAMMAR.md`: 7009

#### `D-T1`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/main.go`: 175
- `cmd/belay/telemetry.go`: 151
- `docs/GRAMMAR.md`: 6175
- `docs/HISTORY.md`: 1648, 3369, 3376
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
- `docs/GRAMMAR.md`: 1836
- `syntax/ast.go`: 684

#### `D-MF-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/test.go`: 172

#### `D-P-4`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/admission_test.go`: 574
- `construct/load.go`: 568
- `docs/DIAGNOSTICS.md`: 2504
- `errors/errors.go`: 531, 2063
- `pack/manifest.go`: 47

#### `D-M-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `syntax/base.go`: 641

#### `D-MF-5`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/check.go`: 3765
- `check/spawn_test.go`: 246

#### `D-MF-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `cmd/belay/multifile_test.go`: 17

#### `D-P-6`

In-repo: none; defined outside the repository by design (see below).

Cited at:

- `check/auth_pack_test.go`: 22
- `check/check.go`: 138, 553
- `check/contractclaim.go`: 294
- `check/packlaw_test.go`: 12, 51, 64, 126, 175
- `errors/errors.go`: 1702, 1723, 1746, 1910, 2043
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

