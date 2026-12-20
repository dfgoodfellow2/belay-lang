# belay/postgres — the checked-foreign engine pack (v0.1.0)

The **engine pack** of the pack-ization chain (design-sqlite-postgres-spec §1.5
+ §2 increment 5; the checked-foreign shape is design-pack-format §2). This is
an ordinary `pack/v1` pack whose `contents` carries exactly one `foreign`
entry — the audited declaration that selects the Postgres engine behind the
unchanged db verbs. **No kernel change ships here**: the engine seam
(`check.knownDBEngines`, `interp/dbEngineDialects`/`dbEngineChildren`) opened
in increments 1–4; this pack is the consumer-facing artifact on top of it.

The bundled SQLite child (`cmd/belay-db`) stays the default engine. There is
**no `belay/sqlite` pack** — pack-ization only ever applies to alternative
engines (spec §0).

## What the pack ships

| File | What it is |
|---|---|
| `src/postgres.belay` | the checked-foreign declaration: `foreign trusted go.postgres (op: String) -> Row` with `engine: go.postgres` — and nothing else. The `engine:` clause is part of the audited declaration (`CanonicalForeignText` writes it), so this declaration's `ForeignHash` differs from every sqlite declaration's and retargeting sqlite → postgres is a human re-audit |
| `pack.manifest` | canonical `pack/v1`: name `belay/postgres`, version `v0.1.0`, `content_hash` over the exact file bytes (the manifest excluded), and `contents` `foreign:go.postgres:sha256:<ForeignHash>` |

The manifest's authored foreign hash is **enforced, not decorative**: admission
runs `verifyManifestForeigns` (`check/admission.go` §2.4) in both directions —
an authored hash that is not the declaration's `ForeignHash` refuses the
closure, and an unlisted foreign declaration refuses it too. The pack's
drift-guard tests pin this (`check/belay_postgres_pack_test.go`).

## What the pack never ships

**No binaries.** The child executable `belay-db-pg` is a deployment artifact
the operator builds from the repo (`go build ./cmd/belay-db-pg`). A pack
carries Belay sources and declarations, never executables — the pack-format
note rules this out (`E_PACK_BINARY`, design-pack-format §2.1). Nothing in
`pack/v1` can carry a binary honestly: the content hash would pin opaque
bytes no human could review, and the reviewed-manifest discipline that makes a
pack trustworthy would be gone.

## The three-pin audit story (the consumer's `.belay-audit`)

A pack pin grants the pack **no** trust over the foreign. The foreign's own
trust is a separate, human-owned line in the same file. Three pins, two audit
lines, one pack (`check/audit.go` carries `hash` and `binary_sha256` on the
same `trusted` line):

```
pack belay/postgres sha256:<pack-content-hash>
trusted go.postgres hash <ForeignHash> binary_sha256 <sha256-of-belay-db-pg>
```

- **Pin 1 — the pack identity.** Written by `belay packs lock` from the bytes
  you vendored; `pack.Resolve` + `checkPin` enforce it at admission. Never
  hand-write it: lock is the only writer of `pack` lines.
- **Pin 2 — the audited declaration.** `<ForeignHash>` is
  `sha256(CanonicalForeignText(decl))` — compute it by checking the pack and
  reading the granted hash, or with `check.ForeignHash` over the declaration.
  The M22/M26 gate refuses a trusted foreign whose grant does not match.
- **Pin 3 — the executable.** `<sha256-of-belay-db-pg>` is the SHA-256 of the
  binary you built. At run/serve the harness hashes the resolved executable
  it is about to spawn and refuses a mismatch (`E_FOREIGN` /
  `ForeignBinaryMismatch` — the `binary_sha256` flow in `check/audit.go`'s
  M37 story). A grant without the field still runs, but the preamble says
  loudly that the binary is not pinned ("declaration-only grant").

The binary hash is an **owner step**, computed from YOUR build, because the
pack never ships the binary:

```
go build ./cmd/belay-db-pg          # from the belay repo
sha256sum belay-db-pg               # → the binary_sha256 value
```

Audit the declaration text and the child's DDL/op surface (the reviewed source
in `cmd/belay-db-pg/`), then add the two lines to the project root's
`.belay-audit` by hand. Agents must not edit that file: `trusted` removes the
seam's sandboxing, and the monotonicity rule is exactly that an agent cannot
grant itself trust.

## The wiring, end to end

```
# 1. materialize the bytes (from a local checkout of the pack tree)
belay packs install belay/postgres --from <path-to>/packs/belay/postgres

# 2. pin the pack (the human-approved trust event; preserves your trusted lines)
belay packs lock src/app.belay

# 3. the human adds the two trusted/binary lines to .belay-audit (see above)

# 4. provision the connection secret (the DSN never rides argv or the wire)
belay secrets set postgres.dsn

# 5. the consumer program
#    use pack belay/postgres as pg
#    (the pack's declaration selects the engine; the db verbs are unchanged)

belay check src/app.belay           # admission: manifest foreigns + grant + engine
belay run --foreign go.postgres=./belay-db-pg ...
```

The DSN provisioning is part of the story because the engine needs it before
any child spawns: `go.postgres` reads the `postgres.dsn` secret from the
unlocked `.belay-secrets` store at run/serve, delivers it to the child as the
spawn-env `BELAY_DB_DSN` (never argv, never the wire, never logged), and
refuses loudly (`E_SECRET_MISSING` naming `belay secrets set postgres.dsn`)
when the store is missing or the secret unprovisioned (spec §1.3, increments
4's landed doors).

## Layout

```
packs/belay/postgres/
  pack.manifest        # pack/v1: name belay/postgres, v0.1.0, content_hash,
                       # contents foreign:go.postgres:sha256:<ForeignHash>
  README.md            # this file
  src/
    postgres.belay     # the checked-foreign engine declaration
```

## Sources

- `.redteam/design-sqlite-postgres-spec.md` §1.5 + §2 increment 5 — the pack
  manifest shape and the three-pin story; §0 — SQLite stays bundled.
- `.redteam/design-pack-format.md` §2 — the checked-foreign declaration and
  its audit-grant story ("three pins, two lines, one pack").
- `check/audit.go` — the grant grammar, `ForeignHash`, and the `binary_sha256`
  flow the README documents.
