# Editor support for Belay

The grammar is built **from the real syntax, not guesses**: the keyword list is
the lexer's entire reserved-word table (`syntax/tok.go`), and the string,
number, comment, and declaration rules follow the lexical rules in
`docs/GRAMMAR.md` — single- and multi-line string literals with `$name` /
`${expr}` interpolation, duration literals (`3d`, `90m`), scaled decimals
(`1.25`), the module/world/route/fn/role/law/contract structure, and the
contextual keywords (`role`, `body`, `rows`, `runloop`, `trusted`, `read`,
`public`, `at_most`, the world-body entries).

## What's where

| Editor / surface | Status | Where | Notes |
|---|---|---|---|
| **VS Code** | shipped (v1) | [`code/`](code/) | TextMate grammar + check-on-save diagnostics consuming the structured `belay check` output (`{id, code, line, col, message, hints}`). Install-from-VSIX instructions in [`code/README.md`](code/README.md). No LSP yet. |
| **Sublime Text** | shipped, via the TextMate grammar | [`textmate/belay.tmLanguage`](textmate/belay.tmLanguage) | XML plist generated from `belay.tmLanguage.json`; copy into your `Packages` directory (or a `Belay` subdirectory). |
| **GitHub** | recognized | [`../.gitattributes`](../.gitattributes) | `*.belay linguist-language=Belay` makes GitHub *recognize* the extension (diffs render as plain text, file stats as Belay). Full GitHub-native highlighting needs the upstream **github/linguist** PR that registers the language with this grammar — a named follow-up. |
| **Neovim / Helix / Zed** | named follow-up | — | Blocked on **tree-sitter-belay**, the Gleam-pattern follow-up: once a tree-sitter grammar exists, Neovim gets `:TSInstall belay`, and Helix/Zed consume the same `tree-sitter` artifacts. |
| **Any LSP client** (VS Code, Neovim, Helix, Emacs) | Tier 4 follow-up | — | The VS Code extension consumes the **stable-code-as-API** diagnostic surface (`{id, code, line, col, message, hints}`) by shelling out to `belay check`. A real LSP server (`textDocument/publishDiagnostics`, hovers over hints, go-to-definition) is Tier 4 in the root README's surface table. |

## The canonical grammar

- **`textmate/belay.tmLanguage.json`** — the canonical TextMate grammar
  (`source.belay`). Keep its keyword lists in sync with `syntax/tok.go` when
  the lexer's reserved-word table changes.
- **`code/syntaxes/belay.tmLanguage.json`** — the copy the VS Code extension
  ships. Keep it identical to the canonical file.
- **`textmate/belay.tmLanguage`** — the XML plist for Sublime, generated from
  the JSON:

```sh
python3 - <<'EOF'
import json, plistlib
with open("editors/textmate/belay.tmLanguage.json") as f:
    grammar = json.load(f)
with open("editors/textmate/belay.tmLanguage", "wb") as f:
    plistlib.dump(grammar, f, fmt=plistlib.FMT_XML)
EOF
```

## Installing per editor

### VS Code

```sh
cd editors/code
npx @vscode/vsce package
code --install-extension belay-lang.belay-vscode-0.1.0.vsix
```

Details (settings, the stdin door for untitled buffers, the missing-binary
behavior): [`code/README.md`](code/README.md).

### Sublime Text

```sh
mkdir -p ~/.config/sublime-text/Packages/Belay
cp editors/textmate/belay.tmLanguage ~/.config/sublime-text/Packages/Belay/
```

(Sublime also loads the grammar from `PackageDev`-style plugin folders; the
plist above is the portable form.)

### GitHub

Nothing to install: the root `.gitattributes` registers the language. The
follow-up is an upstream [github/linguist](https://github.com/github-linguist/linguist)
PR adding `Belay` (with `source.belay` and the `.belay` extension) so GitHub
renders highlighted views, not just file stats.

### Neovim / Helix / Zed (follow-up)

Not yet — they wait on `tree-sitter-belay` (`:TSInstall belay`, the Gleam
pattern). If you need them today, a TextMate-conversion layer is the interim
path; the durable answer is the tree-sitter grammar, which also unlocks
incremental parsing for the Tier 4 LSP.
