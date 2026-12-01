package interp

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Func is one runnable function: its signature, its body as a positioned
// statement/expression tree, and its declaration position for diagnostics.
type Func struct {
	Name       string
	TypeParams []syntax.TypeParam // M20: non-empty for a generic fn
	Params     []syntax.Param
	Return     *syntax.Type
	Body       *syntax.Body
	Line, Col  int
}

// Route is one addressable route: its HTTP coordinate and the checked function
// body it expands to. A route body is a fn body, so execution reuses the same
// binder and invoke path as RunEntry. The dispatch table is built from the
// checker's own derivation (syntax.RouteEntries), so a route cannot run unless
// it was checked and enumerated (D-DISPATCH).
type Route struct {
	Method string
	Path   string
	Fn     *Func
	// BodyType is the nominal JSON body schema the route binds (T-1). nil means
	// a form route. The synthetic `body` parameter is the last entry of Fn.Params
	// when this is non-nil.
	BodyType *syntax.Type
	// Contracts are the route's declared `requires`/`ensures` lines (T-3). A
	// `requires` is a check-time assumption, not a proven claim: the prover
	// emits no VC for it (there is nothing to refute). The runtime re-reads the
	// narrow `requires at_most(N, subject)` shape as a fail-closed client-input
	// guard (see enforceRouteBounds), resolving a symbolic cap against the
	// concrete request values. Carrying them here keeps the declaration the one
	// source of the page bound, instead of duplicating a cap in the adapter.
	Contracts []syntax.Contract
}

// Label renders the route's HTTP coordinate for diagnostics and the preamble.
func (r *Route) Label() string {
	if r == nil {
		return ""
	}
	return r.Method + " " + r.Path
}

// Program is a file prepared for interpretation: runnable functions plus the
// declared foreign names, so a call can be refused with the M5 hint instead of
// an unknown-symbol error.
type Program struct {
	Fns      map[string]*Func
	Order    []*Func // declaration order, for deterministic entry selection
	Routes   []*Route
	Foreigns map[string]*syntax.ForeignDecl
	Types    map[string]*TypeInfo
	// Bodies index the nominal `body` request schemas (T-1). The binder walks a
	// declared schema by name; the transport never invents a shape.
	Bodies map[string]*syntax.BodyDecl
	// FieldObligations is the checker's set of required runtime field-claim
	// checks. A statically proven claim has no entry, so no guard is inserted
	// for it.
	FieldObligations map[string]bool

	// World is the capability profile this program targets (M18b). The gym
	// implements the `demo` world; a project-declared world is check-time only
	// until a runtime backs it.
	World string
	// Capabilities maps each capability head provided by World to the
	// interface set provided there (a narrowing of the head's declared set).
	// It is the declared table that replaces the name-based dispatch.
	Capabilities map[string][]string
	// Kinds maps an authority name (a capability head or an interface) to the
	// gym family that implements it in World, derived from the declared
	// interface sets. An absent entry means no declared family; the name-based
	// fallback applies only then.
	Kinds map[string]string
	// Methods maps an authority name to the method names its declared
	// interfaces require. The gym enforces a world's narrowed set with it.
	Methods map[string][]string

	// FSRoots is the selected world's declared real-fs roots (M28b), as
	// written in the declaration. ResolveFSRoots turns them into absolute,
	// symlink-resolved, content-checked paths when the run starts; the gym
	// stores those and confines every real-fs verb to them.
	FSRoots []syntax.FSRoot

	// Module is this file's explicit module name (M19). Qualifiers holds the
	// names that resolve to this file: the module name itself and any
	// self-import alias. They let a module file that self-qualifies a call
	// (`users.balance_of(...)`) resolve. True cross-file runtime resolution is
	// out of scope: the interpreter runs one file, and the checker owns the
	// project-wide module table.
	Module     string
	Qualifiers map[string]bool
}

// Load re-parses every function body from src at its real source position.
// The AST stores position-free bodies for formatting equality; the interpreter
// wants the positions, so it re-lexes the captured block exactly as the
// checker does. A body that fails to parse is returned as E_PARSE: `belay run`
// should have rejected it before interpretation, but the interpreter refuses
// to guess.
func Load(src []byte, f *syntax.File) (*Program, *belayerr.Err) {
	return LoadInWorld(src, f, "demo")
}

// LoadInWorld loads a program targeting one capability world (M18b). The gym
// implements `demo`; the tables still describe a project-declared world
// honestly, so a caller can refuse an unimplemented world with a precise
// diagnostic instead of guessing.
func LoadInWorld(src []byte, f *syntax.File, world string) (*Program, *belayerr.Err) {
	if world == "" {
		world = "demo"
	}
	p := &Program{
		Fns:      make(map[string]*Func),
		Foreigns: make(map[string]*syntax.ForeignDecl),
		Types:    buildTypeInfo(f.Decls),
		Bodies:   buildBodySchemas(f.Decls),
		World:    world,
	}
	p.Capabilities, p.Kinds, p.Methods = buildWorldTables(f.Decls, world)
	p.FSRoots = worldFSRoots(f.Decls, world)
	// M19: a module file may qualify a reference to its own items. Record the
	// name and any self-import alias; a call through them resolves to the
	// same-file function. Cross-file runtime resolution does not exist because
	// the interpreter loads exactly one file.
	if f.Module != nil {
		p.Module = f.Module.Name
		p.Qualifiers = map[string]bool{p.Module: true}
		for _, u := range f.Uses {
			if u.Name != p.Module {
				continue
			}
			qual := u.Name
			if u.Alias != "" {
				qual = u.Alias
			}
			p.Qualifiers[qual] = true
		}
	}
	blocks := syntax.BlockSites(src)
	bi := 0
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			bs, ok := takeBlock(blocks, &bi)
			if !ok {
				continue
			}
			body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
			if err != nil {
				return nil, err
			}
			fn := &Func{
				Name:       x.Name,
				TypeParams: x.TypeParams,
				Params:     x.Params,
				Return:     x.Return,
				Body:       body,
				Line:       bs.Line,
				Col:        bs.Col,
			}
			if _, seen := p.Fns[x.Name]; !seen {
				p.Order = append(p.Order, fn)
			}
			p.Fns[x.Name] = fn
		case *syntax.RouteDecl:
			// A route is a function viewed from the HTTP altitude. Preserve
			// its checked body with real positions, exactly as a fn body, so
			// `belay run --route` executes through the same machinery.
			bs, ok := takeBlock(blocks, &bi)
			if !ok {
				continue
			}
			body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
			if err != nil {
				return nil, err
			}
			params := x.Params
			if x.BodyType != nil {
				// T-1: the decoded JSON body binds as a synthetic parameter so
				// the route body reads it like any other value. It is appended
				// last; bindRouteArgs recognizes it by name and the declared
				// schema, never by request text.
				params = append(append([]syntax.Param(nil), x.Params...),
					syntax.Param{Name: "body", Type: x.BodyType})
			}
			p.Routes = append(p.Routes, &Route{
				Method:    x.Method,
				Path:      x.Path,
				BodyType:  x.BodyType,
				Contracts: x.Contracts,
				Fn: &Func{
					Name:   syntax.EffectiveRouteName(x),
					Params: params,
					Return: x.Return,
					Body:   body,
					Line:   bs.Line,
					Col:    bs.Col,
				},
			})
		case *syntax.ForeignDecl:
			p.Foreigns[x.Name] = x
		}
	}
	return p, nil
}

// Entry selects the run's entry point: the function named `main`, or the sole
// function in the file when there is no `main`. Anything else is E_NO_MAIN:
// picking one of several functions would be a guess.
func (p *Program) Entry() (*Func, *belayerr.Err) {
	if fn, ok := p.Fns["main"]; ok {
		return fn, nil
	}
	if len(p.Order) == 1 {
		return p.Order[0], nil
	}
	if len(p.Order) == 0 && len(p.Routes) > 0 {
		return nil, belayerr.NoMainRoute(1, 1, p.RouteNames())
	}
	names := make([]string, len(p.Order))
	for i, fn := range p.Order {
		names[i] = fn.Name
	}
	sort.Strings(names)
	return nil, belayerr.NoMain(1, 1, names)
}

// FunctionNames returns the runnable function names sorted, for diagnostics.
func (p *Program) FunctionNames() []string {
	names := make([]string, len(p.Order))
	for i, fn := range p.Order {
		names[i] = fn.Name
	}
	sort.Strings(names)
	return names
}

// Route finds the declared route at method+path. Matching is exact against the
// declared path pattern (parameters are supplied by name, not substituted into
// the path), and the method is case-insensitive. A miss returns nil; callers
// turn that into the route-law refusal.
func (p *Program) Route(method, path string) *Route {
	for _, r := range p.Routes {
		if strings.EqualFold(r.Method, method) && r.Path == path {
			return r
		}
	}
	return nil
}

// RouteNames returns every declared route as `METHOD /path`, sorted, for the
// dispatch-accounting preamble and for a mismatch diagnostic.
func (p *Program) RouteNames() []string {
	names := make([]string, len(p.Routes))
	for i, r := range p.Routes {
		names[i] = r.Label()
	}
	sort.Strings(names)
	return names
}

// IsSelfQualifier reports whether name is this file's module name (or a
// self-import alias). It is the runtime's one-file view of M19 qualification.
func (p *Program) IsSelfQualifier(name string) bool {
	return p != nil && p.Qualifiers[name]
}

func takeBlock(blocks []syntax.BlockSite, i *int) (syntax.BlockSite, bool) {
	if *i >= len(blocks) {
		return syntax.BlockSite{}, false
	}
	bs := blocks[*i]
	(*i)++
	return bs, true
}

// interfaceKinds maps a Base interface to the gym family that implements it.
// The mapping is data, not a name scan: a capability's family comes from the
// interfaces it declares, so dispatch follows the declared tables (M18b).
var interfaceKinds = map[string]string{
	"ArenaFactory": "arena",
	"Audit":        "audit",
	"ChanClose":    "chan",
	"ChanMake":     "chan",
	"ChanRecv":     "chan",
	"ChanSend":     "chan",
	"Clock":        "clock",
	"DbRead":       "db",
	"DbWrite":      "db",
	"FsRead":       "fs",
	"FsWrite":      "fs",
	// M36a: the identity family. The declaration surface lands in batch 2;
	// the seeded runtime (login/logout/current) lands in batch 3, so the stub
	// below reports the gap honestly rather than binding a missing capability.
	"Identity": "identity",
	"NetSend":  "net",
	"Print":    "print",
	"Random":   "random",
	"Spawn":    "spawn",
	"Time":     "time",
}

// buildWorldTables derives the runtime capability tables from the declarations:
// which capabilities the world provides, the interface set of each, the method
// names those interfaces require, and the gym family each authority resolves to.
func buildWorldTables(decls []syntax.Decl, world string) (caps map[string][]string, kinds map[string]string, methods map[string][]string) {
	caps = make(map[string][]string)
	kinds = make(map[string]string)
	methods = make(map[string][]string)

	// Interface declarations: Base first, then the project's own. Extends is
	// resolved below so a project interface can inherit a Base family.
	ifaces := make(map[string]*syntax.InterfaceDecl)
	for _, d := range syntax.BaseInterfaces() {
		ifaces[d.Name] = d
	}
	for _, d := range decls {
		if x, ok := d.(*syntax.InterfaceDecl); ok {
			if _, exists := ifaces[x.Name]; !exists {
				ifaces[x.Name] = x
			}
		}
	}
	var methodNames func(string, map[string]bool) []string
	methodNames = func(name string, seen map[string]bool) []string {
		if seen[name] {
			return nil
		}
		seen[name] = true
		info := ifaces[name]
		if info == nil {
			return nil
		}
		out := make([]string, 0, len(info.Methods))
		for _, m := range info.Methods {
			out = append(out, m.Name)
		}
		for _, e := range info.Extends {
			out = append(out, methodNames(e, seen)...)
		}
		return out
	}
	var kindOfIface func(string, map[string]bool) string
	kindOfIface = func(name string, seen map[string]bool) string {
		if seen[name] {
			return ""
		}
		seen[name] = true
		if k := interfaceKinds[name]; k != "" {
			return k
		}
		info := ifaces[name]
		if info == nil {
			return ""
		}
		for _, e := range info.Extends {
			if k := kindOfIface(e, seen); k != "" {
				return k
			}
		}
		return ""
	}

	for name := range ifaces {
		methods[name] = dedupe(methodNames(name, make(map[string]bool)))
		if k := kindOfIface(name, make(map[string]bool)); k != "" {
			kinds[name] = k
		}
	}

	// The world's provided capabilities: Base world first, then project worlds
	// with the same name (a project may refine the profile).
	for _, d := range syntax.BaseWorlds() {
		if d.Name != world {
			continue
		}
		for _, c := range d.Capabilities {
			caps[c.Name] = append([]string(nil), c.Interfaces...)
		}
	}
	for _, d := range decls {
		w, ok := d.(*syntax.WorldDecl)
		if !ok || w.Name != world {
			continue
		}
		for _, c := range w.Capabilities {
			caps[c.Name] = append([]string(nil), c.Interfaces...)
		}
	}

	for head, set := range caps {
		kind := ""
		ambiguous := false
		var required []string
		for _, iface := range set {
			required = append(required, methods[iface]...)
			if k := kindOfIface(iface, make(map[string]bool)); k != "" {
				if kind == "" {
					kind = k
				} else if kind != k {
					ambiguous = true
				}
			}
		}
		methods[head] = dedupe(required)
		if kind != "" && !ambiguous {
			kinds[head] = kind
		}
		// M36b: the db family's scoped verbs are structural, not declared by
		// the Base interfaces. A world that narrows to DbRead still gets them,
		// because they are the only row surface app code can use.
		if kinds[head] == "db" {
			methods[head] = dedupe(append(methods[head], dbScopedVerbs...))
		}
	}
	return caps, kinds, methods
}

// worldFSRoots returns the declared fs roots of the selected world (M28b). A
// project declaration is authoritative for a name; Base worlds ship no roots
// today, but the fallback keeps a future Base profile with roots honest.
func worldFSRoots(decls []syntax.Decl, world string) []syntax.FSRoot {
	for _, d := range decls {
		w, ok := d.(*syntax.WorldDecl)
		if !ok || w.Name != world {
			continue
		}
		return append([]syntax.FSRoot(nil), w.FSRoots...)
	}
	for _, w := range syntax.BaseWorlds() {
		if w.Name == world {
			return append([]syntax.FSRoot(nil), w.FSRoots...)
		}
	}
	return nil
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// principalRole extracts the declared role from a `Principal<Role>` type. A
// union takes its first Principal alternative, matching the checker's
// "identity enters at a parameter" rule. A bare Principal (already E_TYPE at
// check time) has no role and reports false.
func principalRole(t *syntax.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if role, ok := principalRole(alt); ok {
				return role, true
			}
		}
		return "", false
	}
	if t.Kind != syntax.TypeName || t.Name != "Principal" || len(t.Args) == 0 {
		return "", false
	}
	role := t.Args[0]
	if role.Kind != syntax.TypeName {
		return "", false
	}
	return role.Name, true
}

// PrincipalRole is the exported form of principalRole for the build gate.
func PrincipalRole(t *syntax.Type) (string, bool) { return principalRole(t) }

// CapabilityKind resolves a parameter type to its gym family through the
// program's declared tables. It is the M18b replacement for the name scan: an
// interface-typed parameter (`db: DbRead`) resolves to the family of the
// capability that provides it. Only an undeclared `*Capability` head falls back
// to the name-based mapping, honestly.
func AuthorityHead(t *syntax.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if h, ok := AuthorityHead(alt); ok {
				return h, true
			}
		}
		return "", false
	}
	if t.Kind == syntax.TypeName {
		return t.Name, true
	}
	return "", false
}

func (p *Program) CapabilityKind(t *syntax.Type) (kind string, ok bool) {
	head, ok := AuthorityHead(t)
	if !ok {
		return "", false
	}
	if k, found := p.Kinds[head]; found && k != "" {
		return k, true
	}
	// M26: a Base-declared head keeps its shipped family; an undeclared
	// capability head has no declared family and grants no runtime authority.
	if syntax.IsBaseCapability(head) || syntax.IsBaseInterface(head) {
		return capabilityKind(head), true
	}
	return "", false
}
