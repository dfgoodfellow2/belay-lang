package check

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Partition is a law-declared exhaustive verb set, the shape a `dispatch`
// covers. A partition law is one claim: a flat `or` chain of Bool verb
// applications over the law's single quantified variable, e.g.
//
//	law account: for u: Account
//	  is_active(u) or is_locked(u) or is_closed(u)
//
// The law does double duty: it is the totality claim (proved by the normal
// proof gate) and the dispatch declaration (its verb set is the case set).
type Partition struct {
	Name  string
	Var   string
	Verbs []string
}

// PartitionOf extracts a Partition from a law, or reports false when the law is
// not a partition (not exactly one quantifier, not exactly one disjunction
// claim, or a disjunct that is not a verb application over the quantifier).
func PartitionOf(law *syntax.LawDecl) (*Partition, bool) {
	if law == nil || len(law.For) != 1 || len(law.Claims) != 1 {
		return nil, false
	}
	variable := law.For[0].Name
	var verbs []string
	var walk func(e syntax.Expr) bool
	walk = func(e syntax.Expr) bool {
		switch x := e.(type) {
		case *syntax.BinaryExpr:
			if x.Op != "or" {
				return false
			}
			return walk(x.Left) && walk(x.Right)
		case *syntax.CallExpr:
			if x.Callee == "" || len(x.Args) != 1 {
				return false
			}
			n, ok := x.Args[0].(*syntax.NameExpr)
			if !ok || n.Name != variable {
				return false
			}
			verbs = append(verbs, x.Callee)
			return true
		default:
			return false
		}
	}
	if !walk(law.Claims[0]) || len(verbs) == 0 {
		return nil, false
	}
	seen := make(map[string]bool, len(verbs))
	for _, v := range verbs {
		if seen[v] {
			return nil, false
		}
		seen[v] = true
	}
	return &Partition{Name: law.Name, Var: variable, Verbs: verbs}, true
}

// collectPartitions indexes the partition laws declared in a file.
func collectPartitions(decls []syntax.Decl) map[string]*Partition {
	out := make(map[string]*Partition)
	for _, d := range decls {
		law, ok := d.(*syntax.LawDecl)
		if !ok {
			continue
		}
		if p, ok := PartitionOf(law); ok {
			if _, exists := out[p.Name]; !exists {
				out[p.Name] = p
			}
		}
	}
	return out
}

// checkDispatch checks a dispatch against its partition law: the law must
// exist, each case must cite a verb of the partition over the dispatched
// symbol, every partition verb must be cited exactly once, and no extra verb
// may appear. Set equality is the M9b exhaustiveness check; the law's own
// proof gate proves the claim itself.
func (c *checker) checkDispatch(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt) {
	if d == nil {
		return
	}
	subjectType := c.checkSym(scope, &syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col})

	part, ok := c.partitions[d.Partition]
	if !ok {
		e := belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"partition law `"+d.Partition+"` not found",
			"declare the partition law first",
			"a partition is a law with one claim: `law "+d.Partition+": for x: T` then `v1(x) or v2(x) or ...`",
			"the law's verb set is the dispatch's case set")
		c.add(e)
		return
	}
	_ = subjectType // resolved so an unknown dispatch subject is E_UNMATCHED_WORD

	seen := make(map[string]bool, len(part.Verbs))
	inPartition := make(map[string]bool, len(part.Verbs))
	for _, v := range part.Verbs {
		inPartition[v] = true
	}
	var extras, duplicates []string
	for _, cs := range d.Cases {
		if !cs.Cond.HasArgs {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"dispatch case must cite a partition verb, not a Bool symbol",
				"cite `"+cs.Cond.Name+"("+d.Subject+")` if it is a partition verb"))
			continue
		}
		if len(cs.Cond.Args) != 1 || cs.Cond.Args[0].Kind != syntax.ArgSym || cs.Cond.Args[0].Value != d.Subject {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"dispatch case must cite the dispatched symbol `"+d.Subject+"`",
				"each case is `when <partition-verb>("+d.Subject+") { ... }`",
				"the partition law quantifies over exactly this symbol"))
		}
		name := cs.Cond.Name
		if !inPartition[name] {
			extras = append(extras, name)
		} else if seen[name] {
			duplicates = append(duplicates, name)
		}
		seen[name] = true
		c.checkCondition(scope, cs.Cond, cs.CondLine, cs.CondCol)
		c.checkBranch(fs, scope, cs.Body, "dispatch case")
	}

	var missing []string
	for _, v := range part.Verbs {
		if !seen[v] {
			missing = append(missing, v)
		}
	}
	if len(missing) > 0 || len(extras) > 0 {
		hints := []string{
			"the dispatch case set must equal the partition's verb set",
			"partition `" + d.Partition + "`: " + strings.Join(part.Verbs, ", "),
		}
		if len(missing) > 0 {
			hints = append(hints, "missing verb(s): "+strings.Join(missing, ", "))
		}
		if len(extras) > 0 {
			hints = append(hints, "not in the partition: "+strings.Join(extras, ", "))
		}
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch on `"+d.Partition+"` does not cover the partition", hints...))
	}
	if len(duplicates) > 0 {
		sort.Strings(duplicates)
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch cites a partition verb more than once",
			"duplicated: "+strings.Join(duplicates, ", "),
			"cite each partition verb exactly once"))
	}
}
