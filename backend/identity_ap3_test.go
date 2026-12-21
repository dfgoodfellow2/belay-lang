package backend

// AP-3: the compiled store's lineage/holder revocation and the freshness
// preflight. A hand harness drives the real C store and the real route
// dispatcher; the ASan variant runs the same surface under ASan/UBSan (the
// pass-10 rule: new store primitives + the compare paths ship their harness in
// the same increment).

import (
	"os/exec"
	"strings"
	"testing"
)

const identityAP3HarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failures;
static int handler_hits;

static void check(int cond, const char *what) {
    printf("%s %s\n", cond ? "ok" : "FAIL", what);
    if (!cond) {
        failures++;
    }
}

static bel_session_row mkrow(const char *role, const char *user, int64_t lineage,
                             int64_t created) {
    bel_session_row r;
    memset(&r, 0, sizeof r);
    r.role = role;
    r.user = user;
    r.school = "";
    r.lineage = lineage;
    r.created = created;
    return r;
}

static int mode_lineage(void) {
    bel_session_store *st = bel_rt_session_store_new();
    bel_session_row r = mkrow("Student", "s1", 7, 100);
    char *t1;
    char *t2;
    bel_session_row out;
    int n;

    check(st != NULL, "store new");
    t1 = bel_rt_session_mint(st, &r);
    check(t1 != NULL, "mint lineage-7 token");
    t2 = bel_rt_session_rotate(st, t1);
    check(t2 != NULL, "rotate to a fresh token");
    check(strcmp(bel_rt_session_resolve(st, t1, 0, &out), "denied") == 0,
          "the rotated-from token is denied");
    check(strcmp(bel_rt_session_resolve(st, t2, 0, &out), "") == 0,
          "the rotated-to token is live and keeps the lineage");
    check(out.lineage == 7 && out.created == 100, "rotation preserves lineage + created");

    n = bel_rt_session_revoke_lineage(st, 7);
    check(n == 1, "revoke_lineage killed the surviving descendant");
    check(strcmp(bel_rt_session_resolve(st, t2, 0, &out), "denied") == 0,
          "both ids of the lineage are now denied");

    free(t1);
    free(t2);
    bel_rt_session_store_free(st);
    return failures;
}

static int mode_holder(void) {
    bel_session_store *st = bel_rt_session_store_new();
    bel_session_row row = mkrow("Student", "s1", 1, 0);
    char *a;
    char *b;
    char *t;
    bel_session_row out;
    int n;

    check(st != NULL, "store new");
    a = bel_rt_session_mint(st, &row);
    row.lineage = 2;
    b = bel_rt_session_mint(st, &row);
    row = mkrow("Teacher", "t1", 3, 0);
    t = bel_rt_session_mint(st, &row);
    check(a && b && t, "three sessions minted");

    n = bel_rt_session_revoke_holder(st, "s1", "Student");
    check(n == 2, "revoke_holder killed both s1 sessions in one call");
    check(strcmp(bel_rt_session_resolve(st, a, 0, &out), "denied") == 0, "s1 #1 denied");
    check(strcmp(bel_rt_session_resolve(st, b, 0, &out), "denied") == 0, "s1 #2 denied");
    check(strcmp(bel_rt_session_resolve(st, t, 0, &out), "") == 0,
          "the other holder's session is untouched");

    free(a);
    free(b);
    free(t);
    bel_rt_session_store_free(st);
    return failures;
}

/* The freshness preflight: one Principal route with a 2000 ms window. */
static bel_val fresh_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    return bel_int(NULL, 1);
}

static const bel_route_param fresh_params[] = {
    {"p", BEL_PARAM_PRINCIPAL, "Student", 0, NULL, NULL},
};

static int mode_freshness(void) {
    bel_gym G;
    bel_route_table table;
    bel_session_store *st = bel_rt_session_store_new();
    bel_session_row row;
    bel_route_entry entry;
    char *tok;
    bel_http_header hs[BEL_HTTP_MAX_HEADERS];
    bel_http_request req;
    bel_http_response resp;
    char raw[512];
    size_t consumed = 0;
    int r;

    bel_gym_init(&G, 1);
    G.clock_at = 0;
    table.sessions = st;
    table.entries = &entry;
    table.nentries = 1;
    entry.method = "GET";
    entry.path = "/fresh";
    entry.name = "fresh";
    entry.params = fresh_params;
    entry.nparams = 1;
    entry.needs_principal = 1;
    entry.accepts_guest = 0;
    entry.handler = fresh_handler;
    entry.fresh_window = 2000;
    /* The body-binder arc's trailing member: a field-by-field hand-built
     * entry is not zero-filled, so the dispatcher's body-schema read needs
     * the explicit NULL a positional initializer would zero-fill. */
    entry.body_schema = NULL;

    row = mkrow("Student", "s1", 9, bel_now_millis(&G));
    tok = bel_rt_session_mint(st, &row);
    check(tok != NULL, "freshness session minted");
    handler_hits = 0;

    snprintf(raw, sizeof raw,
             "GET /fresh HTTP/1.1\r\nHost: x\r\nCookie: belay_session=%s\r\n\r\n",
             tok);
    memset(&raw[strlen(raw)], 0, 1);
    memset(&req, 0, sizeof req);
    memset(&resp, 0, sizeof resp);
    r = bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS, &consumed);
    check(r > 0, "fresh request parses");
    if (bel_rt_serve_route_dispatch(&G, &req, &table, &resp) == 0) {
        check(resp.status == 200 && handler_hits == 1, "a fresh session passes");
        bel_rt_http_response_free(&resp);
    } else {
        check(0, "fresh dispatch completes");
    }

    /* Advance the logical clock 3 s (clock_at is seconds; the window is 2000 ms). */
    G.clock_at += 3;
    memset(&req, 0, sizeof req);
    memset(&resp, 0, sizeof resp);
    snprintf(raw, sizeof raw,
             "GET /fresh HTTP/1.1\r\nHost: x\r\nCookie: belay_session=%s\r\n\r\n",
             tok);
    r = bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS, &consumed);
    check(r > 0, "stale request parses");
    handler_hits = 0;
    if (bel_rt_serve_route_dispatch(&G, &req, &table, &resp) == 0) {
        check(resp.status == 403, "a stale session is refused 403");
        check(resp.error != NULL && strcmp(resp.error, "AuthError.stale") == 0,
              "the stale refusal is AuthError.stale");
        check(handler_hits == 0, "the stale route body never runs");
        bel_rt_http_response_free(&resp);
    } else {
        check(0, "stale dispatch completes");
    }

    free(tok);
    bel_rt_session_store_free(st);
    return failures;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "lineage";
    int bad;
    if (strcmp(mode, "lineage") == 0) {
        bad = mode_lineage();
    } else if (strcmp(mode, "holder") == 0) {
        bad = mode_holder();
    } else if (strcmp(mode, "freshness") == 0) {
        bad = mode_freshness();
    } else {
        fprintf(stderr, "unknown mode %s\n", mode);
        return 2;
    }
    if (bad != 0) {
        printf("FAILURES %d\n", bad);
        return 1;
    }
    printf("OK %s\n", mode);
    return 0;
}
`

func runAP3Harness(t *testing.T, sanitize bool, mode string) {
	t.Helper()
	bin := buildServeBinary(t, identityAP3HarnessC, "identity_ap3", sanitize)
	cmd := exec.Command(bin, mode)
	if sanitize {
		cmd.Env = asanRunEnv()
	}
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("ap3 harness %s failed: %v\n%s", mode, err, out.String())
	}
	if !strings.Contains(out.String(), "OK "+mode) || strings.Contains(out.String(), "FAIL") {
		t.Fatalf("ap3 harness %s did not report clean success:\n%s", mode, out.String())
	}
}

func TestIdentityAP3Dispatch(t *testing.T) {
	for _, mode := range []string{"lineage", "holder", "freshness"} {
		runAP3Harness(t, false, mode)
	}
}

func TestASanIdentityAP3Dispatch(t *testing.T) {
	requireASan(t)
	for _, mode := range []string{"lineage", "holder", "freshness"} {
		runAP3Harness(t, true, mode)
	}
}
