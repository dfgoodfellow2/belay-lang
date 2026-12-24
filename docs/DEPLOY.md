# DEPLOY.md — running Belay in earnest

This is the deployment guide: the Docker path, the bare-binary + systemd path,
and the honest limits. The language's own documentation lives in
[GRAMMAR.md](GRAMMAR.md); this file is about hosts, units, containers, and
where the secrets actually live.

The release workflow (`.github/workflows/release.yml`) is the supported-systems
evidence: every tag is cross-compiled, then **smoked on a matching hosted
runner** — `belay check` on the pinned showcase fixture and `belay test` over
the red-team corpus, with the shipped binary. A platform claim in the release
notes points at that smoke job; anything without smoke evidence is labeled
"built, untested," not silently claimed.

---

## The Docker path

The Dockerfile builds a multi-stage image: the toolchain compiles
`./cmd/belay` with CGO off, and the runtime image is
`distroless/static-debian12:nonroot` — the compiled binary and nothing else.

```sh
docker build -t belay .
```

**The loopback contract first, because it decides everything else.** In v1,
`belay serve --listen` accepts loopback addresses only (`127.0.0.1:PORT` or
`::1`). The listener is deployment transport, and the policy grant does not
choose an address — a wildcard bind is refused by design. Docker's `-p`
publishing forwards to the *container's* interface, not its loopback, so the
honest way to reach a containerized serve is:

```sh
docker run --rm --network host \
  -v "$PWD/app:/srv/app" \
  belay serve --listen 127.0.0.1:8080 /srv/app/yourprogram.belay
```

`--network host` (Linux hosts) puts the container's loopback on the host's
loopback, so the server binds the address the contract allows, and the smoke-
backed loopback-only claim stays true inside the container. On non-Linux
hosts, Docker Desktop's `host` networking is a compatibility shim, not a
kernel namespace — evaluate it before trusting it. A socat sidecar forwarding
`0.0.0.0:PORT → 127.0.0.1:8080` also works, but the forwarder runs *outside*
the Landlock confinement the server applies to itself — a trade to document,
not to hide.

### The secrets unlock in container mode

A program that declares secrets needs the human's store unlocked at serve
time. `belay serve` never prompts inside a container — there is no terminal —
so mount the passphrase as a key file and pass the path:

```sh
# The passphrase file: the human created it at `belay secrets init` time and
# keeps it off the image. 0600, owned by the host user.
docker run --rm --network host \
  -v "$PWD/app:/srv/app" \
  -v "$HOME/.config/belay/belay-secrets-passphrase:/run/secrets/belay-secrets-passphrase:ro" \
  belay serve --listen 127.0.0.1:8080 \
  --secrets-key-file /run/secrets/belay-secrets-passphrase \
  /srv/app/yourprogram.belay
```

Two contracts carry over unchanged:

- the file's bytes ARE the store passphrase (trimmed of surrounding
  whitespace — mounted credential files often carry a trailing newline);
- the file must be owner-only (`0600`, or `0400` as systemd-creds writes it).
  A passphrase readable beyond its owner is **refused**, not used — the
  refusal names the fix (`chmod 600 <file>`). Check the mode a volume mount
  actually produces before assuming.

### What a container cannot do yet

- A container has no TPM-facing `--tpm2-device` story for the credential
  itself; TPM-sealing is a systemd-creds flow (next section).
- The store file `.belay-secrets` must be mounted with the source root (see
  the backed-up store note below) — it is state, not image content. Bake
  secrets into an image and you have made the image your threat model.

---

## The bare-binary + systemd path

Grab a release binary (`install.sh` verifies SHA256 and lands it in
`~/.local/bin`, or `install.sh --system` for `/usr/local/bin`), then run it
under a unit. The `--secrets-key-file` flag help states the systemd-creds
pattern end to end, verbatim:

> passphrase source for the `.belay-secrets` store on headless hosts: a file
> holding the store passphrase, readable only by its owner (0600, or 0400 as
> systemd-creds writes it). The systemd-creds pattern:
> `systemd-creds encrypt --name=belay-secrets-passphrase <passphrase-file>
> credentials/belay-secrets-passphrase` seals it (add `--tpm2-device=auto` to
> TPM-seal the credential), the unit declares
> `ImportCredential=belay-secrets-passphrase`, and systemd decrypts the
> credential to `/run/credentials/belay-secrets-passphrase` at start-up —
> pass that path here. No new crypto: the file's contents are the store
> passphrase, trimmed of surrounding whitespace

Concretely, on the host (once, at setup, as an administrator):

```sh
# the human holds the passphrase; systemd seals it into a credential
echo -n '<passphrase>' > /etc/belay/passphrase
systemd-creds encrypt --name=belay-secrets-passphrase \
  /etc/belay/passphrase /etc/credstore.encrypted/belay-secrets-passphrase
shred -u /etc/belay/passphrase
```

With `/etc/credstore.encrypted` on disk, systemd decrypts the credential to
`/run/credentials/<unit>/belay-secrets-passphrase` at start-up. The unit:

```ini
# /etc/systemd/system/belay-serve.service
[Unit]
Description=belay serve (loopback-only listener, Landlock-confined)
After=network.target

[Service]
User=belay
WorkingDirectory=/srv/app
ExecStart=/usr/local/bin/belay serve \
  --listen 127.0.0.1:8080 \
  --secrets-key-file /run/credentials/belay-serve/belay-secrets-passphrase \
  yourprogram.belay
ImportCredential=belay-secrets-passphrase
Restart=on-failure
# the server Landlocks itself after bind; these are the usual unit hardening
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/srv/app
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
```

On a Linux 6.7+ host the server's own Landlock ruleset pins the bind port as
well; on older kernels it degrades **loudly** — see the degradation tables
below. And the standing rule: `belay secrets init` is the human's command.
Provision the passphrase file the human produced; never let an agent invoke
the secrets commands.

---

## The Postgres engine path

The db verbs are engine-agnostic: a program speaks `db.row_for`/`count_for`/
`insert_for` and never SQL, and the dialect lives in a child executable behind
a hash-pinned trusted foreign. `go.sqlite` is the bundled default; the
Postgres engine is the pack-shipped alternative (`pack-ization` increments
1–7). The language-side story is [GRAMMAR.md](GRAMMAR.md)'s "Multi-dialect
position"; the pack's full wiring walkthrough is
[`packs/belay/postgres/README.md`](../packs/belay/postgres/README.md). This
section is the operator's checklist.

**1. Build the child yourself — the pack never ships binaries.** A pack
carries Belay sources and declarations, never executables (`E_PACK_BINARY`),
so the child is a deployment artifact the operator builds from the repo:

```sh
go build ./cmd/belay-db-pg
sha256sum belay-db-pg        # → the binary_sha256 value
```

**2. Install the pack and pin three facts.** `belay packs install
belay/postgres --from <tree>` materializes the bytes; `belay packs lock` writes
pin 1 (the pack content hash — lock is the only writer of `pack` lines); the
human then adds the two trusted lines to the project root's `.belay-audit`
(agents must not edit that file):

```
pack belay/postgres sha256:<pack-content-hash>
trusted go.postgres hash <ForeignHash> binary_sha256 <sha256-of-belay-db-pg>
```

Pin 2 binds the audited declaration text (a sqlite → postgres retarget is a
re-audit by construction: the `engine:` clause is part of the hashed
declaration); pin 3 binds the executable you built in step 1 — at run/serve
the harness hashes the resolved binary and refuses a mismatch. A grant without
`binary_sha256` still runs, loudly labeled "declaration-only".

**3. Provision the DSN into the sealed store.** The connection string is a
secret under the fixed name `postgres.dsn`, held by the same `.belay-secrets`
store the body-facing credentials use:

```sh
belay secrets set postgres.dsn     # the human's command; prompts for the value
```

At run/serve the harness unlocks the store (the passphrase prompt, or
`--secrets-key-file` on headless hosts — the same systemd-creds flow as the
section above) and hands the value to the child as the spawn-env
`BELAY_DB_DSN`. It is **never argv** (`ps` must not show a connect string),
**never on the wire**, and never logged or recorded; an env var readable by
the same UID via `/proc/<pid>/environ` is the accepted channel class for the
sqlite path/seed today. A missing store or an unprovisioned secret refuses
loudly **before any child spawns**:

```text
E_SECRET_MISSING: the go.postgres engine reads its connection DSN from the
`.belay-secrets` store, but no store was unlocked
  hint: provision the DSN: `belay secrets set postgres.dsn`
```

There is no silent fallback to the sqlite child.

**4. Know what the pool is for.** The child serves through a small bounded
`pgxpool` — MaxConns 4, MinConns 1, MaxConnLifetime 30m, MaxConnIdleTime 5m,
HealthCheckPeriod 1m. The sizing target is **reconnection resilience**, not
throughput: a dropped or server-restarted connection is re-established by the
pool instead of killing the child. The serve door itself is now concurrent,
bounded by its admission gate (`--max-in-flight`, default 64), but the child
remains the single-writer serialization point (the child-set at set size 1),
so the pool never carries more than one in-flight query in practice — it is
the connection layer only, never a worker pool. Pool sizing under the
concurrent serve's burstiness is the I8 owner question; nothing here
pre-builds for it.

**5. Mind the trust boundary.** The Postgres server holds the whole table,
exactly as the sqlite file does for the bundled engine: the language's scope
verbs govern callers that speak the protocol, and the DSN is what keeps every
other consumer out. Put the credential's strength where the boundary is —
dedicated role, least privilege, and the DSN backed up with the store's
passphrase discipline (the backed-up-store rules below apply unchanged).

---

## The backed-up store — the deployment's secret artifact

`.belay-secrets` (created by the human's `belay secrets init`) **is** the
deployment's secret artifact:

- It is the store. Lose it and every declared secret it holds is gone — the
  server then fails closed with `E_SECRET_MISSING`, loudly, but "loudly gone"
  is still gone.
- It is encrypted at rest (XChaCha20-Poly1305 sealed, Argon2id over the
  passphrase), so a **backup of the store is safe to make and to keep** —
  backed up with the rest of the deployment's state.
- The backup is as strong as its passphrase discipline. The passphrase is NOT
  recoverable from the store; the key file (`--secrets-key-file` source) and
  the store are two artifacts with two lives — the key file lives in
  credential storage (systemd-creds, the host's secret manager), the store
  lives in backups. If you back up the store, record *where the passphrase
  lives* — losing both halves loses the secrets, and no tool will pretend
  otherwise.

## The honest limits

- **Throughput numbers do not exist yet.** Nothing in this guide quotes
  requests/sec, proof wall-times at scale, or store open latency — no
  benchmark has been committed, so none is claimed. The proof-latency
  tracking item is a named follow-up; until it lands, evaluate on your own
  fixture and trust your own stopwatch.
- **The C tier (`belay build`) is a fragment.** The compiled backend carries a
  narrower slice of the language than the interpreter; parity is a named
  post-flip arc. The always-current statement of what degrades where is in
  the degradation tables — GRAMMAR's [RUN-4
  section](GRAMMAR.md#run-4-confinement--consent-serve-reads-real-data-under-self-landlock)
  ("Degradation is loud, per ABI and platform") for the serve confinement
  tiers (Landlock ABI 4 → 1–3 → none → non-Linux), and the README's "Honest
  degradation across the seam" for the foreign seam (`audit-verified` never
  upgrades to proven).
- **The listener is loopback-only in v1.** Every deployment path above works
  *with* that contract, not around it; if you need a non-loopback bind, that
  is a design conversation, not a flag.
