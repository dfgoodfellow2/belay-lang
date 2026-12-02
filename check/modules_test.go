package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// loadM19 loads inline multi-file sources as one project. Source names end in
// .belay so an explicit module header must match its basename.
func loadM19(t *testing.T, sources ...check.Source) *check.Project {
	t.Helper()
	return loadProject(sources)
}

func m19Source(name, src string) check.Source {
	return check.Source{Name: name, Src: []byte(src)}
}

// TestModuleQualifiedAccessAndExpose: users.balance_of resolves through the
// module's expose list, and the summary keeps both the qualified spelling and
// the bare target.
func TestModuleQualifiedAccessAndExpose(t *testing.T) {
	p := loadM19(t,
		m19Source("users.belay", `module users exposing (balance_of)

fn balance_of(id: Int) -> Int
{
  id
}

fn secret(id: Int) -> Int
{
  id
}
`),
		m19Source("report.belay", `module report exposing (total)

use users

fn total(id: Int) -> Int
{
  users.balance_of(id)
}
`),
	)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	rc := resolvedCall(t, p, "balance_of")
	if rc.Kind != check.CalleeFunction {
		t.Errorf("kind = %s, want function", rc.Kind)
	}
	if rc.Call.Callee != "users.balance_of" {
		t.Errorf("callee = %q, want the qualified spelling", rc.Call.Callee)
	}
	if rc.Call.Target != "balance_of" {
		t.Errorf("target = %q, want the bare dictionary name", rc.Call.Target)
	}
}

// TestModulePrivateIsEPrivate: a qualified reference to an unexposed fn is
// E_PRIVATE with the expose-list repair.
func TestModulePrivateIsEPrivate(t *testing.T) {
	p := loadM19(t,
		m19Source("users.belay", `module users exposing (balance_of)

fn balance_of(id: Int) -> Int
{
  secret(id)
}

fn secret(id: Int) -> Int
{
  id
}
`),
		m19Source("report.belay", `module report exposing (total)

use users

fn total(id: Int) -> Int
{
  users.secret(id)
}
`),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.EPrivate)
	if len(errs) != 1 {
		t.Fatalf("E_PRIVATE = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "users.secret is not exposed by module users") {
		t.Errorf("message = %q", e.Msg)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "expose it in the module header") {
		t.Errorf("hints missing expose repair: %v", e.Hints)
	}
}

// TestModuleAliasedImport: `use users as u` makes u.balance_of resolve.
func TestModuleAliasedImport(t *testing.T) {
	p := loadM19(t,
		m19Source("users.belay", `module users exposing (balance_of)

fn balance_of(id: Int) -> Int
{
  id
}
`),
		m19Source("report.belay", `module report exposing (total)

use users as u

fn total(id: Int) -> Int
{
  u.balance_of(id)
}
`),
	)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	rc := resolvedCall(t, p, "balance_of")
	if rc.Call.Callee != "u.balance_of" {
		t.Errorf("callee = %q, want aliased spelling", rc.Call.Callee)
	}
}

// TestModuleUnqualifiedCrossModuleRejected: between two explicit modules a
// name must carry its provenance; an unqualified call is E_PRIVATE.
func TestModuleUnqualifiedCrossModuleRejected(t *testing.T) {
	p := loadM19(t,
		m19Source("users.belay", `module users exposing (balance_of)

fn balance_of(id: Int) -> Int
{
  id
}
`),
		m19Source("report.belay", `module report exposing (total)

use users

fn total(id: Int) -> Int
{
  balance_of(id)
}
`),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.EPrivate)
	if len(errs) != 1 {
		t.Fatalf("E_PRIVATE = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "declared in module `users`") {
		t.Errorf("message = %q", errs[0].Msg)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "users.balance_of") {
		t.Errorf("hints missing the qualified repair: %v", errs[0].Hints)
	}
}

// TestModuleSelfQualifiedPrivateAllowed: visibility is cross-module only, so a
// module may qualify a private item of its own.
func TestModuleSelfQualifiedPrivateAllowed(t *testing.T) {
	p := loadM19(t,
		m19Source("report.belay", `module report exposing (caller)

fn caller() -> Int
{
  report.helper()
}

fn helper() -> Int
{
  3
}
`),
	)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none (self-qualified private call)", errs)
	}
}

// TestLegacyImplicitModuleRemoved: the implicit module is gone, so an
// unqualified cross-file call is E_PRIVATE even without an explicit import.
func TestLegacyImplicitModuleRemoved(t *testing.T) {
	p := loadM19(t,
		m19Source("a.belay", "module a exposing ()\n\nfn callee() -> Int\n{\n  3\n}\n"),
		m19Source("b.belay", "module b exposing ()\n\nfn caller() -> Int\n{\n  callee()\n}\n"),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.EPrivate)
	if len(errs) != 1 {
		t.Fatalf("E_PRIVATE = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "declared in module `a`") {
		t.Errorf("message = %q", errs[0].Msg)
	}
}

// TestModuleNameCollision: two files may not declare the same module name.
func TestModuleNameCollision(t *testing.T) {
	p := loadM19(t,
		m19Source(filepath.Join("one", "users.belay"), "module users exposing ()\n"),
		m19Source(filepath.Join("two", "users.belay"), "module users exposing ()\n"),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.ECollision)
	if len(errs) != 1 {
		t.Fatalf("E_COLLISION = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "module collision") {
		t.Errorf("message = %q", errs[0].Msg)
	}
}

// TestModuleUnknownUse: `use missing` is E_UNMATCHED_WORD with candidates.
func TestModuleUnknownUse(t *testing.T) {
	p := loadM19(t,
		m19Source("report.belay", `module report exposing ()

use users

fn total() -> Int
{
  0
}
`),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.EUnmatchedWord)
	if len(errs) != 1 {
		t.Fatalf("E_UNMATCHED_WORD = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "unknown module: users") {
		t.Errorf("message = %q", errs[0].Msg)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "module users exposing") {
		t.Errorf("hints missing the declare-module repair: %v", errs[0].Hints)
	}
}

// TestModuleExposureGrowth: visibility is monotone and appending a name to the
// expose list makes it newly citable without changing the call site.
func TestModuleExposureGrowth(t *testing.T) {
	report := m19Source("report.belay", `module report exposing (total)

use users

fn total(id: Int) -> Int
{
  users.secret(id)
}
`)
	before := loadM19(t, m19Source("users.belay", `module users exposing (balance_of)

fn balance_of(id: Int) -> Int
{
  id
}

fn secret(id: Int) -> Int
{
  id
}
`), report)
	if errs := errorsWithCode(before.AllErrors(), belayerr.EPrivate); len(errs) != 1 {
		t.Fatalf("before growth E_PRIVATE = %d, want 1 (all: %v)", len(errs), before.AllErrors())
	}

	after := loadM19(t, m19Source("users.belay", `module users exposing (balance_of, secret)

fn balance_of(id: Int) -> Int
{
  id
}

fn secret(id: Int) -> Int
{
  id
}
`), report)
	if errs := after.AllErrors(); len(errs) != 0 {
		t.Fatalf("after growth errors = %v, want none", errs)
	}
	rc := resolvedCall(t, after, "secret")
	if rc.Call.Target != "secret" {
		t.Errorf("target = %q, want secret", rc.Call.Target)
	}
}

// TestModuleRoutesNotExposed: a route is an entry point, not a module item, so
// it cannot appear in an expose list and cannot be reached qualified.
func TestModuleRoutesNotExposed(t *testing.T) {
	p := loadM19(t,
		m19Source("routes.belay", `module routes exposing (reports)

route GET /reports (db: DbRead) -> Int
{
  db.count()
}
`),
	)
	errs := errorsWithCode(p.AllErrors(), belayerr.EUnmatchedWord)
	if len(errs) != 1 {
		t.Fatalf("E_UNMATCHED_WORD = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "cannot expose route `reports`") {
		t.Errorf("message = %q", errs[0].Msg)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "entry points") {
		t.Errorf("hints missing the routes-are-entry-points rationale: %v", errs[0].Hints)
	}
}

// TestModuleNonExposableKinds: foreigns, laws, verbs, and worlds cannot be
// exposed. The diagnostic names the kind and the project scope.
func TestModuleNonExposableKinds(t *testing.T) {
	cases := []struct {
		name string
		decl string
		kind string
	}{
		{"foreign", "foreign ping (url: String) -> Int\n", "foreign"},
		{"law", "law refl: for x: Int\n  x == x\n", "law"},
		{"verb", "verb two(x: Int):\n  ensures smt.le(0, x)\n", "verb"},
		{"world", "world prod {\n  capability DbCapability: DbRead\n}\n", "world"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mod := "m_" + tc.kind
			p := loadM19(t, m19Source(mod+".belay",
				"module "+mod+" exposing ("+exposeName(tc.kind)+")\n\n"+tc.decl))
			errs := errorsWithCode(p.AllErrors(), belayerr.EUnmatchedWord)
			if len(errs) != 1 {
				t.Fatalf("E_UNMATCHED_WORD = %d, want 1 (all: %v)", len(errs), p.AllErrors())
			}
			if !strings.Contains(errs[0].Msg, "cannot expose "+tc.kind) {
				t.Errorf("message = %q, want kind %s", errs[0].Msg, tc.kind)
			}
		})
	}
}

func exposeName(kind string) string {
	switch kind {
	case "foreign":
		return "ping"
	case "law":
		return "refl"
	case "verb":
		return "two"
	case "world":
		return "prod"
	}
	return kind
}

// TestMigratedProjectFixturesDemonstrateTheIdiom loads the migrated multi-file
// fixtures and pins that they now declare modules, import them, and call
// through the qualified name.
func TestMigratedProjectFixturesDemonstrateTheIdiom(t *testing.T) {
	base := filepath.Join("..", "testdata", "project")
	read := func(name string) check.Source {
		src, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		return check.Source{Name: filepath.Join(base, name), Src: src}
	}
	p := loadM19(t, read("contracts/callee.belay"), read("contracts/caller_ok.belay"))
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("migrated fixtures errors = %v, want none", errs)
	}
	if m, ok := p.Modules["callee"]; !ok {
		t.Fatalf("callee module missing: %+v", m)
	}
	if !p.Modules["callee"].ExposesItem("guarded") {
		t.Error("callee.guarded should be exposed")
	}
	rc := resolvedCall(t, p, "guarded")
	if rc.Call.Callee != "callee.guarded" {
		t.Errorf("migrated call = %q, want callee.guarded", rc.Call.Callee)
	}
}
