# Design — the JSON-body-binder catch-up

The compiled tier's last named divergence. This is the design note, not the
implementation: it fixes what the binder must do, why it should be a
schema-directed parser rather than a general JSON DOM, what the emitter must
emit, how the work lands in increments, which parity cells pin it, and the
open owner decisions.

Owner thesis (the arc): **the compiled tier sits at the same point as the
interpreter.** The JSON body binder is the last named divergence — the
Frontends page's stated honest limit, and the `E_BUILD` on any route declaring
a `body` schema. After it, "compile your backend and ship the binary" is true
for real APIs over the write path.

Read order for the implementing lane: this note, then
`interp/route.go` (`bindBodyRecord`/`bindBodyValue`/`bodyFieldErr`),
`cmd/belay/jsonbody.go` (the adapter decoder and the caps),
`cmd/belay/serve.go` (the dispatch path + `readJSONBody`), `backend/route_emit.go`
(`deriveRoutePlan`), and `backend/runtime/serve.c` (the dispatcher +
`bel_rt_serve_route_dispatch`).

---

## §0 The thesis

The C-parity arc (`.redteam/design-c-parity-arc.md`) closed with zero skips:
the six-world matrix (`fs-sandbox`, `fs-real`, `scratch`, `secrets`, `network`,
`response`) hard-asserts, and compiled Hx is at full parity. But parity is
scoped to the **response** half of the HTTP surface. The **request** half has
one named hole: a route that declares a `body` schema is refused at build with
`E_BUILD` (`backend/route_emit.go` `deriveRoutePlan`), so the compiled serve
binary can answer form routes and JSON-*response* routes, but cannot accept a
typed JSON request body.

The interpreter already binds JSON bodies end to end. `cmd/belay/serve.go`'s
`handle` decodes a declared body into the neutral `interp.JSONValue` tree
(`readJSONBody`), then `in.RunRouteAuthJSON(...)` binds the tree against the
schema through `bindBodyRecord`/`bindBodyValue` (`interp/route.go`). Taint is
**static-only** (`construct/taint.go:14-15`): the wrapper is a check-time
property; the runtime sees a plain `StringValue` for a `Tainted<String>` leaf.
The compiled tier must reproduce exactly this behavior — same error shapes,
same taint story, same bound record — or a body route diverges on the wire.

The catch-up is the **write path** parity: a POST/PUT with a JSON object in,
through the checker's taint and type rules, out the same `Reply`/`Result`/`Hx`
response both tiers already agree on. That is what makes the shipped binary a
real API server, not just a read-only door.

This note recommends a **schema-directed parser** (§2) over the alternative of
vendoring a general JSON library, and it records the taint-discharge decision
(§1): no runtime taint bit, because the checker's static discharge is
sufficient and the interpreter's runtime already proves it.

---

## §1 What the binder must do (from the interpreter's semantics, read not guessed)

The compiled binder is a **second copy** of `interp/route.go`'s body-binding
half. It must reproduce the interpreter's behavior byte-for-byte on the wire.
The facts below are read from the reference, not inferred.

### The dispatch seam (`cmd/belay/serve.go` `handle`)

For a route with `BodyType != nil`, in order:

1. **Content-Type gate.** `jsonRequestContentTypeOK`: an *absent* header is
   treated as JSON (many clients omit it); an explicit `application/json` with
   optional parameters (`; charset=...`) is accepted; any other explicit type
   is **415 `UnsupportedMediaType`** — never guessed. (The compiled tier must
   strip `;params`, trim, and compare the media type case-insensitively.)
2. **Read + bound.** `readJSONBody` caps the body at `serveMaxJSONBytes = 1 MiB`
   via `http.MaxBytesReader`; an oversized body is **413 `PayloadTooLarge`**.
3. **Decode.** `decodeJSONBodyBytes` (`cmd/belay/jsonbody.go`) parses the
   document into `interp.JSONValue`, enforcing **during the walk**: depth cap
   `serveMaxJSONDepth = 8`, array cap `serveMaxJSONArray = 1024`, duplicate
   object keys refused, one top-level value only (a trailing token refused),
   and every number kept as its **raw JSON text** (never truncated) so the
   binder can refuse a fractional Int. Any failure is **400 `BadRequest.json`**.
4. **Bind.** `in.RunRouteAuthJSON(...)` → `bindRouteArgs` → `bindBodyRecord`.

### The schema binder (`interp/route.go`)

`bindRouteArgs` special-cases the synthetic `body` parameter (`p.Name == "body"
&& rt.BodyType != nil`): supplying `--param body=...` is a JSON body fault; a
nil body for a body-declaring route is a JSON body fault ("the request carried
no JSON body"). Then `bindBodyRecord` walks the declared schema against the
decoded tree:

- **Top level must be an object** (`v.Kind != JSONObject` → "must be a JSON
  object").
- **Every declared field must be present** (missing → "is required; the JSON
  object is missing it").
- **No undeclared key** (any member not in the schema → "is not a declared
  body field"). This is fail-closed: unknown keys are client faults, symmetric
  with the parameter binder's unknown-parameter refusal.
- **No null** (`v.Kind == JSONNull` → "may not be null; every declared field
  is required").
- **Runtime depth backstop** at 64 (the transport already caps at 8; this is a
  fail-closed guard for a direct caller).

`bindBodyValue` types one leaf against the declared type graph:

| declared type | accepted JSON | failure text (→ 400) |
| --- | --- | --- |
| `Tainted<String>` (or `String` + `taint`) | JSON string | "must be a JSON string"; a **clean** `String` leaf is refused as a checker backstop |
| `Int` | JSON number, integer | "must be a JSON integer" / "is not a 64-bit integer" (a **fractional** number is refused, never truncated) |
| `Bool` | `true`/`false` | "must be `true` or `false`" |
| `Decimal<scale>` | JSON number fitting the scale | "does not fit `Decimal<scale>`" (exact capture; CLEAN, the Int precedent) |
| `List<E>` | JSON array; each element binds as E | element failure named by path (`field[0]`) |
| named body reference | JSON object; recurses | nested-schema failures |

Every failure is `bodyFieldErr` → `belayerr.Runtime(...).MarkJSONBodyFault()`.
The serve adapter maps `IsJSONBodyFault()` to **400 `BadRequest.json`**.

### The parity contract — exact statuses and bodies

`writeRouteError` (`cmd/belay/serve.go`) renders every coarse failure as
`Content-Type: application/json` + `{"status":N,"error":"MSG"}\n`. The full
table the compiled binder must reproduce:

| condition | status | error literal |
| --- | --- | --- |
| wrong/unsupported Content-Type | 415 | `UnsupportedMediaType` |
| body > 1 MiB | 413 | `PayloadTooLarge` |
| malformed JSON / empty / trailing token / duplicate key / over-depth / over-array | 400 | `BadRequest.json` |
| body supplied as `--param body=` | 400 | `BadRequest.json` |
| body-declaring route, no body sent | 400 | `BadRequest.json` |
| not an object / missing field / unknown field / null field / mistyped leaf / fractional Int / Decimal-scale mismatch | 400 | `BadRequest.json` |

Note the two *distinct* 400 literals: the compiled dispatcher's existing
`bind_param` failure already answers `BadRequest.parameter` (typed **path/query**
params); the JSON body is a separate namespace answering `BadRequest.json`. The
binder must not collapse them.

### The taint story at runtime — the recorded decision

**Static discharge is sufficient; the compiled runtime needs no taint bit.**
`construct/taint.go:14-15` states the wrapper is entirely static — "the
interpreter and the C backend never see a wrapper." The interpreter's
`bindBodyValue` returns a **plain `StringValue(v.Str)`** for a `Tainted<String>`
leaf; the taint is carried into the body's type environment by the *declared*
field type, and the checker (not the runtime) refuses any flow of that tainted
value into a non-taint-accepting position. The compiled binder therefore emits
a plain `bel_val` string for a string leaf, and the emitted body function's own
checker-verified typing does the rest.

**Design decision (recorded):** the runtime value model (`bel_val`) gains *no*
taint tag. The static discharge at check time is the whole taint mechanism; the
compiled tier inherits it by lowering a checked program. The only runtime trace
of taint is the checker's refusal of a clean `String` leaf, which the binder
reproduces as a fail-closed backstop for a hand-built program (the interpreter
does the same — see `bindBodyValue`'s clean-String case).

### The `JSON` response flag

Already landed in increment 3a: a body-declaring route's 200 is
`application/json` (`writeRouteResult`'s `jsonBody = route body declared ||
resp.JSON`; the compiled `route_result.json` + `bel_http_response.body_type_json`
carry the same flag). Nothing to re-do — the binder arc just makes
`body_type_json` reachable on the request side, which already gates the
response Content-Type.

---

## §2 The design — schema-directed parsing (the recommended shape)

The interpreter's two-phase shape (a general JSON DOM parser + a separate
schema walk) is a consequence of the Go stdlib giving it `encoding/json` for
free. The compiled tier has no such parser, and importing one is a real cost.
The recommendation is to **not** build the interpreter's two-phase shape in C,
but to emit the declared body schema as a table and parse the request body
**against the schema** directly.

### The shape

The emitter (§3) emits, per body schema, a static C table: field names in
declaration order, each with a type tag and — for `List<E>` and `Decimal<scale>`
— its element type/scale. The runtime's binder is a small pull/binding parser:

1. Walk the JSON body tokens (the request body is already in the receive
   buffer; `req->body`/`req->body_len` are the exact bytes).
2. At each object, walk the schema's fields: match each member key against the
   declared names, bind the value by its tag, **refuse an unknown key inline**
   (no declared name matches it) and **refuse a duplicate** (a declared name
   already bound), and at the end **refuse a missing declared field** (any
   declared name never seen).
3. A `List` tag descends into the array, binding each element by the element
   tag; a named body reference descends into that schema's table. Depth is
   counted, array length is counted, and both are capped.
4. Every number is captured as its raw text so `Int` can refuse a fraction and
   `Decimal<scale>` can refuse a scale mismatch exactly as the interpreter does
   — no truncation, no float, ever.

There is **no intermediate DOM**. The bound values are constructed directly as
`bel_val` (`BEL_RECORD` with `type_name` = the schema name, `fields` in
declaration order — matching the interpreter's `RecordValue`; `BEL_LIST`;
`BEL_INT`/`BEL_BOOL`/`BEL_STRING`/`BEL_DECIMAL` leaves).

### Why this shape (the trade-off)

- **Smaller.** ~300 lines for the directed parser versus ~600+ for a general
  parser plus a tree representation plus a second bind walk. The schema *is*
  the grammar, so the parser has no general-object case to handle.
- **No intermediate DOM.** Nothing to allocate per request beyond the bound
  values themselves; the interpreter's `JSONValue` tree + `seen` maps never
  exist here.
- **Fail-closed by construction.** Unknown/missing/mistyped is refused *during*
  the walk, at the first offending byte, rather than discovered in a second
  pass. There is no state where a value exists but has not been schema-checked.
- **The bounds discipline carries over.** The input cap is already enforced at
  the HTTP parse layer (`BEL_HTTP_MAX_BODY = 1 MiB` on `Content-Length`, in
  `bel_rt_http_parse`); the directed parser adds only the two caps the
  interpreter's decoder adds — a nesting-depth cap (mirror `serveMaxJSONDepth
  = 8`) and an array-length cap (mirror `serveMaxJSONArray = 1024`). The
  output-render cap `BEL_ROUTE_JSON_MAX` (also 1 MiB) is unchanged and still
  bounds the response side.

### The honest alternative, assessed

Vendor a C JSON library (jsmn, cJSON, …) and reproduce the interpreter's
two-phase shape: parse to a DOM, then walk the schema over it. The
vendored-pins discipline **does** exist — monocypher and picohttpparser are
already in `backend/runtime/vendor/` — so this is a precedented move, not a new
one. But:

- a general parser + DOM + schema walk is strictly more code to audit than the
  directed parser, for no parity benefit (the directed parser reproduces the
  same accept/refuse set);
- a DOM reintroduces the allocation surface the interpreter pays and the
  compiled tier has so far avoided (the compiled serve tier's whole ethos is
  the bounded, no-DOM renderer already in `serve.c`);
- the directed parser fails closed at the schema boundary, where a DOM parse
  would first accept *any* well-formed JSON and only then reject it — a wider
  acceptance surface before the check.

**Recorded trade-off:** the schema-directed parser is the recommendation
because it is smaller and tighter for this exact use. If the owner later wants
a general JSON surface (e.g. a `body_json(schema)` response-decode on the
compiled net tier — see `interp/net.go` `dispatchResponse`, which already
reuses `bindBodyRecord`), the schema tables are the same primitive the net
decode would need; the directed parser is not a dead end.

---

## §3 What the emitter must emit

`deriveRoutePlan` (`backend/route_emit.go`) today refuses any `rt.BodyType !=
nil` with `E_BUILD` — it "never inspects the body's value type" (the 3b
report's words) because it never reaches it. The change is to make it inspect
and emit.

### The data the emitter has

- `rt.BodyType` is the nominal schema name — a `syntax.Type` with
  `Kind == TypeName` and no args (the checker enforces this shape,
  `check/bodydecl.go` `routeBodyParams`).
- `prog.Bodies` is the project-wide schema table (`interp.Program.Bodies`,
  `map[string]*syntax.BodyDecl`). Each `BodyDecl` has `Fields []FieldDecl`
  (`Name`, `Type *syntax.Type`, `Taint bool`, `Claim`).
- The route's `body` parameter is synthetic: `interp/program.go` appends
  `syntax.Param{Name: "body", Type: rt.BodyType}` to `Fn.Params`. So the
  emitter currently *would* classify it in `deriveRouteParam` and hit the
  "cannot emit" fallthrough — it never does only because `deriveRoutePlan`
  refuses first.

### What to emit (per schema, read from `prog.Bodies`)

A static body-schema table. Per field, a type tag the runtime parser reads:

| field type | emitted tag + payload |
| --- | --- |
| `Tainted<String>` / `String` (+taint) | `BEL_BODY_STRING` (taint is a checker fact; no runtime tag) |
| `Int` | `BEL_BODY_INT` |
| `Bool` | `BEL_BODY_BOOL` |
| `Decimal<scale>` | `BEL_BODY_DECIMAL` + the integer scale |
| `List<E>` | `BEL_BODY_LIST` + the element type (recursively one of the above or a nested body ref) |
| named body reference | `BEL_BODY_RECORD` + the referenced schema's table |

The table carries field names in declaration order and, for `List`/nested
references, the nesting depth the parser walks. Because the checker refuses
recursive body schemas (`check/bodydecl.go` `walkBodyRefs`), the schema graph
is a finite DAG: the emitter can lay out the tables in a fixed order and emit
each schema once, with a reference-counted depth so the parser's depth cap
matches `serveMaxJSONDepth = 8`.

### The route-entry change

The body is a **separate namespace**, not a request parameter. The cleanest
emission mirrors the interpreter's structure: the route entry gains a
`body_schema` field (a pointer to that route's schema table, `NULL` for form
routes), parallel to `BodyType` on the interp `Route`. The `body` synthetic
parameter is **not** emitted as a `bel_route_param` — it never participates in
path binding — so `bel_param_kind` needs no new member; instead the dispatcher
reads `entry->body_schema` and, when non-NULL, runs the binder to produce the
body record and appends it to the bound `vals` in the position the emitted body
function expects (the last parameter, matching the synthetic-append order in
`interp/program.go`).

### The specific edit

`deriveRoutePlan`:
1. Drop the `rt.BodyType != nil` refusal.
2. When `rt.BodyType != nil`, resolve `prog.Bodies[rt.BodyType.Name]` (a miss
   is impossible after the checker, but keep the fail-closed `E_BUILD` if a
   hand-built program presents one), emit that schema's table, and set the
   route entry's `body_schema`.
3. Skip the synthetic `body` parameter in `deriveRouteParam` (do not classify
   it), so the emitted body function still receives it positionally from the
   dispatcher's binder.

`emitRouteWrappersAndTable` then emits the schema tables above the route table,
and the route entry's new `body_schema` member names the table (or `NULL`).

---

## §4 The implementation chain

Land-commit-report-STOP sized increments, honest LOC. The cross-lane boundary
is fixed: **`backend/` owns the emitter and the runtime; `interp/` is
read-only** — the interpreter is the reference and must not change. The three
increments:

### Increment 1 — the C binding parser + the schema emission (~400–500 LOC)

- `backend/runtime/` gains the schema-directed parser (a new `body_bind.c` or a
  section of `serve.c`): the pull/binding walk, the type tags, `List`/nested
  descent, raw-number capture, the depth/array caps, duplicate/unknown/missing
  refusal, and the `bel_val` record/list/leaf construction.
- `backend/runtime/belay_rt.h` gains the schema-table types (the `bel_body_*`
  tag enum, the field/schema structs) and the `body_schema` member on
  `bel_route_entry`.
- `backend/route_emit.go` gains the schema-table emission and the
  `deriveRoutePlan` change (§3).
- `bind_param`/`bel_rt_serve_route_dispatch` gain the body-binding call for
  `entry->body_schema != NULL`, producing the record and appending it to `vals`.
- ASan in the same commit (the banked rule): an `asan_body_bind_test.go`
  covering the parser over malformed/oversized inputs.

### Increment 2 — the error-parity + the taint-discharge decision landed (~150–250 LOC)

- The dispatcher's Content-Type gate (415 `UnsupportedMediaType`), the
  oversized-body 413 `PayloadTooLarge` path, and the JSON-content failures all
  answering **400 `BadRequest.json`** (distinct from the existing
  `BadRequest.parameter`).
- The clean-`String`-leaf backstop, the fractional-`Int` refusal, and the
  `Decimal<scale>` exact-capture, each reproducing the interpreter's message
  shape on the operator log (the network body stays the coarse literal).
- The taint-discharge decision recorded here in §1 is honored in code: the
  parser emits plain `bel_val` strings; no taint tag is added to `bel_val`.
- The `E_BUILD` refusal test (`TestRouteBodyRefusedAsLaterLink`) flips to an
  emit-success pin for the same `routeBodyProgram`, asserting the emitted C
  carries the schema table.

### Increment 3 — the parity cells + the claim-strikes (~100 LOC)

- The new parity cells (§5) in `backend/parity_test.go`.
- The claim-strikes: the Frontends honest-limit lines in
  `sitegen/pages.go` (§04 "Honest limit" and §06's "remaining honest limit is
  the JSON body binder") are rewritten to "ships on both tiers" once the cells
  hard-assert; any `GRAMMAR`/`route_emit` comment claiming the body binder is
  "a later link" is struck in the same commit (the REFERENCES drift-pin rule —
  the lane that lands the change updates the affected block, here `backend`).
- The `backend` block (`docs/agent/blocks/backend.md`) line 18's "a
  `body`-declaring route refuses with `E_BUILD` until the compiled JSON body
  binder lands" is struck.

The arc is closed when `deriveRoutePlan` no longer refuses a body route and the
six-world matrix (now including the body cells) hard-asserts with zero skips.

---

## §5 The parity cells

The new cells land in `backend/parity_test.go`'s `world/response` subtest, the
same `runRespCell` pattern (drive the SAME request through both doors, diff the
canonicalized wire; `known != ""` marks a red cell that skips until its
increment deletes it). The new cells need a **request body**, so
`parityRequest`/`parityExchange` grow a body+method variant (today they are
GET-only, no body — `serve_parity_test.go` `parityRequest`). The cells:

1. **Happy path (typed binding).** A body route returning a value read from the
   bound record (the `t1_body_run_ok.belay` shape: `body NewClaim` with
   `Tainted<String>`/`Int`/`List<Tainted<String>>`, body reads `body.value`).
   Both doors answer byte-identically — the bound Int, the record JSON, and the
   derived `application/json` Content-Type.
2. **Each error shape** (each → the exact status + literal from §1):
   - malformed JSON → 400 `BadRequest.json`
   - unknown field → 400 `BadRequest.json`
   - missing field → 400 `BadRequest.json`
   - mistyped field (string where Int declared; a fractional Int) → 400 `BadRequest.json`
   - oversized body (> 1 MiB) → 413 `PayloadTooLarge`
   - depth cap (a body nested past 8) → 400 `BadRequest.json`
   - wrong Content-Type (`text/plain`) → 415 `UnsupportedMediaType`
3. **The taint pipeline end to end** — the onboarding pattern compiled: the
   `hx_fragment_route.belay` shape, a `body Note { text: Tainted<String> }`
   route that composes `Hx.fragment(html: "...${body.text.html()}...")`. This
   is the write-path analogue of the already-pinned `hx_fragment_route`
   corpus fixture, driven through the **compiled** door: the tainted JSON
   field → `.html()` → `Hx.fragment`, asserting the `text/html` wire is
   byte-identical to the interpreter's. This cell is the arc's "it ships"
   proof: taint in, escaped fragment out, on the compiled tier.

The green cells (reply-ok, hx-fragment, …) stay as they are; the new cells are
added beside them and start red (skip with a name) in increment 2, then
hard-assert in increment 3 when the emitter + binder land.

---

## §6 The owner menu

The open decisions, each with a recommendation:

1. **The input bound — `BEL_ROUTE_JSON_MAX` value / reuse.** The body input cap
   is already `BEL_HTTP_MAX_BODY = 1 MiB` (the Content-Length check in
   `bel_rt_http_parse`). `BEL_ROUTE_JSON_MAX` is the *output* render cap, also
   1 MiB, aliased to `BEL_HTTP_MAX_BODY`. **Recommendation:** reuse the one
   1 MiB constant for both input and output — no new number to name, and the
   interpreter's `serveMaxJSONBytes`/`serveMaxFormBytes`/db-wire bound are all
   1 MiB too, so the compiled tier inherits the same single bound. Do **not**
   introduce a separate `BEL_BODY_JSON_MAX`.

2. **The depth cap.** The interpreter decodes at `serveMaxJSONDepth = 8` with a
   64 backstop in `bindBodyRecord`. **Recommendation:** mirror 8 as the parser's
   declared nesting cap (a table constant, not magic), and keep a fail-closed
   backstop at 64 for a hand-built emitted table. The schema graph is
   check-time finite (recursion refused), so 8 is also the *declared* depth the
   emitter can validate statically.

3. **Do lists/objects nest in body schemas today?** **Yes — checked.** The
   checker's `validateBodyField` (`check/bodydecl.go`) admits: `Tainted<String>`,
   `Int`, `Bool`, `Decimal<scale>`, `List<E>` (E = any of those or a **named
   body reference** — so `List<SubBody>` nests), and named body references
   (nested objects). The *only* refused nesting is `List<List<...>>` ("nested
   arrays are not part of v1"). **Consequence:** the parser must support both
   nested-object references and `List<named-body>` — the depth cap is
   load-bearing, and §2's schema-table layout must handle the DAG, not a flat
   record. (This is already in §2/§3; the owner only needs to ratify that the
   v1 flat-records shortcut is **not** available.)

4. **Oversized-body status parity.** The compiled tier's HTTP parse layer
   already answers 413 `PayloadTooLarge` for `Content-Length > 1 MiB` (the
   interpreter's `http.MaxBytesReader` → 413). **Recommendation:** reuse that
   parse-layer 413 verbatim — the binder never sees an oversized body because
   the parse already refused it — and pin the cell that a body just over 1 MiB
   answers the same 413 in both tiers. The one gap to *name* (not fix here):
   a chunked body is still not decoded on the compiled tier (`serve.c`'s
   CHUNKED deferral), so a chunked JSON body reads as an empty body → 400
   `BadRequest.json` rather than the interpreter's decoded result. Document it
   as a transport residual in §7, not a binder bug.

5. **Taint at runtime — ratify the static discharge.** §1 records it: no
   `bel_val` taint tag; the checker's static discharge is the whole mechanism;
   the binder emits plain strings. **Recommendation:** ratify, and pin it in
   the onboarding cell (§5.3), which proves a tainted body field survives to
   `.html()` and cannot reach a fragment unescaped on the compiled tier.

---

## §7 Scope guards

What NOT to build in this arc:

- **No general JSON DOM.** The schema-directed parser binds against the emitted
  schema directly (§2). No general object/array value, no arbitrary-key map, no
  `jsonValue` tree.
- **No streaming/incremental parse.** The body is fully buffered (the
  `BEL_HTTP_MAX_BODY` Content-Length bound makes this honest); the parser walks
  the buffered bytes once. No chunked decoder (that is a pre-existing transport
  deferral in `serve.c`, §6.4, not a binder task).
- **No content-negotiation beyond the existing shape.** Absent header → JSON;
  `application/json` (with params) → accepted; anything else → 415. No
  `application/x-www-form-urlencoded` coexistence on a body route (the
  interpreter reads one body kind per route — "one route is one body kind").
- **No runtime taint tracking.** The static discharge is the design (§1); the
  runtime value model is unchanged.
- **No performance work.** The compiled serve is single-threaded and serialized
  by design; the binder's cost is one walk over a bounded buffer. No allocation
  tuning, no arena plumbing beyond what `bel_val` construction already does.
- **No net-tier body decode.** `interp/net.go` `dispatchResponse`'s
  `body_json(schema)` (the response-side decode) is a *separate* future link
  and is out of scope; this arc is the **route request** binder only. (The
  schema tables it emits are the same primitive the net decode will reuse
  later — §2's "not a dead end.")

---

---

## §8 The close-out (2026-12-21)

The arc landed — the three increments as designed, the compiled tier caught up
the day after the launch post's honest list named the hole:

- **Increment 1** (`e60a5eb`): the schema-directed parser — the emitted schema
  tables (`deriveRoutePlanBody`, the post-order DAG) and the 1,344-line bounded
  pull parser (`backend/runtime/body_bind.c`, `bel_rt_body_bind`), the
  `body_schema` route-entry member, the dispatcher wiring, and the ASan harness
  (`backend/asan_body_bind_test.go`) in the same commit, per the banked rule.
- **Increment 2** (`49e5523`): the wiring + the flip + the parity — the
  dispatcher's gates mirror `cmd/belay/serve.go`'s `handle` (the Content-Type
  gate, the 413 at the HTTP parse layer, the 400 `BadRequest.json` namespace
  distinct from `BadRequest.parameter`), the `E_BUILD` refusal flipped to the
  emit (`TestRouteBodyRefusedAsLaterLink` → the emit-success pin), the
  operator-log shapes (`body_refuse`), the static-discharge taint story honored
  (plain `bel_val` strings, `bel_str_html` the discharge's runtime face), and
  the parity harness's 13 body cells in `world/response` — green the day they
  landed, no red-then-green gap.
- **Increment 3** (this commit): the claim-strikes + the close. The Frontends
  page's honest-limit lines state the shipped truth (both tiers bind at full
  error parity; the remaining compiled-tier limits are the named ones — net
  refuses at build, a chunked request body reads as empty, the serve loop is
  serialized), the launch post's "Not true yet" list drops the binder, the
  GRAMMAR wire-parity claim names the body cells, and `current.md` moves the
  arc to landed.

**The divergence list is empty.** The compiled tier's named divergences: AP-2
closed `identity.login`, the C-parity arc closed the six-world matrix, and the
body binder — the last named divergence, this note's thesis — closed here. The
request half of the HTTP surface is at parity with the response half already
was. "Compile your backend and ship the binary" is true for real APIs over the
write path, as §0 put it.

**The recorded corner** (duplicate keys that are both UNdeclared), documented
as door-local: the interpreter's decoder refuses the duplicate at the second
occurrence (decode-level); the directed parser refuses the unknown key at the
FIRST occurrence — it refuses an undeclared key inline, before the repeat
exists in the bytes it has read, and reconciling would mean a full pre-scan
against the schema-directed shape. The wire is the identical 400
`BadRequest.json`; the operator-log wording is door-local by the recorded
disposition. Documented in `docs/agent/blocks/backend.md` and pinned wire-only
by the `body-duplicate-unknown-key-corner` cell.

**Gates at close:** `go build ./...`; `go test ./backend/ ./sitegen/ -count=1`;
`go run ./cmd/belay test` → 163/163 pinned verdicts; `go vet ./...`.

*Sanity at close: the corpus 163/163 green, the six-world parity matrix (now
including the body cells) hard-asserts with zero skips. The note is committed —
it rode `e60a5eb`; this close-out rides the increment-3 commit.*
