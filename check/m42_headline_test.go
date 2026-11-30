package check_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// m42HeadlineProgram has one route, one public_write, an fs root, and an fs
// capability. The headline must name the route count, the public_write count,
// and the filesystem authority in plain language.
const m42HeadlineProgram = `world local {
  fs_root: "./data"
  capability FsCapability: FsRead, FsWrite
}

route POST /report public_write (fs: FsCapability, id: Int) -> Result<String, LookupError>
  requires at_most(10, id)
{
  fs.read("notes/report.txt")
}
`

// TestM42HeadlineNamesRoutesAndFS pins the consent surface: route counters,
// public_write count, and the fs capability are all machine-derived and
// readable without knowing Belay.
func TestM42HeadlineNamesRoutesAndFS(t *testing.T) {
	p := loadM42(t, "report.belay", m42HeadlineProgram, "local", check.ProjectOptions{})
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("program errors = %v, want none", errs)
	}
	h := check.HeadlineForProject(p, check.Policy{Grants: map[string]bool{}}, false)
	if h.Routes.Total != 1 || h.Routes.PublicWrite != 1 {
		t.Fatalf("routes = %#v, want 1 route and 1 public_write", h.Routes)
	}
	if len(h.Requests) == 0 || h.Requests[0].Capability != "--fs-real" {
		t.Fatalf("requests = %#v, want the --fs-real request", h.Requests)
	}
	text := strings.Join(check.RenderHeadline(h), "\n")
	for _, want := range []string{"1 route", "1 public_write", "filesystem access", "FsCapability"} {
		if !strings.Contains(text, want) {
			t.Errorf("headline = %q, missing %q", text, want)
		}
	}
}

// TestM42HeadlineSaysSandboxed: a demo-world program is the sandboxed gym, and
// the headline says so instead of implying host authority.
func TestM42HeadlineSaysSandboxed(t *testing.T) {
	p := loadM42(t, "simple.belay", "fn main() -> Int { 7 }\n", "demo", check.ProjectOptions{})
	h := check.HeadlineForProject(p, check.Policy{Grants: map[string]bool{}}, false)
	text := strings.Join(check.RenderHeadline(h), "\n")
	if !strings.Contains(text, "sandboxed gym") {
		t.Fatalf("headline = %q, want the sandboxed gym tier", text)
	}
	if len(h.Requests) != 0 {
		t.Fatalf("requests = %#v, want none for a sandboxed demo program", h.Requests)
	}
}

// TestM42HeadlineIsStable: the same program yields byte-identical text and JSON
// on every derivation. Ordering is explicit, never map-ordered.
func TestM42HeadlineIsStable(t *testing.T) {
	pol := check.Policy{Grants: map[string]bool{}}
	p1 := loadM42(t, "report.belay", m42HeadlineProgram, "local", check.ProjectOptions{})
	p2 := loadM42(t, "report.belay", m42HeadlineProgram, "local", check.ProjectOptions{})
	h1 := check.HeadlineForProject(p1, pol, false)
	h2 := check.HeadlineForProject(p2, pol, false)
	t1 := strings.Join(check.RenderHeadline(h1), "\n")
	t2 := strings.Join(check.RenderHeadline(h2), "\n")
	if t1 != t2 {
		t.Fatalf("headline text changed:\n%s\n---\n%s", t1, t2)
	}
	j1, err := json.Marshal(h1)
	if err != nil {
		t.Fatal(err)
	}
	j2, err := json.Marshal(h2)
	if err != nil {
		t.Fatal(err)
	}
	if string(j1) != string(j2) {
		t.Fatalf("headline JSON changed:\n%s\n---\n%s", j1, j2)
	}
	if !strings.Contains(string(j1), `"request_id"`) || !strings.Contains(string(j1), `"capability"`) {
		t.Fatalf("headline JSON = %s, want the grant-request fields", j1)
	}
}

// TestM42HeadlineShowsLawClass: a central law in force appears as the law
// obligation class, so the headline is a complete review surface.
func TestM42HeadlineShowsLawClass(t *testing.T) {
	p := loadM42(t, "laws.belay", obligationsSource, "demo", check.ProjectOptions{})
	h := check.HeadlineForProject(p, check.Policy{Grants: map[string]bool{}}, false)
	if h.LawsDeclared == 0 {
		t.Fatal("laws_declared = 0, want the central law counted")
	}
	found := false
	for _, c := range h.Obligations {
		if c.Kind == check.ObligationLaw && c.Count > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("obligations = %#v, want a nonzero law class", h.Obligations)
	}
	text := strings.Join(check.RenderHeadline(h), "\n")
	if !strings.Contains(text, "law") {
		t.Fatalf("headline = %q, want the law class", text)
	}
}
