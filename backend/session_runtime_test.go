package backend

// C3-3 increment 1: the opaque session store harness. These tests drive the new
// C unit (runtime/session.c) through the same production runtime compile the
// serve harness uses (header, runtime.c, foreign.c, scheduler.c, serve.c,
// session.c, and the vendored TCB), then exercise it in modes selected by
// argv[1]:
//
//   - session: mint a token, verify the row, rotate, prove the old token is
//              rejected and the new one accepted, and the expiry/revoke paths;
//   - cap:     fill the table to BEL_SESSION_CAP, mint one more, and prove the
//              OLDEST-BORN row was evicted while the rest survive;
//   - restart: a token minted in one store does not resolve in a freshly
//              allocated store (D-SESS: a restart forgets every session);
//   - value:   the BEL_SESSION value surface and its canonical render
//              (`<session Guest>`), plus the dispatch's sealed session-principal
//              mint.
//
// WHY a C harness: the store is a C substrate with no emitted constructor yet
// (route emission and dispatch are increment 2). Calling it from C exactly as
// the transport will is the only honest way to prove the entropy/digest/table
// behaviour against the artifact Build ships.

import (
	"strings"
	"testing"
)

// sessionHarnessC is the C3-3 test driver. It uses only the public header, so it
// proves the shipped surface rather than a private one. Every assertion prints
// `ok <what>` or `FAIL <what>`; the Go test fails on any `FAIL` and on a
// non-zero exit, and additionally greps for the canonical evidence so a mode
// that returns before doing its work cannot pass vacuously.
const sessionHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failures;

static void check(int cond, const char *what) {
    printf("%s %s\n", cond ? "ok" : "FAIL", what);
    if (!cond) {
        failures++;
    }
}

/* The token's wire form is exactly BEL_SESSION_TOKEN_HEX lowercase hex. */
static int is_hex_token(const char *t) {
    size_t i;
    size_t n;
    if (t == NULL) {
        return 0;
    }
    n = strlen(t);
    if (n != BEL_SESSION_TOKEN_HEX) {
        return 0;
    }
    for (i = 0; i < n; i++) {
        if (!((t[i] >= '0' && t[i] <= '9') || (t[i] >= 'a' && t[i] <= 'f'))) {
            return 0;
        }
    }
    return 1;
}

/* The empty resolve string is "live"; anything else is the reason word. */
static const char *word(const char *s) {
    return (s != NULL && s[0] == '\0') ? "live" : s;
}

static bel_session_row make_row(const char *user, int64_t exp) {
    bel_session_row r;
    memset(&r, 0, sizeof r);
    r.role = "Student";
    r.user = user;
    r.school = "school-9";
    r.write = 1;
    r.expires_at = exp;
    return r;
}

static void mode_session(void) {
    bel_session_store *st = bel_rt_session_store_new();
    bel_session_row row;
    bel_session_row got;
    char *t1;
    char *t2;
    char *te;
    char *tv;
    const char *s;

    check(st != NULL, "store new");
    if (st == NULL) {
        return;
    }

    /* Mint: the token is random hex and the table holds exactly one row. */
    row = make_row("u1", 0);
    t1 = bel_rt_session_mint(st, &row);
    check(is_hex_token(t1), "mint is 64 lowercase hex");
    printf("mint token_len=%zu count=%d\n",
           t1 != NULL ? strlen(t1) : (size_t)0, bel_rt_session_count(st));

    /* Verify: a live token yields the row back, including the write bit. */
    memset(&got, 0, sizeof got);
    s = bel_rt_session_resolve(st, t1, 0, &got);
    check(s != NULL && s[0] == '\0', "mint resolves live");
    check(got.role != NULL && strcmp(got.role, "Student") == 0, "row role");
    check(got.user != NULL && strcmp(got.user, "u1") == 0, "row user");
    check(got.school != NULL && strcmp(got.school, "school-9") == 0, "row school");
    check(got.write == 1, "row write bit");
    printf("verify status=%s role=%s user=%s school=%s write=%d exp=%" PRId64 "\n",
           word(s), got.role, got.user, got.school, (int)got.write, got.expires_at);

    /* Absent and empty tokens fail closed. */
    check(strcmp(bel_rt_session_resolve(st, "deadbeefdeadbeef", 0, NULL),
                 "denied") == 0,
          "unknown token denied");
    s = bel_rt_session_resolve(st, "", 0, NULL);
    printf("unknown=denied empty=%s\n", s);
    check(s != NULL && strcmp(s, "denied") == 0, "empty token denied");

    /* Rotate: a fresh distinct token, the old rejected, the new accepted. */
    t2 = bel_rt_session_rotate(st, t1);
    check(is_hex_token(t2), "rotate mints fresh hex");
    check(t2 != NULL && t1 != NULL && strcmp(t1, t2) != 0,
          "rotated token differs");
    printf("rotate fresh=%d distinct=%d count=%d\n",
           is_hex_token(t2),
           (t2 != NULL && t1 != NULL && strcmp(t1, t2) != 0) ? 1 : 0,
           bel_rt_session_count(st));
    s = bel_rt_session_resolve(st, t1, 0, NULL);
    printf("old=%s\n", word(s));
    check(s != NULL && strcmp(s, "denied") == 0, "old token rejected after rotate");
    memset(&got, 0, sizeof got);
    s = bel_rt_session_resolve(st, t2, 0, &got);
    printf("new=%s new_user=%s\n", word(s), got.user);
    check(s != NULL && s[0] == '\0', "new token accepted after rotate");
    check(got.user != NULL && strcmp(got.user, "u1") == 0,
          "rotation preserved the row");
    check(bel_rt_session_count(st) == 1, "old slot reclaimed (count is 1)");

    /* Rotation of an absent token cannot mint. */
    check(bel_rt_session_rotate(st, "not-a-live-token") == NULL,
          "rotate of an unknown token returns NULL");
    printf("rotate_unknown=%s\n",
           bel_rt_session_rotate(st, "not-a-live-token") == NULL ? "null" : "token");

    /* Expiry: at the boundary the row is live; past it, it is "expired" and
     * deleted on observation. */
    row = make_row("u2", INT64_C(1000));
    te = bel_rt_session_mint(st, &row);
    printf("expiry_before=%s\n", word(bel_rt_session_resolve(st, te, 1000, NULL)));
    s = bel_rt_session_resolve(st, te, 1001, NULL);
    printf("expiry_after=%s\n", word(s));
    check(s != NULL && strcmp(s, "expired") == 0, "expired token reports expired");
    printf("expiry_count=%d\n", bel_rt_session_count(st));
    check(bel_rt_session_count(st) == 1, "expired slot deleted on observation");

    /* Revoke: the token resolves denied and is no longer counted. */
    row = make_row("u3", 0);
    tv = bel_rt_session_mint(st, &row);
    bel_rt_session_revoke(st, tv);
    s = bel_rt_session_resolve(st, tv, 0, NULL);
    printf("revoked=%s\n", word(s));
    check(s != NULL && strcmp(s, "denied") == 0, "revoked token denied");
    printf("revoked_count=%d\n", bel_rt_session_count(st));
    check(bel_rt_session_count(st) == 1, "revoked slot is not counted live");

    free(t1);
    free(t2);
    free(te);
    free(tv);
    bel_rt_session_store_free(st);
}

static void mode_cap(void) {
    bel_session_store *st = bel_rt_session_store_new();
    char **toks;
    char **names;
    char *extra;
    int i;
    int filled = 0;

    check(st != NULL, "store new");
    if (st == NULL) {
        return;
    }
    toks = (char **)calloc(BEL_SESSION_CAP, sizeof *toks);
    names = (char **)calloc(BEL_SESSION_CAP, sizeof *names);
    if (toks == NULL || names == NULL) {
        free(toks);
        free(names);
        bel_rt_session_store_free(st);
        check(0, "cap allocation");
        return;
    }

    /* Fill to the cap. Each row's user id is distinct so a stale row would be
     * visible if the wrong slot were reclaimed. */
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        bel_session_row row;
        char *nm = (char *)malloc(32);
        if (nm == NULL) {
            break;
        }
        snprintf(nm, 32, "u%d", i);
        names[i] = nm;
        row = make_row(nm, 0);
        toks[i] = bel_rt_session_mint(st, &row);
        if (toks[i] == NULL) {
            break;
        }
        filled++;
    }
    printf("cap=%d filled=%d count=%d\n", BEL_SESSION_CAP, filled,
           bel_rt_session_count(st));
    check(filled == BEL_SESSION_CAP, "filled the table to the cap");
    check(bel_rt_session_count(st) == BEL_SESSION_CAP, "count equals the cap");

    /* One more mint evicts the OLDEST-BORN row (index 0), not a newer one. */
    {
        bel_session_row row = make_row("uextra", 0);
        extra = bel_rt_session_mint(st, &row);
    }
    check(extra != NULL, "mint past the cap succeeds");
    printf("evicted_oldest=%s\n", word(bel_rt_session_resolve(st, toks[0], 0, NULL)));
    printf("kept_second=%s\n", word(bel_rt_session_resolve(st, toks[1], 0, NULL)));
    printf("kept_new=%s\n", word(bel_rt_session_resolve(st, extra, 0, NULL)));
    check(strcmp(bel_rt_session_resolve(st, toks[0], 0, NULL), "denied") == 0,
          "oldest-born row evicted");
    check(strcmp(bel_rt_session_resolve(st, toks[1], 0, NULL), "") == 0,
          "second-oldest row survives");
    check(strcmp(bel_rt_session_resolve(st, extra, 0, NULL), "") == 0,
          "new token accepted after eviction");
    printf("post_count=%d\n", bel_rt_session_count(st));
    check(bel_rt_session_count(st) == BEL_SESSION_CAP,
          "count stays at the cap after eviction");

    for (i = 0; i < filled; i++) {
        free(toks[i]);
        free(names[i]);
    }
    free(extra);
    free(toks);
    free(names);
    bel_rt_session_store_free(st);
}

static void mode_restart(void) {
    bel_session_store *a = bel_rt_session_store_new();
    bel_session_store *b;
    bel_session_row row;
    char *t;

    check(a != NULL, "first store new");
    if (a == NULL) {
        return;
    }
    row = make_row("u1", 0);
    t = bel_rt_session_mint(a, &row);
    check(is_hex_token(t), "first store minted");
    printf("first_count=%d\n", bel_rt_session_count(a));
    printf("first=%s\n", word(bel_rt_session_resolve(a, t, 0, NULL)));
    check(strcmp(bel_rt_session_resolve(a, t, 0, NULL), "") == 0,
          "token live in its own store");

    /* A restart forgets everything: the token bytes survive in the caller, but a
     * fresh in-memory table has no row for them (D-SESS). */
    bel_rt_session_store_free(a);
    b = bel_rt_session_store_new();
    check(b != NULL, "second store new");
    if (b == NULL) {
        free(t);
        return;
    }
    printf("restart=%s\n", word(bel_rt_session_resolve(b, t, 0, NULL)));
    printf("restart_count=%d\n", bel_rt_session_count(b));
    check(strcmp(bel_rt_session_resolve(b, t, 0, NULL), "denied") == 0,
          "fresh store forgets the old token");
    check(bel_rt_session_count(b) == 0, "fresh store is empty");

    free(t);
    bel_rt_session_store_free(b);
}

static void mode_value(void) {
    bel_val v = bel_session(NULL, "Guest", "u9", 1, 0);
    bel_val l = bel_session(NULL, "Student", "s1", 0, INT64_C(12345));
    bel_gym G;
    bel_val pv;
    bel_principal p;

    printf("tag_is_session=%d\n", v.tag == BEL_SESSION ? 1 : 0);
    check(v.tag == BEL_SESSION, "value tag is BEL_SESSION");
    check(v.s != NULL && strcmp(v.s, "Guest") == 0, "state text is the render text");
    check(v.label != NULL && strcmp(v.label, "u9") == 0, "user id is the label");
    check(v.b == 1, "write bit is carried");
    check(v.i == 0, "no expiry is 0");
    printf("render=");
    bel_render_value(stdout, v);
    printf("\n");

    printf("render2=");
    bel_render_value(stdout, l);
    printf("\n");
    check(l.b == 0, "second value carries write=0");
    check(l.i == INT64_C(12345), "second value carries its expiry");

    /* The dispatch's sealed conversion: a resolved row becomes a Principal. */
    bel_gym_init(&G, 1);
    pv = bel_rt_principal_mint_session(&G, "Student", "s1", "school-9", 1, 0);
    check(pv.tag == BEL_PRINCIPAL, "session principal mint tags BEL_PRINCIPAL");
    p.idx = (uint32_t)pv.i;
    printf("principal tag_is_principal=%d role=%s user=%s school=%s write=%d\n",
           pv.tag == BEL_PRINCIPAL ? 1 : 0,
           bel_rt_principal_role_name(&G, p, 0, 0),
           bel_rt_principal_user(&G, p, 0, 0),
           bel_rt_principal_school(&G, p, 0, 0),
           bel_rt_principal_write(&G, p, 0, 0));
    check(strcmp(bel_rt_principal_role_name(&G, p, 0, 0), "Student") == 0,
          "session principal has the row role");
    check(strcmp(bel_rt_principal_user(&G, p, 0, 0), "s1") == 0,
          "session principal has the row user");
    check(strcmp(bel_rt_principal_school(&G, p, 0, 0), "school-9") == 0,
          "session principal has the row school");
    check(bel_rt_principal_write(&G, p, 0, 0) == 1,
          "session principal has the row write bit");
}

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "mode required\n");
        return 2;
    }
    if (strcmp(argv[1], "session") == 0) {
        mode_session();
    } else if (strcmp(argv[1], "cap") == 0) {
        mode_cap();
    } else if (strcmp(argv[1], "restart") == 0) {
        mode_restart();
    } else if (strcmp(argv[1], "value") == 0) {
        mode_value();
    } else {
        fprintf(stderr, "unknown mode %s\n", argv[1]);
        return 2;
    }
    return failures > 0 ? 1 : 0;
}
`

// TestSessionStore is the C3-3 increment 1 gate over the new C unit. Each mode
// must exit 0 with no FAIL line and must print its canonical evidence.
func TestSessionStore(t *testing.T) {
	bin := buildServeBinary(t, sessionHarnessC, "session_harness", false)

	run := func(t *testing.T, mode string, want []string) {
		t.Helper()
		stdout, stderr, code := runServeBinary(t, bin, mode)
		if code != 0 {
			t.Fatalf("%s exit = %d\nstdout:\n%s\nstderr:\n%s", mode, code, stdout, stderr)
		}
		if strings.Contains(stdout, "FAIL ") {
			t.Fatalf("%s reported a failed assertion:\n%s", mode, stdout)
		}
		for _, w := range want {
			if !strings.Contains(stdout, w) {
				t.Errorf("%s missing canonical evidence %q\nfull output:\n%s", mode, w, stdout)
			}
		}
	}

	t.Run("session", func(t *testing.T) {
		run(t, "session", []string{
			"mint token_len=64 count=1",
			"verify status=live role=Student user=u1 school=school-9 write=1 exp=0",
			"unknown=denied empty=denied",
			"rotate fresh=1 distinct=1 count=1",
			"old=denied",
			"new=live new_user=u1",
			"rotate_unknown=null",
			"expiry_before=live",
			"expiry_after=expired",
			"expiry_count=1",
			"revoked=denied",
			"revoked_count=1",
		})
	})

	t.Run("cap", func(t *testing.T) {
		run(t, "cap", []string{
			"cap=10000 filled=10000 count=10000",
			"evicted_oldest=denied",
			"kept_second=live",
			"kept_new=live",
			"post_count=10000",
		})
	})

	t.Run("restart", func(t *testing.T) {
		run(t, "restart", []string{
			"first_count=1",
			"first=live",
			"restart=denied",
			"restart_count=0",
		})
	})

	t.Run("value", func(t *testing.T) {
		run(t, "value", []string{
			"tag_is_session=1",
			"render=<session Guest>",
			"render2=<session Student>",
			"principal tag_is_principal=1 role=Student user=s1 school=school-9 write=1",
		})
	})
}
