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

// ConditionVerb is one Base condition verb: its name and argument sorts.
type ConditionVerb struct {
	Name string
	Args []ConditionArgSort
}

// BaseConditionVerbs is the M9 Base set. The first group is the required
// session-42 set; the comparison verbs make every `a < b`, `a <= b`, `a == b`,
// and `a != b` migration an executable citation. `divisible_by` is the M13
// modulo condition: `divisible_by(x, n)` means `x % n == 0`, which is
// sign-independent because Go's remainder takes the dividend's sign, so a zero
// remainder is zero on both sides of zero. Its proof encoding needs the
// bitblast tier (bvsrem), so the Int path records an honest skip.
var BaseConditionVerbs = map[string]ConditionVerb{
	"is_positive":  {Name: "is_positive", Args: []ConditionArgSort{CondInt}},
	"is_zero":      {Name: "is_zero", Args: []ConditionArgSort{CondInt}},
	"is_negative":  {Name: "is_negative", Args: []ConditionArgSort{CondInt}},
	"divisible_by": {Name: "divisible_by", Args: []ConditionArgSort{CondInt, CondInt}},
	"is_empty":     {Name: "is_empty", Args: []ConditionArgSort{CondString}},
	"nonempty":     {Name: "nonempty", Args: []ConditionArgSort{CondString}},
	"in_range":     {Name: "in_range", Args: []ConditionArgSort{CondInt, CondInt, CondInt}},
	"expired":      {Name: "expired", Args: []ConditionArgSort{CondInt, CondInt}},

	// Comparison-shaped condition verbs, used by migration for existing
	// comparison conditions and by authors who prefer a named predicate.
	"is_less_than":    {Name: "is_less_than", Args: []ConditionArgSort{CondInt, CondInt}},
	"is_at_most":      {Name: "is_at_most", Args: []ConditionArgSort{CondInt, CondInt}},
	"is_equal":        {Name: "is_equal", Args: []ConditionArgSort{CondAny, CondAny}},
	"is_not_equal":    {Name: "is_not_equal", Args: []ConditionArgSort{CondAny, CondAny}},
	"is_greater_than": {Name: "is_greater_than", Args: []ConditionArgSort{CondInt, CondInt}},
	"is_at_least":     {Name: "is_at_least", Args: []ConditionArgSort{CondInt, CondInt}},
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
