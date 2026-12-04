package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// runVerbs implements `belay verbs`: the machine-derived reference for every
// built-in verb and primitive. The list is not restated here; it is read from
// interp.BuiltinVerbs(), which derives from the same dispatch tables, Base
// condition registry, and builtins method table the compiler uses.
func runVerbs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verbs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the reference as JSON (for agents)")
	asMarkdown := fs.Bool("markdown", false, "print the generated docs/BUILTINS.md source")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay verbs [--json | --markdown]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "belay verbs: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *asJSON && *asMarkdown {
		fmt.Fprintln(stderr, "belay verbs: --json and --markdown are mutually exclusive")
		return 2
	}

	verbs := interp.BuiltinVerbs()
	switch {
	case *asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(verbs); err != nil {
			fmt.Fprintf(stderr, "belay verbs: encode JSON: %v\n", err)
			return 1
		}
		return 0
	case *asMarkdown:
		if _, err := io.WriteString(stdout, builtinsMarkdown(verbs)); err != nil {
			fmt.Fprintf(stderr, "belay verbs: write markdown: %v\n", err)
			return 1
		}
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSIGNATURE\tSOURCE\tENSURES")
	for _, v := range verbs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Name, v.Signature, v.Source, verbEnsures(v))
	}
	if err := tw.Flush(); err != nil {
		fmt.Fprintf(stderr, "belay verbs: write output: %v\n", err)
		return 1
	}
	return 0
}

// verbEnsures renders the ensures column, or "-" when the verb has none.
func verbEnsures(v interp.BuiltinVerb) string {
	if len(v.Ensures) == 0 {
		return "-"
	}
	return strings.Join(v.Ensures, "; ")
}

// builtinsMarkdown renders the generated docs/BUILTINS.md source. The sections
// follow the grouping in interp.BuiltinVerb: base types and primitives,
// condition verbs, then capability verbs by family. The governed-flag inventory
// is referenced, not copied: check/defaults.go is its sealed source.
func builtinsMarkdown(verbs []interp.BuiltinVerb) string {
	var b strings.Builder
	b.WriteString("<!-- generated — run `belay verbs --markdown` to regenerate. Do not edit by hand. -->\n\n")
	b.WriteString("# Built-ins and primitives\n\n")
	b.WriteString("This reference is machine-derived from the compiler's dispatch tables and Base\n")
	b.WriteString("registries (`interp.BuiltinVerbs`): capability verbs from\n")
	b.WriteString("`capabilityMethods`/`methodSignature`, condition verbs from\n")
	b.WriteString("`syntax.BaseConditionVerbs`, and primitive methods/free builtins from\n")
	b.WriteString("`builtins.Methods` and `builtins.Functions`.\n")
	b.WriteString("Because it is generated, it cannot rot: if a dispatched verb changes, this file\n")
	b.WriteString("changes with it. Run `belay verbs` for the canonical list.\n\n")

	b.WriteString("## Base types and primitives\n\n")
	b.WriteString("Base types are reserved names present in every program (`syntax.BaseTypeNames`):\n\n")
	names := syntax.BaseTypeNames()
	for i, n := range names {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("`" + n + "`")
	}
	b.WriteString(".\n\n")
	b.WriteString("Base enums (`syntax.BaseEnums`):\n\n")
	b.WriteString("| Enum | Cases |\n")
	b.WriteString("| --- | --- |\n")
	for _, e := range syntax.BaseEnums() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", enumDisplayName(e), enumCases(e))
	}
	b.WriteString("\n")

	b.WriteString("### Type-directed methods\n\n")
	b.WriteString("Primitive methods are resolved by the receiver's inferred type and share one\n")
	b.WriteString("table across the checker, interpreter, and C backend.\n\n")
	writeVerbGroupTables(&b, primitivesByFamily(verbs), "Method", "Signature")
	b.WriteString("\n")

	b.WriteString("## Condition verbs\n\n")
	b.WriteString("Base condition verbs are `when` citations and Bool-valued expressions. Argument\n")
	b.WriteString("sorts are declared in the same table the proof translator reads.\n\n")
	writeVerbTable(&b, filterVerbs(verbs, "base-condition"), "Verb", "Signature")
	b.WriteString("\n")

	b.WriteString("## Capability verbs\n\n")
	b.WriteString("Capability verbs dispatch through the gym's family tables. A family is the\n")
	b.WriteString("authority a capability parameter grants; `net` deliberately has no verbs in v1.\n\n")
	writeVerbGroupTables(&b, capabilityByFamily(verbs), "Verb", "Signature")
	b.WriteString("\n")

	b.WriteString("## Governed flags\n\n")
	b.WriteString("The dangerous-operation flag inventory is sealed in `check/defaults.go`\n")
	b.WriteString("(`check.GovernedFlags`) and is intentionally not duplicated here. That file is\n")
	b.WriteString("the source of truth: a flag is refused until a human `.belay-policy` grant names\n")
	b.WriteString("it, and the structural pin lives in `check/defaults_test.go`.\n")
	return b.String()
}

// verbGroup is one documentation group: a family heading and its rows.
type verbGroup struct {
	family string
	verbs  []interp.BuiltinVerb
}

// primitivesByFamily groups primitive rows in deterministic family order.
func primitivesByFamily(verbs []interp.BuiltinVerb) []verbGroup {
	seen := make(map[string]bool)
	var groups []verbGroup
	for _, v := range verbs {
		if v.Source != "primitive" || seen[v.Family] {
			continue
		}
		seen[v.Family] = true
		groups = append(groups, verbGroup{family: v.Family, verbs: filterVerbs(verbs, "primitive", v.Family)})
	}
	return groups
}

// capabilityByFamily groups capability rows in deterministic family order.
func capabilityByFamily(verbs []interp.BuiltinVerb) []verbGroup {
	seen := make(map[string]bool)
	var groups []verbGroup
	for _, v := range verbs {
		if v.Source == "primitive" || v.Source == "base-condition" || seen[v.Family] {
			continue
		}
		seen[v.Family] = true
		groups = append(groups, verbGroup{family: v.Family, verbs: filterVerbs(verbs, v.Source)})
	}
	return groups
}

// filterVerbs returns rows matching source (and family when family is
// non-empty), preserving the deterministic order of BuiltinVerbs.
func filterVerbs(verbs []interp.BuiltinVerb, source string, family ...string) []interp.BuiltinVerb {
	wantFamily := ""
	if len(family) > 0 {
		wantFamily = family[0]
	}
	out := make([]interp.BuiltinVerb, 0)
	for _, v := range verbs {
		if v.Source != source {
			continue
		}
		if wantFamily != "" && v.Family != wantFamily {
			continue
		}
		out = append(out, v)
	}
	return out
}

// writeVerbGroupTables renders one heading and table per group.
func writeVerbGroupTables(b *strings.Builder, groups []verbGroup, nameHeader, sigHeader string) {
	for _, g := range groups {
		fmt.Fprintf(b, "### `%s`\n\n", g.family)
		writeVerbTable(b, g.verbs, nameHeader, sigHeader)
		b.WriteString("\n")
	}
}

// writeVerbTable renders a Markdown table for verbs. Pipes in a cell are
// escaped so union-typed signatures never break the table.
func writeVerbTable(b *strings.Builder, verbs []interp.BuiltinVerb, nameHeader, sigHeader string) {
	fmt.Fprintf(b, "| %s | %s | Ensures |\n", nameHeader, sigHeader)
	b.WriteString("| --- | --- | --- |\n")
	for _, v := range verbs {
		fmt.Fprintf(b, "| `%s` | `%s` | %s |\n", mdCell(v.Name), mdCell(v.Signature), mdCell(verbEnsures(v)))
	}
}

// enumDisplayName renders an enum name with its type parameters.
func enumDisplayName(e *syntax.EnumDecl) string {
	if len(e.TypeParams) == 0 {
		return e.Name
	}
	return e.Name + "<" + strings.Join(e.TypeParams, ", ") + ">"
}

// enumCases renders an enum's alternatives with payload types.
func enumCases(e *syntax.EnumDecl) string {
	parts := make([]string, len(e.Cases))
	for i, c := range e.Cases {
		parts[i] = c.Name
		params := c.CaseParams()
		if len(params) > 0 {
			names := make([]string, len(params))
			for j, p := range params {
				names[j] = p.Name + ": " + p.Type.String()
			}
			parts[i] += "(" + strings.Join(names, ", ") + ")"
		}
	}
	return "`" + strings.Join(parts, "`, `") + "`"
}

// mdCell escapes a Markdown table cell.
func mdCell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}
