package backend

// NET-2c-i: the C evidence-decode helper's hand harness. A crafted go.net
// evidence Row maps to Result<Response, NetError> across all four paths.

import (
	"os/exec"
	"strings"
	"testing"
)

const netEvidenceHarnessC = `#include "belay_rt.h"

#include <stdio.h>
#include <string.h>

static int failures;

static void check(int cond, const char *what) {
    printf("%s %s\n", cond ? "ok" : "FAIL", what);
    if (!cond) {
        failures++;
    }
}

static bel_val mkrow(int status, const char *body, int refused, const char *reason) {
    const char *names[4] = {"status", "body", "refused", "reason"};
    bel_val vals[4];
    vals[0] = bel_int(NULL, status);
    vals[1] = bel_string(NULL, body);
    vals[2] = bel_bool(NULL, refused);
    vals[3] = bel_string(NULL, reason);
    return bel_record(NULL, "Evidence", names, vals, 4);
}

static int is_case(bel_val v, const char *c) {
    return v.tag == BEL_ENUM && v.case_name != NULL && strcmp(v.case_name, c) == 0;
}

int main(void) {
    bel_gym G;
    bel_val v;
    bel_gym_init(&G, 1);

    v = bel_net_from_evidence(&G, mkrow(200, "hi", 0, ""), 1, 1);
    check(is_case(v, "ok"), "200 -> ok");
    check(v.items[0].tag == BEL_RECORD, "ok payload is a Response record");

    v = bel_net_from_evidence(&G, mkrow(404, "no", 0, ""), 1, 1);
    check(is_case(v, "err") && strcmp(v.items[0].case_name, "status") == 0, "404 -> err(status)");

    v = bel_net_from_evidence(&G, mkrow(0, "", 1, "refused by fake"), 1, 1);
    check(is_case(v, "err") && strcmp(v.items[0].case_name, "refused") == 0, "refused -> err(refused)");

    v = bel_net_from_evidence(&G, mkrow(0, "", 1, "transport: timeout"), 1, 1);
    check(is_case(v, "err") && strcmp(v.items[0].case_name, "timeout") == 0, "deadline -> err(timeout)");

    return failures ? 1 : 0;
}
`

func TestNetFromEvidence(t *testing.T) {
	bin := buildServeBinary(t, netEvidenceHarnessC, "net_evidence", false)
	cmd := exec.Command(bin)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("net evidence harness failed: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "ok 200 -> ok") || strings.Contains(out.String(), "FAIL") {
		t.Fatalf("net evidence harness did not pass all paths:\n%s", out.String())
	}
}
