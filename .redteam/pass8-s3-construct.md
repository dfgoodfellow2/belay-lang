# Pass 8 — Slot S3: construct / multi-file core

Repo `Personal/belay` @ `612e662`; experiments under `/tmp/opencode/pass8-s3/`. Read `.redteam/mf-arc-design.md` §3.2, §3.9, §3.10, §3.11, §4 (D-MF-3/7/9).

| ID | severity | status | impact | recommendation |
|---|---|---|---|---|
| **P8-S3-1** | **Medium** | **CONFIRMED** | The construct does not sort its source set. Different argument orders over one file set yield the **same `Digest()` but different diagnostics and different emitted C**. This directly falsifies the ratified determinism pin and the design's "sort by canonical name before any pass" rule. | Sort the final source set by canonical display name inside `construct.Construct` (or in `readSources`) before parsing/registration; make `construct_test.go`'s determinism test compare diagnostics and C for a **shuffled** list, not just two identical ordered loads. |

## P8-S3-1 — CONFIRMED: identical digest, different diagnostics and different C

**Design text contradicted** (`.redteam/mf-arc-design.md`):
- §3.2: "Sources are sorted by canonical display name before any pass…"
- §3.10: "sort the source set by canonical name before any pass"; "A shuffled source list yields identical digest, diagnostics, and emitted C."
- §3.11 pin row *Determinism*: "A shuffled source list yields identical digest, diagnostics, and C."
- D-MF-9 ratified.

**Repro A — diagnostics flip with order.** `/tmp/opencode/pass8-s3/p1/`:

```
a.belay: module a exposing (one); fn helper() -> Int { 1 }; fn one() -> Int { helper() }
b.belay: module b exposing (two); fn helper() -> Int { 2 }; fn two() -> Int { helper() }
```

```
$ belay check a.belay b.belay
  E_PRIVATE "`helper` is declared in module `a`"  (10:3)
  E_COLLISION "first declared as fn `helper` at a.belay:3:1"
$ belay check b.belay a.belay
  E_PRIVATE "`helper` is declared in module `b`"  (10:3)
  E_COLLISION "first declared as fn `helper` at b.belay:3:1"
```

Same set, same exit code 2, **different diagnostic content and different provenance target**. The collision is attributed to whichever file is read second, and the `E_PRIVATE` repair names the other module.

**Repro B — same digest, different C.** `/tmp/opencode/pass8-s3/p2/` (`alpha.belay`, `beta.belay`, `main.belay`, no errors). Harness at `/tmp/opencode/pass8-s3/harness/` calls `construct.Construct` + `backend.EmitProgram`:

```
natural  (alpha beta main): digest f736feb5…71afb  csha 88b94c3c3af6  len 1006
reversed (main beta alpha): digest f736feb5…71afb  csha 506ba28a90f7  len 1006
beta-first(beta alpha main): digest f736feb5…71afb  csha 85f678cdc961  len 1006
```

The **digest is identical in all three orders** (it sorts a private copy, `construct/digest.go`), while the emitted one-TU C differs. The two binaries happened to `cmp` identical because the system C compiler normalises independent function order, but the emitter's contract ("identical emitted C") and any future cache keyed on the digest are violated: one digest maps to three different C artifacts.

**Root cause (verified in source).**
- `construct/load.go Construct`: iterates `sources` in caller order; `p.Files` is load order.
- `construct/program.go registerModules`, `indexDeclarations`; `interp/program.go projectDecls` and `LoadProgram`'s `p.Order`; `backend/emit.go` all follow `cp.Files` / `prog.Order`.
- `cmd/belay/main.go readSources`: appends in argument order; only *within* a directory does `expandSourcePath` sort.
- `construct/digest.go Digest`: sorts a **copy** for hashing, so it hides the divergence.
- `construct/construct_test.go TestConstructDeterministic` explicitly asserts `one.Files[0].Name == "users.belay"` — i.e. **authored load order is load-bearing by test**, contrary to the design. `digest_test.go` only pins the digest, never diagnostics/C under permutation.

**Impact.** Reproducibility of the check stream (CI logs, badge/GitHub annotations, `--diag-log` JSONL) depends on CLI argument order; the one-TU build is not byte-reproducible under permutation; the "cheap stable pin a future build cache would key on" is stable but does **not** determine the artifact. This is not a security hole, hence Medium, but it is a direct failure of a ratified invariant.

**Recommendation.** Sort in `Construct` (canonical display name, tie-break by bytes) before pass 1; propagate the sorted `Files`. Replace the determinism test with a genuine permutation test that asserts identical construct diagnostics, identical emitted C, and identical check-error list for at least three orders of a fixture with a cross-file call, a route, and a deliberate collision. Regenerate `TestConstructDeterministic`'s expectation.

## P8-S3-2 — SUSPECTED: duplicate top-level item is silent first-wins inside the construct

`construct.Program.Funcs`/`DeclModules` record "the first declaration wins" (`indexDeclarations`) with **no** `E_COLLISION`; duplicate top-level names are only refused later by `check/project.go checkNames`. The design's CONSTRUCT layer is described as "collision-refusing" ("a duplicate top-level item across modules … is `E_COLLISION`"). A direct construct consumer that does not run the checker gets a silent one-of program. All shipped doors call `gateProject` first, so I could not turn this into an end-to-end mis-execution; recorded as SUSPECTED and a fidelity gap rather than a live defect. Recommendation: emit the item-collision diagnostic in the construct (the checker can suppress its duplicate), or record explicitly that item collisions are a checker judgment and update §3.2.

## Not completed (remaining attack surface, unverified — NOT findings)

1. Resolution integrity — qualifier matching both a consumer module and a pack alias; self-qualification shadowed by a pack alias; `use pack … as <own module name>`; two same-named modules in different directories through a door.
2. Generic instantiation across files — checker-level `Instantiations` dedupe exactly-once (not only emitter `monoCopy`), call-site rewriting in file B finds its C copy.
3. Cross-file spawn — determinism across seeds, byte-identical repeats, spawn targeting a private fn, spawn under shuffled file order (likely inherits P8-S3-1).
4. Digest — NFC vs NFD filenames, display names containing path separators, world sensitivity beyond the pinned test.
5. Runtime/checker gap — routes in one file with handlers in another; foreign granted in an audit file but used from another (does the runtime consult the grant or only the checker?); channels and arena capability crossing files.
6. Provenance honesty — cross-file `E_TYPE`/`E_PRIVATE` line/col spans; `<pack>/file` display names in consumer-facing errors; `BodyLine`/`BodyCol` preservation for cross-file bodies.

## Slot summary

- **Confirmed:** 1 (P8-S3-1, Medium).
- **Suspected:** 1 (P8-S3-2, Low/Medium fidelity).
- **Repo state:** unmodified; nothing staged. Binary `/tmp/opencode/pass8-s3/belay` built from `612e662`.
- **Coverage:** resolution/determinism core and emitter/diagnostic ordering only; spawn, generics, packs, runtime-gap, and provenance remain.
