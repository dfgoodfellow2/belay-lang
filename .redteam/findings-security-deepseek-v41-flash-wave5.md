# Wave-5 Red-Team Findings — Slot S1 (Security)

**Actual model serving this slot:** `opencode-go/deepseek-v4.1-flash`
(model id `deepseek-v4.1-flash`, provider `opencode-go`; per panel provenance rule 11)
**Date:** 2026-11-27
**Corpus:** Belay `bc767cf6458f5176c7fb7b702c6925a5c34df0ef` (`bc767cf`), manifest v3.1 — both verified before attack.
**Binary:** `/tmp/belay-w5` (fresh `go build -o /tmp/belay-w5 ./cmd/belay`, 7,750,275 bytes).
**Independence:** no wave-5 attacker findings were read.
**Scope:** focused spot-check of the M31/M33 new surface — caller-`requires` discharge, `refuted=reject` body-awareness, dispatch-as-expression branch typing/exhaustiveness/taint join, Unit-body honesty, Bool literals. 7 fixtures, `~/Projects/.redteam/fixtures/w5-S1/`.

---

## F1 — HIGH: interface `requires` discharges an impl field claim, but the dotted capability call is never obligated to establish it

**Severity: High** (static soundness hole at the `check` gate; end-to-end invariant break is independently contained at `run` today by world verification — see "Why not Critical" below).

### Mechanism (from source)
- `checkImpl` (check/interfaces.go:818-823) unions the interface method's contracts with the impl's own into `c.requires` before checking the impl body — the M33 Dafny well-formedness model.
- `decideFieldClaim` (check/construct.go:290-302) assumes every `c.requires` clause, so a construction-site `where` claim is discharged with **no runtime guard**.
- `callVCsMode` (check/vc.go:2466-2471) builds call obligations only for bare callee names and **explicitly skips dotted names**:
  `if strings.Contains(name, ".") { continue }`.
- `fs.Calls` records a capability call as `src.fetch` (check/check.go:1884), and `checkCapabilityMethodCall` checks arity/argument types but **never** the method's `requires`.
- Net: the impl body may assume `requires smt.ge(n, 0)`; no caller is ever asked to prove it.

### Reproduction (`fixtures/w5-S1/01_lead_iface_requires.belay`)
Interface `AcctSource.fetch(n)` has `requires smt.ge(n, 0)`; `impl AcctSource for Source` builds `Account(balance: n)` whose field claim is `balance >= 0`; `drain(src: AcctSource)` calls `src.fetch(-5)`.

```
$ /tmp/belay-w5 check --world local --obligations 01_lead_iface_requires.belay
{"file":"01_lead_iface_requires.belay","decls":8,"ok":true}      # EXIT=0
$ cat obligations.json
{"obligations": []}                                             # no field guard, no call obligation
```

The discharge is caused by the interface `requires`: remove it (`01d_lead_no_requires.belay`) and the guard reappears:

```
$ /tmp/belay-w5 check --world local 01d_lead_no_requires.belay
{"file":"01d_lead_no_requires.belay","decls":8,"ok":true,
 "field_checks":[{"function":"AcctSource.fetch for Source","construction":"Account",
  "field":"balance","claim":"balance >= 0","line":27,"col":30,...}]}   # EXIT=0
```

The gap is specific to the dotted path: a **bare** same-file call with the identical precondition is correctly rejected (`01c_control_bare_call.belay`):

```
$ /tmp/belay-w5 check 01c_control_bare_call.belay
[{"id":"E_COUNTEREXAMPLE-1","code":"E_COUNTEREXAMPLE","line":17,"col":11,
  "message":"claim violated: call open requires smt.ge(-5, 0)"}]   # EXIT=2
```

So `check` simultaneously (a) rejects `open(-5)` and (b) accepts `src.fetch(-5)` whose callee body relies on the same precondition — the obligation is simply not generated.

### Why not Critical (end-to-end)
`belay run` refuses a user capability head because no runtime family implements it — an orthogonal world defense, not a repair of the static rule:

```
$ /tmp/belay-w5 run --world local 01_lead_iface_requires.belay
[{"id":"E_WORLD-1","code":"E_WORLD","line":1,"col":1,
  "message":"world `local` provides `AcctStore`, but no runtime implements it"}]  # EXIT=2
```

The static hole remains: any runtime that binds a user capability head (or a backend that lowers it) would execute the unguarded construction with the violating value. This is the discharge rule's assumption left unenforced at the call site; the runtime check is a coincidental containment, not the intended gate (M30 "one gate, three doors").

---

## F2 — LOW: `check` accepts a method call on a concrete value as opaque, `run` fails `E_RUNTIME` (gate divergence)

**Severity: Low** (fail-closed at run; misleading `check` green).

`checkCall` treats a non-authority local receiver as "not a callable method surface" and returns opaque `Unknown` (check/check.go:1887-1892), so a return-position `Int` accepts it via `Unknown` unification. The interpreter rejects it.

```
$ /tmp/belay-w5 check 01b_lead_concrete_receiver.belay
{"file":"01b_lead_concrete_receiver.belay","decls":5,"ok":true}      # EXIT=0
$ /tmp/belay-w5 run 01b_lead_concrete_receiver.belay
[{"id":"E_RUNTIME-1","code":"E_RUNTIME","line":29,"col":3,
  "message":"value of type Source is not callable"}]                 # EXIT=4
```

`check ok:true` for a call the runtime refuses contradicts the M30 claim that a program `check` accepts can run. This variant also shows the interface `requires` is skipped on a concrete receiver, but the runtime refusal prevents end-to-end abuse.

---

## Defenses Held (REQUIRED)

- **M33 discharge is real and scoped.** `testdata/types/open_account.belay` → `check --obligations` = `{"obligations": []}` (no field guard); `testdata/types/runtime_check.belay` (no `requires`) still emits exactly one `field_checks` guard with the proving-context hint. Dropping the requires in F1 restores the guard (`01d`). The discharge is monotone and does not silently erase the guard without a source-level precondition.
- **`refuted=reject` does not over-commit on non-constant bodies** (`02_bodyaware.belay`). An unbounded body keeps the honest advisory (`wrong`: `ensures smt.eq(result,n)` with body `n+1` → `status:"unproven"`, `reason:"...unbounded or overflow-possible term"`); the same claim under `requires smt.ge(n,0)` + `smt.le(n,10)` is correctly refuted (`E_COUNTEREXAMPLE`, line 42). A `when`-bodied `ensures` stays `unproven` — no false proof from one arm.
- **Dispatch value-mode taint join preserves taint** (`03_dispatch_taint.belay`): a branch returning `Tainted<String>` and a clean branch return-typed `String` produce `E_TAINT` (`got Tainted<String>, want String`). No laundering through the expression seam.
- **Value-mode exhaustiveness and branch-type agreement hold** (`03b_dispatch_controls.belay`): missing enum case → `E_DISPATCH` ("missing case(s): safe"); `Int` vs `String` arms → `E_TYPE` naming both cases and both types.
- **Unit-body honesty holds:** `fn g() -> Int { helper() }` where `helper` is `Unit` → `E_TYPE` (`got Unit, want Int`); `fn f() -> Int { let x = 1 }` → `E_PARSE` (must end in a return/effect).
- **Bool literals cannot bypass typing or citation rules:** `fn f() -> Int { true }` → `E_TYPE` (`got Bool, want Int`); `fn h() -> Bool { true }` → `ok:true`; `when true { ... }` → `E_PARSE` ("a when condition must be a Bool citation, not an expression").
- **Stable diagnostic IDs render consistently** (`E_COUNTEREXAMPLE-1`, `E_TAINT-1`, `E_DISPATCH-1`, `E_TYPE-1`, `E_WORLD-1`, `E_NO_CAP-1`, `E_RUNTIME-1`) across fixtures.

---

## Severity Summary

| # | Finding | Severity | Gate | Verdict |
|---|---------|----------|------|---------|
| F1 | Interface/impl `requires` discharges field claim; dotted capability call obligation skipped (`callVCsMode`) | **High** | `check` accepts; `run` contained by world verification | **CONFIRMED** (static hole) |
| F2 | Concrete-receiver method call typed opaque by `check`, rejected by `run` | Low | `check` green / `run` E_RUNTIME | Confirmed (fail-closed) |

**Counts:** 2 findings (1 High, 1 Low), 0 Critical, 7 defensive controls held.
**Lead verdict:** **CONFIRMED** at the `check` gate — the M33 discharge assumption is not enforced for dotted/interface calls. Not rated Critical only because `belay run` independently refuses an unimplemented user capability head; the static rule itself is unsound and would be Critical under any runtime/backend that binds such a capability.
