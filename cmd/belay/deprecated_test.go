package main

import (
	"strings"
	"testing"
)

func TestProofSurfacesDeprecatedAdvisory(t *testing.T) {
	path := writeTemp(t, "dep.belay", `fn old_total(n: Int) -> Int
  deprecated "use new_total(n)"
{
  n
}
`)
	code, stdout, stderr := runCLI(t, "", "proof", path)
	if code != 0 {
		t.Fatalf("proof exit = %d, want 0 (deprecation is advisory) (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "DEPRECATED") || !strings.Contains(stdout, "use new_total(n)") {
		t.Fatalf("proof stdout does not surface the deprecation:\n%s", stdout)
	}
}
