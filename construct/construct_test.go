package construct

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func src(name, text string) Source {
	return Source{Name: name, Src: []byte(text)}
}

// fileNamed returns the construct file with the given display name. The
// construct sorts its source set canonically (P8-S3-1), so tests must not
// assume the authored argument order when asserting per-file diagnostics.
func fileNamed(t *testing.T, p *Program, name string) *File {
	t.Helper()
	for _, f := range p.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("file %q not in construct %v", name, fileNames(p))
	return nil
}

func fileNames(p *Program) []string {
	names := make([]string, len(p.Files))
	for i, f := range p.Files {
		names[i] = f.Name
	}
	return names
}

func hasCode(errs belayerr.List, code belayerr.Code) bool {
	for _, e := range errs {
		if e.Code == code {
			return true
		}
	}
	return false
}

// TestConstructDeterministic: two loads of the same file set produce identical
// neutral programs. Determinism is a property of the construct, pinned here.
// The construct sorts the final source set, so Files is canonical order — not
// the authored argument order (P8-S3-1).
func TestConstructDeterministic(t *testing.T) {
	// Authored users-first on purpose: the construct must reorder to report,
	// users because `report.belay` sorts before `users.belay`.
	sources := []Source{
		src("users.belay", "module users exposing (balance_of)\n\nfn balance_of(id: Int) -> Int\n{\n  id\n}\n"),
		src("report.belay", "module report exposing (total)\n\nuse users\n\nfn total(id: Int) -> Int\n{\n  users.balance_of(id)\n}\n"),
	}
	one := Construct(sources, "demo")
	two := Construct(sources, "demo")
	if !reflect.DeepEqual(one, two) {
		t.Fatal("two constructs of the same file set are not identical")
	}
	if len(one.Files) != 2 || one.Files[0].Name != "report.belay" || one.Files[1].Name != "users.belay" {
		t.Fatalf("files = %v, want canonical sorted order (report, users)", one.Files)
	}
	if one.DeclModules["balance_of"] != "users" || one.DeclModules["total"] != "report" {
		t.Fatalf("decl provenance = %v", one.DeclModules)
	}
}

// permutationFixture carries a cross-file qualified call, a route, a cross-file
// unqualified call (E_PRIVATE), a duplicate top-level item (the checker's
// E_COLLISION), and a construct-level E_UNMATCHED_WORD. It is the P8-S3-1
// repro A shape: whichever file is registered first owns the collision and the
// E_PRIVATE repair names the exposing module.
func permutationFixture() []Source {
	return []Source{
		src("alpha.belay", `module alpha exposing (one)

fn helper() -> Int
{
  1
}

fn one() -> Int
{
  helper()
}
`),
		src("beta.belay", `module beta exposing (two)

fn helper() -> Int
{
  2
}

fn two() -> Int
{
  helper()
}
`),
		src("main.belay", `module main exposing (main)

use alpha
use ghost

route GET /health public () -> Int
{
  200
}

fn main() -> Int
{
  alpha.one()
}

fn loose() -> Int
{
  one()
}
`),
	}
}

// renderErrors flattens a diagnostic list to its observable text, in order. It
// keeps provenance (line, column, code, message, hints) so an order flip that
// merely changes which file owns a diagnostic still fails the comparison.
func renderErrors(errs belayerr.List) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		if e == nil {
			continue
		}
		out = append(out, e.Error())
	}
	return out
}

// TestConstructPermutationInvariant is the genuine P8-S3-1 determinism pin: one
// file set loaded in three authored orders yields the same canonical Files
// order, the same Digest, the same routes, and byte-identical construct
// diagnostics (including the first-declared collision provenance).
func TestConstructPermutationInvariant(t *testing.T) {
	files := permutationFixture()
	orders := [][]int{
		{0, 1, 2}, // natural
		{2, 1, 0}, // reversed
		{1, 0, 2}, // shuffled
	}
	var wantNames, wantDiags, wantRoutes []string
	var wantDigest string
	for i, order := range orders {
		srcs := make([]Source, 0, len(order))
		for _, idx := range order {
			srcs = append(srcs, files[idx])
		}
		p := Construct(srcs, "demo")
		var names, diags, routes []string
		for _, f := range p.Files {
			names = append(names, f.Name)
			diags = append(diags, renderErrors(f.Errors)...)
		}
		for _, rt := range p.Routes {
			routes = append(routes, rt.Method+" "+rt.Path)
		}
		if i == 0 {
			wantNames, wantDiags, wantRoutes, wantDigest = names, diags, routes, p.Digest()
			if len(wantNames) != 3 || wantNames[0] != "alpha.belay" || wantNames[1] != "beta.belay" || wantNames[2] != "main.belay" {
				t.Fatalf("canonical files = %v, want alpha, beta, main", wantNames)
			}
			if len(wantRoutes) != 1 || wantRoutes[0] != "GET /health" {
				t.Fatalf("routes = %v, want GET /health", wantRoutes)
			}
			// The construct's one diagnostic is the unknown `use ghost`.
			if len(wantDiags) != 1 || !strings.Contains(wantDiags[0], "E_UNMATCHED_WORD") {
				t.Fatalf("construct diagnostics = %v, want the unknown module", wantDiags)
			}
			continue
		}
		if !reflect.DeepEqual(names, wantNames) {
			t.Fatalf("order %d files = %v, want %v", i, names, wantNames)
		}
		if !reflect.DeepEqual(diags, wantDiags) {
			t.Fatalf("order %d diagnostics flipped:\n got %v\nwant %v", i, diags, wantDiags)
		}
		if !reflect.DeepEqual(routes, wantRoutes) {
			t.Fatalf("order %d routes = %v, want %v", i, routes, wantRoutes)
		}
		if got := p.Digest(); got != wantDigest {
			t.Fatalf("order %d digest = %s, want %s", i, got, wantDigest)
		}
	}
}

// TestConstructCollisionAttributionIsCanonical pins the S3 finding's repro A:
// with sorting, "first declared" is the canonically-first file in every authored
// order, so the E_PRIVATE repair and the E_COLLISION provenance never flip.
func TestConstructCollisionAttributionIsCanonical(t *testing.T) {
	files := permutationFixture()
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 0, 2}} {
		srcs := make([]Source, 0, len(order))
		for _, idx := range order {
			srcs = append(srcs, files[idx])
		}
		p := Construct(srcs, "demo")
		// Register order is canonical: alpha owns `helper`; beta is the
		// duplicate. DeclModules is the first-wins dictionary, and the module
		// for every shared name is stable.
		if owner := p.DeclModules["helper"]; owner != "alpha" {
			t.Fatalf("order %v: helper owner = %q, want alpha", order, owner)
		}
		if beta := p.Modules["beta"]; beta == nil || beta.File.Name != "beta.belay" {
			t.Fatalf("order %v: module beta not canonically registered", order)
		}
	}
}

// TestModuleCollisionPreserved: two files declaring one module name remain
// E_COLLISION in the construct.
func TestModuleCollisionPreserved(t *testing.T) {
	p := Construct([]Source{
		src("one/users.belay", "module users exposing ()\n"),
		src("two/users.belay", "module users exposing ()\n"),
	}, "demo")
	two := fileNamed(t, p, "two/users.belay")
	if !hasCode(two.Errors, belayerr.ECollision) {
		t.Fatalf("second file errors = %v, want E_COLLISION", two.Errors)
	}
}

// TestPrivateResolutionPreserved: exposure is enforced by resolution. An
// exposed item resolves to its declaration; a private one does not, so every
// consumer inherits the E_PRIVATE boundary without re-deriving it.
func TestPrivateResolutionPreserved(t *testing.T) {
	p := Construct([]Source{
		src("users.belay", "module users exposing (balance_of)\n\nfn balance_of(id: Int) -> Int\n{\n  id\n}\n\nfn secret(id: Int) -> Int\n{\n  id\n}\n"),
		src("report.belay", "module report exposing (total)\n\nuse users\n\nfn total(id: Int) -> Int\n{\n  users.balance_of(id)\n}\n"),
	}, "demo")
	report := fileNamed(t, p, "report.belay")
	exposed := p.ResolveCallee(report, "users.balance_of", "")
	if exposed.Kind != CalleeFunction || exposed.Target != "balance_of" {
		t.Fatalf("exposed resolution = %+v, want function balance_of", exposed)
	}
	private := p.ResolveCallee(report, "users.secret", "")
	if private.Kind != CalleeExternal {
		t.Fatalf("private resolution = %+v, want external (E_PRIVATE boundary)", private)
	}
}

// TestMissingModuleHeader: the legacy implicit module is gone. A headerless
// source is E_PARSE with the rename hint that names its basename.
func TestMissingModuleHeader(t *testing.T) {
	p := Construct([]Source{src("a.belay", "fn callee() -> Int\n{\n  3\n}\n")}, "demo")
	errs := p.Files[0].Errors
	if !hasCode(errs, belayerr.EParse) {
		t.Fatalf("errors = %v, want E_PARSE", errs)
	}
	joined := ""
	for _, e := range errs {
		joined += e.Msg + "\n" + strings.Join(e.Hints, "\n") + "\n"
	}
	if !strings.Contains(joined, "module a") {
		t.Fatalf("diagnostic = %q, want the `module a` rename hint", joined)
	}
	if p.Files[0].Module.ExposesItem("callee") {
		t.Fatal("recovery module must expose nothing")
	}
}

// TestResolveItemCentralizesExposureDiagnostics: the construct, not the
// checker, renders the exposure diagnostics. An exposed item resolves; a
// private one is E_PRIVATE; a non-exposable kind is E_PRIVATE with its
// rationale; an unknown name is E_UNMATCHED_WORD.
func TestResolveItemCentralizesExposureDiagnostics(t *testing.T) {
	p := Construct([]Source{
		src("users.belay", "module users exposing (Account, balance_of)\n\ntype Account {\n  owner: String\n}\n\nfn balance_of(id: Int) -> Int\n{\n  id\n}\n\nfn secret(id: Int) -> Int\n{\n  id\n}\n\nforeign ping (url: String) -> Int\n"),
	}, "demo")
	m := p.Modules["users"]
	if m == nil {
		t.Fatal("module users not registered")
	}
	if kind, err := m.ResolveItem("users", 1, 1, "users", "balance_of"); err != nil || kind != "fn" {
		t.Fatalf("exposed ResolveItem = %q, %v; want fn, nil", kind, err)
	}
	if _, err := m.ResolveItem("report", 2, 2, "users", "secret"); err == nil || err.Code != belayerr.EPrivate {
		t.Fatalf("private ResolveItem err = %v, want E_PRIVATE", err)
	}
	if _, err := m.ResolveItem("report", 3, 3, "users", "missing"); err == nil {
		t.Fatal("unknown item must not resolve")
	} else if err.Code != belayerr.EUnmatchedWord {
		t.Fatalf("unknown item code = %s, want E_UNMATCHED_WORD", err.Code)
	}
	// A foreign is a non-exposable kind: qualified access is E_PRIVATE with the
	// project-scoped seam rationale prepended.
	_, err := m.ResolveItem("report", 4, 4, "users", "ping")
	if err == nil || err.Code != belayerr.EPrivate {
		t.Fatalf("foreign ResolveItem = %v, want E_PRIVATE", err)
	}
	if !strings.Contains(strings.Join(err.Hints, "\n"), "project-scoped seams") {
		t.Fatalf("foreign hints = %v, want the kind rationale", err.Hints)
	}
	// `users` may self-qualify a private call: visibility is cross-module only.
	if _, err := m.ResolveItem("users", 5, 5, "users", "secret"); err != nil {
		t.Fatalf("self-qualified private ResolveItem = %v, want nil", err)
	}
}

// TestResolveCalleeAtCarriesResolutionErrors: ResolveCallee returns the
// exposure diagnostic instead of silently staying external. A cross-file
// unqualified call resolves to its declaration but carries E_PRIVATE.
func TestResolveCalleeAtCarriesResolutionErrors(t *testing.T) {
	p := Construct([]Source{
		src("users.belay", "module users exposing (balance_of)\n\nfn balance_of(id: Int) -> Int\n{\n  id\n}\n\nfn secret(id: Int) -> Int\n{\n  id\n}\n"),
		src("report.belay", "module report exposing (total)\n\nuse users\n\nfn total(id: Int) -> Int\n{\n  users.secret(id)\n}\n\nfn bare(id: Int) -> Int\n{\n  balance_of(id)\n}\n"),
	}, "demo")
	report := fileNamed(t, p, "report.belay")
	res := p.ResolveCalleeAt(report, "users.secret", "", 7, 3)
	if res.Err == nil || res.Err.Code != belayerr.EPrivate {
		t.Fatalf("private ResolveCalleeAt = %+v, want E_PRIVATE", res)
	}
	if res.Err.Line != 7 || res.Err.Col != 3 {
		t.Fatalf("diagnostic position = %d:%d, want 7:3", res.Err.Line, res.Err.Col)
	}
	res = p.ResolveCalleeAt(report, "balance_of", "", 11, 3)
	if res.Kind != CalleeFunction || res.Target != "balance_of" {
		t.Fatalf("unqualified resolution = %+v, want function balance_of", res)
	}
	if res.Err == nil || res.Err.Code != belayerr.EPrivate {
		t.Fatalf("unqualified cross-module = %+v, want E_PRIVATE", res)
	}
	// The qualified, exposed spelling is clean.
	res = p.ResolveCalleeAt(report, "users.balance_of", "", 4, 3)
	if res.Err != nil || res.Kind != CalleeFunction || res.Target != "balance_of" {
		t.Fatalf("exposed resolution = %+v, want clean function balance_of", res)
	}
}

// TestCorpusFixturesDeclareModules is the legacy-removal migration assertion:
// every committed red-team source declares a module, except the one fixture
// whose entire point is the missing-header refusal (`mf_missing_header`). The
// count pins the .belay source files the corpus walk sees; bump it with every
// added fixture (pass 13's secret lane added the three composite-carrier
// fixtures alongside the parallel syntax lane's probes in the same
// directory; the pack-ization increment 7 lane added the two pg engine
// fixtures). The corpus runner counts door records instead (one per fixture
// door), so the two numbers need not agree.
func TestCorpusFixturesDeclareModules(t *testing.T) {
	dir := filepath.Join("..", "testdata", "redteam")
	n := 0
	headerless := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".belay") {
			return nil
		}
		n++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "module ") {
			return nil
		}
		headerless++
		if !strings.Contains(filepath.ToSlash(path), "/mf_missing_header/") {
			t.Errorf("%s declares no module header", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	if n != 185 {
		t.Errorf("corpus source files = %d, want 185", n)
	}
	if headerless != 1 {
		t.Errorf("headerless sources = %d, want exactly the mf_missing_header fixture", headerless)
	}
}

// TestVerbParamsConsumerWins pins the P8-S2-6 merge order: verb parameter
// names are project-wide and consumer-first. A pack may declare a verb of the
// same name (its own vocabulary), but the consumer's declaration owns the
// named-argument contract for that citation. Because canonicalOrder sorts by
// display name, the pack file here ("aaa/pack.belay") sorts before the
// consumer file ("z.belay"); consumer-first merging must ignore that order.
func TestVerbParamsConsumerWins(t *testing.T) {
	consumer := Source{
		Name: "z.belay",
		Src:  []byte("verb greet(name: String):\n  ensures smt.is_true(name)\n"),
	}
	pack := Source{
		Name:     "aaa/pack.belay",
		Src:      []byte("verb greet(who: String):\n  ensures smt.is_true(who)\n"),
		Pack:     "aaa/bbb@1.0.0",
		PackName: "aaa/bbb",
	}
	// Authored pack-first to prove the guard is not argument order either.
	p := Construct([]Source{pack, consumer}, "demo")
	if got := p.Files[0].Name; got != "aaa/pack.belay" {
		t.Fatalf("canonical first file = %q, want the pack file (sorts first)", got)
	}
	got := p.VerbParams["greet"]
	want := []string{"name"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("VerbParams[greet] = %v, want the consumer's %v", got, want)
	}
}
