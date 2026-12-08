# The Report Tier (RT arc) — design note (2026-12-04)

Status: RATIFIED 2026-12-04 — two forks ruled: (D-R1) the v1 projector stays deployment-side (as the spine
design's F2/§6 ratified); (D-R2) the freshness marker is deployment-owned, with the PARITY TEST asserting
marker == pin-record digest. Ground: `.redteam/apsis-dogfood-spine-design.md` §4/§6/§10 (F2: projection-by-
refold — the projection tier re-folds the same log independently; handlers emit nothing; the loop is the
authority over the log) and `.redteam/apsis-dogfood-lessons.md` §6 (the report tier is the next dogfood
stage; E_REPLAY_DIVERGENCE is the checkpoint precondition).

**Changed since the ruling:** E_REPLAY_DIVERGENCE LANDED as language (trace-pin TP-2, 9b3dffde) — the
spine design named it "required before any checkpoint ships" when it was unimplemented. The report tier's
precondition is satisfied at language level.

## Best-in-class mapping (the field: EventSourcingDB read-model best practices, the eventsourcing
projection library, Kafka/Flink materialized-view practice)

Six properties the field works for; Belay already holds three BY CONSTRUCTION:
1. The projection is a pure deterministic fold — free (replay determinism is a language property).
2. Rebuild-from-scratch; a corrupt/stale model is discarded, never served — ratified (opinions regenerated
   on demand); the fold-side discipline is now language-enforced (divergent pin discarded).
3. Deterministic, side-effect-free logic; no external-state dependencies — structural (pure (state, event)
   handlers by form).
Still to make VISIBLE in the worked example:
4. Read models are purpose-driven products, not databases — the report is shaped by its consumer (the
   student's report), denormalized, disposable.
5. Eventual consistency with a visible marker — the projection carries ITS SOURCE POSITION (the
   tracking-record pattern): which log position + digest generated it; staleness is detectable.
6. Snapshots/checkpoints are caches; events are truth — ratified verbatim (deployment-owned).

## Increments

- **RT-1 — the projector + the parity test.** A deployment-side refold of the same spine log generates the
  report sqlite; acceptance is PROJECTION == FOLD: every report row derivable from the runloop state,
  compared against the committed pin record's state digests. The projector re-implements the spine
  transitions INDEPENDENTLY (it must not reuse the interpreter's fold — the point is that an opinion over
  the log agrees with the truth).
- **RT-2 — the freshness marker.** The generated sqlite records the log position + digest it was built
  from (sqlite metadata, not kernel surface). Staleness is detectable; regeneration is the recovery. The
  parity test asserts marker == pin-record final digest (D-R2) — wiring the two tiers' honesty together.
- **RT-3 — the report stage + the schema adapter.** Routes + DbReadCapability reading the generated
  sqlite (the report.belay/auth_core.belay shape), generated sqlite → typed rows (the queued schema
  adapter), identity boundary kept: requires live(p), the role check (a receipt is not a boundary),
  FERPA-pseudonymous ids.

## Named futures

- The Belay PROJECTOR PROGRAM — a language-side refold reusing the spine's handlers, making the parity a
  language guarantee instead of a deployment discipline. Requires the multi-loop-per-program / pack lift
  (spine design §8.2). Until then the parity test is the guard.
- Loopcore extraction — after the second real consumer exists ("extract, don't greenfield").
