package construct

import (
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Construct parses and resolves N sources into one neutral program. It performs
// no semantic judgment: no summaries, no claims, no obligations, no diagnostics
// beyond whether the program resolves.
func Construct(sources []Source, world string) *Program {
	if world == "" {
		world = "demo"
	}
	p := &Program{
		Modules:     make(map[string]*Module),
		DeclModules: make(map[string]string),
		Funcs:       make(map[string]*Function),
		Foreign:     make(map[string]*syntax.ForeignDecl),
		Signatures:  make(map[string]*FuncSignature),
		ForeignSigs: make(map[string]ForeignSig),
		Partitions:  make(map[string]*Partition),
		Types:       make(map[string]*TypeDeclInfo),
		Roles:       make(map[string]bool),
		Scopes:      make(map[string]*ScopeInfo),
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
		for name, params := range CollectVerbParams(f.AST.Decls) {
			p.VerbParams[name] = params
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
		p.Rows = MergeRowsSchema(p.Rows, CollectRowsSchema(f.AST.Decls))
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
			f.Errors = append(f.Errors, belayerr.ModuleCollision(
				line, col, m.Name, f.Name, first.File.Name, first.Line(), first.Col()))
			continue
		}
		p.Modules[m.Name] = m
		for name := range m.Items {
			if _, exists := p.DeclModules[name]; !exists {
				p.DeclModules[name] = m.Name
			}
		}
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
		for _, u := range f.AST.Uses {
			imported, ok := p.Modules[u.Name]
			if !ok {
				f.Errors = append(f.Errors, belayerr.UnknownModule(u.Line, u.Col, u.Name, p.moduleNames()))
				continue
			}
			qual := u.Name
			if u.Alias != "" {
				qual = u.Alias
			}
			f.Imports[qual] = imported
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
// at its real source position. The first declaration of a name wins.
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
			}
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
