package check

import (
	"sort"
	"strconv"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// smtContractVerbs is the qualified `smt.` pack: the contract-level comparison
// vocabulary. It is the same set check/vc.go interprets, named here so citation
// resolution and did-you-mean candidates agree with the proof translator.
var smtContractVerbs = []string{
	"smt.eq",
	"smt.ge",
	"smt.gt",
	"smt.le",
	"smt.lt",
	"smt.ne",
}

// buildCitationVocabulary assembles the set a contract word or `when`
// citation may resolve to (M23):
//
//   - Base condition verbs (syntax.BaseConditionVerbs);
//   - the core opaque contract vocabulary (syntax.CoreContractVerbs);
//   - the qualified `smt.` pack;
//   - declared interface names and their method names (the `less` in an
//     Ordered law is an interface method, not a composite);
//   - composite verb declarations in this file and, when a project check
//     supplies them, in every other file of the project;
//   - partition-law verb names (the case set of a non-enum dispatch).
//
// Resolution is exact-match-only. The vocabulary's second use is suggestion
// text: errors.UnmatchedWord ranks it with errors.DidYouMean, so a typo names
// the nearest real word. Declared-but-opaque verbs stay opaque Bool citations;
// only a word that matches nothing here is an error.
func (c *checker) buildCitationVocabulary(f *syntax.File, projectVerbs map[string]bool) {
	known := make(map[string]bool)
	add := func(names ...string) {
		for _, n := range names {
			if n != "" {
				known[n] = true
			}
		}
	}
	add(syntax.BaseConditionVerbNames()...)
	add(syntax.CoreContractVerbNames()...)
	add(smtContractVerbs...)
	if c.auth != nil {
		for _, name := range c.auth.InterfaceNames() {
			add(name)
			add(c.auth.MethodNames(name)...)
		}
	}
	for name, ok := range projectVerbs {
		if ok {
			add(name)
		}
	}
	if f != nil {
		for _, d := range f.Decls {
			if v, ok := d.(*syntax.VerbDecl); ok {
				add(v.Name)
			}
		}
	}
	for _, part := range c.partitions {
		if part != nil {
			add(part.Verbs...)
		}
	}
	vocab := make([]string, 0, len(known))
	for name := range known {
		vocab = append(vocab, name)
	}
	sort.Strings(vocab)
	c.citationVocab = vocab
	c.citationKnown = known
}

// knownCitation reports whether name resolves in the citation vocabulary.
func (c *checker) knownCitation(name string) bool {
	return c.citationKnown[name]
}

// checkContractWords rejects contract citations that match no candidate word
// (M23). It covers both contract shapes: a plain verb instance
// (`requires is_positive(n)`) and an M20 compound claim (`ensures !less(b, a)`),
// whose call callees are the cited words. A declared-but-opaque verb is not an
// error: it stays an opaque Bool/modelling seam. A miss is E_UNMATCHED_WORD
// with did-you-mean candidates, so a typo is loud at check time instead of
// degrading the proof gate to an unexplained UNKNOWN.
func (c *checker) checkContractWords(contracts []syntax.Contract, site syntax.DeclSite) {
	for _, ct := range contracts {
		// Contract carries no source position of its own (positions live in
		// side tables so the AST stays comparable across a format round trip).
		// The declaration site is the local anchor; the diagnostic names the
		// word, which is the actionable part.
		line, col := site.Line, site.Col
		if ct.Claim != nil {
			c.checkClaimWords(ct.Claim, line, col)
			continue
		}
		if ct.Verb.Name == "" {
			continue
		}
		if !c.knownCitation(ct.Verb.Name) {
			c.add(belayerr.UnmatchedWord(line, col, ct.Verb.Name, c.citationVocab))
		}
		c.checkNamedArgs(ct.Verb, line, col)
		// F-C: the `fresh` window operand must be a positive Int64 literal. An
		// overflow/negative literal would otherwise `continue` into "no claim"
		// (a silent disable); refuse it here (the check door, both tiers share
		// RouteFreshWindow's shape).
		if ct.Verb.Name == "fresh" && ct.Verb.HasArgs && len(ct.Verb.Args) >= 2 {
			w := ct.Verb.Args[1]
			if w.Kind == syntax.ArgLiteral && w.Lit == syntax.LitInt {
				n, perr := strconv.ParseInt(w.Value, 10, 64)
				if perr != nil || n <= 0 {
					e := belayerr.TypeMismatch(line, col, "freshness window `"+w.Value+"`",
						"a positive Int64 millisecond window", line, col)
					e.Hints = append(e.Hints,
						"the freshness window is milliseconds and must fit Int64",
						"a negative or overflowing window is refused, never a silent disable")
					c.add(e)
				}
			}
		}
	}
}

// checkClaimWords walks a compound contract claim and checks every call's
// callee against the citation vocabulary. Bare names are bound variables (or
// the claim's quantified symbols), so they are not citations.
func (c *checker) checkClaimWords(e syntax.Expr, line, col int) {
	switch x := e.(type) {
	case *syntax.CallExpr:
		if !c.knownCitation(x.Callee) {
			c.add(belayerr.UnmatchedWord(line, col, x.Callee, c.citationVocab))
		}
		for _, a := range x.Args {
			c.checkClaimWords(a, line, col)
		}
	case *syntax.BinaryExpr:
		c.checkClaimWords(x.Left, line, col)
		c.checkClaimWords(x.Right, line, col)
	case *syntax.NegExpr:
		c.checkClaimWords(x.Operand, line, col)
	case *syntax.NotExpr:
		c.checkClaimWords(x.Operand, line, col)
	}
}
