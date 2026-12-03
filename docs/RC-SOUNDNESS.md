# RC soundness (C2-1: the analyzer and the emission)

> **C2-1 proves linearity for one body at a time over aggregates that same body
> constructs. Everything it cannot prove is classified COUNT: the count word is
> left untouched and no drop is emitted.**

This document is the written soundness argument for the reference-count
mechanism landed at C2-1 (design §3.4 and §4.3). It maps the design's four
obligations to the exact mechanisms that discharge them, and it states the
counted/unproven boundary so a later milestone cannot widen the proof by
accident.

The code is three pieces: `backend/rc.go` (the per-body analyzer and the
whole-program summaries), `backend/emit.go` (the dup/drop emission), and
`backend/runtime/runtime.c` (`bel_rc_dup`, `bel_rc_drop`, `bel_rc_primary`, and
the shallow-drop contents walk). The differential suite is byte-identical with
and without the mechanism: `bel_rc_dup` and `bel_rc_drop` charge no fuel, print
nothing, and by default (`BEL_RC_FREE` unset) release no payload bytes. The
mechanism is invisible to observable program behavior; only the count word and
the debug ledger move.

## The counted unit

`bel_rc_primary(v)` names the one header-bearing block a value owns: an
aggregate's `fields` / `items` / `keys` / `values` array. The header
(`bel_rc_hdr`) is prepended by `bel_agg_alloc` **only when the arena is NULL**
(the RC tier). A region allocation is bump-allocated headerless and is never
counted; its lifetime is wholesale (`bel_arena_free`). Scalars, strings, atoms,
capabilities, principals, and the runtime's headerless projections have no
counted block and are never touched (`bel_rc_primary` returns `NULL`).

The count word lives on the **block**, never in the `bel_val` descriptor: a
descriptor is copied by value, and a copied counter counts nothing. This is why
`bel_rc_dup`/`bel_rc_drop` take the value, resolve its primary block, and only
then touch the word.

## The four obligations (§4.3) and the mechanism that discharges each

### 1. No use after free — drop only after the last use

A drop is emitted only after the **last use in the body**, and only when every
use was a *consuming* use (a read that stores nothing: binary/unary operand,
interpolation hole, field read, dead expression). An escaping use — call
argument or receiver, constructor operand, list/map element, alias, loop
source, branch body, or the returned result — sets the binding's `Escape` flag
and the binding is classified COUNT: no drop is emitted at all. Because the drop
is placed after the last classified use and escaping uses suppress the drop,
there is no later read of a freed block.

Emission: `fnEmitter.emitRCDrops` emits `(void)bel_rc_drop(<local>);` after the
top-level statement the analyzer named. Drops are never emitted inside a branch
or a loop.

### 2. No double free — one drop per binding, one site

`RCBody.Drops` maps a top-level statement index to binding names. A binding is
appended at exactly one index: its own definition (dead binding) or the
statement of its last use. Branch, loop, and result positions are escaped before
they can contribute a second site, so a nested `drop` cannot alias the
top-level one. There is no path that emits two drops for the same tracked
binding.

Emission: each drop site is visited once, in statement order, and looks the name
up in the current environment, so it lowers to the same C local the uses read.

### 3. No leak of a proven block — dead and last-use reclamation

- A tracked binding with **zero uses** is dropped immediately after its defining
  statement (`Drops[def]`), so a constructed-but-dead aggregate is reclaimed at
  its death point.
- A **linear** binding is dropped after the statement of its last use.
- A binding used at more than one consuming site is "shared": every use but the
  last carries a `bel_rc_dup`, and the single drop follows the last use.

C2-1's drop is **shallow**: `bel_rc_drop_contents` frees only the aggregate array
allocated through `bel_agg_alloc(NULL, …)`. Field names, type/case names, string
buffers, and `bel_val` child nodes are headerless and immortal in C2-1. A proven
block is therefore *not* fully leaked — its counted array is reclaimed — while
its payloads remain until C2-3's reuse refines the payloads. This is a stated
boundary, not an oversight.

### 4. No count without ownership — track only what the body minted

Only the five aggregate constructors mint a counted block and are tracked:
`bel_record`, `bel_record_with`, `bel_enum`, `bel_list`, `bel_map`. The analyzer
tracks exactly the `let` bindings whose initializer is one of those
constructions (record construction, `Type.case(...)`, a dotted nullary case, a
list/map literal, a record update, or a comprehension), in the same body, with
no region arena. Everything else is COUNT: scalars, strings, capabilities,
region values, parameters, call results, aliases, and shadowed names.

`bel_rc_dup` is the only increment and `bel_rc_drop` the only decrement; both are
emitted only for a value the analyzer proved is RC-managed, so neither probes a
region block or a runtime scratch buffer. Under `BEL_RC_DEBUG` the header magic
is checked as a compiler-bug belt, not a program-bug probe.

## The counted/unproven boundary

**Counted (proven).** A top-level `let` in the current body whose initializer is
a fresh RC-tier aggregate:
record construction, `Type.case(...)`, a dotted nullary enum case, list literal,
map literal, record update, or comprehension — with no region arena — and whose
every use in the body is a consuming read.

**Unproven (COUNT).** The analyzer leaves the count word untouched and emits no
drop for:

- parameters (borrowed; owned by the caller);
- call results (fresh-or-borrowed until C2-2's interprocedural step);
- aliases (`let y = a`): ownership is shared with the new name, so the original
  escapes and the count path follows the alias;
- any binding used in a call argument or receiver, constructor operand, list or
  map element, interpolation that stores, loop source/bound, branch body, or the
  returned result;
- any binding named by a condition verb (name matching is the only sound join
  for a symbol-string argument);
- shadowed names, region/arena values, and every scalar/string/capability.

**Emitted primitives.** The body emits only `bel_rc_dup` (at the shared prefix of
a proven binding) and `bel_rc_drop` (at the proven last-use or definition site).
`bel_rc_reuse` is reserved for C2-3 and is a no-op here. None of the three
charges a tick: fuel is a deterministic program budget, not an allocation meter,
so the E_FUEL boundary cannot move between tiers.

## The whole-program summary boundary

`AnalyzeRC` also emits per-function facts that C2-1 does not yet consume:

- **Parameters are borrowed.** A callee never drops a parameter; the caller
  keeps ownership.
- **A result is fresh-or-borrowed.** A body may construct a fresh aggregate and
  return it, but a caller may not assume ownership; `ResultFresh` is true only
  when the returned expression is a fresh construction, and even then C2-1 does
  not emit a caller-side drop.

These summaries are the seam C2-2's parallel interprocedural step consumes. C2-1
proves only the per-body part; the summary facts are printed so the boundary is
explicit and the next step cannot silently widen the proof.

## What is deliberately not proved here

- **Interprocedural ownership** (C2-2): callers do not drop returned or
  callee-owned values.
- **Payload reclamation** (C2-3): drops are shallow; nested payloads remain
  immortal in C2-1.
- **Armed free** (C2-2 prerequisite): `BEL_RC_FREE` is compiled and tested but
  off by default; the two-pool fixes are the ratified prerequisite for turning
  it on.
- **Region values** stay wholesale: RC never touches a region-owned block.
