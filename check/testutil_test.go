package check_test

import (
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// moduleNameOf returns a module header's name, or "" when the source declares
// none. It scans line starts so a comment that mentions "module" is ignored.
func moduleNameOf(src []byte) string {
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "module ") {
			fields := strings.Fields(t)
			if len(fields) >= 2 {
				return fields[1]
			}
		}
	}
	return ""
}

// moduleBase derives the namespace for a headerless inline test source.
func moduleBase(name string) string {
	base := filepath.Base(name)
	if strings.HasSuffix(base, ".belay") {
		base = strings.TrimSuffix(base, ".belay")
	}
	if base == "" || base[0] < 'A' || (base[0] > 'Z' && base[0] < 'a') || base[0] > 'z' {
		return "test"
	}
	for _, r := range base {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return "test"
		}
	}
	if keywords[base] {
		return base + "_mod"
	}
	return base
}

var keywords = map[string]bool{
	"module": true, "use": true, "registry": true, "fn": true, "route": true,
	"foreign": true, "verb": true, "law": true, "scope": true, "type": true,
	"enum": true, "interface": true, "impl": true, "capability": true,
	"world": true, "role": true, "body": true, "rows": true, "exposing": true,
	"as": true, "requires": true, "ensures": true, "all": true, "when": true,
	"for": true, "in": true, "let": true, "if": true, "else": true, "return": true,
}

// ensureModule prepends the explicit header the legacy-removal rule requires.
// Test programs are inline strings, not files; this helper is the migration
// boundary for them, and the construct itself stays strict.
func ensureModule(name string, src []byte) []byte {
	if moduleNameOf(src) != "" {
		return src
	}
	return append([]byte("module "+moduleBase(name)+" exposing ()\n"), src...)
}

// parseTestSource parses an inline test source, adding a header when absent and
// using the declared module name as the display filename so the M19
// basename-consistency rule holds.
func parseTestSource(name string, src []byte) (*syntax.File, error) {
	src = ensureModule(name, src)
	if mod := moduleNameOf(src); mod != "" {
		name = mod + ".belay"
	}
	return syntax.Parse(name, src)
}

func normalizeSources(sources []check.Source) []check.Source {
	out := make([]check.Source, len(sources))
	for i, s := range sources {
		name := s.Name
		if moduleNameOf(s.Src) == "" {
			raw := strings.TrimSuffix(filepath.Base(name), ".belay")
			base := moduleBase(name)
			if base != raw {
				name = filepath.Join(filepath.Dir(name), base+".belay")
			}
		}
		out[i] = check.Source{
			Name:     name,
			Src:      ensureModule(name, s.Src),
			Pack:     s.Pack,
			PackName: s.PackName,
		}
	}
	return out
}

func loadProject(sources []check.Source) *check.Project {
	return check.LoadProject(normalizeSources(sources))
}

func loadProjectWorld(sources []check.Source, world string) *check.Project {
	return check.LoadProjectInWorld(normalizeSources(sources), world)
}

func loadProjectOpts(sources []check.Source, opts check.ProjectOptions) *check.Project {
	return check.LoadProjectWithOptions(normalizeSources(sources), opts)
}

func loadProjectWorldOpts(sources []check.Source, world string, opts check.ProjectOptions) *check.Project {
	return check.LoadProjectInWorldWithOptions(normalizeSources(sources), world, opts)
}
