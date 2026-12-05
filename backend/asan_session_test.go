package backend

// AP-1 ASan presence (the pass-10 rule: new C surface ⇒ its harness in the same
// increment). Exercises the session store's mint/resolve/revoke and the dual-TTL
// resolve: idle expiry (with the sliding refresh) and absolute expiry, plus the
// lineage carried on the resolved row.

import (
	"strings"
	"testing"
)

const ap1SessionHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>

static int check_status(const char *want, const char *got, const char *label) {
    if (strcmp(want, got) != 0) {
        fprintf(stderr, "%s: status %s, want %s\n", label, got, want);
        return 1;
    }
    return 0;
}

static int mode_session(void) {
    bel_session_store *st = bel_rt_session_store_new();
    bel_session_row row;
    bel_session_row out;
    char *tok;
    if (st == NULL) {
        fprintf(stderr, "store_new failed\n");
        return 1;
    }
    memset(&row, 0, sizeof row);
    row.role = "Student";
    row.user = "s1";
    row.school = "sch1";
    row.write = 0;
    row.lineage = 7;
    row.created = 10;
    row.expires_at = 1000;
    row.device = "web";

    /* Absolute TTL + lineage carried on resolve. */
    tok = bel_rt_session_mint(st, &row);
    if (tok == NULL) {
        fprintf(stderr, "mint failed\n");
        return 1;
    }
    memset(&out, 0, sizeof out);
    if (check_status("", bel_rt_session_resolve(st, tok, 500, &out), "live")) return 1;
    if (out.lineage != 7 || out.created != 10 || out.device == NULL || strcmp(out.device, "web") != 0) {
        fprintf(stderr, "lineage/created/device not carried\n");
        return 1;
    }
    if (check_status("expired", bel_rt_session_resolve(st, tok, 2000, NULL), "absolute")) return 1;
    free(tok);

    /* Idle TTL: the sliding window refreshes on activity, then idles out. */
    row.idle_ttl = 100;
    row.idle_expires_at = 150;
    row.expires_at = 100000;
    tok = bel_rt_session_mint(st, &row);
    if (tok == NULL) {
        fprintf(stderr, "mint2 failed\n");
        return 1;
    }
    if (check_status("", bel_rt_session_resolve(st, tok, 140, NULL), "idle-live")) return 1; /* refresh -> 240 */
    if (check_status("", bel_rt_session_resolve(st, tok, 230, NULL), "idle-refreshed")) return 1;
    if (check_status("expired", bel_rt_session_resolve(st, tok, 500, NULL), "idle-expired")) return 1;
    free(tok);

    /* Revoke then resolve is refused. */
    row.idle_ttl = 0;
    row.idle_expires_at = 0;
    row.expires_at = 100000;
    tok = bel_rt_session_mint(st, &row);
    bel_rt_session_revoke(st, tok);
    if (check_status("denied", bel_rt_session_resolve(st, tok, 1, NULL), "revoked")) return 1;
    free(tok);

    bel_rt_session_store_free(st);
    return 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "session";
    (void)mode;
    if (mode_session() != 0) {
        return 1;
    }
    printf("OK session\n");
    return 0;
}
`

func TestASanSessionStore(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, ap1SessionHarnessC, "asan_session", true)
	stdout, stderr, code := runASanHarness(t, bin, "session")
	assertASanClean(t, "session", stderr)
	if code != 0 {
		t.Fatalf("session exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "OK session") {
		t.Fatalf("session missing the canonical evidence:\n%s", stdout)
	}
}

// The same C harness, built WITHOUT sanitizers, runs in the ordinary gate: it
// asserts the store's dual-TTL semantics (idle refresh + idle expiry, absolute
// expiry, revoke-denied, lineage carried). This is the interp↔C parity claim:
// both tiers agree on the STATUS of every record transition (tokens differ by
// construction — deterministic ids in the gym, OS entropy in the C store — the
// R2 tier-clock precedent).
func TestSessionStoreDualTTLParity(t *testing.T) {
	requireCC(t)
	bin := buildServeBinary(t, ap1SessionHarnessC, "session_parity", false)
	stdout, stderr, code := runASanHarness(t, bin, "session")
	if code != 0 {
		t.Fatalf("session parity exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "OK session") {
		t.Fatalf("session parity missing evidence:\n%s", stdout)
	}
}
