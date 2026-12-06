# belay/net — the net pack (v0.1.0)

The **pack half** of the net arc. The kernel capability landed in NET-1 (the host
scope / sealed `NetHost`, the request/response contract, the scripted gym
transport, the response decode behind the adapter hook, the compiled E_BUILD
guard) and the audited `go.net` foreign in NET-2 (resolve-once, the range checks,
TLS). This pack is the small A-S4 rider: the two integration flows people write
first, as worked, check-green examples. **No kernel change.**

## What the pack ships

| File | What it is |
|---|---|
| `src/json_api.belay` | the JSON-API template (the Gemini meal-parse shape): `net.host(h)` → `get(path)` → `body_json("Meal")` with **exact-Decimal capture** (`price: Decimal<2>` comes off the wire exactly, never a rounded float), the 2xx/`NetError` split per the contract |
| `src/oauth_exchange.belay` | the OAuth2-RP **code-exchange** flow: `post("/token", TokenRequest(...))` with the `client_id`/`client_secret`/`code`, then `body_json("TokenResponse")` decoding the exchanged tokens. The `state` parameter's role is the caller's CSRF binding at the seam (documented) |

Both declare their **host allow-list** and transport config on the capability —
the deployment's statement of reachable hosts and the caps/timeouts — and both
keep credentials as `Tainted<String>` (request text is untrusted until the app
validates it).

## Boundaries (recorded)

- **ID-token (JWT) verification is NOT in this pack v1.** Verifying an OIDC
  `id_token` is the identity arc's rider (`go.auth_core`'s OIDC scope,
  `BELAY_OIDC_*`), not the net pack. The exchange here decodes the token
  RESPONSE; trusting the `id_token` is the auth-core's job.
- **The retry-policy surface is a named future.** v1 sends one request; retries
  are a semantic decision the caller owns (idempotency is the caller's
  knowledge).
- The scripted gym transport (`Gym.SetNetResponses`) makes both flows testable
  **without the internet** — the deterministic OAuth exchange (the token
  endpoint's responses scripted) is the test story.

## Layout and the scaffold

```
packs/belay/net/
  pack.manifest        # pack/v1: name belay/net, v version v0.1.0, content_hash
  src/
    json_api.belay
    oauth_exchange.belay
    README.md
```

The `pack.manifest` is canonical `pack/v1`; its identity is `(name,
content_hash)`, which covers the exact file bytes (the manifest excluded). The
scaffolder (SC-1) consumes these as `--with` template fixtures; `--with` packs
are the named future.

## Security framing

- The **host allow-list is the deployment's**: a host outside the capability's
  declared list is refused in the type system (the SSRF story as a type).
- The **capability scopes** the request; the **foreign transports** it (NET-2);
  the credentials never reach `go.net` as anything but the request body.
- **Taint flows**: every request-derived string is `Tainted<String>` until the
  app validates it; the response body is `Tainted<String>` until `body_json`
  binds it into a typed record with exact capture.

## Sources

OWASP SSRF + Session Management; the OAuth 2.0 RFC 6749 code exchange; the
Go `DefaultClient` timeout lesson; the auth-core OIDC rider (`docs/AUTH-AUDIT.md`).
