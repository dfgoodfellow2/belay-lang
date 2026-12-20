# Checker

The law/proof machinery — the fixpoint, the vacuity rule, guard handling, taint and the sinks, and the refusal shapes that keep the fragment honest.

This block is the **what-the-checker-proves** block. Belay's trust claim is that the checker decides a program's obligations honestly: proven is proven, undecided is reported and never counted, refuted blocks. The machinery lives in `check/` (with the errors it raises in `errors/errors.go`), and the language-level truth is `docs/GRAMMAR.md`; this block is the load-bearing map of the mechanism an agent touches when the checker's behavior is in question.

## Load-bearing facts

- **The fixpoint (L3).** `check/proof.go` proves over a *bounded fixpoint* on the declaration graph (`runProofFixpoint`, `Prove`). Each fn sees the previously-proven `ensures` of its callees; a full round that adds no new PROVEN entry ends the fixpoint. `check/project.go` runs the per-file passes first (name collisions `E_COLLISION`, GET-safety, duplicate impls, world-collision, `resolveCalls` → `E_NO_CAP`), then folds call obligations into per-file diagnostics.
- **The vacuity rule.** `check/proof.go` (`assumptionsSatisfiable`, `vacuityNote`) honest-downgrades: a PROVEN verdict whose assumption set is contradictory is downgraded to UNKNOWN ("the assumption set is contradictory; the obligation is not vacuously proven"). A VIOLATED verdict is never vacuous — its model satisfies the guards. This closes the M26 laundering class at the law VC, the conformance VC, and the fn-ensures pass.
- **Guard handling.** `guardsEntailed` (in `check/proof.go`) checks that every guard of a VC is implied by the VC's own assumption set; a guard that is *not* entailed is the guard-asymmetry seam (a field-claim runtime guard dropped by assuming the `requires` is refused at the call site — M34, `gateProject`).
- **Taint + the sinks.** Taint is static and costs nothing at runtime. A `Tainted<T>` may not flow into a position that does not accept taint: a `Validated` position, a plain type, a capability-method argument with no taint-accepting signature — each is `E_TAINT` (`errors/errors.go` `TaintedFlow`). **Sinks** are the interpolation sites and return positions that would splice untrusted data (string interpolation is a sink; `check/check.go` flags it). The repair is always a *declared* conversion — a `trusted` foreign whose return type is the validated shape — never an implicit one: "no in-language sanitize verb exists."
- **Secrets are a second taint lane.** `Secret<T>` flows only into *declared sinks* (the credential parameters of `Identity.verify`/`Identity.bind`, and trusted-foreign `Secret<String>` parameters) — anything else is `E_SECRET_LEAK` (`errors/errors.go` `SecretLeak`). The anti-oracle refuses leaks at the checker, not at runtime.

## Refusal shapes

- **Wrapper-head / method-form refusals.** A capability method written in the *wrapper head* form (a receiver-less `fn` in the wrapper position) is refused; the method form must be written on the capability's own interface, not smuggled in as a free-standing wrapper. Pinned by `check/wrapper_head_ctor_test.go`.
- **Bare-callee refusals.** A `len`/size builtin called on a bare symbol rather than a collection is refused (the `E_TYPE`/`bare_callee` checks in `check/bare_callee_len_test.go`).
- **The one-gate doctrine (M30).** `gateProject` is the single obligation surface consumed by `belay check`, `belay run`, and `belay test`; a program any door rejects is rejected identically at every door.

## House patterns

- **Pattern files + test helpers.** Every refusal is pinned twice: a `check/*_test.go` unit and (where it is a security surface) a `testdata/redteam/*.belay` corpus fixture with a `.belay.expect` sidecar. The fixtures under `testdata/redteam/g01_*`, `g03_*`, `g05_*`, `kimi_*`, `w2_*`, `w3_*`, `w40_*`, and `secret_*` are the worked examples of the refusal surface.
- **Every new refusal graduates through the corpus.** A new check surfaces as demand through a pack, then enters the kernel dictionary through the gated monotonicity process — never as a one-off in the checker.
- **Read the reference before editing.** `docs/GRAMMAR.md` is the normative truth for the matrix and the arcs; `docs/REFERENCES.md` (`go run ./cmd/belay refs`) tells you where a rule is enforced in code.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
