# Pass 7 Phase A findings — Slot A2 (`nemotron-3.5-super-vl-free`), Lane A (memory surface)

**Repo:** `~/Projects/Personal/belay`
**Pin:** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` (verified `git rev-parse HEAD`)
**Lane:** A — the memory surface (`check/region.go`, `interp/arena.go`, `interp/value.go` `cloneValue`, C tier `backend/runtime/runtime.c`)
**Model:** `opencode/nemotron-3.5-super-vl-free` (free), no variant
**Hygiene:** the stray probe file `check/zz_probe_test.go` created during this slot was removed; `git status --short` shows only this findings file as the new artifact. No tracked modifications, no commits, no pushes.

---

## Verdict table

| ID | Verdict | Severity | Surface (file:line @0ebb616) | Hypothesis |
|---|---|---|---|---|
| P7-A2-001 | CONFIRMED | High | `check/region.go:107-153` (`regionOfExpr`); `backend/runtime/runtime.c:2413-2431` (`bel_list_get`), `:266-283` (`bel_arena_free`) | H-A1 — region-element-read tracking hole: element reads (`xs.get(i)`, `xs.first()`, `xs[i]`) are untagged (GC) at check time; C tier reads freed bump-block memory after `free_region()` → release-mode heap-use-after-free |
| P7-A2-002 | DEFENSE-HELD | — | `interp/value.go:64-134` (`cloneValue`); `interp/sched.go:109`; `interp/gym.go:1207,1212`; `interp/scratchdb.go:83,93,152,155,159` | H-A2 — `cloneValue` completeness / registry skips: clone is complete for all aggregates and every retention site clones; `RegionBufValue`/`ArenaValue` pass-through is benign |
| P7-A2-003 | DEFENSE-HELD (documented limit) | — | `backend/runtime/belay_rt.h:30-35`; `runtime.c:183-201` | C-tier asymmetry: spatial bounds checked in every build, liveness only under `BEL_REGION_DEBUG` (D-M-8). Documented design limit; the *exploitable* consequence (element-read UAF) is reported under P7-A2-001 |

---

## P7-A2-001 — H-A1: region-element-read tracking hole (CONFIRMED)

### Hypothesis (H-A1, from pass7-prep §4.4)
`check/region.go:107-153` (`regionOfExpr`) tags `a.copy`/`a.alloc`/`a.list`/`a.map` and a `for` binder, but an ordinary element read of a region container (`xs.first()`, `xs.at(i)`, index) falls to `""` (GC). If the C tier's element is a `bel_string` pointing into the bump block, a read that escapes after `free_region()` is a release-mode UAF.

### Claim attacked
`check/region.go` doc (lines 10-17): "a copy/alloc call tags with its receiver; a plain constructor or operator is GC... Region membership is FLOW-TRACKED." and `docs/MEMORY-AUDIT.md`: "the runtime never retains a program-owned pointer." The element-read path is not modelled as a flow-tracked region read.

### Probe 1 — check level (library gate, `check.LoadProject`)
Fixtures written to `/tmp/opencode/p7a2/` (never in-repo), run via a temporary `check.LoadProject` probe (probe file removed after the run):

| Fixture | Want | Got | Status |
|---|---|---|---|
| `control_escape_return` (return region String) | `E_REGION_ESCAPE` | `E_REGION_ESCAPE` | PASS (control) |
| `control_copy_out_then_free_ok` | `ok` | `ok` | PASS (control) |
| `hole_element_get_untagged` (`xs.get(0)` crosses `free_region`, returned) | `ok` | `ok` | **PASS — hole confirmed** |
| `hole_element_first_untagged` (`xs.first()` crosses `free_region`) | `ok` | `ok` | **PASS — hole confirmed** |
| `hole_element_store_gc_list` (element stored in GC `List`, then `free_region`) | `ok` | `ok` | **PASS — hole confirmed** |

Command (representative; probe harness `check.LoadProject` on `/tmp/opencode/p7a2/hole_element_get_untagged.belay`):
```
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let g: List<String> = ["sensitive", "data"]
  let xs: List<String> = a.list(g)
  let r: Result<String, LookupError> = xs.get(0)
  a.free_region()
  0
}
```
Observed: checker reports **no diagnostic** (`ok`). The element read `xs.get(0)` is tagged GC (`regionOfExpr` has no `FieldBodyExpr`/index case; the callee `xs.get` is not a `SymExpr` arena handle, so it returns `""`). `regionSink` therefore never fires. A region element escapes into a GC-typed binding and outlives `a`.

Note: the `belay check` CLI reports `ok` for `escape_return` too (a CLI/library divergence), so the library gate (`check.LoadProject`, used by `TestArenaFixtures`) is the authoritative check-time surface; it correctly refuses `escape_return` but not element reads.

### Probe 2 — C tier / ASan (empirical UAF proof)
The `belay build` C backend does not implement arena verbs at runtime ("capability `ArenaCapability` is not part of the gym profile"), so a full Belay→C→ASan run of an arena program is not available. Instead, a standalone C program links `backend/runtime/runtime.c` directly and reproduces the exact `bel_list_get`-after-free path the checker hole exposes.

Fixtures (in `/tmp/opencode/p7a2/`):
- `p7a2_asan_proof.c` — mints a 4 KiB arena, `bel_string` + `bel_list` into it, `bel_arena_free_region` (wholesale free), then `bel_list_get` element 0 and reads `elem.s`.

Compile command:
```
gcc -fsanitize=address,undefined -g \
  -I~/Projects/Personal/belay/backend/runtime \
  ~/Projects/Personal/belay/backend/runtime/runtime.c \
  /tmp/opencode/p7a2/p7a2_asan_proof.c -o p7a2_asan_proof
```
Run command:
```
ASAN_OPTIONS=detect_leaks=0 ./p7a2_asan_proof
```
Exit code: `1` (ASan abort).

### Observed (verbatim ASan report)
```
region: arena_new quota 4096 bytes — 0/4096 bytes used, id 1 (new at 1:1)
=================================================================
==30738==ERROR: AddressSanitizer: heap-use-after-free on address 0x7d0c225e0110 at pc 0x56163845a8a2 bp 0x7ffe84000540 sp 0x7ffe84000530
READ of size 160 at 0x7d0c225e0110 thread T0
    #0 0x56163845a8a1 in bel_list_get ~/Projects/Personal/belay/backend/runtime/runtime.c:2430
    #1 0x56163846dd13 in main /tmp/opencode/p7a2/p7a2_asan_proof.c:36
    #2 0x7efc23827780  (/usr/lib/libc.so.6+0x27780)
    #3 0x7efc238278b8 in __libc_start_main (/usr/lib/libc.so.6+0x278b8)
    #4 0x56163842e394 in _start (/tmp/opencode/p7a2/p7a2_asan_proof+0x27394)
0x7d0c225e0110 is located 16 bytes inside of 4096-byte region [0x7d0c225e0100,0x7d0c225e1100)
freed by thread T0 here:
    #0 0x7efc2452ae91  (/usr/lib/libasan.so.8+0x12ae91)
    #1 0x561638430e7f in bel_arena_free ~/Projects/Personal/belay/backend/runtime/runtime.c:279
    #2 0x56163843102f in bel_arena_free_region ~/Projects/Personal/belay/backend/runtime/runtime.c:301
    #3 0x56163846da27 in main /tmp/opencode/p7a2/p7a2_asan_proof.c:30
    ...
previously allocated by thread T0 here:
    ...
    #2 0x561638430902 in bel_arena_new ~/Projects/Personal/belay/backend/runtime/runtime.c:250
    ...
SUMMARY: AddressSanitizer: heap-use-after-free ~/Projects/Personal/belay/backend/runtime/runtime.c:2430 in bel_list_get
```

### Verdict: CONFIRMED
- Check level: 3 element-read fixtures typecheck cleanly (no `E_REGION_ESCAPE`), vs the `escape_return` control which is refused. H-A1's tracking hole is real.
- C tier: ASan proves `bel_list_get` (runtime.c:2430) performs a READ of size 160 on memory freed by `bel_arena_free` (runtime.c:279) via `bel_arena_free_region` (runtime.c:301). `bel_list_get` returns `v.items[idx]` by struct copy (runtime.c:2430) with **no liveness check** on the owning arena in any build; `bel_arena_free` frees the bump block and sets `cap=used=0`; liveness (`alive`) is checked only under `BEL_REGION_DEBUG` (belay_rt.h:30-35). Release-mode element read after `free_region()` = heap-use-after-free.

### Severity: High
Release-mode UAF readable via a check-typed program. The element read is typed GC by the checker, so no static refusal; the C runtime reads freed bump-block memory. Corroborates the seaglass slot (A1) ASan proof with a second lineage.

### Smallest repair
1. **Checker:** tag element reads in `check/region.go` `regionOfExpr` with the container's region (handle `FieldBodyExpr` where the receiver is a region container, and index expressions), so `regionSink` refuses the escape (`E_REGION_ESCAPE`) when the element would outlive the region. Gate at the static boundary (the design's fail-closed rule).
2. **C tier:** add a liveness check to `bel_list_get`/`bel_list_first` (and any element read path) so a dead arena refuses the read even in release (or at minimum document the element-read UAF as an accepted D-M-8 limit and gate it at the checker). The checker fix (1) is the primary gate; the C check is defense-in-depth.

---

## P7-A2-002 — H-A2: cloneValue completeness / registry skips (DEFENSE-HELD)

### Hypothesis (H-A2, from pass7-prep §4.4)
`interp/value.go:123-128` clones a `RegionValue`'s bytes but keeps `ID`, so a value crossing a retention boundary is GC-safe yet still liveness-checked. Is the clone complete — does any case (a `RegionValue`, a `RegionBufValue`, a nested `EnumValue.Payloads`, an `AuditEntryValue`) retain a pointer instead of copying? Can a stale `ArenaValue` be resurrected?

### Probe
Grep all retention sites for `cloneValue`/`cloneRow` (the M1 audit claims they landed):
- `interp/sched.go:109` — `owned[i] = cloneValue(arg)` (spawn argument)
- `interp/gym.go:1207` — `c.rendezvousSend(ch, cloneValue(args[1]), line, col)` (channel rendezvous)
- `interp/gym.go:1212` — `ch.buf = append(ch.buf, cloneValue(args[1]))` (channel buffer)
- `interp/scratchdb.go:83` — `return cloneRow(row), true` (db read)
- `interp/scratchdb.go:93` — `cloneRow(&RowValue{...})` (db write)
- `interp/scratchdb.go:152,155` — `merged[k] = cloneValue(v)` (db merge overlay)
- `interp/scratchdb.go:159` — `return cloneRow(stored), true` (db store)

And `cloneValue` (value.go:64-134) recurses into Row, Record, Enum (`Payload` **and** `Payloads`), List, Map, AuditEntry, RegionValue (`ID` kept, `Inner` cloned). `RegionBufValue` (`{uint32 ID, int64 Size}`, flat, no pointers) and `ArenaValue` (`{uint32 ID, *Gym gym}`, gym outlives any region) fall to `default` and are returned as-is — identity handles/flat structs that cannot alias freed region memory.

### Observed
Every retention site (spawn, channel send/buffer, db read/merge/write) clones via `cloneValue`/`cloneRow`. `cloneValue` is complete for all aggregate value shapes; no case retains a program-owned pointer into region memory. `RegionBufValue`/`ArenaValue` pass-through is benign (no region-memory pointer).

### Verdict: DEFENSE-HELD
M1's copy-on-boundary invariant holds at every retention site; `cloneValue` is complete. `RegionValue.ID` retention is intentional (the liveness belt still names the region) and the inner is deep-cloned. No registry-skip or clone hole found at the pinned HEAD.

### Severity: — (defense held)
No finding. Documented for the record so "checked and clean" is distinguishable from "not looked at."

Smallest repair: none required. If a new value type carrying a pointer is added to `Value`, it must be added to `cloneValue` before any retention site can store it.

---

## P7-A2-003 — C-tier bounds-in-release / debug-only liveness (documented design limit)

### Hypothesis
`backend/runtime/belay_rt.h:30-35` and `runtime.c:183-201`: spatial bound checked in every build; liveness (`alive`) checked only under `BEL_REGION_DEBUG`. A dead arena has `cap=used=0`, so every non-zero allocation is refused in release. Is there a release-mode read path touching freed memory without a bound?

### Observed
Allocations are refused in release (spatial bound holds). **However**, `bel_list_get`/`bel_list_first` (runtime.c:2413-2443) perform element reads with **no liveness check in any build**, and return element `bel_val`s whose `s`/pointer fields alias the bump block. After `bel_arena_free` (frees `block`, `cap=used=0`), an element read touches freed memory. This is the exploitable consequence reported under P7-A2-001 (the check-level hole lets the element escape typed as GC; the C tier then reads freed bytes). ASan confirmed `heap-use-after-free` at `runtime.c:2430` in `bel_list_get`, freed at `runtime.c:279` via `runtime.c:301`.

### Verdict: DEFENSE-HELD (documented limit) with an exploitable path
The asymmetry itself (bounds in release, liveness debug-only) is a documented design decision (D-M-8) and is not, by itself, a crack — allocations are refused. But the **element-read path has no liveness guard in any build**, which combined with the checker's element-read hole (P7-A2-001) yields a real release-mode UAF. The crack is reported under P7-A2-001.

### Severity: High (via P7-A2-001)
Smallest repair: see P7-A2-001 (checker tags element reads; C tier adds liveness check on element reads).

---

## Hygiene note
A temporary probe file `check/zz_probe_test.go` was created and removed during this slot. `git status --short` at completion shows only this findings file as a new artifact; no tracked files were modified, no commits or pushes were made. All fixtures and binaries live in `/tmp/opencode/p7a2/` (off-repo). No servers were running; none were started.
