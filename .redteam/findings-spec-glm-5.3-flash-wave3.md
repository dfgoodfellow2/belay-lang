# Wave-3 red-team findings — slot #05, spec level

- **Model (as served, rule 11):** `opencode-go/glm-5.3-flash` (GLM-5.3-Flash)
- **Pin:** belay HEAD `d1470f7c5c1f9478bcba392c49f68b850d5ef579` (M22–M29 landed)
- **Date:** 2026-11-26
- **Corpus state (verified before attacking):** `git rev-parse HEAD` = `d1470f7` ✓; manifest first heading = `# Manifest (v2.9) — Belay` ✓; binary built fresh at `/tmp/belay-w3`; `belay test` = **46/46 sidecars green, exit 0**.
- **Scope:** GRAMMAR vs `builtins/builtins.go`, M26 union-of-contracts machinery, migration tooling (Base-citation / REVIEW-stub behavior), cross-document consistency (manifest v2.9 ↔ design note ↔ README ↔ GRAMMAR, M26–M29 sections), and the M22–M26 gate behaviors (E_UNMATCHED_WORD, named args, E_UNKNOWN_TYPE two-tier, hash-pinned audit grants, E_FS_CONFINE).
- **Independence:** no other attacker's findings file was read. No tracked repo file was modified (`git status` clean apart from the pre-existing untracked `.redteam/fixtures/`).
- **Fixtures:** `~/Projects/.redteam/fixtures/w3-05/` (all reproductions runnable with `/tmp/belay-w3`).

## Findings

### F1 — Medium — `belay migrate` REVIEW-stub output fails `belay check`; GRAMMAR promises the opposite (M9b "stays checkable", M23 rule 2 "round-trips through belay check") and contradicts its own M26 section

- **Surface:** `migrate/` (migrator output), `docs/GRAMMAR.md` M9b §"belay migrate" (lines ~419–424: "*the stub never cites the proposed verb: the contract DAG forbids self-citation, so the generated file stays checkable*"), GRAMMAR M23 rule 2 ("*Migrate output round-trips through `belay check`*") vs GRAMMAR M26 rule 9 ("*A `when` or dispatch citing a declared project composite … is a check-time `E_TYPE`*").
- **Reproduction** (fixtures `legacy.belay`, `mig/strpick/strpick.belay`):
  - Input: legacy `if a + b > 0 { 1 } else { 2 }` (arithmetic path) or `if s == t` over `String`s (non-Int path), under `module legacy exposing (pick)`.
  - `belay migrate` emits:
    ```belay
    # REVIEW: migrate proposed this verb — verify the claim
    verb is_condition_a_b(a: Int, b: Int):
      ensures is_equal(0, 0)

    fn pick(a: Int, b: Int) -> Int
    {
      when is_condition_a_b(a, b) { ... }
    ```
  - `belay check` on the migrated file: `E_TYPE: condition verb is_condition_a_b has no runtime definition`, **exit 2** — on both the arithmetic path and the non-Int comparison path. The stub's *ensures* line indeed does not self-cite, but the *call-site `when`* cites the proposed composite, which M26 rule 9 made a check-time error.
  - Control: the Int-comparison path (`mig/intcmp/intcmp.belay`) emits `when is_less_than(a, b)` (executable Base citation) plus the named `verb is_a_under_b` documentation block, and that output **does** round-trip through `check` (exit 0).
- **Cross-doc state:** the design note (session 67, "Design issues") already records "*Composite when-citations are rejected, so migrate emits direct Base citations; the named proposals remain as documentation*" — i.e. the repo's own design record knows the stub path is no longer checkable, but GRAMMAR's M9b and M23 sentences were never reconciled and the shipped migrator still writes the composite-citing output. Three spec sections (M9b, M23, M26) and the design note disagree; the implementation sides with M26.
- **Severity rationale:** Medium — a documented tooling contract ("migrate output is checkable") is false for two of the migrator's three paths, the doc self-contradicts, and a user following the documented M9b REVIEW-stub workflow gets a check-red file the doc says is green. Not a soundness hole (the failure is loud, fail-closed).

### F2 — Medium — `belay check`'s advisory-claims surface skips impl methods entirely (fn/route/law contracts get claims items; impl obligations get nothing), which converts into a false-green M29 corpus record

- **Surface:** `check/check.go:283–295` — the `FnDecl`/`RouteDecl` arms call `c.auditContracts(...)` and `LawDecl` calls `c.auditLaw(...)` (M22 rule 5, M26 rule 4), but the `ImplDecl` arm calls only `c.checkImpl(...)`; `checkImpl` (`check/interfaces.go:792–817`) runs `checkContractWords` but never `auditContracts` (`check/contractclaim.go:41` is wired only for fn/route). GRAMMAR M18a rule 3 promises impl obligations only at `belay proof`; M26 rule 4 promises laws in check; neither sentence is literally false — but the asymmetry is real and consequential.
- **Reproduction** (fixtures `impl_violated2.belay` vs `fn_violated2.belay`):
  - `fn bad() -> Int ensures smt.eq(result, 3) { 5 }` — `belay check` emits a `claims` item (`"function":"bad", ... "status":...`) as the M22 teaching surface; `belay proof` reports `1 violated`.
  - The exact same shape as an impl method (`impl Alpha for Box { fn bad() -> Int { 5 } }` under `interface Alpha { fn bad() -> Int ensures smt.eq(result, 3) }`) — `belay check` prints `{"ok":true}` with **no claims item at all** (not even `unproven`), while `belay proof` reports `E_COUNTEREXAMPLE: claim violated: ensures smt.eq(result, 3), counterexample: result = 5` (exit 2).
  - Provable control (`impl_provable_control.belay`: `requires smt.ge(n, 1)`-carrying impl of `ensures is_positive(result)`) — check silent; proof `1 proven`.
- **Why Medium:** (a) M22 rule 5's stated design intent is "*check teaches, proof enforces … a provably false contract is no longer silently green*" — impl methods, exactly the surface where wave-2's S1/S2 union bugs lived, are absent from the teaching surface; (b) M29 rule 4 derives corpus `claim` tests from **check**'s records, so a sidecar with the human-chosen `tool: check` over an impl-obligation fixture is green while `belay proof` is red — the same shape as the check/run `E_NO_CAP` divergence the project itself recorded at M29 as "*a real hardening item …, not silently blessed*". The enforcing gate holds (proof catches everything tested), so this is a gap in the advisory/CI layer, not a soundness break.
- **Repair sketch:** call `auditContracts` for each impl method in `checkImpl` (merging `plainContracts(MethodContracts(...))` with the impl's own contracts, as `implFn` already does at `check/project.go:1321`).

### F3 — Low — the documented "legacy `*Capability` head" spelling is unparseable; the docs still describe its behavior as a live boundary

- **Surface:** GRAMMAR M18a rule 2 ("*a legacy `*Capability` head*"), M18b rule 5 ("*An undeclared `*Capability` head is not governed by worlds … it keeps M18a's honest opaque, name-dispatched behavior*"), M24 type-resolution note ("*An unapplied `*Capability` head remains the legacy boundary*"), M26 rule 7; README lines 209, 775, 820, 1013–1017; manifest M18b bullet ("*stays honestly opaque/name-dispatched*").
- **Reproduction** (`unknown_undeclared_cap.belay`): `fn f(c: *GhostCapability) -> Int` → `E_PARSE: expected a type … found invalid token` (exit 2). The `*` prefix has never been part of the implemented type grammar; there is no `*Name` production in GRAMMAR's own EBNF either.
- **What still holds:** the M26 rule 7 *substance* is verified for the star-less spelling — `fn f(c: GhostCapability)` (undeclared, `Capability`-suffixed) → `E_UNKNOWN_TYPE` with did-you-mean (`unknown_undeclared_cap_nostar.belay`), and the declared `DbCapability` passes (`unknown_declared_cap_ok.belay`). The name-dispatched opaque behavior the M18b/M18a text describes is simply unreachable: the seam M26 closed cannot be spelled, yet four GRAMMAR sites, three README rows, and the manifest still present it as a current legacy boundary. Fail-closed either way; doc-hygiene drift only.

### F4 — Low — `in_range` doc spelling drift: GRAMMAR M9a teaches `in_range(lo, x, hi)`; the declared parameter names are `value, lo, hi`, so the doc's own labels get two `E_NAMED_ARG`s

- **Surface:** GRAMMAR M9a rule 5 vs `syntax/conditions.go:52` (`ArgName: ["value", "lo", "hi"]`); GRAMMAR M25 rule 1 explicitly notes position 0 is not `lo` but never updates M9a.
- **Reproduction** (`namedarg_docspell_full.belay`): `in_range(lo: a, x: b, hi: c)` → **two** `E_NAMED_ARG`s (`lo` is not position 0's name; `x` is not a declared name at all). Positional `in_range(lo, x, hi)` works fine, and the correct labels `in_range(value: 0, lo: x, hi: 3)` are accepted (`namedarg_value_ok.belay`, exit 0) — so the M24/M25 named-arg machinery itself is correct; the M9a text is the stale half.

### Notes (not graded findings)

- **No `true`/`false` Bool literals.** The body `Atom` production has no Bool literal; `let _ = true` yields `E_UNMATCHED_WORD: unknown symbol: true`. Spec-consistent (GRAMMAR never claims them; Bool values arise from comparisons and Base condition verbs) but a usability surprise worth one line in GRAMMAR's lexical rules.
- **Did-you-mean quality.** Unapplied unknown type `Gost` suggests `List` (nearest by edit distance over the declared table) — honest but unhelpful; no spec violation.
- **Migrate drops an interior top-level comment.** A comment between the module header and the first fn is lost in the rewritten output (`mig/strpick/strpick.belay`); the *promised* leading comment block does survive above the proposed verb (`mig/lead/leadpick.belay`), and the formatter drops outside-body comments anyway — partially consistent, note only.
- **GRAMMAR M17b phrasing.** Calls the M17b method table "the third section of `builtins/builtins.go`"; builtins.go is one flat `Methods` table. Trivial.
- **Pre-existing M29 divergence (not re-found):** the check/run `E_NO_CAP` gap on `w2_h01_control_no_impl.belay` is already recorded honestly in README M29, manifest v2.9, and design note session 71. Confirmed still present; correctly documented.

## Defenses and consistencies that held (verified empirically unless noted)

1. **M26 union-of-contracts, child-first, both directions.** `impl Beta for Counter` violating the child's `ensures smt.le(result, 100)` with body `500` → `E_COUNTEREXAMPLE` at the impl (`m26_union_child_ensures.belay`); violating the parent's `ensures smt.ge(result, 0)` with `-7` → violated (`m26_union_parent_ensures.belay`). Code-verified: `AuthorityTable.MethodContracts` unions every contract in the closure over `closureChildFirst` (`check/interfaces.go:452–466`), wired into `Project.implFn` (`check/project.go:1321`) and `ProveImplLawsWithAuth` (`check/project.go:1257`) against the **project** table, so compound user-interface laws are discharged per implementor.
2. **methodConflicts extended to user interfaces** (M26 rule 2 / GRAMMAR M18a r11): a child redeclaring an inherited method with a different signature is `E_INTERFACE` (`check/interfaces.go:717`); pinned by corpus sidecar `w2_s3_composed_conflict`.
3. **Authority impl targets** (M26 rule 2): a Base primitive may implement only a Base value-type interface; `checkImplShape` rejects `impl DbRead for Int` at declaration (`check/interfaces.go:828–836`).
4. **Hash-pinned audit grants (M22 rule 3 / M26 rule 10) — all six documented behaviors verified** (`audit/` fixtures, canonical hash computed with `check.ForeignHash` = `9021b312…ef599` for `foreign trusted go.clean_attack (s: String) -> String`): matching grant → ok; mismatched hash → `E_FOREIGN` naming both hashes; no grant → `E_FOREIGN "trusted but has no audit grant"`; `hash:<sha256>` spelling accepted; an entry with no hash grants nothing; `--allow-unaudited-trusted` is the working escape. **Plus the stronger content-binding test:** the same name and grant against a declaration whose parameter type changed to `Tainted<String>` is denied — a grant binds the audited declaration, not merely its name.
5. **E_UNMATCHED_WORD coverage (M23 rule 1) — 3/3 shapes:** a contract citation typo (`is_positve` → did-you-mean `is_positive`), a `when`-condition typo, and an M20 compound-claim callee (`ensures !ghost_less(a, b)`) are all rejected loudly.
6. **Named arguments (M24 rule 5 / M25 rule 1):** `is_positive(value: n)` accepted; `in_range(lo: 0, n, hi: 3)` → `E_NAMED_ARG` exactly as M25 documents; user-interface method names take precedence over same-named Base declarations with an explicit ambiguity diagnostic (`check/namedarg.go:98–149`).
7. **E_UNKNOWN_TYPE two-tier (M24 rule 4):** unapplied unknown `Gost` → `E_UNKNOWN_TYPE` + did-you-mean; applied unknown `Principal<Student>` → legal opaque scheme (ok); known head with unknown argument `List<Ghost>` → error; undeclared `GhostCapability` → `E_UNKNOWN_TYPE` (M26 rule 7, star-less spelling).
8. **E_FS_CONFINE and M28b structural confinement — the full matrix** (`fsconfine/` fixtures, real tier = `--fs-real --world local`): `fs.write("../escape.txt")` → `E_FS_CONFINE` (exit 4), no host file written; confined-but-missing `fs.read` → `Result.err(LookupError.missing)` as a **value** (exit 0), `fs.exists` → `false`, `fs.list` → empty; absolute host path `/etc/passwd` is **rebased** into the primary root (returns the root's sentinel content, never the host's); a symlink inside the root pointing to `/tmp/opencode` is denied on write (`E_FS_CONFINE`), nothing lands at the target; in-root writes work in the real tier; the sandbox tier (no `--fs-real`) runs the same program purely virtually with the host untouched.
9. **Migrate, where the docs are accurate:** the Int-comparison path emits the executable Base citation and round-trips through `belay check`; the promised leading comment block survives above the proposed verb block, which is inserted after the `module` header, never before it; a file with nothing to rewrite is returned byte-for-byte; migration is idempotent (0 rewrites on the second pass).
10. **M29 selection and verdict rules (rules 1–9):** named files contribute law+claim tests without the corpus; `--corpus` explicitly includes the 46 sidecars (total 48 with my two fixtures); a non-Int quantifier (`String`) is recorded `unsampleable` with the reason, and an unencodable claim is `unproven` — both non-fatal; boundary-inclusive sampling catches `law { for n: Int; n - 1 < n }` failing at `n = MinInt64` → verdict `fail`, **exit 1**; default seed `1`; structured JSON summary on stdout.
11. **The builtins source-of-truth claim.** `builtins/builtins.go` ↔ GRAMMAR's three tables mirror exactly (String ×12 = M10's 5 + M17b's 7; Int ×1; List ×7; Map ×5). The checker types built-in method calls through `builtins.Lookup` (`check/check.go:2487`), the element constraints the table cannot express (`List<Int>.join`, `List<Int>.sum`) are enforced in the checker exactly as GRAMMAR documents, and diagnostics render signatures from the same table (`Method.Signature`).
12. **Cross-document consistency, one pass:** README's M28b/M29 sections, GRAMMAR's M28b/M29 sections, manifest v2.9 (headline + version notes), and design-note sessions 67–71 agree on the substantive claims — the two-tier real/sandbox split, the rebasing rule, the sidecar shape and generation pass, the fixed seed, the 46-count, and the honestly-recorded check/run divergence. The real drift found in that pass is exactly F1, F3, and F4 above.

## Severity summary

| # | Severity | Finding | One-line reproduction |
|---|---|---|---|
| F1 | **Medium** | Migrate REVIEW-stub output fails `belay check`; GRAMMAR M9b/M23 promise checkability and contradict M26 rule 9 | `belay migrate` an arithmetic or non-Int legacy `if`; `belay check` the output → `E_TYPE` exit 2 |
| F2 | **Medium** | `belay check` advisory-claims surface skips impl methods; M29 `tool: check` sidecars go false-green | impl with `ensures smt.eq(result, 3) { 5 }`: check `ok:true` (no claims), proof `E_COUNTEREXAMPLE` |
| F3 | Low | Documented `*Capability` legacy spelling unparseable; stale "name-dispatched legacy boundary" text in GRAMMAR/README/manifest | `fn f(c: *GhostCapability)` → `E_PARSE` |
| F4 | Low | `in_range` doc-spelling drift (M9a `lo, x, hi` vs declared `value, lo, hi`) | `in_range(lo: a, x: b, hi: c)` → 2× `E_NAMED_ARG` |

**Counts:** 2 Medium, 2 Low, 5 notes. No High/Critical: every soundness-critical gate probed this wave (union-of-contracts, hash-pinned trust, taint-adjacent audit binding, fs confinement, corpus verdicts, the builtin table) held under attack, and both Medium items are documented-contract/doc-consistency failures with loud, fail-closed behavior rather than silent escapes.

**Headline verdicts:** the wave-2/wave-3 fix arc is real — the M26 union-of-contracts machinery, the hash-pinned audit gate, M28b's declared-root confinement, and the M29 corpus runner all resist the attacks I ran, and GRAMMAR's builtin-table claim is genuinely source-of-truth-backed. The two Medium findings both live in the *documentation-contract* layer the project treats as normative: migrate's checkability promise is stale against its own M26 rule, and the check teaching surface — which M29's CI story now depends on — never learned about impl methods.
