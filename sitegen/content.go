package main

import "html/template"

// Landing copy transcribed from the Belay repository's front door
// (README.md, read at the repo's current HEAD) and its retired launch page
// (site/index.html, whose falsifiable section survives here): the three
// statements, lede, status line, "What works today" table + editor-support
// line, thesis quote, and the falsifiable section are reused verbatim. No
// layout or identity is taken from those pages.
//
// Status, work-row cells, and falsifiable criteria are trusted static
// fragments because they carry inline <code>/<strong> markup from the
// transcribed source.

type statement struct {
	Label  string
	Text   string
	Accent bool
}

type workRow struct {
	Surface template.HTML
	State   template.HTML
	Limit   template.HTML
}

type criterion struct {
	Label string
	Body  template.HTML
	Link  *pageLink
}

type cta struct {
	Label string
	Href  string
	Class string
}

// featured is the landing page's checker demo. Every source and diagnostic
// field comes from the build-time snippet gate's verified result; only the
// labels and the launcher-authoritative fix line are site copy.
type featured struct {
	Label        string
	Heading      string
	Caption      string
	ProgramLabel string
	Program      string
	DiagLabel    string
	Diagnostics  []diagnostic
	FixLabel     string
	Fix          string
	FixLine      string
}

type landing struct {
	PositioningHeading string
	PositioningSubline string
	PositioningSupport string
	Statements         []statement
	Lede               []string

	AgentLabel string
	AgentText  string

	Featured featured

	CTAs []cta

	ThesisHeading string
	ThesisQuote   string

	StatusHeading string
	StatusBody    template.HTML

	WorksHeading string
	Works        []workRow
	WorksCoda    template.HTML
	WorksEditor  template.HTML

	FalsifiableHeading     string
	FalsifiableIntro       string
	FalsifiableCriteria    []criterion
	FalsificationStatement template.HTML
}

func landingContent(gate snippetGateResult) *landing {
	return &landing{
		PositioningHeading: "Belay is a security-first, agent-first backend language.",
		PositioningSubline: "The review unit is the signature.",
		PositioningSupport: "Checked, pinned, runnable — never “trust the diff”.",
		Statements: []statement{
			{Label: "Mission", Text: "Trustworthy backends, built by agents, governed by humans."},
			{Label: "Product line", Text: "Reads like a spec. Executes like a backend."},
			{Label: "North star", Text: "No silent security regressions.", Accent: true},
		},
		Lede: []string{
			"Belay is a language for code that agents write and people approve without reading it line by line. It is for teams where an agent writes the backend and a human signs off the claims. Contracts and laws are machine-checked; authority lives in parameter types; anything undecided is reported, never assumed.",
			"Belay is for security-critical, authority-heavy, small-schema API backends — Go remains the right default everywhere else.",
		},

		AgentLabel: "Agent-first audience",
		AgentText:  "Raw markdown served at stable URLs for agents.",

		Featured: featured{
			Label:        "Featured",
			Heading:      "The checker on one route",
			Caption:      "Verified at build time by the compiler (see README).",
			ProgramLabel: "The program",
			Program:      gate.BrokenSource,
			DiagLabel:    "What the checker says",
			Diagnostics:  gate.BrokenDiagnostics,
			FixLabel:     "The fix",
			Fix:          gate.FixedSource,
			FixLine:      "Check-green. The same build that renders this page proved it.",
		},

		CTAs: []cta{
			{Label: "Take the Tour", Href: "tour.html", Class: "btn-primary"},
			{Label: "Try the checker", Href: "playground.html", Class: "btn-secondary"},
		},

		ThesisHeading: "The omission sentence is the thesis",
		ThesisQuote:   "The step nobody wrote is the bug — a forgotten login check, an unaccounted route, a missing claim, an unowned resource. In Belay those omissions are compile errors or explicitly accounted entries, never silent defaults.",

		StatusHeading: "Status",
		StatusBody:    template.HTML(`<strong>M44 / RUN-4</strong> — post MF (multi-file projects) and C-3 (the compiled serve tier), with the NET arc (NET-1–3), the auth pack (AP-1–4), and the secrets arc (SE-1–2b) landed. <code>go test ./...</code> is green, the red-team corpus is <strong>182/182 pinned verdicts pass</strong>. (A generated <code>STATUS.md</code> becomes a wiki Pattern C artifact; this sentence is the front-door status.)`),

		WorksHeading: "What works today",
		Works: []workRow{
			{
				Surface: `<code>fmt</code>, <code>parse</code>`,
				State:   `[today]`,
				Limit:   `Formatter drops comments outside bodies; the AST does not retain them.`,
			},
			{
				Surface: `<code>check</code>`,
				State:   `[today]`,
				Limit:   `Decidable fragment is z3-free; body checking is deliberately small.`,
			},
			{
				Surface: `<code>proof</code>`,
				State:   `[today]`,
				Limit:   `Requires <code>z3</code> on <code>PATH</code>; three verdicts — opaque predicates and nonlinear/division claims stay UNKNOWN (exit 3), never failures.`,
			},
			{
				Surface: `Law conformance`,
				State:   `[today]`,
				Limit:   `Central laws demand per-binding conformance: a bound function's PROVEN <code>ensures</code> must entail the law claim at its parameters (two-query entailment — PROVEN on entailment-UNSAT, VIOLATED = hard error, UNKNOWN = advisory), three verdicts, never failures. Proofs compose through the call chain: a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers — forward references included, in any declaration order. The honest gaps are exactly two: a cycle in the call graph leaves every member permanently UNKNOWN, and a contract-less intermediary leaves its callers UNKNOWN. Pinned by <code>check/proof_fixpoint_test.go</code>.`,
			},
			{
				Surface: `<code>run</code>`,
				State:   `[today]`,
				Limit:   `Deterministic gym; runloops replay from the committed <code>pin</code> under four door rules (check refuses an unpinned/malformed/uncovered record, run compares, build bakes, serve never loads). Still no real OS threads.`,
			},
			{
				Surface: `<code>build</code>`,
				State:   `[today]`,
				Limit:   `C backend, differential-tested against <code>run</code> on the compiled fragment (full ability-parity is the named post-flip arc — see the honest limits in <a href="docs/DEPLOY.md"><code>docs/DEPLOY.md</code></a>); still refuses channels/tasks, real-fs worlds, and unmapped net/foreigns with <code>E_BUILD</code>.`,
			},
			{
				Surface: `<code>test</code>`,
				State:   `[today]`,
				Limit:   `182/182 pinned verdicts, plus sampled laws — a sample is evidence, never a proof.`,
			},
			{
				Surface: `<code>serve</code>`,
				State:   `[today]`,
				Limit:   `Routes, in-memory sessions, and transport config; route bodies run CONCURRENTLY behind the admission gate — <code>--max-in-flight</code>, default 64 (<code>0</code> is the operator's explicit unbounded opt-out) — with the program-identity property pinned under <code>-race</code> (each response equals its serial twin). The honest ceilings: db throughput stays one child round-trip at a time (the single-writer child-set — one child = one SQLite writer; the writer pool is the named I8 rider), the compiled tier stays serialized, and a mapped-db live loop is refused. C-3 compiles it to one Landlock-confined C binary. Deployment is loopback-only.`,
			},
			{
				Surface: `Net capability`,
				State:   `[today]`,
				Limit:   `Kernel <code>net.host(...)</code> scope; the audited <code>go.net</code> foreign does resolve-once, private/metadata range checks, body caps, and deadlines. The SSRF story is in the types: a <code>Tainted</code> host cannot choose the target.`,
			},
			{
				Surface: `Auth`,
				State:   `[today]`,
				Limit:   `<code>go.auth_core</code> (Argon2id, HMAC sessions) plus <code>packs/belay/auth</code>: login, revocation, device exchange. A trusted foreign still needs a human <code>.belay-audit</code> grant; OIDC is a named rider.`,
			},
			{
				Surface: `<code>belay new</code>`,
				State:   `[today]`,
				Limit:   `The golden-path scaffold: stage-and-rename atomic, toolchain pin stamped at birth. The template is a small skeleton, versioned with the language.`,
			},
			{
				Surface: `Collections`,
				State:   `[today]`,
				Limit:   `Lists, maps, sets, flat record keys, comprehensions, and sorted-key iteration. No bracketed indexing; map keys are scalars or one-level flat records.`,
			},
			{
				Surface: `Numeric pair`,
				State:   `[today]`,
				Limit:   `<code>Decimal&lt;scale&gt;</code> and <code>Interval</code> are exact and deterministic. There is no decimal solver: a decimal claim is concrete, not symbolic.`,
			},
			{
				Surface: `Migrations`,
				State:   `[today]`,
				Limit:   `The schema-migration deployment lane: ordered <code>migrations/</code>, a manifest, re-run-safe rules. The compiler reads data and never applies a migration.`,
			},
			{
				Surface: `<code>belay migrate</code>`,
				State:   `[today]`,
				Limit:   `Mechanical rewrites only; a proposed generic claim is a <code>REVIEW</code> stub, and every migrated file is re-checked, not certified.`,
			},
			{
				Surface: `<code>belay packs</code>`,
				State:   `[today]`,
				Limit:   `Installs a local pack tree, pins the content hash, and verifies the closure. Remote fetch and a curated index are deferred (Q1).`,
			},
			{
				Surface: `<code>belay verbs</code>`,
				State:   `[today]`,
				Limit:   `Machine-derived canonical list; <code>--markdown</code> regenerates <code>docs/BUILTINS.md</code>, pinned by a test. Presence says a verb exists, not that it is right for a claim.`,
			},
			{
				Surface: `Foreign harness`,
				State:   `[today]`,
				Limit:   `Out-of-process, Landlock-confined to a scratch directory, per-call timeout; the trusted tier is human-audit-pinned. Still no virtual-tree view or per-endpoint net grant.`,
			},
			{
				Surface: `Plain-language claim rendering`,
				State:   `[planned]`,
				Limit:   `The review surface humans actually need; see <a href="https://github.com/dfgoodfellow2/belay-lang#trust-and-limits">Trust and limits</a>.`,
			},
			{
				Surface: `Deploy guide`,
				State:   `[today]`,
				Limit:   `<a href="docs/DEPLOY.md"><code>docs/DEPLOY.md</code></a> is the full deployment guide — Docker, bare-binary + systemd, nfpm packages, secrets — backed by <code>release.yml</code>, the <code>Dockerfile</code>, and <code>nfpm.yaml</code>. It is a guide, not a hosted platform.`,
			},
			{
				Surface: `LSP, <code>belay surface --ts</code> (Tier 4)`,
				State:   `[planned]`,
				Limit:   `Decided; not built.`,
			},
		},
		WorksCoda:   `The table is the current surface, not a roadmap; the <code>[planned]</code> rows are the only forward claims in this file. Every <code>[today]</code> row is exercised by the test suite or the pinned corpus.`,
		WorksEditor: `Editor support: the TextMate grammar and a VS Code extension with check-on-save diagnostics live in <a href="https://github.com/dfgoodfellow2/belay-lang/blob/main/editors/README.md"><code>editors/</code></a> — the LSP is Tier 4 ([planned]).`,

		FalsifiableHeading: "The thesis is falsifiable",
		FalsifiableIntro:   "The language promises three things, each measured:",
		FalsifiableCriteria: []criterion{
			{
				Label: "Ease of use for an agent",
				Body:  "a cold agent builds a working, checked backend without hand-holding. Measured monthly by a fresh-agent onboarding test.",
				Link:  &pageLink{Label: "First record: Dec 2026 — 3/5, published as written. →", Href: "measurements.html"},
			},
			{
				Label: "Safe and provable",
				Body:  "nothing holds silently: every guarantee is proven or visibly UNKNOWN, and no security regression lands without a named retraction. Enforced by the verdict-diff gate over the pinned corpus.",
			},
			{
				Label: "Human-governed",
				Body:  "grants, retractions, and milestone declarations are made by a person. Everything else is gate-decided with evidence.",
			},
		},
		FalsificationStatement: template.HTML(`this project fails when an agent cannot build a real backend inside the safety rails, or a guarantee breaks silently, or human governance becomes unenforceable theater. Adoption numbers are the strategy's scoreboard, never the thesis.`),
	}
}
