package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// P7-007: the symbolic-cap page bound is enforced on both request surfaces.
// `requires at_most(limit, n)` has no literal cap; the runtime resolves both
// bound Int parameters against the concrete request and refuses an over-cap
// subject as a client fault (run exit 4, serve 400), never a clamp.
const symbolicBoundsProgram = `route GET /sym public
  (limit: Int, n: Int) -> Int
  requires at_most(limit, n)
{
  n
}
`

func TestRunSymbolicCapOverCapIsClientFault(t *testing.T) {
	path := writeTemp(t, "symbolic_bounds.belay", symbolicBoundsProgram)
	code, stdout, stderr := runCLI(t, "", "run", "--route", "GET /sym",
		"--param", "limit=1", "--param", "n=2", path)
	if code != 4 {
		t.Fatalf("over-cap run exit = %d, want 4 (stdout %q, stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "at_most") {
		t.Fatalf("stderr = %q, want it to name the at_most bound", stderr)
	}

	code, stdout, stderr = runCLI(t, "", "run", "--route", "GET /sym",
		"--param", "limit=2", "--param", "n=2", path)
	if code != 0 {
		t.Fatalf("at-cap run exit = %d, want 0 (stdout %q, stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "2") {
		t.Fatalf("at-cap stdout = %q, want the body value 2", stdout)
	}
}

func TestServeSymbolicCapOverCapIs400(t *testing.T) {
	path := writeRepoProgram(t, "symbolic_bounds.belay", symbolicBoundsProgram, "--listen")
	var out, errText bytes.Buffer
	rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	base := startHandler(t, rt)

	atCap, _ := getReply(t, base, "/sym?limit=2&n=2")
	if atCap.StatusCode != http.StatusOK {
		t.Fatalf("GET /sym?limit=2&n=2 = %d, want 200", atCap.StatusCode)
	}
	over, overBody := getReply(t, base, "/sym?limit=1&n=2")
	if over.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET /sym?limit=1&n=2 = %d, want 400 (body %q)", over.StatusCode, overBody)
	}
	if !strings.Contains(overBody, "BadRequest.parameter") {
		t.Fatalf("over-cap body = %q, want the coarse BadRequest.parameter envelope", overBody)
	}
	if strings.Contains(overBody, "at_most") || strings.Contains(overBody, "= 2") {
		t.Fatalf("over-cap body leaked the bound detail: %q", overBody)
	}
	if got := over.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("over-cap X-Content-Type-Options = %q, want nosniff", got)
	}
}
