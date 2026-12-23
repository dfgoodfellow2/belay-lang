package interp

import (
	"sort"
	"strings"

	"github.com/belay-lang/belay/construct"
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
	// RowsSchemas is the project's `rows NAME { ... }` table (IT-3 phase 2,
	// pluralized by storage-generalization I2), keyed by the declared name,
	// carried so the interpreter can validate a Row-literal construction
	// against the declared field set at run time (fail-closed defense in
	// depth behind the checker). A construction resolves BY NAME.
	RowsSchemas map[string]*construct.RowsSchema
	// Runloops is the interpreter's view of every declared runloop (IT5-2b),
	// in declaration order. The declaration is the source of every field.
	Runloops []*RunloopInfo
	// RoleKinds is the role -> declared-kind map (tenancy RFC ruling Q2, I2):
	// the program-derived binding built from the declared ScopeDecls' `kind`
	// clauses. scopeFromPrincipal reads it FIRST; the legacy name-derived
	// mapping (gym.go's legacyRoleKind) applies only when no kind is declared.
	// A program that declares no kinds carries an empty map, which is exactly
	// the pre-I2 behavior.
	RoleKinds map[string]string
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
	// NetConfig maps a net capability head to its declared transport config
	// (max_response_bytes, connect/total timeouts). Absent for non-net heads.
	NetConfig map[string]NetConfig

	// FSRoots is the selected world's declared real-fs roots (M28b), as
	// written in the declaration. ResolveFSRoots turns them into absolute,
	// symlink-resolved, content-checked paths when the run starts; the gym
	// stores those and confines every real-fs verb to them.
	FSRoots []syntax.FSRoot

	// Secrets is the selected world's declared secret-name list (SE-1). It is
	// the runtime's resolution set for `secrets.NAME` and the door's
	// admission list: a name the store cannot provision refuses the run
	// before a body executes.
	Secrets []syntax.SecretDecl

	// Module is the program's one module name for a single-file program; it is
	// informational. Qualifiers holds every module qualifier the program binds:
	// every module name and every import alias any file declares. A qualified
	// reference (`users.balance_of(...)`) resolves through this set against the
	// project-wide tables, so self-qualification and cross-file qualification
	// are the same mechanism.
	Module     string
	Qualifiers map[string]bool
}

// Load is a single-source adapter over the CONSTRUCT layer: a one-file program
// is a project of one. It exists for callers that already hold a parsed file
// (the backend's test adapters); the door's path is LoadProgram.
func Load(src []byte, f *syntax.File) (*Program, *belayerr.Err) {
	return LoadInWorld(src, f, "demo")
}

// LoadInWorld is the single-source adapter targeting one capability world
// (M18b). The neutral construct decides what the program contains; the runtime
// only lowers it.
func LoadInWorld(src []byte, f *syntax.File, world string) (*Program, *belayerr.Err) {
	if world == "" {
		world = "demo"
	}
	name := "test.belay"
	if f != nil && f.Module != nil {
		name = f.Module.Name + ".belay"
	}
	return LoadProgram(construct.Construct([]construct.Source{{Name: name, Src: src}}, world))
}

// LoadProgram builds the runtime tables from the neutral resolved program. Every
// declaration comes from the construct, so the interpreter sees exactly what the
// checker sees: cross-file functions, types, routes, foreigns, worlds, and
// qualifiers are project-wide. The runtime resolves no name; it looks up the
// construct's tables.
func LoadProgram(cp *construct.Program) (*Program, *belayerr.Err) {
	if cp == nil {
		return nil, belayerr.Parse(1, 1, "no program to load")
	}
	world := cp.World
	if world == "" {
		world = "demo"
	}
	decls := projectDecls(cp)
	p := &Program{
		Fns:         make(map[string]*Func),
		Foreigns:    make(map[string]*syntax.ForeignDecl, len(cp.Foreign)),
		Types:       buildTypeInfo(decls),
		RowsSchemas: cp.RowsSchemas,
		RoleKinds:   roleKindsFromScopes(cp.Scopes),
		Bodies:      buildBodySchemas(decls),
		Runloops:    buildRunloops(cp),
		World:       world,
	}
	for name, fd := range cp.Foreign {
		p.Foreigns[name] = fd
	}
	p.Capabilities, p.Kinds, p.Methods, p.NetConfig = buildWorldTables(decls, world)
	p.FSRoots = worldFSRoots(decls, world)
	p.Secrets = worldSecrets(decls, world)
	// Every declared runloop owns one live inbox bounded by its declared
	// capacity. The serve harness and a LoopHandle `send` share this queue;
	// the gym fold path never reads it, so replay is unaffected.
	for _, rl := range p.Runloops {
		if rl != nil {
			rl.InboxQueue = NewLoopInbox(rl.Capacity)
		}
	}

	// M19: a module qualifier names a project module. Record every module name
	// and every import alias any file binds, so a qualified reference to a
	// declaration in another module resolves exactly as the checker resolved
	// it. A bare name is unaffected: the environment is consulted first.
	p.Qualifiers = make(map[string]bool, len(cp.Modules))
	for name := range cp.Modules {
		p.Qualifiers[name] = true
	}
	for _, f := range cp.Files {
		for qual := range f.Imports {
			p.Qualifiers[qual] = true
		}
	}

	seen := make(map[string]bool, len(cp.Funcs))
	for _, f := range cp.Files {
		if f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			switch x := d.(type) {
			case *syntax.FnDecl:
				cf := cp.Funcs[x.Name]
				if cf == nil || cf.File != f {
					continue
				}
				fn, err := runtimeFunc(cf)
				if err != nil {
					return nil, err
				}
				if !seen[x.Name] {
					p.Order = append(p.Order, fn)
					seen[x.Name] = true
				}
				p.Fns[x.Name] = fn
			case *syntax.RouteDecl:
				name := syntax.EffectiveRouteName(x)
				cf := cp.Funcs[name]
				if cf == nil || cf.File != f {
					continue
				}
				rt := projectRoute(cp, f, name)
				if rt == nil {
					continue
				}
				// A route is a function viewed from the HTTP altitude. Preserve
				// its checked body with real positions, exactly as a fn body,
				// so `belay run --route` executes through the same machinery.
				params := cf.Params
				if rt.BodyType != nil {
					// T-1: the decoded JSON body binds as a synthetic parameter
					// so the route body reads it like any other value.
					params = append(append([]syntax.Param(nil), cf.Params...),
						syntax.Param{Name: "body", Type: rt.BodyType})
				}
				rline, rcol := rt.BodyLine, rt.BodyCol
				if rline == 0 {
					rline, rcol = rt.Line, rt.Col
				}
				p.Routes = append(p.Routes, &Route{
					Method:    rt.Method,
					Path:      rt.Path,
					BodyType:  rt.BodyType,
					Contracts: rt.Contracts,
					Fn: &Func{
						Name:   name,
						Params: params,
						Return: rt.Return,
						Body:   rt.Body,
						Line:   rline,
						Col:    rcol,
					},
				})
			}
		}
	}
	// A runloop's declared invariant names an ordinary fn. Resolve it after the
	// function table exists: buildRunloops runs before the lowering loop, so it
	// can carry the declaration's text but not the resolved fn. The checker
	// has already validated the name and `fn(state) -> Bool`; a loop that
	// declares no invariant keeps a nil field and pays no runtime evaluation.
	for _, rl := range p.Runloops {
		if rl != nil && rl.Decl != nil && rl.Decl.Invariant != "" {
			rl.InvariantFn = p.Fns[rl.Decl.Invariant]
		}
	}
	// TP-2: a runloop's `ensures` names a declared law. Resolve it from the
	// project-wide declaration set so the run door and the pin verb evaluate
	// the same claim object the checker resolved.
	laws := make(map[string]*syntax.LawDecl)
	for _, d := range decls {
		if law, ok := d.(*syntax.LawDecl); ok && law != nil {
			laws[law.Name] = law
		}
	}
	for _, rl := range p.Runloops {
		if rl != nil && rl.Decl != nil && rl.Decl.Ensures != "" {
			rl.EnsuresLaw = laws[rl.Decl.Ensures]
		}
	}
	return p, nil
}

// projectDecls flattens every parsed file's declarations in load order. The
// project tables (types, bodies, worlds, authority) are built from it.
func projectDecls(cp *construct.Program) []syntax.Decl {
	var out []syntax.Decl
	for _, f := range cp.Files {
		if f.AST != nil {
			out = append(out, f.AST.Decls...)
		}
	}
	return out
}

// projectRoute finds the construct route named name declared in f.
func projectRoute(cp *construct.Program, f *construct.File, name string) *construct.Route {
	for _, rt := range cp.Routes {
		if rt.File == f && rt.Name == name {
			return rt
		}
	}
	return nil
}

// runtimeFunc lowers one construct function into its runtime view. A body the
// parser could not recover is refused here rather than executed as an empty
// function.
func runtimeFunc(cf *construct.Function) (*Func, *belayerr.Err) {
	if cf.Body == nil {
		return nil, belayerr.Parse(cf.Line, cf.Col, "function `"+cf.Name+"` has no parseable body")
	}
	line, col := cf.BodyLine, cf.BodyCol
	if line == 0 {
		line, col = cf.Line, cf.Col
	}
	return &Func{
		Name:       cf.Name,
		TypeParams: cf.TypeParams,
		Params:     cf.Params,
		Return:     cf.Return,
		Body:       cf.Body,
		Line:       line,
		Col:        col,
	}, nil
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

// IsSelfQualifier reports whether name is a module qualifier in this program:
// a module name or an import alias. The name is historical; the runtime no
// longer distinguishes a self-qualifier from a cross-file one, because the
// tables are project-wide.
func (p *Program) IsSelfQualifier(name string) bool {
	return p != nil && p.Qualifiers[name]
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
	"Net":      "net",
	"Print":    "print",
	"Random":   "random",
	"Spawn":    "spawn",
	"Time":     "time",
}

// buildWorldTables derives the runtime capability tables from the declarations:
// which capabilities the world provides, the interface set of each, the method
// names those interfaces require, and the gym family each authority resolves to.
func buildWorldTables(decls []syntax.Decl, world string) (caps map[string][]string, kinds map[string]string, methods map[string][]string, netCfg map[string]NetConfig) {
	caps = make(map[string][]string)
	kinds = make(map[string]string)
	methods = make(map[string][]string)
	netCfg = make(map[string]NetConfig)
	for _, d := range decls {
		if x, ok := d.(*syntax.CapabilityDecl); ok && x.MaxResponseBytes > 0 {
			netCfg[x.Name] = NetConfig{
				MaxBytes:  x.MaxResponseBytes,
				ConnectMS: x.ConnectTimeoutMS,
				TotalMS:   x.TotalTimeoutMS,
			}
		}
	}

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
	return caps, kinds, methods, netCfg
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

// worldSecrets returns the declared secrets of the selected world (SE-1). A
// project declaration is authoritative for a name; Base worlds ship no
// secrets today, but the fallback keeps a future Base profile with secrets
// honest. The list is the runtime's whole truth about which names a body may
// cite: it is exactly the set the checker resolved, never a superset.
func worldSecrets(decls []syntax.Decl, world string) []syntax.SecretDecl {
	for _, d := range decls {
		w, ok := d.(*syntax.WorldDecl)
		if !ok || w.Name != world {
			continue
		}
		return append([]syntax.SecretDecl(nil), w.Secrets...)
	}
	for _, w := range syntax.BaseWorlds() {
		if w.Name == world {
			return append([]syntax.SecretDecl(nil), w.Secrets...)
		}
	}
	return nil
}

// secretNames returns the program's declared secret names, sorted, for
// diagnostics that list candidates in a deterministic order.
func (p *Program) secretNames() []string {
	names := make([]string, 0, len(p.Secrets))
	for _, d := range p.Secrets {
		names = append(names, d.Name)
	}
	sort.Strings(names)
	return names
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
