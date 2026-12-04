package interp

import (
	"bytes"
	"strings"
	"testing"
)

// principalRoleProgram reads the granted role back and guards on it. The
// annotation says Teacher, so the badge check's happy path prints the role.
const principalRoleProgram = `role Teacher

fn main(p: Principal<Teacher>, out: PrintCapability) -> Int
{
  let role: String = p.role()
  when is_not_equal(role, "Teacher") {
    let _ = out.print("forbidden")
    1
  } else {
    let _ = out.print(role)
    0
  }
}
`

// TestPrincipalRoleReaderReadsGrantedRole pins the interpreter half of the role
// reader: the entry binder mints a Teacher Principal, and `p.role()` returns
// that granted role as a String.
func TestPrincipalRoleReaderReadsGrantedRole(t *testing.T) {
	res := runSource(t, principalRoleProgram, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(0) {
		t.Fatalf("main returned %v, want 0", res.val)
	}
	if !strings.Contains(res.out, "Teacher") {
		t.Fatalf("output = %q, want the granted role", res.out)
	}
}

// TestPrincipalRoleBadgeRefusesMismatchedRole constructs the refusal's input at
// the harness seam: `--as Student` overrides the annotation, so the value is a
// synthetic PrincipalValue{Role: "Student"} while the program's guard names
// Teacher. The badge check must refuse rather than treat the annotation as
// proof. A receipt is not a boundary.
func TestPrincipalRoleBadgeRefusesMismatchedRole(t *testing.T) {
	prog := loadSource(t, principalRoleProgram)
	var buf bytes.Buffer
	gym := NewGym(1, &buf)
	gym.SetAsRole("Student", "s1")
	in := New(prog, gym, Options{})
	v, err := in.RunEntry()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if v != IntValue(1) {
		t.Fatalf("main returned %v, want the refusal (1)", v)
	}
	if !strings.Contains(buf.String(), "forbidden") {
		t.Fatalf("output = %q, want the badge refusal", buf.String())
	}
}

// TestPrincipalRoleReaderOnSyntheticValue pins the dispatch itself: a synthetic
// Student value reads back exactly Student, and any other verb is a loud
// refusal rather than a silent no-op.
func TestPrincipalRoleReaderOnSyntheticValue(t *testing.T) {
	in := New(loadSource(t, principalRoleProgram), NewGym(1, nil), Options{})
	got, derr := in.dispatchPrincipal(PrincipalValue{Role: "Student"}, "role", nil, 0, 0)
	if derr != nil {
		t.Fatalf("role dispatch: %v", derr)
	}
	if got != StringValue("Student") {
		t.Fatalf("role = %v, want Student", got)
	}
	if _, derr := in.dispatchPrincipal(PrincipalValue{Role: "Student"}, "mint", nil, 0, 0); derr == nil {
		t.Fatal("Principal.mint must be a loud refusal")
	}
}
