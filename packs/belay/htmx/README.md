# belay/htmx — the htmx pack (v0.1.0)

The example-content pack for the **shipped htmx door**. The door itself is
kernel-owned: `Hx` is a Base enum, closed like `Reply`, served by the
interpreter's `MapRouteResponse` and by the compiled tier's `map_hx_enum` —
**the two tiers are at parity** (the C-parity arc's increment 3b landed the
compiled `Hx` branch; the parity harness hard-asserts the fragment body and
the `HX-*` channel through both doors). The pack ships no declaration, no
capability, and no kernel change: it ships **worked, check-green example
routes** an adopter installs once and copies.

## What the pack gives you

Install it and you have working htmx routes to copy — the fragment door with
the structural XSS gate, the `HX-*` header channel, and the fragment+count
pattern:

| File | What it is |
|---|---|
| `src/htmx.belay` | `GET /note` — the fragment door: the JSON body's `Tainted<String>` field is consumed by the `html` escape (`String.html()`) before the render sink sees it; `GET /note/refresh` — `Hx.headers`, the four-slot `HX-*` channel (`trigger`, `redirect`, `push_url`, `retarget`; an empty string omits that header); `GET /notes/count` — the fragment+count pattern: the scoped row count rendered as a live-updating fragment |

## The security story is structural

`Tainted` data can reach the DOM **only** through `.html()` — the
taint-consuming escape verb. A raw `Tainted<String>` interpolated into a
fragment (or into any string) is `E_TAINT`, the same refusal a raw Tainted
into any clean sink gets. Nothing here is developer discipline; the checker
refuses the unescaped path.

The header channel is a **declared map of fixed keys** — a route can never
reach `Set-Cookie`, `Location`, or `Content-Type` directly (the same
closed-vocabulary discipline the 201 `Location` validation encodes). The
checker refuses a control byte in a header value (`E_HEADER_INJECTION`), and
the runtime re-validates as defense in depth.

## Install wiring

In your project's source:

```belay
use pack belay/htmx as htx
```

Then vendor the pack, pin it, and check:

```sh
git clone https://github.com/dfgoodfellow2/belay-lang.git belay-lang
belay packs install belay/htmx --from belay-lang/packs/belay/htmx
belay packs lock src/main.belay
```

`belay packs install` copies the bytes and prints the recomputed
`content_hash` (the consent line); `belay packs lock` writes the pin to
`.belay-audit` — the lockfile *is* the audit file:

```
pack belay/htmx sha256:<pack content hash>
```

That is the **only** audit line this pack needs. It declares no foreign and
carries no trusted seam, so there is no `trusted` line to write and no binary
to pin — a vocabulary pack's trust story is one line, and the pin resolves
all of it.

## The door's two tiers

| Tier | Where `Hx` is served |
|---|---|
| the interpreter | `interp/route.go` `mapHxEnum` — the run door and the socket dispatch both route through the same `MapRouteResponse` |
| the compiled tier | `backend/runtime/serve.c` `map_hx_enum` — the same closed vocabulary, the same `text/html` body, the same `HX-*` channel |

A route you copy from this pack runs identically under `belay run` and under
the C backend's `belay build` serve.

## Layout

```
packs/belay/htmx/
  pack.manifest        # pack/v1: name belay/htmx, version v0.1.0, content_hash
  README.md            # this file
  src/
    htmx.belay
```

The `pack.manifest` is canonical `pack/v1`; its identity is
`(name, content_hash)`, and `content_hash` covers the exact file bytes below
the root (the manifest itself is excluded). `belay packs verify`/`lock` treat
it like any other pack. The pack carries Belay source only — never binaries,
never Go.

## Sources

- `testdata/redteam/hx_fragment_route.belay` — the corpus-pinned fragment
  pattern this pack's `GET /note` mirrors.
- `.redteam/design-pack-format.md` §3 — the htmx pack's API sketch and the
  ratified Option A (the kernel-owned response door).
- docs/FRONTEND.md — the frontend-pairing discipline: XSS made structurally
  impossible rather than developer-disciplined.
