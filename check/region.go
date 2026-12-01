package check

import (
	"fmt"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file is the checker half of the memory-arc arena (M-arc②).
//
// The rule is confinement, not ownership: a region-owned value may be read and
// copied out, but it may not be retained past the region's free. Region
// membership is FLOW-TRACKED (Q-A): no new type syntax. A `let` whose
// initializer is `a.copy(v)` (or `a.alloc(n)`) binds a symbol tagged `@a`; a
// plain constructor from it produces a GC value (the copy-out rule). The
// one-directional escape rule is the same shape as DbScope's (`check/scope.go`).
//
// Storage in v1 (Q-J) is limited to locals of the body that owns the arena and
// to a flat record obtained by `a.copy(record)`. Everything else — a return, a
// GC record field, a call argument, a container element, a channel send, a
// spawn argument, a DB write, an audit record — is a sink:
//
//	E_REGION_ESCAPE     a region value retained past its region
//	E_REGION_CONTAINER  a region value tucked into a List/Map (phase a)
//	E_REGION_DEAD       a read/alloc after free_region (and double free)
//	E_REGION_QUOTA      a quota or allocation beyond the sealed posture
//	E_REGION_FORGE      an Arena named or constructed outside arena.new
//
// The checker proves the common case; the interpreter's registry and the
// copy-on-boundary rule are the runtime belt (docs/MEMORY-AUDIT.md).

// regionCheck is one arena's check-time state: its quota, how much straight-line
// literal allocation has consumed (for the static fold, never the mechanism),
// and its liveness. A dead region refuses further reads and allocations at
// check time; the runtime registry is the belt for what a branch join hides.
type regionCheck struct {
	quota    int64
	used     int64
	unknown  bool // a symbolic-size allocation happened; stop folding
	dead     bool
	site     string
	freeSite string
}

// regionAt renders a check-time site.
func regionAt(line, col int) string { return fmt.Sprintf("%d:%d", line, col) }

// arenaCapability reports whether head names an ArenaCapability binding.
func (c *checker) arenaCapability(scope *Scope, head string) bool {
	sym, ok := scope.Lookup(head)
	if !ok {
		return false
	}
	if h, ok := c.auth.HeadOf(sym.Type); ok {
		return h == "ArenaCapability"
	}
	return typeHead(sym.Type.Text) == "ArenaCapability"
}

// isArenaHandle reports whether name is bound to a sealed Arena handle.
func (c *checker) isArenaHandle(scope *Scope, name string) bool {
	sym, ok := scope.Lookup(name)
	return ok && typeHead(sym.Type.Text) == "Arena"
}

// regionKey resolves a name that may be an Arena handle alias to the region
// key registered by the original `arena.new` binding. The root binding is
// itself a key; an alias (`a2 = a`) carries ArenaRef naming the root. It
// returns "" for a name that names no known region.
func (c *checker) regionKey(scope *Scope, name string) string {
	if _, ok := c.regions[name]; ok {
		return name
	}
	if sym, ok := scope.Lookup(name); ok && sym.ArenaRef != "" {
		if _, ok := c.regions[sym.ArenaRef]; ok {
			return sym.ArenaRef
		}
	}
	return ""
}

// arenaAliasKey returns the region key an initializer names when it is an
// Arena handle (or an alias of one), for the alias-aware flow environment.
// It is "" for every other expression. A handle is NOT a region-owned value:
// this key is used only to resolve Arena verbs, never as a Region tag.
func (c *checker) arenaAliasKey(scope *Scope, e syntax.BodyExpr) string {
	sym, ok := unparen(e).(*syntax.SymExpr)
	if !ok {
		return ""
	}
	head, _, tail := splitHead(sym.Name)
	if tail {
		return ""
	}
	if _, ok := c.regions[head]; ok && c.isArenaHandle(scope, head) {
		return head
	}
	if s, ok := scope.Lookup(head); ok && s.ArenaRef != "" {
		return s.ArenaRef
	}
	return ""
}

// arenaNewCall recognizes `arena.new([quota])`. It returns the literal quota
// when one is given and foldable, and known=false for a symbolic quota. The
// caller registers the region under the binding's name.
func (c *checker) arenaNewCall(scope *Scope, e syntax.BodyExpr) (quota int64, known, ok bool) {
	call, isCall := unparen(e).(*syntax.CallBodyExpr)
	if !isCall {
		return 0, false, false
	}
	sym, isSym := call.Callee.(*syntax.SymExpr)
	if !isSym {
		return 0, false, false
	}
	head, method, tail := splitHead(sym.Name)
	if !tail || method != "new" || !c.arenaCapability(scope, head) {
		return 0, false, false
	}
	quota = DefaultRegionQuotaBytes
	if len(call.Args) == 1 {
		if n, lit := intLiteralValue(call.Args[0]); lit {
			return n, true, true
		}
		return 0, false, true
	}
	return quota, true, true
}

// registerRegion records one `arena.new` binding. The arena's local name is the
// check-time region key: v1 region values never cross a call boundary, so a
// body-local key is sufficient.
func (c *checker) registerRegion(name string, quota int64, line, col int) {
	if quota == 0 {
		quota = DefaultRegionQuotaBytes
	}
	c.regions[name] = &regionCheck{quota: quota, site: regionAt(line, col)}
}

// regionOfExpr computes the region tag of an expression: "" means GC-owned.
// The rule mirrors the design's exprRegion: a copy/alloc call tags with its
// receiver; a plain constructor or operator is GC (copy-out); an `if` joins its
// branches, and a region wins over GC (fail closed).
func (c *checker) regionOfExpr(scope *Scope, e syntax.BodyExpr) string {
	switch x := unparen(e).(type) {
	case *syntax.SymExpr:
		head, _, tail := splitHead(x.Name)
		if tail {
			return ""
		}
		if sym, ok := scope.Lookup(head); ok {
			return sym.Region
		}
		return ""
	case *syntax.FieldBodyExpr:
		// A field read of a region-owned record is region memory: it may be
		// read, but it must not be returned or stored.
		return c.regionOfExpr(scope, x.Recv)
	case *syntax.CallBodyExpr:
		sym, ok := x.Callee.(*syntax.SymExpr)
		if !ok {
			// A field-shaped callee (`(xs).get(0)`, `a.list(..).first()`)
			// is an element read when its method is one; the receiver
			// supplies the tag.
			if f, isField := x.Callee.(*syntax.FieldBodyExpr); isField && isRegionElementRead(f.Name) {
				return c.regionOfExpr(scope, f.Recv)
			}
			return ""
		}
		head, method, tail := splitHead(sym.Name)
		if tail && c.isArenaHandle(scope, head) {
			switch method {
			case "copy", "alloc", "list", "map":
				// M-arc④: `a.list`/`a.map` produce a container that carries
				// the region, so the flow tag is the receiver's region just
				// as for `a.copy`/`a.alloc`.
				return head
			}
		}
		// M-arc④: an element read out of a region container
		// (`xs.get(i)`, `xs.first()`) hands out region-owned memory. It
		// carries the container's region tag so escape and post-free reads
		// are refused at check time exactly as the container's own reads are.
		// (There is no `xs[i]` index syntax in the body grammar; `get`/
		// `first` are the element-read forms.)
		if tail && isRegionElementRead(method) {
			if rsym, ok := scope.Lookup(head); ok && rsym.Region != "" {
				return rsym.Region
			}
		}
		// An ordinary constructor allocates in the GC: copy-out, always.
		return ""
	case *syntax.IfExpr:
		thenR := ""
		if x.Then != nil && x.Then.HasResult {
			thenR = c.regionOfExpr(scope, x.Then.Result)
		}
		if thenR != "" {
			return thenR
		}
		if x.Else != nil && x.Else.HasResult {
			return c.regionOfExpr(scope, x.Else.Result)
		}
		return ""
	case *syntax.WhenExpr:
		// A `when` join is the same fail-closed join as `if`: the result is
		// region-owned if EITHER arm produces a region value, so an escape
		// through the join is refused. (P7-004.)
		thenR := ""
		if x.Then != nil && x.Then.HasResult {
			thenR = c.regionOfExpr(scope, x.Then.Result)
		}
		if thenR != "" {
			return thenR
		}
		if x.Else != nil && x.Else.HasResult {
			return c.regionOfExpr(scope, x.Else.Result)
		}
		return ""
	}
	return ""
}

// isRegionElementRead reports the collection verbs that hand out an element
// (rather than a copied scalar such as `len`/`sum` or a fresh GC container).
// An element read out of a region container is region memory: it carries the
// container's region tag.
func isRegionElementRead(method string) bool {
	switch method {
	case "get", "first", "at", "last":
		return true
	}
	return false
}

// regionSink refuses a region value at a retention destination. kind is
// "escape" for returns/fields/arguments/sends/spawns/writes/audits and
// "container" for a List/Map element (E_REGION_CONTAINER, phase a).
func (c *checker) regionSink(scope *Scope, e syntax.BodyExpr, where, kind string) bool {
	key := c.regionOfExpr(scope, e)
	if key == "" {
		return false
	}
	line, col := exprPos(e)
	site := ""
	if r := c.regions[key]; r != nil {
		site = r.site
	}
	if kind == "container" {
		hints := []string{
			"a GC `List`/`Map` carries no region: it cannot hold region-owned values",
			"copy the value out with an ordinary constructor before putting it in the container",
			"or build a region container with `a.list(...)` / `a.map(...)` (same region only)",
		}
		if site != "" {
			hints = append(hints, "region `"+key+"` was minted at "+site)
		}
		c.add(belayerr.RegionContainer(line, col,
			"a region-owned value cannot be stored in a GC `List`/`Map` (E_REGION_CONTAINER)", hints...))
		return true
	}
	hints := []string{
		"copy out first: an ordinary constructor (`s ++ \"\"`, `Row(...)`) allocates in the GC",
		"or keep the value a body-local and `free_region()` after its last read",
		"or take the caller's arena and allocate into it",
	}
	if site != "" {
		hints = append(hints, "region `"+key+"` was minted at "+site)
	}
	if where != "" {
		hints = append(hints, "escapes in "+where)
	}
	c.add(belayerr.RegionEscape(line, col,
		"a region-owned value cannot leave its region (E_REGION_ESCAPE)", hints...))
	return true
}

// regionRead refuses a read of a value whose region has already died.
func (c *checker) regionRead(key string, line, col int) bool {
	r := c.regions[key]
	if r == nil || !r.dead {
		return false
	}
	c.add(belayerr.RegionDead(line, col,
		"use of a value from region `"+key+"` after `free_region()` (E_REGION_DEAD)",
		"`"+key+"` was freed at "+r.freeSite,
		"a region's death is wholesale: every value allocated in it is dead",
		"copy out with an ordinary constructor before `free_region()`"))
	return true
}

// checkArenaNew types `arena.new([quota])` and validates a literal quota.
func (c *checker) checkArenaNew(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr) Type {
	if len(x.Args) > 1 {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			fmt.Sprintf("%d argument(s)", len(x.Args)), "0 or 1 argument (`quota: Int`)", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"signature: `new(quota: Int) -> Arena`",
			"omit the quota to take the sealed 1 MiB default",
			"one capability may mint many arenas")
		c.add(e)
		for _, a := range x.Args {
			c.checkExpr(fs, scope, a, UnknownType(), "argument to `arena.new`")
		}
		return Type{Text: "Arena"}
	}
	if len(x.Args) == 1 {
		got := c.checkExpr(fs, scope, x.Args[0], IntType(), "quota of `arena.new`")
		c.checkFlowAt(scope, x.Args[0], got, IntType(), x.Line, x.Col, "quota of `arena.new`")
		if q, lit := intLiteralValue(x.Args[0]); lit {
			if q < RegionMinQuotaBytes {
				c.add(belayerr.RegionQuota(x.Line, x.Col,
					fmt.Sprintf("region quota %d bytes is below the %d-byte floor", q, RegionMinQuotaBytes),
					"the smallest viable region is 1 KiB: below it the bump block is useless",
					"omit the argument to take the sealed 1 MiB default",
					"request at least 1 KiB"))
			} else if q > RegionQuotaCeilingBytes {
				c.add(belayerr.RegionQuota(x.Line, x.Col,
					fmt.Sprintf("region quota %d bytes exceeds the %d-byte ceiling", q, RegionQuotaCeilingBytes),
					"the 64 MiB ceiling is the sealed bound: a policy cannot exceed it",
					"request less, or split the work across regions"))
			}
		}
	}
	return Type{Text: "Arena"}
}

// regionContainerMember checks one element expression against a region
// container's monomorphic rule (M-arc④ phase b): a GC value may be copied in, a
// value from the same region may enter, and anything else is E_REGION_CONTAINER
// naming both regions. It reports a refusal and returns true.
func (c *checker) regionContainerMember(scope *Scope, e syntax.BodyExpr, recv, where string) bool {
	key := c.regionOfExpr(scope, e)
	if key == "" || key == recv {
		return false
	}
	line, col := exprPos(e)
	hints := []string{
		"a region container is monomorphic: every element must belong to `" + recv + "`",
		"copy the value out with an ordinary constructor before storing it",
		"or build the container with `" + recv + ".list(...)` / `" + recv + ".map(...)`",
		"cross-region containers are not part of this arc",
	}
	if r := c.regions[key]; r != nil {
		hints = append(hints, "region `"+key+"` was minted at "+r.site)
	}
	if where != "" {
		hints = append(hints, "position: "+where)
	}
	c.add(belayerr.RegionContainer(line, col,
		"a value from region `"+key+"` cannot enter a container of region `"+recv+"` (E_REGION_CONTAINER)",
		hints...))
	return true
}

// regionContainerNeedsType is E_TYPE for `a.list`/`a.map` with no collection
// expectation: the arena supplies the region, and the annotation supplies the
// element type (the same rule a collection literal follows).
func regionContainerNeedsType(line, col int, method, recv string) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col,
		"`"+recv+"."+method+"`", "an annotated `List<T>` or `Map<K, V>`", line, col)
	e.Hints = []string{
		"a region container needs an element type — annotate the binding",
		"e.g. `let xs: List<Row> = " + recv + ".list([row])`",
		"or `let m: Map<String, Int> = " + recv + ".map([\"k\": 1])`",
		"the arena supplies the region; the annotation supplies the element type",
	}
	return e
}

// checkArenaContainer types `a.list(...)` / `a.map(...)`: a container whose
// elements live in the receiver's region (M-arc④ phase b). The region is
// carried by the container, not by the type text: the flow tag names it, and the
// container's declared type stays the ordinary `List<T>` / `Map<K, V>`.
func (c *checker) checkArenaContainer(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, recv, method string, expected Type) Type {
	if len(x.Args) > 1 {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			fmt.Sprintf("%d argument(s)", len(x.Args)), "0 or 1 argument", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+recv+"."+method+"()` builds an empty region container",
			"`"+recv+"."+method+"(value)` copies a list/map into region `"+recv+"`",
			"the argument is a `List`/`Map` value, not a spread of elements")
		c.add(e)
		for _, a := range x.Args {
			c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+method+"`")
		}
		return UnknownType()
	}
	if method == "list" {
		elem, ok := expected.ListElem()
		if !ok {
			if expected.Unknown {
				c.add(regionContainerNeedsType(x.Line, x.Col, method, recv))
			} else {
				c.add(collectionMismatch(x.Line, x.Col, "List<...>", expected))
			}
			if len(x.Args) == 1 {
				c.checkExpr(fs, scope, x.Args[0], UnknownType(), "elements of `"+recv+".list`")
			}
			return expected
		}
		result := ListType(elem)
		if len(x.Args) == 1 {
			c.checkRegionContainerArg(fs, scope, x.Args[0], result, recv, "list", x.Line, x.Col)
		}
		return result
	}

	wk, wv, ok := expected.MapKeyVal()
	if !ok {
		if expected.Unknown {
			c.add(regionContainerNeedsType(x.Line, x.Col, method, recv))
		} else {
			c.add(collectionMismatch(x.Line, x.Col, "Map<...>", expected))
		}
		if len(x.Args) == 1 {
			c.checkExpr(fs, scope, x.Args[0], UnknownType(), "entries of `"+recv+".map`")
		}
		return expected
	}
	result := MapType(wk, wv)
	if len(x.Args) == 1 {
		c.checkRegionContainerArg(fs, scope, x.Args[0], result, recv, "map", x.Line, x.Col)
	}
	return result
}

// checkRegionContainerArg checks the one argument of `a.list`/`a.map`. A
// literal is checked element-wise so a same-region element is legal while a
// cross-region element is refused; any other expression is typed against the
// container and its own region tag decides. GC values are always legal: the
// constructor copies them into the region.
func (c *checker) checkRegionContainerArg(fs *FunctionSummary, scope *Scope, arg syntax.BodyExpr, want Type, recv, kind string, line, col int) {
	switch lit := unparen(arg).(type) {
	case *syntax.ListExpr:
		if kind == "list" {
			elem, _ := want.ListElem()
			for _, e := range lit.Elems {
				got := c.checkExpr(fs, scope, e, elem, "list element of `"+want.String()+"`")
				c.regionContainerMember(scope, e, recv, "list element")
				c.checkFlowAt(scope, e, got, elem, lit.Line, lit.Col, "list element")
			}
			return
		}
	case *syntax.MapExpr:
		if kind == "map" {
			wk, wv, _ := want.MapKeyVal()
			for _, e := range lit.Entries {
				gk := c.checkExpr(fs, scope, e.Key, wk, "map key of `"+want.String()+"`")
				c.regionContainerMember(scope, e.Key, recv, "map key")
				c.checkFlowAt(scope, e.Key, gk, wk, lit.Line, lit.Col, "map key")
				gv := c.checkExpr(fs, scope, e.Value, wv, "map value of `"+want.String()+"`")
				c.regionContainerMember(scope, e.Value, recv, "map value")
				c.checkFlowAt(scope, e.Value, gv, wv, lit.Line, lit.Col, "map value")
			}
			return
		}
	}
	got := c.checkExpr(fs, scope, arg, want, "argument to `"+recv+"."+kind+"`")
	c.checkFlowAt(scope, arg, got, want, line, col, "argument to `"+recv+"."+kind+"`")
	c.regionContainerMember(scope, arg, recv, "argument to `"+recv+"."+kind+"`")
}

// checkArenaMethod types and liveness-checks the Arena handle verbs. The
// handle's verbs are structural (Arena is a sealed Base type, not an interface).
func (c *checker) checkArenaMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, recv, method string, expected Type) Type {
	arity := func(want int, fallback Type) bool {
		if len(x.Args) == want {
			return true
		}
		e := belayerr.TypeMismatch(x.Line, x.Col,
			fmt.Sprintf("%d argument(s)", len(x.Args)), fmt.Sprintf("%d argument(s)", want), x.Line, x.Col)
		e.Hints = append(e.Hints,
			"the Arena verbs are `alloc(sz)`, `copy(value)`, `list(value)`, `map(value)`, and `free_region()`",
			"there is no per-object `free`, ever",
			"arena method calls are positional and exact")
		c.add(e)
		for _, a := range x.Args {
			c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+method+"`")
		}
		return false
	}

	key := c.regionKey(scope, recv)
	r := c.regions[key]

	switch method {
	case "list", "map":
		if r != nil && r.dead {
			c.regionRead(key, x.Line, x.Col)
			for _, a := range x.Args {
				c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+method+"`")
			}
			return UnknownType()
		}
		return c.checkArenaContainer(fs, scope, x, recv, method, expected)
	case "alloc":
		if !arity(1, Type{Text: "RegionBuf"}) {
			return Type{Text: "RegionBuf"}
		}
		if r != nil && r.dead {
			c.regionRead(key, x.Line, x.Col)
			c.checkExpr(fs, scope, x.Args[0], IntType(), "size of `alloc`")
			return Type{Text: "RegionBuf"}
		}
		got := c.checkExpr(fs, scope, x.Args[0], IntType(), "size of `alloc`")
		c.checkFlowAt(scope, x.Args[0], got, IntType(), x.Line, x.Col, "size of `alloc`")
		c.foldAlloc(r, x.Args[0], x.Line, x.Col)
		return Type{Text: "RegionBuf"}

	case "copy":
		if !arity(1, UnknownType()) {
			return UnknownType()
		}
		if r != nil && r.dead {
			c.regionRead(key, x.Line, x.Col)
			c.checkExpr(fs, scope, x.Args[0], UnknownType(), "value of `copy`")
			return UnknownType()
		}
		if src := c.regionOfExpr(scope, x.Args[0]); src != "" && src != key {
			line, col := exprPos(x.Args[0])
			c.add(belayerr.RegionEscape(line, col,
				"a region value cannot be copied into a different region (E_REGION_ESCAPE)",
				"region `"+src+"` owns the value; region `"+recv+"` is a different lifetime",
				"cross-region copies are not part of this arc",
				"copy the GC original, or use the same arena"))
		}
		got := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "value of `copy`")
		if r != nil {
			if sz, ok := literalSize(x.Args[0]); ok {
				c.foldKnownSize(r, sz, x.Line, x.Col)
			} else {
				r.unknown = true
			}
		}
		return got

	case "free_region":
		if !arity(0, UnitType()) {
			return UnitType()
		}
		if r == nil {
			// A handle not minted by a registered `arena.new` (a parameter in
			// an unchecked path) has no check-time state; the runtime registry
			// is the belt. Nothing to fold.
			return UnitType()
		}
		if r.dead {
			c.add(belayerr.RegionDead(x.Line, x.Col,
				"region `"+key+"` was already freed at "+r.freeSite+" (double free, E_REGION_DEAD)",
				"a second `free_region()` is a lifetime bug, not a no-op",
				"there is no per-object free and no defer: write the free once",
				"remove the duplicate `"+recv+".free_region()`"))
			return UnitType()
		}
		r.dead = true
		r.freeSite = regionAt(x.Line, x.Col)
		return UnitType()
	}

	e := belayerr.TypeMismatch(x.Line, x.Col, "`"+method+"`", "an Arena verb", x.Line, x.Col)
	e.Hints = append(e.Hints,
		"the Arena verbs are `alloc(sz)`, `copy(value)`, `list(value)`, `map(value)`, and `free_region()`",
		"there is no per-object `free`, ever",
		"`Arena` is a sealed handle: it has no constructor and no other surface")
	c.add(e)
	for _, a := range x.Args {
		c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+method+"`")
	}
	return UnknownType()
}

// foldAlloc folds a literal `alloc(sz)` against the region's remaining bound.
// This is a fast path and an obligation, never the safety mechanism: the
// registry re-checks every allocation at run time (D-M-8 in C, and here too).
func (c *checker) foldAlloc(r *regionCheck, e syntax.BodyExpr, line, col int) {
	sz, ok := intLiteralValue(e)
	if !ok {
		if r != nil {
			r.unknown = true
		}
		return
	}
	// Fail closed before touching the region: a zero or negative size can never
	// be a byte count, even when no `arena.new` registered the handle. This is
	// the static obligation; the runtime registry repeats it for symbolic sizes.
	if sz <= 0 {
		c.add(belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation size %d is not positive", sz),
			"a size is a byte count: it must be at least one byte",
			"allocate at least one byte, or skip the allocation"))
		return
	}
	c.foldKnownSize(r, sz, line, col)
}

// foldKnownSize applies the sealed per-allocation checks and the quota fold to
// one known size. A symbolic earlier allocation stops the quota fold (unknown),
// because the remaining bound is no longer a constant; max-alloc still folds.
func (c *checker) foldKnownSize(r *regionCheck, sz int64, line, col int) {
	if r == nil {
		return
	}
	if sz < 0 {
		c.add(belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation size %d is negative", sz),
			"a size is a byte count: it cannot be negative",
			"check the arithmetic that produced it"))
		return
	}
	if sz > RegionMaxAllocBytes {
		c.add(belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation of %d bytes exceeds the %d-byte max-alloc", sz, RegionMaxAllocBytes),
			"one allocation may not exceed 1 MiB (the sealed max-alloc)",
			"split the value, or allocate it in the GC"))
		return
	}
	if r.unknown || r.quota <= 0 {
		return
	}
	if sz > r.quota-r.used {
		c.add(belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation of %d bytes exceeds the region's remaining %d bytes (quota %d, used %d)",
				sz, r.quota-r.used, r.quota, r.used),
			"the quota is the region's spatial bound; this allocation would cross it",
			"request a larger quota at `arena.new`, or free the region and start fresh",
			"the check is `sz <= quota - used`, never a promise to the callee"))
		return
	}
	r.used += sz
}

// literalSize knows the size of a few literal forms (a string literal and a
// scalar literal) so the static fold can see a straightforward `copy`. Anything
// else is symbolic; the registry enforces it at run time.
func literalSize(e syntax.BodyExpr) (int64, bool) {
	lit, ok := unparen(e).(*syntax.LitBodyExpr)
	if !ok {
		return 0, false
	}
	switch lit.Kind {
	case syntax.LitString:
		return int64(len(lit.Text)), true
	case syntax.LitInt:
		return 8, true
	case syntax.LitBool:
		return 1, true
	}
	return 0, false
}

// restoreRegions installs a previously snapshotted region state.
func (c *checker) restoreRegions(state map[string]*regionCheck) {
	out := make(map[string]*regionCheck, len(state))
	for k, v := range state {
		cp := *v
		out[k] = &cp
	}
	c.regions = out
}

// snapshotRegions deep-copies the per-function region state, for a branch join.
func (c *checker) snapshotRegions() map[string]*regionCheck {
	out := make(map[string]*regionCheck, len(c.regions))
	for k, v := range c.regions {
		cp := *v
		out[k] = &cp
	}
	return out
}

// mergeRegions installs the fail-closed join of two region states: a region is
// dead if EITHER path freed it; used is the larger fold (and unknown if either
// path had a symbolic allocation).
func (c *checker) mergeRegions(a, b map[string]*regionCheck) {
	merged := make(map[string]*regionCheck, len(a)+len(b))
	for k, v := range a {
		cp := *v
		merged[k] = &cp
	}
	for k, v := range b {
		if cur, ok := merged[k]; ok {
			if v.dead {
				cur.dead = true
				cur.freeSite = v.freeSite
			}
			if v.used > cur.used {
				cur.used = v.used
			}
			cur.unknown = cur.unknown || v.unknown
			continue
		}
		cp := *v
		merged[k] = &cp
	}
	c.regions = merged
}
