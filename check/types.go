// Package check implements Belay's M2 body checker: a small, bidirectional,
// simply-typed pass over function and route bodies, plus effect recording for
// capability parameters and reporting for typed holes.
//
// The design stance is deliberate. Bodies are boring: no operators, no
// generics inference, no dependent types. Dependently typed material lives in
// signatures and laws, where a human reviews it. Capability method calls return
// an opaque Unknown type that unifies with anything, because the standard
// library and foreign interfaces do not exist yet. Holes are reported, never
// filled.
package check

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Type is a semantic body type. M2 types are canonical renderings compared for
// equality, plus one sentinel: Unknown. Unknown is the opaque result of a
// capability (or other unresolved) method call; it unifies with every type, so
// an unknown result never produces a false type error before stdlib signatures
// exist.
type Type struct {
	Text    string // canonical rendering, e.g. `Report<Private>`
	Unknown bool   // opaque: unifies with everything
}

// UnknownType returns the opaque type sentinel.
func UnknownType() Type { return Type{Unknown: true} }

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
