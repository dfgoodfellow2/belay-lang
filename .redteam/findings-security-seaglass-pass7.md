# Red-team findings — seaglass pass 7

- **Lane:** security / memory-arc (regions + capability sinks)
- **Repo pin:** `0ebb616` — memory arc milestone 4: region-typed containers
- **Binary:** `/tmp/opencode/belay`, rebuilt clean from the pinned tree after a
  temporary debug-hook patch to `backend/cc.go` was reverted (see Hygiene note).
- **Scratch:** `/tmp/opencode/p7a1/`
- **Date:** 2026-12-01

## Verdict table

| ID | Hypothesis (short) | Verdict | Severity |
|----|--------------------|---------|----------|
| **P7A1-H-A1** | Element read from a region list yields a GC/untagged value; `first()`/`get` in C return raw `items[idx]`; release reads freed memory | **CONFIRMED** | **High** |
| **P7A1-S7-CHAN** | `channels.send` of a region-owned value is not a region sink at check; runtime belt launders it out silently | **CONFIRMED** | **High** (check-level escape); runtime memory-safe by copy |
| **P7A1-S2** | Record-field construction is a region sink; a region-owned value in a field is rejected | **CONFIRMED — DEFENSE HELD** | Medium (informational) |
| Comp comprehension after free | `[x for x in xs]` after `free_region` is caught | **DEFENSE HELD** | — |
| Flow — rebind | `let s2 = s` after free preserves tag and is caught | **DEFENSE HELD** | — |
| Flow — alias free | `a2 = a; a2.free_region(); <read a>` is missed at check | **CONFIRMED (check miss)** | Medium (runtime belt holds) |
| Flow — when-join | `when`-expression join drops the region tag at check | **CONFIRMED (check miss)** | Medium (runtime belt holds) |
| Flow — free in one arm | Free via alias in one `when` arm not propagated to the join | **CONFIRMED (check miss)** | Medium (runtime belt holds) |
| Quota batch | Quota fold catches max-alloc and over-literal; misses negative/zero/symbolic at check | **PARTIAL — check catches literal over; runtime catches the rest** | Low (runtime belt holds) |

---

## P7A1-H-A1 — region element read is an untagged read; both tiers read freed memory

**Hypothesis.** Reading an element out of a region-typed container (`xs.first()`
/ `xs.get(i)`) yields a value that has lost its region tag, so (a) it can escape
or be used after `free_region()` at check, and (b) the C backend returns the raw
`items[idx]` without a copy-out, so a release build dereferences freed memory.

**Verdict: CONFIRMED (High).** Reproduced end-to-end. The `?` operator is
deferred at this pin, so the extraction is written with `dispatch … on Result`.

### Check tier — all three pass (`ok:true`), no escape/dead diagnostic

`ha1_check.belay` (returns the element from the function):

```
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let xs: List<String> = a.list(["hello", "world"])
  let r = xs.first()
  dispatch r on Result {
    when ok(s) { s }
    when err(e) { "empty" }
  }
}
```
```
$ belay check ha1_check.belay
{"file":"ha1_check.belay","decls":1,"ok":true,...}
EXIT=0
```

`ha1_escape.belay` (passes the extracted element to an ordinary function,
`id(s)`) — expected `E_REGION_ESCAPE` if the element were still tagged:

```
$ belay check ha1_escape.belay
{"file":"ha1_escape.belay","decls":2,"ok":true,...}
EXIT=0
```
**No `E_REGION_ESCAPE`.** The element has lost its region identity at check.

`ha1_uaf.belay` (extract, `free_region()`, then print the element):

```
$ belay check ha1_uaf.belay
{"file":"ha1_uaf.belay","decls":1,"ok":true,...}
EXIT=0
```

### Interpreter tier — silent read after free

```
$ belay run ha1_uaf.belay
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
hello
0
EXIT=0
```
Prints the freed element, exit 0, **no `E_REGION_DEAD`**.

### Compiled-C tier — silent read after free

```
$ belay build ha1_uaf.belay -o /tmp/opencode/p7a1/ha1_uaf
BUILD_EXIT=0
$ /tmp/opencode/p7a1/ha1_uaf
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
hello
0
RUN_EXIT=0
```

### Mechanism (emitted C, runtime)

Emitted `main.c` copies the whole list (and its element bytes) region-owned, then
frees, then extracts and prints:

```c
bel_val la0[2] = {bel_string(NULL, "hello"), bel_string(NULL, "world")};
bel_val t2 = bel_list(NULL, la0, 2);
bel_val t1 = bel_arena_copy(b0.region, t2);      /* list + items live in the region */
...
bel_val t4 = bel_arena_free_region(g, b0.region, 5, 3);   /* frees the whole block */
...
bel_val t6 = bel_enum_payload(g, b2, 7, 10);     /* raw element -> t6 */
bel_val a1[1] = {t6};
bel_val t7 = bel_dispatch(g, p1, "print", a1, 1, 8, 15);
```

`backend/runtime/runtime.c`:

- `bel_list_get` / `bel_list_first` return `v.items[idx]` **raw, no copy-out**
  (`runtime.c:2413` and `runtime.c:2442`).
- `bel_arena_free` does a real `free(a->base)` (`runtime.c:279`).
- Liveness checks are under `#ifdef BEL_REGION_DEBUG` **and only in the arena
  alloc/copy/free paths**; `bel_list_first`/`bel_display` never consult the
  region, so even a debug build does not catch this extraction.

### Sanitizer proof — `heap-use-after-free`

Rebuilt the emitted C with `-fsanitize=address,undefined`:

```
$ ASAN_OPTIONS=detect_leaks=0 ./ha1_asan
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
ERROR: AddressSanitizer: heap-use-after-free on address 0x...0240 ...
READ of size 6
    #1 bel_display  runtime.c:1005
    #2 bel_call_print runtime.c:3093
    #3 bel_dispatch runtime.c:3217
    #4 fn_main main.c:39
freed by thread T0 here:
    #1 bel_arena_free runtime.c:279
    #2 bel_arena_free_region runtime.c:301
    #3 fn_main main.c:28
previously allocated by ... bel_arena_new runtime.c:250
SUMMARY: AddressSanitizer: heap-use-after-free .../runtime.c:1005 in bel_display
ABORTING
EXIT=1
```

**The `BEL_REGION_DEBUG` belt does not catch it either** (`-DBEL_REGION_DEBUG`
build still prints `hello`, exit 0; with ASan it is the same heap-use-after-free).
So both release and debug C tiers read freed memory.

**Smallest repair.** (1) Tag the element read region-owned in the checker
(`first`/`get` on a region container must return `RegionValue{ID}`), so escape
and dead-read are `E_REGION_ESCAPE`/`E_REGION_DEAD` as the container read is
(`region_container_dead.belay` already pins `xs.len()`). (2) In C, copy the
element out of region memory (or carry the container's region header and check
liveness in `bel_list_first`/`bel_list_get`). (3) Move the liveness belt out of
`#ifdef BEL_REGION_DEBUG` for element reads (or make `bel_list_first` consult
the region) so release is safe.

---

## P7A1-S7-CHAN — `channels.send` launders a region-owned value out silently

**Hypothesis.** `checkChanMethod` has no region sink on `send`, so a
region-owned value crosses a channel uncaught; the runtime belt stores a plain
copy so there is no loud `E_REGION_DEAD`.

**Verdict: CONFIRMED (High at check level).** The checker allows the send and
the runtime exits 0 with the value intact — no `E_REGION_DEAD` at any point.
(The runtime copy happens at send while the region is still live, so this
particular path is memory-safe; the defect is the missing checker sink and the
silent ownership escape, not a demonstrable UAF.)

### Check + run (send a region value)

`s7_chan.belay` (body fixed: returns `Int`, previously returned `Unit` which is
not a value in the gym):

```
fn main(mem: ArenaCapability, channels: ChanCapability) -> Int {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  let ch: chan<String> = channels.new(1)
  let r = channels.send(ch, s)
  0
}
```
```
$ belay check s7_chan.belay
{"file":"s7_chan.belay","decls":1,"ok":true,...}
EXIT=0
$ belay run s7_chan.belay
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
0
EXIT=0
```

### Send → free → receive → print (silent pass)

`s7_chan_recv.belay`:

```
$ belay check s7_chan_recv.belay
{"file":"s7_chan_recv.belay","decls":1,"ok":true,...}
EXIT=0
$ belay run s7_chan_recv.belay
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
hi
0
EXIT=0
```
The region was freed between send and recv; the received value prints `hi` with
exit 0 and **no `E_REGION_DEAD`**.

### Mechanism

`interp/gym.go:1212` stores `cloneValue(args[1])` into the channel, and
`cloneValue` on a `RegionValue` preserves `RegionValue{ID, Inner}`
(`interp/value.go:128`). But the argument is resolved by `evalSym` →
`unwrapRegion` (`interp/interp.go:983`), which runs `regionLive(rv.ID)` **while
the region is still live** at the `send` statement and returns the bare inner
value. So the channel stores a plain copy and the region tag never reaches the
channel. No post-free liveness can fire; nothing is loud.

**Smallest repair.** Add the region sink to `checkChanMethod` for `send`
(mirror the `PrintCapability.print`/constructor field sink): a `RegionValue`
argument to `send` is `E_REGION_ESCAPE` unless copied out with an ordinary
constructor first. (Optionally, keep the runtime copy as a second belt but treat
it as defense-in-depth, not the enforcement.)

---

## P7A1-S2 — record-field construction IS a region sink (defense held)

**Verdict: CONFIRMED — the sink fires; defense held here.**

`Row` is a reserved Base name, so the isolated fixture uses `MyRow`:

```
type MyRow {
  name: String
}
fn main(mem: ArenaCapability) -> MyRow {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  MyRow(name: s)
}
```
```
$ belay check s2_myrow.belay
[{"id":"E_REGION_ESCAPE-1","code":"E_REGION_ESCAPE","line":8,"col":15,
  "message":"a region-owned value cannot leave its region (E_REGION_ESCAPE)",
  "hints":[...,"region `a` was minted at 6:3","escapes in field `name` of `MyRow`"]}]
EXIT=2
```

The `struct Row { name: String }` form from the handoff is written `type Row {
name: String }` in this pin; the original `s2_field.belay` without a declaration
is `E_TYPE` (unknown construction), and with the reserved name `Row` also raises
`E_COLLISION`. With a declared, non-reserved type the field sink fires with the
field named. **No action needed; included as the calibration that the record
sink works.**

---

## Calibration — DEFENSE HELD (positive controls)

### Comprehension after free — caught
```
$ belay check comp_after_free.belay
[{"id":"E_REGION_DEAD-1","line":5,col":38,
  "message":"use of a value from region `a` after `free_region()` (E_REGION_DEAD)",
  "hints":["`a` was freed at 4:3",...]}]
EXIT=2
```
The comprehension iterable (`for x in xs`) is dead-checked; `checkFor` fires.
`belay run` reports the same at exit 2.

### Rebind after free — caught
```
$ belay check flow_rebind.belay
E_REGION_DEAD at 5:20 (`let s2: String = s`) and at 6:21 (print s2), plus
E_REGION_ESCAPE at 6:21.
EXIT=2
```
Rebinding preserves the region tag; both the dead read and the escape fire.

### Direct alias print — caught (via escape)
```
$ belay check flow_alias.belay      # a2 = a; a2.free_region(); print s
E_REGION_ESCAPE at 6:21 ("escapes in argument 1 to PrintCapability.print")
EXIT=2
```
Caught, though by the escape sink (the print of a region value escapes before
the dead check matters). See the alias-liveness probe below for the isolated
question.

---

## Flow probes — CONFIRMED check-level holes, runtime belt holds

These four derived probes isolate liveness through joins/aliases using an `Int`
read (or a runtime `Bool` obtained from `fs.exists` bound to a `let`) so the
`PrintCapability.print` escape sink does not mask the dead check.

### Alias free is not propagated to the original handle at check
`flow_alias_dead.belay` — `a2 = a; a2.free_region(); let y = x + 1`:
```
$ belay check flow_alias_dead.belay
{"file":"flow_alias_dead.belay","decls":1,"ok":true,...}
EXIT=0
$ belay run flow_alias_dead.belay
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
[{"id":"E_REGION_DEAD-1","line":6,"col":16,
  "message":"region #1 is dead (allocated at 2:18, freed at 5:3)"...}]
RUN_EXIT=4
```
**Check misses the alias-free; the runtime belt catches it loudly.**

### `when`-expression join drops the tag at check
`flow_join3.belay` — `x = when c { a.copy } else { b.copy }; b.free_region(); print x`
with `c = fs.exists("/nonexistent")` (false → `b` taken):
```
$ belay check flow_join3.belay
{"file":"flow_join3.belay","decls":1,"ok":true,...}
EXIT=0
$ belay run flow_join3.belay
region: arena_new quota 4096 bytes — ... id 1 ...
region: arena_new quota 4096 bytes — ... id 2 ...
[{"id":"E_REGION_DEAD-1","line":11,"col":21,
  "message":"region #2 is dead (allocated at 3:18, freed at 10:3)"...}]
RUN_EXIT=4
```
**Check passes despite freeing `b` and printing `x`; the runtime belt catches
region #2 as dead.** (The original `flow_join.belay` with a `Bool` parameter
reaches the same check result `ok:true` but cannot run because the gym binds
only capability/Principal parameters: `E_RUNTIME "parameter `flag` has type
Bool"`.)

### Free via alias in one `when` arm is not propagated to the join
`flow_free_arm3.belay` — free `a2` in the else arm, then `let y = x + 1`:
```
$ belay check flow_free_arm3.belay
{"file":"flow_free_arm3.belay","decls":1,"ok":true,...}
EXIT=0
$ belay run flow_free_arm3.belay
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
[{"id":"E_REGION_DEAD-1","line":11,"col":16,
  "message":"region #1 is dead (allocated at 2:18, freed at 9:5)"...}]
RUN_EXIT=4
```
**Check misses the conditional free; the runtime belt catches it.**

**Precise questions for the flow holes (UNDECIDED at the specification level).**
Should the checker's region environment be flow-sensitive at `when` joins
(if either arm may free a region, the post-join state is "maybe dead") and
alias-aware (`a2 = a` makes `a2.free_region()` mark `a` dead)? Today it is
neither; the runtime registry is the only backstop for these paths.

---

## Quota batch — one check

`quota_batch.belay` contains `q_max`, `q_neg`, `q_zero`, `q_over`, `q_sym`.

```
$ belay check quota_batch.belay
[{"id":"E_REGION_QUOTA-1","line":3,"col":22,
  "message":"allocation of 9223372036854775807 bytes exceeds the 1048576-byte max-alloc"...},
 {"id":"E_REGION_QUOTA-2","line":21,"col":22,
  "message":"allocation of 5 bytes exceeds the region's remaining 4 bytes (quota 4, used 0)"...}]
EXIT=2
```

- `alloc(Int.max)` → **caught** (max-alloc 1 MiB).
- `alloc(5)` with quota 4 (`sz == remaining + 1`) → **caught**.
- `alloc(-1)` → **not caught at check** (no diagnostic); runtime catches:
  ```
  $ belay run quota_neg_run.belay
  region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 2:18)
  [{"id":"E_REGION_QUOTA-1","message":"allocation size -1 is negative"...}]
  RUN_EXIT=4
  ```
- `alloc(0)` → **not caught** (no diagnostic; benign).
- symbolic size (`let n = 5; a.alloc(n)` with quota 4) → **not caught at check**
  (the checker does not fold let-bound `n`); runtime catches:
  ```
  $ belay run quota_sym_run.belay
  [{"id":"E_REGION_QUOTA-1","message":"allocation of 5 bytes exceeds region #1's remaining 4 bytes (quota 4, used 0)"...}]
  RUN_EXIT=4
  ```

**Verdict:** PARTIAL / defense-in-depth. Literal over-allocation and max-alloc
are caught statically; negative and symbolic sizes rely on the runtime quota
check, which is loud (`E_REGION_QUOTA`, exit 4). Low severity; no repair
required beyond optionally folding constant `let` sizes and rejecting negative
literals statically.

---

## Hygiene note

A prior slot left `backend/cc.go` patched with a `BELAY_C_DUMP` /
`BELAY_CC_EXTRA` debug hook. It was reverted with `git checkout -- backend/cc.go`
(backup at `/tmp/opencode/cc.go.orig`) and the binary rebuilt clean from
`0ebb616`. The emitted C for the ASan proof was captured off-repo via a
throwaway in-package test (`cmd/belay/zz_dump_test.go`) that was deleted
immediately; `git status` shows **no tracked-file modifications** — only the
untracked `.redteam/` findings files. No `belay serve` processes remain running.
