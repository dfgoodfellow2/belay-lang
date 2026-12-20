# Current

The living block — today's state, written from the session's reality, not from memory.

This block is the **start-here** block for any lane that wants to know where the project stands *right now*. It is the one block that changes at arc boundaries rather than with area work: it is rewritten at each arc start/end by the orchestrator, and is deliberately short-lived prose. Everything else in the index is durable; this page is the snapshot.

## The state today (2026-12-20)

- **The language is public.** v0.1.0 is tagged and released at belay-lang.dev; the repo is `github.com/dfgoodfellow2/belay-lang` (flipped public 2026-12-19). The corpus is green at **163/163 pinned verdicts**.
- **THE GO was declared 2026-12-19.** The owner's milestone declaration under the three-decision rule: the falsification statement is public on the site, the verdict-diff gate exists and is green, the corpus green, the identity-audit armed on the public repo, the site live, v0.1.0 tagged, the release workflow building. The adoption measurement starts now — the scoreboard is the monthly onboarding test.
- **The Postgres pack landed — the chain 1–7 complete.** The pack-ization chain (`.redteam/design-sqlite-postgres-spec.md`) is done: 1 the engine set + the `dbForeignStore` rename (`057ca67`), 2 the shared wire extracted to `internal/dbproto` (`9c4010d`), 3a/3b/3c the `belay-db-pg` child with the bounded pool (`4d9b17b`/`80c3771`/`dce83ca`), 4 the DSN secrets wiring — `postgres.dsn` unlocked at the doors, delivered as spawn env, never argv or the wire (`cefe729`), 5 the `belay/postgres` engine pack + the three-pin story (`22e3cd4`), 6 the parity matrix live-verified 9/9 on the local server — the same request sequence against both children, byte-identical wire (`232388c`), 7 the docs + the two corpus pins (this commit: GRAMMAR's engine story, DEPLOY's deployment section, the agent blocks, and `pg_engine_declared/` (check-green under the audit grant) + `pg_dsn_missing_refusal/` (the honest `E_SECRET_MISSING` at the run door)). The projection and the tag decision return to the owner; true concurrency is the unstarted future arc.

## Standing loops armed

- **verdict-diff** — the pinned corpus runs on every push, every PR, and a nightly cron (`.github/workflows/verdict-diff.yml`); any verdict change fails loudly.
- **scrub-gate** — `scripts/scrub-scan.sh` (the identity scrub) green on the public tree (`.github/workflows/scrub-gate.yml`).
- **identity-audit** — the full-history identity sweep (`.github/workflows/identity-audit.yml`), red-today in the private repo, green after the flip.
- **the monthly onboarding test** — the falsifiable-thesis measurement. Test #1 (3/5) and test #2 (**4/5**, the first public-surface reading, archived 2026-12-20 at `.redteam/onboarding-2026-12-20.md`) are done; the scoreboard is monthly.

## The open queue

- **The htmx pack content** — the htmx door (`Hx` fragment + `String.html()` + `Tainted<String>`) is shipped and corpus-pinned; the pack *content* that ships it as a first-party pack is the follow-on.
- **The C-parity arc** — the pass-13 C-backend triad (net outside confinement, the coarse `"."` scratch grant, the `monoTypeIdent` collision) is the open backend debt.
- **The concurrency arc (future)** — true concurrent route serving is unstarted (serve is serialized under the shared-runtime lock); when it opens, it re-opens the pg pool sizing and delivery with it. Nothing in the landed chain pre-builds for it.
- **The doc tails** — the onboarding-test #2 top-3 blockers are documentation-side: the GRAMMAR insert regression (now corrected), the write-surface discoverability (`E_WORLD` naming `DbCapability` + `Principal<R, Write>`), and the `+`/`++` operator split teaching.

**Maintained by:** the orchestrator — updated at each arc start/end, never by an area lane's routine work.
