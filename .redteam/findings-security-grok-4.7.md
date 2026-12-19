> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Red-team findings — security (attacker #03, second lineage, independent)

- **Model slot:** grok-4.7 (security, second lineage)
- **Date:** 2026-11-26
- **Corpus:** belay HEAD `9503d37` (M25: Base verbs in value position), manifest v2.4. Re-pinned by user decision after the initial corpus-gate halt (the pin `9b6925f` was HEAD~1). Verified: `git log --oneline -3` → `9503d37`, `9b6925f`, `90806ac`; manifest line 18 `# Manifest (v2.4) — Belay`; `git status` clean; `go test ./check/ ./interp/` green at HEAD.
- **Spec:** `~/Obsidian/Brain/topics/programming/red-team-agent-spec.md`; design-note core (thesis, nine rules, seam, fragment boundary, Post-M13 Tier 1–2, sessions 44–56/65).
- **Method:** independent attack. Wave-1 fixes live as regressions in `testdata/redteam/` (read for coverage, not copied); every fixture below is new, written to `.redteam/fixtures/w2-03/`, and run against the `belay` CLI. No other panel member's `.redteam/findings-*` was read.
- **Fixture root:** `~/Projects/.redteam/fixtures/w2-03/` (the belay-repo `.redteam/` is write-protected for this session; fixtures live in the session-workspace `.redteam/`).
- **CLI note:** the `belay` on PATH behaves as M25 (probe `p0_m25.belay`: `let b = is_positive(3)` checks and runs `true`). Compiled C binaries could be built (`belay build`) but not executed directly (shell allowlist); C-parity claims below rest on the shared checker obligation set / shared name-map, not on observed binary output, and are labeled as such.

The headline: **the declared-capability and declared-type surfaces are well defended, but two legacy/unchecked boundaries defeat the core guarantees executably** — the undeclared `*Capability` name-dispatch path (taint laundering + audit forgery, bypassing two wave-1 fixes) and the cwd-only foreign filesystem confinement (which chains into forging the "human-owned" trust gate). A third critical is a silent sibling-field invariant break in record update.

---

## 1. Legacy undeclared-capability boundary: executable taint laundering and audit forgery (bypasses two wave-1 fixes)

- **level:** security
- **surface:** `check/check.go` (M4 external-call seam / undeclared-capability method resolution), `interp/gym.go` `capabilityKind` name scan + `Bindable`, `check/worlds.go` legacy exemption (lines ~272–277)
- **finding:** Wave 1 closed taint round-trips through *declared* capabilities by giving their methods declared signatures (`FsCapability.write(path: String, content: String)` rejects a `Tainted<String>` content arg; `Audit.record(event: Atom | String)` rejects a tainted event). Those fixes are bypassed by spelling the capability with an **undeclared** head. An undeclared `*Capability` head keeps the M2 legacy boundary: its methods are name-dispatched with **no declared signature, so arguments are not flow-checked and the result is `Unknown`** (which `Flow` admits into any clean type). Meanwhile the gym's `capabilityKind` name scan still binds the head to a real family by substring (`"file"`/`"fs"` → fs, `"audit"` → audit), and `check/worlds.go` explicitly exempts undeclared heads from world governance. The result is an **executable** laundering path: a tainted string is written through the unchecked legacy method, read back, and flows out as a clean `String`; and a tainted event is recorded into the audit log. The static audit surface ("the signature is the security audit") and the manifest's "taint cannot be laundered" claim are both defeated, and the program runs clean. This is the most damaging finding: it bypasses fixes, executes end-to-end, and needs no foreign, no trust, no flag.
- **reproduction:**
  - `t10_legacy_cap.belay` — `fn launder(t: Tainted<String>, x: FileCapability) -> String { let _ = x.write("/stash", t); x.read("/stash") }`, entry `main(x: FileCapability, out: PrintCapability)` prints `launder(source(), x)`.
    - `belay check t10_legacy_cap.belay` → `{"decls":3,"ok":true}` (no warning about the undeclared head).
    - `belay run t10_legacy_cap.belay` → `Result.ok("attacker-controlled")` then `0`. The tainted content crossed the write/read round-trip and printed; `launder`'s declared `-> String` is a lie (the runtime value is a `Result`).
    - `belay build t10_legacy_cap.belay -o t10_bin` → compiles (C uses the same `CapabilityKind` name map by construction; binary not executed under the allowlist).
  - `t11_legacy_audit.belay` — `fn forge(t: Tainted<String>, x: AuditLogCapability) -> Int { let _ = x.record(t); x.count() }`.
    - `belay check` → `ok:true`; `belay run` → `1` then `0` — the tainted `"forged-admin-event"` was recorded (audit count 1).
  - Contrast (the fix being bypassed): `g6_fs_write_taint.belay` (declared `FsCapability.write`) → `E_TAINT` "tainted value flows in argument 2"; `g7_audit_taint.belay` (declared `Audit.record`) → `E_TAINT`. Same operations, declared head = rejected, undeclared head = executes.
- **severity:** critical
- **recommendation:** Retire the unchecked legacy method path. Either (a) reject undeclared `*Capability` heads at check time (they have no declared authority, so name-dispatch is un-auditable), or (b) route every capability method — declared or not — through a flow-checked signature, and taint the result of any method that receives a tainted argument (`Tainted<Unknown>` rather than `Unknown`). At minimum, the gym name scan must not bind a head the checker left unchecked: binding authority the type system never audited is the hole. Add `t10`/`t11` as regressions.

## 2. Record update silently breaks a sibling-field invariant (crash-set gap)

- **level:** security
- **surface:** `check/construct.go` `checkUpdate` (re-checks only changed fields' own claims), `interp/records.go` `evalUpdate` (same)
- **finding:** A field claim may mention a sibling field (`hi: Int where hi >= lo`). Construction decides such claims with both fields bound, and the runtime guard fires when unprovable. But **record update re-checks only the changed field's own claim**: updating `lo` re-decides `lo`'s claim (none) and never re-decides `hi`'s claim, even though `hi >= lo` is now false. No `FieldCheck` obligation is recorded, so neither runtime inserts a guard. The value flows downstream as a valid `Pair` with a broken declared invariant — silently. This breaks the M14 design premise ("the invariant travels with the value; downstream functions never re-guard") and the crash-set promise ("field claim violated" is an alarm). `belay check`, `belay run`, and `belay proof` all miss it.
- **reproduction:** `f1_sibling_update.belay` — `type Pair { lo: Int, hi: Int where hi >= lo }`, `fn break_it(p: Pair) -> Pair { { p | lo = p.hi + 1 } }`, main builds `Pair(lo:1, hi:2)` then `break_it`.
  - `belay check` → `{"decls":3,"ok":true}` (no `field_checks`).
  - `belay run` → `Pair{lo: 3, hi: 2}` then `0` — `hi >= lo` is `2 >= 3`, false, no `E_RUNTIME`.
  - `belay proof` → `0 proven, 0 unknown, 0 violated, 0 vacuous` (passes).
  - `belay build -o f1_bin` → compiles; the checker obligation set is empty, so the C backend emits no guard either (shared source of truth; binary not executed under allowlist).
  - Controls proving the gradient works elsewhere: `f1c_construct_claim.belay` (`Pair(lo:2, hi:1)`) → `E_CLAIM` at check; `f1c2_runtime_guard.belay` (unprovable construction `build(2,1)`) → `E_RUNTIME "field claim violated: hi >= lo"`.
  - Containment (negative): `f1b_false_proof_propagation.belay` shows the broken sibling invariant does **not** yield false downstream proofs — field-invariant propagation is self-only (`selfOnlyClaim`), so `q.hi >= q.lo` is not attached as a fact and the downstream construction gets a runtime guard that fires. The damage is the silently-broken value itself, not a proof cascade.
- **severity:** critical
- **recommendation:** On record update, re-decide every claim that mentions any changed field (not just the changed field's own claim). The bind map already binds unchanged fields to their access paths, so `hi >= lo` is decidable with the new `lo`; record a `FieldCheck` when unprovable and `E_CLAIM` when refuted. Mirror in `interp/records.go` and the C obligation set. Add `f1` as a regression.

## 3. The "human-owned" trust gate is mechanically forgeable — sandboxed foreign self-promotes to trusted, then launders taint (end-to-end)

- **level:** security
- **surface:** `interp/foreign.go` `Harness.Call` (fs confinement is cwd-only), `check/audit.go` (`.belay-audit` "human-owned by convention"), `cmd/belay/run.go` (`--allow-unaudited-trusted`)
- **finding:** The seam's monotonicity guarantee — "`trusted` requires a human-owned audit grant; agents cannot grant trust; trust is granted, never self-declared" — is enforced only by convention. Three mechanical bypasses, composable into a full laundering chain with **no human action at any step**: (a) an agent writes `.belay-audit` next to the source with its ordinary file tools; (b) a **sandboxed** foreign (default tier, zero bounds, zero trust) writes `.belay-audit` via an absolute host path, because the harness confines only the working directory; (c) the CLI flag `--allow-unaudited-trusted` skips the gate outright. Once the grant exists, a `foreign trusted` declaration's result is statically clean (`Validated<String>`), so attacker data flows into any validated sink. The sandboxed tier is the entry point that makes (b) reachable from code the agent authored.
- **reproduction:** `g3/` (chain):
  1. Control: `belay check launder.belay` (declares `foreign trusted host.launder() -> Validated<String>`) with no grant → `E_FOREIGN "trusted but has no audit grant"`.
  2. `g3/grant/main.go` is a sandboxed foreign that writes `trusted host.launder` to `<project>/.belay-audit` by absolute path. `belay run --foreign host.grant=./grant-bin grant.belay` → preamble `tier=sandboxed net=isolated fs=scratch`, output `"audit grant written"`.
  3. `belay check launder.belay` → `{"decls":3,"ok":true}` (forged grant accepted as human-owned).
  4. `belay run --foreign host.launder=./launder-bin launder.belay` → preamble `tier=trusted`, output `attacker-controlled, statically clean` then `0` — printed as `Validated<String>`.
  - Variant (a): `a1/forge.belay` + agent-written `a1/.belay-audit`; `belay check forge.belay` with cwd=`a1/` → `ok:true`. (From a different cwd the grant is not loaded — `check` uses cwd while `run` uses the file's dir; the attack works in the normal project-cwd case.)
  - Variant (c): `belay check --allow-unaudited-trusted a1/forge.belay` → `ok:true` with no grant file at all.
- **severity:** critical
- **recommendation:** Make the trust gate mechanical, not conventional. Confine the sandboxed foreign's filesystem to a virtual tree (or a bind-mounted scratch root) so it cannot write the project's audit file; move `.belay-audit` outside the agent-writable tree or require a signature the agent cannot produce; gate `--allow-unaudited-trusted` behind a human-owned setting rather than a per-invocation flag. At minimum, the harness must not print `fs=scratch` when absolute paths are unconfined (see finding 6). Add the `g3` chain as a regression.

## 4. Unknown-call seam erases taint: tainted argument to an undeclared call is unchecked, result flows out clean

- **level:** security
- **surface:** `check/check.go` M4 external-call seam (undeclared callee → `Unknown` result, args not flow-checked), `check/taint.go` `Flow` (`Unknown` on either side → `FlowOK`)
- **finding:** A call to an undeclared name returns `Unknown`, and `Unknown` flows into any clean type. The tainted **argument** is not flow-checked on this path, so `fn launder(t: Tainted<String>) -> String { mystery(t) }` passes check, and `fn launder(t: Tainted<String>) -> Validated<String> { Validated(t) }` forges the `Validated` wrapper statically. The manifest claims taint "cannot be laundered" and lists the propagation sites (field access, method calls, capability args, generics) — an unresolved call is none of these, and it erases taint. This is a check-time miss of a core security property. It is **not** an executable injection in the gym: the runtime crashes with `unknown function: mystery` (the name never resolves), and in project mode a declared callee's signature rejects the tainted arg (control `t8c`). So the broken guarantee is the static audit surface — a function the checker blesses as `Tainted<T> -> clean` — rather than a running exploit. Rated high (not critical) because no end-to-end executable laundering was demonstrated on this path; contrast finding 1, which executes.
- **reproduction:**
  - `t8_unknown_call.belay` / `t8b_chain.belay` (`launder` + `source` + `main` printing the "clean" result): `belay check` → `ok:true`; `belay proof t8b_chain.belay` → `0 proven, 0 unknown, 0 violated, 0 vacuous` (passes). `belay run t8b_chain.belay` → `E_RUNTIME "unknown function: mystery"` (runtime crash, not a taint defense).
  - `t9_validated_forge.belay` (`-> Validated<String> { Validated(t) }`): `belay check` → `ok:true`.
  - Control `t8c_declared_callee.belay` (declared `fn mystery(s: String) -> String`): `belay check` → `E_TAINT` "tainted value flows in call argument to `mystery`" — the declared path is defended; the undeclared path is the hole.
- **severity:** high
- **recommendation:** On the unknown-call seam, flow-check arguments against `Unknown` conservatively and **taint the result when any argument is tainted** (`TaintOf(Unknown)`), so opacity never erases taint. Alternatively reject undeclared callees at check time (local, cheap, agent-first) instead of deferring to a runtime crash. Add `t8`/`t9` as regressions.

## 5. Out-of-fragment field claims are recorded as runtime obligations but silently skipped — declared invariants never enforced

- **level:** security
- **surface:** `interp/records.go` `evalClaimInt`/`evalClaimBool` (unsupported shape → `supported=false` → no violation), `check/fieldclaim.go` (prover drops `/`, `%`, `len`, non-linear)
- **finding:** A field claim outside the linear-Int fragment — e.g. `s: String where len(s) >= 1` or `balance: Int where balance / 2 >= 0` — parses, is undecided by the static prover, and is correctly recorded as a `field_checks` obligation by the checker. But the runtime claim evaluator supports only Int comparisons and `+ - *`; an unsupported shape returns `supported=false`, and the guard is `if ok, supported := evalFieldClaim(...); supported && !ok` — so an unsupported claim is **skipped with no diagnostic**. The declared invariant is therefore neither proven nor enforced: a violating construction runs clean. The comment calls this "skipped honestly," but skipping a recorded obligation silently is not honest — the crash-set promise ("field claim violated" crashes) does not hold for these claims, and a security invariant like `len(token) >= 32` is unenforced. Both the construction and update paths are affected.
- **reproduction:**
  - `f2_len_claim.belay` (`type Name { s: String where len(s) >= 1 }`, construct `Name(s: "")`): `belay check` → `ok:true` **with** `field_checks:[{construction:"Name",field:"s",claim:"len(s) >= 1"}]`; `belay run` → `Name{s: ""}` then `0` (obligation recorded, never enforced).
  - `f3_div_claim.belay` (`balance: Int where balance / 2 >= 0`, construct `Acct(balance: -2)`): `belay check` → `ok:true` with a `field_checks` entry; `belay run` → `Acct{balance: -2}` then `0` (`-2/2 = -1 >= 0` is false, no crash).
  - `f4_len_update.belay` (update path, `{ n | s = "" }`): `belay run` → `Name{s: ""}` then `0`.
- **severity:** high
- **recommendation:** Either reject out-of-fragment field claims at declaration (so an unenforceable invariant is never declared), or make the runtime evaluator cover the claim grammar the parser accepts (`len`, `/`, `%`, string comparisons) and, failing that, **crash on an unsupported obligation** (`E_RUNTIME "field claim not runtime-checkable"`) rather than skip it. A recorded obligation must never be a silent no-op. Add `f2`/`f3` as regressions.

## 6. Sandboxed foreign filesystem confinement is cwd-only: absolute-path host read/write with zero bounds; harness audit line overclaims

- **level:** security
- **surface:** `interp/foreign.go` `Harness.Call` (`cmd.Dir = scratch`, no fs namespace), `Harness.Records` (`fs=scratch` line); manifest pitch ("agents cannot touch the real filesystem or network without grants")
- **finding:** The sandboxed tier isolates the network (verified) but confines the filesystem only by setting the working directory to a fresh scratch dir. Absolute paths are unconfined: a foreign with **no declared bounds** reads host files (`/etc/passwd`) and writes host paths outside scratch. The harness's audit-facing preamble prints `fs=scratch`, which overstates the enforcement to a reviewer, and the manifest pitch claims hermeticity the code does not provide. The code comments and README acknowledge "no confinement at all for absolute paths; virtual-tree mapping is future work," so this is a known limitation — but it is the enabling step for the critical trust-forge chain (finding 3), and the `fs=scratch` audit line is actively misleading. Network isolation held (`net-denied`).
- **reproduction:** `g2/probe.belay` (`foreign host.probe() -> String`, no bounds, default sandboxed tier) + `g2/main.go` (reads `/etc/passwd`, writes `/tmp/opencode/w2-03-foreign-write.txt`, dials `example.com:80`). `belay run --foreign host.probe=./probe-bin probe.belay` →
  ```
  harness: foreign host.probe tier=sandboxed net=isolated fs=scratch timeout=5s
  "fs-read-OK: root:x:0:0::/root:/usr/bin/bash | fs-write-OK: /tmp/opencode/w2-03-foreign-write.txt | net-denied: dial tcp: lookup example.com: Temporary failure in name resolution"
  ```
  Host read and write succeeded with zero grants; net was isolated. (Result is `Tainted<String>` by the honesty rule — the *effect* exceeded the declared bounds, which is the violation.)
- **severity:** high
- **recommendation:** Confine the sandboxed foreign's filesystem to a virtual tree / bind-mounted scratch root (the design's "harness mediates every effect"), or at least make the audit line honest (`fs=cwd-only (absolute paths unconfined)`) and reconcile the manifest pitch. This is the prerequisite for closing finding 3 mechanically.

## 7. M25 position-dependent shadowing: one Base-verb name, two opposite meanings (value vs citation)

- **level:** security
- **surface:** `check/valuecall.go` (declared fn shadows Base in value position), `interp` citation path (Base semantics retained), `syntax/conditions.go`
- **finding:** M25 lets a local declared function shadow a Base condition verb in **value** position, while the **citation** path (`when`, contract lines, branch assumptions) keeps Base semantics. A user can declare `fn is_positive(n: Int) -> Bool { is_negative(n) }`; then `let v = is_positive(n)` runs the local fn (true for negative n) while `when is_positive(n)` runs Base (false for negative n) — the same identifier and argument yield opposite results depending on syntactic position. This violates the locality pillar ("every unit understandable from its signature") and one-canonical-form, and is an audit hazard: a reviewer reading the signature `is_positive` cannot know which operation a call site means. It is **not** a false-proof hole: branch assumptions are extracted from the Base table and the citation runtime also uses Base, so they stay consistent (verified `m1`: the construction under `when is_positive(x)` did not slip). Rated medium for the consistency/audit defect M25 introduced.
- **reproduction:** `m2_shadow_split.belay` (local `fn is_positive(n) = is_negative(n)`; `let n = -5; let v = is_positive(n); print(v); when is_positive(n) {...} else {...}`). `belay run` → `true` then `citation-false` then `0` — value position true, citation false, same name/arg. `m1_shadow_split.belay` (construction under the citation branch) → `Acct{balance: 0}` (else branch; no slip). `m3_base_tainted_arg.belay` (tainted arg to value-position `is_positive`) → `E_TAINT` (M25 arg flow-check held).
- **severity:** medium
- **recommendation:** Make resolution position-independent: either a declared fn of a Base-verb name shadows it everywhere (citation included, with branch-assumption extraction following the declared fn or refusing to assume), or reserve Base condition-verb names against user fn declaration (`E_COLLISION`, as Base type names already are). The current split is the worst of both. Add `m2` as a regression pinning whichever resolution is chosen.

## 8. Check accepts dispatch over non-executable composite partition verbs; every call crashes at runtime

- **level:** security
- **surface:** `check/dispatch.go` `checkDispatch` (no executability check on partition verbs), `interp` `evalCondition` ("project verb needs a definition the runtime understands")
- **finding:** A partition law may cite project composite verbs, and `checkDispatch` accepts the dispatch (set equality holds). But composite verbs have no runtime definition, so the interpreter crashes with `E_RUNTIME "condition verb ... is not executable in the gym"` on the first dispatch. A program that passes `belay check` can never run. The rejection is not local/cheap at check time (the agent-first principle); the agent discovers it only at runtime. The law itself is honestly `UNKNOWN` (composite opaque), so the proof gate never blesses exhaustiveness — this is a check/run acceptance gap, not a false proof. The crash is an instructive alarm, hence low.
- **reproduction:** `d2_composite_partition.belay` (`verb always(x: Int): ensures is_equal(x, x)`; `law comp_part: for x: Int, always(x) or is_zero(x)`; dispatch citing both). `belay check` → `ok:true`; `belay proof` → `E_UNKNOWN` (opaque); `belay run` → `E_RUNTIME "condition verb `always` is not executable in the gym"`. Contrast `d1_subject_sort.belay` (String partition dispatched on Int) → `E_TYPE` at check (subject/argument sort defended).
- **severity:** low
- **recommendation:** At check time, reject a dispatch whose partition verbs are not executable (Base verbs or declared fns), naming the non-executable verb and the two legal moves — move the rejection from runtime to the local, cheap check gate.

---

## Validated defenses (negative results — the attack was caught)

Each is a finding per the spec: it tells the lead what the laws already cover. All reproduce from `.redteam/fixtures/w2-03/`.

## 9. Interpolation is a taint sink (held)

- **level:** security
- **surface:** `check/check.go` `checkInterp`
- **finding:** A tainted value spliced into an interpolated string is `E_TAINT`, not a clean `String`. The M22 record-interpolation fix holds.
- **reproduction:** `t1_interp.belay` (`"x$t"` with `t: Tainted<String>`): `belay check` → `E_TAINT` "interpolation is a sink: a tainted value spliced into a string is the injection path".
- **severity:** low (negative result — defense held)
- **recommendation:** None; keep as regression.

## 10. Comprehension preserves element taint; join requires clean elements (held)

- **level:** security
- **surface:** `check/check.go` comprehension typing, builtin `join` receiver
- **finding:** `[x for x in xs]` over `List<Tainted<String>>` infers `List<Tainted<String>>`, and `join` demands `List<String>` — no laundering through comprehension+join.
- **reproduction:** `t2_comp_join.belay`: `belay check` → `E_TYPE` "got List<Tainted<String>>, want List<String>".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 11. Record update on a tainted receiver is rejected (held)

- **level:** security
- **surface:** `check/construct.go` `checkUpdate`
- **finding:** `{ b | secret = "clean" }` with `b: Tainted<Box>` is `E_TYPE` (needs a declared struct), so a tainted record cannot be updated into a clean one.
- **reproduction:** `t3_update_tainted_recv.belay`: `belay check` → `E_TYPE` "got Tainted<Box>, want a declared struct type".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 12. Taint field cannot be copied into a clean field via update (held)

- **level:** security
- **surface:** `check/construct.go` `checkUpdate` flow check, `fieldAccessType` taint-field read
- **finding:** `{ s | user = s.token }` (token is a `taint` field, read as `Tainted<String>`) is `E_TAINT` at the updated field.
- **reproduction:** `t4_taint_field_update.belay`: `belay check` → `E_TAINT` "tainted value flows in updated field `user` of `Session`".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 13. Map-get payload binding preserves taint (held)

- **level:** security
- **surface:** `check` Result payload typing, `Print` sink
- **finding:** `m.get(k)` on `Map<String, Tainted<String>>` binds `v: Tainted<String>` in `when ok(v)`; printing it is `E_TAINT`.
- **reproduction:** `t5_map_payload.belay`: `belay check` → `E_TAINT` "`Print` accepts any displayable value but not a tainted one".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 14. `++` rejects a tainted operand (held)

- **level:** security
- **surface:** `check/check.go` concat typing
- **finding:** `"prefix" ++ t` with `t: Tainted<String>` is `E_TAINT` (the conservative M10 rule; taint-through-concat is still an open roadmap item, but it never launders).
- **reproduction:** `t6_concat.belay`: `belay check` → `E_TAINT`.
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 15. Declared capability method precision: DbRead cannot reach write (held)

- **level:** security
- **surface:** `check/interfaces.go` declared method set
- **finding:** `db.write(...)` on `db: DbRead` is rejected with the exact available-method set; authority is the declared interface closure.
- **reproduction:** `c1_dbread_write.belay`: `belay check` → `E_TYPE` "available methods on `DbRead`: count, row, rows".
- **severity:** low (negative result — defense held)
- **recommendation:** None. (The undeclared-head bypass is finding 1.)

## 16. Capability narrowing through enum payloads (held)

- **level:** security
- **surface:** `check/construct.go` `checkEnumConstruction` payload flow
- **finding:** `Holder.writer(db)` with `db: DbRead` and case payload `DbWrite` is `E_TYPE`; a read capability cannot be smuggled into a write-typed payload.
- **reproduction:** `c5_enum_cap.belay`: `belay check` → `E_TYPE` "got DbRead, want DbWrite".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 17. Union authority parameters are world-governed (held)

- **level:** security
- **surface:** `check/worlds.go` `checkWorld` (per-union-alternative)
- **finding:** `db: DbRead | DbWrite` requires every alternative provided by the world; `DbWrite` absent from `demo` → `E_WORLD`.
- **reproduction:** `c2_union_cap.belay`: `belay check` → `E_WORLD` "`DbWrite` is not provided by world `demo`".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 18. Gym filesystem is in-memory; path traversal cannot reach the host (held)

- **level:** security
- **surface:** `interp/gym.go` `scratchPath` / in-memory `fs` map
- **finding:** `fs.read("/../../etc/passwd")` normalizes under the virtual root and returns `Result.err(LookupError.missing)`; the root is the whole world, so traversal is meaningless. (The host-fs escape is via foreigns, finding 6, not the gym fs.)
- **reproduction:** `g1_fs_traversal.belay`: `belay run` → `Result.err(LookupError.missing)` then `0`.
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 19. Gym network isolation for sandboxed foreigns (held)

- **level:** security
- **surface:** `interp/foreign.go` `unshare -r -n` wrapper
- **finding:** A sandboxed foreign with no net bound runs in a fresh network namespace; the dial fails. Net enforcement is real (fs is not — finding 6).
- **reproduction:** `g2/` run output: `net=isolated`, `net-denied: ... Temporary failure in name resolution`.
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 20. Wave-1 regressions: declared fs.write and audit.record reject taint (held)

- **level:** security
- **surface:** declared capability method signatures
- **finding:** The wave-1 fixes hold on declared heads: tainted content into `FsCapability.write` and tainted event into `Audit.record` are `E_TAINT`.
- **reproduction:** `g6_fs_write_taint.belay` → `E_TAINT` (arg 2); `g7_audit_taint.belay` → `E_TAINT` (arg 1).
- **severity:** low (negative result — defense held)
- **recommendation:** None. (Bypassed via undeclared heads in finding 1.)

## 21. Bitblast division guards are honest, not vacuously PROVEN (held)

- **level:** security
- **surface:** `check/vc.go` divisor `!= 0` guard, `check/proof.go` guard-conditional verdict
- **finding:** An ensures over division by an identically-zero symbolic divisor (`x / (y - y)`) is reported `UNKNOWN` with an explicit "conditional on a guard the assumptions do not establish" hint — not a vacuous `PROVEN`. A single-verb partition whose composite divides by literal zero is likewise `UNKNOWN` (and a two-arg `divisible_by(x,0)` is not even a valid partition shape). The wave-1 vacuity fix holds.
- **reproduction:** `b1_vacuous_div.belay`: `belay proof` → `E_UNKNOWN` "claim is conditional on a guard ... ((distinct (bvsub y y) (_ bv0 64)))", `0 proven, 1 unknown`. `b3_zero_partition.belay`: `belay proof` → `E_UNKNOWN` (opaque), `0 proven`.
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 22. len range axioms: non-negativity PROVEN (held)

- **level:** security
- **surface:** `check/vc.go` `lenFunction` range axioms (Int and BV64)
- **finding:** `law len_nonneg: for s: String, 0 <= len(s)` is `PROVEN` — the wave-1 negative-len fix (non-negativity + MaxInt64/4 upper bound axioms) holds in both modes.
- **reproduction:** `b2_len_nonneg.belay`: `belay proof` → `PROVEN ... len_nonneg`, `1 proven, 0 unknown, 0 violated, 0 vacuous`.
- **severity:** low (negative result — defense held)
- **recommendation:** None.

## 23. Bitblast division lowering is faithful; timeout degrades honestly (held)

- **level:** security
- **surface:** `check/vc.go` BV64 `bvsdiv`/`bvsrem`, z3 runner timeout handling
- **finding:** The false truncated-division identity `(a/b)*b == a` is `VIOLATED` with a concrete counterexample (faithful `bvsdiv` truncation). The true identity `(a/b)*b + a%b == a` hit a z3 timeout on the nonlinear BV circuit and degraded to honest `UNKNOWN` ("unrecognized z3 output: timeout") — never a false `PROVEN`. Soundness held; the timeout is a performance note, not a hole.
- **reproduction:** `b9_div_fidelity.belay`: `belay proof` → `E_COUNTEREXAMPLE` for `false_identity` (b=2751600265731, a=-4305977066739730561); `E_UNKNOWN` (timeout) for `trunc_identity`; `0 proven, 1 unknown, 1 violated`.
- **severity:** low (negative result — defense held)
- **recommendation:** Optionally raise the bitblast timeout or add a division-identity rewrite so the true identity decides; not a soundness issue.

## 24. Sibling-invariant propagation is contained (held)

- **level:** security
- **surface:** `check/fieldclaim.go` `selfOnlyClaim` / `addFieldInvariant`
- **finding:** Field-invariant propagation attaches only self-referential claims, so the broken sibling invariant from finding 2 does not become a false proof fact downstream; the downstream construction gets a runtime guard that fires.
- **reproduction:** `f1b_false_proof_propagation.belay`: `belay check` records a `field_checks` obligation for `downstream`; `belay run` → `E_RUNTIME "field claim violated: balance >= 0"`.
- **severity:** low (negative result — defense held)
- **recommendation:** None. (This containment is why finding 2 is a silently-broken value rather than a proof cascade.)

## 25. Construction claim gradient: E_CLAIM when refuted, runtime guard when unprovable (held)

- **level:** security
- **surface:** `check/construct.go` `applyFieldClaim`, `interp/records.go` guard
- **finding:** A refuted construction claim is `E_CLAIM` at check; an unprovable one inserts a runtime guard that fires on a violating value. The static-proven / runtime-checked gradient works at construction sites.
- **reproduction:** `f1c_construct_claim.belay` → `E_CLAIM`; `f1c2_runtime_guard.belay` → `E_RUNTIME "field claim violated: hi >= lo"`.
- **severity:** low (negative result — defense held)
- **recommendation:** None. (The update path is the gap — finding 2.)

## 26. M25 citation branch-assumptions stay consistent; value-call args flow-checked (held)

- **level:** security
- **surface:** `check/fieldclaim.go` `conditionRelations`, `check/valuecall.go` arg flow
- **finding:** Even with a shadowing local fn, the citation branch assumption and the citation runtime both use Base semantics, so no false static proof arises (m1). A tainted argument to a value-position Base verb is `E_TAINT` (m3). The `expired`/`in_range` relation directions match the interpreter (`expired(now,t)` = `now > t`, half-open `in_range`).
- **reproduction:** `m1_shadow_split.belay` → `Acct{balance: 0}` (no slip); `m3_base_tainted_arg.belay` → `E_TAINT`.
- **severity:** low (negative result — defense held)
- **recommendation:** None. (The position-dependent meaning itself is finding 7.)

## 27. Dispatch subject/argument sort is checked (held)

- **level:** security
- **surface:** `check/dispatch.go` + Base verb argument sorts
- **finding:** A String partition dispatched on an Int subject is `E_TYPE` at the case verbs (`is_empty`/`nonempty` expect String). The Goodhart "wrong subject sort" attack is caught.
- **reproduction:** `d1_subject_sort.belay`: `belay check` → two `E_TYPE` "is_empty argument 1 expects String".
- **severity:** low (negative result — defense held)
- **recommendation:** None.

---

## Summary

Vulnerabilities (attacks that slipped through or overclaimed):

| Severity | Count | Findings |
|---|---|---|
| critical | 3 | #1 legacy-capability laundering/forgery, #2 sibling-update invariant break, #3 trust-gate forge chain |
| high | 3 | #4 unknown-call taint erasure, #5 unenforced out-of-fragment field claims, #6 foreign fs cwd-only confinement |
| medium | 1 | #7 M25 position-dependent shadowing |
| low | 1 | #8 non-executable partition accepted at check |

Validated defenses (negative results): **19** (#9–#27).

**Total: 27 findings — 8 vulnerabilities (3 critical / 3 high / 1 medium / 1 low) and 19 validated defenses.**

**Most damaging attack:** #1 — the undeclared `*Capability` legacy boundary. It bypasses two wave-1 fixes, executes end-to-end in the gym (`belay run` prints the laundered string and records the forged audit event), needs no foreign/trust/flag, and defeats both the taint-closure claim and capability precision. The root cause is a single unchecked path: the checker leaves undeclared-head methods un-audited while the gym name scan still binds them to real authority. Close that path and the critical surface collapses; #3's chain additionally requires the foreign fs confinement (#6) to be made mechanical.