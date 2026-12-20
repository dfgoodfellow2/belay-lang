# Packs

Pack/v1, the manifest hash enforcement, the three-pin story, and the engine-pack format.

This block is the **extension** block: how a pack extends the dictionary (verbs, laws, fns, types, foreign declarations as Belay source), how the content hash binds trust, and how the engine packs (SQLite/Postgres) fit. The implementation is `pack/` (manifest, resolve, lock, pin) driven by `belay packs install|lock|verify` (`cmd/belay/packs.go`), with the ratified design in `.redteam/pack-ecosystem-redesign.md` and the engine-pack spec in `.redteam/design-sqlite-postgres-spec.md`.

## Load-bearing facts

- **Pack/v1.** The manifest domain is `pack/v1` (`pack/manifest.go`, `ManifestDomain`). A pack's identity is `(name, content_hash)`: `content_hash` is `sha256:<64 hex>` over the sorted set of `(relative file name, exact bytes)` for every admitted file, plus the pack's selected `world`, framed under `belay.pack.content.v1`. The `pack.manifest` file itself is excluded from the hash (it declares it). The manifest is a canonical TLV blob (`tag:decimal-length:value` in fixed order), re-using authcore's framing discipline.
- **Manifest hash enforcement.** `belay packs install` copies the bytes and prints the recomputed content hash (the consent line); `belay packs lock` writes the pin to `.belay-audit` (the lockfile *is* the audit file); `belay packs verify` re-resolves the closure strictly against the pins. Admission (`check/admission.go`) verifies the manifest's `foreign` hash against the declaration — a wrong `contents` hash or a changed declaration is refused (`E_FOREIGN`). Installed-but-unlocked grants nothing.
- **The three-pin story.** Trust is three lines: `pack belay/postgres sha256:<pack-content-hash>` (the pack's identity), `trusted go.postgres hash <ForeignHash>` (the canonical foreign declaration text), and `trusted go.postgres … binary_sha256 <sha256-of-child-binary>` (the executable produced by the owner's out-of-repo sharing build — this is the pin that makes the foreign *checked*, M37). Without the binary pin the preamble says "declaration-only grant" loudly.
- **The engine-pack format (Postgres pending).** An engine pack is a checked-foreign pack whose `foreign` declaration names an engine via the `engine:` clause, whose `contents` carries `foreign:<name>:<hash>`, and whose executable is a deployment artifact pinned by `binary_sha256`. SQLite stays **bundled** as the default engine (never pack-ized); Postgres is the pack-ized alternative, with the bundled SQLite child as the reference implementation of the interface. The engine-set opening (increment 1) is in flight; the full chain is increments 1–7.

## House patterns

- **A pack carries Belay source, never binaries and never Go.** `.belay` sources and declarations only; a binary in the tree is `E_PACK_BINARY`. The executable is produced out-of-repo and pinned by hash.
- **No curated index in v1.** Pack authors host their own bytes; the site's pack catalog (`public/packs.json`, `packs.md`) is a directory of pointers with loud trust-state labels — "Curator blessing: none" and "No code runs at install." The pin resolves trust; the channel never does.
- **Vocabulary arrives through packs; analyzer changes graduate through the kernel.** A new check surfaces as demand through a pack, then enters the kernel dictionary through the gated monotonicity process.
- **The worked examples.** `packs/belay/auth` and `packs/belay/net` are the in-repo shipped packs; the engine packs (SQLite bundled, Postgres pending) are the next.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
