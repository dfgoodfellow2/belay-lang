package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// engineForeignSrc is the minimal audited-foreign shape with an `engine:`
// clause. The name and the engine are independent: the foreign is named by its
// declaration, the engine by the clause (design-sqlite-postgres-spec §1.4).
const postgresForeignSrc = `module engine exposing ()

foreign trusted go.pg
  (op: String) -> String
  engine: go.postgres
`

// checkEngineDecl parses and checks src with a matching audit grant for every
// foreign it declares, so the only diagnostics that can come back are the
// engine clause's own judgments.
func checkEngineDecl(t *testing.T, src string) belayerr.List {
	t.Helper()
	f, err := syntax.Parse("engine.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	grants := map[string]string{}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok {
			grants[fd.Name] = check.ForeignHash(fd)
		}
	}
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "engine.belay", Src: []byte(src)}},
		check.ProjectOptions{AuditGrants: grants},
	)
	return p.AllErrors()
}

// TestCheckForeignEnginePostgresAccepted pins increment 1's opening: `engine:
// go.postgres` is a legal declaration at check. The name joins the closed set
// before the pack's child exists — check accepts the name, and the run/serve
// doors refuse for want of the child, never a silent sqlite fallback.
func TestCheckForeignEnginePostgresAccepted(t *testing.T) {
	errs := checkEngineDecl(t, postgresForeignSrc)
	if len(errs) != 0 {
		t.Fatalf("engine go.postgres refused: %v", errs)
	}
}

// TestCheckForeignEngineUnknownRefused pins the closed set: a name outside it
// (`go.mysql`, or a typo like `go.postgrs`) is refused with a hint that names
// the whole set — the "silent fallback to sqlite" cannot happen.
func TestCheckForeignEngineUnknownRefused(t *testing.T) {
	src := `module engine exposing ()

foreign trusted go.pg
  (op: String) -> String
  engine: go.mysql
`
	errs := checkEngineDecl(t, src)
	found := false
	for _, e := range errs {
		if e.Code == belayerr.EForeign && strings.Contains(e.Msg, "unknown engine `go.mysql`") {
			found = true
			hints := strings.Join(e.Hints, "\n")
			if !strings.Contains(hints, "known engines: go.postgres, go.sqlite") {
				t.Fatalf("refusal hint does not name the closed set: %v", e.Hints)
			}
		}
	}
	if !found {
		t.Fatalf("engine go.mysql = %v, want an unknown-engine refusal", errs)
	}
}
