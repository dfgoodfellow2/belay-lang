package interp

import (
	"io"
	"strings"
	"testing"

	"github.com/belay-lang/belay/syntax"
)

func attendanceEnumTypes() map[string]*TypeInfo {
	return map[string]*TypeInfo{
		"AttendanceCode": {
			Name: "AttendanceCode",
			Enum: true,
			Cases: []CaseInfo{
				{Name: "Present"},
				{Name: "Late"},
				{Name: "Absent"},
			},
		},
	}
}

func enumType(name string) *syntax.Type {
	return &syntax.Type{Kind: syntax.TypeName, Name: name}
}

// R1: an enum-typed event payload binds the wire's variant NAME to the declared
// enum value.
func TestEventPayloadEnumBindsByName(t *testing.T) {
	types := attendanceEnumTypes()
	v, err := bindEventPayload(enumType("AttendanceCode"), "Late", types)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	ev, ok := v.(EnumValue)
	if !ok {
		t.Fatalf("value = %T, want EnumValue", v)
	}
	if ev.Type != "AttendanceCode" || ev.Case != "Late" {
		t.Fatalf("bound = %+v, want AttendanceCode.Late", ev)
	}
}

// R1: an unknown variant name is refused fail-closed, naming the declared
// variants.
func TestEventPayloadEnumUnknownVariantRefused(t *testing.T) {
	_, err := bindEventPayload(enumType("AttendanceCode"), "Excused", attendanceEnumTypes())
	if err == nil {
		t.Fatal("unknown variant accepted; want a refusal")
	}
	msg := err.Error()
	for _, want := range []string{"Excused", "AttendanceCode", "Present", "Late", "Absent"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal %q does not name %q", msg, want)
		}
	}
}

// R1: the recursion still works — Tainted<Decimal<2>> binds the scaled Int, and
// List<Enum> binds elementwise.
func TestEventPayloadEnumRecursion(t *testing.T) {
	types := attendanceEnumTypes()

	dec := &syntax.Type{Kind: syntax.TypeName, Name: "Decimal",
		Args: []*syntax.Type{{Kind: syntax.TypeLiteral, Lit: "2"}}}
	tinted := &syntax.Type{Kind: syntax.TypeName, Name: "Tainted", Args: []*syntax.Type{dec}}
	v, err := bindEventPayload(tinted, int64(125), types)
	if err != nil {
		t.Fatalf("Tainted<Decimal<2>>: %v", err)
	}
	if dv, ok := v.(DecimalValue); !ok || dv.N != 125 || dv.Scale != 2 {
		t.Fatalf("Tainted<Decimal<2>> = %+v, want {N:125 Scale:2}", v)
	}

	list := &syntax.Type{Kind: syntax.TypeName, Name: "List",
		Args: []*syntax.Type{enumType("AttendanceCode")}}
	v, err = bindEventPayload(list, []any{"Late", "Absent"}, types)
	if err != nil {
		t.Fatalf("List<Enum>: %v", err)
	}
	lv, ok := v.(ListValue)
	if !ok || len(lv) != 2 {
		t.Fatalf("List<Enum> = %+v, want a 2-element list", v)
	}
	if e0, ok := lv[0].(EnumValue); !ok || e0.Case != "Late" {
		t.Fatalf("List<Enum>[0] = %+v, want Late", lv[0])
	}
	if e1, ok := lv[1].(EnumValue); !ok || e1.Case != "Absent" {
		t.Fatalf("List<Enum>[1] = %+v, want Absent", lv[1])
	}
}

// R1 end-to-end: a runloop whose handler receives an enum-typed payload binds
// the variant name from the trace and dispatches on the enum VALUE.
const enumPayloadLoopFixture = `module attendance exposing (boot)

enum AttendanceCode {
  Present
  Late
  Absent
}

enum AttendanceMsg {
  Judged(code: AttendanceCode)
  Closed
}

enum LedgerError {
  Bad
}

type Ledger {
  score: Int
}

fn boot() -> Ledger
{
  Ledger(score: 0)
}

fn judged(ledger: Ledger, code: AttendanceCode) -> Result<Ledger, LedgerError>
{
  dispatch code on AttendanceCode {
    when Present { Result.ok(Ledger(score: ledger.score + 1)) }
    when Late { Result.ok(Ledger(score: ledger.score + 10)) }
    when Absent { Result.ok(Ledger(score: ledger.score + 100)) }
  }
}

fn closed(ledger: Ledger) -> Result<Ledger, LedgerError>
{
  Result.ok(ledger)
}

runloop attendance
  on inbox(AttendanceMsg)
  capacity 8
  drain at_most(16)
  state Ledger
  init boot()
  pin "test.pin"
{
  when AttendanceMsg.Judged(code) -> judged(ledger, code)
  when AttendanceMsg.Closed() -> closed(ledger)
}
`

func TestRunLoopEnumPayloadEndToEnd(t *testing.T) {
	prog := loadSource(t, enumPayloadLoopFixture)
	in := New(prog, NewGym(1, io.Discard), Options{})
	out, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{
		{Variant: "Judged", Fields: map[string]any{"code": "Late"}},
		{Variant: "Judged", Fields: map[string]any{"code": "Absent"}},
		{Variant: "Judged", Fields: map[string]any{"code": "Present"}},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Events) != 3 {
		t.Fatalf("events = %d, want 3", len(out.Events))
	}
	for i, e := range out.Events {
		if !e.OK {
			t.Fatalf("event %d (%s) was not ok: %+v", i, e.Variant, e)
		}
	}
	// Late (+10) then Absent (+100) then Present (+1) = 111.
	if got := Render(out.State); !strings.Contains(got, "score: 111") {
		t.Fatalf("final state = %s, want score 111", got)
	}
}

// R1 end-to-end: an unknown variant name in the trace is refused at runtime.
func TestRunLoopEnumPayloadUnknownRefused(t *testing.T) {
	prog := loadSource(t, enumPayloadLoopFixture)
	in := New(prog, NewGym(1, io.Discard), Options{})
	_, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{
		{Variant: "Judged", Fields: map[string]any{"code": "Excused"}},
	})
	if err == nil || !strings.Contains(err.Error(), "not a variant of enum `AttendanceCode`") {
		t.Fatalf("unknown variant = %v, want a named refusal", err)
	}
}
