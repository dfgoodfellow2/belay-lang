# Belay for VS Code

Syntax highlighting for `.belay` files plus **check-on-save diagnostics**.

## What it does

- **Language registration**: `.belay` files open as Belay with the TextMate
  grammar (`syntaxes/belay.tmLanguage.json`, built from `docs/GRAMMAR.md` and
  the lexer keyword table in `syntax/tok.go`).
- **Check-on-save diagnostics**: every save (and open) of a `.belay` file runs
  `belay check --world <world> <file>` and publishes the structured output as
  `Diagnostic[]`:
  - the squiggle position is the diagnostic's `line`/`col` (1-based, as
    emitted);
  - the problem's code is the **stable E-code** (`E_TYPE`, `E_TAINT`,
    `E_HOLE`, ...) — agents key documentation and retry policy off these
    strings, so they never change once shipped;
  - every `hints[]` entry becomes **related information** on the diagnostic,
    so the next move (did-you-mean candidates, the violated claim, the
    counterexample values) is one hover away;
  - `E_HOLE` (a typed hole, `...`) renders as a **warning**, not an error: a
    hole states what the compiler expects, it is not a mistake.
- Untitled buffers are checked through the stdin door (`belay check` with no
  source arguments reads stdin).
- `Belay: Check the current file` (command palette) re-checks on demand.

## What it does not do (yet)

There is **no LSP server**. The diagnostics-via-CLI pattern is the v1: it uses
the stable-code-as-API surface the `check` gate already emits, with zero new
processes beyond the CLI itself. Features that need a live server —
hover/completion/go-to-definition/incremental-reparse diagnostics — are the
Tier 4 LSP, a named follow-up (see `editors/README.md` and the root README's
surface table).

## Install from a VSIX

The extension is not published to the Marketplace; install from the repo:

```sh
cd editors/code
npx @vscode/vsce package          # writes belay-lang.belay-vscode-0.1.0.vsix
code --install-extension belay-lang.belay-vscode-0.1.0.vsix
```

`vsce` needs Node/npm; the extension itself is plain JavaScript
(`extension.js`) with no build step and no runtime dependencies beyond the
`vscode` API.

## Requirements

- The `belay` toolchain on `PATH` (or set `belay.executablePath` to its
  absolute path). **Syntax highlighting works without it; diagnostics need the
  binary.** When the binary is missing you get one error message per session,
  and highlighting keeps working.
- `belay check` may consult the repository's human-owned grant files
  (`.belay-policy` / `.belay-audit`), so open the folder that owns them — the
  check runs with the document's workspace folder as its cwd.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `belay.checkOnSave` | `true` | Run the check gate on save and open. |
| `belay.executablePath` | `belay` | The binary; absolute path or PATH name. |
| `belay.world` | `demo` | The capability world passed to `--world` (M18b). |
