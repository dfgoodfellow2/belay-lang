# Findings — security-iceman-contributor (pass7, Lane C: iteration surface)

- Repo: ~/Projects/Personal/belay
- HEAD (pinned): 0ebb616 ("memory arc milestone 4: region-typed containers ...")
- Scope: Lane C only (interp/interp.go evalFor, interp/scope.go aggregates, interp/scratchdb.go foldScopedRows, backend/runtime/runtime.c bel_rt_loop_trips, plus related check/backend notes). READ-ONLY except this file.
- Note on empirical runs: CLI `belay check`/`belay run` attempts on scratch fixtures using statement-form `for` in fn bodies produced parse errors in this environment (`"code":"E_PARSE","message":"expected an expression ... found 'for'"`) while Go-level loop tests in-repo pass (e.g. `go test ./check -run TestCountedLoopRequiresBound` ok). I therefore prioritized code-level evidence plus documented the CLI issue; where runtime output was not captured, findings are marked accordingly.

## F-C1 (H-C1, CONFIRMED — high severity, parity/correctness)
- id: F-C1
- lane: C
- hypothesis: Interpreter/C parity break in counted-loop trip computation: `evalFor` computes `trips := hi - lo` (signed int64) with no overflow-safe span logic, while `bel_rt_loop_trips` uses unsigned span math and clamps; for ranges whose mathematical span wraps in signed int64 (e.g. `lo = MinInt64`, `hi = MaxInt64`) interpreter yields `trips == 0` after `< 0` clamp → skips loop entirely / bypasses `trips > bound` guard in practice, whereas C computes a huge span (clamped to INT64_MAX) → fails closed with `E_RUNTIME` bound_exceeded (or fuel behavior per C) — different observable behavior across interp vs compiled.
- verdict: CONFIRMED
- evidence:
  - Command/context (code inspection, HEAD 0ebb616):
    - `interp/interp.go` (evalFor, counted form): `lo,hi := ...; if x.Bound==nil ...; trips := hi-lo; if trips < 0 { trips = 0 }` (then fuel reserve check uses `bound`, then `if trips > bound { BoundExceeded }`). No unsigned-span normalization; signed subtraction can wrap (e.g. `MinInt64 - MaxInt64` style magnitudes are not the same case as `hi-lo` where hi>=lo in value space but the numeric difference exceeds int64 range in the obvious signed sense is the reverse — the key case: `lo = -9223372036854775808 (MinInt64), hi = 9223372036854775807 (MaxInt64)` => `hi-lo = 2^64-1` mathematically overflows int64 two’s complement to `-1`, so code sets `trips=0`).
    - `backend/runtime/runtime.c` `bel_rt_loop_trips`: when `hi>lo` computes `uint64 span = (uint64)hi - (uint64)lo; trips = span > INT64_MAX ? INT64_MAX : (int64_t)span;` else `trips=0`. Then enforces fuel reservation against `at_most`, then `if (trips > at_most) bel_die(... "LoopError.bound_exceeded" ..., E_RUNTIME)`. This preserves the “exceeds bound => fail closed” intent for huge spans.
  - CLI attempts (documented): tried `belay check`/`belay run` on scratch files mirroring `testdata/redteam/it2_loop_bound_exceeded.belay` (e.g. `scratch/c2_bound_ok.belay`, `scratch/test_neg.belay`) and saw parse errors like `{"code":"E_PARSE",... "message":"expected an expression ... found 'for'"}` in this CLI path; `go test ./check -run TestCountedLoopRequiresBound` passes. No captured end-to-end `belay run` vs compiled binary output for the wrap case due to CLI/fixture parsing friction in this session.
- severity: high (language/runtime parity + silent semantic change: interpreter can treat an enormous/overflowing declared range as 0 trips and skip work; C correctly flags bound exceeded/fail-closed behavior. This is a logic bug in the interpreter’s bound computation path.)
- smallest repair: In `interp.evalFor`, compute trip count using the same span semantics as C (unsigned-safe): if `hi <= lo { trips=0 } else { let span = uint64(hi)-uint64(lo) (via bit reinterpretation/widening logic) clamped to a safe cap consistent with C (e.g. if span > uint64(bound) in a way that implies exceed? Or clamp to INT64_MAX as C does) then compare against `bound` and also enforce fuel reservation as now }. Concretely mirror `bel_rt_loop_trips`: compute `trips` as the clamped span (`<= INT64_MAX`) so `trips > bound` triggers `BoundExceeded` in interpreter just as C does. Add regression tests covering `MinInt64..MaxInt64` with small `at_most`.

## F-C2 (H-C2, CONFIRMED — medium severity, claim/behavior clarity)
- id: F-C2
- lane: C
- hypothesis: Fuel “reservation” is described as reserving `at_most(N)` ticks before first body step so the loop never fails halfway through a partial effect; in practice the interpreter/C pre-check only ensures enough fuel remains for the reservation step relative to `steps+bound > fuel` (header tick budget), while body statements/effects charge additional fuel and can exhaust the global budget mid-loop (E_FUEL). The prose is narrower/misleading if read as “no fuel failure inside any loop body effect”.
- verdict: CONFIRMED (design/claim mismatch risk; behavior matches current code/comments intent partially)
- evidence:
  - `interp/interp.go` evalFor (counted): after computing `trips`, does `if int64(in.steps)+bound > int64(in.fuel) { return LoopFuelReserve(...) }` (fails before running). Then loops `trips` times: each iteration calls `in.tick(x.Line,x.Col)` (charges 1 step) and executes body via `evalBodyValue` (body does its own ticks/evals; effects like `print`/calls consume fuel per engine rules). So total extra beyond reservation is body cost * iterations. Global `--fuel`/remaining budget is the backstop; exhaustion in body yields `E_FUEL` at some tick during a later iteration/body step — i.e. possible failure after some iterations/effects have occurred (not “never halfway through a partial effect” in the absolute sense if an effect’s internal costing allows stopping mid-effect sequence in practice; at minimum, not all body fuel is reserved).
  - `backend/runtime/runtime.c` `bel_rt_loop_trips`: checks `g->steps > g->fuel || at_most > g->fuel - g->steps` then dies `E_FUEL` with message about reserving `at_most` ticks; loop body executes in emitted C and each iteration tick/body is charged by runtime calls — same backstop behavior.
  - Comments (both): say “reserve the declared N ticks before the first body step...” and “never halfway through a partial effect”. The implementation reserves only `N` (the bound count used for header ticks / the declared bound value in that check) against `steps+bound>fuel`; it does not reserve body-per-iteration fuel. This matches “backstop for ... the body’s own cost” but the quoted phrase can be misread. This is a documentation/claim sharpness issue (and could surprise users). Not a memory-safety bug.
- severity: medium (misleading safety claim / user expectation; can lead to under-provisioned `--fuel` causing mid-loop failures despite “reservation” wording). Not an integrity bypass like F-C1.
- smallest repair: Clarify docs/comments: state explicitly that reservation covers the loop’s declared trip-bound overhead (and/or per-iteration header ticks as specified) and that body work is charged from the remaining/global fuel (backstop); or, if stronger guarantee is desired, reserve an upper bound including a stated body-cost model (harder). At minimum, edit `interp.interp.go` and `runtime.c` comments + user-facing docs (`docs/GRAMMAR.md` IT-2 text) to say “reserves at_most(N) loop-step ticks before the first iteration…” and “body fuel is not reserved beyond the global budget”.

## Calibration / baseline notes (from code + existing tests)
- id: C-CAL-1
- lane: C
- hypothesis: N/A (calibration)
- verdict: CONFIRMED (by repo tests/code)
- evidence:
  - Unbounded counted loop: `check/check.go` emits `E_LOOP_UNBOUNDED` when `at_most` is nil (`c.add(belayerr.LoopUnbounded(...))`); `check/loop_test.go` `TestCountedLoopRequiresBound` asserts this and hint text (passes in-repo: `go test ./check -run TestCountedLoopRequiresBound -count=1` ok).
  - Loop escape: `check/loop_test.go` `TestCollectionLoopNoEarlyExit` checks `break/continue/return/goto` in loop bodies produce `E_LOOP_ESCAPE` (present in test suite context).
  - Bound exceeded (normal range): `testdata/redteam/it2_loop_bound_exceeded.belay` encodes 5 trips vs `at_most(3)` expecting `LoopError.bound_exceeded` (exit 4) behavior per docs/comments; Go unit tests around bound claims exist (`TestCountedLoopBoundClaim`). I did not capture fresh CLI `belay run`/compiled parity output for this baseline in this session due to the CLI `for`-statement parse error observed on those fixtures in my attempts (see F-C1 note) — recommend re-verifying with a harness that parses the same way as `check` package tests.
- severity: info
- smallest repair: n/a (baselines documented)

## Aggregates (quick code read, interp/scratchdb)
- id: C-AGG-1
- lane: C
- hypothesis: Aggregates fold over scoped rows with stated semantics (sum empty=0, avg/min/max empty => Result.err(empty)/LookupError.empty per code; avg truncates toward zero via integer division; fold is in-memory over `RowsFor` set).
- verdict: UNDECIDED (code-consistent; no fresh runtime repro captured here)
- evidence:
  - `interp/scope.go`: `sum|avg|min|max` require one atom field arg; on `AggBadField` runtime error; `aggValue` returns `IntValue(0)` for sum on empty, else `resultErr("empty")` for avg/min/max. `avg` returns `resultOK(IntValue(...))` from `foldScopedRows` result.
  - `interp/scratchdb.go`: `foldScopedRows` returns `AggEmpty` if no rows; for non-empty computes `total` via `int64(uint64(total)+uint64(n))` (wrapping-like accumulation style as comment notes) and tracks `best` for min/max; `op=="sum"` => total, AggValue; `op=="avg"` => `total / int64(len(rows))` (integer truncation toward zero in Go), AggValue; min/max return best. This is the in-memory fold over the scoped set (`RowsFor`).
  - No SQL pushdown path shown in the read snippets beyond `AggregateFor` delegating to `foldScopedRows` on `RowsFor(...)` results (so same set as `rows()` by construction in this implementation). Field names are not interpolated into SQL in this in-memory path; pushdown parity was not audited end-to-end here.
- severity: info (potential issues would be parity/semantics drift; needs targeted tests)
- smallest repair: Add/verify tests: (a) avg of negatives/truncation sign cases, (b) sum overflow/wrapping expectations documented vs actual, (c) SQLite/pushdown parity test if applicable.

## Notes / limits
- id: C-NOTE-1
- lane: C
- hypothesis: N/A
- verdict: UNDECIDED
- evidence: Did not modify repo except this findings file. Did not run `belay build` + execute compiled binaries for parity cases due to CLI parse friction and time; H-C1 is therefore code-confirmed but lacks captured compiled-vs-interp runtime transcripts. H-C2 is code+comment analysis. Recommend a follow-up pass that runs a small Go test harness invoking the interpreter on crafted AST or uses the same parsing path as package tests to produce verbatim outputs.
- severity: info
- smallest repair: n/a
