# Belay Fit Report: Refactored Ski Racing Scoring (2026-12-06)

**Context:** ~/Projects/Work/Refactored-skiracing-scoring — Ruby 3.4/Sinatra + SQLite league
scoring system. CSV weekly imports → racer dedup/matching (exact NASTAR-ID → exact identity →
Jaro-Winkler fuzzy cascade, 0.9 threshold) → points recalculation (rank by fastest time,
`150 - idx`, ties share points, nil time → 0) → leaderboards/season summaries over 8 race weeks
+ finals with drop rules. API is read-only today; admin routes are a TODO (api.rb:122); no
identity/auth exists. Assessment basis: codebase read (racer_matcher.rb, points_recalculator.rb,
api.rb, db/schema.rb, ARCHITECTURE_ANALYSIS.md). No Belay prototype was built; this is a
static fit analysis, not a measured dogfood.

## Fit (what maps natively)

- **The scoring core is the spine pattern, almost verbatim.** An import is an event grammar
  (`RunRecorded`, `RaceResultCategorized`, `DnrGenerated`) folded through pure record state by a
  closed runloop. The domain is a deterministic fold over a committed log, which is exactly what
  `runloop` + `pin` + `ensures` enforce. The tie-sharing rule is a provable law rather than a code
  comment: `law ties_share_points: for a,b: fastest_time(a) == fastest_time(b) -> points(a) == points(b)`,
  plus `150 >= points >= 1` for valid runs and DNR totality. Today those invariants live only in
  `assign_points_with_ties` and the RSpec suite.
- **The time convention is already Belay-native.** Hundredths-of-seconds as Int (`45.32s = 4532`)
  is exactly how Belay wants scaled quantities; `handicap DECIMAL(5,2)` maps to `Decimal<2>` with
  exact capture. No float drift anywhere in the pipeline.
- **Taint matches the CSV threat model.** Every CSV field is attacker-adjacent (typos, malformed
  dates — `parse_date` runs a three-format rescue cascade: ISO, `m/d/y`, `m/d/Y`).
  `Tainted<String>` with explicit validation-before-write turns the existing
  `clean_string`/`validate_import` conventions into compile-time refusals.
- **The admin gap is where Belay shines.** Admin routes are unbuilt; when they arrive, the
  split-route pattern (typed `Principal<Coach>` vs `Principal<Admin>`) gives the authorization
  boundary at check time rather than as a middleware TODO. Scoped `DbScope` per team/season fits
  coach-facing reads.
- **Anti-oracle idioms map to real domain rules.** "Not found" vs "not yours" collapses to one
  `LookupError.missing`; db-owned rows cannot be fabricated — import corrections become events
  that re-fold, not ad-hoc UPDATE statements.

## Friction (seam work, not blockers)

- **Jaro-Winkler has no builtin.** The matching cascade's fuzzy tier needs an audited foreign
  (the `go.sqlite`/`go.net` pattern) or an in-language port with bounded loops. This is the single
  biggest technical gap and the gating item for any full-port ambition.
- **CSV ingestion has no native foreign.** Pre-parse to JSON outside Belay (the `Row` →
  typed-record mapping idiom works; net/JSON templates exist) or write a CSV foreign.
- **Flexible date parsing** (`%m/%d/%y` / `%m/%d/%Y` / ISO) is hand-rolled string work — tedious
  in Belay, free in Ruby.
- **JSON report shaping** (week-by-week counted/dropped breakdowns) is verbose via Row mapping
  compared to Ruby hashes. Ergonomics, not feasibility.
- **Compiled-tier seams.** No JSON body binder yet (`E_BUILD` on `body` routes). Irrelevant for
  the GET-heavy read API; relevant before building POST-heavy admin routes on `build`/`serve`.
- **Full-port cost is project-management, not language.** The Ruby codebase is Current Truth,
  ~85% aligned with the vault design (ARCHITECTURE_ANALYSIS.md, 2026-04-16). Repositories, web
  helpers, error handling — all would be re-expressed.

## Verdict

**Conceptual fit: excellent. Practical fit for a full port: moderate.** No architectural
blockers — the core maps cleanly, the edges are plumbing. The one genuine decision point is
whether the Jaro-Winkler foreign is worth building for a full port versus prototyping the
scoring spine alone.

**Recommended hybrid path:**
1. Prototype points recalculation + import fold as a Belay runloop with `pin` and laws
   (`ties_share_points`, `points_bounds`, `dnr_totality`). If the laws check green, the part of
   the system where silent scoring bugs cost trust is language-proven instead of test-proven.
2. Keep Ruby for the web surface and CSV plumbing until the spine proves out.
3. Build future admin routes in Belay from day one — typed Principals there cost the least and
   return the most, and there is no legacy to migrate.
4. Track the Jaro-Winkler foreign as a dependency decision gating any full port.

## Open questions for a measured pass

- Does the import fold survive real CSV row counts (MS_wk1..wk6 fixtures exist) inside the
  default `--fuel` and drain bounds?
- Is the `with` grant mandatory for a pure scoring loop (known dogfood friction, see
  apsis-dogfood-experience-report.md)?
- Can `Decimal<2>` handicap arithmetic stay exact through the recalculation path end to end?
