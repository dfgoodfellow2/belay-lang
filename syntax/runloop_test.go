package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// runloopFull is the full surface: every header clause, the optional
// `invariant`, two grants, and two arms.
const runloopFull = `runloop orders
  on inbox(OrderMsg)
  capacity 4096
  drain at_most(8192)
  state OrderDesk
  init load_desk(config)
  invariant desk_consistent
  ensures desk_ordered
  pin "orders.pin"
  with record: DbCapability, audit: AuditCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
  when OrderMsg.Paid(id) -> settle(id)
}
`

func TestParseRunloopFull(t *testing.T) {
	f, err := syntax.Parse("t.belay", []byte(runloopFull))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d, want 1", len(f.Decls))
	}
	d, ok := f.Decls[0].(*syntax.RunloopDecl)
	if !ok {
		t.Fatalf("decl = %T, want *syntax.RunloopDecl", f.Decls[0])
	}
	if d.Name != "orders" {
		t.Errorf("name = %q, want orders", d.Name)
	}
	if d.Inbox == nil || d.Inbox.String() != "OrderMsg" {
		t.Errorf("inbox = %v, want OrderMsg", d.Inbox)
	}
	if d.Capacity != 4096 {
		t.Errorf("capacity = %d, want 4096", d.Capacity)
	}
	if d.Drain != 8192 {
		t.Errorf("drain = %d, want 8192", d.Drain)
	}
	if d.State == nil || d.State.String() != "OrderDesk" {
		t.Errorf("state = %v, want OrderDesk", d.State)
	}
	if d.Init == nil || d.Init.Canonical() != "load_desk(config)" {
		t.Errorf("init = %v, want load_desk(config)", d.Init)
	}
	if d.Invariant != "desk_consistent" {
		t.Errorf("invariant = %q, want desk_consistent", d.Invariant)
	}
	if d.Ensures != "desk_ordered" {
		t.Errorf("ensures = %q, want desk_ordered", d.Ensures)
	}
	if d.Pin != "orders.pin" {
		t.Errorf("pin = %q, want orders.pin", d.Pin)
	}
	if len(d.Grants) != 2 {
		t.Fatalf("grants = %d, want 2", len(d.Grants))
	}
	if d.Grants[0].Name != "record" || d.Grants[0].CapType.String() != "DbCapability" {
		t.Errorf("grant[0] = %q: %s", d.Grants[0].Name, d.Grants[0].CapType)
	}
	if d.Grants[1].Name != "audit" || d.Grants[1].CapType.String() != "AuditCapability" {
		t.Errorf("grant[1] = %q: %s", d.Grants[1].Name, d.Grants[1].CapType)
	}
	if len(d.Arms) != 2 {
		t.Fatalf("arms = %d, want 2", len(d.Arms))
	}
	if d.Arms[0].Variant != "OrderMsg.Placed" ||
		syntax.CanonicalArgs(d.Arms[0].Bindings) != "p" ||
		d.Arms[0].Handler != "open_order" ||
		syntax.CanonicalArgs(d.Arms[0].Args) != "p" {
		t.Errorf("arm[0] = %#v", d.Arms[0])
	}
	if d.Arms[1].Variant != "OrderMsg.Paid" ||
		syntax.CanonicalArgs(d.Arms[1].Bindings) != "id" ||
		d.Arms[1].Handler != "settle" ||
		syntax.CanonicalArgs(d.Arms[1].Args) != "id" {
		t.Errorf("arm[1] = %#v", d.Arms[1])
	}
}

func TestParseRunloopNoInvariant(t *testing.T) {
	src := `runloop orders
  on inbox(OrderMsg)
  capacity 16
  drain at_most(32)
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d := f.Decls[0].(*syntax.RunloopDecl)
	if d.Invariant != "" {
		t.Errorf("invariant = %q, want empty", d.Invariant)
	}
	if len(d.Grants) != 1 || d.Grants[0].Name != "record" {
		t.Errorf("grants = %#v", d.Grants)
	}
	if len(d.Arms) != 1 {
		t.Errorf("arms = %d, want 1", len(d.Arms))
	}
}

// TestParseRunloopNoWith pins EG-1's grammar rule: the grant list is optional,
// so a pure loop's header ends at `init` (or the optional invariant/ensures/
// pin clauses) and the arms block follows directly.
func TestParseRunloopNoWith(t *testing.T) {
	src := `runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init load_desk(config)
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
	d := parseRunloopDeclOnly(t, src)
	if len(d.Grants) != 0 {
		t.Errorf("grants = %#v, want none", d.Grants)
	}
	if len(d.Arms) != 1 {
		t.Errorf("arms = %d, want 1", len(d.Arms))
	}
}

func TestParseRunloopWithRefusesEmptyGrantList(t *testing.T) {
	src := `runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init load_desk(config)
  with
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
	_, err := syntax.Parse("t.belay", []byte(src))
	if err == nil {
		t.Fatal("parse succeeded, want an error")
	}
	e, ok := err.(*belayerr.Err)
	if !ok || e.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE", err)
	}
}

// TestParseRunloopClauses pins the TP-1 surface: `pin` and `ensures` are
// optional, may appear in either order, and each has exactly one value.
func TestParseRunloopClauses(t *testing.T) {
	t.Run("pin before ensures", func(t *testing.T) {
		src := `runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init load_desk(config)
  pin "orders.pin"
  ensures desk_ordered
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
		d := parseRunloopDeclOnly(t, src)
		if d.Pin != "orders.pin" || d.Ensures != "desk_ordered" {
			t.Errorf("pin/ensures = %q/%q, want orders.pin/desk_ordered", d.Pin, d.Ensures)
		}
	})

	t.Run("ensures before pin", func(t *testing.T) {
		src := `runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init load_desk(config)
  ensures desk_ordered
  pin "orders.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
		d := parseRunloopDeclOnly(t, src)
		if d.Pin != "orders.pin" || d.Ensures != "desk_ordered" {
			t.Errorf("pin/ensures = %q/%q, want orders.pin/desk_ordered", d.Pin, d.Ensures)
		}
	})
}

func TestParseRunloopClauseRefusals(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "duplicate pin",
			src: runloopClauseSource(`  pin "a.pin"
  pin "b.pin"`),
		},
		{
			name: "duplicate ensures",
			src:  runloopClauseSource("  ensures first\n  ensures second"),
		},
		{
			name: "pin without a string",
			src:  runloopClauseSource("  pin orders.pin"),
		},
		{
			name: "interpolated pin",
			src:  runloopClauseSource(`  pin "orders_$name.pin"`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := syntax.Parse("t.belay", []byte(tc.src))
			if err == nil {
				t.Fatal("parse succeeded, want an error")
			}
			e, ok := err.(*belayerr.Err)
			if !ok {
				t.Fatalf("err = %T, want *belayerr.Err", err)
			}
			if e.Code != belayerr.EParse {
				t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
			}
		})
	}
}

func parseRunloopDeclOnly(t *testing.T, src string) *syntax.RunloopDecl {
	t.Helper()
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, ok := f.Decls[0].(*syntax.RunloopDecl)
	if !ok {
		t.Fatalf("decl = %T, want *syntax.RunloopDecl", f.Decls[0])
	}
	return d
}

func runloopClauseSource(clauses string) string {
	return `runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init load_desk(config)
` + clauses + `
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
}

func TestParseRunloopMalformed(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "missing inbox",
			src: `runloop orders
  capacity 4096
  drain at_most(8192)
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`,
		},
		{
			name: "non-Int capacity",
			src: `runloop orders
  on inbox(OrderMsg)
  capacity lots
  drain at_most(8192)
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`,
		},
		{
			name: "missing drain",
			src: `runloop orders
  on inbox(OrderMsg)
  capacity 4096
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`,
		},
		{
			name: "arm missing arrow",
			src: `runloop orders
  on inbox(OrderMsg)
  capacity 4096
  drain at_most(8192)
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) open_order(p)
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := syntax.Parse("t.belay", []byte(tc.src))
			if err == nil {
				t.Fatalf("parse succeeded, want an error")
			}
			e, ok := err.(*belayerr.Err)
			if !ok {
				t.Fatalf("err = %T, want *belayerr.Err", err)
			}
			if e.Code != belayerr.EParse {
				t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
			}
		})
	}
}

// TestRunloopBlockSitesPairFn is the non-negotiable pairing check: the arms
// block is a declaration body and must not be mistaken for a statement body,
// so an ordinary fn block after a runloop (one that itself contains braces)
// still pairs with the fn declaration.
func TestRunloopBlockSitesPairFn(t *testing.T) {
	src := "runloop orders\n" +
		"  on inbox(OrderMsg)\n" +
		"  capacity 4096\n" +
		"  drain at_most(8192)\n" +
		"  state OrderDesk\n" +
		"  init load_desk(config)\n" +
		"  with record: DbCapability\n" +
		"{\n" +
		"  when OrderMsg.Placed(p) -> open_order(p)\n" +
		"}\n" +
		"\n" +
		"fn f(r: Row) -> Row\n" +
		"{\n" +
		"  { r | n = 1 }\n" +
		"}\n"

	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	blocks := syntax.BlockSites([]byte(src))
	if len(blocks) != 1 {
		t.Fatalf("BlockSites = %d, want 1 (the fn body)", len(blocks))
	}
	if !strings.Contains(blocks[0].Text, "| n = 1") {
		t.Errorf("block text = %q, want the fn body", blocks[0].Text)
	}
	if len(f.Decls) != 2 {
		t.Fatalf("decls = %d, want 2", len(f.Decls))
	}
	fn, ok := f.Decls[1].(*syntax.FnDecl)
	if !ok {
		t.Fatalf("decl[1] = %T, want *syntax.FnDecl", f.Decls[1])
	}
	if fn.BodyParsed == nil || !fn.BodyParsed.HasResult {
		t.Errorf("fn body did not parse: %#v", fn.BodyParsed)
	}
}

// TestRunloopIsContextualKeyword pins the `role`/`body`/`rows` precedent:
// `runloop` stays usable as an ordinary name where a declaration cannot begin.
func TestRunloopIsContextualKeyword(t *testing.T) {
	src := `fn f(runloop: Int) -> Int
{
  runloop
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if len(fn.Params) != 1 || fn.Params[0].Name != "runloop" {
		t.Errorf("params = %#v", fn.Params)
	}
}
