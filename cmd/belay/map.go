// Repo map generation (Pattern C: generated, never hand-edited).
//
// `belay map` derives docs/REPO-MAP.md from the Go tree alone. `go list`
// enumerates the module's packages and their import edges; the std-lib
// go/parser extracts each package's exported top-level symbols. The ranking
// is a pure function of the tree: personalized PageRank over the in-module
// import graph, seeded by the mechanical door rule — every package `go list`
// reports as `main` is a door, discovered by the tree, never a maintained
// list. Importance flows from importers to imported, so the shared packages
// the doors converge on rise to the top of the map.
//
// Determinism is a contract, not an aspiration: every iteration walks sorted
// keys, the score is a fixed-iteration float computation, and the same tree
// renders the same bytes (gate-enforced by TestRepoMapDeterministic).
//
// Boundary (v1): the map reads Go source only. The Belay-language sources
// are a future extension, not v1 coverage; the map header states that
// boundary so a missing area reads as scope, not oversight.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The map is token-budgeted: the emitted document is capped at this many
// lines (about 4K tokens at ~10 tokens/line). The cap truncates the ranked
// tail with an explicit line, never a silent cut, so a growing tree cannot
// balloon the artifact.
const repoMapMaxLines = 400

// Per-package symbol lines list at most this many names before folding the
// rest into a "+N more" tail. The map is a routing surface, not an API
// reference; the count column carries the full size.
const repoMapSymbolCap = 12

// runMap implements `belay map`: generate docs/REPO-MAP.md.
func runMap(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("map", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asStdout := fs.Bool("stdout", false, "print docs/REPO-MAP.md to stdout instead of writing it")
	check := fs.Bool("check", false, "exit 1 if docs/REPO-MAP.md is stale; do not write")
	root := fs.String("root", "", "repository root (default: nearest parent containing go.mod)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay map [--stdout | --check] [--root DIR]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "belay map: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *asStdout && *check {
		fmt.Fprintln(stderr, "belay map: --stdout and --check are mutually exclusive")
		return 2
	}

	start := *root
	if start == "" {
		start = "."
	}
	dir, err := findRepoRoot(start)
	if err != nil {
		fmt.Fprintf(stderr, "belay map: %v\n", err)
		return 1
	}
	md, err := repoMapMarkdown(dir)
	if err != nil {
		fmt.Fprintf(stderr, "belay map: %v\n", err)
		return 1
	}
	target := filepath.Join(dir, "docs", "REPO-MAP.md")

	if *check {
		data, err := os.ReadFile(target)
		if err != nil {
			fmt.Fprintf(stderr, "belay map: read %s: %v\n", target, err)
			return 1
		}
		if string(data) != md {
			fmt.Fprintf(stderr, "%s is stale; regenerate it with:\n  go run ./cmd/belay map\n", target)
			return 1
		}
		return 0
	}
	if *asStdout {
		if _, err := io.WriteString(stdout, md); err != nil {
			fmt.Fprintf(stderr, "belay map: write stdout: %v\n", err)
			return 1
		}
		return 0
	}
	if err := writeFile(target, []byte(md)); err != nil {
		fmt.Fprintf(stderr, "belay map: write %s: %v\n", target, err)
		return 1
	}
	fmt.Fprintf(stderr, "belay map: wrote %s\n", target)
	return 0
}

// mapPackage is one in-module package and everything the map derives from it.
// Field order is irrelevant; every render walks the packages sorted by path.
type mapPackage struct {
	path     string // full import path
	short    string // path with the module prefix dropped (display)
	name     string
	dir      string
	goFiles  []string
	imports  []string // in-module imports only, sorted, deduplicated
	symbols  mapSymbols
	exported int
	door     bool
	score    float64 // personalized PageRank over the import graph
	fanIn    int     // in-module packages that import this one
}

// mapSymbols is a package's exported top-level API surface. Methods are
// folded into their receiver type: the map routes a reader to the package,
// and the count column carries the full size.
type mapSymbols struct {
	types  []string
	funcs  []string
	consts []string
	vars   []string
}

func (m *mapSymbols) count() int {
	return len(m.types) + len(m.funcs) + len(m.consts) + len(m.vars)
}

// listedPackage is the slice of `go list -json` output the map consumes.
type listedPackage struct {
	ImportPath string
	Name       string
	Dir        string
	GoFiles    []string
	Imports    []string
}

// repoMapMarkdown builds the document for the repository at root.
func repoMapMarkdown(root string) (string, error) {
	module, pkgs, err := scanMapGraph(root)
	if err != nil {
		return "", err
	}
	rankMapPackages(pkgs)
	return renderRepoMap(module, pkgs), nil
}

// scanMapGraph enumerates the module's packages with `go list` (the go tool
// applies the module boundary and build constraints, so the enumeration is
// the tree's own), then extracts each package's exported symbols with the
// std-lib go/parser. Both passes walk sorted data.
func scanMapGraph(root string) (string, []*mapPackage, error) {
	module, err := goListModule(root)
	if err != nil {
		return "", nil, err
	}

	pkgs, err := goListPackages(root)
	if err != nil {
		return "", nil, err
	}
	paths := map[string]bool{}
	for _, p := range pkgs {
		paths[p.path] = true
		p.short = strings.TrimPrefix(p.path, module+"/")
		if p.short == p.path && p.path == module {
			p.short = "."
		}
	}
	// The import graph keeps only in-module edges: std-lib and external
	// imports are outside the ranked surface, and letting them in would let
	// the doors' std-lib appetite drown the module's own shape. The imports
	// arrive sorted, so deduplication is a one-pass adjacency scan.
	for _, p := range pkgs {
		var inModule []string
		prev := ""
		for _, imp := range p.imports {
			if paths[imp] && imp != prev {
				inModule = append(inModule, imp)
			}
			prev = imp
		}
		p.imports = inModule
	}
	// Fan-in, after the edge set is final.
	fanIn := map[string]int{}
	for _, p := range pkgs {
		for _, imp := range p.imports {
			fanIn[imp]++
		}
	}
	for _, p := range pkgs {
		p.fanIn = fanIn[p.path]
	}

	// Symbols: go/parser over each package's shipped GoFiles, in sorted order.
	for _, p := range pkgs {
		syms, err := packageSymbols(p.dir, p.goFiles)
		if err != nil {
			return "", nil, err
		}
		p.symbols = syms
		p.exported = syms.count()
	}
	return module, pkgs, nil
}

// goListModule prints the module path with `go list -m`.
func goListModule(root string) (string, error) {
	cmd := exec.Command("go", "list", "-m")
	cmd.Dir = root
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("go list -m: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	module := strings.TrimSpace(out.String())
	if module == "" {
		return "", fmt.Errorf("go list -m: empty module path")
	}
	return module, nil
}

// goListPackages runs `go list -json ./...` and returns the packages sorted
// by import path, with their files and raw imports sorted. `go list` is the
// tree's own enumerator: build constraints, testdata, and non-Go directories
// are resolved by the tool, not by a hand-kept list.
func goListPackages(root string) ([]*mapPackage, error) {
	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = root
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(&out)
	var pkgs []*mapPackage
	for {
		var lp listedPackage
		if err := dec.Decode(&lp); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("decode go list output: %v", err)
		}
		if lp.ImportPath == "" {
			continue
		}
		sort.Strings(lp.GoFiles)
		sort.Strings(lp.Imports)
		pkgs = append(pkgs, &mapPackage{
			path:    lp.ImportPath,
			name:    lp.Name,
			dir:     lp.Dir,
			goFiles: lp.GoFiles,
			imports: lp.Imports,
			door:    lp.Name == "main",
		})
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].path < pkgs[j].path })
	return pkgs, nil
}

// packageSymbols parses one package's GoFiles and collects the exported
// top-level declarations, grouped by kind and sorted within each kind.
func packageSymbols(dir string, files []string) (mapSymbols, error) {
	var syms mapSymbols
	fset := token.NewFileSet()
	for _, f := range files {
		path := filepath.Join(dir, f)
		src, err := os.ReadFile(path)
		if err != nil {
			return syms, fmt.Errorf("read %s: %v", path, err)
		}
		file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return syms, fmt.Errorf("parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name != nil && d.Name.IsExported() {
					syms.funcs = append(syms.funcs, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch sp := spec.(type) {
					case *ast.TypeSpec:
						if sp.Name != nil && sp.Name.IsExported() {
							syms.types = append(syms.types, sp.Name.Name)
						}
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if !id.IsExported() {
								continue
							}
							if d.Tok == token.CONST {
								syms.consts = append(syms.consts, id.Name)
							} else {
								syms.vars = append(syms.vars, id.Name)
							}
						}
					}
				}
			}
		}
	}
	sort.Strings(syms.types)
	sort.Strings(syms.funcs)
	sort.Strings(syms.consts)
	sort.Strings(syms.vars)
	return syms, nil
}

// rankMapPackages scores the packages in place. The seed is the door rule;
// the flow is personalized PageRank over the import graph (importers hand
// their rank equally to the packages they import, doors receive the teleport
// mass). 64 fixed iterations over sorted keys keep the result deterministic.
// With no doors the seed is empty and the score degrades to plain fan-in —
// the documented fallback, not a surprise.
func rankMapPackages(pkgs []*mapPackage) {
	doors := 0
	for _, p := range pkgs {
		if p.door {
			doors++
		}
	}
	if doors == 0 {
		for _, p := range pkgs {
			p.score = float64(p.fanIn)
		}
		return
	}
	byPath := map[string]*mapPackage{}
	importers := map[string][]string{}
	for _, p := range pkgs { // sorted by path
		byPath[p.path] = p
		for _, imp := range p.imports {
			importers[imp] = append(importers[imp], p.path) // sorted: p is sorted, p.imports is sorted
		}
	}
	const d = 0.85
	const iterations = 64
	r := map[string]float64{}
	for _, p := range pkgs {
		if p.door {
			r[p.path] = 1.0 / float64(doors)
		}
	}
	for range iterations {
		next := make(map[string]float64, len(pkgs))
		for _, p := range pkgs {
			acc := 0.0
			for _, imp := range importers[p.path] {
				u := byPath[imp]
				if len(u.imports) > 0 {
					acc += r[u.path] / float64(len(u.imports))
				}
			}
			if p.door {
				acc += (1 - d) / float64(doors)
			}
			next[p.path] = acc
		}
		r = next
	}
	for _, p := range pkgs {
		p.score = r[p.path]
	}
}

// rankOrder returns the packages in map order: score descending, then import
// path ascending — a total order, so ties cannot flicker between runs.
func rankOrder(pkgs []*mapPackage) []*mapPackage {
	out := make([]*mapPackage, len(pkgs))
	copy(out, pkgs)
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].path < out[j].path
	})
	return out
}

// renderRepoMap writes the document. Every walk is over sorted data, so the
// same tree renders the same bytes.
func renderRepoMap(module string, pkgs []*mapPackage) string {
	doors := 0
	edges := 0
	for _, p := range pkgs {
		if p.door {
			doors++
		}
		edges += len(p.imports)
	}

	var b strings.Builder
	b.WriteString("<!-- generated — run `go run ./cmd/belay map` to regenerate. Do not edit by hand. -->\n\n")
	b.WriteString("# Repository map\n\n")
	b.WriteString("This file is generated — a pure function of the Go tree: the same tree renders\n")
	b.WriteString("the same bytes. It ranks the module's packages so an agent can decide where\n")
	b.WriteString("to read first without walking the tree. Regenerate with `go run ./cmd/belay\n")
	b.WriteString("map`; never hand-edit it (the drift gate fails closed on a stale file).\n\n")
	b.WriteString("- Ranking: personalized PageRank over the in-module import graph, seeded by\n")
	b.WriteString("  the **mechanical door rule** — every `main` package is a door (discovered\n")
	b.WriteString("  by `go list ./...`, never a maintained list); importance flows from\n")
	b.WriteString("  importers to imported. Plain fan-in rides beside the score as the\n")
	b.WriteString("  mechanical cross-check.\n")
	b.WriteString("- Determinism: sorted keys everywhere, fixed-iteration scoring — two runs\n")
	b.WriteString("  on the same tree produce identical bytes.\n")
	b.WriteString("- Boundary (v1): the map reads **Go source only** (`go list` for packages\n")
	b.WriteString("  and imports, the std-lib go/parser for exported top-level symbols;\n")
	b.WriteString("  methods fold into their receiver type). Belay-language sources are a\n")
	b.WriteString("  future extension, not v1 coverage — the absence is stated scope.\n")
	b.WriteString("- Budget: the map is token-budgeted; the ranked tail truncates at the cap\n")
	b.WriteString("  with an explicit line, never a silent cut.\n\n")
	fmt.Fprintf(&b, "- Packages: **%d** · doors: **%d** · in-module import edges: **%d**\n", len(pkgs), doors, edges)
	fmt.Fprintf(&b, "- Module: `%s` (package paths below drop this prefix)\n\n", module)

	b.WriteString("## Doors (the seed)\n\n")
	b.WriteString("Discovered mechanically: every package `go list ./...` reports with\n")
	b.WriteString("`Name == \"main\"` — the tree's binaries, not a maintained list.\n\n")
	for _, p := range pkgs {
		if p.door {
			fmt.Fprintf(&b, "- `%s`\n", p.short)
		}
	}
	b.WriteString("\n")

	b.WriteString("## Ranked packages\n\n")
	b.WriteString("Score: personalized PageRank (door seed). Fan-in: in-module importers.\n\n")
	lines := 0
	truncated := 0
	for i, p := range rankOrder(pkgs) {
		// Two lines per package, plus one wrapped continuation per symbol
		// group line; the cap counts every emitted line.
		entry := renderRankEntry(i+1, p)
		need := strings.Count(entry, "\n")
		if lines+need > repoMapMaxLines {
			truncated = len(pkgs) - i
			break
		}
		b.WriteString(entry)
		lines += need
	}
	if truncated > 0 {
		fmt.Fprintf(&b, "\n... budget cap: the map is token-budgeted at %d lines; %d lower-ranked packages are omitted. The order above is authoritative up to this point — the tail is bulk, not signal.\n", repoMapMaxLines, truncated)
	}
	return b.String()
}

// renderRankEntry renders one ranked package: the ranking line and, when the
// package exports symbols, one symbol line capped at repoMapSymbolCap names.
func renderRankEntry(rank int, p *mapPackage) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d. **`%s`** — score %.4f · fan-in %d · %d exported symbol%s",
		rank, p.short, p.score, p.fanIn, p.exported, plural(p.exported))
	if p.door {
		b.WriteString(" · door")
	}
	b.WriteString("\n")
	if p.exported == 0 {
		return b.String()
	}
	b.WriteString("   ")
	b.WriteString(renderSymbolLine(p.symbols))
	b.WriteString("\n")
	return b.String()
}

// renderSymbolLine renders the capped symbol line: kinds in a fixed order,
// names sorted within each kind, folding the overflow into "+N more".
func renderSymbolLine(syms mapSymbols) string {
	groups := []struct {
		label string
		names []string
	}{
		{"types", syms.types},
		{"funcs", syms.funcs},
		{"consts", syms.consts},
		{"vars", syms.vars},
	}
	var b strings.Builder
	total := 0
	first := true
	for _, g := range groups {
		if len(g.names) == 0 {
			continue
		}
		if !first {
			b.WriteString(" · ")
		}
		first = false
		fmt.Fprintf(&b, "%s:", g.label)
		wrote := 0
		for _, n := range g.names {
			if total >= repoMapSymbolCap {
				break
			}
			b.WriteString(" `" + n + "`")
			total++
			wrote++
		}
		if wrote < len(g.names) {
			remaining := 0
			for _, g2 := range groups {
				remaining += len(g2.names)
			}
			fmt.Fprintf(&b, " · +%d more", remaining-total)
			break
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
