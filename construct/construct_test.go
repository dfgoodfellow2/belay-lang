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

// TestCorpusFixturesDeclareModules is the legacy-removal migration assertion:
// every committed red-team fixture now declares a module.
func TestCorpusFixturesDeclareModules(t *testing.T) {
	dir := filepath.Join("..", "testdata", "redteam")
	n := 0
	var err error
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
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
		if !strings.Contains(string(data), "module ") {
			t.Errorf("%s declares no module header", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	if n != 102 {
		t.Errorf("corpus fixtures = %d, want 102", n)
	}
}
