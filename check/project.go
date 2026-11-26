package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/belay-lang/belay/builtins"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Source is one file offered to a project check. Name is the display path used
// in diagnostics; Src is the exact bytes that produced the parsed AST.
type Source struct {
	Name string
	Src  []byte
}

// ProjectFile is one parsed file in a project, together with its own errors and
// the declaration/position side tables extracted from its source.
type ProjectFile struct {
	Name   string
	Src    []byte
	AST    *syntax.File
	Decls  int
	Errors belayerr.List
	Result *Result

	decls []declInfo
}

// Project is a set of Belay files checked as one program. All top-level
// declarations share one namespace and one function table; the registry and
// foreign table are project-wide.
type Project struct {
	Files   []*ProjectFile
	Funcs   map[string]*ProjectFunction
	Foreign map[string]*syntax.ForeignDecl
	Summary *ProjectSummary
	// Auth is the project-wide capability interface and capability table
	// (M18a). It is the source of truth for precise capability typing,
	// capability compatibility, and structural GET-safety.
	Auth *AuthorityTable
	// Worlds is the project-wide capability profile table (M18b): the Base
	// `demo` world plus the project's declared worlds.
	Worlds *WorldTable
	// World is the selected capability profile for this check. Empty means
	// `demo`, the gym's profile and the default world.
	World string
}

// ProjectFunction is one resolved function or route in the shared table. The
// first declaration of a name wins; later duplicates are reported as
// E_COLLISION.
type ProjectFunction struct {
	File    *ProjectFile
	Fn      *FnLike
	Summary *FunctionSummary
}

// CalleeKind classifies a call after project resolution.
type CalleeKind int

const (
	// CalleeExternal is a callee the project does not declare. External calls
	// are recorded, never rejected: the seam intentionally allows calls into
	// the wider world.
	CalleeExternal CalleeKind = iota
	// CalleeFunction is a fn or route declared in this project.
	CalleeFunction
	// CalleeForeign is a quarantined foreign declared in this project.
	CalleeForeign
)

// String renders the kind for summaries and tests.
func (k CalleeKind) String() string {
	switch k {
	case CalleeFunction:
		return "function"
	case CalleeForeign:
		return "foreign"
	default:
		return "external"
	}
}

// ForeignSummary is the M4 view of a foreign seam: its bounds and the risks the
// project has explicitly accepted. The body of the foreign remains outside the
// language until the M5 sandbox harness.
type ForeignSummary struct {
	Name         string
	Trusted      bool
	Bounds       []string
	AcceptedRisk []string
}

// ResolvedCall is one call from a checked function, resolved against the
// project table. Requirements records the capability arguments checked at that
// call site.
type ResolvedCall struct {
	Caller       string
	File         string
	Call         Call
	Kind         CalleeKind
	Target       string
	TargetFile   string
	Foreign      *ForeignSummary
	Requirements []CapabilityRequirement
}

// ProjectSummary is the cross-file view of every checked call.
type ProjectSummary struct {
	Calls []ResolvedCall
}

// AllErrors returns every diagnostic in file order.
func (p *Project) AllErrors() belayerr.List {
	if p == nil {
		return nil
	}
	var out belayerr.List
	for _, f := range p.Files {
		out = append(out, f.Errors...)
	}
	return out
}

// File returns the project file with the given display name.
func (p *Project) File(name string) (*ProjectFile, bool) {
	if p == nil {
		return nil, false
	}
	for _, f := range p.Files {
		if f.Name == name {
			return f, true
		}
	}
	return nil, false
}

// Function returns the project-wide function or route named name.
func (p *Project) Function(name string) (*ProjectFunction, bool) {
	if p == nil {
		return nil, false
	}
	fn, ok := p.Funcs[name]
	return fn, ok
}

// LoadProject parses and checks N files as one project in the default world
// (`demo`, the gym's profile).
func LoadProject(sources []Source) *Project {
	return LoadProjectInWorld(sources, "demo")
}

// LoadProjectInWorld loads a project targeting one capability world (M18b).
// Parsing failures are per-file errors; files that parsed still participate in
// the shared symbol table. The returned project always carries per-file
// diagnostics, even when the whole load failed.
func LoadProjectInWorld(sources []Source, world string) *Project {
	if world == "" {
		world = "demo"
	}
	p := &Project{
		Funcs:   make(map[string]*ProjectFunction),
		Foreign: make(map[string]*syntax.ForeignDecl),
		Summary: &ProjectSummary{},
		World:   world,
	}
	// Pass 1: parse every file so the foreign table is available to body
	// checking in every other file.
	for _, src := range sources {
		pf := &ProjectFile{Name: src.Name, Src: src.Src}
		f, err := syntax.Parse(src.Name, src.Src)
		if err != nil {
			if e, ok := err.(*belayerr.Err); ok {
				pf.Errors = append(pf.Errors, e)
			} else {
				pf.Errors = append(pf.Errors, belayerr.Parse(1, 1, err.Error()))
			}
		} else {
			pf.AST = f
			pf.Decls = len(f.Decls)
		}
		p.Files = append(p.Files, pf)
	}
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for _, d := range pf.AST.Decls {
			if f, ok := d.(*syntax.ForeignDecl); ok {
				p.Foreign[f.Name] = f
			}
		}
	}
	foreignNames := make(map[string]bool, len(p.Foreign))
	for name := range p.Foreign {
		foreignNames[name] = true
	}

	// M8: body checking needs every function signature (call-argument flow and
	// sanitizer return types reach callers) and every foreign signature (an
	// untrusted result is Tainted by default). Build both before pass 2 so a
	// cross-file sink, source, or sanitizer resolves.
	sigs := make(map[string]*FuncSignature)
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for name, sig := range buildSignatures(pf.Src, pf.AST) {
			if _, exists := sigs[name]; !exists {
				sigs[name] = sig
			}
		}
	}
	foreignSigs := make(map[string]ForeignSig, len(p.Foreign))
	for name, fd := range p.Foreign {
		foreignSigs[name] = foreignSigOf(fd)
	}
	// Partition laws are project-wide: a dispatch may cite a law declared in
	// another file, so index every file's laws before body checking.
	partitions := make(map[string]*Partition)
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for name, part := range collectPartitions(pf.AST.Decls) {
			if _, exists := partitions[name]; !exists {
				partitions[name] = part
			}
		}
	}
	// M14a: type declarations are project-wide too. A struct or enum declared
	// in one file constructs and types in every other, so index them before
	// body checking. Duplicate names are reported by checkNames below.
	types := make(map[string]*TypeDeclInfo)
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		mergeTypes(types, collectTypes(pf.AST.Decls))
	}
	// M18a: capability interfaces and capability declarations are project-wide
	// too. Build the authority table before body checking so a capability
	// declared in one file types precisely in another.
	auth := newAuthorityTable()
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		mergeAuthority(auth, authorityFor(pf.AST.Decls, syntax.DeclSites(pf.Src)))
	}
	p.Auth = auth
	// M18b: capability worlds are project-wide too. Base ships `demo`; the
	// project may declare production profiles that `--world` can select.
	worlds := newWorldTable()
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		mergeWorlds(worlds, worldsFor(pf.AST.Decls, syntax.DeclSites(pf.Src)))
	}
	p.Worlds = worlds

	// Pass 2: declaration checks and body checking for each parsed file.
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		if collisions := syntax.CheckRoutes(pf.Src, pf.AST); len(collisions) > 0 {
			pf.Errors = append(pf.Errors, collisions...)
		}
		if registry := syntax.CheckRegistry(pf.Src, pf.AST); len(registry) > 0 {
			pf.Errors = append(pf.Errors, registry...)
		}
		pf.Result = CheckWithOptions(pf.Src, pf.AST, CheckOptions{
			Foreigns:    foreignNames,
			ForeignSigs: foreignSigs,
			Signatures:  sigs,
			Partitions:  partitions,
			Types:       types,
			Authority:   auth,
		})
		pf.Errors = append(pf.Errors, pf.Result.Errors...)
		pf.decls = collectDecls(pf.Src, pf.AST)
	}

	p.checkNames()
	// Registration diagnostics for the shared authority table are reported once,
	// on the declaration's own file, so a project check never repeats them per
	// file.
	p.reportAuthorityDiagnostics()
	p.checkWorldDeclCollisions()
	p.checkWorldDecls()
	p.checkWorld()
	p.checkGetSafety()
	p.checkImplDecls()
	p.indexFunctions()
	p.resolveCalls()

	return p
}

// reportAuthorityDiagnostics attaches each E_INTERFACE registration diagnostic
// to the file that declares the offending name.
func (p *Project) reportAuthorityDiagnostics() {
	if p.Auth == nil {
		return
	}
	for _, e := range p.Auth.Diagnostics() {
		if pf := p.fileAtPosition(e.Line, e.Col); pf != nil {
			pf.Errors = append(pf.Errors, e)
		}
	}
}

// fileAtPosition returns the first parsed file that declares a line/col. A
// diagnostic position is a declaration keyword, which is unique per file in
// practice; the first match is the file that owns it.
func (p *Project) fileAtPosition(line, col int) *ProjectFile {
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for _, site := range syntax.DeclSites(pf.Src) {
			if site.Line == line && site.Col == col {
				return pf
			}
		}
	}
	return nil
}

// checkNames builds the shared top-level namespace. Same-file route collisions
// and verb collisions are already reported by syntax.CheckRoutes and
// syntax.CheckRegistry, so those pairs are skipped here to avoid duplicates.
func (p *Project) checkNames() {
	type first struct {
		file string
		kind string
		site syntax.DeclSite
	}
	seen := make(map[string]first)
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.name == "" {
				continue
			}
			// Worlds are a separate namespace; checkWorldDeclCollisions owns
			// their duplicates and reserved names.
			if d.kind == "world" {
				continue
			}
			// M16/M18a: Base names are reserved across all type-like
			// declarations (structs, enums, interfaces, capabilities). A user
			// declaration that reuses one is reported rather than silently
			// shadowing the Base entry.
			switch d.kind {
			case "type", "enum", "interface", "capability":
				if syntax.IsBaseName(d.name) {
					pf.Errors = append(pf.Errors, belayerr.ReservedName(
						d.site.Line, d.site.Col, d.name, d.kind))
					continue
				}
			}
			prev, ok := seen[d.name]
			if !ok {
				seen[d.name] = first{file: pf.Name, kind: d.kind, site: d.site}
				continue
			}
			if prev.file == pf.Name && prev.kind == d.kind && (d.kind == "route" || d.kind == "verb") {
				continue
			}
			pf.Errors = append(pf.Errors, belayerr.NameCollision(
				d.site.Line, d.site.Col, d.name, d.kind,
				pf.Name, prev.file, prev.site.Line, prev.site.Col,
			))
		}
	}
}

// checkGetSafety enforces structural GET-safety (M18a). A GET route may only
// take authority parameters whose declared interface closure is entirely
// read-authority. The M4 name heuristic is retired: the classification comes
// from the AuthorityTable, not from a substring of the type's spelling.
//
// Deny by default: an undeclared `*Capability` head has no declared interface
// set, so it cannot be proven read-authority and is refused. The diagnostic
// names the interfaces that make the parameter write-class.
func (p *Project) checkGetSafety() {
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		infos := syntax.RouteInfos(pf.Src, pf.AST)
		ri := 0
		for _, d := range pf.AST.Decls {
			r, ok := d.(*syntax.RouteDecl)
			if !ok {
				continue
			}
			info := syntax.RouteInfo{Name: syntax.EffectiveRouteName(r), Method: r.Method, Path: r.Path}
			if ri < len(infos) {
				info = infos[ri]
			}
			ri++
			if r.Method != "GET" {
				continue
			}
			for _, param := range r.Params {
				typ := FromSyntax(param.Type)
				if !p.Auth.IsAuthority(typ) {
					continue
				}
				if safe, writes := p.Auth.ReadSafe(typ); !safe {
					pf.Errors = append(pf.Errors, belayerr.GetSafety(
						info.Line, info.Col, info.Name, param.Name, typ.String(), writes,
					))
				}
			}
		}
	}
}

// checkImplDecls reports duplicate `impl Interface for Type` declarations
// project-wide. An impl says which concrete type supplies an interface's
// authority, so exactly one declaration per (interface, type) pair is
// meaningful; a second would make the choice ambiguous.
func (p *Project) checkImplDecls() {
	type key struct{ iface, typ string }
	type first struct {
		file string
		site syntax.DeclSite
	}
	seen := make(map[key]first)
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.impl == nil {
				continue
			}
			k := key{iface: d.impl.Interface, typ: d.impl.For}
			if prev, ok := seen[k]; ok {
				pf.Errors = append(pf.Errors, belayerr.NameCollision(
					d.site.Line, d.site.Col,
					"impl "+d.impl.Interface+" for "+d.impl.For, "impl",
					pf.Name, prev.file, prev.site.Line, prev.site.Col,
				))
				continue
			}
			seen[k] = first{file: pf.Name, site: d.site}
		}
	}
}

// indexFunctions fills the project-wide function table and the foreign table.
// The first declaration of a name wins; a later duplicate has already been
// reported by checkNames.
func (p *Project) indexFunctions() {
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.fn != nil {
				if _, exists := p.Funcs[d.name]; exists {
					continue
				}
				var summary *FunctionSummary
				if pf.Result != nil {
					summary = summaryPtr(pf.Result.Summary, d.name)
				}
				p.Funcs[d.name] = &ProjectFunction{File: pf, Fn: d.fn, Summary: summary}
			}
			if d.foreign != nil {
				if _, exists := p.Foreign[d.name]; !exists {
					p.Foreign[d.name] = d.foreign
				}
			}
		}
	}
}

// summaryPtr returns a mutable pointer to the named function summary.
func summaryPtr(s *Summary, name string) *FunctionSummary {
	if s == nil {
		return nil
	}
	for i := range s.Functions {
		if s.Functions[i].Name == name {
			return &s.Functions[i]
		}
	}
	return nil
}

// resolveCalls resolves every recorded call against the project table and
// checks capability arguments at resolved function call sites. Unresolvable
// callees are recorded as external and are not errors.
func (p *Project) resolveCalls() {
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			summary := summaryPtr(pf.Result.Summary, d.name)
			if summary == nil {
				continue
			}
			for _, call := range summary.Calls {
				rc := ResolvedCall{
					Caller: d.name,
					File:   pf.Name,
					Call:   call,
				}
				if target, ok := p.Funcs[call.Callee]; ok {
					rc.Kind = CalleeFunction
					rc.Target = call.Callee
					rc.TargetFile = target.File.Name
					p.checkCapabilityArgs(pf, d.fn, summary, call, target, &rc)
				} else if foreign, ok := p.Foreign[call.Callee]; ok {
					rc.Kind = CalleeForeign
					rc.Target = call.Callee
					rc.Foreign = foreignSummary(foreign)
				} else {
					rc.Kind = CalleeExternal
					rc.Target = call.Callee
				}
				p.Summary.Calls = append(p.Summary.Calls, rc)
			}
		}
	}
}

// checkCapabilityArgs compares a callee's capability parameters with the
// caller's actual arguments. A missing or incompatible argument is E_NO_CAP;
// every checked requirement is recorded on the caller's summary whether or not
// it was satisfied.
func (p *Project) checkCapabilityArgs(pf *ProjectFile, caller *FnLike, summary *FunctionSummary, call Call, target *ProjectFunction, rc *ResolvedCall) {
	ce := findCall(caller.Body, call.Line, call.Col)
	if ce == nil {
		return
	}
	candidates := capabilityCandidates(caller, p.Auth)
	for i, param := range target.Fn.Params {
		required := FromSyntax(param.Type)
		if !p.Auth.IsAuthority(required) {
			continue
		}
		var provided Type
		hasArg := i < len(ce.Args)
		if hasArg {
			provided = argType(caller, ce.Args[i])
		} else {
			provided = UnknownType()
		}
		satisfied := hasArg && p.Auth.Satisfies(provided, required)
		req := CapabilityRequirement{
			Callee:    call.Callee,
			Param:     param.Name,
			Required:  required,
			Provided:  provided,
			Satisfied: satisfied,
			Line:      call.Line,
			Col:       call.Col,
		}
		summary.Requirements = append(summary.Requirements, req)
		rc.Requirements = append(rc.Requirements, req)
		if satisfied {
			continue
		}
		providedText := ""
		if hasArg {
			providedText = provided.String()
		}
		e := belayerr.NoCapability(
			call.Line, call.Col, call.Callee, required.String(), providedText, candidates,
		)
		if missing := p.Auth.MissingAuthority(provided, required); len(missing) > 0 {
			e.Hints = append([]string{"missing interface: " + strings.Join(missing, ", ")}, e.Hints...)
		}
		pf.Errors = append(pf.Errors, e)
	}
}

// capabilityCandidates lists the caller's in-scope capability names, sorted,
// for a did-you-mean hint.
func capabilityCandidates(fn *FnLike, auth *AuthorityTable) []string {
	env := fnTypeEnv(fn)
	names := make([]string, 0, len(env))
	for name, typ := range env {
		if auth.IsAuthority(typ) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// fnTypeEnv reconstructs the caller's symbol table from its parameters and
// `let` bindings. It is enough for capability compatibility: annotations are
// authoritative, and a binding of a known symbol inherits that symbol's type.
// Operator bindings infer their structural type (arithmetic and negation are
// Int, comparisons and connectives are Bool), so an Int can never masquerade as
// a capability argument.
func fnTypeEnv(fn *FnLike) map[string]Type {
	env := make(map[string]Type)
	if fn == nil {
		return env
	}
	for _, p := range fn.Params {
		env[p.Name] = FromSyntax(p.Type)
	}
	if fn.Body == nil {
		return env
	}
	for _, st := range fn.Body.Stmts {
		if st.Kind != syntax.StmtLet {
			continue
		}
		typ := UnknownType()
		if st.Ann != nil {
			typ = FromSyntax(st.Ann)
		} else {
			typ = inferExprType(st.Value, env)
		}
		env[st.Name] = typ
	}
	return env
}

// inferExprType infers the structural type of a body expression for
// capability-compatibility purposes. Unknown is the safe answer for everything
// whose declared shape is not locally visible.
func inferExprType(e syntax.BodyExpr, env map[string]Type) Type {
	switch x := unparen(e).(type) {
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			return UnknownType()
		}
		if t, ok := env[x.Name]; ok {
			return t
		}
		return UnknownType()
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return Type{Text: "String"}
		}
		return IntType()
	case *syntax.InterpStringExpr:
		return Type{Text: "String"}
	case *syntax.AtomExpr:
		return Type{Text: "Atom"}
	case *syntax.UnaryExpr:
		return IntType()
	case *syntax.BinExpr:
		switch x.Op {
		case "+", "-", "*":
			return IntType()
		case "++":
			return StringType()
		default:
			return BoolType()
		}
	case *syntax.CallBodyExpr:
		// A built-in `len` call on a String receiver is an Int; every other
		// call keeps the safe Unknown answer.
		if m, rt, ok := builtinCalleeNames(x.Callee, env); ok && m == "len" && rt == builtins.String {
			return IntType()
		}
		return UnknownType()
	case *syntax.IfExpr:
		if x.Else == nil {
			return UnitType()
		}
		thenT := inferBranchType(x.Then, env)
		elseT := inferBranchType(x.Else, env)
		if thenT.Unknown == elseT.Unknown && thenT.Text == elseT.Text {
			return thenT
		}
		return UnknownType()
	case *syntax.WhenExpr:
		if x.Else == nil {
			return UnitType()
		}
		thenT := inferBranchType(x.Then, env)
		elseT := inferBranchType(x.Else, env)
		if thenT.Unknown == elseT.Unknown && thenT.Text == elseT.Text {
			return thenT
		}
		return UnknownType()
	}
	return UnknownType()
}

// builtinCalleeNames classifies a callee against a plain type environment. It
// is the capability-compatibility view of the built-in method mechanism: a
// dotted symbol whose head is a String or Int local.
func builtinCalleeNames(callee syntax.BodyExpr, env map[string]Type) (method, recv string, ok bool) {
	sym, isSym := callee.(*syntax.SymExpr)
	if !isSym {
		return "", "", false
	}
	head, rest, tail := splitHead(sym.Name)
	if !tail || strings.Contains(rest, ".") {
		return "", "", false
	}
	t, found := env[head]
	if !found {
		return "", "", false
	}
	return rest, t.Text, true
}

// inferBranchType infers a branch body's value type. A branch with statements
// is opaque here: capability compatibility does not need to thread a branch
// scope, and Unknown is always the safe answer.
func inferBranchType(b *syntax.Body, env map[string]Type) Type {
	if b == nil || len(b.Stmts) > 0 || !b.HasResult {
		return UnitType()
	}
	return inferExprType(b.Result, env)
}

// argType infers the type of a call argument for capability compatibility.
func argType(fn *FnLike, e syntax.BodyExpr) Type {
	return inferExprType(e, fnTypeEnv(fn))
}

// foreignSummary renders a foreign declaration's bounds and accepted risks.
func foreignSummary(f *syntax.ForeignDecl) *ForeignSummary {
	if f == nil {
		return nil
	}
	out := &ForeignSummary{
		Name:         f.Name,
		Trusted:      f.Trusted,
		AcceptedRisk: append([]string(nil), f.AcceptedRisk...),
	}
	for _, b := range f.Bounds {
		out.Bounds = append(out.Bounds, b.Canonical())
	}
	return out
}

// ProjectProof is the project-wide proof report. Claims includes every function
// contract, every resolved call obligation (same-file and cross-file), and every
// law claim. CrossFile is the subset of call obligations whose callee lives in
// another source file.
type ProjectProof struct {
	Claims         []ClaimResult
	CrossFile      []ClaimResult
	CrossFileCalls []ResolvedCall // parallel to CrossFile: the resolved call site
	Laws           []LawReport
	Proven         int
	Violated       int
	Unknown        int
	Vacuous        int
}

// TotalClaims is the number of function, call, and law claims considered.
func (r *ProjectProof) TotalClaims() int {
	if r == nil {
		return 0
	}
	return len(r.Claims)
}

// CallObligations evaluates every call requirement obligation in the project.
// It is the shared seam used by `belay check` (which surfaces only definite
// violations) and by `belay proof` (which also reports unknowns).
func (p *Project) CallObligations(solver Solver) []ClaimResult {
	if p == nil {
		return nil
	}
	if solver == nil {
		solver = NewZ3(0)
	}
	callees := p.fnLikes()
	var out []ClaimResult
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			summary := summaryPtr(pf.Result.Summary, d.name)
			if summary == nil || len(summary.Calls) == 0 {
				continue
			}
			env := newFnEnv(d.fn)
			for _, vc := range env.callVCs(d.fn.Body, summary.Calls, callees) {
				vc.File = pf.Name
				res := evaluate(vc, solver, false)
				res.CrossFile = p.isCrossFile(pf.Name, res.Callee)
				out = append(out, res)
			}
		}
	}
	return out
}

// Prove generates and discharges every verification condition in the project:
// function ensures claims, same-file and cross-file call obligations, and
// central laws bound over all project functions.
func (p *Project) Prove(solver Solver, opts ProofOptions) *ProjectProof {
	res := &ProjectProof{}
	if p == nil {
		return res
	}
	if solver == nil {
		solver = NewZ3(0)
	}
	callees := p.fnLikes()
	fns := p.fnList()

	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			env := newFnEnv(d.fn)
			vcs := env.contractVCs()
			if summary := summaryPtr(pf.Result.Summary, d.name); summary != nil {
				vcs = append(vcs, env.callVCs(d.fn.Body, summary.Calls, callees)...)
			}
			for _, vc := range vcs {
				vc.File = pf.Name
				claim := evaluate(vc, solver, opts.Bitblast)
				if vc.Kind == "call" {
					claim.CrossFile = p.isCrossFile(pf.Name, claim.Callee)
					if claim.CrossFile {
						res.CrossFile = append(res.CrossFile, claim)
						if rc, ok := p.findResolvedCall(pf.Name, claim.Function, claim.Callee, claim.Line, claim.Col); ok {
							res.CrossFileCalls = append(res.CrossFileCalls, *rc)
						} else {
							res.CrossFileCalls = append(res.CrossFileCalls, ResolvedCall{
								Caller: claim.Function,
								File:   pf.Name,
								Call:   Call{Function: claim.Function, Callee: claim.Callee, Line: claim.Line, Col: claim.Col},
								Target: claim.Callee,
							})
						}
					}
				}
				res.Claims = append(res.Claims, claim)
			}
		}
	}

	// M18a: an impl method's obligations are the interface method's contracts
	// composed with the impl's own. The impl is where the interface's promises
	// become theorems, so the proof gate decides them exactly as it decides an
	// `fn` ensures claim: assumed `requires`, claimed `ensures`.
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.impl == nil {
				continue
			}
			for i := range d.impl.Methods {
				fn := p.implFn(d.impl, i, d.implSites)
				if fn == nil {
					continue
				}
				env := newFnEnv(fn)
				for _, vc := range env.contractVCs() {
					vc.File = pf.Name
					res.Claims = append(res.Claims, evaluate(vc, solver, opts.Bitblast))
				}
			}
		}
	}

	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.law == nil {
				continue
			}
			report := proveLaw(pf.Name, d.law, d.site, fns, solver, opts.Bitblast)
			res.Laws = append(res.Laws, report)
			if report.Vacuous {
				res.Vacuous++
				continue
			}
			res.Claims = append(res.Claims, report.Claims...)
		}
	}

	for _, c := range res.Claims {
		switch c.Verdict.Kind {
		case VerdictProven:
			res.Proven++
		case VerdictViolated:
			res.Violated++
		default:
			res.Unknown++
		}
	}
	return res
}

// implFn builds the proof-facing function-like view of one impl method: the
// interface method's contracts are the obligations, and the impl's own contract
// lines add to them (identical lines are stated once). The body is re-parsed at
// its absolute position so a counterexample points at the impl, not at a
// detached snippet.
func (p *Project) implFn(x *syntax.ImplDecl, i int, sites []syntax.ImplMethodSite) *FnLike {
	if p.Auth == nil || !p.Auth.IsInterface(x.Interface) || i >= len(x.Methods) {
		return nil
	}
	m := &x.Methods[i]
	wm, ok := p.Auth.Method(x.Interface, m.Name)
	if !ok {
		return nil
	}
	fn := &FnLike{
		Name:      "impl " + x.Interface + " for " + x.For + "." + m.Name,
		Kind:      "impl",
		Params:    m.Params,
		Contracts: mergeContracts(wm.Contracts, m.Contracts),
	}
	if i < len(sites) {
		bs := sites[i].Body
		fn.Line, fn.Col = sites[i].Line, sites[i].Col
		if body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col); err == nil {
			fn.Body = body
		}
	} else {
		fn.Body = m.BodyParsed
	}
	return fn
}

// mergeContracts concatenates two contract blocks, keeping the first occurrence
// of each `kind instance` line and dropping exact repeats a method restates.
func mergeContracts(a, b []syntax.Contract) []syntax.Contract {
	out := make([]syntax.Contract, 0, len(a)+len(b))
	seen := make(map[string]bool, len(a)+len(b))
	for _, group := range [][]syntax.Contract{a, b} {
		for _, c := range group {
			key := c.Kind.String() + " " + c.Verb.Canonical()
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, c)
		}
	}
	return out
}

// fnLikes returns the project-wide callee table.
func (p *Project) fnLikes() map[string]*FnLike {
	out := make(map[string]*FnLike, len(p.Funcs))
	for name, fn := range p.Funcs {
		out[name] = fn.Fn
	}
	return out
}

// fnList returns every project function in declaration order, for law binding.
func (p *Project) fnList() []*FnLike {
	var out []*FnLike
	seen := make(map[string]bool)
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.fn == nil || seen[d.name] {
				continue
			}
			seen[d.name] = true
			out = append(out, d.fn)
		}
	}
	return out
}

// isCrossFile reports whether callee is a project function declared outside
// callerFile.
func (p *Project) isCrossFile(callerFile, callee string) bool {
	if callee == "" {
		return false
	}
	target, ok := p.Funcs[callee]
	if !ok {
		return false
	}
	return target.File.Name != callerFile
}

// findResolvedCall locates the summary record for one call site.
func (p *Project) findResolvedCall(file, caller, callee string, line, col int) (*ResolvedCall, bool) {
	if p == nil || p.Summary == nil {
		return nil, false
	}
	for i := range p.Summary.Calls {
		rc := &p.Summary.Calls[i]
		if rc.File == file && rc.Caller == caller && rc.Target == callee && rc.Call.Line == line && rc.Call.Col == col {
			return rc, true
		}
	}
	return nil, false
}

// RenderProjectCall renders one resolved call for human-readable summaries.
func RenderProjectCall(r ResolvedCall) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s -> %s", r.File, r.Caller, r.Call.Callee)
	if r.Kind != CalleeExternal {
		fmt.Fprintf(&b, " (%s %s)", r.Kind, r.Target)
	}
	return b.String()
}
