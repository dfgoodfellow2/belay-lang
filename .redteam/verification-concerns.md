# Verification concerns — surfaced by the first consumer (the records-indexer)

> **Status:** recorded 2026-12-24; verification-quality concerns, NOT blockers —
> none gates the indexer's v1. Source: the indexer's first working session
> against the record-surface surface (bulk, nullable, keyed mutation —
> [design-record-surface.md](design-record-surface.md)). The four, in the
> reporter's priority order. Complements the open-questions tail of
> [findings-language-surface-limits-2026-12-24.md](findings-language-surface-limits-2026-12-24.md)
> (V-2 already appears there as open question 1; this file is the consumer's own
> record, not a duplicate-lane finding).

## V-1. The rows_since tier-parity smell — THE SHARP ONE

A **same-program-different-result divergence the current parity net provably
cannot see**: `rows_since` is a time-window query whose results depend on *when*
it evaluates relative to other requests' writes — under concurrent serving, two
observations of the same program state can legally differ, and the parity net
(the corpus, the differential tests, the serial-vs-concurrent pin) cannot catch
a divergence that is *legal by the time semantics*.

Crack-shaped because the program-identity property's proof (the concurrency
arc's harness — [design-concurrency.md](design-concurrency.md) §4) asserts
per-request responses identical *given the same db state* — but the db state a
concurrent request observes is schedule-dependent, and `rows_since` reads the
clock.

**Nature:** not a bug — a semantic boundary the honest-limits docs should name,
and the program-identity property's statement should carve out explicitly
("per-request determinism given its db interactions" already implies it, but the
carve-out should be explicit and pinned).

**Owner decision deferred:** name the boundary in the docs now, or design the
deterministic-observation mode later.

**RESOLVED (owner, 2026-12-24): OPTION B — make it testable anyway.** The
deterministic-interleaving pin: the concurrency harness's admission FIFO already
owns the order (no production hook — `rt.admissionNext` is the witness), so run
the same σ twice and assert identical `rows_since` results *given the identical
admission order*. The goroutine lottery stops mattering because the harness
doesn't use it. The boundary itself gets NAMED in the honest-limits docs
(time-window queries are schedule-observable) AND pinned. The deeper
snapshot-semantics option — a request's `rows_since` sees exactly the writes
admitted before it — is recorded as the design fork, deferred until a customer
needs deterministic time-window reads.

## V-2. The db-equality definition

The observation half of the rebuild idiom (INDEX-DON'T-REPLACE: the same vault
produces the same db content — but *equal how*?). Byte-equality of the fields
blob? Semantic equality of the records? The definition is load-bearing for the
indexer's rebuild-compare and unwritten.

**Likely the next design note** (the reporter's assessment).

**RESOLVED (owner, 2026-12-24): SEMANTIC EQUALITY.** The natural-key →
fields-content mapping, order-insensitive; ids are treated as
derived-and-non-comparable (deterministic for the same ingest, unstable across
ingest-order changes). Byte-equality is excluded outright — the sealing nonces
are fresh per write, so identical content under sealing is impossible, full
stop. The honest statement is: *the same vault produces the same RECORDS.*

## V-3. The measured rebuild economics

Now cheap to measure with the bulk surface (the chunked transaction landed —
[design-record-surface.md](design-record-surface.md) §2) — the rebuild's actual
cost at vault scale is unmeasured. Not a design item; a **measurement task** with
the bulk surface as the instrument.

**RESOLVED (owner, 2026-12-24): DO IT.** The bulk surface (the chunked
transaction, [design-record-surface.md](design-record-surface.md) §2) is the
instrument: a benchmark run, and a number in the docs.

## V-4. F-3 replay economics

The runloop's replay cost under the concurrency arc's trace/admission-order
semantics ([design-concurrency.md](design-concurrency.md) §4.3–§4.4) — same
class as V-3: **measurement, not design**.

**RESOLVED (owner, 2026-12-24): DO IT.** Same class — measure the replay cost
under the admission-order trace semantics
([design-concurrency.md](design-concurrency.md) §4.3–§4.4).

## Cross-refs

- **Program-identity property:** `.redteam/design-concurrency.md` §4
  (§4.1 statement, §4.3 the environment-stream carve-outs, §4.4 the pin).
- **Rebuild idiom:** the records-indexer seed (the vault's
  `projects/agent-records-indexer/README.md`; the indexer is a separate repo —
  see `.redteam/design-tenancy-kinds.md` §3 for the first-customer framing).
- **Bulk surface:** `.redteam/design-record-surface.md` §2.
