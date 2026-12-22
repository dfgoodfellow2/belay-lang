# Site

Sitegen in-repo, the gates in the suite, the llms.txt emission, and Pages/deploy.

This block is the **website** block: how the public site is generated and deployed, and where its agent surface lives. The generator is `sitegen/` (folded into this repo at `321d278`; the old hand-written `site/` launch page was retired). It builds `public/` deterministically and offline, and its build-time gates import the in-module compiler.

## Load-bearing facts

- **Sitegen in-repo.** `go run ./sitegen` removes `public/` and regenerates it from `docs/` (read directly from the repo tree — no snapshot copy), the adopted identity assets (`sitegen/assets/`), and the embedded templates/static. Two consecutive runs are byte-identical. `public/` is CI-generated and **not committed**.
- **The gates in the suite.** The site build refuses to emit a page unless its build-time gates are green: the snippet gate (the canonical snippet pair must be check-green / pinned-diagnostic against the real compiler) and the pack gate (every pack's content hash recomputes to its manifest). A drift in docs, the README, or the compiler fails the build before `public/` is touched — never a silent half-publish. The playground's checker is compiled to WASM and embedded as base64, so it runs from `file://` with no fetch.
- **The llms.txt emission.** `sitegen/pages.go` `llmsTxt()` emits `public/llms.txt` in the llmstxt.org shape: an H1 (`belay-lang`), the blockquote summary, H2 sections listing the site pages, the agent-index building blocks (`docs/agent/blocks/*.md`, walked from the repo tree), and the source docs — each with a one-line description. The footer nav links to it.
- **The skill-file emission.** `sitegen/skill.go` `skillMd()` emits `public/skill.md` (site-root `/skill.md`): the SKILL.md-style install for coding agents — YAML frontmatter (`name: belay` + a one-paragraph "Use when…" description), a compact distillation of the checked docs, then progressive-disclosure pointers to the Tour, SKILLS.md, the docs mirror, and the pack shelf. The distillation carries no snippets of its own: every fenced ```belay block is inserted from the **skill gate** (`sitegen/gate.go` `skillSnippetCases()` — all transcribed verbatim from `docs/SKILLS.md`, which `cmd/belay/skills_test.go` already runs through the real CLI), executed through the check bridge at build time with the same check-green / pinned-diagnostic standard as the canonical pair. A runloop snippet that declares a pin gets its covering record synthesized by replaying through the in-module interpreter (`coveringPinRecords`, mirroring cmd/belay's `writePinSidecar`) and handed to the bridge via `CheckWithPins` — no filesystem sidecar exists for an in-memory source. `TestSkillMdSnippetsAreTheGatedOnes` pins the round trip: the emitted file's fences must be exactly the gated sources. The Docs page's agent strip and the Install page ("Path 5 · Install your agent — one copy-paste curl") link it; `llms.txt` gains a line pointing at it.
- **Pages/deploy.** `.github/workflows/site.yml` is the single publisher: `go run ./sitegen` → `actions/deploy-pages` of `public/`, at `belay-lang.dev` (Porkbun → GitHub Pages CNAME + DNS is the one manual, owner-owned step). The no-JS principle is really *no third-party code, no network calls, no opaque blobs* — the playground is the one labeled JS page.

## House patterns

- **Docs drift fails the deploy.** The site mirrors `docs/` at stable URLs (`public/docs/*.md` raw markdown). A change to a mirrored doc must be reflected by the next build; the CI gate is the enforcement, not a manual check.
- **The generator never touches the other repo.** Sitegen reads `docs/` and embeds templates/static in-repo; the wasm build is `-trimpath -buildvcs=false` for byte-stable output.
- **Generated-output full-tree diffing.** Because `public/` commits are generated (when staged), the commit lane diffs the *entire* working tree against the prior commit and accounts for every changed path — never exclude a path merely for absence from a hand-written list.
- **The two-mirror shape.** Site pages (`.html`) for humans, raw `.md` + `llms.txt` + `packs.json` for agents — dual-audience by design.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
