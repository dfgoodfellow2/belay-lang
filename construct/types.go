// Package check implements Belay's body checker: a small, bidirectional,
// simply-typed pass over function and route bodies, plus effect recording for
// capability parameters and reporting for typed holes.
//
// The design stance is deliberate. Body types stay tiny: Int and Bool plus the
// declared nominal types, with an opaque Unknown sentinel for capability
// results. Operators are typed structurally (`+ - *` over Int, comparisons to
// Bool, `and or implies` over Bool); there is no inference beyond that, no
// generics inference, and no dependent types. Dependently typed material lives
// in signatures and laws, where a human reviews it. Capability method calls
// return Unknown, which unifies with anything, because the standard library
// and foreign interfaces do not exist yet. Holes are reported, never filled.
package construct

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Type is a semantic body type. Body types are canonical renderings compared
// for equality — `Int`, `Bool`, `Unit`, and the declared nominal types — plus
// one sentinel: Unknown. Unknown is the opaque result of a capability (or other
// unresolved) method call; it unifies with every type, so an unknown result
// never produces a false type error before stdlib signatures exist.
//
// M20 adds a third kind: Param. A Param is an abstract-but-bounded generic type
// parameter (`T: Ordered`). It is an EXPLICIT kind (the Param field), not a
// naming convention on Text: Text still holds the parameter's name so display
// and canonical rendering stay unchanged, but every equality/unification site
// can ask IsParam and apply the bound rule. A plain `Type{Text: "T"}` is NOT a
// Param; it is an ordinary (usually unknown) nominal type named T.
type Type struct {
	Text    string     // canonical rendering, e.g. `Report<Private>`
	Unknown bool       // opaque: unifies with everything
	Param   *TypeParam // non-nil when this is a generic type parameter
}

// TypeParam is one abstract-but-bounded type parameter in the checker's
// environment (M20). Bounds are interface names: a concrete type may flow into
// the parameter only when it satisfies every bound.
type TypeParam struct {
	Name   string
	Bounds []string
}

// ParamType builds the abstract type for a type parameter.
func ParamType(name string, bounds []string) Type {
	return Type{Text: name, Param: &TypeParam{Name: name, Bounds: append([]string(nil), bounds...)}}
}

// IsParam reports whether the type is a generic type parameter.
func (t Type) IsParam() bool { return t.Param != nil }

// ParamName returns the parameter name when t is a Param.
func (t Type) ParamName() string {
	if t.Param == nil {
		return ""
	}
	return t.Param.Name
}

// HasBound reports whether the type parameter is bounded by iface.
func (t Type) HasBound(iface string) bool {
	if t.Param == nil {
		return false
	}
	for _, b := range t.Param.Bounds {
		if b == iface {
			return true
		}
	}
	return false
}

// UnknownType returns the opaque type sentinel.
func UnknownType() Type { return Type{Unknown: true} }

// IntType is the 64-bit signed integer type. Operator typing and the VC
// translator both treat exactly this canonical spelling as an integer.
func IntType() Type { return Type{Text: "Int"} }

// BoolType is the condition type.
func BoolType() Type { return Type{Text: "Bool"} }

// StringType is the UTF-8 byte-sequence type. `++` concatenates Strings and
// the builtin String methods (len, prefix, suffix, contains, quote) are typed
// against exactly this canonical spelling. A `Tainted<String>` is not a
// String for method resolution: taint keeps its wrapper property.
func StringType() Type { return Type{Text: "String"} }

// UnitType is the type of a body that produces no value (a branch that ends
// without an expression, and effect calls).
func UnitType() Type { return Type{Text: "Unit"} }

// ListType returns the canonical `List<E>` type.
func ListType(elem Type) Type { return Type{Text: "List<" + elem.String() + ">"} }

// ResultType returns the canonical `Result<T, E>` type (M16). Result is a Base
// enum; LookupError is the Base error enum for collection lookups.
func ResultType(ok, err Type) Type {
	return Type{Text: "Result<" + ok.String() + ", " + err.String() + ">"}
}

// LookupErrorType returns the Base `LookupError` type.
func LookupErrorType() Type { return Type{Text: "LookupError"} }

// MapType returns the canonical `Map<K, V>` type.
func MapType(key, val Type) Type {
	return Type{Text: "Map<" + key.String() + ", " + val.String() + ">"}
}

// ChanType returns the canonical `chan<E>` type (M27).
func ChanType(elem Type) Type {
	return Type{Text: "chan<" + elem.String() + ">"}
}

// ChanElem returns the declared element type of a single `chan<E>`. A bare
// `chan` (the element-unresolved form a `new` call returns before an
// annotation) has no element and reports false; so does any non-channel type.
// A union is not unpacked: channel verbs need one element type.
func (t Type) ChanElem() (Type, bool) {
	if t.Unknown {
		return Type{}, false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return Type{}, false
	}
	head, args := splitTypeApp(alts[0])
	if head != "chan" || args == "" {
		return Type{}, false
	}
	parts := splitTypeArgs(args)
	if len(parts) != 1 || strings.TrimSpace(parts[0]) == "" {
		return Type{}, false
	}
	elem := typeFromCanonical(parts[0])
	if elem.Unknown {
		return Type{}, false
	}
	return elem, true
}

// IsChan reports whether the type is any channel spelling (`chan` or
// `chan<E>`). It lets a diagnostic distinguish "not a channel" from "a channel
// whose element type is still unresolved".
func (t Type) IsChan() bool {
	if t.Unknown {
		return false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return false
	}
	head, _ := splitTypeApp(alts[0])
	return head == "chan"
}

// TaskType returns the M28a task-handle type. A task handle is identity, not a
// container: it has no element type and no union unpacking.
func TaskType() Type { return Type{Text: "task"} }

// TaskStatusType returns the M28a Base lifecycle enum type.
func TaskStatusType() Type { return Type{Text: "TaskStatus"} }

// IsTask reports whether the type is a task handle.
func (t Type) IsTask() bool {
	if t.Unknown {
		return false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return false
	}
	head, _ := splitTypeApp(alts[0])
	return head == "task"
}

// String renders the type. The Unknown sentinel prints as "Unknown".
func (t Type) String() string {
	if t.Unknown {
		return "Unknown"
	}
	return t.Text
}

// FromSyntax converts a declared type expression. A nil type (a route with no
// declared return) is Unknown, which places no demand on the body.
func FromSyntax(t *syntax.Type) Type {
	if t == nil {
		return UnknownType()
	}
	return Type{Text: t.String()}
}

// IsUnknown reports whether the type is the opaque sentinel.
func (t Type) IsUnknown() bool { return t.Unknown }

// IsList reports whether the type is a single `List<...>` application.
func (t Type) IsList() bool {
	if t.Unknown {
		return false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return false
	}
	head, _ := splitTypeApp(alts[0])
	return head == "List"
}

// ListElem returns the element type of a single `List<T>`. ok is false when the
// type is not a list or the argument is missing.
func (t Type) ListElem() (Type, bool) {
	if !t.IsList() {
		return Type{}, false
	}
	_, args := splitTypeApp(splitUnion(t.Text)[0])
	parts := splitTypeArgs(args)
	if len(parts) != 1 || parts[0] == "" {
		return Type{}, false
	}
	return typeFromCanonical(parts[0]), true
}

// IsMap reports whether the type is a single `Map<K, V>` application.
func (t Type) IsMap() bool {
	if t.Unknown {
		return false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return false
	}
	head, _ := splitTypeApp(alts[0])
	return head == "Map"
}

// MapKeyVal returns the key and value types of a single `Map<K, V>`. ok is false
// when the type is not a map or either argument is missing.
func (t Type) MapKeyVal() (key, val Type, ok bool) {
	if !t.IsMap() {
		return Type{}, Type{}, false
	}
	_, args := splitTypeApp(splitUnion(t.Text)[0])
	parts := splitTypeArgs(args)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Type{}, Type{}, false
	}
	return typeFromCanonical(parts[0]), typeFromCanonical(parts[1]), true
}

// IsSet reports whether the type is a single `Set<...>` application (R3b).
func (t Type) IsSet() bool {
	if t.Unknown {
		return false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return false
	}
	head, _ := splitTypeApp(alts[0])
	return head == "Set"
}

// SetElem returns the element type of a single `Set<T>`. ok is false when the
// type is not a set or the argument is missing.
func (t Type) SetElem() (Type, bool) {
	if !t.IsSet() {
		return Type{}, false
	}
	_, args := splitTypeApp(splitUnion(t.Text)[0])
	parts := splitTypeArgs(args)
	if len(parts) != 1 || parts[0] == "" {
		return Type{}, false
	}
	return typeFromCanonical(parts[0]), true
}

// splitTypeArgs splits canonical type-argument text on top-level commas,
// respecting nested angle/paren/bracket groups and string literals.
func splitTypeArgs(s string) []string {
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
			if depth > 0 {
				depth--
			}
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

// IsCapability reports whether the type's head names a capability, at the top
// level or as any union alternative. `DbCapability<School("apsis")>`,
// `NetCapability`, and `AuthCapability` all qualify.
func (t Type) IsCapability() bool {
	if t.Unknown {
		return false
	}
	for _, alt := range splitUnion(t.Text) {
		head := alt
		if i := strings.IndexAny(head, "<(["); i >= 0 {
			head = head[:i]
		}
		head = strings.TrimSpace(head)
		if strings.Contains(head, "Capability") {
			return true
		}
	}
	return false
}

// Unify reports whether a value of type got is acceptable where want is
// expected. Unknown on either side succeeds. Concrete equality succeeds, and a
// concrete got satisfies a union want when it equals one alternative.
//
// M20 type-parameter rule (the package-level half): a type parameter unifies
// with itself (same name) and with Unknown; it does NOT unify with a concrete
// type here, because deciding that requires the impl table. The checker uses
// (*checker).unify, which consults Satisfies for the bound-aware half. Keeping
// this function conservative means a stray package-level caller can never infer
// a satisfaction nobody declared.
func Unify(got, want Type) bool {
	if got.Unknown || want.Unknown {
		return true
	}
	if got.Param != nil || want.Param != nil {
		if got.Param != nil && want.Param != nil {
			return got.Param.Name == want.Param.Name
		}
		return false
	}
	if got.Text == want.Text {
		return true
	}
	for _, alt := range splitUnion(want.Text) {
		if alt == got.Text {
			return true
		}
	}
	return false
}

// substituteTypeVars replaces whole-token type-parameter names in a canonical
// type text with their inferred concrete types. `List<T>` with T=Int becomes
// `List<Int>`; a name that merely contains `T` is left alone.
func substituteTypeVars(text string, bindings map[string]string) string {
	if len(bindings) == 0 || text == "" {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		if isIdentByte(c) {
			j := i
			for j < len(text) && isIdentByte(text[j]) {
				j++
			}
			word := text[i:j]
			if v, ok := bindings[word]; ok {
				b.WriteString(v)
			} else {
				b.WriteString(word)
			}
			i = j
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// matchTypeVars structurally matches a declared parameter type pattern against a
// concrete argument type, binding type-parameter names. Both sides are
// canonical type texts. A bare type-parameter pattern matches any concrete type
// (binding it); a repeated parameter must bind the same type twice. A head and
// its argument list must agree structurally. Unknown matches without binding.
func matchTypeVars(pattern, concrete string, tvars map[string]bool, bindings map[string]string) bool {
	pattern = strings.TrimSpace(pattern)
	concrete = strings.TrimSpace(concrete)
	if pattern == "" || concrete == "" {
		return true
	}
	if tvars[pattern] {
		if concrete == "Unknown" {
			return true
		}
		if prev, ok := bindings[pattern]; ok {
			return prev == concrete
		}
		bindings[pattern] = concrete
		return true
	}
	ph, pargs := splitTypeApp(pattern)
	ch, cargs := splitTypeApp(concrete)
	if ph != ch {
		return false
	}
	pa := splitTypeArgs(pargs)
	ca := splitTypeArgs(cargs)
	if len(pa) == 0 && len(ca) == 0 {
		return pattern == concrete
	}
	if len(pa) != len(ca) {
		return false
	}
	for i := range pa {
		if !matchTypeVars(pa[i], ca[i], tvars, bindings) {
			return false
		}
	}
	return true
}

// CapabilityCompatible reports whether an actual capability type satisfies a
// required capability parameter. Compatibility is a match on the capability
// head plus its type arguments:
//
//   - an unknown actual type never satisfies a requirement (the caller cannot
//     prove it holds the grant);
//   - both sides must be capabilities;
//   - the heads must be equal;
//   - a required head with no type arguments is satisfied by any application
//     of the same head (`DbCapability` accepts `DbCapability<School("apsis")>`);
//   - when both sides carry type arguments they must be canonically equal.
//
// A union alternative on either side is compatible when any pairing is.
func CapabilityCompatible(actual, required Type) bool {
	if actual.Unknown || required.Unknown {
		return false
	}
	if !actual.IsCapability() || !required.IsCapability() {
		return false
	}
	for _, ra := range splitUnion(required.Text) {
		for _, aa := range splitUnion(actual.Text) {
			if capabilityAltCompatible(aa, ra) {
				return true
			}
		}
	}
	return false
}

// capabilityAltCompatible compares two single (non-union) capability
// alternatives by head and type arguments.
func capabilityAltCompatible(actual, required string) bool {
	actualHead, actualArgs := splitTypeApp(actual)
	requiredHead, requiredArgs := splitTypeApp(required)
	if actualHead != requiredHead {
		return false
	}
	if requiredArgs == "" {
		return true
	}
	return actualArgs == requiredArgs
}

// splitTypeApp splits a canonical type application into its head and the text
// inside the outer delimiters. `DbCapability<School("apsis")>` becomes
// ("DbCapability", `School("apsis")`); a bare `NetCapability` becomes
// ("NetCapability", "").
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

// ReadOnlyCapability was the M4 name-marker heuristic. M18a retires it: read
// authority is now declared structurally, through interface declarations and
// the `read` modifier (see AuthorityTable.ReadSafe). The function is kept only
// as a deprecated shim that reports false, so a downstream caller cannot
// accidentally revive the heuristic.
//
// Deprecated: use AuthorityTable.ReadSafe.
func ReadOnlyCapability(t Type) bool { return false }

// isAlphaNum reports whether b is an ASCII letter or digit.
func isAlphaNum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// splitUnion splits a rendered type on top-level `|`, respecting nested angle,
// paren, and bracket groups and string literals so `School("a|b")` stays one
// alternative.
func splitUnion(s string) []string {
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
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

// SplitTypeArgs splits a parameter list text by top-level commas.
func SplitTypeArgs(s string) []string { return splitTypeArgs(s) }

// SubstituteTypeVars substitutes concrete bindings into a type spelling.
func SubstituteTypeVars(text string, bindings map[string]string) string {
	return substituteTypeVars(text, bindings)
}

// MatchTypeVars matches a generic pattern against a concrete spelling.
func MatchTypeVars(pattern, concrete string, tvars map[string]bool, bindings map[string]string) bool {
	return matchTypeVars(pattern, concrete, tvars, bindings)
}

// SplitTypeApp splits `<head, args>` for a type application.
func SplitTypeApp(s string) (head, args string) { return splitTypeApp(s) }

// SplitUnion splits a union spelling into its alternatives.
func SplitUnion(s string) []string { return splitUnion(s) }

func isIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
