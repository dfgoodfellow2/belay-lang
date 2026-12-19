// Package builtins is the single source of truth for the type-directed methods
// on Belay's built-in values (M10, session-44 decision 2; M15 collections).
//
// A method call `recv.name(args)` whose receiver has a built-in type resolves
// through this table rather than through capabilities, foreigns, or declared
// functions. The checker types the call from the receiver's inferred type, the
// interpreter executes it from the receiver's runtime value, and the C backend
// lowers it to the runtime helper of the same name. Sharing one table keeps
// the static and runtime views from drifting: a signature cannot mean one thing
// to the checker and another to a backend.
//
// The set is deliberately tiny. String operations are byte-level (a Belay
// string is a UTF-8 byte sequence and `len` is byte length; session-44
// decision 4), and `Int.to_str` exists so a Belay-written SMT-LIB2 emitter can
// render integers without a capability. M15 adds List<T> and Map<K, V>. Their
// signatures are parametric: the receiver's type arguments are substituted for
// the templates `$E` (list element), `$K` (map key), and `$V` (map value) in
// Lookup, so `List<Int>.push` is `push(arg1: Int) -> List<Int>`.
package builtins

import (
	"sort"
	"strings"
)

// Built-in receiver type names. These are canonical spellings: `Tainted<String>`
// is a different type and does not resolve here. `List` and `Map` are heads:
// `List<Int>` and `Map<String, Int>` resolve through head matching.
const (
	String = "String"
	Int    = "Int"
	Bool   = "Bool"
	List   = "List"
	Map    = "Map"
	Set    = "Set"
	// LookupError is the Base error enum (M16) carried by data-dependent
	// collection lookups. Its cases are out_of_bounds, empty, missing_key, and
	// missing (the last for an absent scratch file or db row).
	LookupError = "LookupError"
)

// Type-parameter templates used by the parametric collection signatures.
const (
	TmplElem  = "$E"
	TmplKey   = "$K"
	TmplValue = "$V"
)

// Method is one type-directed method signature. A parametric collection method
// stores `$E`/`$K`/`$V` in Params and Return; Lookup substitutes them from the
// receiver's type arguments.
//
// Ensures carries the method's stated guarantees for the generated reference
// (`belay verbs --markdown`). It is a documentation contract, not a proof
// obligation: a primitive has no Base interface for `ensures` lines, so this
// is where a total behavior such as Int.to_time_str's fixed shape and
// saturation is stated beside its signature and cannot drift from the table.
type Method struct {
	Recv    string   // receiver type: String, Int, List, or Map
	Name    string   // method name
	Params  []string // parameter types, in order
	Return  string   // result type
	Ensures []string // stated guarantees, rendered in the reference
}

// Methods is the complete built-in method table. Entries are grouped by
// receiver in the order String, Int, List, Map and then by method name;
// diagnostics list methods in table order. (This is not alphabetical by
// receiver: Int intentionally sits between String and List.)
var Methods = []Method{
	{Recv: String, Name: "contains", Params: []string{String}, Return: Bool},
	{Recv: String, Name: "ends_with", Params: []string{String}, Return: Bool},
	// html is the htmx escape verb (htmx-door chain, increment 3): the FIRST
	// taint-consuming builtin. A Tainted<String> receiver returns a clean String
	// — the escape IS the decontamination (the checker's special case admits the
	// Tainted receiver; every other String method keeps the ordinary rule that a
	// Tainted receiver is not a built-in receiver). A clean String receiver
	// escapes idempotently: the five metacharacters are replaced in one pass, so
	// already-escaped text escapes again visibly rather than silently.
	{Recv: String, Name: "html", Return: String, Ensures: []string{
		"escapes the five metacharacters `<`, `>`, `&`, `\"`, `'` to their entities",
		"one pass: never double-escapes within a call, so `&amp;` -> `&amp;amp;` (idempotence is visible)",
		"the taint-consuming escape: a Tainted<String> receiver yields a clean String (the escape IS the decontamination)",
	}},
	{Recv: String, Name: "len", Return: Int},
	{Recv: String, Name: "lower", Return: String},
	{Recv: String, Name: "prefix", Params: []string{Int}, Return: String},
	{Recv: String, Name: "quote", Return: String},
	{Recv: String, Name: "replace", Params: []string{String, String}, Return: String},
	{Recv: String, Name: "split", Params: []string{String}, Return: List + "<" + String + ">"},
	{Recv: String, Name: "starts_with", Params: []string{String}, Return: Bool},
	{Recv: String, Name: "suffix", Params: []string{Int}, Return: String},
	{Recv: String, Name: "trim", Return: String},
	{Recv: String, Name: "upper", Return: String},
	{Recv: Int, Name: "to_str", Return: String},
	// Int.to_time_str formats milliseconds since the Unix epoch as UTC in the
	// fixed shape YYYY-MM-DDTHH:MM:SSZ. It is pure and total: no capability,
	// no locale, no host clock. Values outside year 0001-9999 SATURATE at the
	// representable bounds (0001-01-01T00:00:00Z below, 9999-12-31T23:59:59Z
	// above), so every Int has a representable, fixed-shape rendering. The
	// interpreter and the C runtime share one civil-date algorithm so their
	// output is byte-identical by construction.
	{Recv: Int, Name: "to_time_str", Return: String, Ensures: []string{
		"fixed shape `YYYY-MM-DDTHH:MM:SSZ`",
		"UTC-only (no locale, no host clock)",
		"total: values outside year 0001-9999 saturate at 0001-01-01T00:00:00Z / 9999-12-31T23:59:59Z",
		"reverse-parse is deferred (no parse method in this arc)",
	}},

	// List<T>. `push` is immutable: it returns a new list. `get`/`first` are
	// data-dependent lookups, so they return Result values (M16): an
	// out-of-range index or an empty list is an EXPECTED failure — an err
	// value — not a crash. `sum` aggregates Int elements; `count` is the
	// aggregation spelling of len.
	//
	// IT-3 grows the closed aggregate family beside `sum`: `avg`/`min`/`max`
	// return `Result<Int, LookupError>` because an empty list has no minimum,
	// maximum, or average. An empty set is `Result.err(LookupError.empty)`,
	// never a sentinel like 0 (Q4). `avg` is truncating integer division
	// pinned to Go's `/` (Q6); there is no rounding mode in this arc.
	{Recv: List, Name: "avg", Return: ResultOf(Int, LookupError)},
	{Recv: List, Name: "count", Return: Int},
	{Recv: List, Name: "first", Return: ResultOf(TmplElem, LookupError)},
	{Recv: List, Name: "get", Params: []string{Int}, Return: ResultOf(TmplElem, LookupError)},
	{Recv: List, Name: "join", Params: []string{String}, Return: String},
	{Recv: List, Name: "len", Return: Int},
	{Recv: List, Name: "max", Return: ResultOf(TmplElem, LookupError)},
	{Recv: List, Name: "min", Return: ResultOf(TmplElem, LookupError)},
	{Recv: List, Name: "push", Params: []string{TmplElem}, Return: List + "<" + TmplElem + ">"},
	{Recv: List, Name: "concat", Params: []string{List + "<" + TmplElem + ">"}, Return: List + "<" + TmplElem + ">"},
	{Recv: List, Name: "sort", Return: List + "<" + TmplElem + ">"},
	{Recv: List, Name: "sum", Return: Int},

	// Map<K, V>, insertion-ordered. `set` returns a new map; `get` is a
	// data-dependent lookup, so a missing key returns a Result err value
	// (M16). keys/values preserve insertion order.
	{Recv: Map, Name: "get", Params: []string{TmplKey}, Return: ResultOf(TmplValue, LookupError)},
	{Recv: Map, Name: "contains", Params: []string{TmplKey}, Return: Bool},
	{Recv: Map, Name: "keys", Return: List + "<" + TmplKey + ">"},
	{Recv: Map, Name: "len", Return: Int},
	{Recv: Map, Name: "set", Params: []string{TmplKey, TmplValue}, Return: Map + "<" + TmplKey + ", " + TmplValue + ">"},
	{Recv: Map, Name: "merge", Params: []string{Map + "<" + TmplKey + ", " + TmplValue + ">"}, Return: Map + "<" + TmplKey + ", " + TmplValue + ">"},
	{Recv: Map, Name: "values", Return: List + "<" + TmplValue + ">"},

	// Set<T>, insertion-ordered, backed by the same association list (R3b): a
	// set is a map whose values are Unit. `insert` returns a new set (immutable);
	// `to_list` preserves first-occurrence insertion order.
	{Recv: Set, Name: "contains", Params: []string{TmplElem}, Return: Bool},
	{Recv: Set, Name: "insert", Params: []string{TmplElem}, Return: Set + "<" + TmplElem + ">"},
	{Recv: Set, Name: "union", Params: []string{Set + "<" + TmplElem + ">"}, Return: Set + "<" + TmplElem + ">"},
	{Recv: Set, Name: "len", Return: Int},
	{Recv: Set, Name: "to_list", Return: List + "<" + TmplElem + ">"},
}

// Function is one free built-in function (EG-3's scalar min/max). Unlike a
// Method it has no receiver: the checker resolves it by callee name when no
// declared fn of the same spelling wins, and the interpreter/C tiers lower it
// to a pure runtime helper. Signature is the rendered reference form.
type Function struct {
	Name      string
	Signature string
	Ensures   []string
}

// Functions is the free built-in function table. min/max are the first
// kernel-narrow primitives: total, pure, allocation-free, and branchless over
// the pinned Ordered `<`. Their summary claims are recorded by check (the
// at_most pattern), so the z3-free prover's verdicts are visible beside the
// declaration instead of hiding in a comment.
var Functions = []Function{
	{
		Name:      "max",
		Signature: "max<T: Ordered>(a: T, b: T) -> T",
		Ensures: []string{
			"`a <= max(a, b)` and `b <= max(a, b)`",
			"totality: `max(a, b) == a or max(a, b) == b`",
			"associativity: `max(max(a, b), c) == max(a, max(b, c))`",
		},
	},
	{
		Name:      "min",
		Signature: "min<T: Ordered>(a: T, b: T) -> T",
		Ensures: []string{
			"`min(a, b) <= a` and `min(a, b) <= b`",
			"totality: `min(a, b) == a or min(a, b) == b`",
			"associativity: `min(min(a, b), c) == min(a, min(b, c))`",
		},
	},
}

// ResultOf renders the canonical Base Result type (M16).
func ResultOf(ok, err string) string { return "Result<" + ok + ", " + err + ">" }

// Lookup returns the method with the given receiver type and name. The receiver
// may be an exact built-in (`String`, `Int`) or a parametric application
// (`List<Int>`, `Map<String, Int>`); the latter is matched by head and the
// templates are substituted from its type arguments.
func Lookup(recv, name string) (Method, bool) {
	for _, m := range Methods {
		if m.Name != name {
			continue
		}
		if m.Recv == recv {
			return m, true
		}
		if head, args := splitTypeApp(recv); head == m.Recv && (head == List || head == Map || head == Set) {
			return Substitute(m, head, args), true
		}
	}
	return Method{}, false
}

// Substitute expands the collection templates in m from the receiver head and
// its canonical argument text. Missing arguments substitute as Unknown, which
// the checker never produces for a typed collection but keeps the table total.
func Substitute(m Method, head, args string) Method {
	subs := map[string]string{TmplElem: "Unknown", TmplKey: "Unknown", TmplValue: "Unknown"}
	parts := splitArgs(args)
	switch head {
	case List:
		if len(parts) >= 1 && parts[0] != "" {
			subs[TmplElem] = parts[0]
		}
	case Map:
		if len(parts) >= 1 && parts[0] != "" {
			subs[TmplKey] = parts[0]
		}
		if len(parts) >= 2 && parts[1] != "" {
			subs[TmplValue] = parts[1]
		}
	case Set:
		if len(parts) >= 1 && parts[0] != "" {
			subs[TmplElem] = parts[0]
		}
	}
	out := Method{Recv: m.Recv, Name: m.Name, Return: expand(subs, m.Return)}
	out.Params = make([]string, len(m.Params))
	for i, p := range m.Params {
		out.Params[i] = expand(subs, p)
	}
	out.Ensures = append([]string(nil), m.Ensures...)
	return out
}

func expand(subs map[string]string, s string) string {
	for tmpl, v := range subs {
		s = strings.ReplaceAll(s, tmpl, v)
	}
	return s
}

// splitTypeApp splits a canonical type application into its head and the text
// inside the outer delimiters, respecting nested groups and string literals.
// `Map<String, Int>` becomes ("Map", "String, Int").
func splitTypeApp(s string) (head, args string) {
	s = strings.TrimSpace(s)
	i := strings.IndexAny(s, "<([")
	if i < 0 {
		return s, ""
	}
	depth := 0
	inString := false
	for j := i; j < len(s); j++ {
		c := s[j]
		if inString {
			if c == '\\' {
				j++
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '<', '(', '[':
			depth++
		case '>', ')', ']':
			depth--
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1 : j])
			}
		}
	}
	return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
}

// splitArgs splits canonical type-argument text on top-level commas.
func splitArgs(s string) []string {
	var out []string
	depth := 0
	inString := false
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '<', '(', '[':
			depth++
		case '>', ')', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

// IsRecv reports whether recv names a built-in receiver type, including a
// parametric List/Map application.
func IsRecv(recv string) bool {
	if recv == String || recv == Int {
		return true
	}
	head, _ := splitTypeApp(recv)
	return head == List || head == Map || head == Set
}

// IsMethodName reports whether name is a built-in method name on any receiver.
// The backend uses it to route a method call to the builtin helpers; the
// runtime still dispatches on the value's tag, so an unknown tag stays a
// structured error rather than a guess.
func IsMethodName(name string) bool {
	for _, m := range Methods {
		if m.Name == name {
			return true
		}
	}
	return false
}

// ReceiversOf returns the receiver types whose method set contains name, in
// table order with duplicates dropped. It backs the check-side method-form
// refusal's hint (F3), so the diagnostic names the intended surface — the
// receivers that carry the method — instead of leaving the agent to scan the
// table.
func ReceiversOf(name string) []string {
	var out []string
	for _, m := range Methods {
		if m.Name != name {
			continue
		}
		seen := false
		for _, r := range out {
			if r == m.Recv {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, m.Recv)
		}
	}
	return out
}

// Names returns the method names available on recv, sorted. A parametric
// collection application lists its head's methods.
func Names(recv string) []string {
	head, _ := splitTypeApp(recv)
	if head != List && head != Map && head != Set {
		head = recv
	}
	var out []string
	for _, m := range Methods {
		if m.Recv == head {
			out = append(out, m.Name)
		}
	}
	sort.Strings(out)
	return out
}

// Signature renders one method signature for a diagnostic hint, e.g.
// `String.prefix(n: Int) -> String`.
func (m Method) Signature() string {
	var b strings.Builder
	b.WriteString(m.Recv)
	b.WriteByte('.')
	b.WriteString(m.Name)
	b.WriteByte('(')
	for i, p := range m.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		// Parameter names are conventional and documentation-only; the
		// call is positional.
		b.WriteString(paramName(m, i))
		b.WriteString(": ")
		b.WriteString(p)
	}
	b.WriteString(") -> ")
	b.WriteString(m.Return)
	return b.String()
}

// paramName gives the conventional parameter name shown in a signature hint.
func paramName(m Method, i int) string {
	switch {
	case m.Recv == String && (m.Name == "prefix" || m.Name == "suffix") && i == 0:
		return "n"
	case m.Recv == String && m.Name == "contains" && i == 0:
		return "sub"
	case m.Recv == String && m.Name == "split" && i == 0:
		return "sep"
	case m.Recv == String && m.Name == "replace" && i == 0:
		return "from"
	case m.Recv == String && m.Name == "replace" && i == 1:
		return "to"
	case m.Recv == String && (m.Name == "starts_with" || m.Name == "ends_with") && i == 0:
		return "p"
	case m.Recv == List && m.Name == "join" && i == 0:
		return "sep"
	case m.Recv == List && m.Name == "get" && i == 0:
		return "index"
	case m.Recv == List && m.Name == "push" && i == 0:
		return "value"
	case m.Recv == Map && m.Name == "get" && i == 0:
		return "key"
	case m.Recv == Map && m.Name == "set" && i == 0:
		return "key"
	case m.Recv == Map && m.Name == "set" && i == 1:
		return "value"
	}
	return "arg" + string(rune('1'+i))
}
