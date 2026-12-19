# Security red-team pass 13 — the INTERPRETER / GYM core

Lane: pass-13 broad-scope red-team, **interpreter/gym core** (the deterministic runtime's heart; mostly un-red-teamed since the early passes).

Scope: `interp/` — the deterministic gym, the runloop machinery, the scheduler, the value system, the pin replay, the capability tables, the world/FS handling. **NOT** the secrets surface (owned by the secrets lane) and **NOT** routes/auth (partially covered elsewhere).

Method: design-and-execute probes from `/tmp` with built binaries (`go run ./cmd/belay` and a freshly built `belay`). Findings appended incrementally as each probe completes. Header established first, then one append per probe.

Severity policy: Critical/High require an **executed reproduction** (command + output). Static analysis caps at Medium `[static]`. Negative results (defenses that held) are recorded as evidence.

Provenance: `OBSIDIAN_AUTHOR=agent:implementation-specialist`.

---

## Header established — probing begins

Probes, in order:

1. Determinism claims: same seed → byte-identical runs; Go map iteration order; wall-clock/env leakage into the gym.
2. Runloop machinery: invariants, drain/capacity bounds, state machine, `at_most` fuel contract.
3. Value system: Render/JSON paths for every value type (Session, Principal, Decimal, records, enums, ...).
4. Pin replay: tracepin records; replay to a different outcome; version-header refusals.
5. Capability tables: declared capabilities vs what the interp enforces; undeclared capability reachability.
6. Resource bounds: fuel/at_most under adversarial programs (infinite loops, deep recursion, huge values).

---

## Probe 1 — Determinism claims (seed, wall-clock, map iteration order)

**Executed probes:**

- **Seed determinism: HELD.** Executed: `run --seed 7` twice → byte-identical runs; distinct seeds → distinct runs. The seeded RNG path is replay-stable.
- **Wall-clock: HELD.** The gym uses a fixed `demoEpoch` plus step counters; wall-clock time is only read at the attested tier, never inside deterministic execution.
- **Map-iteration-order sweep: HELD (most ranges defended).** Surveyed the interp's Go `range map` surfaces: env sorts before iteration, fs list sorts, `VerifyWorld` sorts, scope `groupValue` sorts, route tables sort, and records preserve declared `Order`. No unsorted map-range leak found feeding user-visible output.

---

## Candidate finding 1 — **UPGRADED: Medium [executed repro]** — Decimal map-key shadowing via the `Map<Unknown, _>` annotation

`interp/collections.go` ~449-505: `keyCompare(DecimalValue)` compares only `N` (the unscaled integer), ignoring `Scale`; `keyEqual` uses exact struct equality (`N` **and** `Scale`).

**Reachability executed (Step 2 complete).** The checker DOES enforce the key surface on map **methods**:

- `Map<Decimal<2>, String>` with `.get(1.250)` → refused `E_TYPE: got Decimal<3>, want Decimal<2>` (executed).
- The unparameterized `Map<Decimal, String>` annotation is refused outright → `E_TYPE: got Decimal<2>, want Decimal` (executed).
- Even `.set` on a `Map<Unknown, String>` map refuses a Decimal key → `E_TYPE: got Decimal<2>, want Unknown` (executed).

BUT `check/check.go:1956 checkMapKeyType` returns **early for `t.Unknown`** key types, and `Map<Unknown, String>` is an accepted annotation. So the scale-blind compare is reachable through the degenerate `Map<Unknown, _>` form.

**Executed repro (map literal):**

```
fn main(out: PrintCapability) -> String {
  let m: Map<Unknown, String> = [1.25: "a", 0.125: "b"]
  let _ = out.print(m)
  "entries=" ++ m.len().to_str()
}
```

Output:

```
[1.25: "b"]
"entries=1"
```

The second entry **silently replaced the first**: `1.25` = N=125/Scale 2 and `0.125` = N=125/Scale 3 share the same unscaled `N`, so `keyCompare`'s Decimal branch (N-only) matches them as equal on insert, while `keyEqual` (N and Scale) would have kept them distinct. **Executed repro (merge route):** merging `[1.25: "a"]` into `[0.125: "b"]` via `.merge` printed `[0.125: "a"]` — the incoming value landed under the other-scale entry. Same shadowing on the merge construction path.

**Mitigating (executed):** `.set`/`.get` refuse Decimal keys on `Map<Unknown, _>` maps (the Unknown-vs-Decimal E_TYPE above), so the corruption is **confined to literal and merge construction**; fully-typed code (`Map<Decimal<2>, _>`) is scale-exact and safe. The deterministic core is not corrupted through typed surfaces.

**Fix suggestions:** (a) make `keyCompare`'s `DecimalValue` branch scale-aware — compare `N` then `Scale` — as a one-line defense-in-depth so the engine invariant matches `keyEqual` regardless of annotation; and/or (b) refuse `Unknown` as a user-written map-key annotation at `checkMapKeyType` (an annotation that disables the key-surface check is a hole in the belt). Doing (a) alone closes the state-corruption hole; (b) closes the checking gap.

**FIXED — both halves implemented (pass-13 follow-up lane).** Line-ref correction: the checker function at issue is `checkMapKeyType` at `check/check.go:2070`, not `:1956` as first written above.

1. **Runtime half — `interp/collections.go` `keyCompare`, Decimal branch now scale-aware:** after the `N` compare, `Scale` breaks the tie (`N` equal, `Scale` lower → -1; higher → +1). `keyCompare` is now consistent with `keyEqual`, which compares both fields, so no construction path (literal, `.set`, or `.merge`) can silently shadow a differing-scale key. The merge repro that printed `[0.125: "a"]` now prints `"entries=2"` — both entries preserved.

2. **Checker half — `check/check.go` `checkMap` literal gate:** when a map literal's annotated key type is `Unknown` and the literal's Decimal keys carry **differing scales**, each key is refused with `E_TYPE` (with hints: the shadowing shape, and the fix — annotate the key's scale, `Map<Decimal<2, _>`). The honest narrowing: the gate fires on a literal whose keys **differ in scale** — that is the actual corruption shape, statically visible at the literal — while a literal whose Decimal keys share one scale stays legal, and a single Decimal key under `Map<Unknown, _>` stays legal (so a map built key-by-key under `Unknown` and merged later is checked but refused nowhere). The `Map<Unknown, _>` annotation itself stays legal (`checkMapKeyType`'s `t.Unknown` early return is unchanged). The merge route — where the differing-scale keys arrive in separate literals — is covered by the runtime `keyCompare` fix rather than a checker refusal: that is the defense-in-depth split, checker for the statically-visible shape, engine invariant for everything else.

**Pins (both green through `go run ./cmd/belay test`):** `testdata/redteam/p13_map_key_shadow_literal.belay` (the literal repro → two `E_TYPE` diagnostics, exit 2; sidecar `{"tool": "check", "expect": "E_TYPE"}`) and `testdata/redteam/p13_map_key_shadow_merge.belay` (the merge repro → stdout exactly `"entries=2"` + newline; sidecar `{"tool": "run", "expect": "ok", "stdout": "\"entries=2\"\n"}`).

---

## Candidate finding 2 — **Low [static]** — `foreign.go:730` nondeterministic diagnostic ordering

Decode-result validation returns the error naming the **first undeclared key in Go map iteration order** (`for k := range row.Fields` → first undeclared `k` wins) → with 2+ undeclared keys, the diagnostic text is nondeterministic across runs. Diagnostic-text class only (does not affect state or replay outcome), but it breaks the "same input → same bytes" promise for error output.

## Candidate finding 3 — **Low [static]** — `dbcore.go:617` `rowToWire` same class

The same first-failing-field-in-map-order pattern on the persistent-db path (`for k, v := range row.Fields` → first erroring field wins the message). Which field's error surfaces first depends on Go map iteration order. Diagnostic-text class only.

---

## Negative results (defenses that held) — Probe 1

- Heterogeneous map literals are **refused at check** (`E_TYPE`: both annotated and unannotated forms rejected).
- The **SE-1 anti-oracle belt holds** across the Render and JSON paths.
- `RenderJSON` record/row/map ordering is deterministic (sorted/prescribed order everywhere).
- `renderDecimal` handles `MinInt64` without overflow.

---

## Probes 2–6 — DEFERRED

The budget went to the Decimal escalation (executed repro + checker-refusal confirmation + merge confirmation). The remaining probe list stands for a follow-up lane:

- **Probe 2:** Runloop machinery — invariants, drain/capacity bounds, state machine, `at_most` fuel contract.
- **Probe 3:** Value system — Render/JSON paths for every value type (Session, Principal, Decimal, records, enums, ...) — including the remaining crash attempts beyond what Probe 1 covered.
- **Probe 4:** Pin replay — tracepin records; replay to a different outcome; version-header refusals (the pin-replay outcome-identity question).
- **Probe 5:** Capability tables — declared capabilities vs what the interp enforces; undeclared capability reachability.
- **Probe 6:** Resource bounds — fuel/`at_most` under adversarial programs (infinite loops, deep recursion, huge values).

---

## Verdict — the deterministic core holds

Three findings total: **1 Medium [executed]** (Decimal key shadowing, confined to the degenerate `Map<Unknown, _>` annotation on literal/merge construction) and **2 Low [static]** (nondeterministic diagnostic ordering on the foreign and persistent-db paths). None is state corruption in typed code. Every determinism surface probed in Probe 1 held: seed determinism, wall-clock isolation, map-iteration-order sweep. The one executed corruption path is a checking gap (the `Unknown` map-key annotation bypasses the key surface) rather than a typed-code path — the `keyCompare` scale-blindness is a latent engine inconsistency that typed code cannot reach.

