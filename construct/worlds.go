package construct

import (
	"sort"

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
	FSRoots []syntax.FSRoot
	// Secrets are the world's declared secret names (SE-1): the values the
	// human provisions for this deployment, and the only names a body may
	// cite as secret.
	Secrets   []syntax.SecretDecl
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
	info := &WorldInfo{Name: d.Name, Deployment: d.Deployment, FSRoots: append([]syntax.FSRoot(nil), d.FSRoots...), Secrets: append([]syntax.SecretDecl(nil), d.Secrets...), Line: line, Col: col}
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

// NewWorldTable returns a table containing the Base worlds.
func NewWorldTable() *WorldTable { return newWorldTable() }

// WorldsFor indexes Base plus one file's world declarations.
func WorldsFor(decls []syntax.Decl, sites []syntax.DeclSite) *WorldTable {
	return worldsFor(decls, sites)
}

// MergeWorlds adds every world dst does not already define.
func MergeWorlds(dst, other *WorldTable) { mergeWorlds(dst, other) }
