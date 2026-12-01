package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// P7-007: a route's `requires at_most(cap, subject)` must be enforced when the
// cap is SYMBOLIC (a bound Int parameter), not only when it is a literal. Both
// operands are bound before the body runs, so the guard resolves them against
// the concrete request values. This is the honest enforcement: a bare
// `requires` is a check-time assumption (the prover emits no VC for it).
const routeBoundsProgram = `route GET /sym public
  (limit: Int, n: Int) -> Int
  requires at_most(limit, n)
{
  n
}

route GET /lit public
  (n: Int) -> Int
  requires at_most(10, n)
{
  n
}

route GET /named public
  (cap: Int, subject: Int) -> Int
  requires at_most(cap: cap, subject: subject)
{
  subject
}
`

func TestRouteBoundsSymbolicCapEnforced(t *testing.T) {
	prog := loadSource(t, routeBoundsProgram)
	cases := []struct {
		name    string
		method  string
		path    string
		params  map[string]string
		wantErr bool
	}{
		{"symbolic at cap", "GET", "/sym", map[string]string{"limit": "2", "n": "2"}, false},
		{"symbolic over cap", "GET", "/sym", map[string]string{"limit": "1", "n": "2"}, true},
		{"symbolic far over cap", "GET", "/sym", map[string]string{"limit": "3", "n": "999999"}, true},
		{"literal at cap control", "GET", "/lit", map[string]string{"n": "10"}, false},
		{"literal over cap control", "GET", "/lit", map[string]string{"n": "11"}, true},
		{"named at cap", "GET", "/named", map[string]string{"cap": "2", "subject": "2"}, false},
		{"named over cap", "GET", "/named", map[string]string{"cap": "1", "subject": "2"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := New(prog, NewGym(1, nil), Options{})
			_, err := in.RunRoute(tc.method, tc.path, tc.params)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("RunRoute = %v, want success", err)
				}
				return
			}
			if err == nil {
				t.Fatal("RunRoute succeeded, want a client-fault refusal")
			}
			if err.Code != belayerr.ERuntime || !err.IsClientFault() {
				t.Fatalf("error = %v (code %s, client-fault %v), want E_RUNTIME client fault",
					err, err.Code, err.IsClientFault())
			}
			if !strings.Contains(err.Msg, "at_most") {
				t.Fatalf("message = %q, want it to name the at_most bound", err.Msg)
			}
		})
	}
}
