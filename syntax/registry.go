package syntax

import belayerr "github.com/belay-lang/belay/errors"

// VerbSite is one verb declaration together with the source position of its
// `verb` keyword. The AST deliberately carries no positions, so registry
// checks use this side table, aligned with DeclSites.
type VerbSite struct {
	Name string
	Line int
	Col  int
}

// CheckRegistry validates the append-only VERBS registry in f:
//
//   - a verb name may be defined at most once per registry file;
//   - a verb may cite only verbs defined strictly earlier in the file. Citing
//     a later definition (or itself) is a use-before-define and is reported as
//     E_PARSE at the citing declaration.
//
// Citations to names that are not declared in this file are assumed to be
// language-owned core verbs and are allowed. src must be the source that
// produced f.
func CheckRegistry(src []byte, f *File) belayerr.List {
	if f == nil {
		return nil
	}
	verbs := verbSites(src, f)
	if len(verbs) == 0 {
		return nil
	}

	first := make(map[string]VerbSite)
	var errs belayerr.List
	for _, v := range verbs {
		if prior, ok := first[v.Name]; ok {
			errs = append(errs, belayerr.VerbCollision(v.Line, v.Col, v.Name, prior.Line, prior.Col))
			continue
		}
		first[v.Name] = v
	}

	// index by declaration order for the use-before-define rule.
	index := make(map[string]int, len(verbs))
	for i, v := range verbs {
		if _, ok := index[v.Name]; !ok {
			index[v.Name] = i
		}
	}

	di := 0
	for _, d := range f.Decls {
		v, ok := d.(*VerbDecl)
		if !ok {
			continue
		}
		site := VerbSite{Name: v.Name}
		if di < len(verbs) {
			site = verbs[di]
		}
		di++
		for _, ensures := range v.Ensures {
			j, defined := index[ensures.Name]
			if !defined {
				// A core verb, or an imported pack verb: not this
				// registry's business.
				continue
			}
			if j <= index[v.Name] {
				if j == index[v.Name] {
					errs = append(errs, belayerr.Parse(site.Line, site.Col,
						"verb `"+v.Name+"` cites itself",
						"a composite is a conjunction of already-admitted verbs, so it cannot include itself",
						"replace the self-reference with a core verb or an earlier composite"))
				}
				continue
			}
			errs = append(errs, belayerr.Parse(site.Line, site.Col,
				"use before define: `"+v.Name+"` cites `"+ensures.Name+"` before its definition",
				"the VERBS registry is append-only: a verb may cite only verbs declared earlier",
				"move `"+ensures.Name+"` above `"+v.Name+"`",
				"or define the citation in a new, later registry version"))
		}
	}
	return errs
}

// verbSites returns the verb declarations in source order, paired with the
// positions of their `verb` keywords. DeclSites supplies the keyword positions;
// declarations and sites are walked in lockstep because both follow source
// order.
func verbSites(src []byte, f *File) []VerbSite {
	sites := DeclSites(src)
	out := make([]VerbSite, 0)
	di := 0
	for _, d := range f.Decls {
		if di >= len(sites) {
			break
		}
		site := sites[di]
		di++
		v, ok := d.(*VerbDecl)
		if !ok {
			continue
		}
		out = append(out, VerbSite{Name: v.Name, Line: site.Line, Col: site.Col})
	}
	return out
}
