package check

import (
	"fmt"
	"path/filepath"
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

	// Module is the file's namespace registration (M19). Every parsed file
	// belongs to exactly one module: the explicit header's name, or an
	// implicit legacy module named by the file's basename.
	Module *Module
	// Imports maps each qualifier in this file (a `use` alias or the imported
	// module's own name) to the imported module. A qualified reference
	// resolves only through this table, or through the file's own module.
	Imports map[string]*Module
}

// Module is one file's namespace (M19). An explicit module declares what it
// exposes; an implicit legacy module (no header, M1-M19 back-compat) exposes
// everything. Visibility is cross-module only: every item is visible inside its
// own file, so "private" means file-visible.
//
// Modules add visibility and provenance, not a second declaration dictionary:
// the project keeps one shared name table (`Project.Funcs`), so a duplicate item
// name across two modules is still E_COLLISION. Qualification carries the
// module in every name; the dictionary stays one.
type Module struct {
	Name     string
	File     *ProjectFile
	Explicit bool
	Exposes  []string
	Items    map[string]string // declared name -> declaration kind

	exposeSet map[string]bool
}

// ExposesItem reports whether name is visible to another module. An implicit
// module exposes all of its items; an explicit module exposes exactly its
// header list.
func (m *Module) ExposesItem(name string) bool {
	if m == nil {
		return false
	}
	if !m.Explicit {
		return true
	}
	return m.exposeSet[name]
}

// ExposableItems returns the module's fn, type, and enum names in declaration
// order. It is the candidate list for expose-list diagnostics.
func (m *Module) ExposableItems() []string {
	if m == nil {
		return nil
	}
	var out []string
	for name, kind := range m.Items {
		switch kind {
		case "fn", "type", "enum":
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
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
	// RouteLaw is the derived M36b blanket law over every project route:
	// `no_route_without_identity: N routes, M public, K public_write, all
	// accounted`. It is computed, never authored.
	RouteLaw string
	// Modules maps a module name to its registration (M19). Every parsed file
	// contributes one module; duplicates are E_COLLISION.
	Modules map[string]*Module
	// DeclModules maps a top-level declaration name to the module that owns
	// it. It is the provenance side of the one shared dictionary: the name is
	// looked up globally, and this table says which module must be used to
	// reach it from another explicit module.
	DeclModules map[string]string
	// auditGrants is the human-owned `.belay-audit` grant set (M22), threaded
	// into every per-file check so a `foreign trusted` without a grant is
	// E_FOREIGN.
	auditGrants map[string]string
	// auditBinaryPins maps a foreign name to the executable SHA-256 the human
	// pinned (M37). It is optional; the harness enforces it at exec time and
	// records when a grant is declaration-only.
	auditBinaryPins       map[string]string
	allowUnauditedTrusted bool
	grantTokens           []GrantToken
	// auditHint explains a refused sibling grant on an E_FOREIGN diagnostic.
	auditHint string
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

// AuditBinaryPins returns the optional per-foreign executable SHA-256 pins from
// the human grant (M37). The returned map is a copy; an empty result means no
// binary was pinned and the run preamble says so loudly.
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

// LoadProject parses and checks N files as one project in the default world
// (`demo`, the gym's profile).
func LoadProject(sources []Source) *Project {
	return LoadProjectInWorld(sources, "demo")
}

// ProjectOptions carries project-wide check settings. The audited-foreigns gate
// (M22, trust-rooted M30) resolves `.belay-audit` from the canonical root above
// the sources unless explicit AuditGrants are supplied.
type ProjectOptions struct {
	// AuditDir is the directory containing `.belay-audit` for the legacy
	// explicit lookup. AuditAnchor supersedes it for command-line callers.
	AuditDir string
	// AuditAnchor is the source path used to resolve the canonical grant root
	// UPWARD to the repo root (M30). A grant in the source's own directory is
	// refused as agent-writable territory unless AllowUnauditedTrusted is set.
	// Empty means no automatic lookup (tests supply AuditGrants directly).
	AuditAnchor string
	// AuditGrants overrides the file lookup (tests, embedded callers). A nil
	// map still loads from AuditAnchor/AuditDir.
	AuditGrants map[string]string
	// AuditBinaryPins is the optional per-foreign executable SHA-256 pin
	// (M37). It is only meaningful with AuditGrants; the resolved-file path
	// fills it from the `binary_sha256` field automatically.
	AuditBinaryPins map[string]string
	// AllowUnauditedTrusted is the deliberate escape for `foreign trusted`
	// without a grant; it also permits a sibling (agent-writable) grant file.
	AllowUnauditedTrusted bool
	// GrantTokens are the valid per-run BELAY_GRANTS tokens (M42 b3). They
	// satisfy audited-foreign needs for this run without a `.belay-audit`
	// hash; the standing file remains the pinned tier.
	GrantTokens []GrantToken
}

// LoadProjectInWorld loads a project targeting one capability world (M18b).
func LoadProjectInWorld(sources []Source, world string) *Project {
	return LoadProjectInWorldWithOptions(sources, world, ProjectOptions{})
}

// LoadProjectWithOptions loads a project in the default world with explicit
// options (the audited-foreigns gate).
func LoadProjectWithOptions(sources []Source, opts ProjectOptions) *Project {
	return LoadProjectInWorldWithOptions(sources, "demo", opts)
}

// LoadProjectInWorldWithOptions loads a project targeting one capability world
// with explicit options. Parsing failures are per-file errors; files that
// parsed still participate in the shared symbol table. The returned project
// always carries per-file diagnostics, even when the whole load failed.
func LoadProjectInWorldWithOptions(sources []Source, world string, opts ProjectOptions) *Project {
	if world == "" {
		world = "demo"
	}
	grants := opts.AuditGrants
	binaryPins := opts.AuditBinaryPins
	var auditDiags belayerr.List
	auditHint := ""
	if grants == nil {
		switch {
		case opts.AuditAnchor != "":
			// M30: one canonical, upward-resolved root for every subcommand.
			cfg := ResolveAuditConfig(opts.AuditAnchor, opts.AllowUnauditedTrusted)
			grants = cfg.Grants
			binaryPins = cfg.BinaryPins
			auditDiags = cfg.Diagnostics
			auditHint = cfg.RefusalHint()
		default:
			grants = LoadAuditGrants(opts.AuditDir)
		}
	}
	p := &Project{
		Funcs:                 make(map[string]*ProjectFunction),
		Foreign:               make(map[string]*syntax.ForeignDecl),
		Summary:               &ProjectSummary{},
		Modules:               make(map[string]*Module),
		DeclModules:           make(map[string]string),
		World:                 world,
		auditGrants:           grants,
		auditBinaryPins:       binaryPins,
		allowUnauditedTrusted: opts.AllowUnauditedTrusted,
		grantTokens:           opts.GrantTokens,
		auditHint:             auditHint,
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
	// M19: register every file's module before any body checking, so a
	// qualified reference resolves through the project's module table.
	p.registerModules()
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
	// M23: composite verb declarations are project-wide name candidates. A
	// file may cite a composite declared in the registry file, so the shared
	// set is threaded into every per-file check.
	projectVerbs := make(map[string]bool)
	projectVerbParams := make(map[string][]string)
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for name, params := range collectVerbParams(pf.AST.Decls) {
			projectVerbParams[name] = params
		}
		for _, d := range pf.AST.Decls {
			if v, ok := d.(*syntax.VerbDecl); ok {
				projectVerbs[v.Name] = true
			}
		}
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
	roles := make(map[string]bool)
	scopes := make(map[string]*ScopeInfo)
	var rowsSchema *RowsSchema
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		mergeTypes(types, collectTypes(pf.AST.Decls))
		// M36a: roles are a project-wide nominal namespace, like types.
		mergeRoles(roles, collectRoles(pf.AST.Decls))
		// M36b: scopes are project-wide too; the role -> scope map is derived
		// from the shared table.
		mergeScopes(scopes, collectScopes(pf.AST.Decls))
		// IT-3 phase 2: the optional rows schema is project-wide too. When
		// several files declare one, the lexicographically smallest name wins
		// deterministically (collectRowsSchema already does this per file).
		rowsSchema = mergeRowsSchema(rowsSchema, collectRowsSchema(pf.AST.Decls))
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
			Roles:       roles,
			Scopes:      scopes,
			Rows:        rowsSchema,
			Module:      p.moduleContext(pf),
			Verbs:       projectVerbs,
			VerbParams:  projectVerbParams,
			// M22 audited-foreigns gate.
			AuditedForeigns:       p.auditGrants,
			AllowUnauditedTrusted: p.allowUnauditedTrusted,
			GrantTokens:           p.grantTokens,
			AuditHint:             p.auditHint,
		})
		pf.Errors = append(pf.Errors, pf.Result.Errors...)
		pf.decls = collectDecls(pf.Src, pf.AST)
	}
	// M30: a duplicate human grant line is an ambiguity in the trust root
	// itself, not a per-body defect. Report it once, on the first file.
	if len(auditDiags) > 0 && len(p.Files) > 0 {
		p.Files[0].Errors = append(p.Files[0].Errors, auditDiags...)
	}

	p.checkNames()
	// Registration diagnostics for the shared authority table are reported once,
	// on the declaration's own file, so a project check never repeats them per
	// file.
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

// projectRouteLaw renders the derived blanket law over every parsed project
// file.
func projectRouteLaw(files []*ProjectFile) string {
	asts := make([]*syntax.File, 0, len(files))
	for _, pf := range files {
		if pf.AST != nil {
			asts = append(asts, pf.AST)
		}
	}
	return RouteLaw(asts...)
}

// registerModules builds the M19 module table. Each parsed file contributes one
// module: its explicit header name, or an implicit legacy module named by the
// file's basename that exposes everything. Duplicate module names are
// E_COLLISION; an unknown `use` is E_UNMATCHED_WORD; an expose-list entry that
// names no exposable declaration is E_UNMATCHED_WORD.
func (p *Project) registerModules() {
	// First pass: reserve names so duplicate detection and use resolution see
	// the whole project regardless of file order.
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		m := &Module{
			Name:      implicitModuleName(pf.Name),
			File:      pf,
			Items:     moduleItems(pf.AST.Decls),
			Explicit:  pf.AST.Module != nil,
			exposeSet: make(map[string]bool),
		}
		line, col := 1, 1
		if pf.AST.Module != nil {
			m.Name = pf.AST.Module.Name
			m.Exposes = append([]string(nil), pf.AST.Module.Exposes...)
			line, col = pf.AST.Module.Line, pf.AST.Module.Col
			for _, item := range m.Exposes {
				m.exposeSet[item] = true
			}
		}
		pf.Module = m
		if first, ok := p.Modules[m.Name]; ok {
			pf.Errors = append(pf.Errors, belayerr.ModuleCollision(
				line, col, m.Name, pf.Name, first.File.Name, first.moduleLine(), first.moduleCol()))
			continue
		}
		p.Modules[m.Name] = m
		// The shared dictionary keeps one entry per name; this table records
		// the module that owns it (provenance, not a second namespace).
		for name := range m.Items {
			if _, exists := p.DeclModules[name]; !exists {
				p.DeclModules[name] = m.Name
			}
		}
	}

	// Second pass: validate expose lists and resolve imports now that every
	// module name is known.
	for _, pf := range p.Files {
		if pf.AST == nil || pf.Module == nil {
			continue
		}
		m := pf.Module
		if m.Explicit {
			p.validateExposes(pf, m)
		}
		pf.Imports = make(map[string]*Module)
		for _, u := range pf.AST.Uses {
			imported, ok := p.Modules[u.Name]
			if !ok {
				pf.Errors = append(pf.Errors, belayerr.UnknownModule(
					u.Line, u.Col, u.Name, p.moduleNames()))
				continue
			}
			qual := u.Name
			if u.Alias != "" {
				qual = u.Alias
			}
			pf.Imports[qual] = imported
		}
	}
}

// validateExposes checks that every explicit expose-list entry names a
// declaration of an exposable kind in the same file.
func (p *Project) validateExposes(pf *ProjectFile, m *Module) {
	candidates := m.ExposableItems()
	for _, item := range m.Exposes {
		kind, ok := m.Items[item]
		if !ok {
			pf.Errors = append(pf.Errors, belayerr.UnknownExpose(
				m.moduleLine(), m.moduleCol(), m.Name, item, candidates))
			continue
		}
		switch kind {
		case "fn", "type", "enum":
		default:
			pf.Errors = append(pf.Errors, belayerr.NonExposableExpose(
				m.moduleLine(), m.moduleCol(), m.Name, item, kind))
		}
	}
}

// moduleContext builds the checker's per-file module view: its own module, its
// imports, and the shared provenance table.
func (p *Project) moduleContext(pf *ProjectFile) *ModuleContext {
	if pf == nil || pf.Module == nil {
		return nil
	}
	return &ModuleContext{
		Current:     pf.Module.Name,
		Explicit:    pf.Module.Explicit,
		Imports:     pf.Imports,
		Modules:     p.Modules,
		DeclModules: p.DeclModules,
	}
}

// moduleNames returns every module name sorted, for did-you-mean candidates.
func (p *Project) moduleNames() []string {
	names := make([]string, 0, len(p.Modules))
	for name := range p.Modules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// implicitModuleName derives the namespace of a file without a module header:
// the basename without `.belay`. A display name with no such shape (stdin, a
// test label) is used as-is; only a real file name participates in the idiom.
func implicitModuleName(display string) string {
	base := filepath.Base(display)
	if strings.HasSuffix(base, ".belay") {
		return strings.TrimSuffix(base, ".belay")
	}
	return base
}

// moduleItems indexes a file's top-level names by declaration kind. It is the
// module's item table: the expose list may name only fn, type, and enum, but
// every kind is recorded so a qualified reference can explain why a route,
// foreign, law, verb, world, interface, or capability is not exposed.
func moduleItems(decls []syntax.Decl) map[string]string {
	items := make(map[string]string)
	add := func(name, kind string) {
		if name == "" {
			return
		}
		if _, exists := items[name]; !exists {
			items[name] = kind
		}
	}
	for _, d := range decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			add(x.Name, "fn")
		case *syntax.RouteDecl:
			add(syntax.EffectiveRouteName(x), "route")
		case *syntax.ForeignDecl:
			add(x.Name, "foreign")
		case *syntax.VerbDecl:
			add(x.Name, "verb")
		case *syntax.LawDecl:
			add(x.Name, "law")
		case *syntax.ScopeDecl:
			add(x.Name, "scope")
		case *syntax.TypeDecl:
			add(x.Name, "type")
		case *syntax.EnumDecl:
			add(x.Name, "enum")
		case *syntax.InterfaceDecl:
			add(x.Name, "interface")
		case *syntax.CapabilityDecl:
			add(x.Name, "capability")
		case *syntax.WorldDecl:
			add(x.Name, "world")
		}
	}
	return items
}

// moduleLine returns the module header's line, or 1 for an implicit module.
func (m *Module) moduleLine() int {
	if m != nil && m.File != nil && m.File.AST != nil && m.File.AST.Module != nil {
		return m.File.AST.Module.Line
	}
	return 1
}

// moduleCol returns the module header name's column, or 1 for an implicit
// module.
func (m *Module) moduleCol() int {
	if m != nil && m.File != nil && m.File.AST != nil && m.File.AST.Module != nil {
		return m.File.AST.Module.Col
	}
	return 1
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
		file string
		kind string
		site syntax.DeclSite
	}
	seen := make(map[string]first)
	// M36a: roles and scopes share one concept but are two declarations, so a
	// role and a scope MAY share a name while two roles or two scopes may not.
	// identitySeen is keyed by kind+name for that duplicate rule; the generic
	// `seen` map still catches a role/scope colliding with a fn, type, etc.
	identitySeen := make(map[string]first)
	report := func(pf *ProjectFile, d declInfo, prev first) {
		pf.Errors = append(pf.Errors, belayerr.NameCollision(
			d.site.Line, d.site.Col, d.name, d.kind,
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
				identitySeen[key] = first{file: pf.Name, kind: d.kind, site: d.site}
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
				// M19: a qualified callee resolves through its recorded bare
				// target (or, as a fallback, this file's imports) so the
				// resolved name in summaries stays the declared dictionary
				// entry. The Call keeps the qualified spelling for provenance.
				bare, resolved := p.resolveCallTarget(pf, call)
				if resolved {
					if target, ok := p.Funcs[bare]; ok {
						rc.Kind = CalleeFunction
						rc.Target = bare
						rc.TargetFile = target.File.Name
						p.checkCapabilityArgs(pf, d.fn, summary, call, target, &rc)
						p.Summary.Calls = append(p.Summary.Calls, rc)
						continue
					}
				}
				if foreign, ok := p.Foreign[call.Callee]; ok {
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

// resolveCallTarget reduces a recorded call to its shared-dictionary name. An
// unqualified call is already bare. A qualified call uses the checker's
// recorded Target; the import table is the fallback for a summary built without
// it. ok is false when the qualifier does not name an imported (or own) module
// exposing the item, in which case the call stays external (the checker has
// already reported E_PRIVATE/E_UNMATCHED_WORD).
func (p *Project) resolveCallTarget(pf *ProjectFile, call Call) (string, bool) {
	if call.Target != "" {
		return call.Target, true
	}
	bare := call.Callee
	head, rest, hasDot := strings.Cut(bare, ".")
	if !hasDot {
		return bare, true
	}
	if rest == "" || strings.Contains(rest, ".") || pf == nil {
		return bare, false
	}
	mod := pf.Imports[head]
	if mod == nil && pf.Module != nil && pf.Module.Name == head {
		mod = pf.Module
	}
	if mod == nil {
		return bare, false
	}
	// Inside its own module every item is file-visible (M19 visibility is
	// cross-module only); another module sees the expose list.
	if !mod.ExposesItem(rest) && !(pf.Module != nil && pf.Module.Name == mod.Name) {
		return bare, false
	}
	return rest, true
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
				vcs = append(vcs, env.callVCs(d.fn.Body, summary.Calls, callees, methods)...)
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
		// IT-2: the counted loop's derived `at_most` bound travels to the
		// proof door as a contract claim with its check-time verdict.
		res.Claims = appendLoopBoundClaims(res.Claims, pf.Result.Summary, pf.Name)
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
		for _, iface := range p.Auth.closureNames(head) {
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
