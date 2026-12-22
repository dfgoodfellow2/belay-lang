# AGENTS.md

This is a README for agents: the standard entry an agent discovers first.
It routes and names the non-negotiables; the router holds the map.

**Start at the router: [docs/AGENT-INDEX.md](docs/AGENT-INDEX.md).** It is the
single routing level. It sends your role to one block under
[docs/agent/blocks/](docs/agent/blocks/) — discipline, gates, checker, db,
secrets, packs, backend, cli, redteam, site, projection, current — and the
blocks point at the deep docs on demand. Before writing anything, read the
discipline block: incremental-write, explicit `git add`, the step budget,
STOP after each increment.

Other agent surfaces, raw markdown at stable site URLs:

- **Skill card** — `/skill.md`: the golden-path distillation for coding
  agents; sitegen emits it into `public/` from the checked docs.
- **llms.txt** — `/llms.txt`: the site's machine-readable index.

The language's rules for programs live in the docs; this file only routes
this repository's work.
