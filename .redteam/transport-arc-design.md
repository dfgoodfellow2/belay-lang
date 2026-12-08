# The Transport Arc — JSON request binding and a typed response surface

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-11-30. No repository change; no code has been generated from this note. The arc opens with this note: the lead and user ratify §3 and §6 before any batch starts. Nothing under `Personal/belay` was modified during recon.

**Status:** DRAFT — NOT APPROVED (design note, 2026-11-30).
**Repo:** `~/Projects/Personal/belay` @ `553c0b9` (IT-4, "bounded forms are the tested truth"), read-only recon; the working tree was not touched.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — sessions 92–99: the north star (92); the narrow kernel, consistency-not-legitimacy, closed ≠ enforced (93); the RUN arc and the ratified **D-ROUTE / D-RESP / D-DISPATCH / D-SESS / D-NET** decisions (95–96); the pass-6 pre-auth-oracle fix (97); the trust arc's attested tiers (98); the iteration arc's `at_most` as the tested bound (99), which names the transport arc as "the smallest next arc for the web-backend goal."
**Inputs (read-only):** `interp/route.go` (`bindRouteArgs`, `bindRequestValue`, `MapRouteResponse`, `RouteStatus`); `cmd/belay/serve.go` (`handle`, `run`, `requestParams`, `writeRouteError`, `serveMaxFormBytes`); `docs/GRAMMAR.md` RUN-1/RUN-2 (D-ROUTE, D-RESP, the transport mapping, the cookie mint); `docs/DATA-PLANE-AUDIT.md`; `syntax/base.go` (Base enums incl. `DbError`).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the request seam (JSON bodies) and the response seam (a typed status/header surface) for the already-landed `belay serve`. **Not in scope:** the session/CSRF design (landed), the data plane (landed), TLS/public bind (a named future arc), streaming, multipart, CORS, and a general web framework.

---

## 0. The frame in one page

**Two gaps, one boundary.** Belay's route surface today accepts request data from exactly three places — path `:params`, the query string, and a bounded URL-encoded form body — and answers with five coarse statuses (200/400/401/403/404/500) rendered as `text/plain` on success and one fixed JSON envelope on failure. That is the right *floor*: request strings are tainted by type, typed params parse or fail, identity is harness-sealed, and errors get less informative outward. But a real client — a browser `fetch`, a typed SDK, an `application/json` POST — sends a **nested JSON body** and expects **201/204/409/422**, a `Location` header on create, and `application/json` back. The gap is not "Belay cannot serve HTTP" (RUN-2 landed it); it is **"Belay cannot speak the JSON dialect, and its response vocabulary is five statuses wide."**

**One principle governs every choice: the narrow kernel.** Every widening of the trusted base must pay for itself (session 93). So this arc adds the *least* surface that closes the gap:

- **Request:** a **declared `body` schema**, not an ad-hoc decoder. It enters the taint system exactly like a route parameter (every string leaf is `Tainted<String>`; numbers parse-or-400), so "HTTP input is hostile" stays a type fact and `check ⇒ dispatchable` stays literally true.
- **Response:** a **closed `Reply<T,E>` enum** that adds four statuses (`created`, `no_content`, `conflict`, `unprocessable`) as *cases*, never as a status integer or an arbitrary header map. Two existing `DbError` cases (`conflict`, `stale`) also map to 409, so the common case needs no new type at all.
- **Pagination:** the **existing `at_most` verb**, not a new pagination protocol.
- **Negotiation:** v1 is JSON-in/JSON-out *when the body is declared*; `Accept` negotiation is named-future, so there is exactly one rendering path.

**The one-line recommendation.** A nominal `body` declaration that binds a JSON object into a typed value with taint at the leaves; a closed `Reply<T,E>` Base enum with a case-per-status; `at_most` for page bounds; and a strict Content-Type discipline (`415` on mismatch, `nosniff` on every response). Nothing else.

**What the arc does not prove.** It does not prove the JSON parser is correct (stdlib/audited, like the SQL driver — the seam is the boundary, not the parser's internals). It does not make a public socket safe: TLS, a public threat model, and the consent-surface change are the deliberately deferred **public-bind** arc (session 96). It does not add streaming, CORS, compression, or multipart — each is a named future below. The guarantee is the same shape as the rest of Belay: *the unsafe request/response shapes cannot be written in the checked surface; the mechanism at the seam is small and named.*

---

## 1. The gap, precisely

### 1.1 The request surface today

The adapter (`cmd/belay/serve.go`) composes the parameter map in a fixed precedence — deployment defaults (`--param`), then the query string, then a URL-encoded form body, then the path segments, which win because they are the route's address (`requestParams`, `serve.go:1015–1044`). The form body is bounded by `http.MaxBytesReader(w, r.Body, serveMaxFormBytes)` with `serveMaxFormBytes = 1 << 20` (`serve.go:48–51`, `1029–1039`). A parse or bound failure is a client fault, never a 500 (`serve.go:865–874`).

That map then reaches **one** binder, `bindRouteArgs` (`interp/route.go:129–227`), which is the ratified D-ROUTE law:

- A request-bound `String` parameter MUST be declared `Tainted<String>`; a clean `String` is refused (the checker already rejects it at `E_TAINT`, and `bindRequestValue` refuses it again as a fail-closed backstop — `route.go:238–244`).
- `Int` parses via `strconv.ParseInt(raw, 10, 64)` and `Bool` accepts exactly `true`/`false`; a parse failure is a client-fault diagnostic naming the route and the parameter (`route.go:246–266`).
- `Principal<Role>`, `Session<State>`, and capabilities bind by declaration or by the harness; **request data aimed at any of them is a loud refusal** (`route.go:140–200`). Over HTTP, the Principal comes only from the cookie-resolved live session (the sealed mint), never from a param.
- An **undeclared** parameter is a loud refusal (`route.go:213–225`) — the binder does not silently ignore fields.

So the request seam is *typed at the top level only*. It has no notion of a structured body, no nesting, no arrays, and no JSON.

### 1.2 The response surface today

`MapRouteResponse` (`interp/route.go:343–365`) maps exactly one shape, `Result<T, E>`:

| Body value | Status |
|---|---|
| `Result.ok(v)` | 200 |
| `Result.err(AuthError.denied)` / `.expired` | 401 |
| `Result.err(AuthError.csrf)` | 403 |
| `Result.err(LookupError.missing)` | 404 |
| anything else (incl. other `Result.err`) | 500, `{"status":500,"error":"internal"}` |

The socket adapter reuses that mapping verbatim (`serve.go:971–974`). A 200 writes `Content-Type: text/plain; charset=utf-8` and `interp.Render(value)` (`serve.go:888–896`); a non-200 writes `Content-Type: application/json` and the fixed envelope `{"status":N,"error":"Code"}` (`writeRouteError`, `serve.go:1303–1309`). No response sets `X-Content-Type-Options` (grep: none). A session-bearing 200 sets the opaque `belay_session` cookie (`serve.go:975–991`).

The status vocabulary is exactly the constants in `interp/route.go:308–315`: `200/400/401/403/404/500`. There is no 201, 204, 409, 412, or 422, and no way for a route to set a header or a status other than through the generic 500/error path.

### 1.3 What a real client expects

A browser `fetch('/accounts', {method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({name, value})})` expects: the server to parse JSON; a **201** with a `Location` header on create; a **204** with no body on delete; **409** when a create conflicts with an existing key; **422** when the body is syntactically fine but semantically invalid; `application/json` on every body; and a `Content-Type: application/json` request to be rejected with **415** if the route does not accept JSON. The current surface can express none of these: the body is form-only, the success is 200 text/plain, and the only typed error channels are auth and lookup.

### 1.4 What already holds (so the arc does not over-claim)

- **Taint is a type fact, not a runtime tag.** D-ROUTE is ratified and pinned; this arc *extends* it to JSON leaves, it does not weaken it.
- **Coarse-outward is doctrine.** D-RESP (session 95/96) says errors get *less* informative at the network than at the check door; the anti-oracle rule makes a miss and an out-of-scope read the same answer. The new statuses must obey this, not opt out of it.
- **Preflight before body.** The pass-6 fix (session 97) moved the identity preflight **before** body parsing so an unauthenticated request cannot reach a parser (the pre-auth enumeration oracle). JSON decoding must land **after** `principalFailure`, in the same slot as today's `requestParams` (`serve.go:847–874`). This is load-bearing and must not regress.
- **The 1 MiB bound is an established shape.** The URL-encoded form is capped at 1 MiB (`serveMaxFormBytes`); a db-wire frame is capped at 1 MiB with the child surviving oversized input (`docs/GRAMMAR.md:3413–3418`; `docs/DATA-PLANE-AUDIT.md` frame-discipline table). The JSON body bound is the same bound, not a new policy.
- **`DbError` already carries the write-status vocabulary.** `syntax/base.go:86–97` declares `DbError { denied, conflict, stale }`. A write conflict is already an expected value, not a crash — so 409 does not need a new error *type*, only a new mapping row.
- **`at_most` is the tested bound.** IT-2 made `at_most` one word in two positions ("at most N"), a derived contract claim, and a fail-closed runtime guard. Pagination should reuse it rather than invent a cursor protocol.
- **The Base surface is tiny and security-shaped** (`syntax/base.go:1–30`): `Result`, `LookupError`, `ChanError`, `AuthError`, `DbError`, `TaskStatus`. A new `Reply` enum must earn its place beside them.

---

## 2. Best-in-class survey

The survey question: *how do real systems bind request bodies and shape response statuses, and which mechanisms can Belay adopt without importing a framework?* The design borrows mechanisms, not slogans.

### 2.1 Declared-schema binding (FastAPI/Pydantic, OpenAPI, serde, Elm decoders)

FastAPI derives request validation from Python type annotations and Pydantic models; the model *is* the schema, and the generated OpenAPI `requestBody` is the review artifact. Rust's serde derive turns a struct into a decoder; Elm's `Json.Decoder` makes the shape explicit in code. The common lesson: **the schema is one declared thing, and validation is derived from it, not written twice.** This is exactly Belay's existing route-parameter shape — the signature is the locally reviewable state, and the binder is shared between `check` and `run` (D-DISPATCH).

**What Belay takes:** the body is a *declared* shape, checked once, bound by one binder, and reviewable in the signature. **What it rejects:** runtime reflection and annotation magic — Belay has no reflection and no ambient types; the schema is spelled in the grammar.

### 2.2 Ad-hoc decode (Rails `params`, Express `req.body`, Go `map[string]interface{}`)

Rails merges query and form/JSON params into one `params` hash; Express leaves `req.body` as whatever the body-parser produced; Go's `json.Unmarshal` into `map[string]interface{}` erases the type. The lesson is the *convenience* — and its cost: **the type is erased at the boundary, so the route body re-validates by hand, and "is this field hostile?" becomes a question the programmer must remember.** Belay's whole thesis is that the misremembered check must be unwritable.

**What Belay takes:** nothing at the type level; the merged-params idea is explicitly rejected (see §3.1: a route is a form route *or* a JSON route, never both). **What it rejects:** the untyped blob.

### 2.3 Response surfaces (Rails `render status:`, Django `JsonResponse(status=)`, RFC 9457, gRPC codes)

Rails' `render json: x, status: :created, location: ...` and Django's `JsonResponse(data, status=201)` let the handler choose an arbitrary status integer and headers — flexible, and the source of the classic "the handler returned 200 for an error" bug. RFC 9457 (`application/problem+json`) standardizes an *error body shape* (`type`, `title`, `status`, `detail`, `instance`) but deliberately leaves the status surface open. gRPC replaces HTTP statuses with a **closed enum** of canonical codes (`OK`, `INVALID_ARGUMENT`, `ALREADY_EXISTS`, `FAILED_PRECONDITION`, …) and maps them to HTTP at the edge.

The lesson that matters for the narrow kernel: **a closed vocabulary of outcomes is safer than an open integer.** gRPC's codes are the closest analogue to what Belay wants: a small enum, not a `Response{status:int, headers:Map, body:any}`.

**What Belay takes:** a closed `Reply` enum (cases are the vocabulary) and RFC 9457's spirit — a stable, coarse error body, no internal detail. **What it rejects:** the arbitrary status integer and the arbitrary header map (the framework line), and `problem+json` as a *new media type* in v1 (it is a named future; a second body shape is a second rendering path).

### 2.4 Pagination (offset/limit, keyset/cursor, bounded-list)

SQL `LIMIT/OFFSET` is the oldest and simplest: the client asks for a page by position. Keyset/cursor pagination (Stripe-style `starting_after`, GraphQL connections) is more scalable and stable under inserts, but needs a **stable total order**, an **opaque, tamper-resistant cursor**, and a **defined interaction with the taint system** (a cursor is client-supplied, hence untrusted, hence must be parsed and validated at the boundary). GraphQL's connection type adds a whole envelope vocabulary (`edges`, `nodes`, `pageInfo`, cursors) — a framework in miniature.

The narrow-kernel lesson: **the bound is the safety property; the cursor is an optimization.** Belay already has the bound (`at_most`) and already treats client input as tainted. Offset/limit with a checked bound is the smallest correct thing; cursors are a later encoding.

**What Belay takes:** offset/limit with `at_most`. **What it rejects:** a pagination envelope vocabulary and an implicit cursor protocol in v1.

### 2.5 Negotiation (RFC 9110 `Accept`, `406`, `415`)

RFC 9110 defines `Accept`/`Content-Type` negotiation and the two failure codes: `415 Unsupported Media Type` (the request body's media type is not one the target accepts) and `406 Not Acceptable` (no representation matches `Accept`). In practice most JSON APIs ignore `Accept` and always return JSON; `415` is cheap and truthful; `406` requires a representation matrix that v1 does not have.

The lesson: **`415` is a one-line, honest check; full `Accept` negotiation is a matrix.** v1 should do the cheap, truthful thing and name the matrix as future.

### 2.6 The decision table

| Model | What it buys | What it costs | Belay's use |
|---|---|---|---|
| Declared schema (FastAPI/serde/Elm) | one shape, derived validation, reviewable | a declaration surface | **adopted**: the `body` schema |
| Ad-hoc decode (Rails/Express/map) | convenience | erased type, lost taint, hand re-validation | **rejected** at the type level |
| Open status integer (Rails/Django) | flexibility | the "200 for an error" bug; no review surface | **rejected** |
| Closed outcome enum (gRPC codes) | a small, reviewable vocabulary | one enum | **adopted**: `Reply<T,E>` |
| RFC 9457 problem body | a standard error shape | a second rendering path | **named future**, spirit adopted (coarse body) |
| offset/limit | simple, bounded | unstable under inserts | **adopted** with `at_most` |
| keyset/cursor | scalable, stable | opaque token, total order, taint handling | **named future** |
| `415` | honest, one line | one more status | **adopted** |
| full `Accept` | content negotiation | a representation matrix, `406` | **named future** |

---

## 3. The language design, made precise

### 3.1 JSON body binding

**A route may declare a `body` schema.** The body is a *nominal* declaration, not an ad-hoc decode and not a reused output record. It binds the JSON object into a typed value whose string leaves are tainted, exactly like a route parameter.

```belay
body NewAccount {
  name: Tainted<String>
  value: Int
  tags: List<Tainted<String>>
  address: Address
}

body Address {
  street: Tainted<String>
  zip: Tainted<String>
}

route POST /accounts
  (p: Principal<Admin, Write>)
  body NewAccount
  -> Reply<Account, Conflict>
{
  # `body` is a value of type NewAccount, bound from the JSON request
  let _ = db.insert_for(p, body)
  ...
}
```

**Inline sugar for small bodies.** A route may spell the schema inline; it desugars to a generated `body` declaration:

```belay
route POST /accounts
  (p: Principal<Admin, Write>)
  body { name: Tainted<String>, value: Int }
  -> Reply<Account, Conflict>
{ ... }
```

**Why a nominal `body` kind rather than an ordinary `type`.** A `body` schema is held to a total taint rule: *every string leaf must be `Tainted<String>`*. If the same nominal record were also usable as a response, a clean `String` field would be required for the response and forbidden for the request — a contradiction. A distinct kind keeps the taint rule total for request shapes and leaves ordinary `type` records for output. The alternative (reuse `type` and enforce taint only when the type is referenced by a `body` clause) is smaller on grammar but makes the same type legal or illegal depending on use site, which is exactly the kind of contextual rule the narrow kernel avoids. (Open question Q1.)

**Taint, symmetric with D-ROUTE.** Every JSON-derived string leaf binds as a plain `StringValue` at runtime and is typed `Tainted<String>` statically — the same static-only taint as route params (`route.go:16–30`, `238–244`). `List<Tainted<String>>` composes element-wise (M22's taint-carrier rule). A `body` schema with a clean `String` leaf is a **check-time `E_TAINT`** naming the body and the field, and the binder refuses it again as a backstop. The invariant is the sentence already used for params: *HTTP input is hostile by definition, so "checked ⇒ dispatchable" is literally true*, now extended from the top-level parameter to the nested field.

**Numbers and booleans parse or 400.** `Int` leaves parse as 64-bit signed integers; a fractional number, an out-of-range number, or a non-number is a client-fault 400 naming the route and the field. Belay has no `Float`/decimal type, so **JSON numbers must be integer-valued** in v1; a fractional number is a 400 (never a silent truncation), and a decimal/rational type is a named future. `Bool` leaves accept exactly JSON `true`/`false`. Missing fields and JSON `null` are 400: Belay has no `Option`/`Null`, so **declared fields are required** in v1 (optionality is a named future, Q4).

**Unknown keys are rejected.** Symmetric with the binder's existing "has no parameter `x`" refusal (`route.go:213–225`), an object key not in the schema is a 400 naming the key. Silent ignore would hide a field rename and is the kind of laundering the language exists to prevent. (Q5.)

**Nesting and caps.** The body may nest through **named `body` references** and `List<…>` (arrays of scalars or of named body types); anonymous object literals inside a body are not allowed, so nesting depth is a property of the declared type graph and is check-time visible. At the transport seam the decoder enforces hard caps, mirroring the 1 MiB form bound:

| Cap | Value | Where | Failure |
|---|---|---|---|
| Total body bytes | `serveMaxJSONBytes = 1 << 20` (1 MiB) | `http.MaxBytesReader` | 413 (or 400; Q7) |
| Object/array nesting depth | ≤ 8 | transport decode | 400 `BadRequest.json` |
| Array element count | ≤ 1024 per array | transport decode | 400 `BadRequest.json` |
| Key count | bounded by the schema (unknown keys rejected) | binder | 400 |

The decoder must not recurse unboundedly on attacker input: the depth cap is checked while decoding, not after, and an array over its cap is rejected before allocation grows without bound. A `List<T> at_most(N)` *field annotation* is a possible future refinement; v1 uses the global decode caps. (Q6.)

**Malformed JSON → 400 (client fault, A1).** A body that is not valid JSON, or whose shape violates the schema, is a `BadRequest.json` in the existing coarse envelope — a client fault counted in `ServeClientFault` and the frame-rejection counter, never a 500 and never a diagnostic that leaks internals. The stable code is public (the schema is public in the signature and the headline); the operator log carries the precise parse error.

**Wrong Content-Type → 415.** If a route declares a JSON body and the request's `Content-Type` is neither absent nor `application/json` (charset parameters allowed), the adapter answers **415 Unsupported Media Type**. Missing `Content-Type` is treated as JSON (many clients omit it); an explicit non-JSON type is refused rather than guessed. (Q8.)

**Decode in transport, bind in interp, after the preflight.** This preserves the pass-6 invariant and the D-DISPATCH "one binder" rule:

1. `handle` matches the route and runs the **identity preflight** first (`serve.go:847–860`) — no body is read before a matched route can satisfy its Principal need.
2. For a `body`-declaring route, `requestParams` (or a sibling) applies `MaxBytesReader`, checks `Content-Type`, and decodes the JSON into a **transport-neutral tree** (object/array/string/number/bool/null) using `encoding/json` with `UseNumber`, enforcing depth and array caps. The parse lives in `cmd/belay/serve.go`, beside the existing form parse.
3. The neutral tree is passed to `interp`, where `bindRouteArgs` binds the declared `body` schema into a `RecordValue` by walking the type graph; scalar leaves reuse `bindRequestValue`, so the taint and parse-or-fail rules are literally the same function as params. Binding errors are `MarkClientFault()` → 400.
4. The route body runs through the **same** `runEntryFunc` / task machinery (D-ROUTE: transport changes; route semantics do not).

Keeping the JSON *text* parse in the adapter and the *schema* binding in `interp` means the interpreter core gains no JSON library dependency beyond stdlib (it has none today), and the deterministic non-socket form can reuse the same binder (§5, `--body-json`).

**No mixed form + JSON per route.** A route is either a **form route** (v0: query + URL-encoded body, unchanged) or a **JSON route** (declares a `body`). A JSON route does not also read form fields, and a form route does not read a JSON body. Two sources for one field is an ambiguity and a laundering surface; one binder per route keeps the question "where did this value come from?" answerable from the declaration. Path and query params still bind normally on both kinds for fields that are not body fields (e.g., `:id`), and body fields live in the separate `body` namespace so they cannot collide with a param name.

### 3.2 The response surface

**The minimal surface: one closed Base enum, `Reply<T, E>`.**

```belay
enum Reply<T, E> {
  ok(value: T)                                  # 200
  created(value: T, location: String)           # 201 + Location
  no_content                                    # 204
  conflict(reason: E)                           # 409
  unprocessable(reason: E)                      # 422
  err(reason: E)                                # the existing coarse error map
}
```

A route may declare `-> Result<T, E>` (unchanged, 200-only success) or `-> Reply<T, E>` (the richer surface). `Reply.ok` maps identically to `Result.ok`, so existing routes are untouched. The status lives in the **case**, never in an integer: there is no way for a handler to return "200 for an error," and no header map to smuggle.

**The D-RESP extension (one table, both forms).** `MapRouteResponse` gains rows; the non-socket and socket paths keep sharing it.

| Body value | Response |
|---|---|
| `Reply.ok(v)` | 200, JSON body `v` (JSON route) |
| `Reply.created(v, loc)` | 201, `Location: loc`, JSON body `v` |
| `Reply.no_content` | 204, no body, no `Content-Type` |
| `Reply.conflict(r)` | 409, `{"status":409,"error":"Conflict"}` (reason logged, not sent — Q12) |
| `Reply.unprocessable(r)` | 422, `{"status":422,"error":"Unprocessable"}` (reason logged) |
| `Result.err(DbError.conflict)` | 409 |
| `Result.err(DbError.stale)` | 409 (or 412; Q12) |
| the existing auth/lookup rows | unchanged (401/403/404) |
| anything else (unknown `AuthError`, raw `E_RUNTIME`, other `DbError`) | 500 `{"status":500,"error":"internal"}` |

Adding the two `DbError` rows means a route that writes and returns `Result<_, DbError>` gets the right 409 without adopting `Reply`. `Reply.conflict`/`.unprocessable` generalize to a **declared error enum** (the existing pattern: "a Result return names its error enum in the reviewed signature"), so a route's conflict vocabulary is typed, not stringly.

**Content-Type is derived, not declared.**

- A **JSON route** (declares a `body`) returns `application/json` for 200/201; `Reply` error bodies use the existing `application/json` envelope.
- A **form route** keeps today's `text/plain; charset=utf-8` for 200 (backwards compatible); a `Reply` on a form route is a JSON response by construction (the enum is the typed transport surface).
- **204 has no body and no `Content-Type`.**
- Every response sets **`X-Content-Type-Options: nosniff`** — one line, closes MIME-sniffing confusion, costs nothing.

Content-Type is derived from the route's declared kind rather than from the value's type, because per-value switching (record → JSON, String → text) is surprising and creates a second rule. (Q10.)

**`Location` only on 201, validated at the sink.** `created(value, location: String)` carries a **clean** `String` — the compiler already forbids laundering request data into a clean string through interpolation (`E_TAINT` is a sink), and `Int.to_str()` exists (`docs/BUILTINS.md`) to build `/accounts/{id}` server-side. The adapter validates the header anyway (defense in depth): it must start with `/`, must not be protocol-relative (`//`), and must contain no CR/LF (header injection). A `location` that fails validation is a 500 with the operator log naming it — a server bug, not a client fault.

**What stays coarse (500) and why.** Everything unmapped: an unknown `AuthError` case, a raw runtime error, a `DbError` other than `conflict`/`stale`, a `Reply` shape the adapter does not recognize. The reason is doctrine, not laziness: D-RESP says errors get *less* informative at the network than at the check door, and the anti-oracle rule forbids a 409/422 from becoming an existence oracle. A 500 names nothing — no scope, no parameter, no internal error — and the operator log holds the detail. The new 409/422 are **not** an escape hatch from this: their bodies are the coarse envelope, and the reason stays in the log. (Q12.)

**The framework line, stated plainly.** The surface is a **closed enum**. It is not `Response{status: Int, headers: Map<String, String>, body: Any}`: that shape would let a route invent a status, set an arbitrary header (including `Set-Cookie` for a cookie the language does not own), and return an untyped body. If a future route genuinely needs a new status or header, the answer is a new `Reply` case with its own mapping and its own review, not a general escape hatch. This is the narrow-kernel principle applied to the response face.

### 3.3 Pagination

**Recommendation: the bounded-list pattern with the existing `at_most` verb.**

```belay
route GET /items
  (p: Principal<Student>, limit: Int, offset: Int)
  requires at_most(100, limit)
  -> Page
{
  let rows = db.rows_for(p, ...)   # the scope does the proving
  Page(items: rows, total: db.count_for(p, ...))
}
```

- `limit` is a client `Int`; `requires at_most(100, limit)` is the declared bound. An over-cap `limit` is a **client fault → 400** (fail loud; no silent clamp, which would hide a client bug and make the page size unpredictable).
- The page envelope is a **user-declared record** (`Page`), not a framework type. The route decides `items`/`total`/`next` fields; the language provides no pagination vocabulary.
- The bound is check-time visible (the contract) and runtime-guarded (IT-2's fail-closed shape), so a page cannot become an unbounded read. This is "bounded forms are the tested truth" (session 99) applied to the read surface.

**Cursor/keyset is named future.** A cursor needs a stable total order, an opaque (ideally signed) token, and a defined taint path for the client-supplied cursor. Those are a separate design, and the demo's data sizes do not need them. (Q13.)

### 3.4 Content negotiation (v1)

**v1 is JSON-in/JSON-out when — and only when — the body is declared.** A JSON route always answers `application/json`; a form route keeps `text/plain`. There is exactly one rendering path per route kind, so the 200 body is not type-switched and the error body is always the JSON envelope.

**`Accept` negotiation is named future.** `Accept` with q-values, `406`, and a representation matrix is a second rendering path and a second source of bugs; v1 ignores `Accept` (documented). `415` on the *request* side is in v1 because it is one truthful line, not a matrix. (Q14.)

### 3.5 What is explicitly NOT in the arc (named future)

- **WebSockets / SSE.** Streaming needs an event-loop surface; IT-5 (the run loop) is the prerequisite, and it is design-only today. Named future.
- **Multipart / file uploads.** Needs a multipart parser, per-part size caps, and a content-type allowlist; the `FsWrite` capability already covers trusted paths. Named future.
- **Compression (gzip/br).** A deployment concern; also a compression-oracle (BREACH) surface once a public socket and secrets share a response. Named future, coupled to the public-bind arc.
- **Redirects (3xx).** The login route returns a session, not a redirect; 3xx is a consent/behavior question. Named future.
- **Arbitrary header / status maps.** The framework line above; permanently rejected as a language surface.
- **CORS.** The demo is loopback-only, same-origin; CORS belongs with the public-bind/CORS arc, not here.
- **Cookies beyond `belay_session`.** D-SESS owns the one cookie; a general cookie API is authority the language does not grant. Named future at most.
- **`application/problem+json`.** RFC 9457's body shape is a second rendering path; v1 keeps the coarse envelope. Named future.

### 3.6 The security matrix for the new surface

| Class | Surface | Exit |
|---|---|---|
| Request-string laundering | a clean `String` leaf in a `body` schema | check-time `E_TAINT` (+ binder backstop) |
| JSON parse DoS | depth, array length, total bytes | 400 / 413, checked during decode |
| Parser-before-auth | decoding an unauthenticated body | decode **after** `principalFailure` (pinned) |
| Header injection | `Location` from request-derived data | clean-`String` rule + adapter path/CRLF validation |
| Status oracle | 409/422 revealing existence | coarse body; reason logged, not sent |
| Internal leak | unmapped error | 500, no detail; operator log only |
| MIME confusion | missing/incorrect `Content-Type` | explicit type + `nosniff` |
| Content-type CSRF | a form POST reaching a JSON route | declared-body routes accept only `application/json`; the **real** defense remains `verify_csrf` (do not rely on Content-Type) |

---

## 4. The agent-first story

### 4.1 What the vibe-coder writes

A create route, with a JSON body and a proper 201:

```belay
body NewAccount {
  name: Tainted<String>
  value: Int
}

route POST /accounts
  (p: Principal<Admin, Write>)
  body NewAccount
  -> Reply<Account, Conflict>
{
  let _ = db.insert_for(p, body.name, body.value)
  Reply.created(value: ..., location: "/accounts/" + ...)
}
```

The agent writes no parser, no validator, no status switch, no header assembly. The body is a type; the status is a case; the `Location` is a clean string the compiler will not let it launder; the taint is in the type.

### 4.2 What the compiler catches

- A clean `String` body field → `E_TAINT` naming the body and the field, with the fix (`declare it Tainted<String>`).
- A body field that is not JSON-representable (a capability, a `Principal`, a `DbScope`) → `E_TYPE` at check, not a runtime surprise.
- A route that returns a raw value where a `Reply` is declared (or vice versa) → `E_TYPE`.
- A `Location` built from request data without passing a validating sink → `E_TAINT`.
- A missing `body` declaration on a route that reads the body namespace → `E_TYPE`.

Every diagnostic names the route/body/field and the repair, so the agent's next turn is cheap (the token-economy goal).

### 4.3 What the compiler does not catch (the honest list)

- Whether the schema is the *right* schema (consistency, not legitimacy — session 93).
- Whether a 409's *choice* to exist is an oracle — the type permits `conflict(reason)`, and a careless deployment could still leak; the coarse body mitigates it, the review owns it.
- Parser correctness (stdlib/audited).
- Whether a JSON route should also be CSRF-protected — it must be; the write bit is the defense, not the media type.
- Whether the page size is a good product decision — `at_most` bounds the cost, not the UX.

---

## 5. The milestone plan

### T-1 — JSON body binding (the keystone)

- `syntax`: parse the `body` declaration kind (inline sugar and named), hold it to the taint rule, and expose it on the route.
- `check`: `E_TAINT` for a clean string leaf; `E_TYPE` for non-representable leaves; unknown-route-body references.
- `interp`: bind the neutral JSON tree into the `body` value through the shared `bindRouteArgs` path, reusing `bindRequestValue`.
- `cmd/belay/serve.go`: `MaxBytesReader(serveMaxJSONBytes)`, Content-Type check (415), decode with depth/array caps, **after** the preflight; `BadRequest.json`; telemetry counters.
- `cmd/belay/run.go`: `--body-json <file>` on the deterministic route surface.
- Fixtures: valid flat/nested, fractional number, missing field, `null`, unknown key, clean-`String`, wrong type, malformed JSON, oversized, depth-exceeded, array-exceeded, wrong Content-Type.

**Exit:** a JSON route round-trips over a real loopback socket and through `belay run --body-json` with identical binding; every failure is a client-fault 400/413/415, never a 500; the taint invariant is pinned by a check-time fixture; corpus unchanged for form routes.

### T-2 — The response surface and headers

- `syntax/base.go`: add `Reply<T,E>` with the six cases; keep `Result` untouched.
- `interp/route.go`: extend `MapRouteResponse` for the `Reply` cases and the two `DbError` rows; keep the 500 coarse fallback.
- `serve.go`: Content-Type derivation, `nosniff`, `Location` validation, 204 no-body, 201.
- `run.go`: the non-socket mapping prints the same status/error shape.
- Fixtures: 200/201/204/409/422/500; a `Location` with CRLF (refused); a `Reply` on a form route.

**Exit:** every new status is reachable by a declared case and only by a declared case; no path returns an arbitrary status or header; the D-RESP table is one source shared by both forms; a raw runtime error still yields the opaque 500.

### T-3 — Pagination, negotiation, and the honesty pass

- Document and fixture the `at_most` pagination pattern (over-cap → 400; no clamp).
- Document v1 negotiation (JSON iff body declared; `Accept` ignored and named future).
- `docs/GRAMMAR.md`: add the RUN-6 (or `TRANSPORT`) sections; update the D-RESP table and the request-binding rules; state the caps.
- The honesty sweep: truthed README/GRAMMAR claims about "form only," the content types, and the status set; a note in the attack taxonomy for the new surface; add the new fixtures to the corpus.

**Exit:** docs match the code; the corpus grows with the new fixtures; a red-team pass (pass 7) can attack the JSON surface and the loop/aggregate surface together.

### Cross-cutting

- **Confinement unchanged.** The JSON decoder does no I/O; Landlock and the fs roots are untouched.
- **Determinism.** `belay run --body-json` is byte-identical for the same input; the socket path stays integration-tested.
- **Telemetry.** New counters reuse the status/frame/client-fault classes; no new egress (M44 zero-egress holds).
- **No new governed flag.** The transport is already gated by `--listen`; JSON bodies add no authority.

---

## 6. Open questions for ratification

Each question states the recommended option first. The lead/user decides; the note is not decision-complete until §6 is resolved.

**Q1. Is the body a nominal `body` declaration, or a reused `type` record?**
**RECOMMENDED: a nominal `body` kind (inline sugar for small bodies), because it makes the "every string leaf is `Tainted<String>`" rule total and keeps request shapes distinct from response shapes.** *Alternative:* reuse `type` and enforce taint only where a `body` clause references it — smaller grammar, but the same type is then legal or illegal by use site. *Cost:* one declaration kind and a contextual keyword.

**Q2. Must every string leaf in a body be `Tainted<String>`?**
**RECOMMENDED: yes, at check time (`E_TAINT`), with a binder backstop — the exact D-ROUTE rule extended from parameters to fields.** A clean `String` in a request body is a laundering hole. No exceptions; if a route needs a clean string it builds one through a validating sink.

**Q3. JSON numbers: integers only, or add a decimal/float type now?**
**RECOMMENDED: integers only; a fractional or out-of-range number is a 400 naming the field; a decimal/rational type is a named future arc.** Belay has no float today; inventing one for transport would be a type-system change disguised as a parser setting. *Workaround for money/percentage:* fixed-point `Int` with a documented scale.

**Q4. Optional fields, `null`, and defaults?**
**RECOMMENDED: all declared fields are required in v1; a missing field or JSON `null` is a 400 naming it.** Belay has no `Option`/`Null`; optionality needs a real type or a default mechanism, which is a separate design. *Alternative:* an `at_most`-like field default syntax — deferred.

**Q5. Unknown JSON keys: reject or ignore?**
**RECOMMENDED: reject with 400, symmetric with the binder's existing "has no parameter `x`" refusal.** Silent ignore hides typos and field renames. *Alternative:* ignore for forward-compat — rejected because it makes the request shape partially unchecked.

**Q6. The exact caps: 1 MiB, depth 8, array 1024?**
**RECOMMENDED: yes — 1 MiB mirrors the form bound and the db-wire frame; depth 8 and array 1024 are decoder bounds checked during parse.** *Open:* whether an array cap should be a per-field `List<T> at_most(N)` annotation instead of a global constant — defer; the global cap is the v1 floor.

**Q7. Oversized body: 400 or 413?**
**RECOMMENDED: 413 Payload Too Large for the byte cap; 400 `BadRequest.json` for depth/array/shape violations.** Both are client faults; 413 is the truthful one for size. *Alternative:* fold size into 400 for a smaller status set — acceptable but less honest.

**Q8. Content-Type on a declared body: strict, lenient, or both?**
**RECOMMENDED: accept absent or `application/json` (with optional charset); refuse any other explicit type with 415.** Lenient on absence because clients omit it; strict on an explicit mismatch because guessing a type is a laundering risk.

**Q9. Response surface: a closed `Reply<T,E>` enum, or `Result.ok` decorated with a status/headers record?**
**RECOMMENDED: the closed enum.** A status/header decorator on `Result.ok` pollutes the universal outcome and lets transport metadata ride the error channel; a `Response{status,headers,body}` record is a framework. The enum keeps the vocabulary closed and the 500 fallback coarse.

**Q10. Content-Type on a 200: derived from the route kind, or from the value type?**
**RECOMMENDED: derived from the route kind (a declared JSON body ⇒ `application/json`; a form route keeps `text/plain`).** Per-value switching is surprising and creates a second rule. *Alternative:* value-type-derived — rejected for v1.

**Q11. `Location` on 201: an explicit clean `String`, or derived from a typed id + route template?**
**RECOMMENDED: an explicit `location: String` (clean by the compiler, since interpolation is a taint sink), validated at the adapter as a rooted relative path with no CR/LF.** A typed-id derivation is magic and only fits collection-create shapes.

**Q12. 409/422 reason: sent in the body, or logged only? And is `.stale` 409 or 412?**
**RECOMMENDED: the reason is logged, not sent; the body stays the coarse `{"status":N,"error":"..."}` (anti-oracle). `DbError.stale` maps to 409 in v1 (coarse); 412 is a possible refinement if a client needs to distinguish a version conflict.** *Open:* a route that opts into a **safe** reason enum could send a `problem`-style detail later — a named future, not v1.

**Q13. Pagination: offset/limit bounded by `at_most`, or cursor/keyset?**
**RECOMMENDED: offset/limit with `requires at_most(100, limit)`; over-cap → 400, no clamp; cursor/keyset named future.** The bound is the safety property; the cursor is an optimization that needs a total order and an opaque token.

**Q14. `Accept` negotiation in v1?**
**RECOMMENDED: none — JSON-in/JSON-out when a body is declared; ignore `Accept` and document it; `415` on the request side only.** q-values and `406` are a representation matrix for a later arc.

**Q15 (rider). A `TimeCapability` has been proposed by the lead to ride this arc's surface: a read-only capability, tiered sourcing — gym logical clock, serve wall clock, attested anchor.**
**RECOMMENDED: accept the *shape* (read-only, `now() -> Int` millis, no program-mutable clock, no ambient `BELAY_*` env) but land it as a named follow-on colliding with this arc's serve surface, not inside T-1/T-2.** The reason is load-bearing: serve already advances a gym logical clock per request (R4) so TTL expiry is deterministic and replayable (`serve.go:913–920`), and the trust arc makes the foreign clock authoritative in attested tiers (TR-3). A wall-clock source must not break `run` determinism or resurrect the `now:0` class; the tiered sourcing must agree with the existing R4/TR-3 clocks rather than add a fourth. Treat the decision as **open**: the note records the proposal and the recommendation; the time-capability design note owns the final call.

---

## 7. Sequencing and relation to the other arcs

**After the skills file.** Session 99 orders the next work as: the skills file (agent-facing onboarding, overdue and mission-critical), then the transport arc, then the time-capability design note, then the memory arc, then pass 7. The transport arc is explicitly "the smallest next arc for the web-backend goal," so it follows the skills file directly.

**Before (or design-parallel with) the memory arc.** The memory arc's consumer now exists (real concurrency), but it is the larger arc; the transport arc is ~2–3 batches and unblocks the actual backend goal (a client can talk to it). A memory *design note* may proceed in parallel — it does not touch `serve.go` — but the transport implementation should land first, because both would otherwise edit the same adapter. The vault's recorded order (transport → memory) is preserved.

**Relation to the time-capability note.** The `TimeCapability` rider (Q15) rides this surface but is its own design note. It must reconcile with R4 (the per-request logical clock) and TR-3 (the attested foreign clock) before any batch; landing it inside T-1/T-2 would couple clock policy to JSON binding and risk the determinism the gym depends on.

**Relation to pass 7.** Session 99 names the loop/aggregate surface as new attack terrain; this arc adds the JSON body and the new statuses as *another* new surface. Land the transport arc, then run pass 7 over both — the new fixtures (§5) seed it.

**What this arc deliberately leaves for later:** WebSockets/SSE, multipart, compression, redirects, `problem+json`, `Accept` negotiation, cursor pagination, optional/defaulted fields, a decimal type, and a general CORS story. Each is named above, not silently dropped.

---

## Appendix A — sources

**Primary sources (repo and vault, read-only at `553c0b9`):**

1. `interp/route.go` — `bindRouteArgs` (129–227), the taint refusal (238–244), the `Int`/`Bool` parse (246–266), the unknown-parameter refusal (213–225), `RouteStatus` (308–315), `MapRouteResponse` (343–365).
2. `cmd/belay/serve.go` — `handle` and the preflight-before-body order (836–874), `run` and the R4 clock step (912–953), `requestParams` precedence (1015–1044), `serveMaxFormBytes = 1 << 20` (48–51), the 200 `text/plain` write (888–896), `writeRouteError` (1303–1309).
3. `docs/GRAMMAR.md` — RUN-1 (`3202`), D-ROUTE (`3220–3242`), the D-RESP table (`3249–3266`), RUN-2 transport mapping (`3317–3324`), response reuse (`3326–3332`), the cookie mint (`3334–3344`), per-process sessions (`3346–3353`), the 1 MiB frame discipline (`3413–3418`), IT-2 `at_most` (`4656`ff).
4. `docs/DATA-PLANE-AUDIT.md` — the trusted-consumer boundary, frame discipline, the attested tier.
5. `syntax/base.go` — the Base enums (`Result` 36, `LookupError` 44, `AuthError` 75–84, `DbError { denied, conflict, stale }` 86–97).
6. `syntax/tok.go` — the reserved-word table (109ff; `read` as the precedent for a contextual, non-reserved modifier).
7. `docs/BUILTINS.md` / `docs/GRAMMAR.md` — `Int.to_str`, the string/list method table.
8. Vault `topics/programming/security-first-agent-first-language-design.md` — sessions 92–99: the north star; the narrow kernel and consistency-not-legitimacy (93); D-ROUTE/D-RESP/D-DISPATCH/D-SESS/D-NET (95–96); the pass-6 pre-auth-oracle fix (97); the trust arc (98); the iteration arc and the transport-arc naming (99).

**Referenced standards and prior art (canonical citations; not re-fetched in this read-only pass):**

9. RFC 9110, *HTTP Semantics* — `Content-Type`, `Accept`, `415 Unsupported Media Type`, `406 Not Acceptable`, `Location`, `204 No Content`.
10. RFC 9457, *Problem Details for HTTP APIs* — the `application/problem+json` error body shape.
11. OpenAPI Specification — `requestBody` and response status/headers as a declared schema.
12. gRPC status codes — the closed outcome vocabulary (`INVALID_ARGUMENT`, `ALREADY_EXISTS`, `FAILED_PRECONDITION`, …) and the HTTP mapping.
13. FastAPI / Pydantic; Rust `serde`; Elm `Json.Decoder` — declared-schema binding and derived validation.
14. Rails `render status:`/`location:`; Django `JsonResponse(status=)` — the open status integer and its failure mode.
15. SQL `LIMIT/OFFSET`; Stripe-style cursor pagination; GraphQL connection pagination — the bounding and cursor patterns and their costs.
