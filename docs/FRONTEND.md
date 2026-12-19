# Pairing Belay with a frontend

Belay's job is the backend trust story; the frontend is deployment-domain. But the *contract*
between them is Belay's — every route declares a typed body and a typed response — so the pairing
question has a real answer: **the contract is the pair.** Whatever framework you pick, these are
the rules that keep the round-trip honest.

## The four promises a frontend pairing extends (or breaks)

1. **The boundary is typed and complete.** Every route declares a body schema (`Tainted<String>`
   until validated, typed fields) and a typed response. Use **generated client types from the
   route surface**, never hand-written ones — hand-written types drift; the route declaration is
   the truth.
2. **Everything from the client is untrusted.** The frontend holds no authority and the client's
   types should *name* that: a generated `Tainted<T>` analog the client must consciously sanitize
   before display. No auth logic client-side beyond display.
3. **Decimals cross the seam as strings.** JavaScript numbers are IEEE doubles: a `Decimal<2>`
   shipped as a JS number loses the guarantee *at the seam*. Generated clients carry decimal
   fields as strings (wrap a fixed-point library client-side). This kills the classic
   edit-form unit round-trip bug (44.44 kg rendered as 216 lbs) at the boundary instead of
   debugging it in production.
4. **The fold is the idiom on both sides.** Belay's runloop is `(state, event) → state` — pure
   transitions over a durable log. A frontend built the same way (pure reducers, events as the
   client's log, no scattered mutation) keeps the round-trip reasoning symmetric.

## Three pairings that work

Three equally valid pairings. None is "best"; each gives something and costs something. Pick the
one your team can hold to the rules above.

- **Elm.** The architecture is the same fold Belay's runloop is — model/view/update, pure
  transitions, no runtime exceptions, the compiler as the trust instrument. Gives: the closest
  structural mirror of a Belay backend. Costs: a niche ecosystem bet.
- **TypeScript with a strict unidirectional framework.** Svelte 5, SolidJS, or an
  Elm-architecture-in-TS (Redux Toolkit with generated action types, XState for state machines).
  Gives: the practical ecosystem with the unidirectional discipline. Costs: the discipline is on
  you to keep — nothing enforces it the way a compiler does.
- **Server-driven hypermedia (HTMX + Belay-rendered fragments).** The backend fold owns the
  state; the client is a thin renderer. Gives: the smallest client attack surface, almost no JS.
  Costs: interactivity ceilings for app-like UX.

**The rules above are the pair** — decimals as strings, generated types, everything-from-the-client
is tainted. Pick the language your team can hold to them; any of the three works.

## The Elm note

Elm is worth studying even if you don't ship it: its architecture is the same fold Belay's
runloop is, its "no runtime exceptions" stance is the same fail-closed philosophy, and its
compiler-trusts-the-code culture is the frontend half of what Belay does for backends. The
pairing guide's rules read almost naturally in Elm.

## The seam primitive (named future)

**`belay surface --ts`** — a client-codegen verb emitting TypeScript types + a thin fetch client
from the route table itself: body schemas, response mappings, Decimal fields as strings,
`Tainted` markers carried, freshness-gated routes marked. The route declaration is already
machine-readable (the `--markdown` surface precedent); this verb would make the contract the
pair with zero hand-written glue. Filed as a named future — the groundwork (the extractable
route surface) exists.

## What Belay deliberately does NOT do

No frontend language, no template engine, no client runtime in the kernel. The frontend is
deployment-domain at the honest-dialect seam — the same boundary that keeps schema evolution in
the deployment lane. Belay ships the contract; you ship the interface.

## The spine case: server-driven for Apsis (2026-12-05 discussion)

The Apsis spine's UI is form-and-table shaped (record a judgment, the mastery dashboard, the
freshness-gated privileged ops) — the profile server-driven UI fits, and the philosophy argument
is stronger than the convenience argument: **the spine's truth lives in the server-side fold, and
the frontend should never hold a copy of it.** A client-side model (Elm-style) is a second fold
that can disagree with the first; server-driven rendering keeps the browser a thin renderer — the
client-state corruption class disappears structurally, not by discipline.

**The htmx response door (shipped, not a future).** XSS is the frontend's injection
story, and Belay closes it structurally, not by discipline. A route may declare `-> Hx`,
the closed Base response enum whose cases are `Hx.fragment(html)` and
`Hx.headers(html, trigger, redirect, push_url, retarget)`; the kernel renders them as
`text/html` with the declared `HX-*` headers (`HX-Trigger`, `HX-Redirect`, `HX-Push-Url`,
`HX-Retarget`; empty string = that header omitted). The `html` escape verb is the
taint-consuming decontamination: `t.html()` on a `Tainted<String>` returns a clean
`String` (the escape IS the decontamination), so `Tainted` data structurally cannot reach
a fragment body unescaped — XSS made structurally impossible, not developer-disciplined.

The richer-client escape hatch stays open: `belay surface --ts` (the contract) serves an Elm or
TS client if one is ever demanded — the spine's own front door just doesn't need one.
