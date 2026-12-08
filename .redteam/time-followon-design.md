# The time follow-on — duration literals, one formatting verb, nothing else

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-12-01. No repository change; no code has been generated from this note. Nothing under `Personal/belay` was modified during recon — read-only. This note opens the arc; the lead and user ratify §1, §7 and §8 before any batch starts.

**Status:** DRAFT — NOT APPROVED (design note, 2026-12-01).
**Repo:** `~/Projects/Personal/belay` — recon read-only, cited at the refs below; this pass wrote only under `.redteam/`.
**Inputs (read-only):** `3640f02` (TimeCapability landing); `interp/gym.go` (`TimeTier()`, `SetWallClock`, monotonic flooring); `syntax/base.go` (the `Time` interface, `TimeCapability`, the demo-world grant); `syntax/lex.go:116–121` (bare digit-run Int literals); `syntax/body.go:394–396` (`LitBodyExpr` atoms); `builtins` (the shared, type-directed `Methods` table, per-backend dispatch — `Int.to_str` lives here); `internal/record/derive.go:352–353` (`IntervalDays`, `next_due_ts = addDays(last_ts, IntervalDays[rung])`); `internal/record/gate.go:104–106` (the overdue comparison); `docs/GRAMMAR.md` (T-4 time), `BUILTINS`.
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the *program's* use of time once `time.now()` exists — duration literals, the formatting verb, the Apsis mapping, the determinism audit, the build arc. **Not in scope:** changing `TimeCapability`, adding a clock read, civil time, calendars, or anything that would move the tier logic.

---

## 1. Ruling record — the ratified positions, verbatim

These are ratified. This note does not relitigate them; it designs inside them and quotes them so a later reader cannot drift.

> **kernel = EXACT durations composing by arithmetic** (s/m/h/d/w suffix literals; `3d + 4h`; `1d * 365` legal = 365 days, never named 'year' by the kernel); **calendar spans = CONFIGURATION the program owns** (data passed in, never invented from the wall — preserves gym byte-identical replay and D-T-c); **user equivocation ruling: the app MAY name `year = 1d * 365` and own the drift; kernel never names calendar units; NO civil-time/Date type** (option C rejected — timezone/DST/locale are replay hazards); **formatting millis→text is a pure text verb.**

Four positions, and one honest consequence.

| # | Position | What it forbids | What it costs |
|---|---|---|---|
| P1 | Kernel durations are **exact** and **compose by arithmetic** | Any literal whose value depends on policy (month, year, DST day) | The kernel cannot say "1 month"; nothing in it may pretend to |
| P2 | Calendar spans are **program config**, passed in as `Int` | Reading a calendar off the wall, or deriving one from a tier | The app carries `semester_start_ts` / `semester_end_ts` as data |
| P3 | **No civil-time `Date` type** (option C rejected) | A `Date`, `LocalTime`, zone-aware formatting, or a `now_local()` | Timestamps are `Int` millis, full stop; all display goes through one text verb (§4) |
| P4 | Formatting is a **pure text verb** | A formatter that reads a clock or a locale | Caller owns locale; the kernel owns exactly one canonical shape |

### 1.1 The 365-day equivocation, stated honestly

`year = 1d * 365` is **not a year.** It is 31 536 000 000 ms. A tropical year is ≈ 365.2422 days; a calendar year is 365 **or** 366 days, and in a zone with DST a nominal "day" of wall time is 23 or 25 hours. So the ruling's `1d * 365`:

- **drifts ≈ 0.2422 day per year** (≈ 1 day per 4 years, ≈ 6 hours per year);
- is **exact as arithmetic** — `1d * 365` is precisely 365 × 86 400 000 ms, no rounding, no tier involvement;
- is **lossy as a calendar** — the app that names it as `year` owns that loss, and the doc for that name must say so.

The kernel is not lying here, because the kernel never calls it a year. The kernel sees an integer. Only the program's own binding is named `year`, and P2 says that naming is the program's. **The refusal is that the kernel will not do the naming for you** — no `1y`, no `year` constant, no `time.years(n)`. If your app wants a "year", it writes `1d * 365`, gets an exact duration, and owns the 6-hours-a-year drift in its own docs. That is the trade: exactness in the kernel, honesty pushed to the call site.

This is also why the drift is *safe* rather than *silent*: the Apsis ladder is expressed in **days and weeks** (§5), where `3d` is exactly 3 × 86 400 000 ms and there is no drift at all. The only drifting rung is the one the *user* configures, and their config is data, reviewable, and theirs.

---

## 2. Duration literal surface

### 2.1 Recommendation: suffix sugar on `Int`, desugared **in the lexer** to exact millis

The lexer today reads a bare digit run as one `TokInt` (`syntax/lex.go:116–121`); the body-atom builder wraps it as `LitBodyExpr` (`syntax/body.go:394–396`). Therefore `3d` currently lexes as `TokInt("3")` followed by `TokIdent("d")`.

**Recommendation: absorption.** The lexer recognises a digit run immediately followed by one unit character in `{s,m,h,d,w}`, multiplies, and **rewrites the token to a canonical decimal `Int` literal** carrying the same source span. The AST, the checker, the interpreter, and the C emitter never learn that durations exist. `3d` *becomes* `259200000`.

| Unit | Multiplier (ms) | Why this value |
|---|---|---|
| `s` | `1 000` | SI second, exact |
| `m` | `60 000` | exact minute, no leap-second fiction |
| `h` | `3 600 000` | exact hour of *duration*, not of wall time |
| `d` | `86 400 000` | 24 h exactly — **not** a civil day (§3) |
| `w` | `604 800 000` | 7 × `d`, exact |

Composition is then **plain Int arithmetic**, because there is nothing else to compose:

```
3d + 4h        -- 259200000 + 14400000 = 273600000
1d * 365       -- 31536000000, exactly 365 days
2w - 3d        -- 864000000, exact
90m * 8        -- a working day, if you like
```

No operator, no precedence rule, no new node. This is the whole of P1's "composing by arithmetic": the sugar produces integers, and the integers already compose.

**Why absorption and not a `TokDuration`.** A distinct token kind would propagate: the AST gains a literal form, the checker gains a type rule, both engines gain an emission case, and the corpus pins multiply. Absorbing to a canonical `Int` makes the entire feature **one file's** change (`syntax/lex.go`) plus diagnostics. It is the strongest possible reading of "pure sugar, zero new runtime semantics": the runtime cannot behave differently, because the runtime is handed the same token shape it always was.

### 2.2 The lexer-absorption decision, named both ways

The prompt asks for the two options and a pick. They are:

| Option | Mechanism | Stopping cost |
|---|---|---|
| **L1 — lexer absorbs digit+unit run** *(recommended)* | After a digit run with **no intervening whitespace**, the lexer consumes one unit char, multiplies, and emits a canonical `Int` token. `3d` is one token; `3 d` is two tokens and therefore still an error (unchanged). | `syntax/lex.go` only; a range check at multiply time; the original spelling is recoverable from the span for diagnostics. |
| **L2 — expression-level adjacency check** | The lexer is untouched; the parser, at body-atom position, sees `TokInt` immediately followed by a `TokIdent` in the unit set and folds. | Spread across the parser, needs byte-offset adjacency (whitespace-sensitivity re-implemented outside the lexer), and does not work in const or pattern positions where there is no "adjacent body atom" notion. |

Pick **L1.** The adjacency rule is *lexical* (whitespace already ends a token), so the check belongs in the lexer by construction. L2 duplicates whitespace semantics in the parser and then cannot reach the positions §7(b) asks about. L1 reaches every position for free, because a canonical `Int` token is legal wherever an `Int` literal is legal — which is exactly the answer to (b), and is why (b) is cheap to grant.

**Range check.** Multiplication happens at lex time, so overflow happens at lex time: if the product exceeds the `Int` range, emit a parse diagnostic at the literal's span rather than wrapping. This keeps "exact" true — a duration that cannot be represented is refused, not truncated. (No new question is raised by this; it is a correctness obligation of L1, not a design fork.)

### 2.3 Compatibility is strictly additive

`Int` immediately followed by `Ident` was **not a valid expression** at `3640f02` — two adjacent atoms do not form a body expression, so `3d` was a parse error. Absorbing it therefore **widens the grammar and cannot change the meaning of any program that parsed before.** That is what makes the literal surface free of replay risk in the strongest form: there is no old program to diverge from. A user with a variable named `d` writes `3 d`; a user writing `3d` wanted a duration and did not have a program.

### 2.4 Refusal: no named-constants `time` module

Do **not** export `time.days(3)`, `time.hours(4)`, `time.week`, `time.year`. Refused on the narrow-kernel argument:

- It **re-names calendar units.** A `time.year` constant is the exact word P1 forbids the kernel to own; a `time.month` cannot have an honest value at all.
- It **creates a second surface** for the same numbers, so the literal `3d` and `time.days(3)` can drift in docs, in pins, and in a reader's head. One spelling, one place.
- It **adds a call** to what is a literal. `3d` is free; `time.days(3)` is a lookup, an arity, an import, and a name in the module table.
- The family `time` is **already** the deployment-facing verb family (`time.now()`), and the tier logic owns it (`interp/gym.go`). Putting duration constants under the same name would put a pure constant beside a tiered read and invite exactly the confusion the tier model exists to prevent.

The kernel surface grows by five suffix characters and zero identifiers. That is the point.

---

## 3. What stays out — each named, each refused on replay grounds

Every item below is a *plausible* next feature, and every one of them is a replay hazard or a policy smuggled into the kernel. Naming them here is the point of the note; an unnamed refusal becomes a future rediscovery.

| Refused | Why (replay ground) | Where the need goes instead |
|---|---|---|
| **`Date` / `Instant` / civil-calendar type** (option C) | A calendar is a *rule set* (which months, which leap rule, which epoch) — a second implementation of time that must agree with every engine's. That is the D-T-c failure shape. | `Int` millis; format via §4; app owns any richer view. |
| **`mo` (month) literal** | Length is 28–31 d; any fixed multiplier is a lie, any variable one needs the month, which needs a calendar. | App config `Int`, if it wants one; documented as policy. |
| **`q` (quarter) literal** | 90–92 d; same lie. | App config `Int`. |
| **`y` (year) literal** | 365 or 366; ≈ 365.2422 tropically. This is exactly the equivocation P1 pushes to the call site. | `1d * 365` (§1.1). |
| **Leap-second–aware durations** | `1m` would be 61 000 ms sometimes. That makes arithmetic non-associative and the gym tier unable to be byte-identical. | Nothing — the kernel is monotone arithmetic on exact ms. |
| **Timezone identifiers / offset reads** | A zone id resolves through the host `tzdata`, whose version is an *environment input*. Two replays on different tzdata diverge. | Caller passes a precomputed `Int` offset or precomputed local `Int`, or displays UTC. |
| **DST transitions** | A local day is 23 or 25 h. `1d` must be exactly 86 400 000 ms or every duration sum is wrong. | Caller, if it truly needs civil days, owns the transition table as config. |
| **`now_local()` / local-time read verbs** | Output depends on host `TZ` **and** `tzdata`. Same program, different bytes. | `t.now()` (UTC millis) and the call-site app formats/offsets as data. |
| **Relative formatting ("3 days ago")** | Requires a *second* wall read at display time, so a value's text depends on *when* it was printed. | Caller subtracts two `Int`s and formats the difference itself. |
| **`year` / `month` / `quarter` as *named* config keys in the kernel** | Naming is the program's (P2/P3). Kernel keys, kernel drift. | App-owned config struct. |

### 3.1 The calendar-span shape that *is* allowed

A semester is config, not a unit. It arrives as plain `Int`:

```
-- app config, passed in as data (never read off the wall)
semester: { start_ts: Int, end_ts: Int }
```

There is no `semester` literal, no `semester()` builtin, and nothing in the kernel that knows what a semester is. The app that has a semester computes `end_ts - start_ts` if it wants a duration, or uses `end_ts` directly as a deadline. That subtraction is exact ms and therefore replay-safe. **This is the whole of P2: the kernel supplies exact arithmetic; the program supplies the calendar.**

---

## 4. The formatting verb

### 4.1 Recommendation: `ms.to_time_str() -> String`

A pure, total function `Int → String`, dispatching through the same shared, type-directed `builtins.Methods` table that already carries `Int.to_str` — therefore wired per backend in the same place the existing `Int` methods are, and therefore **C parity comes with the mechanism, not with a second implementation.**

**Shape (fixed, one shape, no options):**

```
1701441000000.to_time_str()  ==  "2026-12-01T14:30:00Z"
```

- **UTC only.** The only zone designator permitted is `Z`.
- **Proleptic Gregorian,** year range `0001–9999`, four-digit zero-padded year.
- **Second precision.** Millis are floored; the fraction is not printed. (Lossy w.r.t. millis; acceptable because reverse-parse is deferred, and stated so. Precision is folded into open question (c).)
- **Floor semantics on negative epochs.** `-1 ms` formats as `1969-12-31T23:59:59Z`, not a wrap to `9999`. Floor, not truncate-toward-zero, so pre-1970 values are monotone in their text.
- **Pure:** no clock read, no `TZ`, no `tzdata`, no locale table, no allocation-order dependence. Same `Int` in, same bytes out, on every host, in both engines.

**Why a method beside `to_str`, not a new module.** `Int.to_str` set the precedent: display is a method on the value, dispatched by type, emitted per backend from one table. `to_time_str` is the same shape one type-level up in specificity, so it inherits the parity story and the test story. A `time_text(ms)` free verb would work, but it introduces a *name* in the module namespace for something that is a property of the value, and it breaks the "methods on types" idiom a reader already knows.

### 4.2 Refusals in the formatter

| Refused | Reason |
|---|---|
| Local-time formatting (`ms.to_local_str(tz)`) | Replay hazard via `tzdata`; and it is P4's job for the caller. |
| Locale month names ("Dec", "décembre") | Locale table = environment input; two hosts, two bytes. |
| Relative formatting ("in 3 days") | Needs a second clock read at print time; value's text becomes time-dependent. |
| Format strings / patterns (`%Y-%m-%d`) | A pattern language is a second surface to pin, validate, and drift; one canonical shape is sufficient until a consumer proves otherwise. |
| Reverse parse (`str → Int`) | **Deferred, explicitly.** Parsing needs a grammar, an error surface, and a leap/zone policy decision; it is not needed by the Apsis mapping and must not ride in on this arc. |

---

## 5. The Apsis mapping

The one real consumer. Its map at `internal/record/derive.go:352–353` is `next_due_ts = addDays(last_ts, IntervalDays[rung])`, with overdue at `gate.go:104–106`. The mapping replaces *days-as-a-map-key* with *exact durations the program spells*.

| Rung | Today (`IntervalDays`) | Belay spelling | Value (ms) |
|---|---|---|---|
| 3d | `3` | `3d` | `259 200 000` |
| 1w | `7` | `1w` | `604 800 000` |
| 3w | `21` | `3w` | `1 814 400 000` |
| 9w | `63` | `9w` | `5 443 200 000` |
| semester | config | `config.semester` (`Int`) | app-owned |
| year | config | `config.year` = `1d * 365` | `31 536 000 000` |

Three consequences:

1. **`next_due_ts = last_ts + rung`** — `addDays` disappears. Adding exact ms *is* the operation, and it is associative, so two edits to the ladder cannot double-count a day.
2. **overdue = `expired(t.now(), next_due_ts)`** — `expired(now, t)` is `now > t`, which is the natural overdue spelling and needs no new verb. Under the **serve** tier this is a wall read; under **gym** it is logical and replay-identical.
3. **Encounter is unchanged.** `time.now()` arrives as it does today, through the declared capability parameter; the ladder never touches the wall itself.

### 5.1 Worked example — the ladder in Belay

```
-- config is data: exact, reviewable, app-owned (P2). No wall read.
config = { semester_ms: 120d, year_ms: 1d * 365 }

-- the ladder as exact durations; 3d/1w/3w/9w are literals, the rest is config
ladder : [Int] = [3d, 1w, 3w, 9w, config.semester_ms, config.year_ms]

-- derive: one addition, no calendar, no map lookup
next_due_ts(last_ts: Int, rung_ms: Int) -> Int = last_ts + rung_ms

-- gate: expired(now, t) is now > t; the only wall read is t.now()
overdue(t: Time, next_due_ts: Int) -> Bool = expired(t.now(), next_due_ts)

-- display: pure UTC text for the audit log, no locale, no tzdata
show(ts: Int) -> String = ts.to_time_str()
```

Encounter, derive, gate, and log: four lines that read as the domain, zero calendar logic, zero wall reads except the one capability.

---

## 6. Determinism audit

Three claims, each checkable against the diff, not against a promise.

**A. Literals are pure sugar — the strongest form of "no replay risk".**
Absorption happens at lex time (§2.1), so `3d` reaches the AST as the canonical `Int` it equals. Nothing downstream branches on a suffix. And because `Int`-then-`Ident` was a parse error before (§2.3), **no previously-valid program changes behavior** — there is no corpus entry that can diverge. The gym tier's byte-identical replay is untouched *by construction*: the token stream after absorption is a token stream the old lexer could already have produced.

**B. Formatting is pure.** `ms.to_time_str()` reads only its argument. No clock, no `TZ`, no `tzdata`, no locale, no allocation ordering. Fixed shape, fixed zero-padding, floor semantics stated (§4.1). Two runs on two hosts produce identical bytes and identical provenance. It is as replayable as `Int.to_str`, and it is pinned the same way.

**C. The only wall read remains `t.now()`, behind its tier.** `TimeTier()` (`interp/gym.go`) still returns exactly one of three sources: **logical** (gym default), **wall** (serve, `SetWallClock`, monotonic flooring), **attested** (`dataTrust.attested()`). This arc adds no read, no tier, and no path to the wall. `clock` stays the gym-internal deterministic alias; `time` is the deployment-facing family; one source per tier — unchanged.

**Pass-6 obligation.** The pass-6 format requires a design note *before* code for any surface that touches time or determinism. **This note is that artefact.** §1 records the ratified ruling, §3 enumerates every refusal with its replay reason, and §6 closes the loop with the three claims above. No batch in §8 may start until this note is approved.

---

## 7. Decisions requested

Exactly four, each with a recommendation so a "yes" is a single word.

| | Question | Recommendation | If refused |
|---|---|---|---|
| **(a)** | Suffix set confirmed as `s/m/h/d/w`, with `mo` and `q` explicitly refused? | **Yes** — five exact units, `mo`/`q`/`y` refused (§3). | Adding `mo`/`q` reopens the calendar-equivocation problem and needs its own ruling. |
| **(b)** | Sugar placement — **expression literals only**, or also **const and pattern positions**? | **Everywhere an `Int` literal is legal**, free of charge, because L1 desugars to a canonical `Int` token (§2.2). Grant it; do not special-case. | Restricting to expressions means the lexer must know context, which it cannot — so restricting would *force* L2 and its costs. |
| **(c)** | The formatting verb's name and shape — `ms.to_time_str()` vs free `time_text(ms)`; reverse-parse deferred? | **`ms.to_time_str()`**, one fixed UTC shape, second precision, reverse-parse deferred (§4). | The free-verb form is acceptable but loses the type-dispatch parity story; either way reverse-parse stays out. |
| **(d)** | Named duration constants exported at all (`time.days(n)`, `time.year`, …)? | **No** — narrow-kernel argument (§2.4). | Any export re-names a calendar unit in the kernel, which P1 forbids. |

**Decision required before code: (a)–(d).** The lead and user sign §1, §7, §8 before batch B1 opens. Nothing in this note is implemented until then.

---

## 8. Build arc scope — the smallest current arc

Sized deliberately against the other open arcs: **no new token kind, no AST change, no checker change, no capability change, no tier change.** Four batches, each independently shippable.

| Batch | Content | Surface touched |
|---|---|---|
| **B1 — the literal surface** | Lexer absorption (L1): digit-run + `s/m/h/d/w` → canonical `Int`, with the multiply-time range check; diagnostics recover the original spelling from the span; unit tests for all five multipliers, `3d` vs `3 d`, `1d*365`, and overflow refusal. | `syntax/lex.go` (+ its tests). **Only semantic file in the arc.** |
| **B2 — the formatting verb** | `Int.to_time_str()` through the shared `Methods` table; interpreter dispatch; C backend emission; **interp-vs-C byte-equality parity test** across a fixed vector (epoch, leap day, year bounds, negative epoch, second boundary). | `builtins` (one entry), `interp` + `backend/cc` dispatch, one parity test. |
| **B3 — corpus pins** | The §5.1 ladder as a committed `.belay` program; a `1d * 365` pin; the `expired(t.now(), next_due_ts)` gate under the gym tier (logical, replay-identical) and serve tier (wall); golden `to_time_str` output. | `testdata/` + the Apsis-shaped fixture. |
| **B4 — docs sweep** | `docs/GRAMMAR.md` T-4 gains the literal table and the sugar rule; `BUILTINS` gains `to_time_str`; README state-of-play line; CHANGELOG entry naming the drift (§1.1) explicitly. | Docs only. |

**Why this is the smallest arc.** The literal surface is one file's lexer change whose output is a token the old lexer could have produced. The formatting verb rides a dispatch table that already exists and already carries the precedent (`to_str`). The corpus pins are fixtures, not machinery. The docs sweep is prose. Compare any other open arc — MF rewrites the program model, the pack arcs add a module kind — and this one adds **zero new runtime semantics**, by design.

**Cost ledger (explicit, so no one is surprised):**

- New *syntax*: five suffix characters; one method name.
- New *semantics*: none. (Absorption is a lexer rewrite to an existing literal.)
- New *replay surface*: none. (§6.A–C.)
- New *drift surface*: exactly one, app-owned, named `year`, documented in §1.1 and in B4's CHANGELOG.
- Deferred, explicitly: reverse-parse, precision variants, locale formatting, relative formatting, calendar types.

---

*End of note. DRAFT — NOT APPROVED. No repository change; no code generated. Approval of §1, §7, §8 unblocks B1.*

---

## 9. Addendum (B4, 2026-12-02) — two claims corrected against the landed code

This note's §2.3 and §3 hint text were written before implementation. B4's honesty sweep found two places where the prose was broader than the diff. Both are corrections, not reversals: the ratified ruling in §1 stands.

### 9.1 Compatibility is additive over `Int`+`Ident` only — `3and` was typing-invalid, not parse-invalid

§2.3 says `Int` followed immediately by `Ident` was not a valid expression, so absorption "widens the grammar and cannot change the meaning of any program that parsed before." That is true for identifier adjacency (`3d`, `3dx`, `3D`), but it is **not** the whole story for **keyword** adjacency.

At `3640f02`, the lexer ended the number at the first letter, so `3and` was two tokens: `TokInt(3)` then the keyword `and`. The parser accepted that as an ordinary binary `and` expression. It could never **type-check** — `and` requires `Bool` operands and `3` is `Int` — so the program was rejected in the checker, not the parser. The landed lexer now treats the whole contiguous letter run `and` as a duration unit and refuses it at lex time with **`E_PARSE`** ("`and` is not a duration unit").

So the compatibility claim must be restated at the level that matters:

- **Identifiers (`Int`+`Ident`):** additive. `3d` did not parse before; it parses now. No old program changes.
- **Keywords (`Int`+keyword, e.g. `3and`):** *not* additive in the "did not parse before" sense. It parsed before and failed **typing**; now it fails **parsing**. No accepted program changes either way, because no such program could type-check (`and`, `or`, `if`, `then`, `else`, etc. cannot take an `Int` left operand). The replay guarantee therefore holds over **accepted programs**, and the narrower additive claim holds over **`Int`+`Ident` adjacency**.

This is recorded because the strong form ("no previously-valid program changes behavior") would be read as covering the keyword case, and it does not. The correct strong form is: *no program the checker accepted changes behavior* — true, because the keyword adjacency was always typing-invalid.

**Test pin:** `TestLexDurationHintWordingIsConditional` includes `3and` in its neutral set, so the hard error and its hint are pinned alongside `3dx`, `3D`, and `3s2`.

### 9.2 Hints are conditional, and they steer to the ratified composition — never to a hand-written millisecond count

The §3 hint list (and the pre-B4 lexer) ended every refusal with "write the millisecond count instead," and named the calendar unconditionally. Both were wrong for the honesty sweep:

- **Unconditional calendar phrasing** sent an author who typed `3dx` or `3and` looking for a month/year conversion the language deliberately does not have. §1's ruling is exact durations; the calendar is not a hidden conversion waiting behind a hint.
- **"Write the millisecond count instead"** contradicted the ratified composition (`1d * 365`) and the config path. It turned a refusal into an invitation to hand-compute a magic number.

The landed hints split by run:

- `mo`, `q`, `y`: name the calendar units, say they have no fixed length, and steer to **`compose exact durations, e.g. \`1d * 365\``** or **pass the span as configuration**. No millisecond-count suggestion.
- every other run (`3dx`, `3and`, `3D`, `3s2`, …): neutral suffix set (`s/m/h/d/w`) and the no-whitespace adjacency rule only. No calendar mention, no millisecond count.

The wording lives in `syntax/lex.go`'s `lexNumber` refusal and is pinned by `TestLexDurationHintWordingIsConditional`; the source-spelling recovery that keeps `3d` from being reported as `integer 259200000` is pinned by `TestDescribeTokenRecoversDurationSpelling`.

---

## Named future: the calendar/day-type pack (user, 2026-12-05)

A pack at the honest-dialect seam for calendar realism — the kernel owns durations (Int millis,
never calendar units); the pack owns the calendar:
- **Day-type tables as data**: holidays, business days, term/season boundaries (the attendance
  sketch's open TODO: special-Friday rules, term rollover).
- **Business-day arithmetic** over the Int-millis substrate (add-business-days, is-business-day,
  next-of-day-type) — deterministic, no wall-clock dependence in the gym tier (the logical clock
  drives it; the wall-clock semantics documented per tier, the R2 created_at precedent).
- **Wall-clock semantics documented per tier** (the gym logical vs prod wall — the same split as
  the session store's created_at).
Demand: the attendance hypothetical (special Fridays, term rollover — the spec's single open TODO),
the diet tracker (weekly weigh-in patterns), any scheduling domain. Trigger: a consumer building
scheduling logic. NOT kernel work: the kernel never names calendar units (the durations ruling).
