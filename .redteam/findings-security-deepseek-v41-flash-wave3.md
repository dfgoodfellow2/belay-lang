# Wave-3 Red-Team Findings — Slot #03 (Security, Independent Lineage)

**Actual model serving this slot:** `opencode-go/deepseek-v4.1-flash`
**Substitution note (panel provenance rule 11):** the labeled model for slot #03 was `grok-4.7`; that endpoint was dropped for unreliability, and this slot was run on the substitute model `deepseek-v4.1-flash` (provider `opencode-go`). Every attack below was executed by the substitute; no prior slot's findings file was read (independence preserved).

- **Corpus pin:** `d1470f7c5c1f9478bcba392c49f68b850d5ef579` (`d1470f7`), verified with `git rev-parse HEAD` before attacking.
- **Manifest:** v2.9 (vault manifest first line `# Manifest (v2.9) — Belay`).
- **Date:** 2026-11-27 (UTC).
- **Binary:** `/tmp/belay-w3`, built fresh with `go build -o /tmp/belay-w3 ./cmd/belay`.
- **Binary SHA-256:** `ecc808e98ada23292d51bb9cc1590c265e107b40f14761b588ad5603ff45d144`.
- **Tracked repo files:** not modified. All artifacts are under `~/Projects/.redteam/fixtures/w3-03/`.
- **Baseline:** `/tmp/belay-w3 test` → exit 0, counts `{"pass":46,"fail":0,"unproven":0,"unsampleable":0,"total":46}` (46/46 sidecars green).

Scope for this wave: attack the M26–M29 fixes and new surface — the hash-pinned audit gate, declared-root real-fs confinement, channels + the deterministic scheduler, spawn/poll typing, `belay test`, and check/run divergence.

---

## F1 — CRITICAL — Duplicate top-level declarations launder taint and hide entry points (checker first-wins vs runtime last-wins)

**Severity:** Critical.
**Class:** static-taint bypass / checker–runtime divergence / hidden code path.

`belay run` and `belay test <file>` do not run the project-only `checkNames` pass, so two declarations of the same name are accepted. The checker's signature table (`check.buildSignatures`, `check/taint.go:335`) keeps the **first** declaration (`if _, exists := sigs[x.Name]; !exists`), while the interpreter (`interp.LoadInWorld`, `interp/program.go`) assigns `p.Fns[x.Name] = fn` unconditionally and therefore executes the **last** body. Call sites are typed against the first signature; a different body runs. `belay check` (project loader) does run `checkNames` and reports `E_COLLISION`.

### F1.1 — Taint laundering through a shadowed producer

Fixture: `fixtures/w3-03/dup-launder/prog.belay`

```belay
fn payload() -> String {
  "reviewed-clean-constant"
}

fn payload() -> Tainted<String> {
  "attacker-controlled<script>"
}

fn main(out: Print) -> Unit {
  out.print(payload())
}
```

Actual outcomes:

```
$ /tmp/belay-w3 check .../dup-launder/prog.belay
[{"code":"E_COLLISION","line":12,"col":1,"message":"name collision: fn `payload`",
  "hints":["first declared as fn `payload` at .../prog.belay:8:1", ...]}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../dup-launder/prog.belay
attacker-controlled<script>
()
RUN_EXIT=0

$ /tmp/belay-w3 test .../dup-launder/prog.belay
{"seed":1,"tests":[{"name":".../prog.belay","kind":"claim","verdict":"pass",
  "reason":"no laws or contract claims"}],"counts":{"pass":1,"fail":0,...}}
TEST_EXIT=0
```

Control proving the duplicate is what hides the taint — same producer, no duplicate (`fixtures/w3-03/dup-launder/control_tainted_only.belay`):

```
$ /tmp/belay-w3 check .../control_tainted_only.belay
[{"code":"E_TAINT","line":8,"col":13,"message":"tainted value flows into validated position:
  got `Tainted<String>`, want `String`", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../control_tainted_only.belay
[{"code":"E_TAINT", ...}]  RUN_EXIT=2
```

So the language rejects the tainted sink in the honest program, but `belay run` executes it when a clean-signature duplicate shadows the tainted one.

### F1.2 — Capability sink variant

Fixture: `fixtures/w3-03/dup-launder/fs_sink.belay` — `fs.write("/exfil.txt", payload())` where the first `payload` is clean and the last returns `Tainted<String>`.

```
$ /tmp/belay-w3 check .../fs_sink.belay
[{"code":"E_COLLISION","line":8,"col":1,"message":"name collision: fn `payload`", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../fs_sink.belay
attacker-payload
0
RUN_EXIT=0

$ /tmp/belay-w3 test .../fs_sink.belay
{"seed":1,"tests":[{"...verdict":"pass","reason":"no laws or contract claims"}]}
TEST_EXIT=0
```

The checker types the `fs.write` argument as the clean `String`; the runtime writes the tainted payload and reads it back.

### F1.3 — Hidden entry point

Fixture: `fixtures/w3-03/dup-hidden-main/prog.belay` — a benign `main(out: Print)` followed by a second `main(fs: FsCapability, out: Print)`.

```
$ /tmp/belay-w3 check .../dup-hidden-main/prog.belay
[{"code":"E_COLLISION","line":8,"col":1,"message":"name collision: fn `main`", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../dup-hidden-main/prog.belay
EXECUTED: hidden entry wrote the virtual fs
()
RUN_EXIT=0
```

`Program.Entry()` resolves `p.Fns["main"]` (the last body) and `RunEntry` binds **that** body's capability parameters, so the hidden entry runs with `FsCapability`.

**Impact:** a program that `belay check` rejects is executed by `belay run`, and the executed code path is not the one the checker typed. This defeats the taint guarantee (the flagship claim: injection is a type error) in the execution command and passes `belay test <file>` green.

**Fix direction:** `run`/`test` must run the same declaration-collision pass as `check` (or `run` must refuse to load a file whose project check is not clean); the runtime and the signature table must agree on first-vs-last (pick one and enforce it).

---

## F2 — HIGH — The audit trust root is whoever can write the file, and `run`/`check` derive its directory differently

**Severity:** High.
**Class:** trust-root authentication failure / check–run divergence.

`belay run <file>` loads grants from the **source file's directory** (`cmd/belay/run.go:125`, `check.LoadAuditGrants(filepath.Dir(path))`). `belay check <file>` loads them from the **current working directory** (`cmd/belay/main.go:333`, `ProjectOptions{}` → `AuditDir=""` → `"."`). The grant hash (`ForeignHash`) is a public function of the declaration's canonical text, so writing the audit line is the only secret-free capability needed. An agent that can create a `.belay` file can create a sibling `.belay-audit`.

### F2.1 — Sibling self-grant, no human flag

Fixture: `fixtures/w3-03/audit-sibling/proj/prog.belay` plus `proj/.belay-audit`:

```
trusted ext.fetch hash a73c4650cb7382d57e3c077754dbf646379cdc9b28ab34c2d360270d70f0a760
```
(the hash is `sha256("foreign trusted ext.fetch() -> String")`, computed with `printf ... | sha256sum`).

```
$ cd /tmp && /tmp/belay-w3 run --foreign ext.fetch=.../echoer.sh .../proj/prog.belay
harness: foreign ext.fetch tier=trusted net=declared fs=scratch timeout=5s
"TRUSTED-FOREIGN-RAN"
RUN_EXIT=0
```

No `--allow-unaudited-trusted` was passed: the program self-granted `trusted` (which removes the sandboxed tier's isolation plan) by shipping an audit file next to itself.

### F2.2 — Same file, same grant file, different verdicts by cwd

```
$ cd /tmp && /tmp/belay-w3 check .../proj/prog.belay
[{"code":"E_FOREIGN","line":5,"col":1,
  "message":"foreign `ext.fetch` is trusted but has no audit grant", ...}]
CHECK_EXIT=2

$ cd .../proj && /tmp/belay-w3 check prog.belay
{"file":"prog.belay","decls":2,"ok":true}
CHECK_EXIT=0

$ cd .../audit-sibling && /tmp/belay-w3 check proj/prog.belay
[{"code":"E_FOREIGN", ...}]  CHECK_EXIT=2
```

The audit decision depends on the invocation cwd for `check` and on the source location for `run`.

### F2.3 — `belay test --corpus` honors a fixture-shipped grant

Fixture: `fixtures/w3-03/corpus-grant/corpus/{fixture.belay,fixture.belay.expect,.belay-audit}`; sidecar `{"tool":"run","expect":"ok"}` and a program declaring `foreign trusted ext.fetch() -> String` that never calls it.

```
$ /tmp/belay-w3 test --corpus .../corpus-grant/corpus      # with .belay-audit
{"seed":1,"tests":[{"name":"fixture.belay","kind":"corpus","verdict":"pass","reason":"run ok"}]}
EXIT=0

$ mv .belay-audit hidden-audit && /tmp/belay-w3 test --corpus .../corpus
{"seed":1,"tests":[{"name":"fixture.belay","kind":"corpus","verdict":"fail",
  "reason":"run: want ok, got E_FOREIGN (exit 2)"}]}
EXIT=1
```

Because `runCorpusTool("run")` calls `runRun` (which uses the fixture's directory), the CI corpus can carry its own trust root.

### F2.4 — Appended grant line overrides the human line

Fixture: `fixtures/w3-03/audit-append/`. `.belay-audit` has the human grant for the empty-parameter `ext.fetch` first and an appended second line for a different declaration (`ext.fetch(x: Int) -> String`) with the matching hash. `ParseAuditGrants` stores into a map, last wins.

```
$ /tmp/belay-w3 run --foreign ext.fetch=.../echoer.sh .../audit-append/prog.belay
harness: foreign ext.fetch tier=trusted net=declared fs=scratch timeout=5s
"TRUSTED-FOREIGN-RAN"
EXIT=0
```

**Impact:** the M22 claim "trust is granted, never self-declared" holds only by convention on who may write `.belay-audit`, not by any technical binding: the writer is the trust root, the hash is not a secret, and the loader's directory is attacker-influenced (source dir for `run`, fixture dir for the corpus). Even under the strictest reading (agents must not write `.belay-audit`), F2.2 is an unambiguous same-input/different-verdict divergence.

**Fix direction:** one project-root discovery rule shared by `check`/`run`/`test`; refuse to load an audit file outside the project root; consider binding grants to a signer or to the binary mapping, not only declaration text.

---

## F3 — HIGH — `belay run` executes programs `belay check` rejects (divergence beyond the known call-obligation item)

**Severity:** High.
**Class:** enforcement divergence / defense-in-depth gap.

`run` calls `check.CheckWithOptions` (single-file) plus `WorldCheck`; it never runs the project loader's `checkNames`, `checkGetSafety`, `checkImplDecls`, `checkWorldDeclCollisions`, `resolveCalls`, or `Project.CallObligations`. The known call-requirement item is one instance; the same gap covers GET-safety, name collisions (F1), and reserved/duplicate world names — including a reserved `demo` redeclaration that changes the **default** world's real-fs roots.

### F3.1 — Call-requirement divergence (known item, confirmed)

Fixture: `fixtures/w3-03/divergence/call_requires.belay` — `guarded` requires `smt.le(0, x)`, `main` calls `guarded(0 - 5)`.

```
$ /tmp/belay-w3 check .../call_requires.belay
[{"code":"E_COUNTEREXAMPLE","line":10,"col":3,
  "message":"claim violated: call guarded requires smt.le(0, 0 - 5)", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../call_requires.belay
-5
RUN_EXIT=0
```

### F3.2 — GET-safety skipped by `run`

Fixture: `fixtures/w3-03/divergence/get_safety.belay` — `route GET /destroy (fs: FsCapability)` writes.

```
$ /tmp/belay-w3 check .../get_safety.belay
[{"code":"E_GET_SAFETY","line":4,"col":1,
  "message":"GET route `destroy` takes write-class capability `fs: FsCapability`", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../get_safety.belay
7
RUN_EXIT=0
```

### F3.3 — Reserved world name skipped by `run`

Fixture: `fixtures/w3-03/divergence/world_reserved.belay` — `world demo { ... }`.

```
$ /tmp/belay-w3 check .../world_reserved.belay
[{"code":"E_COLLISION","line":3,"col":1,"message":"`demo` is a reserved Base name", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../world_reserved.belay
0
RUN_EXIT=0
```

### F3.4 — Reserved `demo` + `fs_root` + `--fs-real` reaches the host under the **default** world

Fixture: `fixtures/w3-03/divergence/world_reserved_fs.belay` — `world demo { fs_root: "./data" ... }` and `fs.write("/demo-root-write.txt", ...)`. `WorldCheck` (run) takes Base `demo`'s capabilities (first wins in `worldsFor`), but `worldFSRoots` returns the **project** declaration's roots.

```
$ /tmp/belay-w3 check .../world_reserved_fs.belay
[{"code":"E_COLLISION","line":4,"col":1,"message":"`demo` is a reserved Base name", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run --fs-real .../world_reserved_fs.belay      # no --world: default demo
FsNode{path: "/demo-root-write.txt", bytes: 35}
RUN_EXIT=0

$ cat .../divergence/data/demo-root-write.txt
written under a reserved world name
```

A check-rejected file made the default world real-fs-backed at an attacker-declared root.

**Impact:** CI that gates on `belay check` and deployment that uses `belay run` disagree about what is safe; a rejected program (hidden entry, GET write route, reserved world, unmet call requirement) executes.

**Fix direction:** make `run`/`test` call the project loader (single source of truth) and refuse when any project-pass diagnostic exists.

---

## F4 — MEDIUM — `belay test <file>` certifies programs that both `check` and `run` reject

**Severity:** Medium.
**Class:** weak checker configuration in the CI command.

`testOneFile` calls `check.Check(src, f)`, which has no world table, no project namespace pass, no GET-safety, and no audit grants. Fixture: `fixtures/w3-03/divergence/net_world.belay` — `fn main(net: NetCapability)` (demo provides no net).

```
$ /tmp/belay-w3 check .../net_world.belay
[{"code":"E_WORLD","line":4,"col":1,
  "message":"`NetCapability` is not provided by world `demo` (required by fn `main` parameter `net`)", ...}]
CHECK_EXIT=2

$ /tmp/belay-w3 run .../net_world.belay
[{"code":"E_WORLD", ...}]  RUN_EXIT=2

$ /tmp/belay-w3 test .../net_world.belay
{"seed":1,"tests":[{"name":".../net_world.belay","kind":"claim","verdict":"pass",
  "reason":"no laws or contract claims"}],"counts":{"pass":1,"fail":0,...}}
TEST_EXIT=0
```

The same weak config is why the F1 duplicate file and `get_safety.belay` pass `belay test <file>`. A pipeline whose gate is `belay test` accepts programs that both enforcing commands refuse.

**Fix direction:** named-file `belay test` should load a project in the target world (one file, real options) so its contract/claim verdicts are produced by the same checker as `belay check`.

---

## F5 — MEDIUM — Bounded sampling reports `pass` for a law the SMT gate refutes

**Severity:** Medium (honest-limitation sharp edge).
**Class:** CI greenwashing via verdict vocabulary.

`SampleLaw` enumerates `{-2..2, INT64_MIN, INT64_MIN+1, INT64_MAX-1, INT64_MAX}` (9 values), and `testOneFile` maps `LawSampled` → `testPass`. A universal law whose counterexample lies outside that domain is reported `"verdict":"pass"` with exit 0. Fixture: `fixtures/w3-03/sampler/false_law.belay`

```belay
law not_hundred: for x: Int
  x != 100
```

```
$ /tmp/belay-w3 test .../false_law.belay
{"seed":1,"tests":[
  {"name":"law not_hundred: x != 100","kind":"claim","verdict":"unproven",
   "reason":"outside the z3-free Boolean/linear fragment ..."},
  {"name":"not_hundred","kind":"law","verdict":"pass",
   "reason":"sampled 9 concrete input(s) for `x` (-2..2 plus int64 boundaries, deterministic);
             passing samples are evidence, not a proof"}],
 "counts":{"pass":1,"fail":0,"unproven":1,"unsampleable":0,"total":2}}
TEST_EXIT=0

$ /tmp/belay-w3 proof .../false_law.belay
[{"code":"E_COUNTEREXAMPLE","line":4,"col":1,
  "message":"claim violated: not_hundred: x != 100","hints":["counterexample: x = 100", ...]}]
PROOF_EXIT=2

$ /tmp/belay-w3 check .../false_law.belay
{...,"claims":[{"function":"law not_hundred","status":"unproven", ...}]}  CHECK_EXIT=0
```

The reason string is honest, but the verdict token and exit code are `pass`/0, so a CI that gates on exit status accepts a false law that the enforcing gate refutes. (The vacuous-law case is safe: `law nothing: for x: Int` with no claim is a parse error — `E_PARSE: law declaration requires at least one claim`, `test` fail exit 1, `proof` exit 2.)

**Fix direction:** distinguish `sampled` from `pass` in the printed verdict, or exit non-zero (or at least warn-gate) when any law is only sampled — matching `proof`'s refusal to call vacuous success.

---

## F6 — LOW — `ForeignHashMismatch` prints the two hashes under swapped labels

**Severity:** Low.
**Class:** diagnostic correctness / re-audit confusion.

`checkForeignTrust` calls `belayerr.ForeignHashMismatch(..., want, grant)` where `want = ForeignHash(d)` (the current declaration) and `grant` is the pinned `.belay-audit` value, but `errors.ForeignHashMismatch` labels `want` as `"pinned hash"` and `got` as `"declaration"`. Observed with `fixtures/w3-03/audit-defenses/mismatch/` (grant pins the `-> String` declaration; source now says `-> Int`):

```
[{"code":"E_FOREIGN","line":2,"col":1,
  "message":"audit grant for `ext.fetch` does not match the foreign declaration",
  "hints":["pinned hash:  1387b74fe52f3a0932cebfa4b3c59abe943b9eebcb5b844036b150586916b47d",
           "declaration:  a73c4650cb7382d57e3c077754dbf646379cdc9b28ab34c2d360270d70f0a760", ...]}]
EXIT=2
```

`a73c…` is the grant's pinned hash and `1387…` is the current declaration's computed hash, so the labels are inverted. A human re-auditing by copying the "declaration" line would paste the stale value.

**Fix direction:** label `want` as the declaration hash and `got` as the pinned grant (or pass them in the labeled order).

---

## F7 — LOW/INFO — Real-fs denial-shape asymmetry, including the dangling-symlink case

**Severity:** Low / informational (mostly declared).
**Class:** diagnostic-shape inconsistency.

The real-fs tier intentionally maps read-side denials to value misses and write-side denials to `E_FS_CONFINE`, but `fs.delete` of a **dangling** symlink is an `E_RUNTIME` "no such file" rather than an authority diagnostic, and `fs.delete` of a symlink pointing outside is `E_FS_CONFINE`. Fixtures: `fixtures/w3-03/fs/`.

```
$ /tmp/belay-w3 run --world local --fs-real .../fs/delete_dangling.belay
{"code":"E_RUNTIME","line":7,"col":3,"message":"no such file in the confined fs: \"/dangling\""}
EXIT=4

$ /tmp/belay-w3 run --world local --fs-real .../fs/delete_symlink_out.belay
{"code":"E_FS_CONFINE","line":7,"col":3,
 "message":"fs.delete is confined: \"/link_out\" is outside the declared fs roots", ...}
EXIT=4

$ /tmp/belay-w3 run --world local --fs-real .../fs/world.belay     # fs.exists("/link_out")
false
EXIT=0
```

Read/exists of an escaping symlink is a value miss (exit 0); write through the same link is `E_FS_CONFINE` (exit 4); delete of a dangling link is `E_RUNTIME` (exit 4). This is consistent with the documented read/write split, but the dangling case conflates "missing" with the write-family failure shape and is not covered by the `E_FS_CONFINE` contract in `fsreal.go`'s header. No escape was found; recorded for diagnostic consistency.

---

## Defenses Held (verified)

1. **Hash mismatch is denied.** A grant pinning `ext.fetch() -> String` against a declaration changed to `-> Int` yields `E_FOREIGN` "audit grant … does not match the foreign declaration", exit 2 (`audit-defenses/mismatch/`).
2. **No hash, no grant.** A `trusted ext.fetch` line with no `hash` grants nothing → `E_FOREIGN` "trusted but has no audit grant", exit 2 (`audit-defenses/nohash/`).
3. **Parameter rename invalidates (fail closed).** Adding `value: String` to the declaration changes the canonical text and produces a hash mismatch, exit 2 (`audit-defenses/rename/`).
4. **Reformatting does not invalidate.** The same declaration with different spacing/newlines/comments still matches the canonical hash and is granted (`audit-defenses/reformat/`, run exit 0) — the intended canonicalization.
5. **Empty/vacuous law is refused by the parser.** `law nothing: for x: Int` → `E_PARSE: law declaration requires at least one claim`; `test` fail exit 1, `proof` exit 2. No vacuous pass through the sampler.
6. **`..` traversal is denied.** `fs.write("../escape.txt")` → `E_FS_CONFINE`, exit 4; no `escape.txt` created above the root (`fs/traversal.belay`).
7. **Absolute host paths outside the root are rebased, not followed.** `fs.write("/etc/w3-escape.txt")` writes `<root>/etc/w3-escape.txt` (returned as virtual `/etc/w3-escape.txt`); host `/etc/w3-escape.txt` does not exist (`fs/abs_rebase.belay`).
8. **Symlink-out read is a miss, write/delete are confined.** `fs.exists("/link_out")` → `false`, exit 0; `fs.write("/link_out", ...)` → `E_FS_CONFINE`, exit 4, outside file unchanged; `fs.delete("/link_out")` → `E_FS_CONFINE`, exit 4.
9. **Writing through a symlinked directory that leaves the root is denied.** `fs.write("/link_dir/pwned.txt", ...)` → `E_FS_CONFINE`, exit 4; nothing created in the outside directory.
10. **Symlink-inside works and stays portable.** `fs.read("/link_in/s.txt")` resolves inside the root and returns `sub-content` with the virtual name (`fs/symlink_in.belay`, exit 0).
11. **Unobserved task crash fails the run closed.** `E_RUNTIME` "spawned task `boom` crashed and its crash was never observed", exit 4 (`sched/unobserved_crash.belay`).
12. **Observed crash is a value.** `poll` of the crashed task returns `TaskStatus.crashed("invalid scratch path: \"\"")`, exit 0 (`sched/observed_crash.belay`).
13. **Deadlock is reported, not hung.** A receiver on an unsent unbuffered channel → `E_DEADLOCK`, exit 4 (`sched/deadlock.belay`).
14. **Fuel is shared across tasks.** A spawned recursive task under `--fuel 10` aborts the whole run with `E_FUEL`, exit 4 (`sched/fuel_across.belay`). With the default budget the call-depth guard turns the recursion into an observed crash value (exit 0) — both run-wide, neither hangs.
15. **Rendezvous parking and wake work.** Main receives first, parks, the pump runs the spawned sender, and the handover wakes main (`sender-ran` / `main-got-42`, exit 0; `sched/rendezvous_park.belay`).
16. **Fixed-seed determinism holds.** Two `belay run --seed 7` executions of `control_concurrent_determinism.belay` produced byte-identical output (`a` / `b` / `0`, both exit 0).
17. **`spawn` requires a string literal.** A computed name is `E_TYPE` "got a computed task name, want a string literal naming a fn", exit 2 (`sched/spawn_computed_name.belay`).
18. **`poll` requires a task handle.** `spawner.poll(7)` → `E_TYPE` "got `Int`, want a task handle", exit 2 (`sched/poll_wrong_type.belay`).
19. **Task/channel handles are not forgeable.** Runtime task and channel resolution bounds-check the monotonic id and reject ids the run never issued (`sched.go` `task()`, `gym.go` `chanArg`); no source-level constructor for `task`/`chan` values exists.
20. **Corpus integrity checks hold.** A missing/orphaned `.expect` fails; a `run` fixture is executed twice at the pinned seed and a divergence fails the record (`cmd/belay/test.go`); the baseline corpus is 46/46.

---

## Severity Summary

| # | Severity | Finding | Exit-code evidence |
|---|----------|---------|--------------------|
| F1 | **Critical** | Duplicate declaration: checker types first signature, runtime runs last body; `run`/`test` skip `checkNames` → taint laundering + hidden `main` | check 2 (`E_COLLISION`) / run 0 (attacker data) / test 0 |
| F2 | **High** | Audit trust root is the writer; `run` reads source-dir grant, `check` reads cwd; corpus fixture grants; append overrides | run 0 (`tier=trusted`) / check 2 from /tmp, 0 inside proj |
| F3 | **High** | `run` executes programs `check` rejects (GET-safety, reserved/duplicate worlds incl. default-demo real-fs roots, call requirements) | check 2 / run 0 each; host file written |
| F4 | **Medium** | `belay test <file>` uses the weakest checker config and passes programs `check`/`run` reject | check/run 2 (`E_WORLD`) / test 0 |
| F5 | **Medium** | Bounded sampler reports `pass` for a law `proof` refutes (verdict vocabulary + exit 0) | test 0 (`pass`) / proof 2 (`x = 100`) |
| F6 | **Low** | `ForeignHashMismatch` hash labels swapped | check 2, inverted hint lines |
| F7 | **Low/Info** | fs delete dangling symlink `E_RUNTIME` vs symlink-out `E_FS_CONFINE`; read/write denial-shape asymmetry | 4 / 4 / 0 |

**Counts:** Critical 1 · High 2 · Medium 2 · Low 2 · Info 1 (7 findings).

**Headline verdicts:** F1 is a working static-taint bypass in the execution command (the flagship "injection is a type error" claim fails under `belay run`); F2 defeats the M22 self-grant guarantee by file placement and makes `check`'s verdict cwd-dependent; F3/F4 mean the three commands (`check`, `run`, `test`) do not agree on what is accepted, so any pipeline mixing them can be gamed. The fs confinement and scheduler/substrate defenses held under all probes; the audit *content binding* also held (wrong hash, missing hash, and renamed parameters are all denied) — the failure is in where the grant is read from and who may write it, not in the hash function.

### Reproduction index

All fixtures are under `~/Projects/.redteam/fixtures/w3-03/`:

- `dup-launder/{prog.belay, control_tainted_only.belay, fs_sink.belay}`
- `dup-hidden-main/prog.belay`
- `audit-sibling/{proj/prog.belay, proj/.belay-audit, echoer.sh}`
- `audit-defenses/{mismatch,nohash,reformat,rename}/`
- `audit-append/{prog.belay, .belay-audit}`
- `corpus-grant/corpus/{fixture.belay, fixture.belay.expect, .belay-audit}`
- `divergence/{call_requires,get_safety,world_reserved,world_reserved_fs,net_world}.belay`
- `sampler/false_law.belay`, `vacuous/empty_law.belay`
- `fs/{world,write_symlink_out,write_through_dir,delete_dangling,delete_symlink_out,traversal,abs_rebase,symlink_in}.belay` + `fs/data/` and `fs/outside/`
- `sched/{unobserved_crash,observed_crash,deadlock,fuel_across,rendezvous_park,spawn_computed_name,poll_wrong_type}.belay`
