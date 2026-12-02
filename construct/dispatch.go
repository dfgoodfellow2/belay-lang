package construct

import "github.com/belay-lang/belay/syntax"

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
	Name string
	Var  string
	// Type is the quantifier's declared type (canonical text). A dispatch's
	// subject type must match it (M26): a String partition dispatched on an
	// Int has no valid target and is not a total partition of the Int domain.
	Type  string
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
	quantType := ""
	if law.For[0].Type != nil {
		quantType = law.For[0].Type.String()
	}
	return &Partition{Name: law.Name, Var: variable, Type: quantType, Verbs: verbs}, true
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

// dispatchBranch is one checked case body: its inferred value type and the
// position to name when branch types disagree (M31 value-mode dispatch).
type dispatchBranch struct {
	Type      Type
	Line, Col int
	What      string
}

// checkEnumDispatch checks `dispatch x on <label> { when case ... }` for an
// enum-typed subject. The label must name the declared enum (M14b; this keeps
// runtime dispatch keyed by the type declaration). Exhaustiveness is the enum's
// case set: the case set must equal it exactly. A payload case names a binding
// in its `when` citation (`when authed(p) { ... }`) and that binding is in
// scope with the declared payload type in the case body.
//
// It returns every case's checked body value so value-mode dispatch (M31) can
// agree the branch types. Statement mode ignores the result.

// CollectPartitions indexes one file's partition laws.
func CollectPartitions(decls []syntax.Decl) map[string]*Partition { return collectPartitions(decls) }
