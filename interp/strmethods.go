package interp

import (
	"strconv"
	"strings"

	"github.com/belay-lang/belay/builtins"
	belayerr "github.com/belay-lang/belay/errors"
)

// This file executes the type-directed methods on built-in values (M10,
// session-44 decision 2). Dispatch is by the receiver's RUNTIME type, exactly
// as the C runtime's bel_dispatch does, so the checker's static view and both
// execution targets agree without the backends needing a type checker.
//
// All String operations are byte-level: a Belay string is a UTF-8 byte
// sequence, `len` is byte length, and `prefix`/`suffix` count bytes. The edge
// rule is pinned: n <= 0 yields "", n >= len yields the whole string.

// builtinReceiver names a value's built-in receiver type, if it has one.
func builtinReceiver(v Value) (string, bool) {
	switch v.(type) {
	case StringValue:
		return builtins.String, true
	case IntValue:
		return builtins.Int, true
	}
	return "", false
}

// callBuiltin applies one type-directed method to an evaluated receiver and
// evaluated arguments. A wrong method name or argument type is E_RUNTIME with
// the shared signature, matching the checker's E_TYPE shape.
func (in *Interp) callBuiltin(recv Value, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	recvType, _ := builtinReceiver(recv)
	m, ok := builtins.Lookup(recvType, method)
	if !ok {
		return nil, belayerr.Runtime(line, col,
			"value of type "+recvType+" has no method `"+method+"`", []string{
				"available methods on `" + recvType + "`: " + strings.Join(builtins.Names(recvType), ", "),
				"built-in methods resolve on the receiver's type",
			}...)
	}
	if len(args) != len(m.Params) {
		return nil, belayerr.Runtime(line, col,
			"`"+m.Signature()+"` expects "+strconv.Itoa(len(m.Params))+
				" argument(s), got "+strconv.Itoa(len(args)), []string{
				"signature: `" + m.Signature() + "`",
				"built-in method calls are positional",
			}...)
	}
	for i, want := range m.Params {
		if !builtinArgMatches(args[i], want) {
			return nil, belayerr.Runtime(line, col,
				"argument "+strconv.Itoa(i+1)+" to `"+m.Name+"` must be "+want+
					", got "+TypeName(args[i]), []string{
					"signature: `" + m.Signature() + "`",
				}...)
		}
	}

	switch recvType + "." + method {
	case "String.len":
		return IntValue(len(recv.(StringValue))), nil
	case "String.prefix":
		return StringValue(clampPrefix(string(recv.(StringValue)), int64(args[0].(IntValue)))), nil
	case "String.suffix":
		return StringValue(clampSuffix(string(recv.(StringValue)), int64(args[0].(IntValue)))), nil
	case "String.contains":
		return BoolValue(strings.Contains(string(recv.(StringValue)), string(args[0].(StringValue)))), nil
	case "String.quote":
		return StringValue(Quote(string(recv.(StringValue)))), nil
	case "String.html":
		return StringValue(htmlEscape(string(recv.(StringValue)))), nil
	case "String.split":
		return splitStringValue(string(recv.(StringValue)), string(args[0].(StringValue))), nil
	case "String.trim":
		return StringValue(trimString(string(recv.(StringValue)))), nil
	case "String.replace":
		return StringValue(replaceString(string(recv.(StringValue)),
			string(args[0].(StringValue)), string(args[1].(StringValue)))), nil
	case "String.starts_with":
		return BoolValue(strings.HasPrefix(string(recv.(StringValue)), string(args[0].(StringValue)))), nil
	case "String.ends_with":
		return BoolValue(strings.HasSuffix(string(recv.(StringValue)), string(args[0].(StringValue)))), nil
	case "String.upper":
		return StringValue(mapASCII(string(recv.(StringValue)), true)), nil
	case "String.lower":
		return StringValue(mapASCII(string(recv.(StringValue)), false)), nil
	case "Int.to_str":
		return StringValue(strconv.FormatInt(int64(recv.(IntValue)), 10)), nil
	case "Int.to_time_str":
		return StringValue(formatMillisUTC(int64(recv.(IntValue)))), nil
	}
	// The shared table and this switch must stay in step; reaching here is a
	// compiler bug, reported rather than guessed.
	return nil, belayerr.Runtime(line, col,
		"built-in method `"+method+"` has no interpreter implementation",
		"this is a compiler bug: the method table and the interpreter disagree")
}

// builtinArgMatches checks one evaluated argument against a shared-table
// parameter type name.
func builtinArgMatches(v Value, want string) bool {
	switch want {
	case builtins.Int:
		_, ok := v.(IntValue)
		return ok
	case builtins.String:
		_, ok := v.(StringValue)
		return ok
	}
	return false
}

// clampPrefix returns the first n bytes of s. n <= 0 is empty; n >= len(s) is
// the whole string. The C runtime implements the same clamp.
func clampPrefix(s string, n int64) string {
	if n <= 0 {
		return ""
	}
	if n >= int64(len(s)) {
		return s
	}
	return s[:n]
}

// clampSuffix returns the last n bytes of s, with the same clamp rule.
func clampSuffix(s string, n int64) string {
	if n <= 0 {
		return ""
	}
	if n >= int64(len(s)) {
		return s
	}
	return s[int64(len(s))-n:]
}

// splitStringValue is `s.split(sep)`, byte-level (M17b). The pinned edge rules
// match the C runtime exactly:
//
//   - a non-empty separator splits on every non-overlapping occurrence, so an
//     empty receiver yields one empty piece (`""` -> `[""]`);
//   - an empty separator yields one element per BYTE (`"ab"` -> `["a","b"]`),
//     and an empty receiver yields the empty list.
//
// Working per byte keeps UTF-8 opaque: a multi-byte character splits into its
// component bytes under the empty separator, exactly as `len` counts them.
func splitStringValue(s, sep string) ListValue {
	if sep == "" {
		out := make(ListValue, len(s))
		for i := 0; i < len(s); i++ {
			out[i] = StringValue(s[i : i+1])
		}
		return out
	}
	parts := strings.Split(s, sep)
	out := make(ListValue, len(parts))
	for i, p := range parts {
		out[i] = StringValue(p)
	}
	return out
}

// trimString cuts the ASCII whitespace set ` `, `\t`, `\n`, `\r` from both ends.
// It is ASCII-only by rule (M17b): Unicode whitespace and case mapping are
// locale-dependent and deferred.
func trimString(s string) string {
	return strings.Trim(s, " \t\n\r")
}

// replaceString replaces every non-overlapping occurrence of from with to,
// left to right. An empty `from` returns the receiver unchanged, which pins the
// one degenerate case the C runtime must match (Go's ReplaceAll would insert
// `to` at every byte boundary instead).
func replaceString(s, from, to string) string {
	if from == "" {
		return s
	}
	return strings.ReplaceAll(s, from, to)
}

// mapASCII upper/lower-cases ASCII letters only (M17b). Non-ASCII bytes pass
// through unchanged: UTF-8 case mapping is locale-dependent and deferred.
func mapASCII(s string, upper bool) string {
	b := []byte(s)
	for i, c := range b {
		if upper {
			if c >= 'a' && c <= 'z' {
				b[i] = c - ('a' - 'A')
			}
		} else if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// htmlEscape is the htmx escape verb's byte operation (htmx-door chain,
// increment 3). It HTML-entity-escapes the five metacharacters `<`, `>`, `&`,
// `"`, and `'` in ONE pass, matching Go's html.EscapeString semantics: each
// byte is replaced at most once, so `&amp;` escapes to `&amp;amp;` and the
// idempotence is visible, never silent. Every other byte passes through
// unchanged (UTF-8 stays opaque, exactly like the rest of the String surface).
func htmlEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&#34;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
