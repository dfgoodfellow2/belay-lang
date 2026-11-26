package syntax_test

import (
	"reflect"
	"strings"
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

func TestParseStructDeclaration(t *testing.T) {
	f := parseFixture(t, "types/branch_proven.belay")
	if len(f.Decls) == 0 {
		t.Fatal("no declarations")
	}
	d, ok := f.Decls[0].(*syntax.TypeDecl)
	if !ok {
		t.Fatalf("first declaration = %T, want *syntax.TypeDecl", f.Decls[0])
	}
	if d.Name != "Account" || len(d.Fields) != 2 {
		t.Fatalf("declaration = %#v", d)
	}
	if d.Fields[0].Name != "owner" || d.Fields[0].Type.Name != "String" {
		t.Errorf("field 0 = %#v", d.Fields[0])
	}
	bal := d.Fields[1]
	if bal.Name != "balance" || bal.Type.Name != "Int" || bal.Taint {
		t.Errorf("field 1 = %#v", bal)
	}
	if bal.Claim == nil {
		t.Fatal("balance must carry a where claim")
	}
	if got := syntax.RenderClaim(bal.Claim); got != "balance >= 0" {
		t.Errorf("claim = %q, want %q", got, "balance >= 0")
	}
}

func TestParseTaintField(t *testing.T) {
	f := parseFixture(t, "types/taint_field.belay")
	d, ok := f.Decls[0].(*syntax.TypeDecl)
	if !ok || d.Name != "Session" {
		t.Fatalf("first declaration = %#v", f.Decls[0])
	}
	token := d.Fields[1]
	if token.Name != "token" || !token.Taint || token.Type.Name != "String" {
		t.Errorf("token field = %#v, want a tainted String", token)
	}
}

func TestParseEnumDeclaration(t *testing.T) {
	f := parseFixture(t, "types/enum_dispatch.belay")
	d, ok := f.Decls[0].(*syntax.EnumDecl)
	if !ok {
		t.Fatalf("first declaration = %T, want *syntax.EnumDecl", f.Decls[0])
	}
	if d.Name != "SessionState" || len(d.Cases) != 3 {
		t.Fatalf("declaration = %#v", d)
	}
	if d.Cases[0].Name != "guest" || d.Cases[0].Payload != nil {
		t.Errorf("case 0 = %#v, want a nullary guest", d.Cases[0])
	}
	authed := d.Cases[1]
	if authed.Name != "authed" || authed.Payload == nil || authed.Payload.Name != "p" || authed.Payload.Type.Name != "Principal" {
		t.Errorf("case 1 = %#v", authed)
	}
	locked := d.Cases[2]
	if locked.Name != "locked" || locked.Payload == nil || locked.Payload.Name != "until" || locked.Payload.Type.Name != "Time" {
		t.Errorf("case 2 = %#v", locked)
	}
}

func TestParseNamedConstruction(t *testing.T) {
	src := `fn open(owner: String, x: Int) -> Account
{
  Account(owner: owner, balance: x)
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn, ok := f.Decls[0].(*syntax.FnDecl)
	if !ok || fn.BodyParsed == nil {
		t.Fatalf("declaration = %#v", f.Decls[0])
	}
	call, ok := fn.BodyParsed.Result.(*syntax.CallBodyExpr)
	if !ok {
		t.Fatalf("result = %T, want *syntax.CallBodyExpr", fn.BodyParsed.Result)
	}
	callee, ok := call.Callee.(*syntax.SymExpr)
	if !ok || callee.Name != "Account" {
		t.Fatalf("callee = %#v", call.Callee)
	}
	if len(call.Args) != 2 {
		t.Fatalf("args = %d, want 2", len(call.Args))
	}
	a0, ok := call.Args[0].(*syntax.NamedArgExpr)
	if !ok || a0.Name != "owner" {
		t.Errorf("arg 0 = %#v", call.Args[0])
	}
	a1, ok := call.Args[1].(*syntax.NamedArgExpr)
	if !ok || a1.Name != "balance" {
		t.Errorf("arg 1 = %#v", call.Args[1])
	}
}

func TestFormatTypeAndEnum(t *testing.T) {
	src := `type Account {
  owner: String
  balance: Int where balance >= 0
  taint token: String
}

enum SessionState {
  guest
  authed(p: Principal)
  locked(until: Time)
}
`
	out, err := belayfmt.FormatSource("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if string(out) != src {
		t.Fatalf("canonical form:\n%s\nwant:\n%s", out, src)
	}
	// Round-trip: formatting the formatted source is a fixed point.
	again, err := belayfmt.FormatSource("t.belay", out)
	if err != nil {
		t.Fatalf("reparse formatted: %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("format is not a fixed point")
	}
}

func TestFieldClaimGreaterThan(t *testing.T) {
	src := `type T {
  n: Int where n > 0
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d := f.Decls[0].(*syntax.TypeDecl)
	if got := syntax.RenderClaim(d.Fields[0].Claim); got != "n > 0" {
		t.Errorf("claim = %q, want `n > 0`", got)
	}
}

func TestTypeBodyDoesNotConsumeFnBlocks(t *testing.T) {
	src := `type T {
  n: Int
}

fn f(n: Int) -> Int
{
  n
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// BlockSites must skip the type body, so the fn body is the first (and
	// only) statement body and parses with a result.
	blocks := syntax.BlockSites([]byte(src))
	if len(blocks) != 1 {
		t.Fatalf("BlockSites = %d, want 1 (the fn body)", len(blocks))
	}
	if !strings.Contains(blocks[0].Text, "n") {
		t.Errorf("block text = %q", blocks[0].Text)
	}
	fn := f.Decls[1].(*syntax.FnDecl)
	if fn.BodyParsed == nil || !fn.BodyParsed.HasResult {
		t.Errorf("fn body did not parse: %#v", fn.BodyParsed)
	}
}

func TestParseRecordUpdate(t *testing.T) {
	src := `fn adjust(acct: Account, d: Int) -> Account
{
  { acct | balance = acct.balance + d, owner = "grace" }
}
`
	f, err := syntax.Parse("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	up, ok := fn.BodyParsed.Result.(*syntax.UpdateExpr)
	if !ok {
		t.Fatalf("result = %T, want *syntax.UpdateExpr", fn.BodyParsed.Result)
	}
	recv, ok := up.Recv.(*syntax.SymExpr)
	if !ok || recv.Name != "acct" {
		t.Errorf("receiver = %#v", up.Recv)
	}
	if len(up.Fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(up.Fields))
	}
	if up.Fields[0].Name != "balance" || up.Fields[1].Name != "owner" {
		t.Errorf("field order = %q, %q", up.Fields[0].Name, up.Fields[1].Name)
	}
	if _, ok := up.Fields[0].Value.(*syntax.BinExpr); !ok {
		t.Errorf("balance value = %T, want *syntax.BinExpr", up.Fields[0].Value)
	}

	want := "{ acct | balance = acct.balance + d, owner = \"grace\" }"
	if got := syntax.RenderBody(fn.BodyParsed); got != want {
		t.Errorf("canonical = %q, want %q", got, want)
	}

	out, err := belayfmt.FormatSource("t.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(string(out), want) {
		t.Errorf("formatted output missing canonical update:\n%s", out)
	}
	f2, err := syntax.Parse("t.belay", out)
	if err != nil {
		t.Fatalf("reparse formatted: %v", err)
	}
	if !reflect.DeepEqual(f, f2) {
		t.Errorf("format is not AST-preserving for a record update")
	}
}
