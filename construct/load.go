package construct

import (
	"bytes"
	"sort"
	"strings"

	"github.com/belay-lang/belay/builtins"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// canonicalOrder returns the final source set in the construct's one canonical
// order: sorted by display name, tie-broken by exact bytes and then by pack
// provenance. Every door funnels its files through Construct, and pack
// admission appends pack sources after the consumer sources, so this is the
// single choke point over the *merged* set. Sorting here makes the program, its
// diagnostics, and its emitted C a function of the file set, never of the
// authored argument order (MF-3, D-MF-9). The caller's slice is copied, never
// mutated.
func canonicalOrder(sources []Source) []Source {
	ordered := make([]Source, len(sources))
	copy(ordered, sources)
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if c := bytes.Compare(a.Src, b.Src); c != 0 {
			return c < 0
		}
		if a.Pack != b.Pack {
			return a.Pack < b.Pack
		}
		return a.PackName < b.PackName
	})
	return ordered
}

// Construct parses and resolves N sources into one neutral program. It performs
// no semantic judgment: no summaries, no claims, no obligations, no diagnostics
// beyond whether the program resolves.
func Construct(sources []Source, world string) *Program {
	if world == "" {
		world = "demo"
	}
	sources = canonicalOrder(sources)
	p := &Program{
		Modules:     make(map[string]*Module),
		PackModules: make(map[string][]*Module),
		DeclModules: make(map[string]string),
		Funcs:       make(map[string]*Function),
		Foreign:     make(map[string]*syntax.ForeignDecl),
		Runloops:    make([]*Runloop, 0),
		Signatures:  make(map[string]*FuncSignature),
		ForeignSigs: make(map[string]ForeignSig),
		Partitions:  make(map[string]*Partition),
		Types:       make(map[string]*TypeDeclInfo),
		Roles:       make(map[string]bool),
		Scopes:      make(map[string]*ScopeInfo),
		RowsSchemas: make(map[string]*RowsSchema),
		Verbs:       make(map[string]bool),
		VerbParams:  make(map[string][]string),
		World:       world,
	}

	// Pass 1: parse every file.
	for _, src := range sources {
		f := &File{Name: src.Name, Src: src.Src, Pack: src.Pack, PackName: src.PackName}
		ast, err := syntax.Parse(src.Name, src.Src)
		if err != nil {
			if e, ok := err.(*belayerr.Err); ok {
				f.Errors = append(f.Errors, e)
			} else {
				f.Errors = append(f.Errors, belayerr.Parse(1, 1, err.Error()))
			}
		} else {
			f.AST = ast
			f.Decls = len(ast.Decls)
		}
		p.Files = append(p.Files, f)
	}

	p.registerModules()

	// The project-wide foreign table.
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			if fd, ok := d.(*syntax.ForeignDecl); ok {
				if _, exists := p.Foreign[fd.Name]; !exists {
					p.Foreign[fd.Name] = fd
				}
			}
		}
	}
	for name, fd := range p.Foreign {
		p.ForeignSigs[name] = ForeignSigOf(fd)
	}

	// Verb parameter names are project-wide and consumer-first, first-wins: a
	// pack may declare a verb of the same name (its own vocabulary), but the
	// consumer's declaration owns the named-argument contract for that
	// citation. canonicalOrder sorts by display name, and a pack file's display
	// name (`<owner/ident>/<file>`) may sort before a consumer path, so ordering
	// alone does not put the consumer first. Iterate the consumer sources, then
	// the admitted pack sources, and keep the first declaration seen (P8-S2-6).
	for _, consumer := range []bool{true, false} {
		for _, f := range p.Files {
			if f.AST == nil || (f.Pack == "") != consumer {
				continue
			}
			for name, params := range CollectVerbParams(f.AST.Decls) {
				if _, ok := p.VerbParams[name]; !ok {
					p.VerbParams[name] = params
				}
			}
		}
	}

	// Signatures, verbs, partitions, and the declaration tables are all
	// project-wide. File order is deterministic; the first declaration wins.
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		for name, sig := range BuildSignatures(f.Src, f.AST) {
			if _, exists := p.Signatures[name]; !exists {
				p.Signatures[name] = sig
			}
		}
		for _, d := range f.AST.Decls {
			if v, ok := d.(*syntax.VerbDecl); ok {
				p.Verbs[v.Name] = true
			}
		}
		for name, part := range CollectPartitions(f.AST.Decls) {
			if _, exists := p.Partitions[name]; !exists {
				p.Partitions[name] = part
			}
		}
		MergeTypes(p.Types, CollectTypes(f.AST.Decls))
		MergeRoles(p.Roles, CollectRoles(f.AST.Decls))
		MergeScopes(p.Scopes, CollectScopes(f.AST.Decls))
		MergeRowsSchemas(p.RowsSchemas, CollectRowsSchemas(f.AST.Decls))
	}

	// Authority and worlds are project-wide too.
	p.Auth = NewAuthorityTable()
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		MergeAuthority(p.Auth, AuthorityFor(f.AST.Decls, syntax.DeclSites(f.Src)))
	}
	p.Worlds = NewWorldTable()
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		MergeWorlds(p.Worlds, WorldsFor(f.AST.Decls, syntax.DeclSites(f.Src)))
	}

	p.indexDeclarations()
	p.checkPackLawScope()
	p.checkPackWorlds()
	return p
}

func (p *Program) registerModules() {
	// First pass: reserve names so duplicate detection and use resolution see
	// the whole project regardless of file order.
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		m := &Module{
			Name:      ImplicitModuleName(f.Name),
			File:      f,
			Items:     ModuleItems(f.AST.Decls),
			exposeSet: make(map[string]bool),
		}
		m.AnnotatePack(f.Pack, f.PackName)
		line, col := 1, 1
		if f.AST.Module != nil {
			m.Name = f.AST.Module.Name
			m.Exposes = append([]string(nil), f.AST.Module.Exposes...)
			line, col = f.AST.Module.Line, f.AST.Module.Col
			for _, item := range m.Exposes {
				m.exposeSet[item] = true
			}
		} else {
			// The legacy implicit module is removed. The recovery module
			// completes the diagnostic picture but exposes nothing.
			f.Errors = append(f.Errors, MissingModuleError(f.Name, m.Name))
		}
		f.Module = m
		if first, ok := p.Modules[m.Name]; ok {
			// A module collision has two provenances. When either side came
			// from a pack, name both with their `pack@version (module, file)`
			// identity: the reader must be able to tell a pack-carried module
			// from a consumer file without following two paths (PK-3).
			if m.PackRef() != "" || first.PackRef() != "" {
				f.Errors = append(f.Errors, belayerr.PackCollision(
					line, col, m.Name, "module", f.Name, first.File.Name, first.Line(), first.Col(),
					m.PackRef(), m.Name, first.PackRef(), first.Name))
			} else {
				f.Errors = append(f.Errors, belayerr.ModuleCollision(
					line, col, m.Name, f.Name, first.File.Name, first.Line(), first.Col()))
			}
			continue
		}
		p.Modules[m.Name] = m
		for name := range m.Items {
			if _, exists := p.DeclModules[name]; !exists {
				p.DeclModules[name] = m.Name
			}
		}
	}

	// Group the admitted modules by pack once every module name is reserved.
	// A pack is a unit of modules, so PackModules is the set a pack alias
	// resolves against. A module whose name collided above is not registered
	// and so is not grouped: resolution must see exactly the shared dictionary.
	for _, f := range p.Files {
		if f.Module == nil || f.PackName == "" {
			continue
		}
		if p.Modules[f.Module.Name] != f.Module {
			continue
		}
		p.PackModules[f.PackName] = append(p.PackModules[f.PackName], f.Module)
	}

	// Second pass: validate expose lists and resolve imports.
	for _, f := range p.Files {
		if f.AST == nil || f.Module == nil {
			continue
		}
		m := f.Module
		if f.AST.Module != nil {
			p.validateExposes(f, m)
		}
		f.Imports = make(map[string]*Module)
		f.PackImports = make(map[string]string)
		for _, u := range f.AST.Uses {
			imported, ok := p.Modules[u.Name]
			if !ok {
				f.Errors = append(f.Errors, belayerr.UnknownModule(u.Line, u.Col, u.Name, p.moduleNames()))
				continue
			}
			// A module carried by an admitted pack is behind the pack door.
			// Ordinary `use` must not populate the import table: the alias
			// (`use pack ... as ALIAS`, then `ALIAS.item`) is the only legal
			// citation, so the binding is refused here (P8-S2-1).
			if imported.PackRef() != "" {
				f.Errors = append(f.Errors, belayerr.PackModuleImported(
					u.Line, u.Col, imported.Name, imported.PackRef()))
				continue
			}
			qual := u.Name
			if u.Alias != "" {
				qual = u.Alias
			}
			f.Imports[qual] = imported
		}
		// A pack alias is a citation door only for a pack that admission put
		// in PackModules. An unpinned or refused pack leaves no modules, so
		// its alias does not enter the qualifier namespace.
		//
		// Alias namespaces are per file (the ratified model): two admitted
		// packs may carry an alias that coincides with another admitted pack's
		// module name. They live in distinct tables (PackImports vs Modules),
		// so a coincidence creates no runtime collision.
		for _, u := range f.AST.UsePacks {
			if _, ok := p.PackModules[u.Name]; !ok {
				continue
			}
			f.PackImports[u.Alias] = u.Name
		}
	}
}

func (p *Program) validateExposes(f *File, m *Module) {
	candidates := m.ExposableItems()
	for _, item := range m.Exposes {
		kind, ok := m.Items[item]
		if !ok {
			f.Errors = append(f.Errors, belayerr.UnknownExpose(m.Line(), m.Col(), m.Name, item, candidates))
			continue
		}
		switch kind {
		case "fn", "type", "enum":
		default:
			f.Errors = append(f.Errors, belayerr.NonExposableExpose(m.Line(), m.Col(), m.Name, item, kind))
		}
	}
}

func (p *Program) moduleNames() []string {
	names := make([]string, 0, len(p.Modules))
	for name := range p.Modules {
		names = append(names, name)
	}
	sortStrings(names)
	return names
}

// indexDeclarations fills the neutral function table and parses every body once
// at its real source position. The first declaration of a name wins: duplicate
// top-level items resolve to the first declaration in the canonical file order
// (P8-S3-1) and are dropped here. The construct makes no collision judgment;
// the checker owns E_COLLISION and reports it once, not once per table.
func (p *Program) indexDeclarations() {
	for _, f := range p.Files {
		if f.AST == nil {
			continue
		}
		blocks := syntax.BlockSites(f.Src)
		bi := 0
		declSites := syntax.DeclSites(f.Src)
		di := 0
		for _, d := range f.AST.Decls {
			var site syntax.DeclSite
			if di < len(declSites) {
				site = declSites[di]
			}
			di++
			switch x := d.(type) {
			case *syntax.FnDecl:
				bs, ok := takeBlock(blocks, &bi)
				fn := &Function{
					Name:       x.Name,
					Kind:       "fn",
					File:       f,
					Module:     f.Module,
					Decl:       d,
					TypeParams: x.TypeParams,
					Params:     x.Params,
					Return:     x.Return,
					Contracts:  x.Contracts,
					Line:       site.Line,
					Col:        site.Col,
				}
				if ok {
					fn.BodyLine, fn.BodyCol = bs.Line, bs.Col
					if body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col); err == nil {
						fn.Body = body
					}
				}
				fn.Fn = &FnLike{
					Name:       x.Name,
					Kind:       "fn",
					TypeParams: x.TypeParams,
					Params:     x.Params,
					Contracts:  x.Contracts,
					Body:       fn.Body,
					Line:       site.Line,
					Col:        site.Col,
				}
				if _, exists := p.Funcs[x.Name]; !exists {
					p.Funcs[x.Name] = fn
				}
			case *syntax.RouteDecl:
				bs, ok := takeBlock(blocks, &bi)
				name := syntax.EffectiveRouteName(x)
				rt := &Route{
					Name:        name,
					Method:      x.Method,
					Path:        x.Path,
					Alias:       x.Alias,
					HasAlias:    x.HasAlias,
					Public:      x.Public,
					PublicWrite: x.PublicWrite,
					File:        f,
					Module:      f.Module,
					BodyType:    x.BodyType,
					Return:      x.Return,
					Contracts:   x.Contracts,
					Line:        site.Line,
					Col:         site.Col,
				}
				if ok {
					rt.BodyLine, rt.BodyCol = bs.Line, bs.Col
					if body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col); err == nil {
						rt.Body = body
					}
				}
				p.Routes = append(p.Routes, rt)
				fn := &Function{
					Name:      name,
					Kind:      "route",
					File:      f,
					Module:    f.Module,
					Decl:      d,
					Params:    x.Params,
					Return:    x.Return,
					Contracts: x.Contracts,
					Body:      rt.Body,
					Line:      site.Line,
					Col:       site.Col,
					BodyLine:  rt.BodyLine,
					BodyCol:   rt.BodyCol,
				}
				fn.Fn = &FnLike{
					Name:      name,
					Kind:      "route",
					Params:    x.Params,
					Contracts: x.Contracts,
					Body:      rt.Body,
					Line:      site.Line,
					Col:       site.Col,
				}
				if _, exists := p.Funcs[name]; !exists {
					p.Funcs[name] = fn
				}
			case *syntax.RunloopDecl:
				// IT5-1b: a runloop is construct-visible but not callable. Its
				// arms block is captured as a declaration body by the lexer, so
				// BlockSites already skips it; calling takeBlock here would
				// desynchronize every later fn/route body, so do not consume a
				// block. The declaration joins Program.Runloops in declaration
				// order with its module and keyword provenance.
				p.Runloops = append(p.Runloops, &Runloop{
					Name:   x.Name,
					File:   f,
					Module: f.Module,
					Decl:   x,
					Line:   site.Line,
					Col:    site.Col,
				})
			}
		}
	}
}

// checkPackLawScope enforces the citation boundary for laws a pack ships. A
// law is universally quantified over the merged construct: it may cite every
// verb and declaration the consumer and the admitted packs contribute, plus
// the builtin method vocabulary. It may not invent names the merged union does
// not declare, because such a law quantifies over nothing the program can
// honour. Only pack-carried laws are checked here; consumer laws keep the
// checker's existing judgment.
func (p *Program) checkPackLawScope() {
	universe := p.lawUniverse()
	types := p.lawTypeUniverse()
	for _, f := range p.Files {
		if f.AST == nil || f.Pack == "" {
			continue
		}
		sites := syntax.DeclSites(f.Src)
		for i, d := range f.AST.Decls {
			law, ok := d.(*syntax.LawDecl)
			if !ok {
				continue
			}
			line, col := 1, 1
			if i < len(sites) {
				line, col = sites[i].Line, sites[i].Col
			}
			for _, q := range law.For {
				p.checkLawQuantifier(f, types, law.Name, line, col, q.Type)
			}
			for _, claim := range law.Claims {
				p.walkLawClaim(f, universe, law.Name, line, col, claim)
			}
		}
	}
}

// lawTypeUniverse is the set of unapplied type heads a pack law may quantify
// over: language primitives and wrappers, the reserved Base types, every
// declared struct/enum, and the project's interfaces and capability heads.
// It mirrors the checker's signature-type rule so a quantifier that names
// nothing is refused at the construct boundary (P8-S2-5).
func (p *Program) lawTypeUniverse() map[string]bool {
	known := make(map[string]bool, len(p.Types)+len(syntax.BaseTypeNames())+12)
	for _, name := range []string{"Int", "String", "Bool", "Atom", "Unit", "List", "Map", "Tainted", "Validated", "Secret"} {
		known[name] = true
	}
	for _, name := range syntax.BaseTypeNames() {
		known[name] = true
	}
	for name := range p.Types {
		known[name] = true
	}
	if p.Auth != nil {
		for name := range p.Auth.Ifaces {
			known[name] = true
		}
		for name := range p.Auth.Caps {
			known[name] = true
		}
	}
	return known
}

// checkLawQuantifier applies the two-tier type rule to one `for id: Type`
// binding. An unapplied unknown head is refused: the law would quantify over
// nothing the merged program can honour. An applied head is an opaque type
// scheme, so the walk does not descend into its arguments and
// `Route<StudentData>` stays valid. A union walks each alternative.
func (p *Program) checkLawQuantifier(f *File, known map[string]bool, law string, line, col int, t *syntax.Type) {
	if t == nil {
		return
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			p.checkLawQuantifier(f, known, law, line, col, alt)
		}
		return
	}
	if t.Kind != syntax.TypeName || t.Name == "" || len(t.Args) > 0 {
		return
	}
	if known[t.Name] {
		return
	}
	f.Errors = append(f.Errors, belayerr.PackLawTypeScope(line, col, law, t.Name, f.Pack))
}

// lawUniverse is the set of bare names a pack law may cite: every declared
// verb, every module-owned declaration, and every builtin method name. Dotted
// callees are refused by the walker: a receiver method is not vocabulary a
// universally quantified law may cite.
func (p *Program) lawUniverse() map[string]bool {
	universe := make(map[string]bool, len(p.Verbs)+len(p.DeclModules))
	for name := range p.Verbs {
		universe[name] = true
	}
	for name := range p.DeclModules {
		universe[name] = true
	}
	return universe
}

// walkLawClaim descends the claim grammar (CallExpr/BinaryExpr/NegExpr/NotExpr)
// and reports each callee a pack law may not cite. A dotted callee is a member
// call on a receiver, which is not vocabulary the merged union contains: it is
// refused rather than silently skipped, so a law cannot smuggle a claim past
// the scope check. A bare callee must be a declared verb/declaration or a
// builtin method name. Args are claims too, so a nested `f(g(x))` is visited in
// source order.
func (p *Program) walkLawClaim(f *File, universe map[string]bool, law string, line, col int, e syntax.Expr) {
	switch x := e.(type) {
	case *syntax.CallExpr:
		if strings.Contains(x.Callee, ".") {
			f.Errors = append(f.Errors, belayerr.PackLawMemberCall(line, col, law, x.Callee, f.Pack))
		} else if !universe[x.Callee] && !builtins.IsMethodName(x.Callee) {
			f.Errors = append(f.Errors, belayerr.PackLawScope(line, col, law, x.Callee, f.Pack))
		}
		for _, arg := range x.Args {
			p.walkLawClaim(f, universe, law, line, col, arg)
		}
	case *syntax.BinaryExpr:
		p.walkLawClaim(f, universe, law, line, col, x.Left)
		p.walkLawClaim(f, universe, law, line, col, x.Right)
	case *syntax.NegExpr:
		p.walkLawClaim(f, universe, law, line, col, x.Operand)
	case *syntax.NotExpr:
		p.walkLawClaim(f, universe, law, line, col, x.Operand)
	}
}

// checkPackWorlds refuses a `world` declaration carried by a pack. Worlds are
// consumer-owned capability profiles (D-P-4): a pack describes behavior, the
// consumer chooses the deployment. The refusal is structural and does not
// merge the world into the consumer's table.
func (p *Program) checkPackWorlds() {
	for _, f := range p.Files {
		if f.AST == nil || f.Pack == "" {
			continue
		}
		sites := syntax.DeclSites(f.Src)
		for i, d := range f.AST.Decls {
			w, ok := d.(*syntax.WorldDecl)
			if !ok {
				continue
			}
			line, col := 1, 1
			if i < len(sites) {
				line, col = sites[i].Line, sites[i].Col
			}
			f.Errors = append(f.Errors, belayerr.WorldDeclaredInPack(line, col, w.Name, f.Pack))
		}
	}
}

// takeBlock returns the next body block, mirroring the parser's declaration
// order. A declaration without a block consumes none.
func takeBlock(blocks []syntax.BlockSite, i *int) (syntax.BlockSite, bool) {
	if *i >= len(blocks) {
		return syntax.BlockSite{}, false
	}
	b := blocks[*i]
	*i++
	return b, true
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
