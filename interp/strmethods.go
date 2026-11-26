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
	case "Int.to_str":
		return StringValue(strconv.FormatInt(int64(recv.(IntValue)), 10)), nil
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
