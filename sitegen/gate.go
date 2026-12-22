package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/sitegen/checkbridge"
	"github.com/belay-lang/belay/syntax"
	"github.com/belay-lang/belay/tracepin"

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

// The skill file's snippets. The skill card (public/skill.md, the SKILL.md
// install for coding agents) distills the checked docs, and every fenced
// ```belay block it serves is transcribed verbatim from docs/SKILLS.md — the
// file cmd/belay/skills_test.go already runs through the real CLI. The gate
// enforces the same contract at site-build time, so the emitted card cannot
// carry a snippet the compiler has not just accepted (or, for the error
// fences, just refused with the pinned code):
//
//   - skillShapeSnippet is the "shape of a program" fence
//     (docs/SKILLS.md:44-68): all five declaration kinds in one program.
//   - skillIdentitySnippet is the login -> scoped-query pair
//     (docs/SKILLS.md:188-209).
//   - skillBrokenTaintSnippet is the `belay error=E_TAINT` fence
//     (docs/SKILLS.md:604-609); its repair in the card is prose quoted from
//     the card itself, so it stays a diagnostic case.
//
// brokenNoIdentitySnippet and fixedNoIdentitySnippet (above) are reused by the
// card's first-mistakes section — the same gated pair the landing page renders.
// The runloop spine, the counted loop, and the typed-body binder are carried
// as prose with pointers to the checked sources; the card deliberately does
// not duplicate every SKILLS.md program.
const (
	skillShapeSnippet = `role Student
scope Student(id: Int) for Student

type Account {
  owner: String
  balance: Int where balance >= 0
}

law add_commutes:
  for a: Int
  for b: Int
  a + b == b + a

fn open(owner: String, deposit: Int) -> Account
  requires is_at_least(deposit, 0)
{
  Account(owner: owner, balance: deposit)
}

route GET /students/count (p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
`

	skillIdentitySnippet = `role Student
scope Student(id: Int) for Student

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route GET /student/count
  (p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`

	skillBrokenTaintSnippet = `route GET /hello public (name: String) -> String
{
  name
}
`
)

// skillSnippetCases pins every fenced ```belay block the skill file serves,
// under the same execution standard as the canonical pair: check-green sources
// must produce zero diagnostics and error fences must produce their pinned
// code. The card's emitter draws its snippets only from this verified result.
func skillSnippetCases() []snippetCase {
	return []snippetCase{
		{Name: "skill_shape", Source: skillShapeSnippet, WantCode: ""},
		{Name: "skill_identity", Source: skillIdentitySnippet, WantCode: ""},
		{
			Name:     "broken_no_identity",
			Source:   brokenNoIdentitySnippet,
			WantCode: belayerr.ENoIdentity,
		},
		{Name: "repaired_no_identity", Source: fixedNoIdentitySnippet, WantCode: ""},
		{
			Name:     "broken_taint",
			Source:   skillBrokenTaintSnippet,
			WantCode: belayerr.ETaint,
		},
	}
}

// skillGateResult is the verified output of the skill gate: the exact source
// each of the card's snippets must serve, keyed by the snippetCase name.
// skillMd() renders from these sources and from nothing else, so the card's
// fences are byte-identical to what the compiler verified.
type skillGateResult struct {
	Sources map[string]string
}

// verifySkillGate runs the skill file's snippets through the same
// checkSnippetCase machinery as the canonical pair and returns their sources.
// A red case fails the site build before public/ is touched.
func verifySkillGate() (skillGateResult, error) {
	var out skillGateResult
	out.Sources = make(map[string]string)
	for _, tc := range skillSnippetCases() {
		if _, err := checkSnippetCase(tc); err != nil {
			return skillGateResult{}, err
		}
		out.Sources[tc.Name] = tc.Source
	}
	return out, nil
}

// diagnostic is the bridge's template-facing diagnostic shape. The gate keeps
// only its expectations/verification role; the single check path lives in
// checkbridge (shared with the WASM shell).
type diagnostic = checkbridge.Diagnostic

// checkSnippet runs one snippet through the shared check bridge, which
// prepends the module header (mirroring cmd/belay's withModuleHeader), parses
// with syntax.Parse, and checks with check.Check in this module. A snippet
// whose runloop declares a pin carries no sidecar on disk (the source is in
// memory), so the bridge is handed a covering record synthesized by replaying
// the loop through the real interpreter (coveringPinRecords below) — the same
// provision cmd/belay's verifier makes for its own fixtures.
func checkSnippet(name, src string) (checkbridge.Diagnostics, error) {
	var pins map[string][]byte
	var err error
	if strings.Contains(src, `pin "`) {
		pins, err = coveringPinRecords(name, src)
		if err != nil {
			return nil, fmt.Errorf("snippet gate: %s: pin sidecar: %w", name, err)
		}
	}
	return checkbridge.CheckWithPins(name, src, pins)
}

// coveringPinRecords synthesizes a covering pin record for every `pin` a
// source's runloops declare: it parses the headered source, lowers it through
// the in-module compiler (check project -> interp program), replays one
// zero-payload event per declared dispatch arm through the real interpreter,
// and encodes the replay via tracepin — the exact provision cmd/belay's
// writePinSidecar makes for its fixtures, in memory instead of on disk. The
// record is keyed by check.PinKey(name, pin) for the bridge's PinFS.
func coveringPinRecords(name, src string) (map[string][]byte, error) {
	headered := checkbridge.Header(name, src)
	f, err := syntax.Parse(name, []byte(headered))
	if err != nil {
		return nil, fmt.Errorf("parse for pin synthesis: %w", err)
	}
	enums := make(map[string]*syntax.EnumDecl)
	for _, d := range f.Decls {
		if e, ok := d.(*syntax.EnumDecl); ok && e != nil {
			enums[e.Name] = e
		}
	}
	project := check.LoadProjectWithOptions(
		[]check.Source{{Name: name, Src: []byte(headered)}},
		check.ProjectOptions{GeneratingPin: true, AuditAnchor: name},
	)
	if errs := project.AllErrors(); len(errs) > 0 {
		return nil, fmt.Errorf("project check for pin synthesis: %v", errs)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		return nil, fmt.Errorf("lower for pin synthesis: %w", lerr)
	}
	records := make(map[string][]byte)
	for _, d := range f.Decls {
		rlDecl, ok := d.(*syntax.RunloopDecl)
		if !ok || rlDecl == nil || rlDecl.Pin == "" {
			continue
		}
		var rl *interp.RunloopInfo
		for _, candidate := range prog.Runloops {
			if candidate.Name == rlDecl.Name {
				rl = candidate
				break
			}
		}
		if rl == nil {
			return nil, fmt.Errorf("loop %s did not lower", rlDecl.Name)
		}
		enum := enums[rlDecl.Inbox.Name]
		events := make([]interp.RawLoopEvent, 0, len(rlDecl.Arms))
		for _, arm := range rlDecl.Arms {
			variant := arm.Variant
			if j := strings.LastIndex(variant, "."); j >= 0 {
				variant = variant[j+1:]
			}
			fields := map[string]any{}
			if enum != nil {
				for _, c := range enum.Cases {
					if c.Name != variant {
						continue
					}
					for _, p := range c.CaseParams() {
						fields[p.Name] = zeroPayload(p.Type)
					}
				}
			}
			events = append(events, interp.RawLoopEvent{Variant: variant, Fields: fields})
		}
		in := interp.New(prog, interp.NewGym(1, io.Discard), interp.Options{})
		out, rerr := in.RunLoop(prog, rl, events)
		if rerr != nil {
			return nil, fmt.Errorf("replay loop %s: %w", rlDecl.Name, rerr)
		}
		if len(out.States) != len(events) {
			return nil, fmt.Errorf("loop %s: %d state(s) for %d event(s)", rlDecl.Name, len(out.States), len(events))
		}
		recordEvents := make([]tracepin.Event, len(events))
		for i := range events {
			recordEvents[i] = tracepin.Event{
				Index:   i,
				Variant: events[i].Variant,
				Fields:  events[i].Fields,
				State:   tracepin.StateDigest(interp.Render(out.States[i])),
			}
		}
		final := tracepin.StateDigest(interp.Render(out.State))
		data, encErr := tracepin.Encode(recordEvents, final)
		if encErr != nil {
			return nil, fmt.Errorf("encode loop %s record: %w", rlDecl.Name, encErr)
		}
		records[check.PinKey(name, rlDecl.Pin)] = data
	}
	return records, nil
}

// zeroPayload is the minimal JSON shape the interpreter's event binder accepts
// for one declared payload type, mirroring cmd/belay's fixture helper: the
// Base scalars' zero values, an empty list, and the tainted inner type's zero.
func zeroPayload(t *syntax.Type) any {
	if t == nil {
		return nil
	}
	if t.Kind == syntax.TypeName {
		switch t.Name {
		case "Int", "Float":
			return 0
		case "Bool":
			return false
		case "String", "Time", "Timestamp", "Duration", "Url", "Bytes", "Json":
			return ""
		case "Unit":
			return nil
		case "Tainted":
			if len(t.Args) > 0 {
				return zeroPayload(t.Args[0])
			}
		case "List":
			return []any{}
		}
	}
	return nil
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
