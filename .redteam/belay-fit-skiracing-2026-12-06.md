# Belay Fit Report: SkiRacing-scoring (2026-12-06)

**Context:** `~/Projects/Work/SkiRacing-scoring` — a Google Apps Script (V8) system for
youth ski-race season scoring: weekly race sheets (`MS_wk1`…`MS_wk6`) folded into season
points with configurable drop rules (`4:1,6:3`), LMS/UMS/HS standings, a public leaderboard
web app served via `doGet`, coach squad-order editing scoped by email→team assignment, bib
inventory, and race lineups. Google Sheets is the system of record; Script Properties holds
coach auth lists and compressed JSON snapshots (a `History` sheet is an append-only log of
gzip+base64 result sets). Assessment basis: full read of `code.js` (1400+ lines) and
`appsscript.json`, plus the Belay skill/docs card and the local serve-tier source
(`backend/serve_test.go`, `backend/runtime/serve.c`, README T-2/T-3 tables). Static analysis;
no Belay prototype was built.

## Current truth (disk, not docs)

- Data lives entirely in Google Sheets (`Master`, `Teams`, weekly race sheets, `History`,
  `Squad Change History`); identity rides on Google sessions
  (`Session.getActiveUser().getEmail()`), with `authorizedCoaches`/`coachTeams` JSON in
  Script Properties and hand-rolled permission checks at each write site.
- The scoring core is a hand-rolled fold: read sheets → `Racers` class → `sortRaceData` by
  age group → `calculateRaceData`/`addRanking` → JSON → gzip → base64 → Script Properties +
  `History` append. Error handling swallows failures at every step
  (`Logger.log("Error...")` then continue).
- Authz model: coach may edit squad order only for `getCoachTeam(email)`'s team; the check
  `coachTeam !== teamName` is repeated inline in `saveSquadConfiguration` and
  `saveSquadOrder`.
- Web app: `ANYONE_ANONYMOUS` deployment, HTML-template composition in `doGet`, no CSRF
  model beyond Google's.

## Fit — what maps natively

1. **Scoring is the spine pattern almost verbatim.** `ResultPosted(week, racer, time)`
   events, state = season points, one pure transition per event, drop rules and tie-breaks
   as laws. The `History` sheet is already an append-only event log; a pinned runloop with
   `ensures` would make the silent-drift class (a changed drop rule quietly altering
   standings — the actual nightmare scenario for protestable results) a CI failure, and
   protests resolve by replaying the log with the committed pin.
2. **Coach scoping is a genuine structural fix.** `scope Team(id) for Coach` +
   `db.scoped(p)` replaces every inline `coachTeam !== teamName` check; the cross-team
   write bug class becomes unrepresentable, exactly as the HexaInsight report found for
   its unscoped queries and IDOR.
3. **Public leaderboard reads** map to `public` GET routes over `DbRead`; the serve tier's
   hardened listener (picohttpparser, Monocypher session MACs, Landlock after `bind`,
   `nosniff` on every response) is a strong default for an anonymous public read surface.
4. **htmx's default form-encoded POSTs** land exactly on Belay's supported form-route
   shape, so coach writes (squad order) fit the route model without the (uncompiled)
   JSON `body` binder.

## Weaknesses — where the language is thin against this codebase

1. **Google Sheets as system of record is the decisive mismatch.** Belay's data tier is
   sqlite scoped views; there is no Sheets client, no OAuth token machinery, and the `net`
   foreign is deliberately narrow (host allow-list, capped responses, no header map). Using
   Belay honestly requires migrating Master/week sheets into sqlite and making the program
   the system of record (coaches enter results in the app, not Sheets). A "keep Sheets,
   replace the script with a process that calls the Sheets API" shape is a poor fit — the
   truth lives outside the system the language verifies.
2. **No HTML response tier.** Verified against the serve source: headers are derived, not
   chosen — `application/json` for declared-body/`Reply` routes, `text/plain` for form-route
   200s, none on 204; there is no `text/html` capability anywhere in the serve tier. htmx is
   a swap-HTML-over-the-wire library, so the intended frontend pairing (htmx) hits this
   seam directly; building fragments as hand-concatenated strings fights the `Tainted<String>`
   taint model (no HTML-aware escape verb exists yet — it is a named future in
   `docs/FRONTEND.md`).
3. **Identity interop.** Coach identity is Google's today (`Session.getActiveUser()`); Belay
   means minting and delivering passwords or device secrets to a few dozen volunteer
   coaches, with no OAuth→`Principal` bridge documented (same blocker as HexaInsight §11).
4. **Admin UX regression.** The Sheets custom menu is the admin interface (drop rules,
   coach management, bib inventory, start dates); a standalone backend needs its own admin
   UI for all of it.
5. **Ecosystem maturity.** Week numbering/timezones (`America/New_York`), DOB/date parsing,
   CSV import are all hand-rolled or missing; no compiled-tier JSON body binder (`E_BUILD`),
   so `public_write` routes with bodies stay interpreter-only.
6. **Scale is not the reason to choose it.** Hundreds of racers, weekly updates — any stack
   suffices; the honest case for Belay here is correctness (pinned replay) and scoped
   writes, not throughput.

## Verdict

**Conditional fit: strong for the scoring core, only if the program becomes the system of
record.** If the rewrite means owning the data (sqlite instead of Sheets, real routes
instead of `doGet`, real auth instead of Google sessions), Belay fits the domain unusually
well — event log folded into deterministic rankings with per-team scoped writes is the
spine pattern plus scoped CRUD. If the intent is to keep Google Sheets and merely replace
the script, Belay is the wrong tool. Pragmatic middle path: keep the Apps Script
deployment and build the scoring engine as a Belay spine ingesting exported race CSVs,
getting pinned replay-safe scoring without rewriting the Google-integrated surface.

## Cross-project gap synthesis (SkiRacing + HexaInsight + docs/FRONTEND.md)

The gap taxonomy below synthesizes this report, `belay-fit-hexainsight-2026-12-06.md`, and
`docs/FRONTEND.md` into a single fit map for widening adoption.

**Sweet-spot profile (where Belay wins structurally):** deterministic event-log domains
(scoring, spaced repetition); per-principal scoped CRUD over one row set; request/response
JSON APIs with form-encoded writes; security-first small deployments.

**Tier 1 — structural gaps that block whole classes of app (kernel/design work):**

1. Relational query expressiveness: no `WHERE` by field, no `ORDER BY`, no `LIMIT/OFFSET`,
   no joins, no `GROUP BY`/windows, no lookup-by-name. Every pack verb covering this is
   unchecked foreign code — "a scoped ORM with a Belay facade."
2. Interactive/stateful transport: no websockets, connection state, or JS hooks; LiveView-
   class interactivity has no clean REST seam to split on.
3. Identity interop: no OAuth/OIDC/JWT → sealed `Principal` bridge; blocks nearly every
   real adoption (both fit reports name it).
4. Pins are CI-only: `serve` never loads a pin, so drift detection does not cover the
   production state it exists to protect.

**Tier 2 — packable/stdlib gaps (bounded, safe; two already named in FRONTEND.md):**
HTML fragment pack (an `html` escape verb that consumes taint — makes XSS structurally
impossible; unlocks the htmx/server-driven-UI class); `belay surface --ts` client codegen
(groundwork exists); net header map/per-call overrides/async; regex; uploads/multipart;
compiled-tier JSON body binder; arbitrary time predicates (`rows_since` is a fixed 90-day
lookback); Postgres pack.

**Tier 3 — model-level frictions (workaroundable, but they cost):** no `Option/Maybe`
(absence as lossy sentinels); records fixed at declaration (user-defined keys untypable);
no cross-principal sharing primitive (a sharing verb would bypass the scope guarantee —
needs a designed primitive); no bitwise/RNG (by design; inject randomness as event
payloads, migrate bitmasks to `Set<T>`); collection loops are effect-only (value-producing
folds beyond the five aggregates stay in SQL or a foreign).

**Tier 4 — deliberate non-goals (do not build):** frontend language, template engine,
client runtime, concurrency, mutability. These are the trust story, not omissions.

**Widening priority (biggest unlock per effort):**

1. OIDC/OAuth → `Principal` bridge (bounded problem; unblocks nearly every real adoption).
2. HTML fragment pack (already designed on paper; converts "good API backend" into "good
   server-driven-UI backend").
3. Parameterized scoped queries — the widest gap and the hardest to do without eroding the
   checking story; the honest design space is a *checked query DSL* over declared indexes
   (filter/sort/limit as typed verbs with check-time contracts), not SQL strings.
4. `surface --ts` (trivial given the extractable route surface).
5. Serve-tier pin awareness (a `--verify-pin` mode or periodic digest check closes the
   production-drift hole).

**Meta-observation (load-bearing constraint on the roadmap):** every gap-closure must be
evaluated against the line "does this add *checked surface* or *foreign verbs*?" Checked
surface (HTML escape, query DSL, typed-token identity bridge) compounds the value
proposition; foreign verbs quietly dissolve it.

## Reconciled truth

No historical-vs-live conflict: the SkiRacing repo is sole Current Truth for its own
assessment; the serve-tier response model was verified against
`backend/serve_test.go`, `backend/runtime/serve.c`, and README T-2/T-3 rather than docs
alone. Static analysis only; no Belay program was checked or run, and no files in the
SkiRacing repo were modified.
