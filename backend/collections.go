package backend

import (
	"fmt"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// This file lowers M15 collections to C: list and map literals, comprehensions,
// and the dispatch of collection methods through the runtime's tag-based
// bel_dispatch. Evaluation order matches interp exactly: a list's elements left
// to right; a map's key then value per pair in source order; a comprehension's
// source once, then (per element) the filter and the body. Every collection is
// allocated with malloc and never freed, like every other value.

// listLiteral lowers `[a, b, c]`. An empty literal uses the runtime's empty
// constructor so no zero-length array is declared.
func (fe *fnEmitter) listLiteral(x *syntax.ListExpr) string {
	if len(x.Elems) == 0 {
		return "bel_list_empty(NULL)"
	}
	vals := fe.args(x.Elems)
	arr := fmt.Sprintf("la%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", arr, len(vals), strings.Join(vals, ", "))
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_list(NULL, %s, %d);\n", t, arr, len(vals))
	return t
}

// mapLiteral lowers `[k: v, ...]`. Keys and values are emitted into parallel
// arrays in source order; the runtime copies them, preserving insertion order
// and the last-wins duplicate-key rule. `[:]` is `bel_map(NULL, NULL, NULL, 0)`.
func (fe *fnEmitter) mapLiteral(x *syntax.MapExpr) string {
	if len(x.Entries) == 0 {
		return "bel_map(NULL, NULL, NULL, 0)"
	}
	keys := make([]string, len(x.Entries))
	vals := make([]string, len(x.Entries))
	for i, e := range x.Entries {
		keys[i] = fe.expr(e.Key)
		vals[i] = fe.expr(e.Value)
	}
	keyArr := fmt.Sprintf("mk%d", fe.arrs)
	valArr := fmt.Sprintf("mv%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", keyArr, len(keys), strings.Join(keys, ", "))
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", valArr, len(vals), strings.Join(vals, ", "))
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_map(NULL, %s, %s, %d);\n", t, keyArr, valArr, len(keys))
	return t
}

// forStmt lowers one loop statement (IT-1) to a real C loop, mirroring
// interp.evalFor exactly: the collection form iterates a List in order or a
// Map's (key, value) pairs in insertion order, charging one tick per element
// at the loop header; the counted form iterates the half-open range [lo, hi)
// with the `at_most(N)` bound. The source and range guards are runtime helpers
// that fail closed with the same diagnostic as the interpreter. IT-2's
// bel_rt_loop_trips affordability-checks the declared header budget before the
// first body step and refuses a trip count above it
// (LoopError.bound_exceeded); it never truncates. The body's own work still
// charges global fuel, so a body can exhaust fuel mid-loop (P7-013).
func (fe *fnEmitter) forStmt(x *syntax.ForStmt) {
	if x == nil {
		return
	}
	if x.Kind == syntax.ForCounted {
		lo := fe.expr(x.Lo)
		hi := fe.expr(x.Hi)
		loName := fe.newLocal()
		hiName := fe.newLocal()
		fmt.Fprintf(fe.w, "  int64_t %s = bel_rt_expect_int(g, %s, %d, %d);\n",
			loName, lo, x.Line, x.Col)
		fmt.Fprintf(fe.w, "  int64_t %s = bel_rt_expect_int(g, %s, %d, %d);\n",
			hiName, hi, x.Line, x.Col)
		if x.Bound == nil {
			// The checker rejects this as E_LOOP_UNBOUNDED. An unchecked
			// program still refuses at run: never emit an unbounded loop.
			fmt.Fprintf(fe.w, "  bel_rt_loop_unbounded(g, %d, %d);\n", x.Line, x.Col)
			return
		}
		bound := fe.expr(x.Bound)
		boundName := fe.newLocal()
		fmt.Fprintf(fe.w, "  int64_t %s = bel_rt_expect_int(g, %s, %d, %d);\n",
			boundName, bound, x.Line, x.Col)
		// IT-2: the runtime helper reserves the declared bound before the
		// first body step and fails closed if the trip count exceeds it. It
		// returns the clamped trips; the loop never truncates.
		trips := fe.newLocal()
		fmt.Fprintf(fe.w, "  int64_t %s = bel_rt_loop_trips(g, %s, %s, %s, %d, %d);\n",
			trips, loName, hiName, boundName, x.Line, x.Col)
		idx := fe.newLocal()
		fmt.Fprintf(fe.w, "  { int64_t %s; for (%s = 0; %s < %s; %s++) {\n",
			idx, idx, idx, trips, idx)
		fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", x.Line, x.Col)
		iv := fe.newLocal()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_int(NULL, %s + %s);\n", iv, loName, idx)
		fe.withScope(func() {
			fe.env[x.Var] = iv
			fe.loopBody(x.Body)
		})
		fmt.Fprintf(fe.w, "  } }\n")
		return
	}

	src := fe.expr(x.Source)
	srcName := fe.newLocal()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_expect_collection(g, %s, %d, %d);\n",
		srcName, src, x.Line, x.Col)
	idx := fe.newLocal()

	// List branch: one element binder, in order.
	fmt.Fprintf(fe.w, "  if (%s.tag == BEL_LIST) {\n", srcName)
	fmt.Fprintf(fe.w, "  { int %s; for (%s = 0; %s < %s.nitems; %s++) {\n",
		idx, idx, idx, srcName, idx)
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", x.Line, x.Col)
	item := fe.newLocal()
	fmt.Fprintf(fe.w, "  bel_val %s = %s.items[%s];\n", item, srcName, idx)
	fe.withScope(func() {
		fe.env[x.Var] = item
		if x.Var2 != "" {
			// A two-binder loop over a List cannot reach here through the
			// checker; binding Unit keeps an unchecked program compilable.
			u := fe.newLocal()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_unit(NULL);\n", u)
			fe.env[x.Var2] = u
		}
		fe.loopBody(x.Body)
	})
	fmt.Fprintf(fe.w, "  } }\n")

	// Map branch: parallel key/value arrays, insertion order.
	fmt.Fprintf(fe.w, "  } else {\n")
	fmt.Fprintf(fe.w, "  { int %s; for (%s = 0; %s < %s.nmap; %s++) {\n",
		idx, idx, idx, srcName, idx)
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", x.Line, x.Col)
	key := fe.newLocal()
	val := fe.newLocal()
	fmt.Fprintf(fe.w, "  bel_val %s = %s.keys[%s];\n", key, srcName, idx)
	fmt.Fprintf(fe.w, "  bel_val %s = %s.values[%s];\n", val, srcName, idx)
	fe.withScope(func() {
		fe.env[x.Var] = key
		if x.Var2 != "" {
			fe.env[x.Var2] = val
		}
		fe.loopBody(x.Body)
	})
	fmt.Fprintf(fe.w, "  } }\n")
	fmt.Fprintf(fe.w, "  }\n")
}

// loopBody emits a loop body's statements and discards any trailing value.
// A checker-accepted loop body is effect-only; discarding a stray result keeps
// an unchecked program's emission valid and matches interp.evalBodyValue,
// which evaluates the result and drops it.
func (fe *fnEmitter) loopBody(b *syntax.Body) {
	if b == nil {
		return
	}
	fe.stmts(b.Stmts)
	if b.HasResult {
		v := fe.expr(b.Result)
		fmt.Fprintf(fe.w, "  (void)%s;\n", v)
	}
}

// comprehension lowers `[body for x in source where cond]` (list) and
// `[body for k, v in source where cond]` (map) to a C loop that filters and
// maps in one pass. The source kind is dispatched at run time (the checker
// already typed it): a map source iterates its entries in INSERTION order via
// bel_map_keys/bel_map_values, a list source iterates its items. Each entry
// charges one tick, then the filter and body charge their own, exactly as the
// interpreter.
func (fe *fnEmitter) comprehension(x *syntax.ComprehensionExpr) string {
	src := fe.expr(x.Source)
	srcName := fe.newLocal()
	keysName := fe.newLocal()
	valsName := fe.newLocal()
	countName := fe.newLocal()
	idxName := fe.newLocal()
	itemName := fe.newLocal()
	valName := fe.newLocal()
	acc := fe.temp()

	fmt.Fprintf(fe.w, "  bel_val %s = %s;\n", srcName, src)
	fmt.Fprintf(fe.w, "  (void)bel_rt_expect_collection(g, %s, %d, %d);\n", srcName, x.Line, x.Col)
	fmt.Fprintf(fe.w, "  bel_val %s; bel_val %s; int %s;\n", keysName, valsName, countName)
	fmt.Fprintf(fe.w, "  if (%s.tag == BEL_MAP) {\n", srcName)
	fmt.Fprintf(fe.w, "  %s = bel_map_keys(g, %s, %d, %d);\n", keysName, srcName, x.Line, x.Col)
	fmt.Fprintf(fe.w, "  %s = bel_map_values(g, %s, %d, %d);\n", valsName, srcName, x.Line, x.Col)
	fmt.Fprintf(fe.w, "  %s = %s.nmap;\n", countName, srcName)
	fmt.Fprintf(fe.w, "  } else {\n")
	fmt.Fprintf(fe.w, "  %s = %s; %s = %s; %s = %s.nitems;\n",
		keysName, srcName, valsName, srcName, countName, srcName)
	fmt.Fprintf(fe.w, "  }\n")
	fmt.Fprintf(fe.w, "  bel_val %s = bel_list_empty(NULL);\n", acc)
	fmt.Fprintf(fe.w, "  { int %s; for (%s = 0; %s < %s; %s++) {\n",
		idxName, idxName, idxName, countName, idxName)
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", x.Line, x.Col)
	fmt.Fprintf(fe.w, "  bel_val %s = %s.items[%s];\n", itemName, keysName, idxName)

	fe.withScope(func() {
		fe.env[x.Var] = itemName
		if x.Var2 != "" {
			fmt.Fprintf(fe.w, "  bel_val %s = %s.items[%s];\n", valName, valsName, idxName)
			fe.env[x.Var2] = valName
		}
		if x.Where != nil {
			cond := fe.expr(x.Where)
			fmt.Fprintf(fe.w, "  if (bel_cond(g, %s, %d, %d)) {\n", cond, x.Line, x.Col)
		} else {
			fmt.Fprintf(fe.w, "  {\n")
		}
		body := fe.expr(x.Body)
		fmt.Fprintf(fe.w, "  %s = bel_list_append(g, %s, %s, %d, %d);\n",
			acc, acc, body, x.Line, x.Col)
		fmt.Fprintf(fe.w, "  }\n")
	})
	fmt.Fprintf(fe.w, "  } }\n")
	return acc
}
