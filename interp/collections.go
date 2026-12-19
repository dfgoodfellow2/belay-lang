package interp

import (
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/builtins"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file is M15's runtime half for collections: list and map literals,
// comprehensions, and the type-directed collection methods. The interpreter and
// the C runtime implement exactly these rules, which the differential suite
// pins byte-identical.
//
// Collections are values with no runtime taint tag: element taint is a static
// property of `List<Tainted<T>>` / `Map<K, Tainted<V>>` and is erased at run
// time, exactly as for scalar taint. `push` and `set` are immutable: they
// return a NEW collection and leave the receiver untouched, matching records.

// evalList evaluates a list literal left to right.
func (in *Interp) evalList(env *Env, x *syntax.ListExpr) (Value, *belayerr.Err) {
	items := make(ListValue, len(x.Elems))
	for i, e := range x.Elems {
		v, err := in.eval(env, e)
		if err != nil {
			return nil, err
		}
		items[i] = v
	}
	return items, nil
}

// evalMap evaluates a map literal pair by pair, key before value, in source
// order. A duplicate literal key is last-wins at its SORTED position: the result
// is one entry per distinct key, ordered by the key's canonical order (the Map
// semantic — sorted-key iteration).
func (in *Interp) evalMap(env *Env, x *syntax.MapExpr) (Value, *belayerr.Err) {
	m := make(MapValue, 0, len(x.Entries))
	for _, e := range x.Entries {
		k, err := in.eval(env, e.Key)
		if err != nil {
			return nil, err
		}
		v, err := in.eval(env, e.Value)
		if err != nil {
			return nil, err
		}
		m = mapSetValue(m, k, v)
	}
	if m == nil {
		m = MapValue{}
	}
	return m, nil
}

// evalComprehension evaluates `[body for x in source where cond]` in one pass:
// for each source element, define x, run the filter (when present), and, if it
// holds, evaluate the body and append it. The filter is an ordinary Bool body
// expression (M7 operators allowed) — DATA FILTERING, not control flow: a
// comprehension produces a value and never branches control. This is the
// deliberate distinction from `when`, whose condition is a citation.
//
// Every element charges one fuel tick at the comprehension's position, in
// addition to the filter/body expression ticks, matching the C loop.
func (in *Interp) evalComprehension(env *Env, x *syntax.ComprehensionExpr) (Value, *belayerr.Err) {
	src, err := in.eval(env, x.Source)
	if err != nil {
		return nil, err
	}
	child := NewEnv(env)
	out := make(ListValue, 0)
	// One tick per entry (the loop precedent), independent of source kind.
	emit := func() *belayerr.Err {
		if err := in.tick(x.Line, x.Col); err != nil {
			return err
		}
		if x.Where != nil {
			w, err := in.eval(child, x.Where)
			if err != nil {
				return err
			}
			b, ok := w.(BoolValue)
			if !ok {
				return belayerr.Runtime(x.Line, x.Col,
					"comprehension filter must be Bool, got "+TypeName(w),
					"the `where` clause filters data: `[x for x in xs where is_positive(x)]`",
					"combine filters with `and`, `or`, and `implies`")
			}
			if !bool(b) {
				return nil
			}
		}
		v, err := in.eval(child, x.Body)
		if err != nil {
			return err
		}
		out = append(out, v)
		return nil
	}
	switch s := src.(type) {
	case ListValue:
		if x.Var2 != "" {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"a list comprehension takes one binder, got two",
				"`[x for x in xs]`; only a Map source binds `for k, v in m`")
		}
		for _, item := range s {
			child.Define(x.Var, item)
			if err := emit(); err != nil {
				return nil, err
			}
		}
	case MapValue:
		if x.Var2 == "" {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"a map comprehension binds both key and value",
				"`[v for k, v in m]`; a list source takes one binder")
		}
		for _, e := range s {
			child.Define(x.Var, e.Key)
			child.Define(x.Var2, e.Value)
			if err := emit(); err != nil {
				return nil, err
			}
		}
	default:
		return nil, belayerr.Runtime(x.Line, x.Col,
			"comprehension source must be a List or Map, got "+TypeName(src),
			"a comprehension is `[expr for x in xs]` or `[expr for k, v in m]`",
			"bind the source as a List<T> or Map<K, V> first")
	}
	return out, nil
}

// collectionReceiver names a value's collection receiver type, if it has one.
func collectionReceiver(v Value) (string, bool) {
	switch v.(type) {
	case ListValue:
		return builtins.List, true
	case MapValue:
		return builtins.Map, true
	case SetValue:
		return builtins.Set, true
	}
	return "", false
}

// callCollection applies one type-directed collection method. Dispatch is by
// the receiver's runtime tag, exactly as the checker's static view and the C
// runtime's bel_collection_call. A wrong name, arity, or argument type is a
// structured E_RUNTIME (the checker already typed those; reaching one means it
// was bypassed). Data-dependent LOOKUPS are different (M16): an out-of-range
// index, an empty `first()`, and a missing map key return `Result.err(...)`
// values — expected failures, not crashes.
func (in *Interp) callCollection(recv Value, kind, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	m, ok := builtins.Lookup(kind, method)
	if !ok {
		return nil, belayerr.Runtime(line, col,
			"value of type "+kind+" has no method `"+method+"`", []string{
				"available methods on `" + kind + "`: " + strings.Join(builtins.Names(kind), ", "),
				"collection methods resolve on the receiver's type",
			}...)
	}
	if len(args) != len(m.Params) {
		return nil, belayerr.Runtime(line, col,
			"`"+m.Signature()+"` expects "+strconv.Itoa(len(m.Params))+
				" argument(s), got "+strconv.Itoa(len(args)), []string{
				"signature: `" + m.Signature() + "`",
				"collection method calls are positional",
			}...)
	}

	switch kind {
	case builtins.List:
		list := recv.(ListValue)
		switch method {
		case "len", "count":
			return IntValue(len(list)), nil
		case "push":
			out := make(ListValue, len(list), len(list)+1)
			copy(out, list)
			out = append(out, args[0])
			return out, nil
		case "concat":
			r, ok := args[0].(ListValue)
			if !ok {
				return nil, belayerr.Runtime(line, col,
					"`concat` expects a List, got "+TypeName(args[0]))
			}
			out := make(ListValue, 0, len(list)+len(r))
			out = append(out, list...)
			out = append(out, r...)
			return out, nil
		case "sort":
			// STABLE sort over the Ordered domain (the checker proved the
			// element type). Insertion-style stability via SliceStable keeps
			// equal elements in positional order.
			out := make(ListValue, len(list))
			copy(out, list)
			sort.SliceStable(out, func(i, j int) bool { return keyCompare(out[i], out[j]) < 0 })
			return out, nil
		case "join":
			// M17b: `List<String>.join(sep)`. The checker proved the element
			// type; a runtime mismatch means the check was bypassed, so it is
			// reported with the offending index.
			sep, ok := args[0].(StringValue)
			if !ok {
				return nil, belayerr.Runtime(line, col,
					"`join` expects a String separator, got "+TypeName(args[0]),
					"signature: `List.join(sep: String) -> String`")
			}
			var b strings.Builder
			for i, v := range list {
				s, ok := v.(StringValue)
				if !ok {
					return nil, belayerr.Runtime(line, col,
						"`join` requires a List<String>; element "+strconv.Itoa(i)+
							" is "+TypeName(v), []string{
							"`join(sep)` concatenates String elements",
							"map the elements to String first, e.g. `[x.to_str() for x in xs]`",
						}...)
				}
				if i > 0 {
					b.WriteString(string(sep))
				}
				b.WriteString(string(s))
			}
			return StringValue(b.String()), nil
		case "get":
			idx, ok := args[0].(IntValue)
			if !ok {
				return nil, belayerr.Runtime(line, col,
					"`get` expects an Int index, got "+TypeName(args[0]),
					"signature: `List.get(index: Int)`")
			}
			i := int64(idx)
			if i < 0 || i >= int64(len(list)) {
				// Expected failure: the index is data, so a miss is a value.
				return resultErr("out_of_bounds"), nil
			}
			return resultOK(list[i]), nil
		case "first":
			if len(list) == 0 {
				// Expected failure: emptiness is data, so a miss is a value.
				return resultErr("empty"), nil
			}
			return resultOK(list[0]), nil
		case "sum":
			var total int64
			for i, v := range list {
				n, ok := v.(IntValue)
				if !ok {
					return nil, belayerr.Runtime(line, col,
						"sum requires Int elements, got "+TypeName(v)+" at index "+strconv.Itoa(i), []string{
							"`sum()` aggregates `List<Int>`",
							"map the elements to Int first, or use `count()` for cardinality",
						}...)
				}
				total = int64(uint64(total) + uint64(n))
			}
			return IntValue(total), nil
		case "avg", "min", "max":
			// IT-3: the reduction family beside `sum`. The empty list has no
			// value, so it is `Result.err(LookupError.empty)` — never a
			// sentinel (Q4). `avg` is `sum / count` with Go's truncation
			// toward zero (Q6), documented, not "mathematically exact".
			// EG-3 generalizes `min`/`max` to the runtime-pinned Ordered
			// fragment: Int and String byte order.
			if len(list) == 0 {
				return resultErr("empty"), nil
			}
			if method == "avg" {
				var total int64
				for i, v := range list {
					n, ok := v.(IntValue)
					if !ok {
						return nil, belayerr.Runtime(line, col,
							"avg requires Int elements, got "+TypeName(v)+" at index "+strconv.Itoa(i), []string{
								"`avg()` aggregates `List<Int>`",
								"map the elements to Int first, or use `count()` for cardinality",
							}...)
					}
					total = int64(uint64(total) + uint64(n))
				}
				return resultOK(IntValue(total / int64(len(list)))), nil
			}
			best := list[0]
			bestInt, isInt := best.(IntValue)
			bestStr, isStr := best.(StringValue)
			if !isInt && !isStr {
				return nil, belayerr.Runtime(line, col,
					method+" cannot order "+TypeName(best)+" at index 0", []string{
						"`min()`/`max()` order Int or String elements (the runtime-pinned Ordered fragment)",
						"a user Ordered type needs a compiled comparison",
					}...)
			}
			for i := 1; i < len(list); i++ {
				v := list[i]
				if isInt {
					n, ok := v.(IntValue)
					if !ok {
						return nil, belayerr.Runtime(line, col,
							method+" requires Int elements, got "+TypeName(v)+" at index "+strconv.Itoa(i),
							"`"+method+"()` elements must share one Ordered type")
					}
					if (method == "min" && n < bestInt) || (method == "max" && n > bestInt) {
						best = v
						bestInt = n
					}
					continue
				}
				s, ok := v.(StringValue)
				if !ok {
					return nil, belayerr.Runtime(line, col,
						method+" requires String elements, got "+TypeName(v)+" at index "+strconv.Itoa(i),
						"`"+method+"()` elements must share one Ordered type")
				}
				if (method == "min" && string(s) < string(bestStr)) || (method == "max" && string(s) > string(bestStr)) {
					best = v
					bestStr = s
				}
			}
			return resultOK(best), nil
		}
	case builtins.Map:
		mv := recv.(MapValue)
		switch method {
		case "len":
			return IntValue(len(mv)), nil
		case "get":
			i := mapKeyIndex(mv, args[0])
			if i < 0 {
				// Expected failure: the key is data, so a miss is a value.
				return resultErr("missing_key"), nil
			}
			return resultOK(mv[i].Value), nil
		case "contains":
			// R3a: O(n) CPU, O(1) fuel (one tick per call, not per key).
			return BoolValue(mapKeyIndex(mv, args[0]) >= 0), nil
		case "set":
			return mapSetValue(mv, args[0], args[1]), nil
		case "merge":
			// Right-wins: for a key in both maps, the argument's value wins (the
			// family duplicate rule, applied at the sorted position). Left-wins
			// is `b.merge(a)`; merge_with is a named future.
			r, ok := args[0].(MapValue)
			if !ok {
				return nil, belayerr.Runtime(line, col,
					"`merge` expects a Map, got "+TypeName(args[0]))
			}
			out := make(MapValue, len(mv), len(mv)+len(r))
			copy(out, mv)
			for _, e := range r {
				out = mapSetValue(out, e.Key, e.Value)
			}
			return out, nil
		case "keys":
			out := make(ListValue, len(mv))
			for i, e := range mv {
				out[i] = e.Key
			}
			return out, nil
		case "values":
			out := make(ListValue, len(mv))
			for i, e := range mv {
				out[i] = e.Value
			}
			return out, nil
		}
	case builtins.Set:
		sv := MapValue(recv.(SetValue))
		switch method {
		case "contains":
			// R3b: a set is a map with Unit values; membership is key lookup.
			return BoolValue(mapKeyIndex(sv, args[0]) >= 0), nil
		case "insert":
			// Immutable: insert returns a NEW set; the receiver is unchanged.
			return SetValue(mapSetValue(sv, args[0], UnitValue{})), nil
		case "union":
			// Dedupe is natural: insert every right element into a copy of left
			// (sorted, first-occurrence via the Map key rule).
			r, ok := args[0].(SetValue)
			if !ok {
				return nil, belayerr.Runtime(line, col,
					"`union` expects a Set, got "+TypeName(args[0]))
			}
			out := make(SetValue, len(sv), len(sv)+len(r))
			copy(out, sv)
			for _, e := range r {
				out = SetValue(mapSetValue(MapValue(out), e.Key, UnitValue{}))
			}
			return out, nil
		case "len":
			return IntValue(len(sv)), nil
		case "to_list":
			out := make(ListValue, len(sv))
			for i, e := range sv {
				out[i] = e.Key
			}
			return out, nil
		}
	}
	// The shared table and this switch must stay in step; reaching here is a
	// compiler bug, reported rather than guessed.
	return nil, belayerr.Runtime(line, col,
		"collection method `"+method+"` has no interpreter implementation",
		"this is a compiler bug: the method table and the interpreter disagree")
}

// mapKeyIndex returns the position of key in m, or -1. Keys are compared by
// keyEqual: scalars by value, flat records structurally (RK-1).
func mapKeyIndex(m MapValue, key Value) int {
	for i, e := range m {
		if keyEqual(e.Key, key) {
			return i
		}
	}
	return -1
}

// mapSetValue returns a new map with key mapped to val. An existing key keeps
// its insertion position; a new key is appended.
func mapSetValue(m MapValue, key, val Value) MapValue {
	out := make(MapValue, len(m), len(m)+1)
	copy(out, m)
	for i := range out {
		c := keyCompare(key, out[i].Key)
		if c == 0 {
			out[i].Value = val
			return out
		}
		if c < 0 {
			out = append(out, MapEntryValue{})
			copy(out[i+1:], out[i:])
			out[i] = MapEntryValue{Key: key, Value: val}
			return out
		}
	}
	return append(out, MapEntryValue{Key: key, Value: val})
}

// keyCompare orders two map keys by the key type's canonical order (the sorted
// Map semantic): Int numeric, String/Atom byte-lexicographic, Bool false<true,
// Unit trivial, Decimal by value (N, then Scale on equal N — two decimals that
// share an unscaled N are distinct keys exactly as keyEqual sees them). Keys
// are homogeneous per map, so a cross-type pair returns 0 (the checker never
// produces one).
func keyCompare(a, b Value) int {
	switch av := a.(type) {
	case IntValue:
		bv, ok := b.(IntValue)
		if !ok {
			return 0
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
		return 0
	case StringValue:
		bv, ok := b.(StringValue)
		if !ok {
			return 0
		}
		return strings.Compare(string(av), string(bv))
	case AtomValue:
		bv, ok := b.(AtomValue)
		if !ok {
			return 0
		}
		return strings.Compare(string(av), string(bv))
	case BoolValue:
		bv, ok := b.(BoolValue)
		if !ok {
			return 0
		}
		if av == bv {
			return 0
		}
		if !bool(av) {
			return -1
		}
		return 1
	case UnitValue:
		return 0
	case DecimalValue:
		bv, ok := b.(DecimalValue)
		if !ok {
			return 0
		}
		if av.N < bv.N {
			return -1
		}
		if av.N > bv.N {
			return 1
		}
		// Scale-aware (pass-13 Candidate-1): keys with equal N but different
		// scales are distinct values (`1.25` vs `0.125`), so Scale breaks the
		// tie. This keeps keyCompare consistent with keyEqual, which compares
		// both fields; the N-only compare silently shadowed the smaller-scale
		// key on the Map<Unknown, _> construction path.
		if av.Scale < bv.Scale {
			return -1
		}
		if av.Scale > bv.Scale {
			return 1
		}
		return 0
	case *RecordValue:
		// RK-1: a flat record key orders by structural-lexicographic compare
		// over its declared fields, each field's own canonical order. Different
		// record types never compare (keys are homogeneous per map).
		bv, ok := b.(*RecordValue)
		if !ok || av.Type != bv.Type {
			return 0
		}
		for _, name := range av.Order {
			if c := keyCompare(av.Fields[name], bv.Fields[name]); c != 0 {
				return c
			}
		}
		return 0
	}
	return 0
}

// keyEqual compares two map keys: scalars by value, records structurally (same
// type required, fields equal field-by-field).
func keyEqual(a, b Value) bool {
	switch av := a.(type) {
	case IntValue:
		bv, ok := b.(IntValue)
		return ok && av == bv
	case StringValue:
		bv, ok := b.(StringValue)
		return ok && av == bv
	case AtomValue:
		bv, ok := b.(AtomValue)
		return ok && av == bv
	case BoolValue:
		bv, ok := b.(BoolValue)
		return ok && av == bv
	case UnitValue:
		_, ok := b.(UnitValue)
		return ok
	case DecimalValue:
		bv, ok := b.(DecimalValue)
		return ok && av == bv
	case *RecordValue:
		// RK-1: structural equality; a different record type is unequal even
		// with matching field values.
		bv, ok := b.(*RecordValue)
		if !ok || av == nil || bv == nil || av.Type != bv.Type || len(av.Fields) != len(bv.Fields) {
			return false
		}
		for name, f := range av.Fields {
			bf, ok := bv.Fields[name]
			if !ok || !keyEqual(f, bf) {
				return false
			}
		}
		return true
	}
	return false
}
