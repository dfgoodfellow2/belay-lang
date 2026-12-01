package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestReplyConstructionArity pins T-2's closed response vocabulary: `created`
// takes two payloads, every other payload case takes one, and `no_content` is
// nullary. A wrong arity is E_TYPE at the cheap check door, not a runtime
// surprise.
func TestReplyConstructionArity(t *testing.T) {
	clean := checkSource(t, `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

fn create() -> Reply<Account, Conflict>
{
  Reply.created(value: Account(id: 7), location: "/accounts/7")
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("valid Reply.created: %v", clean.Errors)
	}

	positional := checkSource(t, `enum Conflict {
  duplicate
}

fn create() -> Reply<Int, Conflict>
{
  Reply.created(7, "/accounts/7")
}
`)
	if len(positional.Errors) != 0 {
		t.Fatalf("positional Reply.created: %v", positional.Errors)
	}

	cases := []struct {
		name string
		src  string
	}{
		{
			name: "created one payload",
			src: `enum Conflict {
  duplicate
}

fn create() -> Reply<Int, Conflict>
{
  Reply.created(value: 7)
}
`,
		},
		{
			name: "ok two payloads",
			src: `enum Conflict {
  duplicate
}

fn create() -> Reply<Int, Conflict>
{
  Reply.ok(7, 8)
}
`,
		},
		{
			name: "no_content with payload",
			src: `enum Conflict {
  duplicate
}

fn create() -> Reply<Int, Conflict>
{
  Reply.no_content(7)
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := checkSource(t, tc.src)
			if !hasCode(res.Errors, belayerr.EType) {
				t.Fatalf("errors = %v, want E_TYPE", res.Errors)
			}
		})
	}
}

// TestReplyNullaryUnderExpectedType pins the parameterized-nullary rule:
// `Reply.no_content` is a value only when the expected type supplies the
// arguments. A bare nullary case has no inference and is E_TYPE with the
// annotate hint.
func TestReplyNullaryUnderExpectedType(t *testing.T) {
	ok := checkSource(t, `enum Conflict {
  duplicate
}

fn remove() -> Reply<Int, Conflict>
{
  Reply.no_content
}

fn viaLet() -> Int
{
  let r: Reply<Int, Conflict> = Reply.no_content
  let _ = r
  0
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("expected-typed no_content: %v", ok.Errors)
	}

	bare := checkSource(t, `enum Conflict {
  duplicate
}

fn f() -> Int
{
  let r = Reply.no_content
  let _ = r
  0
}
`)
	if !hasCode(bare.Errors, belayerr.EType) {
		t.Fatalf("bare no_content errors = %v, want E_TYPE", bare.Errors)
	}
	if !hasHint(bare.Errors[0], "parameterized enum construction requires a type — annotate the binding") {
		t.Fatalf("hints = %v, want the annotate hint", bare.Errors[0].Hints)
	}
}

// TestReplyDispatchBindsEveryPayload pins the dispatch side of a multi-payload
// case: `created(value, location)` binds both symbols with their substituted
// types. A bare payload case must bind them all.
func TestReplyDispatchBindsEveryPayload(t *testing.T) {
	ok := checkSource(t, `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

fn pick(r: Reply<Account, Conflict>) -> Int
{
  dispatch r on Reply {
    when ok(a) { a.id }
    when created(a, loc) {
      let _ = loc
      a.id
    }
    when no_content { 0 }
    when conflict(reason) {
      let _ = reason
      0
    }
    when unprocessable(reason) {
      let _ = reason
      0
    }
    when err(reason) {
      let _ = reason
      0
    }
  }
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("valid Reply dispatch: %v", ok.Errors)
	}

	missing := checkSource(t, `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

fn pick(r: Reply<Account, Conflict>) -> Int
{
  dispatch r on Reply {
    when ok(a) { a.id }
    when created(a) { a.id }
    when no_content { 0 }
    when conflict(reason) { 0 }
    when unprocessable(reason) { 0 }
    when err(reason) { 0 }
  }
}
`)
	if !hasCode(missing.Errors, belayerr.EDispatch) {
		t.Fatalf("created(a) errors = %v, want E_DISPATCH (missing location binding)", missing.Errors)
	}
}
