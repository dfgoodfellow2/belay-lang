# The C-vs-interpreter capability audit

**The C-vs-interpreter capability audit at v0.1.3+I1 (`e5abc42`), 2026-12-23 — the design basis for the C-parity arc (sequenced after the records-indexer); re-verify citations at design time.**

## Process note

Audited at audit HEAD moving `d6fca46` → `e5abc42` (the tenancy RFC resolves, then
the build plan lands, then I1 — the multi-table wire — lands mid-audit; the
audit's product-code observations therefore reflect `e5abc42`'s tree). Two
evidence caveats, stated up front:

1. **The RFC's §6–§7 were absent at audit HEAD.** The multi-table wire design
   (`design-tenancy-kinds.md` §6) and the increment chain (§7) landed after the
   audit's read of the tree; every statement below about multi-table behavior
   reflects the pre-I1 tree plus the I1 diff, not a separate re-read.
2. **The stale differential skip text.** `backend/differential_test.go:465`
   (`TestScratchDBParity`) still carries a skip whose prose names M36a — the
   skip is stale relative to the identity landing and is an audit finding in
   itself, not evidence about ScratchDB parity. See (b).

## Discovered cores

| # | core | where it lives | one-line statement |
|---|------|----------------|--------------------|
| 1 | the six-world parity harness | `backend/parity_test.go` | the same capability world driven through both doors, six worlds hard-asserting (zero skips remain from the closed C-parity arc) |
| 2 | the differential harness | `backend/differential_test.go` | 28 single-file + multi-file fixtures, two seeds, byte-identical stdout |
| 3 | the monomorph emitter | `backend/` (EmitProgram) | value model, RNG stream, records, generics, collections lowered deterministically |
| 4 | the compiled serve runtime | `backend/runtime/*.c` | Landlock confinement, the D-RESP mapper, the Hx channel, the net half |
| 5 | the scratch generator | `bel_rt` splitmix64 rows | the compiled ScratchDb row stream matches the interpreter's for the same seed |
| 6 | the C db absence | `backend/channels.go:169` | the C backend skips `ScopeDecl` and speaks no dbproto — the audit's single root |

## (a) The six-world harness coverage

| world | the operation sequence | the observable it pins | the honest limit |
|---|---|---|---|
| fs-sandbox | read inside the granted subtree; read outside | confine rc=0; inside ok; outside EACCES (13) | path-check only where the kernel cannot confine (the skip note at `parity_test.go:440`) |
| fs-real | read inside a declared root; read outside | interpreter: inside ok, outside EACCES; compiled: the honest E_BUILD refusal | the compiled door refuses the build — fs-real serving is a later chain link, not pinned |
| scratch | write + read-back in `.belay-scratch`; read cwd | write ok, readback parity; cwd read EACCES | covers the scratch subtree only, not the ScratchDb row surface |
| secrets | read a planted `.belay-secrets` after confinement | refused in both tiers — never readable | the store's *use* (secrets.NAME) is not a harness world |
| network | bind the granted port; bind a second port | the ABI>=4 bind-port pin holds in BOTH tiers (C-P2-1 closed); egress is the shared residual | net capability (dial/connect) is not a harness world |
| response | drive Result.ok / Reply.* / Hx.* routes | canonical wire byte-identical (Hx cells hard-assert since increment 3b) | PUT/DELETE routes work in the interpreter but have no parity cell |

**What `parity_test` does not cover** (the gap list this audit's matrix exists to
replace): db (ScratchDB and the foreign child), `secrets.NAME` reads, fs-real
*serving*, net *capability* (the dial half), foreigns, runloops, channels/tasks,
telemetry, packs, and the auth-core surface (claims/MAC/scope belts).

## (b) The differential exclusions

| exclusion | status |
|---|---|
| `TestScratchDBParity` skip (`differential_test.go:465`) | **stale text** — the prose names M36a ("the C backend refuses a Principal"); the identity landing postdates it and `identity_entry.belay`/`principal_role.belay` run in the differential. The skip is a finding: either the row-generator parity claim is testable again (un-skip with a fresh reason) or the test is dead and should be deleted at design time |
| `full_gym.belay` | on disk, unreferenced by `differentialFixtures` |
| `value_position_verbs.belay` | on disk, unreferenced |
| `render_shapes.belay` | on disk, unreferenced |
| `strings_m17.belay` | on disk, unreferenced |
| `arithmetic_branches.belay` | on disk, unreferenced |
| `functions_and_lists.belay` | on disk, unreferenced |

Six unreferenced fixtures total (`identity_foreign.belay` is referenced — by
`TestDifferentialForeign`, not the main matrix). At design time: either wire
them in (if they pass, they were free coverage) or delete them (an unreferenced
fixture is a lie about coverage).

## (c) THE MATRIX

### Core language — all at parity

- **15 declarations** — fn, record, enum, law, contract line, runloop declaration
  set, route, scope, world, foreign, pack, trait/impl surfaces: lowered, checked,
  differential-pinned.
- **Types/expressions, the 4-tag value model** (nil/bool/int/float + strings,
  records, enums, Result), **bounded loops**, **when/dispatch**, **taint**
  (the checker's sinks are tier-independent), **Result**, **generics**
  (monomorphized, the name-collision fix landed), **collections** (the
  collection family): all at parity.
- **Option**: absent in both tiers — an absent thing is not a gap.

### Identity

| surface | C status | size |
|---|---|---|
| Principal mint/bind | ✓ parity (the differential's `principal_role.belay`, `identity_entry.belay`) | — |
| verify | ✓ with a note: the compiled verify is a **const-time strcmp** family (deliberate, documented) — behavior-equal, implementation-different | note |
| login/logout/principal/csrf/revoke | ✓ parity | — |
| identity.bind | ❌ | trivial/mechanical |
| production auth-core | ❌ | moderate |
| attested tier | ❌ | arc-shaped |

### Routes/serve — all ✓, one cell missing

The full serve surface is at parity, **including the Landlock confinement**
(the compiled ruleset mirrors the interpreter's). PUT/DELETE routes **work** in
both tiers but have **no parity cell** — the harness's response world drives
Result.ok/Reply.*/Hx.* only.

### Data/db

| surface | status | size |
|---|---|---|
| ScratchDB fixed-10 | ⚠️ | moderate (the generator parity is claimed by core 5; the stale skip text is the only direct pin and it is stale) |
| raw row/count/rows | ✓ | — |
| scoped family (`where`-shaped reads over a role scope) | ❌ | large |
| aggregates | ❌ | large |
| dbproto client | ❌ | **arc-shaped — the root** |
| app-owned tables | ❌ | large |
| multi-table | ❌ in both tiers pre-I1; I1 (`e5abc42`) fixes the interpreter + both children — **C unaffected** (the C backend speaks no dbproto) | the C half lands in the C-parity arc |
| sealing | ❌ | large |
| Secret fields | ❌ | large |
| tenancy-kind derivation | ❌ | large |

### Secrets store

❌ large — the interpreter's sealed store, era discrimination, and the
anti-oracle have no compiled counterpart. The **build refusal parity** ✓ (the
compiled tier refuses honestly where the interpreter would seal).

### Net

Small — the mapped `go.net` surface only; the residual (egress) is shared with
the interpreter and stated as such in the harness.

### Runloop/telemetry/tracepin/packs/foreign

- **telemetry**: ❌ small/mechanical (the trace channel has no C emitter).
- runloop, tracepin, packs, foreign: ✓ or not-applicable (none).

## (d) Independent gaps vs the DEPENDENT spine

**Independent** (landable in any order, small-to-moderate each):

- `identity.bind` — trivial/mechanical.
- **the time family** — `bel_kind_methods` lacks `time`; the compiled tier's
  method table needs the time verbs the interpreter has.
- telemetry — small/mechanical.
- const-time verify — a note, not a gap; document or leave.
- PUT/DELETE parity cells — harness work, cheap.
- the net nuance — the egress residual statement, documentation-shaped.

**The DEPENDENT spine** (each link needs the one above it):

```
dbproto client (the ROOT — a C client that speaks the wire: handshake,
  OpDeclare, the CRUD ops, MAC'd v3 claims)
        ↓
declare/selector (the registry + the per-table row materialization)
        ↓
scoped verbs + aggregates (the where-shaped reads over the role's kind)
        ↓
sealing (per-table blob AAD, the key discipline)
        ↓
Secret fields (the Secret value tag in the C value model)
        ↓
attested tier (the attestation over the whole surface)
```

Two branches off the spine, not on it:

- **secrets-store parity** shares the *Secret value model* link (the C value
  tag) but not the dbproto client.
- **multi-table + the kind clause** branch off the declare/selector link: the
  C backend's declare registry must hold N tables (the wire already carries
  N declares since I1), and the kind clause is **AST-only in C** until the C
  db scope exists.

## (e) THE SIZING

~**10–14 increments / ~5,000–9,000 LOC** (the upper bound is the *planning*
figure, not a promise — the storage §7.9 lesson: every increment ran 3–6× the
LOC estimate because the pins are the budget).

| block | lanes | LOC |
|---|---|---|
| harness extension | 1 | 300–600 |
| identity quick gaps | 1 | 150–350 |
| dbproto client | 2–3 | 900–1,800 |
| scoped surface | 2 | 800–1,600 |
| sealing + Secret | 2 | 700–1,400 |
| secrets store | 1–2 | 500–1,100 |
| attested + auth-core | 1–2 | 500–1,000 |
| real-fs | 1 | 300–600 |
| channels/tasks (optional) | 2–3 | 1,200–2,500 |
| kind/multi-table carry | 1–2 | 300–700 |

Excluding channels/tasks: ~**8–11 increments / 3,500–6,500 LOC**.

## (f) What the newly designed surfaces add

- **The kind clause** (`design-tenancy-kinds.md` §8.2): AST-only in C — the C
  backend skips `ScopeDecl`, so I2 adds zero C work. Once the C db scope
  exists (the spine's selector link), the declared kind reaches the claim the
  same way the interpreter's does: **+100–300 LOC**.
- **Multi-table** (I1's wire): the C declare registry holds N tables —
  **+200–500 LOC** over the single-table registry the client link needs anyway.
- **Sealing/Secret**: the **Secret value tag** — a new tag in the C value
  model with the wrap/no-echo discipline — is the largest dependent block.
- **`Notes.scoped(p)`**: a new *handle receiver* to lower — the C backend has
  no handle-receiver shape today; the scoped-surface lane designs it.

## The net conclusion

**The db client is the single root.** The scoped family, aggregates, sealing,
Secret fields, and the attested tier all hang off the dbproto client; the
secrets store shares the Secret value model; the kind clause and multi-table
branch off the declare/selector link. The independent gaps (identity.bind, the
time family, telemetry, the harness cells) are the cheap on-ramp and can land
before or alongside the spine without ordering constraints.

## Vault alignment

This audit is the repo-committed twin of the vault's C-parity arc thread
(`personal/projects/belay/`); the lead's report rides the orchestrator's
session record. Per the three-homes rule the committed `.redteam/` copy is the
citable one; re-verify all line-number citations at design time — the tree
moves under them.
