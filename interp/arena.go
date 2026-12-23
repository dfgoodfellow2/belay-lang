package interp

import (
	"fmt"
	"math"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// This file implements the interpreter side of the memory-arc region arena
// (M-arc②): the region registry, the quota checks, the two Arena handle verbs
// that own memory (`alloc`, `copy`) and the wholesale free (`free_region`).
//
// The model is confinement, not ownership. The checker refuses an escape at
// check time (check/region.go); this registry is the runtime belt for any use
// the checker could not see. A dead region is never silently aliased: an
// allocation, a free, or a value read after `free_region` is a loud
// E_REGION_DEAD naming the region and its sites.
//
// The sealed quota posture lives in check/defaults.go:
//
//	DefaultRegionQuotaBytes = 1 MiB
//	RegionMinQuotaBytes     = 1 KiB
//	RegionQuotaCeilingBytes = 64 MiB
//	RegionMaxAllocBytes     = 1 MiB
//
// A region's free is O(1) and deterministic, and it refunds no fuel (Q-E):
// allocation accounting stays spent, so a loop cannot allocate-and-free without
// bound.

// region is one arena's registry entry. IDs are monotonic and never reused; a
// dead entry stays in the map so a later use can name both the new and free
// sites. used is the confinement bound the next alloc checks against.
type region struct {
	id       uint32
	quota    int64
	used     int64
	alive    bool
	site     string
	freeSite string
}

// regionSite renders a source-ish position for the preamble and diagnostics.
func regionSite(line, col int) string {
	return fmt.Sprintf("%d:%d", line, col)
}

// newRegion registers one arena. The id is monotonic; a wrap is refused rather
// than reused, because a process that has minted 2^32 regions has a different
// problem (design §3.6). The registry mint (counter + map insert) is one
// write under the region guard (the census, §2.2).
func (g *Gym) newRegion(quota int64, line, col int) (uint32, *belayerr.Err) {
	g.regionMu.Lock()
	if g.regions == nil {
		g.regions = make(map[uint32]*region)
	}
	if g.regionNext == math.MaxUint32 {
		g.regionMu.Unlock()
		return 0, belayerr.RegionQuota(line, col,
			"the region id space is exhausted (2^32 regions minted)",
			"region ids are monotonic and never reused: minting must stop here",
			"a process that has minted 2^32 regions has a different problem",
			"split the work across fresh runs instead of widening this one")
	}
	g.regionNext++
	id := g.regionNext
	g.regions[id] = &region{
		id:    id,
		quota: quota,
		alive: true,
		site:  regionSite(line, col),
	}
	g.regionMu.Unlock()
	// M-arc②: the loud preamble line. It is printed at mint, before any
	// allocation, so a run/serve log states the region's quota and source. The
	// sealed default is named as such by the quota's value. The print is
	// outside the registry lock — the summary read re-takes the read lock.
	if line, ok := g.regionSummary(id); ok {
		if g.stdout != nil {
			fmt.Fprintln(g.stdout, line)
		}
	}
	return id, nil
}

// regionByID returns a registry entry, or nil for an unknown id. The lookup
// takes the region guard's read lock; the returned region's own fields
// (alive/used/freeSite) are the owning request's, so they stay outside the
// registry lock.
func (g *Gym) regionByID(id uint32) *region {
	if g == nil {
		return nil
	}
	g.regionMu.RLock()
	defer g.regionMu.RUnlock()
	return g.regions[id]
}

// regionLive refuses a use of a dead (or unknown) region. Every read and every
// allocation passes through here; a dead read names the region, its allocation
// site, and its free site when known.
func (g *Gym) regionLive(id uint32, line, col int) *belayerr.Err {
	r := g.regionByID(id)
	if r == nil {
		return belayerr.RegionDead(line, col,
			fmt.Sprintf("region #%d is not registered", id),
			"an Arena is minted only by `arena.new(quota)`",
			"a region handle from outside this run cannot be used")
	}
	if !r.alive {
		hints := []string{
			"`" + fmt.Sprintf("region #%d", id) + "` was freed at " + r.freeSite,
			"a region's death is wholesale: every value allocated in it is dead",
			"copy out with an ordinary constructor before `free_region()`",
		}
		return belayerr.RegionDead(line, col,
			fmt.Sprintf("region #%d is dead (allocated at %s, freed at %s)", id, r.site, r.freeSite),
			hints...)
	}
	return nil
}

// chargeFuel adds n ticks and fails closed when the budget is exhausted. The
// free tick and the per-allocation charge both use it; nothing ever refunds.
func (in *Interp) chargeFuel(n int, line, col int) *belayerr.Err {
	if n <= 0 {
		return nil
	}
	in.steps += n
	if in.steps > in.fuel {
		return belayerr.Fuel(line, col, in.fuel)
	}
	return nil
}

// allocFuel is the per-allocation charge (Q-E): one tick plus one per 64 bytes.
// It is proportional to size, so "allocation is a measured effect" is literal.
func allocFuel(sz int64) int {
	return 1 + int(sz/64)
}

// valueSize estimates a value's region footprint in bytes. The approximation is
// deterministic and monotone, which is what the quota needs; it is not meant to
// mirror a specific C layout. Scalars are their width, strings their byte
// length, and aggregates the sum of their parts (plus a small fixed header).
func valueSize(v Value) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case IntValue:
		return 8
	case BoolValue:
		return 1
	case UnitValue:
		return 0
	case StringValue:
		return int64(len(x))
	case AtomValue:
		return int64(len(x))
	case FsNodeValue:
		return int64(len(x.Path)+len(x.Content)) + 16
	case *RowValue:
		if x == nil {
			return 0
		}
		var n int64 = 16
		for k, f := range x.Fields {
			n += int64(len(k)) + valueSize(f)
		}
		return n
	case *RecordValue:
		if x == nil {
			return 0
		}
		var n int64 = 16
		for k, f := range x.Fields {
			n += int64(len(k)) + valueSize(f)
		}
		return n
	case EnumValue:
		n := int64(len(x.Type) + len(x.Case))
		for _, p := range x.PayloadValues() {
			n += valueSize(p)
		}
		return n
	case ListValue:
		var n int64 = 8
		for _, item := range x {
			n += valueSize(item)
		}
		return n
	case MapValue:
		var n int64 = 8
		for _, e := range x {
			n += valueSize(e.Key) + valueSize(e.Value)
		}
		return n
	case AuditEntryValue:
		return 8 + valueSize(x.Event)
	case RegionValue:
		return valueSize(x.Inner)
	case RegionBufValue:
		return x.Size
	case PrincipalValue:
		return int64(len(x.Role)+len(x.User)+len(x.Org)) + 16
	case ScopeValue:
		return int64(len(x.Scope)+len(x.Role)+len(x.User)+len(x.Org)) + 16
	case SessionValue:
		return int64(len(x.State)+len(x.Role)+len(x.User)+len(x.Token)) + 16
	case CapValue, ChanValue, TaskValue, ArenaValue:
		return 8
	}
	return 8
}

// callArena dispatches the capability-level Arena surface: `new(quota)`. The
// handle verbs (`alloc`/`copy`/`free_region`) are dispatched structurally on
// the Arena value, not here (see Interp.dispatchArena); a call to one on the
// capability itself gets one clear repair.
func (c *gymCap) callArena(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if method != "new" {
		return nil, belayerr.Runtime(line, col,
			"capability `arena` has no method `"+method+"`",
			"`arena.new(quota)` mints an Arena handle",
			"the handle carries `alloc`, `copy`, `list`, `map`, and `free_region`: bind it first, then call `a."+method+"(...)`")
	}
	if len(args) > 1 {
		return nil, belayerr.TypeMismatch(line, col,
			fmt.Sprintf("%d argument(s)", len(args)), "0 or 1 argument (`quota: Int`)", line, col)
	}
	quota := check.DefaultRegionQuotaBytes
	if len(args) == 1 {
		n, ok := args[0].(IntValue)
		if !ok {
			return nil, belayerr.TypeMismatch(line, col, TypeName(args[0]), "Int", line, col)
		}
		quota = int64(n)
	}
	if quota < check.RegionMinQuotaBytes {
		return nil, belayerr.RegionQuota(line, col,
			fmt.Sprintf("region quota %d bytes is below the %d-byte floor", quota, check.RegionMinQuotaBytes),
			"the smallest viable region is 1 KiB: below it the bump block is useless",
			"omit the argument to take the sealed 1 MiB default",
			"request at least 1 KiB")
	}
	if quota > check.RegionQuotaCeilingBytes {
		return nil, belayerr.RegionQuota(line, col,
			fmt.Sprintf("region quota %d bytes exceeds the %d-byte ceiling", quota, check.RegionQuotaCeilingBytes),
			"the 64 MiB ceiling is the sealed org-wide bound (CWE-770 narrowed for region memory)",
			"request less, or split the work across regions")
	}
	id, err := c.g.newRegion(quota, line, col)
	if err != nil {
		return nil, err
	}
	return ArenaValue{ID: id, g: c.g}, nil
}

// dispatchArena runs one verb on an Arena handle. All three verbs first check
// the registry, so a handle used after its free is a loud E_REGION_DEAD.
func (in *Interp) dispatchArena(a ArenaValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	g := a.g
	if g == nil {
		g = in.gym
	}
	if g == nil {
		return nil, belayerr.Runtime(line, col, "arena handle has no runtime")
	}
	r := g.regionByID(a.ID)
	if r == nil {
		return nil, belayerr.RegionDead(line, col,
			fmt.Sprintf("region #%d is not registered", a.ID),
			"an Arena is minted only by `arena.new(quota)`")
	}
	switch method {
	case "free_region":
		if len(args) != 0 {
			return nil, belayerr.TypeMismatch(line, col,
				fmt.Sprintf("%d argument(s)", len(args)), "0 arguments", line, col)
		}
		if !r.alive {
			return nil, belayerr.RegionDead(line, col,
				fmt.Sprintf("region #%d was already freed at %s (double free)", a.ID, r.freeSite),
				"a second `free_region()` is a lifetime bug, not a no-op",
				"there is no per-object free and no defer: write the free once",
				"remove the duplicate `a.free_region()`")
		}
		if err := in.chargeFuel(1, line, col); err != nil {
			return nil, err
		}
		r.alive = false
		r.freeSite = regionSite(line, col)
		r.used = 0
		return UnitValue{}, nil
	case "alloc":
		if len(args) != 1 {
			return nil, belayerr.TypeMismatch(line, col,
				fmt.Sprintf("%d argument(s)", len(args)), "1 argument (`sz: Int`)", line, col)
		}
		sz, ok := args[0].(IntValue)
		if !ok {
			return nil, belayerr.TypeMismatch(line, col, TypeName(args[0]), "Int", line, col)
		}
		if err := in.regionAlloc(r, int64(sz), line, col); err != nil {
			return nil, err
		}
		return RegionBufValue{ID: a.ID, Size: int64(sz)}, nil
	case "copy":
		if len(args) != 1 {
			return nil, belayerr.TypeMismatch(line, col,
				fmt.Sprintf("%d argument(s)", len(args)), "1 argument (`value`)", line, col)
		}
		if rv, ok := args[0].(RegionValue); ok {
			// A region value cannot be copied into another region (no
			// cross-region copies in this arc); copying it again in its own
			// region is a pointless but harmless deep copy.
			if rv.ID != a.ID {
				return nil, belayerr.RegionEscape(line, col,
					"a region value cannot be copied into a different region",
					"cross-region copies are not part of this arc",
					"copy the GC original, or use the same arena")
			}
		}
		sz := valueSize(args[0])
		if err := in.regionAlloc(r, sz, line, col); err != nil {
			return nil, err
		}
		return RegionValue{ID: a.ID, Inner: cloneValue(args[0])}, nil
	case "list", "map":
		// M-arc④ phase (b): the container carries the region monomorphically.
		// The argument is an ordinary List/Map value (possibly holding values
		// from this region); the result is a RegionValue whose Inner is the
		// container, so every read unwraps-and-checks against the registry and
		// `free_region` makes the whole container dead in one step.
		if len(args) > 1 {
			return nil, belayerr.TypeMismatch(line, col,
				fmt.Sprintf("%d argument(s)", len(args)), "0 or 1 argument (`value`)", line, col)
		}
		var src Value
		if len(args) == 1 {
			src = args[0]
		} else if method == "list" {
			src = ListValue{}
		} else {
			src = MapValue{}
		}
		inner, err := in.regionContainerCopy(r, method, src, line, col)
		if err != nil {
			return nil, err
		}
		return RegionValue{ID: a.ID, Inner: inner}, nil
	}
	return nil, belayerr.Runtime(line, col,
		"arena handle has no method `"+method+"`",
		"the Arena verbs are `alloc(sz)`, `copy(value)`, `list(value)`, `map(value)`, and `free_region()`",
		"there is no per-object `free`, ever")
}

// regionContainerCopy deep-copies a list/map into region r. An element already
// owned by r is unwrapped to its inner value (the container's one region tag
// covers it); a value from a different region is refused with
// E_REGION_CONTAINER. GC elements are copied in. The whole container is charged
// to the region's quota and fuel, and the returned inner value is a fresh clone.
func (in *Interp) regionContainerCopy(r *region, kind string, src Value, line, col int) (Value, *belayerr.Err) {
	var inner Value
	switch kind {
	case "list":
		lv, ok := src.(ListValue)
		if !ok {
			return nil, belayerr.TypeMismatch(line, col, TypeName(src), "List", line, col)
		}
		out := make(ListValue, len(lv))
		for i, item := range lv {
			v, err := containerElem(r, item, line, col)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		inner = out
	case "map":
		mv, ok := src.(MapValue)
		if !ok {
			return nil, belayerr.TypeMismatch(line, col, TypeName(src), "Map", line, col)
		}
		out := make(MapValue, len(mv))
		for i, e := range mv {
			k, err := containerElem(r, e.Key, line, col)
			if err != nil {
				return nil, err
			}
			v, err := containerElem(r, e.Value, line, col)
			if err != nil {
				return nil, err
			}
			out[i] = MapEntryValue{Key: k, Value: v}
		}
		inner = out
	default:
		return nil, belayerr.Runtime(line, col, "unknown region container kind `"+kind+"`")
	}
	sz := valueSize(inner)
	if err := in.regionAlloc(r, sz, line, col); err != nil {
		return nil, err
	}
	return cloneValue(inner), nil
}

// containerElem applies the monomorphic membership rule to one element: a
// same-region value is unwrapped (its bytes are already region-owned), a
// different region's value is a cross-region container (E_REGION_CONTAINER),
// and a GC value is copied in later by cloneValue.
func containerElem(r *region, v Value, line, col int) (Value, *belayerr.Err) {
	switch x := v.(type) {
	case RegionValue:
		if x.ID != r.id {
			return nil, belayerr.RegionContainer(line, col,
				"a region value cannot enter a container of a different region (E_REGION_CONTAINER)",
				"a container is monomorphic: every element belongs to the container's region",
				"copy the value out with an ordinary constructor first",
				"cross-region containers are not part of this arc")
		}
		return x.Inner, nil
	case RegionBufValue:
		if x.ID != r.id {
			return nil, belayerr.RegionContainer(line, col,
				"a region buffer cannot enter a container of a different region (E_REGION_CONTAINER)",
				"a container is monomorphic: every element belongs to the container's region",
				"cross-region containers are not part of this arc")
		}
		return x, nil
	}
	return v, nil
}

// regionAlloc performs the shared spatial check and fuel charge for `alloc` and
// `copy`: sz >= 0, sz <= max-alloc, sz <= quota - used. The subtraction form
// avoids the overflow case (design §3.5).
func (in *Interp) regionAlloc(r *region, sz int64, line, col int) *belayerr.Err {
	if !r.alive {
		return belayerr.RegionDead(line, col,
			fmt.Sprintf("region #%d is dead (freed at %s)", r.id, r.freeSite),
			"allocation after `free_region()` is a lifetime bug",
			"copy out and return a GC value before freeing, or allocate earlier")
	}
	if sz < 0 {
		return belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation size %d is negative", sz),
			"a size is a byte count: it cannot be negative",
			"check the arithmetic that produced it")
	}
	if sz > check.RegionMaxAllocBytes {
		return belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation of %d bytes exceeds the %d-byte max-alloc", sz, check.RegionMaxAllocBytes),
			"one allocation may not exceed 1 MiB (the sealed max-alloc)",
			"split the value, or allocate it in the GC")
	}
	remaining := r.quota - r.used
	if sz > remaining {
		return belayerr.RegionQuota(line, col,
			fmt.Sprintf("allocation of %d bytes exceeds region #%d's remaining %d bytes (quota %d, used %d)",
				sz, r.id, remaining, r.quota, r.used),
			"the quota is the region's spatial bound; this allocation would cross it",
			"request a larger quota at `arena.new`, or free the region and start fresh",
			"the check is `sz <= quota - used`, never a promise to the callee")
	}
	if err := in.chargeFuel(allocFuel(sz), line, col); err != nil {
		return err
	}
	r.used += sz
	return nil
}

// regionSummary renders one arena for the preamble: quota, source, and id.
func (g *Gym) regionSummary(id uint32) (string, bool) {
	r := g.regionByID(id)
	if r == nil {
		return "", false
	}
	return fmt.Sprintf("region: arena_new quota %d bytes — 0/%d bytes used, id %d (new at %s)",
		r.quota, r.quota, r.id, r.site), true
}
