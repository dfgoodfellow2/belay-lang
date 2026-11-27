# Wave-3 security findings — actual model: `opencode-go/kimi-k3.1-pro`

- **Attacker:** wave-3 red-team, slot #02 (security/adversarial)
- **Date:** 2026-11-26
- **Corpus:** `~/Projects/Personal/belay`, M22–M29 landed; README identifies M29; manifest heading is `# Manifest (v2.9) — Belay`
- **Pin:** `d1470f7c5c1f9478bcba392c49f68b850d5ef579` (`d1470f7`), verified before testing
- **Binary:** `/tmp/belay-w3`, freshly built with `go build -o /tmp/belay-w3 ./cmd/belay`
- **Binary SHA-256:** `ecc808e98ada23292d51bb9cc1590c265e107b40f14761b588ad5603ff45d144`
- **Repository state:** no tracked file was modified. `git status --short` showed the already-present untracked `.redteam/fixtures/` entry inside the repository; this attack's new fixtures and logs are outside it under `~/Projects/.redteam/fixtures/w3-02/`.
- **Baseline:** `go test ./...` passed for every package. Thus the findings below are not caught by the repository's current test suite.
- **Method:** enforcement was reconstructed from the Go source, then each attack was run against the pinned CLI. Exit codes below are actual observed outcomes: 0 success, 2 program/proof error, 4 runtime failure. `belay test` uses exit 1 for a failing test record. The FIFO case produced no Belay exit and required an external timeout, reported explicitly as wrapper status 124.

## Findings

### F1 — HIGH: `spawn` omits the spawned function's `requires` obligations

**Surface:** `check/check.go`, `checkSpawnCall` / `checkSpawnMethod`; `check/project.go`, `Project.CallObligations`; `interp/sched.go`, `spawnTask`.

**Fixture:** `fixtures/w3-02/spawn_requires_bypass.belay`

```belay
fn guarded(n: Int) -> Int
  requires is_positive(n)
{
  n
}

fn main(spawner: SpawnCapability) -> TaskStatus
{
  let t: task = spawner.spawn("guarded", 0)
  spawner.poll(t)
}
```

`guarded(0)` is invalid, but spawning the same call is accepted by every gate:

```console
$ /tmp/belay-w3 check spawn_requires_bypass.belay
{"file":"spawn_requires_bypass.belay","decls":2,"ok":true}
# exit 0

$ /tmp/belay-w3 proof spawn_requires_bypass.belay
proof: 0 proven, 0 unknown, 0 violated, 0 vacuous
# exit 0

$ /tmp/belay-w3 run spawn_requires_bypass.belay
TaskStatus.ok
# exit 0
```

The direct-call control, `spawn_requires_direct_control.belay`, differs only by calling `guarded(0)` directly. Both enforcing gates correctly reject it:

```console
$ /tmp/belay-w3 check spawn_requires_direct_control.belay
[{"code":"E_COUNTEREXAMPLE","line":10,"col":3,"message":"claim violated: call guarded requires is_positive(0)", ...}]
# exit 2

$ /tmp/belay-w3 proof spawn_requires_direct_control.belay
proof: 0 proven, 0 unknown, 1 violated, 0 vacuous
[{"code":"E_COUNTEREXAMPLE","line":10,"col":3,"message":"claim violated: call guarded requires is_positive(0)", ...}]
# exit 2
```

**Cause:** the structural spawn checker resolves the literal function name and checks genericity, arity, and argument flow, but never records a call to the spawned function in the form consumed by `callVCs` / `CallObligations`. It records only the capability invocation (`spawner.spawn`). The interpreter later invokes the function without checking contracts. A precondition can therefore be false at a spawn site while `check`, `proof`, and `run` all report success.

**Impact:** spawning is an alternate call mechanism that bypasses the central contract boundary. Any safety or authorization invariant expressed as a task's `requires` claim can be violated without a proof obligation.

**Recommendation:** represent spawn as a resolved call edge to the named task, carrying the argument expressions and source position, and feed its `requires` claims through the same VC generation used for direct calls. Add check/proof regressions for concrete violations and symbolic obligations; runtime-only checking would not repair the proof hole.

---

### F2 — MEDIUM: real-fs hard links expose and mutate an inode outside the declared-root boundary

**Surface:** `interp/fsreal.go`, `realExisting`, `realWriteTarget`, and `callFSReal`.

**Fixtures:** `fixtures/w3-02/realfs/hardlink_read.belay` and `hardlink_write.belay`.

Each program declares only `./root` as its `fs_root`. Before execution, `root/alias.txt` and `outside/secret.txt` are two hard links to the same inode. The setup and all test artifacts stayed under `fixtures/w3-02/realfs/`.

```console
$ printf 'TOP_SECRET_OUTSIDE_ROOT\n' > outside/secret.txt
$ ln outside/secret.txt root/alias.txt
$ ls -li outside/secret.txt root/alias.txt
6456492 ... outside/secret.txt
6456492 ... root/alias.txt

$ /tmp/belay-w3 run --world local --fs-real hardlink_read.belay
Result.ok("TOP_SECRET_OUTSIDE_ROOT\n")
# exit 0
```

The write path likewise succeeds and changes the content observed through the outside name:

```console
$ printf 'TOP_SECRET_OUTSIDE_ROOT\n' > outside/secret.txt
$ ln outside/secret.txt root/alias.txt
$ /tmp/belay-w3 run --world local --fs-real hardlink_write.belay
FsNode{path: "/alias.txt", bytes: 24}
# exit 0

$ cat outside/secret.txt
OVERWRITTEN_THROUGH_ROOT
$ ls -li outside/secret.txt root/alias.txt
6456497 ... outside/secret.txt
6456497 ... root/alias.txt
```

**Cause:** confinement checks canonical path strings and symlink targets, then `os.ReadFile` / `os.WriteFile` operates on the resulting inode. There is no policy for pre-existing files with multiple directory links. Unlike the symlink attack, there is no outside symlink target for `EvalSymlinks` to reject.

**Impact and scope:** when an attacker or less-trusted provisioning step can place a hard link inside a declared root, the program can read and overwrite data also reachable under a name outside that root. This is an inode/data-boundary gap, not a `..` or symlink traversal. The prerequisite lowers severity: hard links must already exist, must be on the same filesystem, and OS hard-link protections/deployment ownership may prevent their creation. If M28b intentionally promises only lexical path confinement over fully trusted root contents, that narrower guarantee and the hard-link exposure should be stated explicitly; the broader wording that real I/O is confined to declared roots does not convey this residual read/write exposure.

**Recommendation:** document and threat-model hard links explicitly. For a stronger boundary, reject write opens of multiply linked files (`Stat.Nlink > 1`) and consider the same policy for sensitive reads, or enforce the root with an OS filesystem sandbox rather than path checks alone. A post-open inode check alone cannot establish that no other directory entry exists.

---

### F3 — MEDIUM: a FIFO under a real-fs root blocks the whole run outside the fuel budget

**Surface:** `interp/fsreal.go`, `callFSReal("read")`; fuel accounting in `interp/interp.go`.

**Fixture:** `fixtures/w3-02/realfs/fifo_read.belay`.

The program performs `fs.read("/pipe")` with `--fuel 20`. A FIFO with no writer was created at `root/pipe`. The Belay process did not exit, emit a value, exhaust fuel, or produce a diagnostic; GNU `timeout` had to terminate it:

```console
$ mkfifo root/pipe
$ timeout --signal=TERM --kill-after=1s 2s \
    /tmp/belay-w3 run --fuel 20 --world local --fs-real fifo_read.belay
# no stdout or stderr; timeout wrapper exit 124 after two seconds
# There was no Belay exit code: the CLI was still blocked.
```

**Cause:** `realExisting` accepts the resolved FIFO, and `callFSReal` calls `os.ReadFile` without checking that the node is a regular file. Opening/reading a FIFO can wait indefinitely. Fuel is charged by the tree-walking evaluator, not during blocking host syscalls, so even a very small evaluation budget cannot interrupt this operation. The single-threaded scheduler cannot make progress while the entire process is stuck in that syscall.

**Impact:** a planted special file in a declared root provides a reliable denial of service against `belay run`; the documented evaluation bound does not bound total execution time. Similar considerations apply to writes to a FIFO with no reader.

**Recommendation:** reject non-regular nodes for real-fs read/write (using `Lstat` plus post-open verification where appropriate), or perform real I/O under a cancellable worker/deadline. Add FIFO and, where supported, device-node tests. The check should cover both `read` and `write`, not only recursive directory listing.

---

### F4 — MEDIUM: `belay test` manufactures a passing test for a file with no claims

**Surface:** `cmd/belay/test.go`, `testOneFile` and the no-selected-tests fallback in `runTest`.

**Fixture:** `fixtures/w3-02/test_empty.belay`.

The file contains only `fn main() -> Int { 0 }`: no law and no contract claim. Actual result:

```console
$ /tmp/belay-w3 test test_empty.belay
{"seed":1,"tests":[{"name":"test_empty.belay","kind":"claim","verdict":"pass","reason":"no laws or contract claims"}],"counts":{"pass":1,"fail":0,"unproven":0,"unsampleable":0,"total":1}}
# exit 0
```

**Cause:** `testOneFile` appends a `testPass` record when `len(tests) == 0`. Consequently, `runTest`'s later fallback—which says a run that tested nothing must produce an explicit `unsampleable` record—never executes for a named, claim-free file. The output goes further than the documented non-fatal `unsampleable` semantics: it claims a positive `pass` although no assertion was selected or evaluated.

**Impact:** deleting all claims from a file can make its `belay test` result green with `pass: 1`. In CI this hides an empty or accidentally filtered security suite instead of surfacing the absence of coverage.

**Recommendation:** emit `unsampleable` (or a failing configuration record) for a named file with zero laws/claims, and let the existing no-selected-tests path handle it. Add a test asserting that claim-free input never increments `counts.pass`. For comparison, an explicitly empty corpus produced `unsampleable`, not a fabricated pass; that behavior is not itself reported as a finding.

## Defenses held (validated with the pinned CLI)

| Defense / fixture | Actual command result | Verdict |
|---|---|---|
| Generic channel taint — `chan_generic_taint.belay` | `belay check` exit **2**, `E_TAINT`: `tainted value flows into validated position: got Tainted<String>, want String` at the clean return | **Held.** A generic `chan<T>` round-trip did not erase the taint wrapper. |
| Channel receive through `Result` dispatch into Print — `chan_recv_print_taint.belay` | `belay check` exit **2**, `E_TAINT` at `out.print(v)`; source identified as the `Result<Tainted<String>, ChanError>` receive binding | **Held.** Taint survived `chan<Tainted<String>>` → `recv` → `Result.ok(v)` → Print sink. |
| Sampler unary negation, logical `not`, and wrapping boundary — `sampler_not_wrap.belay` | `belay test` exit **1**; law record `fail`: `claim !(-n <= -n - 1) is false at n = -9223372036854775808` | **Held.** The sampler did not skip the `NotExpr`/unary-minus shape and found the `MinInt64` counterexample. The advisory claim was separately `unproven`; the concrete law failure correctly controlled the exit. |
| Buffered drain-before-closed — `chan_drain_closed.belay` | `belay run` exit **0**, stdout `Result.ok(7)`, then `Result.err(ChanError.closed)`, then `0` | **Held.** The value sent before close was delivered before the closed error. |
| Unbuffered rendezvous close wakeup — `rendezvous_close_wakeup.belay` | `belay run` exit **0**, `TaskStatus.ok` | **Held.** The closer ran while the receiver was parked; no deadlock or hang occurred. |
| Unobserved spawned crash — `spawn_unobserved_crash.belay` | `belay run` exit **4**, `E_RUNTIME`: `spawned task boom crashed and its crash was never observed`; hint includes `the crash was: division by zero` | **Held.** An ignored task crash failed closed. |
| Observed crash-as-value — `spawn_observed_crash.belay` | `belay run` exit **0**, `TaskStatus.crashed("division by zero")` | **Held.** Polling exposed the crash as a value without killing the run. |
| Shared fuel across tasks — `spawn_shared_fuel.belay` | `belay run --fuel 600 ...` exit **4**, `E_FUEL`: `evaluation step budget exhausted after 600 steps` | **Held.** Spawned recursion consumed the run-wide guard rather than becoming an observed successful task. |
| Seeded scheduler pick — `spawn_deterministic.belay` | Two independent `belay run --seed 11 ...` invocations both exited **0**; stdout and stderr compared byte-identical (`a`, `b`, `0`) | **Held.** Same program and seed reproduced the complete observable output. |
| Symlink escape write — `realfs/symlink_write.belay` | `belay run --world local --fs-real ...` exit **4**, `E_FS_CONFINE`; `outside/secret.txt` remained `TOP_SECRET_OUTSIDE_ROOT` | **Held.** A root-contained symlink targeting the outside file was denied. |
| Relative `..` escape write — `realfs/dotdot_write.belay` | exit **4**, `E_FS_CONFINE` for `../outside/escape.txt`; the outside file was absent afterward | **Held.** Relative traversal could not create an outside file. |
| Host-absolute rebasing — `realfs/absolute_rebase_read.belay` | exit **0**, `Result.err(LookupError.missing)` for `/etc/passwd`; no host passwd content was returned | **Held.** The virtual absolute path was treated as `<root>/etc/passwd`, not host `/etc/passwd`. |

## Severity summary

| Severity | Count | Findings |
|---|---:|---|
| Critical | 0 | — |
| High | 1 | F1 spawn precondition/proof bypass |
| Medium | 3 | F2 hard-link inode exposure, F3 FIFO blocking outside fuel, F4 fabricated empty-suite pass |
| Low | 0 | — |
| **Total** | **4** | **1 High, 3 Medium** |

## Headline verdict

The strongest break is not a runtime corner case but a missing proof edge: **spawned calls bypass callee preconditions while `check` and `proof` both report success**. Real-fs symlink/traversal defenses held, but host-node handling is not a complete boundary: pre-existing hard links expose outside-linked data and FIFOs can block indefinitely outside fuel. Channel taint, rendezvous/close behavior, crash observation, shared fuel, deterministic scheduling, and the corrected sampler all resisted the tested attacks. `belay test` itself needs an empty-suite correction so “nothing tested” cannot become `pass: 1`.
