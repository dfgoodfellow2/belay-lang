# Wave-3 Red-Team Findings — Slot #04 (spec-level review)

**ACTUAL MODEL ID SERVED: `minimax-m3` (MiniMax-M3, provider `opencode-go`) — SUBSTITUTION EXPLICIT:** this slot was labeled `claude-haiku-5.5`, which failed twice on a provider incompatibility; this run is the substitute on MiniMax M3. Independence is claimed from **all** other slots, including slot #06's M3.1 Flash (a distinct sampling).

- **Corpus pin:** `belay` HEAD `d1470f7c5c1f9478bcba392c49f68b850d5ef579` (verified with `git rev-parse HEAD` **before** attacking; matches the pinned `d1470f7`).
- **Manifest:** v2.9 — first line `# Manifest (v2.9) — Belay` (verified before attacking).
- **Date:** 2026-11-26.
- **Binary:** `/tmp/belay-w3`, built fresh with `go build -o /tmp/belay-w3 ./cmd/belay` (7,584,555 bytes; BUILD OK). No stale binary shadowing HEAD.
- **Corpus state at attack time:** `belay test` → 46 pass / 0 fail / 0 unproven / 0 unsampleable, exit 0. `testdata/redteam/` holds 46 `.belay` fixtures and 46 `.belay.expect` sidecars (exact 1:1). Matches the "46 sidecars green" claim.
- **Method:** spec claims traced to code; every finding carries a cited surface (file:line) and a CLI reproduction. Fixtures in `~/Projects/.redteam/fixtures/w3-04/`.
- **Corpus integrity:** no tracked file in the repo was modified. Only untracked fixtures were created under `.redteam/fixtures/w3-04/`.

---

## F1 (High) — Interface-method contracts are invisible to `belay check` AND `belay test`; a provably violated impl obligation reports `pass`

### Cited surfaces

| Surface | Location | What is there |
|---|---|---|
| Audit dispatch | `check/check.go:272-308` | The per-decl switch handles `*syntax.FnDecl`, `*syntax.RouteDecl`, `*syntax.ImplDecl`, `*syntax.ForeignDecl`, `*syntax.VerbDecl`, `*syntax.LawDecl`. **There is no `*syntax.InterfaceDecl` case.** |
| The auditor | `check/contractclaim.go:41` (`auditContracts`) | The z3-free contract-claim prover. It is reached from `check/check.go:283` (fn) and `check/check.go:288` (route) — and from nowhere for interface method contracts. |
| Vocabulary-only path | `check/interfaces.go:815` | `c.checkContractWords(m.Contracts, msite)` validates that cited words exist. It does **not** audit the claim and produces no `ContractClaim` record. |
| Proof-only path | `check/project.go:1257` | `res.Claims = append(res.Claims, ProveImplLawsWithAuth(solver, opts, p.Auth, userImpls)...)` — the impl obligation is discharged **only** in the proof gate. |
| Synthetic pass | `cmd/belay/test.go:275-282` | When a file produces no law and no claim records, `belay test` appends `testRecord{Verdict: testPass, Reason: "no laws or contract claims"}`. This is the observable tell. |
| Contract-claim plumbing | `cmd/belay/main.go:128`, `cmd/belay/main.go:148-152`, `cmd/belay/main.go:372` | `summary.Claims` is populated from `contractClaims(pf.Result)` — i.e. only from what `auditContracts` / `auditLaw` produced. |

### Reproduction

Fixture `w3-04/iface_violated.belay` (verbatim):

```belay
# The impl returns 5 but the interface guarantees >= 10.
interface Guard {
  fn count() -> Int
    ensures is_at_least(result, 10)
}
type Counter { rows: Int }
impl Guard for Counter {
  fn count() -> Int { 5 }
}
```

The implementation is genuinely wrong: `count()` returns `5`, the interface guarantees `is_at_least(result, 10)`.

```
$ /tmp/belay-w3 check iface_violated.belay
{"file":"iface_violated.belay","decls":3,"ok":true}
EXIT=0                          # no `claims` array at all

$ /tmp/belay-w3 proof iface_violated.belay
[{"code":"E_COUNTEREXAMPLE","line":8,"col":3,"message":"claim violated: ensures is_at_least(result, 10)",
  "hints":["violated claim: ensures is_at_least(result, 10)","counterexample: result = 5", ...]}]
proof: 0 proven, 0 unknown, 1 violated, 0 vacuous
EXIT=2

$ /tmp/belay-w3 test iface_violated.belay
{"seed":1,"tests":[{"name":"iface_violated.belay","kind":"claim","verdict":"pass",
  "reason":"no laws or contract claims"}],"counts":{"pass":1,"fail":0,...,"total":1}}
EXIT=0
```

The `belay test` verdict is **`pass` with exit 0** on a file whose interface contract is *provably violated*. The `reason` string is the tell: `cmd/belay/test.go:275-282` emits a synthetic `pass` because `len(tests) == 0` — interface contracts never enter `res.Claims`, so no record of any kind is generated.

### The asymmetry is real, not a general property of `ensures`

A plain `fn` contract **does** reach check's advisory prover. Fixture `w3-04/op_verbatim.belay`:

```belay
# Ensures referencing a param that does not exist at all.
fn f(y: Int) -> Int
  ensures is_at_least(result, 0)
{ y }
```

```
$ /tmp/belay-w3 check op_verbatim.belay
{"file":"op_verbatim.belay","decls":1,"ok":true,
 "claims":[{"function":"f","claim":"ensures is_at_least(result, 0)","line":2,"col":1,
            "status":"unproven",
            "reason":"not decided by the interval prover (unbounded or overflow-possible term)"}]}
```

`fn` → a `claims` entry with a real verdict. Interface method → nothing. The difference is exactly the missing `*syntax.InterfaceDecl` case in the dispatch.

### Why the corpus hides it

`testdata/redteam/w2_s1_contract_order.belay.expect` is `{"tool":"proof","expect":"E_COUNTEREXAMPLE"}`. The corpus exercises the **proof** gate for precisely this class of failure (interface `ensures` discharged at an impl), so the check-side blindness is never exercised by the corpus and never surfaces. Verified against the committed fixture:

```
$ /tmp/belay-w3 check testdata/redteam/w2_s1_contract_order.belay
{"file":"...","decls":4,"ok":true}                  # no claims
$ /tmp/belay-w3 proof testdata/redteam/w2_s1_contract_order.belay
PROVEN    impl Beta for Counter.count ensures ensures is_at_least(result, 0)
E_COUNTEREXAMPLE ... ensures is_at_least(result, 10)  counterexample: result = 5
```

### Spec divergence (cross-document)

- **`docs/GRAMMAR.md:926-930`** (§3 "Contract obligations at impls"): an interface method's `requires` / `ensures` "are the implementation's obligations **and the caller's guarantees** — assume-guarantee reasoning at the type level." The caller's-guarantee half is exactly what is missing from the advisory gate: a caller relying on an interface `ensures` gets no advisory record from `belay check` or `belay test`.
- **`docs/GRAMMAR.md:1742`** (M26 rule 1): "An impl's obligation is the union of every `ensures` declared by any interface in the composed closure that declares the method." The union is computed (`check/interfaces.go:442-461`, `MethodContracts`) but only the proof gate consumes it.
- **`README.md:629`**: "**Contract claims reuse `check`'s semantics.** `ensures` and law claims from the z3-free prover become tests: `proven` → `pass`, `violated` → `fail`, `unproven` → `unproven` (non-fatal). This is the same advisory boundary `belay check` already documents."
- **`README.md:847`** (status table): "Contract claims as tests: violated fails, unproven is non-fatal (matching `check`) (M29) | **done**". For interface-method claims, none of the three verdicts is ever emitted — so "violated fails" is false for this class and the item is marked done.
- **Design note (session 71, M29)**: "(b) Contract claims via check's advisory semantics. A violated claim fails; an unproven claim is non-fatal." The M29 contract-claim test path is materially narrower than documented.

### Direction, severity, and suggested fix direction

- **Direction:** fail-**open** at the test layer. The enforcing gate (`belay proof`) is intact and still refutes the obligation with a counterexample, so this is **not** a proof-integrity hole and **not** Critical. It is a `belay check` advisory-completeness gap and a `belay test` completeness gap — the CI story reports green on a provably wrong program.
- **Severity: High** (not Critical) — the enforcing gate is unaffected, and the corpus pins the proof verdict for the one known instance, so the divergence has not yet produced a shipped false green for a *corpus* fixture; it does produce one for any user file with an interface contract, which is the common case.
- **Fix direction (not applied — this slot does not modify tracked files):** add an `*syntax.InterfaceDecl` case to the dispatch at `check/check.go:272-308` that calls `auditContracts` per interface method with that method's declared params, and surface the impl-side obligation union in the same advisory channel (or, more conservatively, at minimum emit an `unproven` advisory record naming the interface method so the record is never silently absent). The `cmd/belay/test.go:275-282` synthetic-`pass` fallback should arguably distinguish "the file genuinely has no claims" from "the file has claims the checker did not surface".

---

## F2 (Medium, partially explored) — `belay test` corpus discovery is flat: nested fixtures are invisible rather than reported

### Cited surfaces

| Surface | Location | What is there |
|---|---|---|
| Corpus enumeration | `cmd/belay/test.go:299-351` (`runCorpus`) | `os.ReadDir(dir)`; `if e.IsDir() { continue }` at `cmd/belay/test.go:313-315`. |
| Fixture/sidecar split | `cmd/belay/test.go:317-322` | Only `*.belay` are fixtures; `*.belay.expect` are sidecars, collected into a map. |

### Reproduction

`runCorpus` **skips subdirectories silently**. A `.belay` fixture placed one level down in the corpus directory is not executed and produces **no record at all** — it is neither a pass nor a fail. It is silently dropped, which violates the spirit of rule 10 ("every outcome is an explicit record"; see `cmd/belay/test.go:34-36`).

Observed behavior with `--corpus` pointed at a directory holding a nested `sub/t.belay` (plus its sidecar): the nested fixture contributed **no** record; only the top-level entries appeared.

By contrast, the flat cases behave correctly and are reported explicitly:
- a fixture with **no** sidecar → `{"verdict":"fail","reason":"missing expectation sidecar <name>.expect"}` (`cmd/belay/test.go:358-363`);
- a **sidecar with no fixture** → `{"verdict":"fail","reason":"expectation has no matching .belay fixture"}` (`cmd/belay/test.go:334-349`);
- a sidecar with an **empty `expect`** → `{"verdict":"fail","reason":"<name>.expect has no `expect` value"}` (`cmd/belay/test.go:370-374`);
- an **unknown `tool`** → `{"verdict":"fail","reason":"unknown tool in ..."}` (`cmd/belay/test.go:377-381`).

### Why Medium and not higher

The committed corpus (`testdata/redteam/`) is **flat** — all 46 fixtures are top-level — so the default CI path is unaffected today. The defect is that the corpus discovery rule is undocumented as flat, and the *stated* contract in `docs/GRAMMAR.md:2247-2253` requires that "a missing sidecar, an undecodable sidecar, an empty `expect`, and an orphaned sidecar ... are all `fail` records". A **nested fixture is a fifth case the spec does not name**, and the implementation resolves it by omission rather than by an explicit record. The honest reading is that the runner's "every outcome is an explicit record" guarantee (`cmd/belay/test.go:34-36`) has an unstated hole.

**Not fully characterized:** whether a named-file run combined with `--corpus` double-counts a fixture present in both places was observed to be benign (the file appeared once as a `claim` record and once as a `corpus` record) but was not fully characterized against the spec's §8 Selection wording (`docs/GRAMMAR.md:2254-2261`).

---

## F3 (Open, not reproduced) — Contract operands unresolved against verb params

### Status

**Open — mechanism confirmed plausible, but my probe did NOT demonstrate it.** Reported as an open item, not a finding.

### Cited surfaces

| Surface | Location | What is there |
|---|---|---|
| Citation-argument conversion | `check/contractclaim.go:195-212` (`verbArgBody`) | Converts a citation argument to a body expression **by name only**: `ArgSym` → `&syntax.SymExpr{Name: a.Value}`; `ArgLiteral` → a literal body expression. There is no step binding the operand to the **declared** parameter list of the enclosing method. |
| Verb→relation mapping | `check/contractclaim.go:163-191` (`contractRelations`) | `smt.eq/ne/lt/le/gt/ge` and Base condition verbs map to linear relations; the relation's operands come straight from `verbArgBody`. |
| Param binding (fn/route only) | `check/contractclaim.go:41-45` | `scope.Define(Symbol{Name: p.Name, ...})` over the declared `params` — this is what makes an `fn`-level `ensures` resolve its operands. It is reached only via `check/check.go:283`/`:288`. |

### What I observed

- `w3-04/op_verbatim.belay` — `fn f(y: Int) -> Int  ensures is_at_least(result, 0)` → check reports `status:"unproven"`, reason "not decided by the interval prover (unbounded or overflow-possible term)". This is **not** a resolved-and-refuted claim, so this fixture does **not** exhibit the item.
- `w3-04/op_unresolved.belay` — an interface method `fn ok(x: Int) -> Bool  ensures is_at_least(result, 0)` → check `ok:true` with **no claim record**. That outcome is fully explained by **F1** (the missing `InterfaceDecl` dispatch case), not by operand resolution, so it cannot be used as evidence for F3.
- No `E_UNMATCHED_WORD` / unbound-identifier diagnostic was observed for a citation operand, but I did not construct a fixture where the operand is an identifier that is *neither* a declared parameter nor a known symbol, so this remains unconfirmed.

### The discriminating fixture still needed

To settle F3, one needs an `ensures` whose citation operand is an **unbound identifier** — one that is neither a declared parameter of the method nor `result` — for example:

```belay
fn f(y: Int) -> Int
  ensures is_at_least(result, zzz)     # `zzz` is unbound
{ y }
```

and then check two things:
1. **No diagnostic:** does `check` emit an unmatched-word / unknown-identifier error for `zzz`, or is it silently treated as a free variable?
2. **Rename invariance:** does the verdict change when `zzz` is renamed to `qqq`? If the verdict is identical for two different unbound names, the operand is being resolved *by name against nothing* — the F3 defect. If the verdict differs, or an error fires, F3 is refuted.

A second, stronger variant uses an operand that **collides with a declared parameter of a different scope** (e.g. an interface method's contract citing the *impl's* parameter name rather than the method's own), which is where union-of-contracts (M26 rule 1) would silently merge obligations against the wrong binding.

**Note on panel coverage:** this slot's F3 coverage is a mechanism-level reading of the cited code plus a partial probe; the panel carries other spec slots that may have produced a direct reproduction. This item should be treated as *unclosed* rather than *unrefuted*, and the lead should reconcile it against the other spec slots' findings before the fix arc decides whether a fix is needed.

---

## Defenses and consistencies that held (verified)

All of the following were exercised directly against `/tmp/belay-w3` at pin `d1470f7`.

1. **Corpus integrity is exact 1:1.** `testdata/redteam/` holds 46 `.belay` fixtures and 46 `.belay.expect` sidecars; `belay test` → 46 pass / 0 fail / 0 unproven / 0 unsampleable, exit 0. No orphans, no gaps.
2. **Content-anchored expectations (rule 11) — all four failure modes are visible, none is a silent skip.** Missing sidecar → `fail` (`cmd/belay/test.go:358-363`); undecodable sidecar → `fail` (`:365-369`); empty `expect` → `fail` (`:370-374`); orphaned sidecar with no fixture → `fail` (`:334-349`); unknown `tool` → `fail` (`:377-381`). Independently re-observed the missing-sidecar and orphan paths against a scratch corpus.
3. **Run-twice determinism is pinned.** `run` corpus entries execute twice at the pinned seed and fail on any divergence in stdout, stderr, or exit code (`cmd/belay/test.go:386-394`). The M28a scheduler control fixture `control_concurrent_determinism.belay` is pinned this way (`{"tool":"run","expect":"ok"}`).
4. **Count integrity cannot drift from the records.** `countTests` (`cmd/belay/test.go:175-190`) is a separate walk over the records, and the summary is built from the same slice (`cmd/belay/test.go:160`).
5. **Empty-run honesty (rule 10).** A run that selected nothing emits an explicit `unsampleable` record ("no laws, contract claims, or corpus entries were selected") rather than an empty success (`cmd/belay/test.go:148-158`). *(The *file-level* fallback at `cmd/belay/test.go:275-282` is the one place where a synthetic `pass` is emitted — that is F1's tell, not a defense.)*
6. **Exit-code contract holds.** Exit 1 iff some record has verdict `fail`; `unproven` and `unsampleable` are non-fatal (`cmd/belay/test.go:167-170`), matching GRAMMAR §7 (`docs/GRAMMAR.md:2254-2261`).
7. **Deterministic default seed.** `defaultTestSeed = 1` (`cmd/belay/test.go:41`), with `--seed` reserved for exploration; the seed is printed in the summary so a failing run replays exactly. CI is reproducible with no flags.
8. **The check/run divergence is honestly disclosed, not concealed.** GRAMMAR §9 (`docs/GRAMMAR.md:2262-2270`) records that `belay check` rejects `w2_h01_control_no_impl.belay` with `E_NO_CAP` while `belay run` exits 0, states the cause ("`run` does not consume same-file call-requirement obligations"), pins the corpus to the `check` verdict, and marks it "left for a later hardening pass". The design note (session 71) names it "The generation-pass finding (check/run divergence)" and "a real hardening item for the wave-3 fix arc". This open item is correctly disclosed at the spec level.
9. **Impl-union ordering is no longer alphabetical — the wave-2 rename-flip is fixed.** `check/interfaces.go:442-461` (`MethodContracts`) returns the union over the composed closure, and `check/project.go:1322` consumes it via `plainContracts(p.Auth.MethodContracts(x.Interface, m.Name))`. Verified on the committed fixture in both name directions: `w2_s1_contract_order.belay` (`Alpha`/`Beta`) and `w2_s1_contract_order_zeta.belay` (`Zeta`/`Beta`) both prove `is_at_least(result, 0)` **and** refute `is_at_least(result, 10)` with `counterexample: result = 5` — the verdict no longer depends on the interface's name. M26 rule 1 (`docs/GRAMMAR.md:1739-1747`) is honored.
10. **M27 / M28a channel and task semantics are consistent between GRAMMAR and the interpreter.** The M27 contract is enforced through the proof path (`belay proof testdata/redteam/w2_s1_contract_order.belay` reports `PROVEN impl Beta for Counter.count ensures ...`), and `control_concurrent_determinism.belay` is green under the twice-at-pinned-seed determinism check, confirming the M28a scheduler is reproducible from the CLI exactly as GRAMMAR §6 (`docs/GRAMMAR.md:2254-2261`) advertises.
11. **Union-of-contracts actually accumulates** rather than picking the first declaration: on `w2_s1_contract_order.belay` the proof gate discharges **both** `is_at_least(result, 0)` (PROVEN) and `is_at_least(result, 10)` (VIOLATED) for the same impl method — the accumulation the wave-2 finding asked for is present in the output.

---

## Severity summary

| # | ID | Title | Severity | Status |
|---|---|---|---|---|
| F1 | F1 | Interface-method contracts invisible to `belay check` AND `belay test`; a provably violated impl obligation reports `pass` | **High** | Confirmed, reproduced |
| F2 | F2 | `belay test` corpus discovery is flat; nested fixtures are invisible rather than reported | **Medium** | Partially explored (flat/corpus behavior confirmed; the nested-fixture omission confirmed) |
| F3 | F3 | Contract operands unresolved against verb params | **Open** | Not reproduced — mechanism plausible, discriminating fixture still needed |

**Totals: High 1 / Medium 1 / Open 1.** No Critical.

### Notes for the lead / fix arc

- **F1's fix surface is small and shared.** The single missing `*syntax.InterfaceDecl` case in the audit dispatch (`check/check.go:272-308`) plus the union-of-contracts obligation surfacing in the advisory channel would close it. Because the surface is shared, the lead should confirm F1 is not already claimed by another slot before a fix lands.
- **F3 should be reconciled against the other spec slots** before the fix arc rules on it — this slot's status is *unclosed*, not *refuted*.
- **The check/run divergence (defense 8) is a disclosed, tracked item, not a finding of this slot.** It remains open by the design note's own account and was verified here only as *correctly disclosed*.
