# Backend

The C backend — emit/monomorph naming, the parity harness, and the platform support matrix.

This block is the **compiled tier** block: how checked Belay lowers to C and compiles to a native binary that is byte-identical to the interpreter. The code is `backend/` (`emit.go`, `cc.go`, the runtime in `backend/runtime/`, and the `*_test.go` parity/ASan harnesses), driven by `belay build`. The interpreter is the reference; the C tier must match it exactly for the supported fragment.

## Load-bearing facts

- **The lowering (M5b).** `backend/emit.go` translates one parsed file into one C translation unit: one C function per Belay `fn`, capability parameters become runtime handles, every value is a `bel_val` (`runtime/belay_rt.h`). The fragment is `let` bindings, discarded call/`if` statements, an implicit return, and expressions built from symbols/literals/atoms/field-selections/calls/`+ - *`/`++`/comparisons/`and or implies`/unary `-`/`if`-`else`. Operators lower to runtime helpers matching `interp.evalBin` exactly (strict, left-to-right, 64-bit wrapping).
- **Emit/monomorph naming.** Parametric fns and verbs monomorphize to one C function per instantiation; the naming is deterministic so the same source always produces the same symbol. `monoTypeIdent` collisions are a known open item (the pass-13 C-backend triad, alongside net-outside-confinement and the coarse `"."` scratch grant).
- **The parity harness.** `backend/differential_test.go` and the `*_parity_test.go` files compare the compiled binary's output to `belay run --seed N` for the same seed — the supported fragment must be byte-identical. The verifier itself never invokes the C compiler for snippets; the C-arc parity net proves the compiled tier separately. `backend/parity_test.go` (C-parity increment 1) is the standing harness: the same capability world driven through both doors — the real `belay serve` and the emitted serve binary — diffing the canonical wire, the confinement outcome (both doors' own confinement entry points, probed in sacrificial children), and the serve announcements, over the six-world matrix (`fs-sandbox`, `fs-real`, `scratch`, `secrets`, `network`, `response`; `.redteam/design-c-parity-arc.md` §1). Red cells skip with honest names; each skip names the increment that closes it, and a skip that outlives its increment is a finding.
- **Foreigns and identity lower now.** An entry `Principal` is minted by the runtime binder (`bel_rt_principal_bind`); a called foreign lowers to the sandboxed harness (`bel_rt_foreign_call`) when a `ForeignConfig` is present, else keeps the honest `bel_rt_foreign_pending` boundary. The C backend does not emit routes as entry points — the interpreter runs them (RUN-1 `--route`, RUN-2 `serve`, RUN-4 real data).
- **The platform matrix.** Linux is full (Landlock, the fs-real gate). The runtime ships as C in `backend/runtime/` (`runtime.c`, `foreign.c`, `scheduler.c`, `session.c`, `serve.c`, and the vendored trusted base in `runtime/vendor/`). See the gates block for the GOOS matrix — the C tier's own platform story is the same honest matrix.

## House patterns

- **ASan in the same increment.** Every new C surface lands with its ASan harness in the same commit — there is no deferral (banked rule). The `backend/asan_*_test.go` files are the harnesses.
- **The compiled tier serves no routes/net in v1.** The C tier compiles fns; routes/net are interpreter-only surfaces. A build of a program that needs them refuses honestly.
- **The build door is the fourth door of the one gate (M30/F4).** `belay build` consumes `gateProject` — the same obligation surface as check/run/test — so a program that fails check fails build identically.
- **Timeout.** The backend tests are the reason `go test ./...` needs `-timeout 30m`: real cc/gcc/clang compilation plus ASan runs.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
