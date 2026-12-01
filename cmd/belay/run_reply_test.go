package main

import (
	"strings"
	"testing"
)

// T-2 non-socket mirror: `belay run --route` uses the same MapRouteResponse as
// the socket. 200/201 print the body value, 204 prints nothing, and failures
// print the coarse status/error envelope.

const replyRunProgram = `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

route GET /ok public -> Reply<Int, Conflict>
{
  Reply.ok(7)
}

route POST /created public_write
  (n: Int)
  -> Reply<Account, Conflict>
  requires at_most(10, n)
{
  Reply.created(value: Account(id: n), location: "/accounts/" ++ n.to_str())
}

route GET /gone public -> Reply<Int, Conflict>
{
  Reply.no_content
}

route GET /conflict public -> Reply<Int, Conflict>
{
  Reply.conflict(Conflict.duplicate)
}

route GET /unprocessable public -> Reply<Int, Conflict>
{
  Reply.unprocessable(Conflict.duplicate)
}

route GET /boom public -> Reply<Int, Conflict>
{
  Reply.err(Conflict.duplicate)
}
`

func TestRunRouteReplyStatuses(t *testing.T) {
	path := writeTemp(t, "reply_run.belay", replyRunProgram)
	cases := []struct {
		name     string
		args     []string
		wantOut  string
		wantMiss string
	}{
		{
			name:    "ok",
			args:    []string{"run", "--route", "GET /ok", path},
			wantOut: "7\n",
		},
		{
			name:    "created",
			args:    []string{"run", "--route", "POST /created", "--param", "n=9", path},
			wantOut: "Account{id: 9}\n",
		},
		{
			name:     "no_content",
			args:     []string{"run", "--route", "GET /gone", path},
			wantMiss: "Account",
		},
		{
			name:    "conflict",
			args:    []string{"run", "--route", "GET /conflict", path},
			wantOut: `{"status":409,"error":"Conflict"}`,
		},
		{
			name:    "unprocessable",
			args:    []string{"run", "--route", "GET /unprocessable", path},
			wantOut: `{"status":422,"error":"Unprocessable"}`,
		},
		{
			name:    "err coarse 500",
			args:    []string{"run", "--route", "GET /boom", path},
			wantOut: `{"status":500,"error":"internal"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "", tc.args...)
			if code != 0 {
				t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
			}
			if tc.wantOut != "" && !strings.Contains(stdout, tc.wantOut) {
				t.Fatalf("stdout = %q, want it to contain %q", stdout, tc.wantOut)
			}
			if tc.wantMiss != "" && strings.Contains(stdout, tc.wantMiss) {
				t.Fatalf("stdout = %q, want no %q", stdout, tc.wantMiss)
			}
		})
	}
}
