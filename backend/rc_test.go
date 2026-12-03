package backend

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// C2-1 unit tests for the reference-count analyzer (backend/rc.go) and the
// emission it drives (backend/emit.go). The differential suite proves the
// mechanism is invisible; these tests pin the verdicts themselves.

// rcProgram parses and loads src, then returns the whole-program summaries in
// declaration order.
func rcProgram(t *testing.T, src string) []RCSummary {
	t.Helper()
	f := parseFile(t, src)
	prog, lerr := interp.Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	return AnalyzeRC(prog)
}

// rcSummaryOf finds the summary for one function.
func rcSummaryOf(t *testing.T, sums []RCSummary, name string) RCSummary {
	t.Helper()
	for _, s := range sums {
		if s.Func == name {
			return s
		}
	}
	t.Fatalf("no summary for %q", name)
	return RCSummary{}
}

// rcDroppedAt flattens the drop site list into a set for assertion.
func rcDroppedAt(body RCBody, stmt int) map[string]bool {
	out := make(map[string]bool)
	for _, n := range body.Drops[stmt] {
		out[n] = true
	}
	return out
}

func rcHasName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// A binding whose every use is a consuming read of the same body is dropped at
// the statement of its last (here only) use. This is the linear path: exactly
// one drop, no dup, and the recorded site is consuming.
func TestRCLinearPathDropsAtLastUse(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f() -> Int
{
  let a = Box(v: 1)
  let c = a.v
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if !s.ParamsBorrowed {
		t.Fatalf("params must be borrowed")
	}
	if got := rcDroppedAt(s.Body, 0); len(got) != 0 {
		t.Fatalf("binding a must not drop at its definition: %v", got)
	}
	if got := rcDroppedAt(s.Body, 1); !got["a"] {
		t.Fatalf("binding a must drop after its last use at stmt 1: %v", s.Body.Drops)
	}
	if len(s.Body.Dups) != 0 {
		t.Fatalf("linear path must not dup: %v", s.Body.Dups)
	}
	if len(s.Body.Unproven) != 0 {
		t.Fatalf("linear binding must be proven, unproven=%v", s.Body.Unproven)
	}
	if len(s.Body.Sites) != 1 {
		t.Fatalf("want exactly one classified site, got %v", s.Body.Sites)
	}
	site := s.Body.Sites[0]
	if site.Binding != "a" || site.Stmt != 1 || site.Class != RCConsuming {
		t.Fatalf("unexpected site: %+v", site)
	}
}

// Emission must mirror the linear verdict: one drop, and the count word is never
// touched by a dup.
func TestRCLinearPathEmissionCountUntouched(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f() -> Int
{
  let a = Box(v: 1)
  let c = a.v
  0
}
`
	csrc := emitProgram(t, src, 1)

	if !strings.Contains(csrc, "(void)bel_rc_drop(b0);") {
		t.Fatalf("expected the drop of b0:\n%s", csrc)
	}
	if strings.Contains(csrc, "= bel_rc_dup(") {
		t.Fatalf("linear path must not emit a dup (count word untouched):\n%s", csrc)
	}
	// The drop must be placed after the statement that consumes the binding.
	if drop, use := strings.Index(csrc, "(void)bel_rc_drop(b0);"), strings.Index(csrc, "bel_get_field(g, b0"); drop < use {
		t.Fatalf("drop emitted before the consuming read (drop=%d use=%d)", drop, use)
	}
}

// A binding used at two consuming sites is "shared": the earlier uses carry a
// dup, and the one drop lands after the last use.
func TestRCSharingDupsAtEarlierUse(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f() -> Int
{
  let a = Box(v: 1)
  let c = a.v
  let d = a.v
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if len(s.Body.Dups) != 1 {
		t.Fatalf("want exactly one dup at the shared prefix, got %d", len(s.Body.Dups))
	}
	if got := rcDroppedAt(s.Body, 2); !got["a"] {
		t.Fatalf("binding a must drop after its last use at stmt 2: %v", s.Body.Drops)
	}
	if len(s.Body.Unproven) != 0 {
		t.Fatalf("both uses are consuming, so a is proven: %v", s.Body.Unproven)
	}

	csrc := emitProgram(t, src, 1)
	if !strings.Contains(csrc, "= bel_rc_dup(b0)") {
		t.Fatalf("expected a dup of b0 at the sharing site:\n%s", csrc)
	}
	if !strings.Contains(csrc, "(void)bel_rc_drop(b0);") {
		t.Fatalf("expected one drop of b0:\n%s", csrc)
	}
	// Exactly one drop for the binding, exactly one dup.
	if n := strings.Count(csrc, "(void)bel_rc_drop(b0);"); n != 1 {
		t.Fatalf("want exactly one drop of b0, got %d", n)
	}
	if n := strings.Count(csrc, "= bel_rc_dup(b0)"); n != 1 {
		t.Fatalf("want exactly one dup of b0, got %d", n)
	}
}

// A branch body runs conditionally, so a use inside it is an escape: the body
// cannot prove a single last-use point and classifies the binding COUNT.
func TestRCBranchIsConservative(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f(n: Int) -> Int
{
  let a = Box(v: 1)
  when is_positive(n) {
    let _ = a.v
  } else {
    let _ = a.v
  }
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if !rcHasName(s.Body.Unproven, "a") {
		t.Fatalf("a branch use must leave a unproven: %v", s.Body.Unproven)
	}
	if len(s.Body.Drops) != 0 {
		t.Fatalf("a branch use must emit no drop: %v", s.Body.Drops)
	}
	if len(s.Body.Dups) != 0 {
		t.Fatalf("a branch use must emit no dup: %v", s.Body.Dups)
	}
}

// A loop source outlives the iterations; its use is an escape and the binding is
// classified COUNT.
func TestRCLoopSourceIsConservative(t *testing.T) {
	src := `fn f() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs { let _ = x }
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if !rcHasName(s.Body.Unproven, "xs") {
		t.Fatalf("a loop source must leave xs unproven: %v", s.Body.Unproven)
	}
	if len(s.Body.Drops) != 0 {
		t.Fatalf("a loop source must emit no drop: %v", s.Body.Drops)
	}
	if len(s.Body.Dups) != 0 {
		t.Fatalf("a loop source must emit no dup: %v", s.Body.Dups)
	}
}

// A fresh binding with zero uses is dead: it is reclaimed immediately after its
// own defining statement.
func TestRCDeadBindingDropsImmediately(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f() -> Int
{
  let a = Box(v: 1)
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if got := rcDroppedAt(s.Body, 0); !got["a"] {
		t.Fatalf("dead binding must drop at its definition: %v", s.Body.Drops)
	}
	if len(s.Body.Dups) != 0 {
		t.Fatalf("dead binding must not dup: %v", s.Body.Dups)
	}
	if len(s.Body.Unproven) != 0 {
		t.Fatalf("dead binding is proven: %v", s.Body.Unproven)
	}
	if len(s.Body.Sites) != 0 {
		t.Fatalf("dead binding has no use sites: %v", s.Body.Sites)
	}

	csrc := emitProgram(t, src, 1)
	if !strings.Contains(csrc, "(void)bel_rc_drop(b0);") {
		t.Fatalf("expected the dead binding to drop:\n%s", csrc)
	}
}

// `let y = a` shares ownership with the new name without duplicating the block:
// the count path follows the alias, so the original binding is not dropped (and
// the alias name is not tracked). Dropping `a` at the alias would be a
// use-after-free risk once `y` is read.
func TestRCAliasFollowsTheAlias(t *testing.T) {
	src := `type Box {
  v: Int
}

fn f() -> Int
{
  let a = Box(v: 1)
  let y = a
  let c = y.v
  0
}
`
	s := rcSummaryOf(t, rcProgram(t, src), "f")

	if !rcHasName(s.Body.Unproven, "a") {
		t.Fatalf("an aliased binding must be unproven: %v", s.Body.Unproven)
	}
	if len(s.Body.Drops) != 0 {
		t.Fatalf("an aliased binding must not be dropped: %v", s.Body.Drops)
	}
	if len(s.Body.Dups) != 0 {
		t.Fatalf("an alias must not emit a dup: %v", s.Body.Dups)
	}

	csrc := emitProgram(t, src, 1)
	if strings.Contains(csrc, "bel_rc_drop(b0)") {
		t.Fatalf("aliased binding must not be dropped:\n%s", csrc)
	}
}
