package backend

// AP-2a parity: the compiled demo's `identity.verify` dispatch mirrors the gym's
// seeded check (correct creds -> Result.ok(Principal); wrong secret / unknown
// email -> Result.err(AuthError.denied)). The C demo's seeded table is the Go
// SeededUsers twin; this test pins them together.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const ap2aVerifyHarnessC = `#include "belay_rt.h"

#include <stdio.h>
#include <string.h>

static bel_gym G;

static int is_result(bel_val v, const char *c) {
    return v.tag == BEL_ENUM && strcmp(v.case_name, c) == 0;
}

static int mode_verify(void) {
    bel_gym *g = &G;
    bel_val cap = bel_cap(NULL, "identity", "id");
    bel_val args[2];
    bel_val r;
    int bad = 0;

    args[0] = bel_string(NULL, "student@demo.belay");
    args[1] = bel_string(NULL, "demo-student");
    r = bel_dispatch(g, cap, "verify", args, 2, 1, 1);
    if (!is_result(r, "ok")) { fprintf(stderr, "good creds not ok\n"); bad = 1; }

    args[1] = bel_string(NULL, "wrong");
    r = bel_dispatch(g, cap, "verify", args, 2, 1, 1);
    if (!is_result(r, "err")) { fprintf(stderr, "wrong secret not err\n"); bad = 1; }

    args[0] = bel_string(NULL, "nobody@demo.belay");
    args[1] = bel_string(NULL, "demo-student");
    r = bel_dispatch(g, cap, "verify", args, 2, 1, 1);
    if (!is_result(r, "err")) { fprintf(stderr, "unknown email not err\n"); bad = 1; }

    return bad;
}

int main(void) {
    bel_gym_init(&G, 1);
    if (mode_verify() != 0) {
        return 1;
    }
    printf("OK verify\n");
    return 0;
}
`

func TestIdentityVerifyParity(t *testing.T) {
	requireCC(t)
	bin := buildServeBinary(t, ap2aVerifyHarnessC, "verify_parity", false)
	cmd := exec.Command(bin)
	cmd.Dir = filepath.Dir(bin)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("verify parity: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "OK verify") {
		t.Fatalf("verify parity missing evidence:\n%s", out.String())
	}
}
