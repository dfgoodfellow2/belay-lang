# Pass 7 — Phase B design lane (P7-B4) — design-note-first items

**Author:** `agent:implementation-specialist` (design lane; not a Phase-A slot)
**Pass:** 7 · **Phase:** B · **Lane:** B4 (design-note-first; no code before a decision)
**Pin under review:** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` — "memory arc milestone 4: region-typed containers"
**Inputs read:** `.redteam/pass7/pass7-a-consolidated.md` (§1 rows P7-012/013/015/016/017, §5.2 D-1..D-5, §6 P7-B3/B4/B5); `.redteam/pass7/pass7-wave1-register.md` (calibration + register shape); `Personal/belay/.redteam/findings-security-mimo-pass7.md` (P7-D2-01 / P7-D2-05 / P7-D2-06); vault design note `topics/programming/security-first-agent-first-language-design.md` sessions **100–101** (D-T-a/b/c ratification, transport/memory arc) and the session-98 R4 record; `docs/GRAMMAR.md` **T-4**; `interp/gym.go` (`callClock`, `callTime`, `nowMillis`, `AdvanceRequestClock`, `SetSessionTTL`), `interp/identity.go` (expiry), `cmd/belay/serve.go` (banner), `cmd/belay/datatier.go` (override WARNING).
**Repo state:** the `belay` tree is **untouched**. This file is the only artifact written, staged under `Projects/.redteam/pass7/` per §8. No source edits, no commits, no pushes; nothing in `Personal/belay` was modified to produce it. Reads were read-only.

> **Scope rule carried from the register.** These are the design-note-first items only: the two that must not be opened mechanically (**D-1 mass expiry**, **D-4 consent-channel**), plus the two companion notes the mechanical batches (P7-B3) depend on (**D-2 reservation prose**, **D-3 parity canonicalization**). No implementation is proposed here as code; each note ends at a decision and an acceptance test. Every note is **RECOMMENDED-first**.

---

## Summary of recommendations

| Note | Register item | Recommendation | Batch | Acceptance fixture |
|---|---|---|---|---|
| **P7-B4a** | P7-015 (D-1), Medium-High | **(a) Harness-owned expiry clock** — split the logical clock into a harness-owned request counter (drives expiry) and a program-observable counter (drives `clock.now`); present the sum so `clock.now` values are unchanged. | **P7-B4a** | `p7_b4a_mass_expiry.belay` (+ `.belay-policy`, `session_ttl_seconds 60`) — public `clock.now` spin must **not** expire a live cookie; a request count past TTL still must. |
| **P7-B4b** | P7-D2-06 / P7-017, Low-Med | **(a) All consent-relevant lines to stderr** — the banner *and* the tier-override WARNING; stdout reserved for program output. | **P7-B4b** | `TestServeConsentOnStderr` — banner + WARNING in one stream; `print` output still on stdout. |
| **P7-B4c** | P7-013 (D-2), Medium | Contingent on P7-B3: record the chosen reservation semantics; the **prose fix lands here only if B3 chooses the prose-only branch**. | (feeds P7-B3) | As chosen by B3; pins no-partial-effect or documented partial-effect. |
| **P7-B4d** | P7-012 (D-3), High | One canonical span definition in spec; two implementations (interp + C) that agree by construction. | (feeds P7-B3) | `-2^62..2^62 at_most(2)` refuses in **both** tiers; `at_most(N)` counts trips, not header ticks. |

---

## P7-B4a — Mass session expiry (P7-015; R4-adjacent)

### Recommendation (RECOMMENDED): option (a), a harness-owned expiry clock

Evaluate session and scope expiry against a **harness-owned** timeline, and stop letting a program-observable counter be the expiry clock. Concretely, split the single logical counter into two:

- **`reqSteps` — harness-owned.** Advanced exactly once per served request by `AdvanceRequestClock` (the R4 step). **This is the only clock expiry reads.** A program cannot touch it.
- **`obsSteps` — program-observable.** Advanced by `clock.now`/`clock.iso` (and by gym-tier `time.now`, which mirrors the logical clock).
- **`clock.now` still reads a value that includes the request step**, presented as `demoEpoch + (reqSteps + obsSteps)·clockStepMillis`. That is byte-identical to today's `demoEpoch + clockAt·clockStepMillis`, because today's `clockAt` *is* `requestCount + observationCount`. So the split changes **only** what expiry reads; it changes no value a program or fixture observes.
- **Expiry** (`s.ExpiresAt` mint/check in `interp/identity.go`, and any scope/CSRF/budget window) reads `reqSteps` (optionally `reqSteps` plus the serve wall floor), never `obsSteps`.
- In the **gym tier** `reqSteps = 0` always, so `time.now == clock.now` replay is untouched.

This is the D-T-c line restored *without* losing R4: the R4 step is still "one logical unit per request, same unit `clock.now` uses, deterministic replay survives" — it is simply counted on a counter the program cannot advance.

### Why (a) satisfies the four tests

| Criterion | Option (a) outcome |
|---|---|
| **Determinism / trace replay** | Preserved exactly. The trace records `clock.now` output, which is the *sum* of the two counters — unchanged. Expiry is a function of the request count, which is deterministic for a fixed request order. A recorded serve session replays to the same expiry decision. |
| **D-T-c ("session expiry … harness/foreign-owned … not against anything a program can influence")** | **Restored.** A program spinning `clock.now` moves only `obsSteps`; expiry reads only `reqSteps`. The capability is an observation again, not a handle on the authority clock. |
| **R4 rationale (per-request determinism)** | Preserved. TTL still fires on the serve path (the R4 bug), still in logical units, still deterministic per request — but the step is charged to the harness counter rather than the program counter. The R4 comment's intent ("the same unit `clock.now` uses") holds for the *unit* while the *authority* is separated. |
| **Backwards compatibility with existing fixtures** | Strongest of the three. Every `clock.now`/`time.now` value is unchanged (sum preserved); the gym tier is unchanged (`reqSteps=0`). Only two classes touch: (i) tests that encode the *bug* (expire after N `clock.now`) — those become the regression fixture and must flip; (ii) tests that poke the field directly (`interp/route_auth_test.go:77` `g.clockAt += 3`) must be repointed at the expiry counter or a test helper. Both are small, local changes. |

### Fork analysis (all three register options)

| | **(a) harness-owned expiry clock** | **(b) charge serve `clock.now` to a harness offset** | **(c) remove the program-observable clock in serve** |
|---|---|---|---|
| **Shape** | Two counters; expiry reads the harness one; `clock.now` presents the sum. | One `clockAt`; a `programOffset` charged on every program tick; expiry reads `clockAt − programOffset`. | `clock` capability is gym-only; serve exposes only `time.now` (wall); no logical clock in serve. |
| **Determinism / trace replay** | Preserved (sum is identical; expiry = f(request order)). | Preserved in principle, but the authority is now a *derived* quantity — correct only if every tick site charges the offset. | Preserved (gym unchanged; serve is wall anyway). |
| **D-T-c line** | **Restored** — the harness counter is the only expiry input. | Restored **iff** the offset invariant holds at every tick site (`clock`, `time`-gym, `iso`). One missed site re-opens the crack. | **Strongest** — no program clock exists in serve to influence anything. |
| **R4 rationale** | Preserved (one harness step per request, same unit, deterministic). | Preserved. | Preserved, but R4's reconciliation text ("serve `clock` still steps per request") is voided. |
| **B/C (fixture / back-compat)** | **Best** — observed values unchanged; only bug-encoding tests and one direct-field test move. | Similar to (a) but fragile; offset arithmetic is an unforced invariant. | **Worst** — breaks the ratified T-4 reconciliation, the `/spin` fixture shape, any serve program declaring `ClockCapability`; needs serve-tier capability gating + a checker change + a doc rewrite. |
| **Verdict** | **RECOMMENDED.** | Rejected: same result as (a) with more fragile bookkeeping; derived authority is a defect waiting to return. | Rejected for v1: a language-surface contraction that contradicts the ratified T-4 and is not required to close the crack. Named as a *future simplification* if `clock` is ever retired from serve. |

### Batch + fixture — **P7-B4a**

- **Batch:** P7-B4a (lands only after this note is ratified; it is R4-adjacent, so it is **not** folded into a mechanical batch).
- **Fixture (the mass-expiry regression):** `p7_b4a_mass_expiry.belay` beside a `.belay-policy` carrying `grant --listen` + `session_ttl_seconds 60`. It reproduces D2's shape:
  1. `POST /login` → 200, cookie jar set.
  2. `GET /who` with the cookie → **200** (baseline live session).
  3. `GET /spin` (public, 200 × `clock.now()`) → 200, **without** a cookie (unauthenticated — the attack needs no identity).
  4. `GET /who` with the same cookie → must stay **200**, not `401 AuthError.expired`.
- **Positive control (TTL still fires):** a harness-driven request count whose `reqSteps·clockStepMillis > session_ttl_seconds·1000` must expire the session — proving the fix separates the authority from the observation without disabling TTL.
- **Gym parity control:** `belay run` on a `clock.now` sequence is byte-identical to the pre-fix trace (the split must not perturb the gym tier).
- **Doc amendment carried by this batch:** `docs/GRAMMAR.md` T-4's "the serve tier's `clock` still steps per request" becomes "`clock.now` reports a value that includes the per-request harness step; **expiry** reads the harness step alone." The time-arc reconciliation note (sessions 100–101) gets the same one-line correction.

**Decision required before code:** confirm option (a) and the "present the sum so `clock.now` is unchanged" refinement. If ratified, hand to P7-B3/B4a implementation with the fixture above. **This is the highest-priority design item** (register §5.2 D-1).

---

## P7-B4b — Consent-channel split (P7-D2-06 / P7-017)

### Recommendation (RECOMMENDED): option (a), all consent-relevant lines to stderr

Put the **startup consent banner and the tier-override WARNING on the same channel — stderr** — and reserve **stdout for program output**. In serve today: `bannerLines` and the policy preamble are `fmt.Fprintln(stdout, …)` (`cmd/belay/serve.go:794-806`), the override WARNING is `fmt.Fprintf(stderr, …)` (`cmd/belay/datatier.go:202`), and the gym's `print` sink is wired to the **same stdout** (`NewGymInWorld(cfg.seed, stdout, …)`, `serve.go:510`; `print` → `c.g.stdout`, `gym.go:1054-1057`). So a stdout capture conflates operator consent with program output and drops the one line that says the declared tier was contradicted.

### Why (a) satisfies the three tests

| Criterion | Option (a) outcome |
|---|---|
| **Consent surface's purpose (operator sees what they consented to)** | The banner and the override WARNING are **co-located** on the operator-facing stream, so one capture of stderr sees the complete consent story — including the effective (overridden) tier and the warning that a world declaration was contradicted. A stdout redirect can no longer silently hide consent behind a "clean" program-output log. |
| **Pass-7 B-lane / pass-6 consent-channel thread** | Closes the standing item directly: the pass-6 finding was "the banner is stdout-only; silent under redirection." Moving the banner *and* the warning to stderr makes the consent channel single and explicit; stdout becomes unambiguously "what the program emitted." |
| **Backwards compatibility (tests assert streams)** | Manageable and mechanical. Banner tests currently pass a `bytes.Buffer` as **stdout** and index `banner.String()` (`serve_test.go:399-442`, `:912-953`); under (a) they repoint to the **stderr** buffer (or the banner writer becomes the passed `stderr`). The `tr5_test.go` WARNING assertions are already on stderr (`tr5_test.go:113`) and are unchanged. Program-`print` tests are unchanged because `print` keeps stdout. |

### Fork analysis (all three register options)

| | **(a) all consent → stderr** | **(b) mirror WARNING → stdout** | **(c) document as-is** |
|---|---|---|---|
| **Consent purpose** | Satisfied: banner + warning co-located on the operator channel; stdout pure program output. | The warning is now capturable with the banner, but it is also injected into **program output** — a downstream consumer of stdout receives operator text. The banner's stdout-only nature is not fixed. | Not satisfied: the split remains; a stdout-only capture still shows the effective tier without the override warning. |
| **Pass-6/7 B-lane thread** | Resolves it: one consent channel. | Partially addresses it; still splits authority across two streams. | Re-opens it unchanged. |
| **Back-compat** | Banner tests repoint stdout→stderr (mechanical); WARNING test unchanged. | Banner tests unchanged; but program-output tests may now see an extra line on stdout when an override is active — a *new* conflation to pin. | Zero churn; zero fix. |
| **Verdict** | **RECOMMENDED.** | Rejected: puts operator consent into the program's data stream. | Rejected: leaves the consent surface ambiguous. |

### Batch + fixture — **P7-B4b**

- **Batch:** P7-B4b (decision first; then the channel change to `bannerLines`/preamble + the WARNING).
- **Fixture / test:** `TestServeConsentOnStderr` — start serve with a contradicting `--deployment`, capture stdout and stderr separately, and assert: (i) the banner lines and the `WARNING: … overrides world …` line are **all on stderr**; (ii) `stdout` contains **only** program `print` output (drive a route that prints) and never the banner; (iii) the WARNING is still present exactly once.
- **Rides along (optional):** P7-016's `time:` banner line (the `Time` case in `capabilityPlain` and/or `"  time: " + rt.gym.TimeSource()`) lands with this decision or in the P7-B5 consent/doc tail — either way it must be on the same (stderr) channel.
- **Doc:** state the rule once — *stdout is program output; stderr is operator/consent/diagnostic* — in `docs/GRAMMAR.md` beside the serve consent description and in the serve banner comment.

**Decision required before code:** confirm option (a). If ratified, P7-B4b is a small mechanical change plus the test repoint above.

---

## P7-B4c — Reservation vs behavior (P7-013; companion to P7-B3)

This note does **not** choose the reservation semantics; P7-B3 does (D-2 offers "make the reservation real" vs "sharpen the prose"). What this note fixes is **where the prose lands** and the guarantee that must be stated either way.

- **If P7-B3 chooses the behavior branch (a) — make the reservation real** (hold the declared bound ticks before the first body step, or affordability-check the actual trip cost): the prose is fixed **in that batch**, because the documented guarantee changes. `interp/interp.go` and `runtime.c` comments and `docs/GRAMMAR.md` IT-2 are updated to describe the now-real reservation. P7-B4c only records the chosen semantics here.
- **If P7-B3 chooses the prose-only branch (b) — sharpen the prose** to "loop-step ticks only; body fuel is charged from the remaining/global budget": the prose fix is the work item and **lands here**, in the design lane, as the P7-B4c deliverable (three comment/doc sites, no behavior change).
- **Either branch must state the partial-effect guarantee explicitly**, because the current text ("never halfway through a partial effect") is what C2 contradicted: `belay run --fuel 8` on `for i in 0..2 at_most(2) { print(i) }` printed `0` then `E_FUEL`. The decision must say, in one sentence, whether a loop body may apply an effect before `E_FUEL` (and if not, the reservation must be sized to prevent it).
- **Acceptance:** a fixture that pins the chosen contract — either "no partial effect before fail" (behavior branch) or "documented partial effect with `E_FUEL`" (prose branch). Either way it is bounded by the global fuel ceiling and `at_most`, so it grants no runaway.

---

## P7-B4d — Parity canonicalization (P7-012; companion to P7-B3)

The `evalFor` / `bel_rt_loop_trips` divergence came from **two independently written span computations**. The canonicalization removes the second source of truth without merging the two implementations (they are in different languages by necessity).

- **One canonical definition, in spec:** `trips(lo, hi) = 0 if hi <= lo else min(uint64(hi) - uint64(lo), INT64_MAX)`; then `trips > bound ⇒ BoundExceeded`, evaluated **before any body step**. This is exactly the C tier's current arithmetic, adopted as the documented rule.
- **Two implementations, agreeing by construction:** the interpreter mirrors the definition verbatim; the C back end keeps `bel_rt_loop_trips`. Both are tested against the same canonical fixtures so a future edit to one that drifts is caught by the differential harness, not by a reviewer.
- **`at_most(N)` counts trips, not header ticks.** State it once so IT-2's "header-tick" phrasing and the trip guard cannot be read as two different quantities.
- **Acceptance:** `-2^62..2^62 at_most(2)` refuses in **both** tiers (interpreter must fail closed like the compiled binary); a normal range and `at_most(3)` remain green. The literal `MinInt64..MaxInt64` form is **inexpressible** (`9223372036854775808` is out of range) — recorded as a language note, not a reason to keep two semantics.

---

## Dependencies and sequencing

- **P7-B4a** is independent and highest-priority; it can land before or after the mechanical batches, but no code lands before the note.
- **P7-B4b** is independent; it also carries the optional P7-016 `time:` line.
- **P7-B3** (trip arithmetic + fuel) *depends on* **P7-B4d** (canonical definition) and **P7-B4c** (reservation decision): the batch implements the notes. P7-B4c's prose fix lands in B4 **only** under the prose-only branch.
- **P7-B5** (consent/doc tail) carries P7-016/P7-018/P7-024; P7-B4b may absorb the P7-016 line if it lands first.

## Bottom line

- **P7-B4a — mass expiry (P7-015): RECOMMENDED (a), a harness-owned expiry clock.** Split the logical clock; expiry reads the harness request counter only; present the sum so `clock.now` values are unchanged. Restores D-T-c, keeps R4 determinism, minimal fixture churn. Batch **P7-B4a**; fixture **`p7_b4a_mass_expiry.belay`** (`session_ttl_seconds 60`) — a public `clock.now` spin must not expire a live cookie, while a request count past TTL still must.
- **P7-B4b — consent-channel split (P7-D2-06/P7-017): RECOMMENDED (a), all consent-relevant lines to stderr.** Banner and override WARNING co-located on the operator stream; stdout reserved for program output. Batch **P7-B4b**; test **`TestServeConsentOnStderr`**.
- **P7-B4c / P7-B4d** are the companion notes P7-B3 implements: reservation prose lands here only under the prose-only branch; trip arithmetic gets one canonical spec definition and two agreeing implementations.

---

*Provenance: design-note-only; no `belay` source or test touched. Reads were read-only against `0ebb616`. Written as `agent:implementation-specialist` (Phase B design lane) per AGENTS.md §4. Staged under `Projects/.redteam/pass7/`; the lead copies it into `belay/.redteam/pass7/` when the source tree is free (`.redteam/` never staged with code).*
