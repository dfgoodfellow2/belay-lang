package main

import (
	"fmt"
	"strings"

	"github.com/belay-lang/belay/sitegen/checkbridge"

	belayerr "github.com/belay-lang/belay/errors"
)

// The snippet gate checks the site's canonical E_NO_IDENTITY pair with the
// real Belay compiler — the same module this generator lives in, imported
// directly.
//
// Both snippets are transcribed verbatim from the repo's docs/SKILLS.md:
//
//   - brokenNoIdentitySnippet is the `belay error=E_NO_IDENTITY` fence
//     ("First mistakes", docs/SKILLS.md:589-596).
//   - fixedNoIdentitySnippet is the one-line repair stated immediately below
//     that fence: add `p: Principal<Student>` and use `db.count_for(p)`
//     (docs/SKILLS.md:598-599).
//
// The repo's cmd/belay/skills_test.go runs docs/SKILLS.md through the CLI and
// requires the broken snippet to fail with E_NO_IDENTITY. This gate enforces
// the same contract at site-build time: the broken form must produce
// E_NO_IDENTITY and the repaired form must be check-green. If either
// expectation drifts, the build fails instead of publishing a stale snippet.
const (
	brokenNoIdentitySnippet = `role Student

route GET /report
  (db: DbRead, id: Int) -> Int
{
  db.count()
}
`

	fixedNoIdentitySnippet = `role Student

route GET /report
  (p: Principal<Student>, db: DbRead, id: Int) -> Int
{
  db.count_for(p)
}
`
)

// snippetCase pins one snippet's expected check outcome. An empty WantCode
// means the snippet must check green (zero diagnostics); a non-empty WantCode
// requires at least one diagnostic with that stable code. The source literals
// are the headerless corpus fences; checkSnippet prepends the module header
// the compiler's own skills verifier prepends before dispatch.
type snippetCase struct {
	Name     string
	Source   string
	WantCode belayerr.Code
}

func snippetCases() []snippetCase {
	return []snippetCase{
		{
			Name:     "broken_no_identity",
			Source:   brokenNoIdentitySnippet,
			WantCode: belayerr.ENoIdentity,
		},
		{
			Name:     "repaired_no_identity",
			Source:   fixedNoIdentitySnippet,
			WantCode: "",
		},
	}
}

// diagnostic is the bridge's template-facing diagnostic shape. The gate keeps
// only its expectations/verification role; the single check path lives in
// checkbridge (shared with the WASM shell).
type diagnostic = checkbridge.Diagnostic

// checkSnippet runs one snippet through the shared check bridge, which
// prepends the module header (mirroring cmd/belay's withModuleHeader), parses
// with syntax.Parse, and checks with check.Check in this module.
func checkSnippet(name, src string) (checkbridge.Diagnostics, error) {
	return checkbridge.Check(name, src)
}

// snippetGateResult is the verified output of the canonical snippet pair: the
// two sources and the diagnostics the compiler actually produced. build passes
// it into the landing page so the featured section renders the compiler's real
// output.
type snippetGateResult struct {
	BrokenSource      string
	BrokenDiagnostics []diagnostic
	FixedSource       string
	FixedDiagnostics  []diagnostic
}

// formatDiagnostics renders the diagnostics' stable fields for a build error.
func formatDiagnostics(errs checkbridge.Diagnostics) string {
	var b strings.Builder
	for i, e := range errs {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d:%d: %s: %s", e.Line, e.Col, e.Code, e.Msg)
		for _, h := range e.Hints {
			fmt.Fprintf(&b, "\n  hint: %s", h)
		}
	}
	return b.String()
}

// checkSnippetCase runs one case through the compiler and verifies its
// expectation, returning the diagnostic fields the compiler actually produced.
func checkSnippetCase(tc snippetCase) ([]diagnostic, error) {
	errs, err := checkSnippet(tc.Name+".belay", tc.Source)
	if err != nil {
		return nil, fmt.Errorf("snippet gate: %s: check bridge: %w", tc.Name, err)
	}
	if tc.WantCode == "" {
		if len(errs) != 0 {
			return nil, fmt.Errorf("snippet gate: %s: want check-green, got %d diagnostic(s):\n%s",
				tc.Name, len(errs), formatDiagnostics(errs))
		}
		return errs, nil
	}
	if len(errs) == 0 {
		return nil, fmt.Errorf("snippet gate: %s: want %s, got check-green", tc.Name, tc.WantCode)
	}
	found := false
	for _, e := range errs {
		if belayerr.Code(e.Code) == tc.WantCode {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("snippet gate: %s: want %s, got:\n%s",
			tc.Name, tc.WantCode, formatDiagnostics(errs))
	}
	return errs, nil
}

// verifySnippetGate runs the canonical site snippets through the compiler,
// verifies their expectations, and returns the sources plus the diagnostics
// the compiler actually produced. The landing page renders from this result.
func verifySnippetGate() (snippetGateResult, error) {
	cases := snippetCases()
	var out snippetGateResult
	for i, tc := range cases {
		diags, err := checkSnippetCase(tc)
		if err != nil {
			return snippetGateResult{}, err
		}
		if i == 0 {
			out.BrokenSource = tc.Source
			out.BrokenDiagnostics = diags
		} else {
			out.FixedSource = tc.Source
			out.FixedDiagnostics = diags
		}
	}
	return out, nil
}

// verifySnippets fails if any case drifts from its expectation: a green case
// must produce zero diagnostics and a diagnostic case must include its pinned
// code. It is called at the start of build so a red gate leaves public/
// untouched.
func verifySnippets(cases []snippetCase) error {
	for _, tc := range cases {
		if _, err := checkSnippetCase(tc); err != nil {
			return err
		}
	}
	return nil
}
