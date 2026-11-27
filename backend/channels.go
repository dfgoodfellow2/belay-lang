package backend

import "github.com/belay-lang/belay/syntax"

// M27: channels are the concurrency substrate. The interpreter implements them
// (a deterministic buffered FIFO in the gym); the C backend does not. Rather
// than emit C whose semantics differ from `belay run`, `belay build` refuses a
// program that mentions the channel substrate at all. This file is the boundary
// check: a walk over every declaration kind that can name a type.
//
// The check is deliberately name-and-shape based over the DECLARED surface. A
// channel cannot be created without a channel-providing capability parameter,
// so that parameter's type appears in some signature and is found here. Body
// `let` annotations are the one place a bare `chan<T>` can appear without a
// signature mention; a body annotation cannot conjure a capability, so the
// signature walk still sees the authority that makes it reachable.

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

// isChannelType reports whether t mentions the channel substrate at any depth.
func isChannelType(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case syntax.TypeUnion:
		for _, alt := range t.Union {
			if isChannelType(alt) {
				return true
			}
		}
	case syntax.TypeName:
		if channelHeads[t.Name] {
			return true
		}
		for _, arg := range t.Args {
			if isChannelType(arg) {
				return true
			}
		}
	}
	return false
}

func channelParam(params []syntax.Param) bool {
	for _, p := range params {
		if isChannelType(p.Type) {
			return true
		}
	}
	return false
}

func channelNames(names []string) bool {
	for _, n := range names {
		if channelHeads[n] {
			return true
		}
	}
	return false
}

// channelUse reports the first declaration that mentions the channel substrate,
// with a label for the diagnostic. It returns false for a channel-free program.
func channelUse(f *syntax.File) (string, bool) {
	if f == nil {
		return "", false
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			if isChannelType(x.Return) || channelParam(x.Params) || channelTypeParams(x.TypeParams) {
				return "fn `" + x.Name + "`", true
			}
		case *syntax.RouteDecl:
			if isChannelType(x.Return) || channelParam(x.Params) {
				return "route `" + x.Method + " " + x.Path + "`", true
			}
		case *syntax.ForeignDecl:
			if isChannelType(x.Return) || channelParam(x.Params) {
				return "foreign `" + x.Name + "`", true
			}
		case *syntax.VerbDecl:
			if channelParam(x.Params) || channelTypeParams(x.TypeParams) {
				return "verb `" + x.Name + "`", true
			}
		case *syntax.TypeDecl:
			for _, fld := range x.Fields {
				if isChannelType(fld.Type) {
					return "type `" + x.Name + "` field `" + fld.Name + "`", true
				}
			}
		case *syntax.EnumDecl:
			for _, c := range x.Cases {
				if c.Payload != nil && isChannelType(c.Payload.Type) {
					return "enum `" + x.Name + "` case `" + c.Name + "`", true
				}
			}
		case *syntax.InterfaceDecl:
			if channelHeads[x.Name] || channelNames(x.Extends) {
				return "interface `" + x.Name + "`", true
			}
			for _, m := range x.Methods {
				if isChannelType(m.Return) || channelParam(m.Params) {
					return "interface `" + x.Name + "` method `" + m.Name + "`", true
				}
			}
		case *syntax.ImplDecl:
			if channelHeads[x.Interface] {
				return "impl `" + x.Interface + "`", true
			}
			for _, m := range x.Methods {
				if isChannelType(m.Return) || channelParam(m.Params) {
					return "impl `" + x.Interface + "` method `" + m.Name + "`", true
				}
			}
		case *syntax.LawDecl:
			for _, q := range x.For {
				if isChannelType(q.Type) {
					return "law `" + x.Name + "`", true
				}
			}
		case *syntax.ScopeDecl:
			if isChannelType(x.Param.Type) {
				return "scope `" + x.Name + "`", true
			}
		case *syntax.CapabilityDecl:
			if channelHeads[x.Name] || channelNames(x.Interfaces) {
				return "capability `" + x.Name + "`", true
			}
		case *syntax.WorldDecl:
			for _, c := range x.Capabilities {
				if channelHeads[c.Name] || channelNames(c.Interfaces) {
					return "world `" + x.Name + "` capability `" + c.Name + "`", true
				}
			}
		}
	}
	return "", false
}

func channelTypeParams(params []syntax.TypeParam) bool {
	for _, tp := range params {
		if channelNames(tp.Bounds) {
			return true
		}
	}
	return false
}
