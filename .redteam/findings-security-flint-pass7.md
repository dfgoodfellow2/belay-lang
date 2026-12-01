# Pass 7 — Slot C2 (`flint-40b-free`) — Lane C: the iteration surface

- **pin:** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` ("memory arc milestone 4: region-typed containers")
- **model:** `opencode/flint-40b-free` (Flint 40B Free) — Lane C per the pass-7 roster
- **lane:** C — the iteration surface (`interp/interp.go` `evalFor`, `interp/scope.go` aggregates, `interp/scratchdb.go` `foldScopedRows`, `backend/runtime/runtime.c` `bel_rt_loop_trips`)
- **status:** Phase A — findings written from an empirical sweep at the pin; read-only repo except this file; no commits/fixes; scratch fixtures staged in `/tmp/opencode/p7-c2/`

## Finding P7-C2-01 — H-C1 (corroborated): counted-loop trip arithmetic defeats the `at_most` fail-closed guard in the interpreter

- **id:** P7-C2-01
- **lane:** C
- **hypothesis:** H-C1 — the interpreter's trip count (`trips := hi - lo`, int64 wrap, clamp `< 0 → 0`) lets a near-int64 loop range slip past the `trips > bound → LoopError.bound_exceeded` fail-closed check, while the C tier (`bel_rt_loop_trips`) computes the span via unsigned arithmetic and clamps to `INT64_MAX`; the interpreter then executes the raw `for i := lo; i < hi` loop.
- **verdict:** **CONFIRMED** (code-level at `interp/interp.go:326-348` + empirically reproduced at the pin; the independent iceman-contributor slot found the same break code-level — this is corroboration #2 for the cluster)
- **evidence:**
  - Fixture (`/tmp/opencode/p7-c2/hc1_mid.belay`): `for i in -4611686018427387904..4611686018427387904 at_most(2) { let _ = out.print(i) }` — true range width = 2^63, which overflows int64.
  - Interpreter (`belay run`):
    ```
    $ belay run /tmp/opencode/p7-c2/hc1_mid.belay
    ...(25000 print lines: -4611686018427387904 ... -4611686018427362907)
    {"id":"E_FUEL-1","code":"E_FUEL","line":3,"col":85,"message":"evaluation step budget exhausted after 100000 steps","hints":["raise --fuel (currently 100000 steps)","or remove unbounded recursion: bodies have no loops, so recursion is the only way to run forever"]}
    EXIT=4
    ```
    The `at_most(2)` bound was **not** enforced; the interpreter ran the raw `[lo, hi)` range (~25000 trips) until the global fuel tripped E_FUEL mid-loop — after partial effects (prints) had been applied. No `bound_exceeded`.
  - Compiled C tier (`belay build` + binary):
    ```
    $ ./hc1_mid_bin
    {"code":"E_RUNTIME","line":3,"col":3,"message":"LoopError.bound_exceeded: loop would run 9223372036854775807 trips, exceeding at_most(2)","hints":["the declared bound is the safety bound; exceeding it fails closed, it never truncates","raise `at_most(N)` to cover the real trip count","or make the range a collection loop, whose length is the bound"]}
    C_EXIT=4
    ```
    C clamped the span to `INT64_MAX` and refused fail-closed before any body step. **Parity break: interpreter fail-open / mid-effect, C fail-closed.**
  - Extreme form note: `for i in -9223372036854775808..9223372036854775807 at_most(3)` is **not expressible** — integer literal out of range (`9223372036854775808`) — so the mid-width overflow case is the operative reproduction.
- **severity:** **High** — the iteration safety contract ("fails closed with `LoopError.bound_exceeded`… never truncates") is violated in the interpreter; a hostile/huge counted loop is not bounded by its declared `at_most` and runs to the global fuel ceiling mid-effect instead of refusing before the body.

## Finding P7-C2-02 — H-C2: the fuel "reservation" is a pre-check, not a reservation; partial effects can precede the fail

- **id:** P7-C2-02
- **lane:** C
- **hypothesis:** H-C2 — the interpreter checks `int64(in.steps)+bound > int64(in.fuel)` and returns `LoopFuelReserve` without reserving/deducting, then charges live ticks per trip from the global pool; the body's own cost is therefore not covered by the reservation arithmetic in a way that guarantees no-mid-effect failure.
- **verdict:** **CONFIRMED** (empirically reproduced in the interpreter; the C tier shares the same pre-check + live-charge shape in `bel_rt_loop_trips`).
- **evidence:**
  - Fixture (`/tmp/opencode/p7-c2/hc2_print.belay`): `for i in 0..2 at_most(2) { let _ = out.print(i) }`
  - Probe: `belay run --fuel 8 /tmp/opencode/p7-c2/hc2_print.belay`
    ```
    $ belay run --fuel 8 /tmp/opencode/p7-c2/hc2_print.belay
    0
    {"id":"E_FUEL-1","code":"E_FUEL","line":3,"col":3,"message":"evaluation step budget exhausted after 8 steps","hints":["raise --fuel (currently 8 steps)","or remove unbounded recursion: bodies have no loops, so recursion is the only way to run forever"]}
    EXIT=4
    ```
    The loop printed `0` (trip effect applied) and then failed **mid-loop** with E_FUEL — contradicting the prose "N ticks are reserved before the first body step… fails before it starts, never halfway through a partial effect" and the runtime hint "the reservation fails the loop before any body step runs, never halfway".
- **severity:** **High** — a body that prints then exhausts fuel fails midway after partial effects; the declared-bound affordance is under-accounted when per-trip body cost exceeds one tick.
- **smallest repair:** make the reservation real (deduct/hold the declared bound ticks before the first body step, or affordability-check against the actual trip cost) so the loop fails closed with `LoopFuelReserve` before any body step.

## Aggregate spot-checks (Lane C, IT-3) — all clean at the pin

- **sum wrap:** `belay run /tmp/opencode/p7-c2/agg.belay` → `xs.sum()` on `[9223372036854775807, 1]` → `-9223372036854775808` (uint64 accumulation wrap → int64); `ys.avg()` on `[-3, -2]` → `Result.ok(-2)` (Go truncation toward zero). Both **prose-conformant** — no repair.
- **empty set:** `testdata/redteam/it3_aggregate_empty_set.belay` → `run ok` (sum=0; avg = `Result.err(empty)`). **Clean.**
- **cross-scope aggregate:** `testdata/redteam/it3_cross_scope_aggregate.belay` → `run ok`. **Clean.**
- **field-name SQL injection:** field selector is a Go map key in both `interp.foldScopedRows` and `cmd/belay-db queryAggregate`; no SQL text is built from the field; belt re-check honoured. **DEFENSE-HELD.**

## Calibration baseline (this sweep)

- Full red-team corpus: `belay test --corpus testdata/redteam` → `{"seed":1,...,"counts":{"pass":100,"fail":0,...,"total":100}}` — **100 pass / 0 fail** (includes all `it2_*` and `it3_*` fixtures passing as expected).

## Verdict table (final)

| # | ID | Hypothesis | Verdict | Severity | Lane-C surface |
|---|---|---|---|---|---|
| 1 | P7-C2-01 | H-C1: interpreter trip arithmetic (`hi - lo` wrap + clamp) defeats the `at_most` fail-closed guard; C tier (unsigned span + INT64_MAX clamp) refuses | **CONFIRMED** | **High** | `interp/interp.go:326-348` vs `backend/runtime/runtime.c:2683-2722` + repro |
| 2 | P7-C2-02 | H-C2: fuel "reservation" is a pre-check, not a reservation; body-then-E_FUEL fails mid-loop after partial effects | **CONFIRMED** | **High** | `interp/interp.go:337-340` + `backend/runtime/runtime.c:2699-2711` + repro |

## Smallest repairs (candidate hot-fix batch P7-B3 follow-up)

1. Compute the trip count overflow-safely (mirror the C tier's unsigned-span/`INT64_MAX` clamp) and execute the loop from the clamped trip count; keep `trips > bound → BoundExceeded` fail-closed before any body step.
2. Make the fuel reservation real (deduct/hold the declared bound ticks before the first body step, or affordability-check against the actual trip cost) so the loop fails closed with `LoopFuelReserve` before any body step.

## Report summary (slot C2, flint-40b-free, pass 7)

- **H-C1: CONFIRMED** — the iteration cost contract is broken in the interpreter: a near-int64-width range (`width ≥ 2^63`) wraps `hi - lo` negative, clamps to 0 trips, slips past the `at_most` guard, and runs the raw range until global E_FUEL mid-effect; the C tier fails closed with `bound_exceeded`. Corroborated by the independent iceman-contributor code-level finding.
- **H-C2: CONFIRMED** — the fuel "reservation" is a pre-check; a body that prints then exhausts fuel fails mid-loop after partial effects (repro: `--fuel 8` → print `0` applied, then E_FUEL, exit 4).
- **Aggregates:** clean (sum wrap + avg truncation prose-conformant; empty-set and cross-scope aggregates clean; field-name injection not reachable via SQL).
- **Baseline:** red-team corpus 100/100 pass at the pin.
- **Next:** Phase B residue — both H-C1 and H-C2 are reproduced, so both move to hot-fix sizing (P7-B3 iteration batch).
