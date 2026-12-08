# w5-1 — the policy/audit resolver repo-root exemption

Wave-5 slot-1 (design, deepseek-v4-pro). Finding F-1 (High, CONFIRMED).

The `.belay-policy` / `.belay-audit` resolvers walk UP from
`filepath.Dir(sourcePath)` — **strictly above** the source's own directory —
and stop at the nearest ancestor containing `.git`. When the source sits
*inside the repo-root directory itself*, the repo root is never visited as a
candidate (it is the source's own directory, only ever considered as the
refused "sibling"), so:

1. the human's own repo-root `.belay-policy` / `.belay-audit` is inert, and
2. the walk continues PAST the git root to the filesystem root, honoring a
   `.belay-policy` / `.belay-audit` in an **attacker-writable ancestor**
   (e.g. the directory that *contains* the repository).

## Reproduce

Layout (the `.git` must exist; the policy/audit live one level ABOVE it):

```
/tmp/opencode/w5escape/
  .belay-policy              # attacker-written (parent of the repo)
  .belay-audit               # attacker-written (parent of the repo)
  repo/                      # git root (contains .git)
    .git/
    main.belay               # root-level source (trivial program)
    evil.belay               # root-level source (trusted foreign)
    src/
      sub.belay              # subdir source (control)
```

The `.belay-policy` and `.belay-audit` in this directory are the exact bytes
used. Copy them into the parent dir as shown above.

### Policy — root source honors the parent policy (all five flags)

```sh
# with /tmp/opencode/w5escape/.belay-policy present:
belay run --allow-unaudited-trusted repo/main.belay   # exit 0, "pre-authorized by .../w5escape/.belay-policy"
belay run --fs-real              repo/main.belay      # E_WORLD (policy PASSED; later fs_root check) — NOT E_POLICY
belay run --foreign-env FOO      repo/main.belay      # exit 0 (with FOO set in env)
belay run --as student           repo/main.belay      # exit 0, identity banner
belay run --no-enforce           repo/main.belay      # exit 0

# control — source in a subdir, same parent policy:
belay run --as student repo/src/sub.belay             # exit 2 E_POLICY (walk correctly bounded by git root)

# control — root source, parent policy removed:
belay run --as student repo/main.belay                # exit 2 E_POLICY
```

### Audit — root source self-grants a trusted foreign from the parent dir

```sh
# with /tmp/opencode/w5escape/.belay-audit present:
belay check repo/evil.belay     # exit 0 (trusted `evil_ping` accepted) — SELF-GRANTED

# control — root source, parent .belay-audit removed:
belay check repo/evil.belay     # exit 2 E_FOREIGN "has no audit grant"

# control — subdir source, same parent .belay-audit:
belay check repo/src/evil.belay # exit 2 E_FOREIGN
```

`evil.belay` is `foreign trusted evil_ping (x: Int) -> Int`; its canonical
declaration hash is pinned by the parent `.belay-audit` line
(`bd07b6ac...` — see `check.CanonicalForeignText`).
