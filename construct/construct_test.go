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
func TestConstructDeterministic(t *testing.T) {
	sources := []Source{
		src("users.belay", "module users exposing (balance_of)\n\nfn balance_of(id: Int) -> Int\n{\n  id\n}\n"),
		src("report.belay", "module report exposing (total)\n\nuse users\n\nfn total(id: Int) -> Int\n{\n  users.balance_of(id)\n}\n"),
	}
	one := Construct(sources, "demo")
	two := Construct(sources, "demo")
	if !reflect.DeepEqual(one, two) {
		t.Fatal("two constructs of the same file set are not identical")
	}
	if len(one.Files) != 2 || one.Files[0].Name != "users.belay" {
		t.Fatalf("files = %v, want stable load order", one.Files)
	}
	if one.DeclModules["balance_of"] != "users" || one.DeclModules["total"] != "report" {
		t.Fatalf("decl provenance = %v", one.DeclModules)
	}
}

// TestModuleCollisionPreserved: two files declaring one module name remain
// E_COLLISION in the construct.
func TestModuleCollisionPreserved(t *testing.T) {
	p := Construct([]Source{
		src("one/users.belay", "module users exposing ()\n"),
		src("two/users.belay", "module users exposing ()\n"),
	}, "demo")
	if !hasCode(p.Files[1].Errors, belayerr.ECollision) {
		t.Fatalf("second file errors = %v, want E_COLLISION", p.Files[1].Errors)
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
	report := p.Files[1]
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
	report := p.Files[1]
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
// count pins source files; the corpus runner counts door records instead.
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
	if n != 113 {
		t.Errorf("corpus source files = %d, want 113", n)
	}
	if headerless != 1 {
		t.Errorf("headerless sources = %d, want exactly the mf_missing_header fixture", headerless)
	}
}
