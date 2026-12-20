# Current

The living block — today's state, written from the session's reality, not from memory.

This block is the **start-here** block for any lane that wants to know where the project stands *right now*. It is the one block that changes at arc boundaries rather than with area work: it is rewritten at each arc start/end by the orchestrator, and is deliberately short-lived prose. Everything else in the index is durable; this page is the snapshot.

## The state today (2026-12-20)

- **The language is public.** v0.1.0 is tagged and released at belay-lang.dev; the repo is `github.com/dfgoodfellow2/belay-lang` (flipped public 2026-12-19). The corpus is green at **161/161 pinned verdicts**.
- **THE GO was declared 2026-12-19.** The owner's milestone declaration under the three-decision rule: the falsification statement is public on the site, the verdict-diff gate exists and is green, the corpus green, the identity-audit armed on the public repo, the site live, v0.1.0 tagged, the release workflow building. The adoption measurement starts now — the scoreboard is the monthly onboarding test.
- **The current arc is the Postgres pack chain.** The engine-set opening (increment 1) is **landed** (`057ca67`): `knownDBEngines` gains `go.postgres` in `check/check.go` (an unknown engine is refused naming the closed set), and `interp/dbcore.go` gains `dbEngineDialects` + `dbEngineChildren` + the honest not-built refusal at the child seam, with the `sqliteStore` → `dbForeignStore` rename. The chain is increments 1–7 per `.redteam/design-sqlite-postgres-spec.md`, strictly ordered, only increment 7 parallel-safe — increment 2 (the enabling refactor) is next.

## Standing loops armed

- **verdict-diff** — the pinned corpus runs on every push, every PR, and a nightly cron (`.github/workflows/verdict-diff.yml`); any verdict change fails loudly.
- **scrub-gate** — `scripts/scrub-scan.sh` (the identity scrub) green on the public tree (`.github/workflows/scrub-gate.yml`).
- **identity-audit** — the full-history identity sweep (`.github/workflows/identity-audit.yml`), red-today in the private repo, green after the flip.
- **the monthly onboarding test** — the falsifiable-thesis measurement. Test #1 (3/5) and test #2 (**4/5**, the first public-surface reading, archived 2026-12-20 at `.redteam/onboarding-2026-12-20.md`) are done; the scoreboard is monthly.

## The open queue

- **PG chain increments 2–7** — the enabling refactor (2), the dialect split (3), the RowStore parity harness (4), the `belay/postgres` pack manifest + three pins (5), the DSN/secrets provisioning (6), and the end-to-end green (7).
- **The htmx pack content** — the htmx door (`Hx` fragment + `String.html()` + `Tainted<String>`) is shipped and corpus-pinned; the pack *content* that ships it as a first-party pack is the follow-on.
- **The C-parity arc** — the pass-13 C-backend triad (net outside confinement, the coarse `"."` scratch grant, the `monoTypeIdent` collision) is the open backend debt.
- **The doc tails** — the onboarding-test #2 top-3 blockers are documentation-side: the GRAMMAR insert regression (now corrected), the write-surface discoverability (`E_WORLD` naming `DbCapability` + `Principal<R, Write>`), and the `+`/`++` operator split teaching.

**Maintained by:** the orchestrator — updated at each arc start/end, never by an area lane's routine work.
