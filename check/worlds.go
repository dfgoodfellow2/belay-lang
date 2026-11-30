package check

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// WorldCapabilityInfo is one capability a world provides: the head and the
// interface set that is actually available there (a narrowing of the head's
// declared set is the point of a world).
type WorldCapabilityInfo struct {
	Name       string
	Interfaces []string
	Line, Col  int
}

// WorldInfo is the checker's view of one named capability profile.
type WorldInfo struct {
	Name string
	// Deployment is the operator-owned data tier declared by the world
	// (`local` | `ci` | `shared`). Empty means undeclared, which the doors
	// treat as the local gym default (TR-5).
	Deployment   string
	Capabilities []WorldCapabilityInfo
	// FSRoots are the world's declared filesystem roots (M28b). The request
	// artifact (M42) derives a `--fs-real` grant request from a world that
	// declares at least one root and a program that uses the fs capability.
	FSRoots   []syntax.FSRoot
	Line, Col int
}

// WorldTable is the project-wide registry of capability worlds. Base ships the
// `demo` world; a project declares production worlds (for example `apsis`).
type WorldTable struct {
	Worlds map[string]*WorldInfo
}

// newWorldTable returns a table containing the Base worlds. Base entries carry
// no position (Line 0), which is how declaration diagnostics skip them.
func newWorldTable() *WorldTable {
	t := &WorldTable{Worlds: make(map[string]*WorldInfo)}
	for _, d := range syntax.BaseWorlds() {
		t.Worlds[d.Name] = worldInfoOf(d, 0, 0)
	}
	return t
}

// worldsFor indexes Base plus one file's world declarations. The first
// declaration of a name wins; duplicates are reported by the namespace pass.
func worldsFor(decls []syntax.Decl, sites []syntax.DeclSite) *WorldTable {
	t := newWorldTable()
	for i, d := range decls {
		x, ok := d.(*syntax.WorldDecl)
		if !ok {
			continue
		}
		if _, exists := t.Worlds[x.Name]; exists {
			continue
		}
		var site syntax.DeclSite
		if i < len(sites) {
			site = sites[i]
		}
		t.Worlds[x.Name] = worldInfoOf(x, site.Line, site.Col)
	}
	return t
}

// mergeWorlds adds every world dst does not already define.
func mergeWorlds(dst, other *WorldTable) {
	for name, info := range other.Worlds {
		if _, exists := dst.Worlds[name]; !exists {
			dst.Worlds[name] = info
		}
	}
}

func worldInfoOf(d *syntax.WorldDecl, line, col int) *WorldInfo {
	info := &WorldInfo{Name: d.Name, Deployment: d.Deployment, FSRoots: append([]syntax.FSRoot(nil), d.FSRoots...), Line: line, Col: col}
	for _, c := range d.Capabilities {
		info.Capabilities = append(info.Capabilities, WorldCapabilityInfo{
			Name:       c.Name,
			Interfaces: append([]string(nil), c.Interfaces...),
			Line:       line,
			Col:        col,
		})
	}
	return info
}

// Names returns the declared world names, sorted.
func (w *WorldTable) Names() []string {
	out := make([]string, 0, len(w.Worlds))
	for name := range w.Worlds {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Get returns the named world.
func (w *WorldTable) Get(name string) (*WorldInfo, bool) {
	info, ok := w.Worlds[name]
	return info, ok
}

// Provided returns the capability heads a world provides, sorted.
func (w *WorldTable) Provided(name string) []string {
	info, ok := w.Worlds[name]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(info.Capabilities))
	for _, c := range info.Capabilities {
		out = append(out, c.Name)
	}
	sort.Strings(out)
	return out
}

// ProvidedSet returns the interface set a world provides for one capability
// head.
func (w *WorldTable) ProvidedSet(name, head string) ([]string, bool) {
	info, ok := w.Worlds[name]
	if !ok {
		return nil, false
	}
	for _, c := range info.Capabilities {
		if c.Name == head {
			return append([]string(nil), c.Interfaces...), true
		}
	}
	return nil, false
}

// InterfaceSet returns the union of the closures of every interface a world
// provides, sorted. An interface-typed parameter is satisfied when its closure
// is a subset of this set.
func (w *WorldTable) InterfaceSet(name string, auth *AuthorityTable) []string {
	info, ok := w.Worlds[name]
	if !ok {
		return nil
	}
	set := make(map[string]bool)
	for _, c := range info.Capabilities {
		for _, iface := range c.Interfaces {
			for _, n := range auth.ClosureOf(iface) {
				set[n] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// checkWorldDecls reports world declaration defects, in source order: a
// capability the world provides must already be declared, its interfaces must
// exist, and the provided set may only NARROW the capability's declared
// authority (a world cannot grant authority the type denies).
func (p *Project) checkWorldDecls() {
	if p == nil || p.Worlds == nil || p.Auth == nil {
		return
	}
	var worlds []*WorldInfo
	for _, info := range p.Worlds.Worlds {
		if info.Line > 0 {
			worlds = append(worlds, info)
		}
	}
	sort.SliceStable(worlds, func(i, j int) bool {
		if worlds[i].Line != worlds[j].Line {
			return worlds[i].Line < worlds[j].Line
		}
		return worlds[i].Col < worlds[j].Col
	})
	for _, info := range worlds {
		pf := p.fileAtPosition(info.Line, info.Col)
		if pf == nil {
			continue
		}
		// TR-5: the world is the operator-owned deployment profile, so its
		// declared data tier is validated here. An unknown value is a
		// declaration defect, never a silent local default.
		if info.Deployment != "" && !validDeploymentTier(info.Deployment) {
			pf.Errors = append(pf.Errors, belayerr.DeploymentUnknown(info.Line, info.Col, info.Deployment))
		}
		for _, c := range info.Capabilities {
			decl, ok := p.Auth.Caps[c.Name]
			if !ok {
				pf.Errors = append(pf.Errors, belayerr.WorldDefect(info.Line, info.Col,
					"world `"+info.Name+"` provides undeclared capability `"+c.Name+"`",
					"declare it first: `capability "+c.Name+": ...`",
					"a world is a profile of declared capabilities, not a new capability type"))
				continue
			}
			for _, iface := range c.Interfaces {
				if !p.Auth.IsInterface(iface) {
					pf.Errors = append(pf.Errors, belayerr.UnknownInterface(info.Line, info.Col, iface,
						"capability `"+c.Name+"` in world `"+info.Name+"`", p.Auth.InterfaceNames()))
				}
			}
			if len(missingNames(p.Auth.InterfaceNames(), c.Interfaces)) > 0 {
				// Unknown interfaces were reported above; widening would only
				// repeat the same names.
				continue
			}
			// Narrowing is structural, not nominal: a world entry provides a
			// SET of interfaces, and the set it really grants is the union of
			// the entries' closures. `DbRead` therefore narrows `DbWrite`
			// (DbRead is inside DbWrite's closure) even though the names
			// differ, matching the Go-style extends rule used everywhere else.
			provided := closureUnion(c.Interfaces, p.Auth)
			declared := closureUnion(decl.Interfaces, p.Auth)
			if widened := notProvided(provided, declared); len(widened) > 0 {
				pf.Errors = append(pf.Errors, belayerr.WorldDefect(info.Line, info.Col,
					"world `"+info.Name+"` widens capability `"+c.Name+"`",
					"declared authority: "+joinOr(decl.Interfaces, "(none)"),
					"widened interfaces: "+joinOr(widened, "(none)"),
					"a world may only narrow a capability's declared interface set"))
			}
		}
	}
}

// checkWorld enforces the selected world: every authority parameter of every fn
// and route must be provided by it. This is the structural form of the demo
// realm's rule — the signature asks for an interface; the world decides whether
// that authority exists in the deployment.
func (p *Project) checkWorld() {
	if p == nil || p.Worlds == nil || p.Auth == nil {
		return
	}
	world := p.World
	if world == "" {
		world = "demo"
	}
	if _, ok := p.Worlds.Get(world); !ok {
		for _, pf := range p.Files {
			if pf.AST == nil {
				continue
			}
			pf.Errors = append(pf.Errors, belayerr.WorldDefect(1, 1,
				"unknown world `"+world+"`",
				"declare it as `world "+world+" { capability ... }`",
				"or target a declared world: "+joinOr(p.Worlds.Names(), "(none)")))
		}
		return
	}
	provided := p.Worlds.Provided(world)
	ifaces := p.Worlds.InterfaceSet(world, p.Auth)

	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			for _, param := range d.fn.Params {
				typ := FromSyntax(param.Type)
				if !p.Auth.IsAuthority(typ) {
					continue
				}
				where := d.kind + " `" + d.name + "`"
				for _, alt := range splitUnion(typ.Text) {
					head, _ := splitTypeApp(alt)
					if p.Auth.IsCapability(head) {
						if !containsName(provided, head) {
							pf.Errors = append(pf.Errors, belayerr.WorldMissingCapability(
								d.site.Line, d.site.Col, world, where+" parameter `"+param.Name+"`", head, provided))
						}
						continue
					}
					if p.Auth.IsInterface(head) {
						missing := missingNames(ifaces, p.Auth.ClosureOf(head))
						if len(missing) > 0 {
							pf.Errors = append(pf.Errors, belayerr.WorldMissingCapability(
								d.site.Line, d.site.Col, world, where+" parameter `"+param.Name+"`", head, provided))
						}
						continue
					}
					// An undeclared `*Capability` head is the M2 legacy
					// boundary: there is no `capability` declaration for a
					// world to profile, so worlds do not govern it. It stays
					// honestly opaque and name-dispatched (M18a's rule),
					// preserving pre-world program semantics.
					continue
				}
			}
		}
	}
}

// checkIdentityWorld enforces the M36a world implication: if a route needs an
// identity (it declares a Principal, or it carries raw identity-bound
// authority), the selected world must provide a capability whose interface
// closure includes `Identity`. Otherwise the deployment has identity-required
// app code and no identity source — the exact Apsis no-auth hole, made loud at
// declaration time instead of at request time.
//
// A `public`/`public_write` route is intentionally anonymous and is not
// identity-required; R3 already rejects a public route that carries a bound
// capability.
func (p *Project) checkIdentityWorld() {
	if p == nil || p.Worlds == nil || p.Auth == nil {
		return
	}
	world := p.World
	if world == "" {
		world = "demo"
	}
	if _, ok := p.Worlds.Get(world); !ok {
		return // checkWorld owns the unknown-world diagnostic
	}
	ifaces := p.Worlds.InterfaceSet(world, p.Auth)
	providesIdentity := false
	for _, name := range ifaces {
		if name == "Identity" {
			providesIdentity = true
			break
		}
	}
	if providesIdentity {
		return
	}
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
			if r.Public || r.PublicWrite {
				continue
			}
			needs := HasPrincipal(r.Params)
			if !needs {
				for _, param := range r.Params {
					if bound, _ := p.Auth.RawBound(FromSyntax(param.Type)); bound {
						needs = true
						break
					}
				}
			}
			if !needs {
				continue
			}
			pf.Errors = append(pf.Errors, belayerr.WorldDefect(info.Line, info.Col,
				"world `"+world+"` has identity-required routes but provides no `IdentityCapability`",
				"add `capability IdentityCapability: Identity` to world `"+world+"`",
				"or mark the route `public` if it serves no per-user data",
				"the world is the deployment profile: identity must exist there before a route can require it"))
		}
	}
}

// checkWorldDeclCollisions reports duplicate or reserved world names. Worlds
// live in the reserved Base namespace because they are deployment profiles, and
// two declarations of one profile would be ambiguous.
func (p *Project) checkWorldDeclCollisions() {
	type first struct {
		file string
		site syntax.DeclSite
	}
	seen := make(map[string]first)
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.kind != "world" || d.name == "" {
				continue
			}
			if syntax.IsBaseWorld(d.name) {
				pf.Errors = append(pf.Errors, belayerr.ReservedName(d.site.Line, d.site.Col, d.name, "world"))
				continue
			}
			if prev, ok := seen[d.name]; ok {
				pf.Errors = append(pf.Errors, belayerr.NameCollision(
					d.site.Line, d.site.Col, d.name, "world", pf.Name, prev.file, prev.site.Line, prev.site.Col))
				continue
			}
			seen[d.name] = first{file: pf.Name, site: d.site}
		}
	}
}

// WorldCheck is the standalone world check used by `belay run`: it builds the
// authority and world tables from one file plus Base and reports the world
// errors for the selected world. The project check reports the same defects
// through checkWorld/checkWorldDecls.
func WorldCheck(src []byte, f *syntax.File, world string) belayerr.List {
	if f == nil {
		return nil
	}
	auth := authorityFor(f.Decls, syntax.DeclSites(src))
	worlds := worldsFor(f.Decls, syntax.DeclSites(src))
	p := &Project{
		Files:  []*ProjectFile{{Name: "<src>", Src: src, AST: f, decls: collectDecls(src, f)}},
		Auth:   auth,
		Worlds: worlds,
		World:  world,
	}
	p.checkWorldDecls()
	p.checkWorld()
	p.checkIdentityWorld()
	return p.Files[0].Errors
}

// closureUnion returns the sorted union of the interface closures of names.
// It is the set a capability entry actually grants, so narrowing compares
// grants (closures), never the literal spellings in the two declarations.
func closureUnion(names []string, auth *AuthorityTable) []string {
	set := make(map[string]bool)
	for _, name := range names {
		for _, n := range auth.ClosureOf(name) {
			set[n] = true
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// notProvided returns the interfaces in want that are absent from have, sorted.
func notProvided(want, have []string) []string {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[h] = true
	}
	var out []string
	for _, w := range want {
		if !set[w] {
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

// missingNames returns the names in want absent from have, sorted.
func missingNames(have, want []string) []string {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[h] = true
	}
	var out []string
	for _, w := range want {
		if !set[w] {
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

func containsName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// validDeploymentTier reports whether the declared world tier is one of the
// three operator tiers (TR-5). The checker keeps its own copy of the set so a
// world-declaration defect needs no key/provenance dependency.
func validDeploymentTier(tier string) bool {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "local", "ci", "shared":
		return true
	}
	return false
}

func joinOr(items []string, empty string) string {
	if len(items) == 0 {
		return empty
	}
	sort.Strings(items)
	out := ""
	for i, s := range items {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}
