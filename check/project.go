package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/belay-lang/belay/builtins"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Source is one file offered to a project check.
type Source = construct.Source

// Module is the neutral module registration; the checker no longer owns it.
type Module = construct.Module

// ModuleContext is the neutral per-file resolution view.
type ModuleContext = construct.FileContext

// ProjectFile is one parsed file in a project, together with its own errors and
// the declaration/position side tables extracted from its source.
type ProjectFile struct {
	*construct.File
	Result *Result

	decls []declInfo
}

// Project is the check-annotated view over the neutral resolved program. All
// resolution facts come from construct.Program; the checker adds summaries,
// claims, and judgment diagnostics.
type Project struct {
	*construct.Program
	Files   []*ProjectFile
	Funcs   map[string]*ProjectFunction
	Summary *ProjectSummary
	// RouteLaw is the derived M36b blanket law over every project route.
	RouteLaw string
	// auditGrants is the human-owned `.belay-audit` grant set (M22).
	auditGrants map[string]string
	// auditBinaryPins maps a foreign name to the executable SHA-256 pinned.
	auditBinaryPins       map[string]string
	allowUnauditedTrusted bool
	grantTokens           []GrantToken
	// auditHint explains a refused sibling grant on an E_FOREIGN diagnostic.
	auditHint string
}

// ProjectFunction is one resolved function or route in the shared table.
type ProjectFunction struct {
	*construct.Function
	Summary *FunctionSummary
}

// CalleeKind classifies a call after project resolution.
type CalleeKind = construct.CalleeKind

const (
	CalleeExternal = construct.CalleeExternal
	CalleeFunction = construct.CalleeFunction
	CalleeForeign  = construct.CalleeForeign
)

// ForeignSummary is the M4 view of a foreign seam.
type ForeignSummary struct {
	Name         string
	Trusted      bool
	Bounds       []string
	AcceptedRisk []string
}

// ResolvedCall is one call from a checked function, resolved against the
// program table. Requirements records the capability arguments checked at that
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

// AuditBinaryPins returns the optional per-foreign executable SHA-256 pins.
func (p *Project) AuditBinaryPins() map[string]string {
	if p == nil || len(p.auditBinaryPins) == 0 {
		return nil
	}
	out := make(map[string]string, len(p.auditBinaryPins))
	for name, hash := range p.auditBinaryPins {
		out[name] = hash
	}
	return out
}

// LoadProject parses and checks N files as one project in the default world.
func LoadProject(sources []Source) *Project {
	return LoadProjectInWorld(sources, "demo")
}

// ProjectOptions carries project-wide check settings.
type ProjectOptions struct {
	AuditDir              string
	AuditAnchor           string
	AuditGrants           map[string]string
	AuditBinaryPins       map[string]string
	AllowUnauditedTrusted bool
	GrantTokens           []GrantToken
	// PinFS supplies in-memory pin records for virtual sources (tests and
	// embeddings). Key with check.PinKey(sourcePath, pin). Nil reads sidecars
	// from disk next to each source.
	PinFS map[string][]byte
	// GeneratingPin is set only by `belay pin --update`: record presence,
	// format, and coverage rows are skipped while the verb writes the record.
	GeneratingPin bool
	// SkipPin skips the whole pin surface. Set only by `belay serve`, which
	// never loads a pin (trace-bloat closure).
	SkipPin bool
}

// LoadProjectInWorld loads a project targeting one capability world.
func LoadProjectInWorld(sources []Source, world string) *Project {
	return LoadProjectInWorldWithOptions(sources, world, ProjectOptions{})
}

// LoadProjectWithOptions loads a project in the default world with options.
func LoadProjectWithOptions(sources []Source, opts ProjectOptions) *Project {
	return LoadProjectInWorldWithOptions(sources, "demo", opts)
}

// LoadProjectInWorldWithOptions builds the neutral construct once, then
// annotates it with the checker. Resolution diagnostics arrive from construct;
// the checker adds judgment diagnostics only.
func LoadProjectInWorldWithOptions(sources []Source, world string, opts ProjectOptions) *Project {
	if world == "" {
		world = "demo"
	}
	grants := opts.AuditGrants
	binaryPins := opts.AuditBinaryPins
	var auditDiags belayerr.List
	auditHint := ""
	var cfg AuditConfig
	haveCfg := false
	if grants == nil {
		switch {
		case opts.AuditAnchor != "":
			cfg = ResolveAuditConfig(opts.AuditAnchor, opts.AllowUnauditedTrusted)
			haveCfg = true
			grants = cfg.Grants
			binaryPins = cfg.BinaryPins
			auditDiags = cfg.Diagnostics
			auditHint = cfg.RefusalHint()
		default:
			grants = LoadAuditGrants(opts.AuditDir)
		}
	}

	// PK-3 admission: resolve `use pack` statements against the consumer's
	// pins and append the admitted pack sources before the construct is built.
	// Root (and thus the vendored `<root>/packs/` store) is only available in
	// the AuditAnchor branch; a project without that config admits no packs.
	var packDiags map[string]belayerr.List
	if haveCfg {
		packSources, diags := admitPacks(sources, cfg)
		packDiags = diags
		if len(packSources) > 0 {
			merged := make([]Source, 0, len(sources)+len(packSources))
			merged = append(merged, sources...)
			merged = append(merged, packSources...)
			sources = merged
		}
	}

	prog := construct.Construct(sources, world)
	p := &Project{
		Program:               prog,
		Funcs:                 make(map[string]*ProjectFunction, len(prog.Funcs)),
		Summary:               &ProjectSummary{},
		auditGrants:           grants,
		auditBinaryPins:       binaryPins,
		allowUnauditedTrusted: opts.AllowUnauditedTrusted,
		grantTokens:           opts.GrantTokens,
		auditHint:             auditHint,
	}
	foreignNames := make(map[string]bool, len(prog.Foreign))
	for name := range prog.Foreign {
		foreignNames[name] = true
	}

	// IT5-3a-iii: the project-wide runloop inbox set. A `LoopHandle<M>` in any
	// file is legal only when M names a runloop declared somewhere in the
	// project, so the per-file checker receives the merged set rather than
	// re-deriving a file-local one (which would refuse a cross-file handle).
	loopInboxes := make(map[string]bool, len(prog.Runloops))
	for _, rl := range prog.Runloops {
		if rl == nil || rl.Decl == nil {
			continue
		}
		if head := typeHead(renderType(FromSyntax(rl.Decl.Inbox))); head != "" {
			loopInboxes[head] = true
		}
	}
	// TF-2: the project-wide body-schema table for structured foreign results.
	bodySchemas := make(map[string]*syntax.BodyDecl)
	for _, f := range prog.Files {
		if f.AST == nil {
			continue
		}
		for name, b := range collectBodySchemas(f.AST.Decls) {
			bodySchemas[name] = b
		}
	}
	// TP-1: the project-wide law namespace. A runloop's `ensures` may cite a
	// law declared in another file of the same project.
	laws := make(map[string]bool)
	for _, f := range prog.Files {
		if f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			if law, ok := d.(*syntax.LawDecl); ok && law != nil {
				laws[law.Name] = true
			}
		}
	}

	// SE-1 layer 4: the selected world's declared secret names become the
	// checker's `secrets.NAME` resolution set. A selected world that declares
	// no secrets (or no selected world at all) passes nil, keeping the
	// ordinary unknown-symbol behavior for any secrets citation.
	var secretNames map[string]bool
	if w, ok := prog.Worlds.Get(world); ok && len(w.Secrets) > 0 {
		secretNames = make(map[string]bool, len(w.Secrets))
		for _, s := range w.Secrets {
			secretNames[s.Name] = true
		}
	}

	for _, f := range prog.Files {
		pf := &ProjectFile{File: f}
		if f.AST != nil {
			if collisions := syntax.CheckRoutes(f.Src, f.AST); len(collisions) > 0 {
				pf.Errors = append(pf.Errors, collisions...)
			}
			if registry := syntax.CheckRegistry(f.Src, f.AST); len(registry) > 0 {
				pf.Errors = append(pf.Errors, registry...)
			}
			pf.Result = CheckWithOptions(f.Src, f.AST, CheckOptions{
				Foreigns:      foreignNames,
				ForeignSigs:   prog.ForeignSigs,
				Signatures:    prog.Signatures,
				Partitions:    prog.Partitions,
				Types:         prog.Types,
				Authority:     prog.Auth,
				Roles:         prog.Roles,
				Scopes:        prog.Scopes,
				RowsSchemas:   prog.RowsSchemas,
				LoopInboxes:   loopInboxes,
				BodySchemas:   bodySchemas,
				Laws:          laws,
				Secrets:       secretNames,
				SourcePath:    f.Name,
				PinFS:         opts.PinFS,
				GeneratingPin: opts.GeneratingPin,
				SkipPin:       opts.SkipPin,
				Module:        prog.Context(f),
				Verbs:         prog.Verbs,
				VerbParams:    prog.VerbParams,

				AuditedForeigns:       p.auditGrants,
				AllowUnauditedTrusted: p.allowUnauditedTrusted,
				GrantTokens:           p.grantTokens,
				AuditHint:             p.auditHint,
				// PK-6: carry the neutral construct's pack provenance into the
				// per-file checker so a refuted pack law is named with its
				// `name@version`, not as an anonymous consumer claim.
				Pack: f.Pack,
			})
			pf.Errors = append(pf.Errors, pf.Result.Errors...)
			pf.decls = collectDecls(f.Src, f.AST)
		}
		p.Files = append(p.Files, pf)
	}
	if len(auditDiags) > 0 && len(p.Files) > 0 {
		p.Files[0].Errors = append(p.Files[0].Errors, auditDiags...)
	}
	// Pack-admission diagnostics belong to the consumer file that wrote the
	// `use pack` statement, not to the first file in the project.
	for _, pf := range p.Files {
		if diags := packDiags[pf.Name]; len(diags) > 0 {
			pf.Errors = append(pf.Errors, diags...)
		}
	}

	p.checkNames()
	p.reportAuthorityDiagnostics()
	p.checkWorldDeclCollisions()
	p.checkWorldDecls()
	p.checkWorld()
	p.checkIdentityWorld()
	p.checkGetSafety()
	p.checkImplDecls()
	p.indexFunctions()
	p.resolveCalls()
	p.RouteLaw = projectRouteLaw(p.Files)
	return p
}

// projectRouteLaw renders the derived blanket law over every parsed file.
func projectRouteLaw(files []*ProjectFile) string {
	asts := make([]*syntax.File, 0, len(files))
	for _, pf := range files {
		if pf.AST != nil {
			asts = append(asts, pf.AST)
		}
	}
	return RouteLaw(asts...)
}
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
		file   string
		kind   string
		site   syntax.DeclSite
		pack   string
		module string
	}
	// packOf and moduleOf read the file's pack provenance from the neutral
	// construct. Both are empty for a consumer file; one dictionary means a
	// pack-carried declaration collides with a consumer declaration exactly
	// as two consumer declarations do.
	packOf := func(pf *ProjectFile) string {
		if pf.Module != nil {
			return pf.Module.PackRef()
		}
		return ""
	}
	moduleOf := func(pf *ProjectFile) string {
		if pf.Module != nil {
			return pf.Module.Name
		}
		return ""
	}
	seen := make(map[string]first)
	// M36a: roles and scopes share one concept but are two declarations, so a
	// role and a scope MAY share a name while two roles or two scopes may not.
	// identitySeen is keyed by kind+name for that duplicate rule; the generic
	// `seen` map still catches a role/scope colliding with a fn, type, etc.
	identitySeen := make(map[string]first)
	report := func(pf *ProjectFile, d declInfo, prev first) {
		pack, module := packOf(pf), moduleOf(pf)
		if pack != "" || prev.pack != "" {
			pf.Errors = append(pf.Errors, belayerr.PackCollision(
				d.site.Line, d.site.Col, d.name, d.kind,
				pf.Name, prev.file, prev.site.Line, prev.site.Col,
				pack, module, prev.pack, prev.module,
			))
			return
		}
		pf.Errors = append(pf.Errors, belayerr.NameCollision(
			d.site.Line, d.site.Col, d.name, d.kind, prev.kind,
			pf.Name, prev.file, prev.site.Line, prev.site.Col,
		))
	}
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
			if d.kind == "role" || d.kind == "scope" {
				key := d.kind + "\x00" + d.name
				if prev, ok := identitySeen[key]; ok {
					report(pf, d, prev)
					continue
				}
				if prev, ok := seen[d.name]; ok {
					report(pf, d, prev)
					continue
				}
				identitySeen[key] = first{file: pf.Name, kind: d.kind, site: d.site, pack: packOf(pf), module: moduleOf(pf)}
				continue
			}
			// A non-identity declaration collides with either half of a
			// role/scope pair; either message is the same repair.
			if prev, ok := seen[d.name]; ok {
				if prev.file == pf.Name && prev.kind == d.kind && (d.kind == "route" || d.kind == "verb") {
					continue
				}
				report(pf, d, prev)
				continue
			}
			for _, kind := range []string{"role", "scope"} {
				if prev, ok := identitySeen[kind+"\x00"+d.name]; ok {
					report(pf, d, prev)
					break
				}
			}
			if _, ok := identitySeen["role\x00"+d.name]; ok {
				continue
			}
			if _, ok := identitySeen["scope\x00"+d.name]; ok {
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
				seen[d.name] = first{file: pf.Name, kind: d.kind, site: d.site, pack: packOf(pf), module: moduleOf(pf)}
				continue
			}
			if prev.file == pf.Name && prev.kind == d.kind && (d.kind == "route" || d.kind == "verb") {
				continue
			}
			report(pf, d, prev)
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
					"impl "+d.impl.Interface+" for "+d.impl.For, "impl", "impl",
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

// indexFunctions fills the project-wide function table and attaches the
// checker's summaries to the neutral declaration table.
func (p *Project) indexFunctions() {
	for name, fn := range p.Program.Funcs {
		p.Funcs[name] = &ProjectFunction{Function: fn}
	}
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			pfFn, ok := p.Funcs[d.name]
			if !ok {
				continue
			}
			pfFn.Summary = summaryPtr(pf.Result.Summary, d.name)
		}
	}
}

// resolveCalls resolves every recorded call through the neutral construct and
// checks capability arguments at resolved function call sites.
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
				res := p.Program.ResolveCalleeAt(pf.File, call.Callee, call.Target, call.Line, call.Col)
				rc := ResolvedCall{
					Caller:     d.name,
					File:       pf.Name,
					Call:       call,
					Kind:       res.Kind,
					Target:     res.Target,
					TargetFile: res.TargetFile,
				}
				switch res.Kind {
				case CalleeFunction:
					if target, ok := p.Funcs[res.Target]; ok {
						p.checkCapabilityArgs(pf, d.fn, summary, call, target, &rc)
					}
				case CalleeForeign:
					rc.Foreign = foreignSummary(res.Foreign)
				}
				p.Summary.Calls = append(p.Summary.Calls, rc)
			}
		}
	}
}
func (p *Project) checkCapabilityArgs(pf *ProjectFile, caller *FnLike, summary *FunctionSummary, call Call, target *ProjectFunction, rc *ResolvedCall) {
	ce := findCall(caller.Body, call.Line, call.Col)
	if ce == nil {
		return
	}
	// M30: a spawn call's first argument is the task-name literal.
	args := ce.Args
	if call.ArgOffset > 0 && call.ArgOffset <= len(args) {
		args = args[call.ArgOffset:]
	}
	candidates := capabilityCandidates(caller, p.Auth)
	for i, param := range target.Fn.Params {
		required := FromSyntax(param.Type)
		if !p.Auth.IsAuthority(required) {
			continue
		}
		var provided Type
		hasArg := i < len(args)
		if hasArg {
			provided = argType(caller, args[i])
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
		// M36b R6: a DbScope is not authority, and it never widens into one.
		// Name the exact rule rather than the generic capability miss.
		if dbScopeTypeInfo(provided.String()).OK {
			pf.Errors = append(pf.Errors, belayerr.Scope(
				call.Line, call.Col,
				"a `"+provided.String()+"` cannot be passed as `"+required.String()+"` (R6 rule 2)",
				"a DbScope is not a DbRead/DbCapability: there is no subtyping",
				"pass the scope to a callee whose parameter is the same `DbScope<S>`",
				"or pass a row value, not the scope"))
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
	methods := func(call Call) *FnLike { return methodContracts(p.Auth, call) }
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
			env.callees = fileCallees(pf.decls)
			for _, vc := range env.callVCs(d.fn.Body, summary.Calls, callees, methods) {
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
	methods := func(call Call) *FnLike { return methodContracts(p.Auth, call) }
	// The bounded fixpoint over the per-file declaration graphs (L3). Each
	// fn's env.callees is its own file's FULL declaration table — a forward
	// reference composes exactly like a preceding declaration — and the
	// shared proven table feeds runProofFixpoint's re-evaluation rounds, so a
	// caller converges onto the guarantees its same-file callees proved,
	// regardless of source order.
	//
	// Cross-file composition stays OUT OF SCOPE: env.callees remains a
	// per-file table, so a callee declared in another file contributes no
	// result sort and no proven guarantee here; its requirement obligations
	// are still decided (from the caller's own fragment) and its guarantees
	// are not assumed. Documented limit.
	proven := make(map[*FnLike]map[string]bool)
	runloops := make(map[string]bool, len(p.Program.Runloops))
	for _, rl := range p.Program.Runloops {
		if rl != nil {
			runloops[rl.Name] = true
		}
	}
	type fileJobs struct {
		pf   *ProjectFile
		jobs []fnProofJob
	}
	var groups []fileJobs
	var jobs []fnProofJob
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		g := fileJobs{pf: pf}
		fileTable := fileCallees(pf.decls)
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			fn, file, summary := d.fn, pf.Name, summaryPtr(pf.Result.Summary, d.name)
			jobs = append(jobs, fnProofJob{
				fn:   fn,
				file: file,
				build: func() (*fnEnv, []*VC) {
					env := newFnEnv(fn)
					env.callees = fileTable
					env.provenEnsures = proven
					vcs := env.contractVCs()
					if summary != nil {
						vcs = append(vcs, env.callVCs(fn.Body, summary.Calls, callees, methods)...)
					}
					return env, vcs
				},
				finalize: func(claims []ClaimResult) []ClaimResult {
					// The cross-file bookkeeping runs once, on the converged
					// claims: intermediate fixpoint rounds must not append.
					for i := range claims {
						if claims[i].Kind != "call" {
							continue
						}
						claims[i].CrossFile = p.isCrossFile(file, claims[i].Callee)
						if claims[i].CrossFile {
							res.CrossFile = append(res.CrossFile, claims[i])
							if rc, ok := p.findResolvedCall(file, claims[i].Function, claims[i].Callee, claims[i].Line, claims[i].Col); ok {
								res.CrossFileCalls = append(res.CrossFileCalls, *rc)
							} else {
								res.CrossFileCalls = append(res.CrossFileCalls, ResolvedCall{
									Caller: claims[i].Function,
									File:   file,
									Call:   Call{Function: claims[i].Function, Callee: claims[i].Callee, Line: claims[i].Line, Col: claims[i].Col},
									Target: claims[i].Callee,
								})
							}
						}
					}
					return claims
				},
			})
			g.jobs = append(g.jobs, jobs[len(jobs)-1])
		}
		groups = append(groups, g)
	}
	results := runProofFixpoint(jobs, proven, solver, opts.Bitblast)
	// Assembly pass: re-walk the files in order, appending each file's
	// converged fn claims before its loop-bound, contract, and field rows —
	// exactly the order the declaration-order walk produced.
	idx := 0
	for _, g := range groups {
		for range g.jobs {
			claims := results[idx]
			if jobs[idx].finalize != nil {
				claims = jobs[idx].finalize(claims)
			}
			res.Claims = append(res.Claims, claims...)
			idx++
		}
		// IT-2: the counted loop's derived `at_most` bound travels to the
		// proof door as a contract claim with its check-time verdict.
		res.Claims = appendLoopBoundClaims(res.Claims, g.pf.Result.Summary, g.pf.Name)
		// P9-PD-1: the proof door consumes the check-side ContractClaims that
		// are not already fn/loop-bound VCs: the runloop induction rows and the
		// builtin summary claims. The runloop rows are honestly UNKNOWN (the
		// threaded state is opaque to the symbolic prover), which makes the
		// "citation enforced at belay proof" text true: the claim now appears
		// at the proof door with its verdict instead of vanishing.
		res.Claims = append(res.Claims, checkContractClaims(g.pf, runloops)...)
		// Field-claim advisories are INFO at check (a runtime guard enforces
		// them). They surface at the proof door as honest UNKNOWN rows, so a
		// reader sees the obligation rather than a missing claim.
		res.Claims = append(res.Claims, fieldClaimAdvisories(g.pf)...)
	}

	// M18a: an impl method's obligations are the interface method's contracts
	// composed with the impl's own. The impl is where the interface's promises
	// become theorems, so the proof gate decides them exactly as it decides an
	// `fn` ensures claim: assumed `requires`, claimed `ensures`.
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		// The impl method's direct calls recover their result sort from the
		// file's full fn declaration table — a forward reference recovers its
		// sort exactly like a preceding declaration (cycles stay guarded by
		// the seen-set in callResultSort).
		callees := fileCallees(pf.decls)
		for _, d := range pf.decls {
			if d.impl == nil {
				continue
			}
			for j := range d.impl.Methods {
				fn := p.implFn(d.impl, j, d.implSites)
				if fn == nil {
					continue
				}
				env := newFnEnv(fn)
				env.callees = callees
				env.provenEnsures = proven
				claims := make([]ClaimResult, 0)
				for _, vc := range env.contractVCs() {
					vc.File = pf.Name
					claims = append(claims, evaluate(vc, solver, opts.Bitblast))
				}
				res.Claims = append(res.Claims, claims...)
				recordProvenEnsures(proven, fn, claims)
			}
		}
	}

	// M26: compound interface laws (M20 `ensures !pred(...)`) are not ordinary
	// result contracts; they quantify over the method PREDICATE. Discharge them
	// per implementor with the impl body inlined, resolving the interface
	// against the PROJECT authority table. Before M26 this used a Base-only
	// table, so a user interface's law was unreachable and reported no claim at
	// all (S2).
	var userImpls []*syntax.ImplDecl
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for _, d := range pf.decls {
			if d.impl != nil {
				userImpls = append(userImpls, d.impl)
			}
		}
	}
	if len(userImpls) > 0 {
		res.Claims = append(res.Claims, ProveImplLawsWithAuth(solver, opts, p.Auth, userImpls)...)
	}

	// The conformance seam (L3 stage B): a law may bind fns from several
	// files, so each fn maps to ITS OWN file's full declaration table — the
	// same table its ensures VCs populated fnEnv.callees with. A call-bodied
	// fn then recovers its result sort through the same sort-recovery path in
	// the conformance VC as in its own contract proof; cross-file composition
	// stays out of scope exactly as the fn fixpoint documents it.
	fnCallees := make(map[*FnLike]map[string]*FnLike)
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		table := fileCallees(pf.decls)
		for _, d := range pf.decls {
			if d.fn != nil {
				fnCallees[d.fn] = table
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
			report := proveLaw(pf.Name, d.law, d.site, fns, solver, opts.Bitblast, proven, fnCallees)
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
		case VerdictDeprecated, VerdictAuditVerified:
			// Advisory: never counted as a proof verdict or an exit class.
		case VerdictUnknown:
			// Law-conformance UNKNOWN is advisory (L3 stage B): the binding's
			// proven guarantees neither entail nor contradict the law claim,
			// which is a decision for a human, not a proof failure. It joins
			// the advisory skip above — never counted, never an exit class.
			if c.Kind == "conformance" {
				continue
			}
			res.Unknown++
		default:
			res.Unknown++
		}
	}
	return res
}

// checkContractClaims converts the check-side advisory rows that the proof
// door did not previously consume. It deliberately selects only the kinds
// that have no VC of their own: runloop induction rows (init-establishes and
// the per-arm preservation obligations) and the builtin summary claims. An
// ordinary fn ensures is already a VC and is skipped here, so the proof totals
// do not double-count.
func checkContractClaims(pf *ProjectFile, runloops map[string]bool) []ClaimResult {
	if pf == nil || pf.Result == nil {
		return nil
	}
	var out []ClaimResult
	for _, cc := range pf.Result.Claims {
		kind := ""
		switch {
		case runloops[cc.Function]:
			kind = "runloop"
		case strings.HasPrefix(cc.Claim, "deprecated "):
			kind = "deprecated"
		case cc.Status == ClaimAuditVerified:
			kind = "foreign"
		case (cc.Function == "min" || cc.Function == "max") &&
			strings.Contains(cc.Reason, "two-case total-order split"):
			kind = "builtin"
		default:
			continue
		}
		verdict := Verdict{Kind: VerdictUnknown, Reason: cc.Reason}
		switch cc.Status {
		case ClaimProven:
			verdict = Verdict{Kind: VerdictProven}
		case ClaimViolated:
			verdict = Verdict{Kind: VerdictViolated, Reason: cc.Reason}
		case ClaimDeprecated:
			verdict = Verdict{Kind: VerdictDeprecated, Reason: cc.Reason}
		case ClaimAuditVerified:
			verdict = Verdict{Kind: VerdictAuditVerified, Reason: cc.Reason}
		}
		out = append(out, ClaimResult{
			File:     pf.Name,
			Function: cc.Function,
			Kind:     kind,
			Claim:    cc.Claim,
			Line:     cc.Line,
			Col:      cc.Col,
			Verdict:  verdict,
		})
	}
	return out
}

// fieldClaimAdvisories surfaces the checker's runtime field guards at the proof
// door as honest UNKNOWN rows. They are INFO at check because a runtime guard
// enforces them; a proof reader should still see that the claim was not
// statically discharged.
func fieldClaimAdvisories(pf *ProjectFile) []ClaimResult {
	if pf == nil || pf.Result == nil || pf.Result.Summary == nil {
		return nil
	}
	var out []ClaimResult
	for _, fn := range pf.Result.Summary.Functions {
		for _, fc := range fn.FieldChecks {
			out = append(out, ClaimResult{
				File:     pf.Name,
				Function: fc.Function,
				Kind:     "field-claim",
				Claim:    fc.Claim,
				Line:     fc.Line,
				Col:      fc.Col,
				Verdict: Verdict{
					Kind:   VerdictUnknown,
					Reason: "runtime field guard enforces this claim; the symbolic prover did not discharge it",
				},
			})
		}
	}
	return out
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
	if _, ok := p.Auth.Method(x.Interface, m.Name); !ok {
		return nil
	}
	// M26: the obligation is the UNION of every contract declared by any
	// interface in the composed set that declares this method, child-first.
	// Before M26 the first declaration in alphabetical closure order won, so
	// `interface Beta extends Alpha` proved Alpha's promise and dropped Beta's
	// (S1). Compound claims (M20 interface laws) are part of the set: they are
	// also discharged per implementor by ProveImplLawsWithAuth, which inlines
	// the method predicate; keeping them here means a user interface's law is
	// never silently dropped (S2).
	fn := &FnLike{
		Name:   "impl " + x.Interface + " for " + x.For + "." + m.Name,
		Kind:   "impl",
		Params: m.Params,
		// Compound interface laws (M20 `ensures !pred(...)`) are about the
		// method PREDICATE, not the result value: ProveImplLawsWithAuth
		// discharges them with the impl body inlined. Keep them out of the
		// ordinary result-contract block so each mechanism reports exactly one
		// claim and a law never appears as a duplicate UNKNOWN (M26).
		Contracts: mergeContracts(
			plainContracts(p.Auth.MethodContracts(x.Interface, m.Name)),
			plainContracts(m.Contracts)),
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

// plainContracts returns the ordinary citation contracts of a block, excluding
// M20 compound claims. Compound claims are interface laws about a method
// predicate; the ordinary impl obligation path (contractVCs) would prove them
// against the result value and report a spurious UNKNOWN. ProveImplLawsWithAuth
// is their one proof seam (M26).
func plainContracts(in []syntax.Contract) []syntax.Contract {
	out := make([]syntax.Contract, 0, len(in))
	for _, c := range in {
		if c.Claim != nil {
			continue
		}
		out = append(out, c)
	}
	return out
}

// mergeContracts concatenates two contract blocks, keeping the first occurrence
// of each `kind instance` line and dropping exact repeats a method restates.
func mergeContracts(a, b []syntax.Contract) []syntax.Contract {
	out := make([]syntax.Contract, 0, len(a)+len(b))
	seen := make(map[string]bool, len(a)+len(b))
	for _, group := range [][]syntax.Contract{a, b} {
		for _, c := range group {
			key := c.Kind.String() + " " + c.Canonical()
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

// fileCallees returns the file's FULL fn declaration table: every same-file
// fn, declared before or after the caller. Direct calls recover their result
// sort from this map regardless of source order — a forward reference composes
// exactly like a preceding declaration. Cycles stay guarded by the seen-set in
// callResultSort; callers in a cycle never gain a result sort or a proven
// guarantee, so the trail stays honestly opaque. Cross-file callees are absent
// by design: composition beyond the file is a documented limit (L3 fixpoint).
func fileCallees(decls []declInfo) map[string]*FnLike {
	out := make(map[string]*FnLike)
	for _, d := range decls {
		if d.fn != nil && d.fn.Name != "" {
			out[d.fn.Name] = d.fn
		}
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

// requiresDischargeFor reports whether callee dropped a field-claim runtime
// guard by assuming its declared `requires` (M34). Such a callee has traded a
// guard for a caller obligation, so the gate requires every call site to PROVE
// that obligation; an undecided call is rejected, not trusted.
//
// A plain fn/route is keyed by its summary name. An impl method's summary is
// named `<iface>.<method> for <type>` while a dotted call names the authority
// head `<head>.<method>`, so the impl case matches through the head's interface
// closure: any composed interface that declares the method is a candidate.
//
// M40: every candidate summary is examined, and the answer is the OR of their
// markers. A single dotted call may reach any implementor of the head, so if
// ANY implementor dropped a runtime guard by assuming its `requires`, the call
// site must establish the union of the declared preconditions. Returning the
// first match made the verdict depend on impl declaration order (wave-5 S1).
func (p *Project) requiresDischargeFor(callee string) bool {
	if callee == "" {
		return false
	}
	if fn, ok := p.Funcs[callee]; ok && fn.Summary != nil {
		return fn.Summary.RequiresDischarge
	}
	head, method, ok := strings.Cut(callee, ".")
	if !ok || head == "" || method == "" {
		return false
	}
	prefixes := []string{callee + " for "}
	if p.Auth != nil {
		for _, iface := range p.Auth.ClosureNames(head) {
			prefixes = append(prefixes, iface+"."+method+" for ")
		}
	}
	discharge := false
	for _, pf := range p.Files {
		if pf.Result == nil {
			continue
		}
		for i := range pf.Result.Summary.Functions {
			fs := &pf.Result.Summary.Functions[i]
			for _, prefix := range prefixes {
				if strings.HasPrefix(fs.Name, prefix) && fs.RequiresDischarge {
					discharge = true
				}
			}
		}
	}
	return discharge
}

// RequiresDischargeFor reports whether callee dropped a field-claim runtime
// guard by assuming its declared `requires` (M34). The gate uses it to require
// every call site to establish the precondition instead of trusting an
// undecided obligation.
func (p *Project) RequiresDischargeFor(callee string) bool {
	if p == nil {
		return false
	}
	return p.requiresDischargeFor(callee)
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
