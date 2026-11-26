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
package check

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Type is a semantic body type. Body types are canonical renderings compared
// for equality — `Int`, `Bool`, `Unit`, and the declared nominal types — plus
// one sentinel: Unknown. Unknown is the opaque result of a capability (or other
// unresolved) method call; it unifies with every type, so an unknown result
// never produces a false type error before stdlib signatures exist.
type Type struct {
	Text    string // canonical rendering, e.g. `Report<Private>`
	Unknown bool   // opaque: unifies with everything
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
func Unify(got, want Type) bool {
	if got.Unknown || want.Unknown {
		return true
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

// ReadOnlyCapability reports whether a capability type is read-only under the
// M4 heuristic v1: its canonical spelling contains `Read` or `read`, or a
// standalone `ro` marker (a token delimited by non-letter, non-digit
// characters, so `foo_ro` qualifies and `provenance` does not). A declared
// read/write classification per capability type is future work once a stdlib
// exists.
func ReadOnlyCapability(t Type) bool {
	if t.Unknown || !t.IsCapability() {
		return false
	}
	return hasReadOnlyMarker(t.Text)
}

func hasReadOnlyMarker(s string) bool {
	if strings.Contains(s, "Read") || strings.Contains(s, "read") {
		return true
	}
	for i := 0; i+2 <= len(s); i++ {
		if s[i] != 'r' || s[i+1] != 'o' {
			continue
		}
		beforeOK := i == 0 || !isAlphaNum(s[i-1])
		afterOK := i+2 == len(s) || !isAlphaNum(s[i+2])
		if beforeOK && afterOK {
			return true
		}
	}
	return false
}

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
