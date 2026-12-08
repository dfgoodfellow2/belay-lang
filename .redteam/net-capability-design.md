# The Net Capability (NET arc) — design note (2026-12-05)

Status: DRAFT — the architecture ruled in session (the user's clarification): **the net capability
is LANGUAGE surface (kernel, like `db`) — the pack is small** (the OAuth/Classroom flows, retry
policies, templates riding the capability). Note pending ratification.
Demand: the attendance record's packs-order #1 ("net/http + JSON — everything else sits on them";
Google OAuth + Classroom sync = the dominant effort share), the Diet_Tracker record ("the messy
integrations are 40% of the real work"; "mockable external calls in belay test").
Research ground (swept 2026-12-05): Req/Elixir (the steps pipeline — the best-in-class client API);
OWASP SSRF (allow-list hosts, disable redirect-following, DNS rebinding/TOCTOU: "resolve the name,
reject forbidden address ranges, and connect to the resolved address"; hostname survives only for
Host/SNI/cert); Go's DefaultClient (NO timeout — "so are dangerous to use on the open Internet");
response size caps (decompression bombs); the store-backed/foreign consensus.

## The architecture (the db precedent applied to the network)

| Layer | `db` (the precedent) | `net` (the new capability) |
|---|---|---|
| The capability (KERNEL) | `db.scoped(p)` — scope semantics, the row contract, the anti-oracle | `net.host(h)` — host-scope semantics, the URL-vs-scope contract, the response contract (`Tainted` bodies, size caps, timeouts, the `Result` shape) |
| The implementation (AUDITED FOREIGN) | `go.sqlite` — storage, dialect | `go.net` — resolve-once, private/metadata range checks, connect-to-resolved, TLS against the original hostname (Host/SNI/cert), the caps/timeouts enforced |
| The pack (SMALL) | — | OAuth2-relying-party + JWT verify flows, retry policies, templates |

WHY the capability is kernel (the user's clarification, ratified): Belay already has exactly this
pattern — `db` is kernel surface whose storage is an audited foreign. **The SSRF story is a
capability story, and Belay already speaks capabilities**: the per-host scope is the DbScope
pattern applied to the network; a URL whose host is outside the scope is refused IN THE TYPE
SYSTEM, not by a checklist.

## The security design (the field's consensus, mapped)

- **The URL-vs-scope check (kernel)**: the URL is `Tainted` (user-provided); the client validates
  the URL's host against the capability's scope — in the type system at check time where the host
  is static, at the boundary otherwise.
- **Resolve-once + range-check + pin (foreign, kernel-declared policy)**: the foreign resolves,
  rejects private/metadata ranges (SSRF/IMDS), and connects to the RESOLVED address — the hostname
  survives only for Host/SNI/cert verification. Redirects, retries, proxies follow the validated
  address (the DNS-rebinding/TOCTOU defense).
- **Redirects refused by default** (OWASP): an allowed host redirecting to a forbidden one is the
  classic bypass; the per-hop re-validated follow is a declared option later.
- **Timeouts by construction**: connect/total declared on the capability — no zero-timeout default
  exists to fall into (the Go DefaultClient lesson: "so are dangerous to use on the open Internet").
- **Response caps**: `at_most` for bodies (the house bounded-everything rule; decompression bombs).
- **The response contract**: status → `Result` (2xx ok, else err with the status); the body is
  `Tainted` until validated; the JSON decode rides TF-4b's exact capture (numbers → `Decimal`
  exactly — the Gemini meal-parse case).
- **Retries: none in v1** — retries are a semantic decision the caller owns (idempotency is the
  caller's knowledge); the retry-policy surface is a named future.

## The deterministic test story

The gym's transport is SCRIPTED (the foreign conformance precedent): the test maps the client to
scripted responses (input → output pinned, drift fails CI — the TF-3 discipline applied to HTTP);
the prod foreign does real sockets. "Mockable external calls in belay test" — the Diet_Tracker
ask — is the design's shape, not an addon.

## The TCB decision (stated, not hidden)

Monocypher has no TLS; a TLS stack in the vendored TCB is the rejected TCB decision. The transport
is the audited `go.net` foreign (the `go.sqlite` precedent): the audit covers the transport's
policy enforcement; the kernel covers the contract.

## Increments (proposed)

- **NET-1** — the kernel capability: the `net` capability type, the host scope, the URL-vs-scope
  check, the request/response contract (Tainted bodies, caps, timeouts), the checker rows, the
  gym's scripted transport, both-tier typing.
- **NET-2** — the `go.net` foreign: resolve-once + range-check + pin, TLS against the original
  hostname, the caps/timeouts enforced, the audit grant, the parity fixtures.
- **NET-3** — the small pack: the OAuth2-relying-party flow (the auth pack's rider), the
  JSON-API template (the Gemini meal-parse shape), the retry-policy surface (named future → built
  on demand).

## Named futures

Per-hop re-validated redirect-following; the retry-policy surface; streaming responses; connection
pooling; `belay surface --ts` client codegen consuming the net routes (the frontend-pairing
primitive); WebSocket.
