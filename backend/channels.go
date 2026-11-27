package backend

import "github.com/belay-lang/belay/syntax"

// M27/M28a: the concurrency substrate is interpreter-only. The interpreter
// implements channels (a deterministic buffered FIFO and, from M28a, an
// unbuffered rendezvous) and the deterministic task scheduler; the C backend
// implements neither. Rather than emit C whose semantics differ from
// `belay run`, `belay build` refuses a program that mentions the substrate at
// all. This file is the boundary check: a walk over every declaration kind that
// can name a type, parameterized by the substrate head set.
//
// The check is deliberately name-and-shape based over the DECLARED surface. A
// channel or a task cannot be created without a capability parameter that
// provides the family, so that parameter's type appears in some signature and
// is found here. Body `let` annotations are the one place a bare `chan<T>` or
// `task` can appear without a signature mention; such an annotation cannot
// conjure a capability, so the signature walk still sees the authority that
// makes it reachable.

// channelHeads are the type heads the M27 channel substrate introduces: the
// `chan` constructor and the Base capability/interface vocabulary bound to the
// `chan` runtime family.
var channelHeads = map[string]bool{
	"chan":           true,
	"ChanCapability": true,
	"ChanMake":       true,
	"ChanSend":       true,
	"ChanRecv":       true,
	"ChanClose":      true,
}

// spawnHeads are the type heads the M28a task substrate introduces: the `task`
// handle, its `TaskStatus` lifecycle enum, and the Spawn capability/interface
// vocabulary bound to the `spawn` runtime family.
var spawnHeads = map[string]bool{
	"task":            true,
	"TaskStatus":      true,
	"Spawn":           true,
	"SpawnCapability": true,
}

// isSubstrateType reports whether t mentions a substrate head at any depth.
func isSubstrateType(t *syntax.Type, heads map[string]bool) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case syntax.TypeUnion:
		for _, alt := range t.Union {
			if isSubstrateType(alt, heads) {
				return true
			}
		}
	case syntax.TypeName:
		if heads[t.Name] {
			return true
		}
		for _, arg := range t.Args {
			if isSubstrateType(arg, heads) {
				return true
			}
		}
	}
	return false
}

func substrateParam(params []syntax.Param, heads map[string]bool) bool {
	for _, p := range params {
		if isSubstrateType(p.Type, heads) {
			return true
		}
	}
	return false
}

func substrateNames(names []string, heads map[string]bool) bool {
	for _, n := range names {
		if heads[n] {
			return true
		}
	}
	return false
}

// channelUse reports the first declaration that mentions the channel substrate,
// with a label for the diagnostic. It returns false for a channel-free program.
func channelUse(f *syntax.File) (string, bool) { return substrateUse(f, channelHeads) }

// spawnUse reports the first declaration that mentions the task substrate.
func spawnUse(f *syntax.File) (string, bool) { return substrateUse(f, spawnHeads) }

// fsRootUse reports the first world declaration that carries an fs_root
// (M28b), with a label for the diagnostic. A world with declared roots is a
// real-fs profile; the C runtime's fs is not root-confined, so emitting it
// would silently widen the program's authority.
func fsRootUse(f *syntax.File) (string, bool) {
	if f == nil {
		return "", false
	}
	for _, d := range f.Decls {
		if w, ok := d.(*syntax.WorldDecl); ok && len(w.FSRoots) > 0 {
			return "world `" + w.Name + "`", true
		}
	}
	return "", false
}

// substrateUse walks every declaration kind and reports the first use of a
// head in heads, with a human label naming the declaration.
func substrateUse(f *syntax.File, heads map[string]bool) (string, bool) {
	if f == nil {
		return "", false
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			if isSubstrateType(x.Return, heads) || substrateParam(x.Params, heads) || substrateTypeParams(x.TypeParams, heads) {
				return "fn `" + x.Name + "`", true
			}
		case *syntax.RouteDecl:
			if isSubstrateType(x.Return, heads) || substrateParam(x.Params, heads) {
				return "route `" + x.Method + " " + x.Path + "`", true
			}
		case *syntax.ForeignDecl:
			if isSubstrateType(x.Return, heads) || substrateParam(x.Params, heads) {
				return "foreign `" + x.Name + "`", true
			}
		case *syntax.VerbDecl:
			if substrateParam(x.Params, heads) || substrateTypeParams(x.TypeParams, heads) {
				return "verb `" + x.Name + "`", true
			}
		case *syntax.TypeDecl:
			for _, fld := range x.Fields {
				if isSubstrateType(fld.Type, heads) {
					return "type `" + x.Name + "` field `" + fld.Name + "`", true
				}
			}
		case *syntax.EnumDecl:
			for _, c := range x.Cases {
				if c.Payload != nil && isSubstrateType(c.Payload.Type, heads) {
					return "enum `" + x.Name + "` case `" + c.Name + "`", true
				}
			}
		case *syntax.InterfaceDecl:
			if heads[x.Name] || substrateNames(x.Extends, heads) {
				return "interface `" + x.Name + "`", true
			}
			for _, m := range x.Methods {
				if isSubstrateType(m.Return, heads) || substrateParam(m.Params, heads) {
					return "interface `" + x.Name + "` method `" + m.Name + "`", true
				}
			}
		case *syntax.ImplDecl:
			if heads[x.Interface] {
				return "impl `" + x.Interface + "`", true
			}
			for _, m := range x.Methods {
				if isSubstrateType(m.Return, heads) || substrateParam(m.Params, heads) {
					return "impl `" + x.Interface + "` method `" + m.Name + "`", true
				}
			}
		case *syntax.LawDecl:
			for _, q := range x.For {
				if isSubstrateType(q.Type, heads) {
					return "law `" + x.Name + "`", true
				}
			}
		case *syntax.ScopeDecl:
			if isSubstrateType(x.Param.Type, heads) {
				return "scope `" + x.Name + "`", true
			}
		case *syntax.CapabilityDecl:
			if heads[x.Name] || substrateNames(x.Interfaces, heads) {
				return "capability `" + x.Name + "`", true
			}
		case *syntax.WorldDecl:
			for _, c := range x.Capabilities {
				if heads[c.Name] || substrateNames(c.Interfaces, heads) {
					return "world `" + x.Name + "` capability `" + c.Name + "`", true
				}
			}
		}
	}
	return "", false
}

func substrateTypeParams(params []syntax.TypeParam, heads map[string]bool) bool {
	for _, tp := range params {
		if substrateNames(tp.Bounds, heads) {
			return true
		}
	}
	return false
}
