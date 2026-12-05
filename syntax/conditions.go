package syntax

// This file is the Base condition-verb table (M9a). A `when` condition is a
// citation: a Bool verb instance or a Bool-typed symbol. The verbs below ship
// with the compiler so the common conditions cost no definition work, and so
// migrated comparisons have an executable target. Each entry names the verb's
// argument sorts; the compiler, interpreter, and C backend all read this one
// table, which keeps their arity and typing rules in lockstep.
//
// The names follow the canonical is_* / has_* / can_* convention (session 42).
// Definitions are fragment-decidable where the arguments are Int: the VC
// translator encodes them as SMT relations, so citing one adds a real
// assumption to the branch body rather than an opaque fact.

// ConditionArgSort is the declared sort of one Base condition-verb argument.
type ConditionArgSort int

const (
	// CondAny accepts any body value; the verb's meaning stays opaque to the
	// proof fragment.
	CondAny ConditionArgSort = iota
	// CondInt requires an Int argument and has an SMT integer encoding.
	CondInt
	// CondString requires a String argument; the predicate stays opaque to
	// the proof fragment.
	CondString
)

// ConditionVerb is one Base condition verb: its name, argument sorts, and the
// declared parameter names. Names are documentation for positional calls and
// the enforcement set for named arguments (M24 E_NAMED_ARG).
type ConditionVerb struct {
	Name    string
	Args    []ConditionArgSort
	ArgName []string
}

// BaseConditionVerbs is the M9 Base set. The first group is the required
// session-42 set; the comparison verbs make every `a < b`, `a <= b`, `a == b`,
// and `a != b` migration an executable citation. `divisible_by` is the M13
// modulo condition: `divisible_by(x, n)` means `x % n == 0`, which is
// sign-independent because Go's remainder takes the dividend's sign, so a zero
// remainder is zero on both sides of zero. Its proof encoding needs the
// bitblast tier (bvsrem), so the Int path records an honest skip.
var BaseConditionVerbs = map[string]ConditionVerb{
	"is_positive":  {Name: "is_positive", Args: []ConditionArgSort{CondInt}, ArgName: []string{"value"}},
	"is_zero":      {Name: "is_zero", Args: []ConditionArgSort{CondInt}, ArgName: []string{"value"}},
	"is_negative":  {Name: "is_negative", Args: []ConditionArgSort{CondInt}, ArgName: []string{"value"}},
	"divisible_by": {Name: "divisible_by", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"value", "divisor"}},
	"is_empty":     {Name: "is_empty", Args: []ConditionArgSort{CondString}, ArgName: []string{"value"}},
	"nonempty":     {Name: "nonempty", Args: []ConditionArgSort{CondString}, ArgName: []string{"value"}},
	"in_range":     {Name: "in_range", Args: []ConditionArgSort{CondInt, CondInt, CondInt}, ArgName: []string{"value", "lo", "hi"}},
	"expired":      {Name: "expired", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"now", "t"}},

	// Comparison-shaped condition verbs, used by migration for existing
	// comparison conditions and by authors who prefer a named predicate.
	"is_less_than":    {Name: "is_less_than", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"a", "b"}},
	"is_at_most":      {Name: "is_at_most", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"a", "b"}},
	"is_equal":        {Name: "is_equal", Args: []ConditionArgSort{CondAny, CondAny}, ArgName: []string{"a", "b"}},
	"is_not_equal":    {Name: "is_not_equal", Args: []ConditionArgSort{CondAny, CondAny}, ArgName: []string{"a", "b"}},
	"is_greater_than": {Name: "is_greater_than", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"a", "b"}},
	"is_at_least":     {Name: "is_at_least", Args: []ConditionArgSort{CondInt, CondInt}, ArgName: []string{"a", "b"}},
}

// CoreContractVerbs is the core opaque contract vocabulary: design-level
// verbs that name a policy fact but have no M3 encoding (and therefore no
// executable condition). They are admitted as citations so a contract can
// state an opaque obligation; the proof gate keeps them honest by reporting
// an UNKNOWN rather than a PROVEN. The list is the resolution set's "core
// vocabulary" leg, alongside the Base condition verbs and the qualified
// `smt.` pack: a word that matches none of the three (and no declared
// interface, method, composite, or partition verb) is a typo and is rejected
// with E_UNMATCHED_WORD.
//
// These names are deliberately unqualified, matching the design's "core verbs
// and project composites are unqualified; imported packs are qualified" rule.
var CoreContractVerbs = []string{
	"at_most",
	"live",
	"pins",
	"precedes",
	"provenance_chain",
	"redacts",
	"scoped_to",
	"within_local_transport",
	// AP-3: the freshness window. `requires fresh(p, window)` asserts that the
	// request's authenticated session is recent (since its last full
	// authentication). It is a boundary claim, enforced at the route preflight
	// (interp RouteFreshWindow + the compiled serve), not a pure value. window is
	// an Int literal in milliseconds (the session record's clock unit).
	"fresh",
}

// CoreContractVerbNames returns the core opaque contract vocabulary in sorted
// order for diagnostics and did-you-mean candidates.
func CoreContractVerbNames() []string {
	names := append([]string(nil), CoreContractVerbs...)
	sortStrings(names)
	return names
}

// IsCoreContractVerb reports whether name belongs to the core opaque contract
// vocabulary.
func IsCoreContractVerb(name string) bool {
	for _, n := range CoreContractVerbs {
		if n == name {
			return true
		}
	}
	return false
}

// LookupBaseConditionVerb returns the Base verb named name.
func LookupBaseConditionVerb(name string) (ConditionVerb, bool) {
	v, ok := BaseConditionVerbs[name]
	return v, ok
}

// BaseConditionVerbNames returns the Base verb names in a stable order for
// diagnostics and discovery hints. The map order is not stable, so callers get
// a sorted slice.
func BaseConditionVerbNames() []string {
	names := make([]string, 0, len(BaseConditionVerbs))
	for name := range BaseConditionVerbs {
		names = append(names, name)
	}
	sortStrings(names)
	return names
}

// sortStrings is a tiny insertion sort: the syntax package avoids importing
// sort only for one call in a diagnostic helper.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
