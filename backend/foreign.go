package backend

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// ForeignSpec is the resolved build-time description of one declared foreign.
// It is a backend-local mirror of the harness inputs the checker and audit
// layers produce, so the backend does not depend on either package.
//
// Binary is the executable the harness will exec; ExpectedSHA256 is the
// lowercase-hex digest a human pinned in `.belay-audit` with `binary_sha256`
// (M37), or "" when the grant is declaration-only. The digest is enforced by
// the harness body (C1-2a-ii), not here.
type ForeignSpec struct {
	Name           string
	Binary         string
	ExpectedSHA256 string
}

// ForeignConfig is the build door's foreign declaration table. It is threaded
// through EmitProgramWithForeigns to the C runtime as a static declaration
// array, so a compiled program carries exactly the foreigns it declares — no
// runtime registry, no name lookup that could disagree with the checked source.
//
// Enforce and Timeout mirror interp.Harness: a zero Timeout selects the
// runtime's default per-call budget. Env is the explicit allowlist forwarded
// only to a `foreign trusted` seam; the sandboxed tier never receives it.
type ForeignConfig struct {
	Specs   map[string]ForeignSpec
	Enforce bool
	Timeout time.Duration
	Env     map[string]string
}

// EmitProgramWithForeigns is EmitProgram plus the resolved foreign declaration
// table. The emitted program is the same program the checker consumed, with one
// addition: every declared foreign becomes a static `bel_foreign_decl`, and a
// CALLED foreign lowers to the sandboxed harness entry point
// (bel_rt_foreign_call) instead of the honest pending boundary EmitProgram
// keeps for callers that carry no config.
//
// Mapped declarations (Specs) also get the harness preamble line `belay run`
// writes before any body effect; an unmapped declaration still emits its table
// — a call to it then fails closed with the same "no binary provided" error the
// interpreter raises — but is excluded from the preamble, exactly as
// interp.Harness.Records returns nil without a binary mapping.
//
// Emission is a pure function of the config, so a program with no foreigns (or
// a build that passes nil) produces byte-identical C to the pre-C1-2 output.
func EmitProgramWithForeigns(cp *construct.Program, seed int64, obs []interp.FieldObligation, insts []Instantiation, fc *ForeignConfig) (string, error) {
	return emitConstruct(cp, seed, obs, true, insts, fc, nil)
}

// EmitProgramWithForeignsAndEvents is EmitProgramWithForeigns plus the
// runloop trace the build door read from `--events`. The C differs from the
// foreign-only form only when the program declares a runloop: the trace is
// baked into the loop main as typed payload locals. A plain program ignores
// events exactly as it ignores a ForeignConfig it does not use.
func EmitProgramWithForeignsAndEvents(cp *construct.Program, seed int64, obs []interp.FieldObligation, insts []Instantiation, fc *ForeignConfig, events []interp.RawLoopEvent) (string, error) {
	return emitConstruct(cp, seed, obs, true, insts, fc, events)
}

// emitForeignTables writes one static declaration table per declared foreign
// and returns the map from declaration name to its C table variable. The
// declaration struct's field order is exactly bel_foreign_decl.h's, because the
// harness body reads those fields and the emitted table is the declaration the
// auditor reviewed.
//
// Every non-empty bounds/risks/env/params list becomes a `const char *const`
// array; an empty list is NULL with a zero count, which the harness treats as
// absent. Environment names are sorted (the harness preamble sorts its own copy,
// so both tiers print the same order); environment values come from fc.Env and
// are attached only to the trusted tier, which is the only tier that receives
// them.
func emitForeignTables(w *strings.Builder, prog *interp.Program, fc *ForeignConfig) map[string]string {
	if fc == nil || prog == nil || len(prog.Foreigns) == 0 {
		return nil
	}
	names := make([]string, 0, len(prog.Foreigns))
	for name := range prog.Foreigns {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make(map[string]string, len(names))
	for _, name := range names {
		decl := prog.Foreigns[name]
		if decl == nil {
			continue
		}
		cname := "bel_foreign_" + cIdent(name)
		out[name] = cname
		emitForeignTable(w, decl, fc, cname)
	}
	return out
}

// emitForeignTable writes one declaration's arrays and struct. Arrays precede
// the struct because the struct points at them.
func emitForeignTable(w *strings.Builder, decl *syntax.ForeignDecl, fc *ForeignConfig, cname string) {
	bounds := make([]string, len(decl.Bounds))
	netBound := false
	for i, b := range decl.Bounds {
		bounds[i] = b.Canonical()
		if b.Name == "net" || strings.HasPrefix(b.Name, "net.") {
			netBound = true
		}
	}
	risks := append([]string(nil), decl.AcceptedRisk...)
	params := make([]string, len(decl.Params))
	for i, p := range decl.Params {
		params[i] = p.Name
	}

	// Only the trusted tier receives the environment allowlist. Emitting the
	// values for a sandboxed declaration would put secrets in the table the
	// harness never forwards, so they are omitted rather than ignored.
	var envNames, envValues []string
	if decl.Trusted && len(fc.Env) > 0 {
		envNames = make([]string, 0, len(fc.Env))
		for name := range fc.Env {
			envNames = append(envNames, name)
		}
		sort.Strings(envNames)
		envValues = make([]string, len(envNames))
		for i, name := range envNames {
			envValues[i] = fc.Env[name]
		}
	}

	writeForeignStringArray(w, cname+"_bounds", bounds)
	writeForeignStringArray(w, cname+"_risks", risks)
	writeForeignStringArray(w, cname+"_env_names", envNames)
	writeForeignStringArray(w, cname+"_env_values", envValues)
	writeForeignStringArray(w, cname+"_params", params)

	timeout := fc.Timeout
	if timeout <= 0 {
		timeout = interp.DefaultForeignTimeout
	}
	timeoutMS := int(timeout / time.Millisecond)
	if timeoutMS < 1 {
		timeoutMS = 1
	}

	spec, mapped := fc.Specs[decl.Name]
	binary := ""
	sha := ""
	if mapped {
		binary = spec.Binary
		sha = spec.ExpectedSHA256
	}

	fmt.Fprintf(w, "static const bel_foreign_decl %s = {\n", cname)
	fmt.Fprintf(w, "    %s,\n", cString(decl.Name))
	fmt.Fprintf(w, "    %s,\n", foreignNullableString(binary))
	fmt.Fprintf(w, "    %s,\n", foreignNullableString(sha))
	fmt.Fprintf(w, "    %s,\n", cString(timeout.String()))
	fmt.Fprintf(w, "    %d,\n", timeoutMS)
	fmt.Fprintf(w, "    %d,\n", foreignBoolInt(decl.Trusted))
	fmt.Fprintf(w, "    %d,\n", foreignBoolInt(fc.Enforce))
	fmt.Fprintf(w, "    %d,\n", foreignBoolInt(netBound))
	fmt.Fprintf(w, "    %s,\n", foreignStringArrayRef(cname+"_bounds", len(bounds)))
	fmt.Fprintf(w, "    %d,\n", len(bounds))
	fmt.Fprintf(w, "    %s,\n", foreignStringArrayRef(cname+"_risks", len(risks)))
	fmt.Fprintf(w, "    %d,\n", len(risks))
	fmt.Fprintf(w, "    %s,\n", foreignStringArrayRef(cname+"_env_names", len(envNames)))
	fmt.Fprintf(w, "    %s,\n", foreignStringArrayRef(cname+"_env_values", len(envValues)))
	fmt.Fprintf(w, "    %d,\n", len(envNames))
	fmt.Fprintf(w, "    %s,\n", foreignStringArrayRef(cname+"_params", len(params)))
	fmt.Fprintf(w, "    %d,\n", len(params))
	w.WriteString("};\n\n")
}

// writeForeignStringArray emits one `const char *const` array when values is
// non-empty. An empty list emits nothing; the struct then uses NULL/0.
func writeForeignStringArray(w *strings.Builder, name string, values []string) {
	if len(values) == 0 {
		return
	}
	fmt.Fprintf(w, "static const char *const %s[] = {", name)
	for i, v := range values {
		if i > 0 {
			w.WriteString(", ")
		}
		w.WriteString(cString(v))
	}
	w.WriteString("};\n")
}

func foreignStringArrayRef(name string, n int) string {
	if n == 0 {
		return "NULL"
	}
	return name
}

func foreignNullableString(s string) string {
	if s == "" {
		return "NULL"
	}
	return cString(s)
}

func foreignBoolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// foreignPreambleNames returns the table variable for every MAPPED declaration,
// sorted by name. The order is `belay run`'s sortedKeys order, so the compiled
// preamble is byte-identical. An unmapped declaration is deliberately absent:
// interp.Harness.Records has no lines for it, and the compiled tier must not
// invent any.
func foreignPreambleNames(prog *interp.Program, fc *ForeignConfig) []string {
	if fc == nil || prog == nil || len(fc.Specs) == 0 {
		return nil
	}
	names := make([]string, 0, len(prog.Foreigns))
	for name := range prog.Foreigns {
		if _, mapped := fc.Specs[name]; mapped {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = "bel_foreign_" + cIdent(name)
	}
	return out
}
