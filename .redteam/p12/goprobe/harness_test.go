package goprobe

// Red-team probe harness (pass 12). Drives the CURRENT belay source (the
// repo-root `belay` binary is stale: it predates Decimal and the net arc)
// through the same entry points the CLI uses. Lives in the red-team workspace;
// the target tree is untouched.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// syntaxParse parses a source string the way the CLI does.
func syntaxParse(src string) (*syntax.File, error) {
	return syntax.Parse("probe.belay", []byte(src))
}

// checkOpts is the project-check option set used by the CLI doors.
func checkOpts() check.ProjectOptions {
	return check.ProjectOptions{AuditAnchor: "probe.belay"}
}

// loadProject runs the project check.
func loadProject(src, world string) *check.Project {
	return check.LoadProjectInWorldWithOptions([]check.Source{{Name: "probe.belay", Src: []byte(src)}}, world, checkOpts())
}

// checkSrc runs the single-file check and returns "CODE: message" lines.
func checkSrc(t *testing.T, src, world string) []string {
	t.Helper()
	f, err := syntax.Parse("probe.belay", []byte(src))
	if err != nil {
		return []string{"E_PARSE: " + err.Error()}
	}
	_ = f
	opts := check.ProjectOptions{AuditAnchor: "probe.belay"}
	project := check.LoadProjectInWorldWithOptions([]check.Source{{Name: "probe.belay", Src: []byte(src)}}, world, opts)
	var out []string
	for _, e := range project.AllErrors() {
		out = append(out, string(e.Code)+": "+e.Msg)
	}
	return out
}

// runSrc checks then runs in the gym (scripted transport, no foreign mapped).
func runSrc(t *testing.T, src, world string) (string, *errors.Err) {
	t.Helper()
	f, err := syntax.Parse("probe.belay", []byte(src))
	if err != nil {
		return "E_PARSE: " + err.Error(), nil
	}
	opts := check.ProjectOptions{AuditAnchor: "probe.belay"}
	project := check.LoadProjectInWorldWithOptions([]check.Source{{Name: "probe.belay", Src: []byte(src)}}, world, opts)
	if errs := project.AllErrors(); len(errs) > 0 {
		var sb strings.Builder
		for _, e := range errs {
			fmt.Fprintf(&sb, "%s: %s\n", e.Code, e.Msg)
		}
		return sb.String(), nil
	}
	prog, lerr := interp.LoadInWorld([]byte(src), f, world)
	if lerr != nil {
		return "", lerr
	}
	var sb strings.Builder
	gym := interp.NewGymInWorld(1, &sb, world)
	in := interp.New(prog, gym, interp.Options{})
	_, rerr := in.RunEntry()
	return sb.String(), rerr
}

func errText(e *errors.Err) string {
	if e == nil {
		return "<nil>"
	}
	return string(e.Code) + ": " + e.Msg
}
