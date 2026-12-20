# Secrets

The sealed store, era discrimination, the anti-oracle, and the tty rule.

This block is the **credential** block: how secrets are stored, how the language refuses their leak, and how the human is the only party that can enter a passphrase. The code is `secretsstore/store.go` (the sealed-at-rest store) and `cmd/belay/secrets_cli.go` + `cmd/belay/prompt_{linux,darwin,other}.go` (the human-only CLI), with the checker-side enforcement in `check/check.go` and `errors/errors.go`.

## Load-bearing facts

- **The sealed store (SE-2a).** A single `0600` file seals credential values with XChaCha20-Poly1305 under a passphrase-derived Argon2id key. The on-disk format is versioned and explicit (magic `belay-secrets`, version u32, salt, canary-nonce + canary-ct, count, then nameLen/name/nonce/ctLen/ct per entry). **Names are stored in the clear; only values are sealed** — names are operational metadata (`secrets list` must not need a passphrase, and a missing credential must be nameable in the `E_SECRET_MISSING` repair).
- **Era discrimination.** Every entry is AEAD-bound to its *name* (the name rides as AAD), so a spliced entry refuses as corrupt rather than decrypting. A store written before the AAD binding (pre-AAD v1) opens with an honest **era-mismatch** error, not `ErrCorrupt` — and migrates on write. There is no recovery: a forgotten passphrase means the values are gone, by design.
- **The anti-oracle (`Secret<T>`).** The checker treats `Secret<T>` as a second taint lane: it flows only into *declared sinks* — the credential parameters of `Identity.verify`/`Identity.bind` and trusted-foreign `Secret<String>` parameters. Anything else is `E_SECRET_LEAK` (and `E_SECRET_MISSING`/`E_SECRET_UNDECLARED` at the doors). The corpus's eight `secret_*_leak.belay` fixtures each trip `E_SECRET_LEAK` at its own door arm, and `belay build` honestly refuses a secrets-declaring program.
- **The tty rule.** The passphrase prompt reads the tty directly with echo disabled (Linux TCGETS/TCSETS, darwin TIOCGETA/TIOCSETA) and *never* from stdin. On platforms with no echo-off tty (windows chief among them), `prompt_other.go` refuses loudly rather than echo a passphrase to the screen. This is a **human-only** path by design — the agent refusal is the contract, not a unit-tested path.

## House patterns

- **Agents never invoke `secrets`.** `belay secrets init|set|list|get|generate` is the human's surface; the command help states the standing rule. The build door's refusal of secrets-declaring programs is the compiler-side echo of the same boundary.
- **Provisioning is a deployment concern, not a flag.** The DSN/password for the Postgres pack rides the secrets store as `Secret<String>` — it never travels as a flag or a SQL fragment.
- **The store installs as the run's provisioning seam.** `secretsstore.Handle` satisfies `interp.SecretStore` directly; run/serve unlock a provisioned store fail-closed (key-file or prompt, wrong passphrase is a loud exit, no store is no run).
- **Honest limits are stated, not hidden.** A root-equivalent attacker (arbitrary code as the user, a memory scraper) is out of scope — the store defends secrets at rest against a file-reader, and says so in its header.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
