package backend

import (
	"time"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
)

// ForeignSpec is the resolved build-time description of one declared foreign.
// It is a backend-local mirror of the harness inputs the checker and audit
// layers produce, so the backend does not depend on either package.
//
// Binary is the executable the harness will exec; ExpectedSHA256 is the
// lowercase-hex digest a human pinned in `.belay-audit` with `binary_sha256`
// (M37), or "" when the grant is declaration-only. The digest is enforced by
// the harness body (C1-2a-ii), not here.
type ForeignSpec struct {
	Name           string
	Binary         string
	ExpectedSHA256 string
}

// ForeignConfig is the build door's foreign declaration table. It is threaded
// through EmitProgramWithForeigns to the C runtime as a static declaration
// array, so a compiled program carries exactly the foreigns it declares — no
// runtime registry, no name lookup that could disagree with the checked source.
//
// Enforce and Timeout mirror interp.Harness: a zero Timeout selects the
// runtime's default per-call budget. Env is the explicit allowlist forwarded
// only to a `foreign trusted` seam; the sandboxed tier never receives it.
type ForeignConfig struct {
	Specs   map[string]ForeignSpec
	Enforce bool
	Timeout time.Duration
	Env     map[string]string
}

// EmitProgramWithForeigns is EmitProgram plus the resolved foreign declaration
// table. It emits the same program the checker consumed and records fc so the
// next increment can lower a foreign CALL to the sandboxed harness
// (bel_rt_foreign_call) instead of the current honest pending boundary.
//
// TODO-C1-2a-ii: this increment (C1-2a-i) lands the declaration types, the C
// declaration struct, the third translation unit, and bel_rt_die. The foreign
// lowering itself is unchanged: an unused declaration still emits nothing and a
// called foreign still lowers to bel_rt_foreign_pending, which names the
// subprocess harness. C1-2a-ii lowers that call to the harness entry points.
func EmitProgramWithForeigns(cp *construct.Program, seed int64, obs []interp.FieldObligation, insts []Instantiation, fc *ForeignConfig) (string, error) {
	// fc is intentionally unused until C1-2a-ii wires the declaration table
	// into emission. Delegating keeps EmitProgram's signature and behavior the
	// single source of truth for lowering, so this increment cannot drift the
	// emitted program.
	_ = fc
	return EmitProgram(cp, seed, obs, insts)
}
