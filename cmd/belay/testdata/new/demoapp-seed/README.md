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

## Seed the demo data (demo values only)

`--seed` appended the demo seed route (`POST /demo/seed`): seed inserts
that run the app's own write path — a real principal's write scope, the
store stamping `id`/`owner`/`org`/`created_at`. The values are placeholder
content for a first run, never a credential or a secret.

The store seals its fields AT REST (the mapped engine's default): the
first mapped run unlocks `.belay-secrets` — answer the passphrase
prompt, or pass `--secrets-key-file <file>` on a headless host — and the
seal key `db.key` auto-generates into the store on that first sealed use
(provisioning through the store, never argv, never the log). Create the
store once with `belay secrets init` — it prompts twice for a
passphrase, and the passphrase is the root of the chain of trust (there
is no recovery). The sandbox tier is per-run memory, so seed against the
persistent store: build the `go.sqlite` child in the compiler
repository, map it, and name an ABSOLUTE `--db-path` (the demo world
refuses a relative one). The harness identity is governed — `--as` only
selects a grant the human pre-authorized, so the human adds one line to
`.belay-policy` first:

```console
# .belay-policy (human-owned): add the grant line  grant --as
belay secrets init
go build -o belay-db ./cmd/belay-db
belay run --as student \
  --foreign go.sqlite=./belay-db \
  --db-path /absolute/path/to/demoapp.sqlite \
  --route 'POST /demo/seed' src/demoapp.belay
```

The demo world creates the db file, not its parent directory — the
`--db-path` parent must exist. Running the seed again adds another batch
of demo rows. Reads are scoped: seed as one demo org and read as another,
and the out-of-scope rows answer exactly like missing ones.
