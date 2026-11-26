// Package builtins is the single source of truth for the type-directed methods
// on Belay's built-in values (M10, session-44 decision 2).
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
// render integers without a capability.
package builtins

import (
	"sort"
	"strings"
)

// Built-in receiver type names. These are canonical spellings: `Tainted<String>`
// is a different type and does not resolve here.
const (
	String = "String"
	Int    = "Int"
	Bool   = "Bool"
)

// Method is one type-directed method signature.
type Method struct {
	Recv   string   // receiver type: String or Int
	Name   string   // method name
	Params []string // parameter types, in order
	Return string   // result type
}

// Methods is the complete built-in method table. Keep it sorted by receiver
// then name: diagnostics list methods in table order.
var Methods = []Method{
	{Recv: String, Name: "contains", Params: []string{String}, Return: Bool},
	{Recv: String, Name: "len", Return: Int},
	{Recv: String, Name: "prefix", Params: []string{Int}, Return: String},
	{Recv: String, Name: "quote", Return: String},
	{Recv: String, Name: "suffix", Params: []string{Int}, Return: String},
	{Recv: Int, Name: "to_str", Return: String},
}

// Lookup returns the method with the given receiver type and name.
func Lookup(recv, name string) (Method, bool) {
	for _, m := range Methods {
		if m.Recv == recv && m.Name == name {
			return m, true
		}
	}
	return Method{}, false
}

// IsRecv reports whether recv names a built-in receiver type.
func IsRecv(recv string) bool {
	return recv == String || recv == Int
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

// Names returns the method names available on recv, sorted.
func Names(recv string) []string {
	var out []string
	for _, m := range Methods {
		if m.Recv == recv {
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
	}
	return "arg" + string(rune('1'+i))
}
