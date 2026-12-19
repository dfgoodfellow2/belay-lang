> Restored 2026-12-18 from the vault archive (the consolidation's git add -A missed this file); provenance: the third 2026-12-06 fit analysis.

# Belay Fit Report: HexaInsight (2026-12-06)

**Context:** `~/Projects/hexainsight` — Phoenix 1.7.21 / LiveView 1.0 / Elixir ~>1.14 web app for
spaced-repetition hexagonal flashcards aimed at middle/high-school students: a visual concept
canvas with drag/snap/pan/zoom, groups/tags/templates/self-relations, review and active-recall
modes with an LLM answer judge, anti-cheat analytics, RemNote Markdown import, Google OAuth +
Guardian JWT, Postgres/Ecto. Assessment basis: read-only codebase map plus the full Belay
skill/docs card. No Belay prototype was built; this is a static fit analysis, not a measured
dogfood. `obsidian findings` was unavailable in this session (shell denied); the findings ledger
was read directly.

## Current truth (disk, not docs)

- `mix.exs:35-68`: Phoenix 1.7.21, LiveView ~>1.0, Ecto 3.12 + Postgrex, Bandit, Ueberauth
  Google 0.12, Guardian 2.3, Flop 0.26, HTTPoison 1.8, Tailwind/esbuild. No job system, no
  PubSub usage; the only async work is one `Task.async` for the AI check.
- Six Ecto schemas. `Card` has ~60 columns: content (`idea`, `definition`, `custom_fields` map,
  `markdown_enabled`), hex coords (`x_pos`, `y_pos`, `q_distance`, `r_distance`), SR fields
  (`next_review_due_at`, `review_interval`, `ease_factor`, `mastery_level`, `lapses`), analytics,
  a `cheat_flags` bitmask, `integrity_score`, `forced_active_recall`, scheduling metadata and
  `is_shared`; `belongs_to` user/group/template, `many_to_many` tags, self-referential relations.
- Auth: Google OAuth via Ueberauth -> `AuthController.callback` mints a Guardian JWT, stores
  `user_id` + token in the session; LiveView authenticates via `live_session` on_mount reading
  `session["user_id"]`.
- AI: `AIChecker` POSTs JSON to `opencode.ai` (default `glm-5.3-flash`), Gemini, or legacy local
  Ollama with a 100 s timeout; verdict is `String.contains?(response, "yes")`; failures collapse
  to `false`. `potentially_vague?/2` is local regex/word-count heuristics, not a second model.
- Data-layer defects worth noting for the fit discussion: unscoped `get_card!/1`, `update_card/2,3`
  (user arg ignored), `delete_card/1`, and `CardLive.Show` loading by raw path ID — an IDOR;
  review queue silently capped at 100 cards by Flop's default limit; stats screen reads assigns
  that are never set; analytics computed in Elixir over loaded lists; no tests for AI, anti-cheat,
  import, scheduling, or scoping.

## Fit — what maps natively

1. **Review + anti-cheat is the spine pattern almost verbatim.** `calculate_next_interval`,
   `update_mastery_level`, `next_review_date`, `due?`, `calculate_anti_cheat_state` and
   `analyze_review` are pure transitions over a record. A runloop with `Graded`/`Timer`/`CheatFlag`
   events, pure handlers, an invariant, a pin and `ensures` laws would give this codebase replay
   determinism, CI drift detection and machine-checked invariants it currently lacks. The
   unimplemented two-step non-punitive difficulty backoff is a natural law; `rows_since(t)` (90-day
   scoped lookback) is close to the 30-day cheat decay and 7-clean-day release rules.
2. **Scoped ownership is a genuine structural fix.** `db.scoped(p)` is the only row view and a
   miss is always `LookupError.missing` ("not yours" == "does not exist"), so the IDOR class above
   is unrepresentable. `scope Student(id: Int) for Student` maps directly onto `user_id`.
3. **`net` fits the AI boundary.** Host allow-list for the three providers, `Tainted<String>` for
   user answers, a typed verdict enum instead of substring parsing, and scripted transport for
   offline tests. Note the gain is transport/authority, not judgment quality.
4. **Bounded loops and aggregates** are a good answer to the TODO's 1k-10k card scale concerns,
   *if* the computation lived in Belay rather than Ecto.

## Weaknesses — where the language is thin against this codebase

1. **Interactive stateful surfaces have no counterpart.** The hex canvas (`hex_grid.ex`), drag /
   snap / pan / zoom (`assets/js/hooks.js`), grid/list toggle and live review depend on LiveView's
   server-side socket state. Belay has request/response routes only — no websockets, connection
   state, JS hooks or rendering. This layer cannot be ported; it would be rebuilt client-side.
2. **Dynamic queries are the widest gap.** `list_cards/2` uses `Flop.validate_and_run` with preloads,
   tag joins and `distinct`; `card.ex` has custom filters and search. Belay's scoped view is a fixed
   verb set over one row set: `rows`, `row(id)`, `count/sum/avg/min/max`. No arbitrary `WHERE` by
   field, no `ORDER BY`, no `LIMIT/OFFSET`, no joins, no lookup-by-name — which is what
   `get_or_create_tags/2` needs. Every one becomes a custom foreign verb, i.e. unchecked code
   outside the signature-review model.
3. **Nullability and user-defined fields.** `next_review_due_at: nil` is meaningful ("new card")
   and `due?/2` branches on it; `group_id`, `template_id`, `frozen_until` are nullable. Belay has
   `Result` but no `Option/Maybe`, so absence must be encoded as a lossy sentinel. More seriously,
   `custom_fields` and `CardTemplate.field_definitions` have user-chosen keys: Belay records are
   fixed at declaration and Row is opaque, so those keys can never become typed fields. `is_shared`
   points at cross-principal access, for which `DbScope` has no primitive — a sharing verb would
   bypass the scope guarantee.
4. **Numeric and time model.** SR uses floats (`ease_factor` 2.5, mastery increments of 0.1,
   `round/1`) and `DateTime.add/3` / `DateTime.compare`. Belay offers `Decimal<scale>` and
   `Interval` with explicit scale and Time with duration literals, but no Float; `rows_since(t)` is
   a *fixed* 90-day lookback. You must choose scales, rewrite the SR math, and add a verb for
   arbitrary timestamp predicates such as `next_review_due_at <= now`.
5. **Anti-cheat needs bitwise ops and RNG.** `anti_cheat.ex` uses `import Bitwise` and `0b...`
   flags, and deliberately randomizes button position/colour as a security control; integrity
   spans 30-day decay and 7 clean days. Belay documents no bitwise operators and no RNG —
   determinism is the design. You would migrate the bitmask to `Set<T>` (a data-format change)
   and inject randomness from outside as event payloads, which undercuts the replay guarantee
   you would be adopting the language for.
6. **AI judge integration is interpreter-only.** `AIChecker` needs a JSON request body, per-call
   model override, an `x-opencode-session` header, env-sourced keys and a 100 s timeout, called
   via `Task.async`. Belay's `net` exposes `get/post(path, body)` with no header map; the compiled
   tier has no JSON body binder (`E_BUILD`); no async spawn is documented; no regex for
   `potentially_vague?/2`; no string-contains primitive behind the current verdict. Result:
   foreigns for headers/regex, and a blocking route.
7. **Import parsing.** Regex image extraction, `String.split/trim`, null-byte stripping and
   dynamic tag upsert. No regex in Belay, no compiled-tier upload binder, no scoped lookup-by-name.
8. **Analytics.** Mastery distribution, difficulty, velocity and retention
   (`spaced_repetition.ex:348-419`) are value-producing folds over loaded lists. Belay has scoped
   aggregates but no `GROUP BY`/windows, and collection-loop bodies are effect-only, so a loop
   cannot accumulate a value. These stay in SQL views or a foreign.
9. **Validation UX.** Ecto changesets collect per-field errors for forms. Belay's `where` guards
   and `requires`/`ensures` reject *programs* at check time; there is no runtime form-error
   accumulation/presentation story. Taint and verdict types are a much thinner runtime mechanism.
10. **Pins are CI-only.** `check` refuses an unpinned loop and `run` compares digests, but `serve`
    never loads a pin. The replay guarantee cannot detect drift against live production state.
11. **Auth bridge missing.** Google OAuth + Guardian JWT has no documented path to a sealed
    `Principal`. You must either move login into Belay and make Phoenix trust its session, or
    build a token-verifying foreign.

## Hypothetical: assuming a Postgres pack exists

The pack removes the storage-ownership blocker: Postgres stays the single source of truth, so a
Belay service can coexist with the Phoenix UI instead of duplicating data. Scope mapping is
natural and would structurally eliminate the IDOR. Scoped CRUD and the five aggregates fit well.

But the pack does not fix **query shape**:

| App data work | Belay with a PG pack |
|---|---|
| Per-user CRUD, `count/sum/avg/min/max` | fits |
| `next_review_due_at <= now` | no arbitrary predicate; `rows_since(t)` is fixed 90 days |
| Flop filters / sort / pagination / `distinct` | no `ORDER BY`, `LIMIT/OFFSET` or dynamic filters |
| `card_tags` M2M, `flashcard_relations` self-join | no joins or association writes |
| `custom_fields` map, `cheat_flags` bitmask | opaque Row + no bitwise ops; user-defined keys untypable |
| Analytics distributions / retention | no `GROUP BY`/windows; effect-only collection loops |

Every extra pack verb added to cover those rows is unchecked foreign code. The more the pack
grows to fit the schema, the less Belay's signature-level review buys — it becomes a scoped ORM
with a Belay facade. Auth interop remains unresolved regardless of the pack.

## Verdict

**Not a fit for the project or the back end as shaped. Credible for one narrow component.**

The decisive blockers are the LiveView interaction layer (no Belay equivalent and no clean REST
seam to split on), the relational query surface versus the fixed scoped verb set, and the missing
OAuth-to-Principal bridge. A Postgres pack solves storage ownership but not query expressiveness.
The one genuine merit-fit is a **stateless** review/anti-cheat spine over explicitly passed-in
state, reading and writing a single existing `cards` row — with a pin and laws as the success
criterion. Its real payoff is replay determinism plus a few decidable invariants, not a proof of
scheduling correctness.

Do not expect adoption to fix the broken stats screen, the 100-card review cap, `IO.inspect`
content leakage, the dead `:api` pipeline, committed salts, or thin tests — all live in the Phoenix
layer.

## Reconciled truth

No historical-vs-live conflict: the active Phoenix repo is sole Current Truth for HexaInsight.
This is a static analysis, not a measured dogfood; no Belay program was checked or run for this
report. No files in the HexaInsight repo were modified.
