# demoapp

A Belay service skeleton: a pinned event loop, a scoped CRUD resource, and
badge-checked routes.

## Run it

```console
belay check src/demoapp.belay
belay run --events events/demoapp.sample.jsonl src/demoapp.belay
belay pin --update --events events/demoapp.sample.jsonl src/demoapp.belay
```

## The spine pattern

One closed loop folds an event grammar through pure state, pinned by its
trace. `docs/TOUR.md` in the compiler repository is this program, expanded:
read it next (https://github.com/belay-lang/belay — the docs are mirrored at
https://belay-lang.dev after the public flip). `docs/SKILLS.md` is the agent
card.

## Auth

The data plane is identity-complete: every route takes a `Principal<Role>`,
scoped reads go through the declared table's handle (`Notes.scoped(p)`),
and the loop folds already-authorized events. The session/login flow lives
in the auth pack (`packs/belay/auth/`): the login template, the revocation
flows, and the remember-device exchange. The former named limitation
(`identity.login` is not compiled) is CLOSED — the compiled tier runs the
login flow.

## Audit

The pin beside the source is the committed replay expectation: `belay run`
compares against it and never rewrites it; `belay pin --update` is the only
writer, and it can fail (`E_PIN_ENSURES`). Determinism is language-enforced.

## Authority

`.belay-policy` at this project root is the human-owned grant file: it
ships with zero grants and agents must not edit it. A governed flag
(`--allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`,
`--no-enforce`, `--listen`) is refused with `E_POLICY` until the human
adds a matching `grant` line — grants are added by the human, never by an
agent. `.belay-audit` ships with exactly one grant: the engine declaration
the scaffold itself emitted, hashed from the emitted source at birth —
every further `foreign trusted` declaration needs a grant the human added.
The project is its own git repository: the repository root is the
trust boundary the policy resolver walks up to.
