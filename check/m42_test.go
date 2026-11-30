package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// m42FSProgram is the fs-root case: a world with a declared root, a route that
// reads through the fs capability, and no human --fs-real grant. The request
// reason must come from the program (the route name and the literal path),
// never from an agent's prose.
const m42FSProgram = `capability FsReadCapability: FsRead

world local {
  fs_root: "./data"
  capability FsReadCapability: FsRead
}

route GET /report public (fs: FsReadCapability) -> Result<String, LookupError>
{
  fs.read("notes/report.txt")
}
`

// m42ForeignProgram is the audited-foreign case: a trusted declaration with no
// `.belay-audit` grant.
const m42ForeignProgram = `foreign trusted go.auth_core
  (op: String, id: Tainted<String>) -> String

fn verify(op: String, id: Tainted<String>) -> String
{
  go.auth_core(op, id)
}
`

func loadM42(t *testing.T, name, src, world string, opts check.ProjectOptions) *check.Project {
	t.Helper()
	p := check.LoadProjectInWorldWithOptions([]check.Source{{Name: name, Src: []byte(src)}}, world, opts)
	return p
}

func grantOf(t *testing.T, reqs []check.Obligation, capability string) check.Obligation {
	t.Helper()
	for _, req := range reqs {
		if req.Kind == check.ObligationGrant && req.Capability == capability {
			return req
		}
	}
	t.Fatalf("no grant request for %q in %#v", capability, reqs)
	return check.Obligation{}
}

// TestM42FSRealRequestIsDerivedFromTheProgram pins the plain-language request:
// an fs-root world plus fs use, without the human grant, produces a grant
// obligation whose reason names the route and the path and whose scope names
// the root.
func TestM42FSRealRequestIsDerivedFromTheProgram(t *testing.T) {
	p := loadM42(t, "report.belay", m42FSProgram, "local", check.ProjectOptions{})
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("program errors = %v, want none", errs)
	}
	reqs := check.GrantRequests(p, check.Policy{Grants: map[string]bool{}})
	req := grantOf(t, reqs, "--fs-real")
	if !strings.Contains(req.Reason, "report route") {
		t.Errorf("reason = %q, want the program's route name", req.Reason)
	}
	if !strings.Contains(req.Reason, "reads") || !strings.Contains(req.Reason, "notes/report.txt") {
		t.Errorf("reason = %q, want the fs verb and literal path", req.Reason)
	}
	if !strings.Contains(req.Reason, "data/") {
		t.Errorf("reason = %q, want the declared root", req.Reason)
	}
	if !strings.Contains(req.Scope, "local") || !strings.Contains(req.Scope, "data/") {
		t.Errorf("scope = %q, want the world and root", req.Scope)
	}
	if !strings.HasPrefix(req.RequestID, "req-") {
		t.Errorf("request id = %q, want the req- prefix", req.RequestID)
	}
}

// TestM42TrustedForeignRequest pins the audit-request artifact: a trusted
// foreign without its declaration-hash grant asks the human for .belay-audit,
// naming the auth foreign exactly.
func TestM42TrustedForeignRequest(t *testing.T) {
	p := loadM42(t, "auth.belay", m42ForeignProgram, "demo", check.ProjectOptions{
		AuditGrants: map[string]string{},
	})
	reqs := check.GrantRequests(p, check.Policy{Grants: map[string]bool{}})
	req := grantOf(t, reqs, "trusted foreign")
	if req.Scope != "go.auth_core" {
		t.Errorf("scope = %q, want go.auth_core", req.Scope)
	}
	if !strings.Contains(req.Reason, "auth foreign") || !strings.Contains(req.Reason, "go.auth_core") {
		t.Errorf("reason = %q, want the auth-foreign need", req.Reason)
	}
	if !strings.Contains(req.Decide, ".belay-audit") {
		t.Errorf("decide = %q, want the human-owned file named", req.Decide)
	}
}

// TestM42AllGrantsMeansNoRequests pins the consent boundary: once the human
// has granted the fs flag and the foreign hash, the work list carries no
// authority requests.
func TestM42AllGrantsMeansNoRequests(t *testing.T) {
	src := m42FSProgram + "\n" + m42ForeignProgram
	f, err := syntax.Parse("all.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var fd *syntax.ForeignDecl
	for _, d := range f.Decls {
		if x, ok := d.(*syntax.ForeignDecl); ok {
			fd = x
		}
	}
	if fd == nil {
		t.Fatal("fixture has no foreign declaration")
	}
	p := loadM42(t, "all.belay", src, "local", check.ProjectOptions{
		AuditGrants: map[string]string{"go.auth_core": check.ForeignHash(fd)},
	})
	reqs := check.GrantRequests(p, check.Policy{Grants: map[string]bool{"--fs-real": true}})
	if len(reqs) != 0 {
		t.Fatalf("grant requests = %#v, want none when every grant exists", reqs)
	}
}

// TestM42RequestIDIsStable pins the id contract: the id is a deterministic
// hash of (capability, scope, reason), so the same program yields the same id
// on every check (and even when the display file name changes).
func TestM42RequestIDIsStable(t *testing.T) {
	pol := check.Policy{Grants: map[string]bool{}}
	p1 := loadM42(t, "report.belay", m42FSProgram, "local", check.ProjectOptions{})
	p2 := loadM42(t, "renamed.belay", m42FSProgram, "local", check.ProjectOptions{})
	r1 := grantOf(t, check.GrantRequests(p1, pol), "--fs-real")
	r2 := grantOf(t, check.GrantRequests(p2, pol), "--fs-real")
	if r1.RequestID != r2.RequestID {
		t.Fatalf("request id changed: %q vs %q", r1.RequestID, r2.RequestID)
	}
	again := grantOf(t, check.GrantRequests(p1, pol), "--fs-real")
	if again.RequestID != r1.RequestID {
		t.Fatalf("request id not stable across checks: %q vs %q", r1.RequestID, again.RequestID)
	}
}
