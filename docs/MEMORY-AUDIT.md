# Auditing retention sites (the copy-on-boundary rule)

> **The runtime never retains a program-owned pointer; it copies at the
> boundary — region memory can be freed without the runtime noticing.**
> This is the memory arc's first milestone (M-arc①), landed before any region
> exists. It is a correctness precondition, not a speedup: the interpreter's
> own store, channels, and task table outlive the statement that produced the
> value they hold, so they must never hold a program-owned pointer. When a
> value is GC-owned (today) an alias is merely a latent bug; once a value can
> be region-owned and freed by `free_region`, the same alias is a dangling
> read. Copying at every retention boundary removes the choice.

Belay's default memory model is unchanged: the GC owns every value, and a
program never thinks about memory. The opt-in arena (milestone ②) is a second
pool, confined and quota-bounded. The **two-pool cooperation rule** is what
keeps them apart: the GC never traces region memory, regions never hold
GC-owned values without copying, and a value crossing between the pools is a
copy at a named boundary. This document audits the interpreter side of that
rule at its existing retention sites.

## The rule, stated once

- **The runtime never retains a program-owned pointer.** If an interpreter
  component keeps a value past the statement that produced it — the mutation
  overlay, a channel buffer, a parked rendezvous, a spawned task's argument
  list — it keeps a **copy**, not the program's map/slice/pointer.
- **The runtime never hands out an interior pointer.** A store returns a copy
  of its state, not a pointer into its overlay, so a program cannot mutate the
  store by writing through a returned field table.
- **Copying is structural.** A row's fields, a record's field table, an enum's
  payloads, a list's elements, a map's keys and values, and an audit entry's
  event are deep-copied. Scalars (`Int`, `String`, `Atom`, `Bool`, `Unit`) are
  immutable Go values; identity handles (capability, channel, task) are copied
  by value on purpose, because their semantics *are* shared identity.
- **Why this is enough.** The checker's escape rule (milestone ②) refuses a
  region value at these sinks before the runtime ever sees it. Copy-on-boundary
  is the belt behind that proof: even a checker bypass that reaches a retention
  site cannot make the runtime alias region memory.

The implementation is `cloneValue` / `cloneRow` in `interp/value.go`; the
RowStore seam's contract in `interp/rowstore.go` states the same rule.

## The retention-site table

Verdicts:

- **SAFE-GC-ONLY** — the site cannot retain a program-owned aggregate pointer
  (immutable scalar, value copy, identity handle, or a copy made earlier at the
  wire/boundary). Safe under the GC and, because nothing program-owned is
  retained, safe if the value were region-owned.
- **RETAINS-PROGRAM-OWNED** — the site held a caller's pointer/reference past
  the producing statement. Safe today only because values are GC-owned and
  immutable; unsafe under region ownership (would dangle after
  `free_region`).
- **MUST-COPY** — the action taken: deep-copy the value at retention so the
  site owns its state.

| Site | Direction | What it held | Verdict | Action |
|---|---|---|---|---|
| `ScratchDB.overrides` (`interp/scratchdb.go`) | program → store | The merged field map built from the program's row. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** `Update` clones every base and request field value into a store-owned map; the program's row is never stored. |
| `ScratchDB.Update` return (`interp/scratchdb.go`) | store → program | The store's `*RowValue` itself. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** Returns `cloneRow(stored)`, so mutating the result cannot reach the overlay. |
| `ScratchDB.Row` (`interp/scratchdb.go`) | store → program | `d.overrides[id]` pointer, or the generated row. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** Both paths return a clone. |
| `ScratchDB.Rows` (`interp/scratchdb.go`) | store → program | The slice of `Row` values. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed transitively.** Builds from `Row`, which clones each row. |
| `ScratchDB.RowsFor` (`interp/scratchdb.go`) | store → program | The filtered slice of `Rows` values. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed transitively.** Filters `Rows` copies; never holds an overlay pointer. |
| `ScratchDB.RowFor` (`interp/scratchdb.go`) | store → program | A row from `RowsFor`. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed transitively.** Returns one of the `RowsFor` copies. |
| `ScratchDB.UpdateFor` (`interp/scratchdb.go`) | program ↔ store | Delegates to `RowFor` + `Update`. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed transitively.** Copies in through `Update`, copies out through `Update`/`RowFor`. |
| `ScratchDB.Delete` / `DeleteFor` / `Count` / `CountFor` / `AggregateFor` | store internal | Only ids, flags, and folded integers. | SAFE-GC-ONLY | No value retained or handed out. `AggregateFor` reads `RowsFor` copies. |
| `sqliteStore` (`interp/dbcore.go`) | program ↔ store | Rows are serialized to `dbWireValue` on the way in and rebuilt from wire on the way out. | SAFE-GC-ONLY | Already copy-in/copy-out at the JSON wire; no overlay map retains a Go pointer. |
| `gym.callDBInner` `rows` / `rows_for` lists (`interp/gym.go`) | store → program | A `ListValue` of `*RowValue`, each produced by the store. | SAFE-GC-ONLY | The elements are store copies (see the RowStore rows), and the list is a GC container the program owns. No store pointer escapes. |
| `gym.callDBInner` `update_for` argument (`interp/gym.go`) | program → store | The program's `*RowValue` passed to `UpdateFor`. | SAFE-GC-ONLY | The store clones it (`ScratchDB.Update`) or serializes it (`sqliteStore.UpdateFor`); the call does not retain the argument. |
| `chanState.buf` (`interp/gym.go`) | program → runtime | The buffered FIFO of sent values. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** `send` appends `cloneValue(args[1])`. |
| `parkedSend.value` / `parkedRecv.value` (`interp/gym.go`) | program → runtime | A value parked at an unbuffered rendezvous. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** `rendezvousSend` receives the clone made by `send`; the parked struct never sees the sender's pointer. |
| Channel receive (`recv`) | runtime → program | The buffered/parked value. | SAFE-GC-ONLY | The value was cloned when the channel retained it; handing the clone out ends the runtime's retention, so no program pointer is shared with the runtime. |
| `taskState.args` (`interp/sched.go`) | program → runtime | The spawn arguments, retained for the whole run. | RETAINS-PROGRAM-OWNED | **MUST-COPY — fixed.** `newTask` clones every argument into its own slice. |
| `spawn` handle (`TaskValue`) | runtime → program | A task id. | SAFE-GC-ONLY | Identity handle, no payload. |
| `poll` `TaskStatus` (`interp/sched.go`) | runtime → program | A freshly built enum; crash reason is a string. | SAFE-GC-ONLY | Fresh value; the task body's return value is discarded, not retained. |
| `Gym.audit` (`interp/gym.go`) | program → runtime | `AuditEntryValue{Seq, Event}`. | SAFE-GC-ONLY | `audit.record` accepts only `Atom` or `String`; both are immutable scalars, so the slice retains no aggregate pointer. |
| `audit.entries` (`interp/gym.go`) | runtime → program | A `ListValue` of audit entries. | SAFE-GC-ONLY | Copies the value structs; their event is an immutable scalar. |
| `Gym.fs` (virtual scratch fs, `interp/gym.go`) | program → runtime | `map[string]string` contents. | SAFE-GC-ONLY | Go strings are immutable; no in-place byte mutation exists in the language. |
| Real fs tier (`interp/fsreal.go`) | program ↔ disk | Serialized bytes. | SAFE-GC-ONLY | The write serializes to the host; the read builds a fresh string. No interpreter retention. |
| Route return / `RouteResponse` (`interp/route.go`, `cmd/belay/serve.go`) | program → handler | The route's final `Value`. | SAFE-GC-ONLY for the adapter | The adapter maps and *renders* it (`Render`/`RenderJSON`) and writes the bytes; it retains no value past the response. A region value is refused at check time (milestone ②). |
| Foreign harness (`interp/foreign.go`) | program ↔ foreign | JSON-encoded arguments and a decoded response. | SAFE-GC-ONLY | Marshal/unmarshal copies both directions; the request map is transient. |
| Identity / session stores (`interp/identity.go`, `interp/identity_core.go`, `interp/gym.go`) | runtime → program | `SessionValue` / `PrincipalValue` flat structs over strings and ints. | SAFE-GC-ONLY | Sealed, scalar-only value structs; no program aggregate is retained. |
| `print`, clocks, `random`, fuel/step counters | — | Nothing value-shaped is retained. | SAFE-GC-ONLY | Effect-only or scalar state. |
| Collections (`ListValue`, `MapValue`, `RecordValue`, enums) | program internal | Program-owned containers. | SAFE-GC-ONLY | These are the program's own GC values, not runtime retention; they are copied if they cross a retention boundary. |
| Region wrapper (`RegionValue{ID, Inner}`, `interp/value.go`, `interp/arena.go`) | program local → runtime | A region-owned value sitting in an environment slot. | SAFE-GC-ONLY (region pool) | `cloneValue` deep-copies `Inner` if the wrapper ever reaches a retention boundary; `evalSym` checks the registry and unwraps after a liveness check. A dead region is `E_REGION_DEAD`, never an alias. |
| Region registry (`Gym.regions`, `interp/arena.go`) | runtime internal | `region{id, quota, used, alive, site, freeSite}` per minted arena. | SAFE-GC-ONLY | The registry holds no program value; it holds byte counts and sites. `free_region` marks the entry dead and keeps it (never reuses an id) so a later use can name both sites. |
| Arena preamble (`Gym.newRegion` → `regionSummary`) | runtime → stdout | One line naming quota, id, and source at mint. | SAFE-GC-ONLY | Scalars only; printed before any allocation. The line is the run/serve record that a region exists and what bounds it. |

## The fixed sites in one list

The memory arc named `ScratchDB.Update` as the known violation; the audit found
the same shape at the store's read path and at the two asynchronous retention
sites (channels and tasks).

1. **`ScratchDB.Update`** — the merged row is a copy (base + overlay), never
   the program's record pointer. Every field value is cloned; the returned row
   is a second clone.
2. **`ScratchDB.Row` / `Rows` / `RowsFor` / `RowFor` / `UpdateFor`** — every
   read returns a copy, so the program cannot mutate the overlay and a later
   store update cannot rewrite a row the program still holds.
3. **Channel send** — a buffered value and both rendezvous park forms retain a
   channel-owned clone.
4. **Spawn** — `taskState.args` is a task-owned clone, not the caller's slice.

The SQLite backend needed no change: `rowToWire` / `wireRowToValue` already
copy at the JSON wire in both directions. The gym's `rows`/`rows_for` list is
safe because its elements are the store's copies.

## Tests

The exit tests live beside the code they pin:

- `TestScratchDBUpdateCopiesProgramRow` — mutates the program's input (including
  a nested list) after `Update`, then proves the overlay and the returned row
  are independent.
- `TestScratchDBRowCopiesOut` — mutates a returned row, re-reads the store, and
  proves a held row is unchanged by a later update; covers the override path.
- `TestScratchDBRowsForCopiesOut` — mutates a scoped `RowsFor` result and
  proves the next read is unaffected.
- `TestChanSendCopiesProgramValue` — mutates a sent value after `send` and
  proves the received value is the clone.
- `TestSpawnCopiesArguments` — mutates a spawn argument after `spawn` and
  proves the task table holds the clone.
- The existing merge tests (`TestScratchDBUpdateMergesPartialRow`,
  `TestScratchDBUpdateForMergesPartialRow`) remain green: copy-on-boundary is
  semantics-preserving.

## What milestone ① does not do

- It adds **no language surface, no new diagnostic, and no arena**. The GC
  remains the only allocator.
- It does **not** cap GC memory. The quota arrives with the region capability
  and applies only to region memory.
- It does **not** prove the checker's escape rule. That is milestone ②, landed
  below; this audit is the runtime invariant the rule relies on.

## Milestone ② — landed

`ArenaCapability` (`arena.new` / `alloc` / `copy` / `free_region`, the quota,
the `region_id`, and `E_REGION_ESCAPE` / `E_REGION_QUOTA` / `E_REGION_CONTAINER`
/ `E_REGION_DEAD` / `E_REGION_FORGE`) is now implemented in the interpreter
(`interp/arena.go`) and the checker (`check/region.go`). It depends on this
invariant in one direction:

> **The sink refuses the region value at check time, and the runtime copies at
> the boundary.** A region value that reaches a retention site after a checker
> bypass is still copied (`cloneValue` now deep-copies a `RegionValue`'s inner
> value), so `free_region` can free the region without the store, a channel, or
> a task noticing.

The checker proves the common case (`E_REGION_ESCAPE` for a return, field,
argument, send, spawn, DB write, audit record, or opaque destination;
`E_REGION_CONTAINER` for a `List`/`Map` element; `E_REGION_DEAD` for a read or
allocation after free and a double free; `E_REGION_QUOTA` for the sealed
posture). The runtime registry is the belt for what the checker cannot see: an
`Arena` used after its free, an allocation after free, a double free, or a read
of a region value after free is a loud `E_REGION_DEAD` naming both sites. Copy-on-
boundary remains the safety mechanism: the checker's proof is an optimization.

The audit should be re-read with every new retention site. A new `map[...]Value`,
`[]Value`, or struct field that survives a statement is a candidate; the
question is always the same: *does the runtime now hold a pointer the program
still owns?* If yes, clone it or refuse it.

## Milestone ③ — the C backend's region (landed)

The interpreter's arena is a tagged-value registry; the C backend's arena is a
real bump allocator. Both obey the same recorded constraint — **bounds, not
promises** — but they express it differently, because the C backend has no
checker at runtime and no GC to lean on.

### The C arena

`bel_arena` (`backend/runtime/belay_rt.h`) is the whole object:

```c
struct bel_arena {
    uint32_t id;          /* the debug tag; monotonic, never reused */
    size_t   cap, used;   /* the spatial bound */
    unsigned char *base;  /* the bump block */
    int      alive;       /* the wholesale lifetime flag */
};
```

`bel_arena_alloc` is the primitive. Every request is aligned and checked
against `cap - used`; a request that would cross the bound is a structured
`E_REGION_QUOTA` and `exit(4)` — **never a truncating allocation**. That check
is compiled into every build.

Liveness is deliberately split off. `alive` is consulted only under
`BEL_REGION_DEBUG`; the release binary (`backend/cc.go` still compiles with
`-O2` and no `-DBEL_REGION_DEBUG`) does not carry the liveness branch. This is
not a hole:

- after `free_region`, `bel_arena_free` sets `base = NULL`, `used = 0`, and
  `cap = 0`, so **every non-zero allocation still fails the spatial bound** and
  exits 4;
- an ASan-built debug binary catches a use-after-free or double free loudly as
  `E_REGION_DEAD`;
- the checker's `E_REGION_DEAD` is still the primary proof (milestone ②).

The union is exactly D-M-8: the emitted allocator re-checks every bound and
fails closed; the checker's proof is an optimization, not the mechanism.

### Explicit threading, no ambient context

Every value constructor now takes the owning arena **first**:

```c
bel_val bel_string(bel_arena *a, const char *s);
bel_val bel_record(bel_arena *a, const char *type, ...);
```

`NULL` is the GC tier (malloc, never freed); a non-NULL `bel_arena *` is the
region tier and every owned byte of the value comes from that bump block. The
region pointer is also stored in the value header (`bel_val.region`), so the
tag travels with the value. The emitter threads it explicitly: `a.copy(v)` is
lowered to `bel_arena_copy(<a>.region, v)`, `a.alloc(sz)` to
`bel_arena_alloc_val(g, <a>.region, sz, ...)`, and `a.free_region()` to
`bel_arena_free_region(g, <a>.region, ...)`. There is no current-arena global
and no implicit context.

`bel_arena_copy` is the GC-interop boundary. It walks the value and rebuilds
every owned byte through the arena-taking constructors, so the copy is entirely
region memory and the host allocator never learns about it. That is the C
expression of the two-pool rule: the GC never traces region memory, and a value
crossing into a region is a deep copy at a named boundary.

### Differential parity

`backend/testdata/differential/` gained three runnable fixtures, added to
`differentialFixtures`:

- `arena_copy.belay` — copy into a region, copy out with `++`, free;
- `arena_alloc.belay` — two explicit `alloc`s and a wholesale free;
- `arena_preamble.belay` — two regions, two preamble lines, distinct ids.

`TestDifferential` runs each interpreted and compiled for seeds 1 and 42. Output
is byte-identical, including the interpreter's
`region: arena_new quota … bytes — 0/… bytes used, id … (new at L:C)` preamble:
the C `bel_arena_new` prints that line at mint. The arena story survives
compilation.

### Sanitizer result

The three compiled fixtures were built with
`gcc -std=c11 -g -O1 -fsanitize=address,undefined` and run:

```
arena_copy       -> region preamble + "hello!"    exit 0
arena_alloc      -> region preamble + 7           exit 0
arena_preamble   -> two preamble lines + 3        exit 0
```

**No ASan or UBSan findings.** Region memory is allocated, copied into, freed
wholesale, and never touched after the free. Leak detection was disabled
(`detect_leaks=0`) for the run because the GC tier is deliberately
malloc-never-free: the C backend leaks per request by design (`runtime.c`'s
original contract), and a region program merely stops leaking the bytes it
chose to put in a region. That limit is documented in §3.7 and is unchanged.

A debug build (`-DBEL_REGION_DEBUG`) was also exercised with hand-written C:
alloc-after-free exits 4 with `E_REGION_DEAD`; the release build of the same
program exits 4 with `E_REGION_QUOTA` (cap `0`, used `0`), which is the same
fail-closed outcome without the liveness branch.

### What milestone ③ does not do

The default path is still `malloc`-never-free, so a program that never opts into
a region still leaks per request. Regions unlock long-running C programs that
use them, and nothing more. Region-typed containers (`R<@a, T>`), deep region
tags, cross-region copies, and thread transfer remain milestone ④ or later.

## Milestone ④ — region-typed containers (landed, phase b)

A region container is one `List<T>`/`Map<K,V>` whose owned bytes live in one
region. The container carries the region **monomorphically**: there is one tag
for the whole container, not one per element. This keeps the escape rule
shallow (the container cannot escape `a`, so neither can its elements) and is
why phase (b) needs no per-element tag. Deep region tags — a region on every
nested container and opaque element — are phase (c), **named research, not
implemented**.

| Retention site | Direction | What is retained | Posture | Why it is safe |
|---|---|---|---|---|
| Region container construction (`a.list` / `a.map`, `interp/arena.go` `regionContainerCopy`, `backend/emit.go` `arenaContainer`) | program → region | A deep clone of a `List`/`Map` in the receiver's bump block; the interpreter wraps it in `RegionValue{ID, Inner}`, C stamps `bel_arena *region` and `bel_arena_copy` rebuilds `BEL_LIST`/`BEL_MAP` | SAFE-REGION-ONLY | The clone shares no bytes with a GC original. Quota and fuel are charged like `a.copy`; a cross-region value is `E_REGION_CONTAINER` (checker; interpreter `containerElem` belt). |
| Region container read / method call (`interp/interp.go` `dispatch`, `evalSym` `unwrapRegion`) | region → program (read) | The inner `List`/`Map` after a registry liveness check | SAFE-REGION-ONLY | A read after `free_region` is a loud `E_REGION_DEAD` naming both sites; the wrapper is the only handle the program has. |
| Region container element iteration (`check/check.go` `checkFor`; `bel_rt_expect_collection`) | region → loop binder | The loop binder inherits the container's `@a` tag | SAFE-REGION-ONLY | An element cannot cross a call boundary or be stored in a GC container (`E_REGION_ESCAPE`); the loop itself is bounded by the iteration arc's rules. |
| Wholesale free (`dispatchArena` `free_region`, `bel_arena_free_region`) | region → dead | The whole bump block, container and all | SAFE-REGION-ONLY | `free_region` is O(1) and deterministic; the registry/C arena marks the region dead and every read is refused. |
| GC container holding a region value (`checkList`/`checkMap` `regionSink`) | program → GC container | A `List`/`Map` with no region field | REFUSED (`E_REGION_CONTAINER`) | A GC container has nowhere to carry the tag; a region element would outlive the region. Deep tags (phase c) are the only future route. |
| Cross-region container (`regionContainerMember`, `regionSink`) | region `a` → container `b` | A value from a different lifetime | REFUSED (`E_REGION_CONTAINER` names both regions) | A container is monomorphic; crossing regions is a copy at a named boundary that does not exist in this arc. The checker is the mechanism; `containerElem` is the runtime belt if a wrapper reaches it. |
| C region container value header (`bel_val.region`) | runtime internal | A `bel_arena *` naming the container's region | SAFE-REGION-ONLY | `bel_arena_copy` re-homes every owned byte through arena-taking constructors; the host allocator never traces it, and `bel_arena_free_region` frees the block wholesale. Bounds stay checked in release; liveness is debug-only. |

**Honest limits.** The container's region is flow-tracked, not in the type text
(no `R<@a,T>` spelling in this milestone), so a helper cannot hand a region
container back across a call boundary. Deep region tags, cross-region copies,
and thread transfer remain phase (c) research / later. The default GC path is
unchanged and still uncapped.
