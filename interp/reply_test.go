package interp

import "testing"

// TestReplyCreatedAndDispatch pins the runtime half of T-2's multi-payload
// cases: `Reply.created` evaluates two positional or named payloads, and a
// dispatch on Reply binds every payload of the matched case.
func TestReplyCreatedAndDispatch(t *testing.T) {
	res := runSource(t, `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

fn main() -> Int
{
  let r: Reply<Account, Conflict> = Reply.created(value: Account(id: 7), location: "/accounts/7")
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
}`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(7) {
		t.Fatalf("value = %s, want 7", Render(res.val))
	}
}

// TestReplyNoContentIsANullaryValue pins the runtime side of the expected-type
// rule: a parameterized enum's nullary case is an ordinary value.
func TestReplyNoContentIsANullaryValue(t *testing.T) {
	res := runSource(t, `enum Conflict {
  duplicate
}

fn main() -> Int
{
  let r: Reply<Int, Conflict> = Reply.no_content
  dispatch r on Reply {
    when ok(v) { v }
    when created(v, loc) {
      let _ = loc
      v
    }
    when no_content { 42 }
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
}`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(42) {
		t.Fatalf("value = %s, want 42", Render(res.val))
	}
}
