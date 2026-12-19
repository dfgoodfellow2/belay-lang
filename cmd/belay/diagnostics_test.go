package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestDiagnosticsMarkdownIsGenerated keeps docs/DIAGNOSTICS.md from drifting:
// the checked-in file must be byte-identical to `belay diagnostics --markdown`.
// This is the same never-drift contract as TestBuiltinsMarkdownIsGenerated and
// TestReferencesGenerated.
func TestDiagnosticsMarkdownIsGenerated(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runDiagnostics([]string{"--markdown"}, &stdout, &stderr); code != 0 {
		t.Fatalf("runDiagnostics(--markdown) exit %d; stderr: %s", code, stderr.String())
	}
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "docs", "DIAGNOSTICS.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != stdout.String() {
		t.Fatalf("%s is stale; regenerate it with:\n  go run ./cmd/belay diagnostics", path)
	}
}

// TestDiagnosticsDeterministic pins the command's output stability: the
// document is derived from a registry scan, so the only acceptable behavior is
// byte-identical output across repeated invocations.
func TestDiagnosticsDeterministic(t *testing.T) {
	first := runDiagnosticsMarkdown(t, nil)
	second := runDiagnosticsMarkdown(t, nil)
	if first != second {
		t.Fatalf("belay diagnostics output is not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
	if !strings.Contains(first, "# Diagnostics\n") {
		t.Fatalf("missing expected heading; got:\n%s", first)
	}
}

// TestDiagnosticsCoversEveryCode is the completeness pin: it reads the errors
// registry's own Code const block and asserts every literal value appears as
// a section in the generated document. A code added to the const block without
// an exit-class row fails generation; a code dropped from the document
// silently fails here.
func TestDiagnosticsCoversEveryCode(t *testing.T) {
	want := diagnosticsConstValues(t)
	if len(want) == 0 {
		t.Fatal("no code constants found; the completeness test would be vacuous")
	}
	out := runDiagnosticsMarkdown(t, nil)
	for _, code := range want {
		if !strings.Contains(out, "### `"+code+"`\n") {
			t.Errorf("registry code %q is missing from docs/DIAGNOSTICS.md output", code)
		}
	}
}

// diagnosticsConstValues parses errors/errors.go and returns the literal
// value of every `Code` constant, sorted. It deliberately reads the registry
// source rather than importing the package: the point is to catch a code the
// generator does not know about, by the same means the generator itself uses.
func diagnosticsConstValues(t *testing.T) []string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "errors", "errors.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var values []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Values) != 1 {
				continue
			}
			if t, ok := vs.Type.(*ast.Ident); !ok || t.Name != "Code" {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			value, uerr := strconv.Unquote(lit.Value)
			if uerr != nil {
				t.Fatalf("unquote %s: %v", lit.Value, uerr)
			}
			values = append(values, value)
		}
	}
	sort.Strings(values)
	return values
}

// runDiagnosticsMarkdown invokes the real command and returns stdout.
// With no arguments the command writes docs/DIAGNOSTICS.md and prints
// nothing, so the default here is --markdown: the document itself.
func runDiagnosticsMarkdown(t *testing.T, args []string) string {
	t.Helper()
	if len(args) == 0 {
		args = []string{"--markdown"}
	}
	var stdout, stderr bytes.Buffer
	if code := runDiagnostics(args, &stdout, &stderr); code != 0 {
		t.Fatalf("runDiagnostics(%v) exit %d; stderr: %s", args, code, stderr.String())
	}
	return stdout.String()
}
