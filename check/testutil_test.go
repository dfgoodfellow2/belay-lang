package check_test

import (
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
	"github.com/belay-lang/belay/tracepin"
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
			Src:      injectTestPin(ensureModule(name, s.Src)),
			Pack:     s.Pack,
			PackName: s.PackName,
		}
	}
	return out
}

// injectTestPin is the in-memory test seam for the pin row: existing runloop
// fixtures predate `pin`, so the helper adds a sidecar clause when one is
// missing and syntheticPins supplies the matching virtual record. This keeps
// the checker's production rule strict (an unpinned loop is refused) without
// rewriting every unrelated fixture; tests for the refusal call the checker
// without this helper.
func injectTestPin(src []byte) []byte {
	lines := strings.Split(string(src), "\n")
	var out []string
	inRunloop := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "runloop ") {
			inRunloop = true
		}
		if inRunloop && strings.HasPrefix(trimmed, "pin ") {
			inRunloop = false
		}
		if inRunloop && strings.HasPrefix(trimmed, "with ") {
			out = append(out, `  pin "test.pin"`)
			inRunloop = false
		}
		if inRunloop && trimmed == "{" {
			out = append(out, `  pin "test.pin"`)
			inRunloop = false
		}
		out = append(out, line)
	}
	return []byte(strings.Join(out, "\n"))
}

// syntheticPins builds one covering record per declared pin in the normalized
// sources. The state digests are placeholders: TP-1's check rows verify
// format and constructor coverage, not the replay (that is TP-2's job).
func syntheticPins(sources []check.Source) map[string][]byte {
	out := make(map[string][]byte)
	state := tracepin.StateDigest("test")
	for _, s := range sources {
		f, err := syntax.Parse(s.Name, s.Src)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			rl, ok := d.(*syntax.RunloopDecl)
			if !ok || rl == nil || rl.Pin == "" {
				continue
			}
			events := make([]tracepin.Event, 0, len(rl.Arms))
			for i, arm := range rl.Arms {
				variant := arm.Variant
				if j := strings.LastIndex(variant, "."); j >= 0 {
					variant = variant[j+1:]
				}
				events = append(events, tracepin.Event{Index: i, Variant: variant, State: state})
			}
			if data, err := tracepin.Encode(events, state); err == nil {
				out[check.PinKey(s.Name, rl.Pin)] = data
			}
		}
	}
	return out
}

func projectOptionsWithPins(sources []check.Source, opts check.ProjectOptions) check.ProjectOptions {
	if opts.PinFS == nil {
		opts.PinFS = syntheticPins(sources)
	}
	return opts
}

func loadProject(sources []check.Source) *check.Project {
	normalized := normalizeSources(sources)
	return check.LoadProjectWithOptions(normalized, projectOptionsWithPins(normalized, check.ProjectOptions{}))
}

func loadProjectWorld(sources []check.Source, world string) *check.Project {
	normalized := normalizeSources(sources)
	return check.LoadProjectInWorldWithOptions(normalized, world, projectOptionsWithPins(normalized, check.ProjectOptions{}))
}

func loadProjectOpts(sources []check.Source, opts check.ProjectOptions) *check.Project {
	normalized := normalizeSources(sources)
	return check.LoadProjectWithOptions(normalized, projectOptionsWithPins(normalized, opts))
}

func loadProjectWorldOpts(sources []check.Source, world string, opts check.ProjectOptions) *check.Project {
	normalized := normalizeSources(sources)
	return check.LoadProjectInWorldWithOptions(normalized, world, projectOptionsWithPins(normalized, opts))
}
