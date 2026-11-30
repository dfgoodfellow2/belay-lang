package main

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// TestVerbsDeterministic pins the command's output stability. The reference is
// built from maps and tables, so the only acceptable behavior is byte-identical
// output across repeated invocations.
func TestVerbsDeterministic(t *testing.T) {
	first := runVerbsOutput(t, nil)
	second := runVerbsOutput(t, nil)
	if first != second {
		t.Fatalf("belay verbs output is not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
	if !strings.HasPrefix(first, "NAME") {
		t.Fatalf("missing expected header; got:\n%s", first)
	}
}

// TestVerbsJSONDecodes pins the agent surface: `--json` is an array of the
// exported interp.BuiltinVerb shape, with the required fields populated.
func TestVerbsJSONDecodes(t *testing.T) {
	out := runVerbsOutput(t, []string{"--json"})
	var verbs []interp.BuiltinVerb
	if err := json.Unmarshal([]byte(out), &verbs); err != nil {
		t.Fatalf("belay verbs --json does not decode: %v\n%s", err, out)
	}
	if len(verbs) == 0 {
		t.Fatal("belay verbs --json returned no verbs")
	}
	seen := make(map[string]bool, len(verbs))
	for _, v := range verbs {
		if v.Name == "" || v.Signature == "" || v.Source == "" || v.Family == "" {
			t.Fatalf("incomplete verb row: %+v", v)
		}
		if seen[v.Name] {
			t.Fatalf("duplicate verb row %q", v.Name)
		}
		seen[v.Name] = true
	}
}

// TestVerbsCoversEveryGymDispatch is the completeness pin: it parses the
// interpreter's real dispatch functions and asserts every string case name
// appears in the command output. A new capability method added to a `call*`
// switch without reaching the reference fails here.
func TestVerbsCoversEveryGymDispatch(t *testing.T) {
	dispatched := gymDispatchNames(t)
	if len(dispatched) == 0 {
		t.Fatal("no dispatcher case names found; the completeness test would be vacuous")
	}

	out := runVerbsOutput(t, []string{"--json"})
	var verbs []interp.BuiltinVerb
	if err := json.Unmarshal([]byte(out), &verbs); err != nil {
		t.Fatalf("decode verbs: %v", err)
	}
	have := make(map[string]bool)
	for _, v := range verbs {
		if v.Source == "primitive" || v.Source == "base-condition" {
			continue
		}
		parts := strings.SplitN(v.Name, ".", 2)
		if len(parts) == 2 {
			have[parts[1]] = true
		}
	}
	for _, name := range dispatched {
		if !have[name] {
			t.Errorf("dispatched capability verb %q is missing from `belay verbs` output", name)
		}
	}
}

// TestBuiltinsMarkdownIsGenerated keeps docs/BUILTINS.md from drifting: the
// checked-in file must be byte-identical to `belay verbs --markdown`.
func TestBuiltinsMarkdownIsGenerated(t *testing.T) {
	want := runVerbsOutput(t, []string{"--markdown"})
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "docs", "BUILTINS.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("%s is stale; regenerate it with:\n  go run ./cmd/belay verbs --markdown > docs/BUILTINS.md", path)
	}
}

// runVerbsOutput invokes the real command and returns stdout. Failures are
// fatal because every caller is asserting on successful output.
func runVerbsOutput(t *testing.T, args []string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := runVerbs(args, &stdout, &stderr); code != 0 {
		t.Fatalf("runVerbs(%v) exit %d; stderr: %s", args, code, stderr.String())
	}
	return stdout.String()
}

// receiverTypeName returns the named type of a method receiver, stripping the
// pointer star (`*gymCap` -> "gymCap").
func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	t := recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// gymDispatchNames parses the interpreter package and collects string case
// labels from `func (c *gymCap) call*` dispatch switches. It deliberately reads
// source rather than a second table: the point is to catch a dispatch name the
// verb reference does not know about.
func gymDispatchNames(t *testing.T) []string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "..", "interp")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read interp dir: %v", err)
	}

	seen := make(map[string]bool)
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !strings.HasPrefix(fn.Name.Name, "call") {
				continue
			}
			if receiverTypeName(fn.Recv) != "gymCap" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sw, ok := n.(*ast.SwitchStmt)
				if !ok {
					return true
				}
				for _, stmt := range sw.Body.List {
					cc, ok := stmt.(*ast.CaseClause)
					if !ok {
						continue
					}
					for _, expr := range cc.List {
						lit, ok := expr.(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						s, err := strconv.Unquote(lit.Value)
						if err != nil {
							continue
						}
						seen[s] = true
					}
				}
				return true
			})
		}
	}

	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	return out
}
