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
		return "bel_list_empty()"
	}
	vals := fe.args(x.Elems)
	arr := fmt.Sprintf("la%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", arr, len(vals), strings.Join(vals, ", "))
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_list(%s, %d);\n", t, arr, len(vals))
	return t
}

// mapLiteral lowers `[k: v, ...]`. Keys and values are emitted into parallel
// arrays in source order; the runtime copies them, preserving insertion order
// and the last-wins duplicate-key rule. `[:]` is `bel_map(NULL, NULL, 0)`.
func (fe *fnEmitter) mapLiteral(x *syntax.MapExpr) string {
	if len(x.Entries) == 0 {
		return "bel_map(NULL, NULL, 0)"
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
	fmt.Fprintf(fe.w, "  bel_val %s = bel_map(%s, %s, %d);\n", t, keyArr, valArr, len(keys))
	return t
}

// comprehension lowers `[body for x in source where cond]` to a C loop that
// filters and maps in one pass. The source is checked to be a list by the
// runtime (E_RUNTIME on a mismatch); each element charges one tick, then the
// filter and body expressions charge their own, exactly as the interpreter.
func (fe *fnEmitter) comprehension(x *syntax.ComprehensionExpr) string {
	src := fe.expr(x.Source)
	srcName := fe.newLocal()
	idxName := fe.newLocal()
	itemName := fe.newLocal()
	acc := fe.temp()

	fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_expect_list(g, %s, %d, %d);\n",
		srcName, src, x.Line, x.Col)
	fmt.Fprintf(fe.w, "  bel_val %s = bel_list_empty();\n", acc)
	fmt.Fprintf(fe.w, "  { int %s; for (%s = 0; %s < %s.nitems; %s++) {\n",
		idxName, idxName, idxName, srcName, idxName)
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", x.Line, x.Col)
	fmt.Fprintf(fe.w, "  bel_val %s = %s.items[%s];\n", itemName, srcName, idxName)

	fe.withScope(func() {
		fe.env[x.Var] = itemName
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
