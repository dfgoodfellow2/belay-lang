package telemetry

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNoNetworkImports is the structural pin for D-T1 (zero egress). The
// telemetry package must import nothing from `net`: not net, net/http,
// net/url, net/netip, or golang.org/x/net. The package is the only place that
// knows where measurements go, so if it cannot dial out, no measurement can
// leave the machine. The test greps the package's real import declarations,
// including test files, rather than trusting a prose claim.
func TestNoNetworkImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no package files found")
	}
	fset := token.NewFileSet()
	for _, file := range files {
		parsed, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, imp := range parsed.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: bad import literal %s", file, imp.Path.Value)
			}
			if isNetworkImport(path) {
				t.Errorf("%s imports %q: the telemetry package must import nothing from net (D-T1: zero egress)", file, path)
			}
		}
	}
}

func isNetworkImport(path string) bool {
	return path == "net" ||
		strings.HasPrefix(path, "net/") ||
		path == "golang.org/x/net" ||
		strings.HasPrefix(path, "golang.org/x/net/")
}
