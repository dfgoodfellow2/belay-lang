package backend

// C3-3b-i: the route dispatch harness. These tests drive the compiled
// dispatcher (bel_rt_serve_route_dispatch) through a hand-built route table,
// the same way the emitted program will present one, and assert the four
// observable surfaces of this increment:
//
//   - noauth: an unauthenticated GET matches method+path exactly, its handler
//     runs, a Record becomes the deterministic JSON body (declaration order),
//     and a wrong method is the coarse 404;
//   - login:  the login shape — a guest-accepting route whose 200 value is a
//     Session — mints a server-side token and emits the Set-Cookie header, and
//     a second login with the live cookie rotates the token;
//   - auth:   the session preflight — a valid token reaches the handler and
//     binds a Principal, an unknown token and a revoked token are 401
//     AuthError.denied, an expired token is 401 AuthError.expired, and a
//     missing cookie is 401 before the handler runs;
//   - paths:  ':param' binding with percent-decoding, including the
//     '%2F'-cannot-forge-a-segment case, empty/bad-escape segments, literal
//     decode-before-match, multi-parameter routes, and a typed Int parameter's
//     400 on a bad value;
//   - hx:     the compiled Hx mapping (C-parity increment 3b) — the fragment's
//     200 text/html wire, the closed HX-* channel with omit-empty and its
//     sorted ASCII emission, the control-byte refusal (coarse 500 + the
//     operator log line, never sanitized), and the empty-fragment fallthrough
//     to the plain-200 nil shape (writeRouteResult's `resp.HTML != ""`
//     switch).
//
// Every case goes through bel_rt_serve_format_response and then
// bel_rt_http_response_free; the harness asserts the owned fields are released
// and the borrowed views cleared, so the same modes under AddressSanitizer
// (TestASanRouteDispatch) audit the ownership discipline rather than trusting
// it by inspection.

import (
	"strings"
	"testing"
)

const routeDispatchHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdint.h>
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

static int is_hex64(const char *t) {
    size_t i;
    if (t == NULL || strlen(t) != BEL_SESSION_TOKEN_HEX) {
        return 0;
    }
    for (i = 0; i < BEL_SESSION_TOKEN_HEX; i++) {
        if (!((t[i] >= '0' && t[i] <= '9') || (t[i] >= 'a' && t[i] <= 'f'))) {
            return 0;
        }
    }
    return 1;
}

/* The cookie VALUE is exactly "belay_session=<token>; Path=/; HttpOnly;
 * SameSite=Lax"; the token is the bytes before the first ';'. */
static int cookie_token(const char *cookie, char *out, size_t cap) {
    static const char prefix[] = "belay_session=";
    const char *semi;
    size_t n;
    size_t pl = sizeof prefix - 1;
    if (cookie == NULL || strncmp(cookie, prefix, pl) != 0) {
        return 0;
    }
    semi = strchr(cookie + pl, ';');
    n = semi != NULL ? (size_t)(semi - (cookie + pl)) : strlen(cookie + pl);
    if (n == 0 || n >= cap) {
        return 0;
    }
    memcpy(out, cookie + pl, n);
    out[n] = '\0';
    return 1;
}

/* ---------------- handlers (the route table's compiled bodies) ---------- */

static bel_val items_handler(bel_gym *g, bel_val *params, int nparams) {
    const char *names[2] = {"id", "name"};
    bel_val vals[2];
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    vals[0] = bel_int(NULL, 7);
    vals[1] = bel_string(NULL, "widget");
    return bel_record(NULL, "Item", names, vals, 2);
}

static bel_val login_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    return bel_session(NULL, "Student", "u1", 1, 0);
}

static bel_val me_handler(bel_gym *g, bel_val *params, int nparams) {
    const char *names[2] = {"role", "user"};
    bel_val vals[2];
    bel_principal p;
    (void)nparams;
    handler_hits++;
    p.idx = (uint32_t)params[0].i;
    vals[0] = bel_string(NULL, bel_rt_principal_role_name(g, p, 0, 0));
    vals[1] = bel_string(NULL, bel_rt_principal_user(g, p, 0, 0));
    return bel_record(NULL, "Me", names, vals, 2);
}

static bel_val echo_id_handler(bel_gym *g, bel_val *params, int nparams) {
    const char *names[1] = {"id"};
    bel_val vals[1];
    (void)g;
    (void)nparams;
    handler_hits++;
    vals[0] = params[0];
    return bel_record(NULL, "Echo", names, vals, 1);
}

static bel_val echo_two_handler(bel_gym *g, bel_val *params, int nparams) {
    const char *names[2] = {"x", "y"};
    bel_val vals[2];
    (void)g;
    (void)nparams;
    handler_hits++;
    vals[0] = params[0];
    vals[1] = params[1];
    return bel_record(NULL, "Pair", names, vals, 2);
}

static bel_val echo_num_handler(bel_gym *g, bel_val *params, int nparams) {
    const char *names[1] = {"n"};
    bel_val vals[1];
    (void)g;
    (void)nparams;
    handler_hits++;
    vals[0] = params[0];
    return bel_record(NULL, "Num", names, vals, 1);
}

static bel_val health_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    return bel_string(NULL, "ok");
}

/* ---------------- the Hx mapping (C-parity increment 3b) ---------------- */

static bel_val hx_fragment_handler(bel_gym *g, bel_val *params, int nparams) {
    bel_val html;
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    html = bel_string(NULL, "<p>parity</p>");
    return bel_enum(NULL, "Hx", "fragment", 1, html);
}

static bel_val hx_headers_handler(bel_gym *g, bel_val *params, int nparams) {
    bel_val items[5];
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    items[0] = bel_string(NULL, "<p>parity</p>");
    items[1] = bel_string(NULL, "save"); /* HX-Trigger */
    items[2] = bel_string(NULL, "");     /* HX-Redirect: omitted */
    items[3] = bel_string(NULL, "");     /* HX-Push-Url: omitted */
    items[4] = bel_string(NULL, "/resp"); /* HX-Retarget */
    return bel_enum_multi(NULL, "Hx", "headers", 5, items);
}

static bel_val hx_all_handler(bel_gym *g, bel_val *params, int nparams) {
    bel_val items[5];
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    items[0] = bel_string(NULL, "<p>parity</p>");
    items[1] = bel_string(NULL, "save");
    items[2] = bel_string(NULL, "/go");
    items[3] = bel_string(NULL, "/push");
    items[4] = bel_string(NULL, "/ret");
    return bel_enum_multi(NULL, "Hx", "headers", 5, items);
}

/* A control byte in a declared HX-* value: the checker refuses the literal at
 * construction; a hand-built table reaching the mapper is a server bug, and
 * the mapping refuses it loud (the coarse 500 + the operator log line). */
static bel_val hx_bad_handler(bel_gym *g, bel_val *params, int nparams) {
    bel_val items[5];
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    items[0] = bel_string(NULL, "<p>parity</p>");
    items[1] = bel_string(NULL, "save\r\nX-Evil: 1");
    items[2] = bel_string(NULL, "");
    items[3] = bel_string(NULL, "");
    items[4] = bel_string(NULL, "/resp");
    return bel_enum_multi(NULL, "Hx", "headers", 5, items);
}

/* The EMPTY fragment: writeRouteResult's resp.HTML-not-empty switch falls
 * through to the plain-200 nil shape — text/plain nil, no text/html. */
static bel_val hx_empty_handler(bel_gym *g, bel_val *params, int nparams) {
    bel_val html;
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    html = bel_string(NULL, "");
    return bel_enum(NULL, "Hx", "fragment", 1, html);
}

/* ---------------- the route tables ------------------------------------- */

static const bel_route_entry noauth_entries[] = {
    {"GET", "/items", "items", NULL, 0, 0, 0, items_handler},
};

static const bel_route_entry login_entries[] = {
    {"POST", "/login-shape", "login", NULL, 0, 0, 1, login_handler},
};

static const bel_route_param me_params[] = {
    {"who", BEL_PARAM_PRINCIPAL, "Student", 0, NULL, NULL},
};

static const bel_route_entry auth_entries[] = {
    {"GET", "/me", "me", me_params, 1, 1, 0, me_handler},
};

static const bel_route_param widget_params[] = {
    {"id", BEL_PARAM_STRING, NULL, 0, NULL, NULL},
};

static const bel_route_param two_params[] = {
    {"x", BEL_PARAM_STRING, NULL, 0, NULL, NULL},
    {"y", BEL_PARAM_STRING, NULL, 0, NULL, NULL},
};

static const bel_route_param num_params[] = {
    {"n", BEL_PARAM_INT, NULL, 0, NULL, NULL},
};

static const bel_route_entry path_entries[] = {
    {"GET", "/widgets/:id", "widget", widget_params, 1, 0, 0, echo_id_handler},
    {"GET", "/a/:x/b/:y", "pair", two_params, 2, 0, 0, echo_two_handler},
    {"GET", "/nums/:n", "num", num_params, 1, 0, 0, echo_num_handler},
    {"GET", "/health", "health", NULL, 0, 0, 0, health_handler},
};

static const bel_route_entry hx_entries[] = {
    {"GET", "/hx", "hxf", NULL, 0, 0, 0, hx_fragment_handler},
    {"GET", "/hxh", "hxh", NULL, 0, 0, 0, hx_headers_handler},
    {"GET", "/hxall", "hxa", NULL, 0, 0, 0, hx_all_handler},
    {"GET", "/hx-bad", "hxb", NULL, 0, 0, 0, hx_bad_handler},
    {"GET", "/hx-empty", "hxe", NULL, 0, 0, 0, hx_empty_handler},
};

/* ---------------- one dispatch, reported ------------------------------- */

typedef struct case_out {
    int status;
    int json;
    int body_type_json;
    int body_type_html;
    int has_body;
    size_t body_len;
    char body[1024];
    char error[128];
    char location[256];
    char cookie[512];
    char wire_head[128];
    /* The full wire with CR/LF escaped, so the Go side can assert the exact
     * sorted header order byte-exactly. */
    char wire[2048];
    /* The response's four Hx channel slots as the dispatcher carried them. */
    char hx[BEL_HTTP_RESPONSE_HX_SLOTS][128];
    int nosniff;
    int freed;
} case_out;

static void run_case(const char *label, bel_gym *g, const bel_route_table *table,
                     const char *raw, case_out *co) {
    bel_http_header hs[BEL_HTTP_MAX_HEADERS];
    bel_http_request req;
    bel_http_response resp;
    size_t consumed = 0;
    size_t wire_len = 0;
    char *wire;
    int r;
    int i;

    memset(co, 0, sizeof *co);
    memset(&req, 0, sizeof req);
    r = bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS,
                          &consumed);
    if (r <= 0) {
        printf("case=%s parse_fail=%d\n", label, r);
        check(0, "request parses");
        return;
    }
    memset(&resp, 0, sizeof resp);
    if (bel_rt_serve_route_dispatch(g, &req, table, &resp) != 0) {
        printf("case=%s dispatch_fail=1\n", label);
        check(0, "dispatch completes");
        return;
    }

    co->status = resp.status;
    co->json = resp.json;
    co->body_type_json = resp.body_type_json;
    co->body_type_html = resp.body_type_html;
    for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
        if (resp.hx[i] != NULL) {
            snprintf(co->hx[i], sizeof co->hx[i], "%s", resp.hx[i]);
        }
    }
    if (resp.body != NULL) {
        co->has_body = 1;
        co->body_len = resp.body_len;
        snprintf(co->body, sizeof co->body, "%.*s", (int)resp.body_len,
                 resp.body);
    }
    if (resp.error != NULL) {
        snprintf(co->error, sizeof co->error, "%s", resp.error);
    }
    if (resp.location != NULL) {
        snprintf(co->location, sizeof co->location, "%s", resp.location);
    }
    if (resp.set_cookie != NULL) {
        snprintf(co->cookie, sizeof co->cookie, "%s", resp.set_cookie);
    }

    /* Render and read the wire BEFORE freeing: the renderer borrows the owned
     * strings. */
    wire = bel_rt_serve_format_response(&resp, &wire_len);
    if (wire != NULL) {
        size_t j = 0;
        size_t k = 0;
        i = 0;
        while (i + 1 < sizeof co->wire_head && i < wire_len &&
               wire[i] != '\r' && wire[i] != '\n') {
            co->wire_head[i] = wire[i];
            i++;
        }
        co->wire_head[i] = '\0';
        co->nosniff =
            strstr(wire, "X-Content-Type-Options: nosniff\r\n") != NULL;
        while (j < wire_len && k + 2 < sizeof co->wire) {
            if (wire[j] == '\r') {
                co->wire[k++] = '\\';
                co->wire[k++] = 'r';
            } else if (wire[j] == '\n') {
                co->wire[k++] = '\\';
                co->wire[k++] = 'n';
            } else {
                co->wire[k++] = wire[j];
            }
            j++;
        }
        co->wire[k] = '\0';
    }

    printf("case=%s status=%d json=%d btype=%d html=%d bodylen=%zu\n", label,
           co->status, co->json, co->body_type_json, co->body_type_html,
           co->body_len);
    printf("case=%s body=%s\n", label, co->has_body ? co->body : "-");
    printf("case=%s error=%s\n", label, co->error[0] != '\0' ? co->error : "-");
    printf("case=%s location=%s\n", label,
           co->location[0] != '\0' ? co->location : "-");
    printf("case=%s cookie=%s\n", label,
           co->cookie[0] != '\0' ? co->cookie : "-");
    {
        int s;
        for (s = 0; s < BEL_HTTP_RESPONSE_HX_SLOTS; s++) {
            printf("case=%s hx%d=%s\n", label, s,
                   co->hx[s][0] != '\0' ? co->hx[s] : "-");
        }
    }
    printf("case=%s wire=%s\n", label,
           co->wire_head[0] != '\0' ? co->wire_head : "-");
    printf("case=%s wfull=%s\n", label,
           co->wire[0] != '\0' ? co->wire : "-");
    printf("case=%s nosniff=%d\n", label, co->nosniff);

    free(wire);
    bel_rt_http_response_free(&resp);
    co->freed = resp.body == NULL && resp.body_owned == NULL &&
                resp.location == NULL && resp.location_owned == NULL &&
                resp.set_cookie == NULL && resp.set_cookie_owned == NULL &&
                resp.error == NULL && resp.error_owned == NULL &&
                resp.body_type_html == 0;
    for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
        if (resp.hx[i] != NULL || resp.hx_owned[i] != NULL) {
            co->freed = 0;
        }
    }
    printf("case=%s freed=%d\n", label, co->freed);
    if (!co->freed) {
        printf("FAIL response did not release its owned strings\n");
        failures++;
    }
}

static void request_with_cookie(char *dst, size_t cap, const char *method,
                                const char *path, const char *token) {
    snprintf(dst, cap,
             "%s %s HTTP/1.1\r\nHost: x\r\nCookie: belay_session=%s\r\n\r\n",
             method, path, token);
}

/* ---------------- modes ------------------------------------------------- */

static void mode_noauth(void) {
    bel_gym G;
    bel_route_table table;
    case_out co;

    bel_gym_init(&G, 1);
    handler_hits = 0;
    table.entries = noauth_entries;
    table.nentries = (int)(sizeof noauth_entries / sizeof noauth_entries[0]);
    table.sessions = NULL; /* no Principal parameter: no store needed */

    run_case("noauth-get", &G, &table,
             "GET /items HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "GET /items is 200");
    /* A bare-record 200 on a form route is text/plain canonical Render
     * (writeRouteResult's jsonBody rule): resp->json is 0 and the body is
     * interp.Render's canonical record form in declaration order. The old
     * pin (JSON) was the compiled tier's own divergent shape. */
    check(co.json == 0, "GET /items plain 200 is text/plain, not JSON");
    check(co.has_body && co.body_len == strlen("Item{id: 7, name: \"widget\"}") &&
              strcmp(co.body, "Item{id: 7, name: \"widget\"}") == 0,
          "GET /items body is the Record in declaration order");
    check(co.wire_head[0] != '\0' && strcmp(co.wire_head, "HTTP/1.1 200 OK") == 0,
          "wire status line is 200");
    check(co.nosniff == 1, "200 carries nosniff");
    check(handler_hits == 1, "handler ran exactly once");

    run_case("noauth-query", &G, &table,
             "GET /items?x=1 HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "query string does not affect the match");
    check(handler_hits == 2, "query handler ran");

    run_case("noauth-post", &G, &table,
             "POST /items HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 404, "wrong method is a coarse 404");
    check(strcmp(co.error, "LookupError.missing") == 0,
          "404 error is LookupError.missing");
    check(co.wire_head[0] != '\0' &&
              strcmp(co.wire_head, "HTTP/1.1 404 Not Found") == 0,
          "wire status line is 404");
    check(handler_hits == 2, "handler did not run on the 404");
}

static void mode_login(void) {
    bel_gym G;
    bel_route_table table;
    bel_session_store *st;
    bel_session_row row;
    case_out co;
    char tok[128];
    char tok2[128];
    char req[512];
    char prog[512];

    bel_gym_init(&G, 1);
    st = bel_rt_session_store_new();
    check(st != NULL, "store new");
    if (st == NULL) {
        return;
    }
    handler_hits = 0;
    table.entries = login_entries;
    table.nentries = (int)(sizeof login_entries / sizeof login_entries[0]);
    table.sessions = st;

    run_case("login", &G, &table,
             "POST /login-shape HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "login is 200");
    check(co.cookie[0] != '\0', "login sets a cookie");
    check(cookie_token(co.cookie, tok, sizeof tok), "cookie is belay_session=...");
    check(is_hex64(tok), "token is 64 lowercase hex");
    printf("login token_len=%zu count=%d\n", strlen(tok),
           bel_rt_session_count(st));
    check(bel_rt_session_count(st) == 1, "exactly one session minted");
    check(co.nosniff == 1, "login response carries nosniff");

    memset(&row, 0, sizeof row);
    check(strcmp(bel_rt_session_resolve(st, tok, 0, &row), "") == 0,
          "minted token resolves live");
    check(row.role != NULL && strcmp(row.role, "Student") == 0,
          "session row role is the Session state");
    check(row.user != NULL && strcmp(row.user, "u1") == 0,
          "session row user is the Session label");
    check(row.write == 1, "session row carries the Session write bit");
    printf("login row_role=%s row_user=%s row_write=%d\n",
           row.role != NULL ? row.role : "-",
           row.user != NULL ? row.user : "-", (int)row.write);

    /* A second login with the live cookie rotates: a fresh distinct token, the
     * old one rejected, the count still one. */
    request_with_cookie(req, sizeof req, "POST", "/login-shape", tok);
    run_case("login-again", &G, &table, req, &co);
    check(co.status == 200, "second login is 200");
    check(cookie_token(co.cookie, tok2, sizeof tok2),
          "second login sets a cookie");
    check(is_hex64(tok2), "rotated token is 64 lowercase hex");
    check(strcmp(tok, tok2) != 0, "rotated token differs");
    printf("login rotate_distinct=%d count=%d\n", strcmp(tok, tok2) != 0 ? 1 : 0,
           bel_rt_session_count(st));
    check(strcmp(bel_rt_session_resolve(st, tok, 0, NULL), "denied") == 0,
          "old token rejected after rotation");
    check(strcmp(bel_rt_session_resolve(st, tok2, 0, NULL), "") == 0,
          "rotated token live");
    printf("login old=%s new=%s\n",
           strcmp(bel_rt_session_resolve(st, tok, 0, NULL), "denied") == 0
               ? "denied"
               : "live",
           strcmp(bel_rt_session_resolve(st, tok2, 0, NULL), "") == 0 ? "live"
                                                                     : "denied");

    /* A wrong method on the same path is still a 404. */
    snprintf(prog, sizeof prog, "GET /login-shape HTTP/1.1\r\nHost: x\r\n\r\n");
    run_case("login-get", &G, &table, prog, &co);
    check(co.status == 404, "GET /login-shape is 404");

    bel_rt_session_store_free(st);
}

static void mode_auth(void) {
    bel_gym G;
    bel_route_table table;
    bel_session_store *st;
    bel_session_row row;
    case_out co;
    char *good;
    char *revoked;
    char *expired;
    char req[512];
    char zero_token[128];

    bel_gym_init(&G, 1);
    G.clock_at = 0;
    st = bel_rt_session_store_new();
    check(st != NULL, "store new");
    if (st == NULL) {
        return;
    }
    handler_hits = 0;
    table.entries = auth_entries;
    table.nentries = (int)(sizeof auth_entries / sizeof auth_entries[0]);
    table.sessions = st;

    memset(&row, 0, sizeof row);
    row.role = "Student";
    row.user = "u1";
    row.school = "school-9";
    row.write = 1;
    row.expires_at = 0;
    good = bel_rt_session_mint(st, &row);

    row.user = "u2";
    revoked = bel_rt_session_mint(st, &row);
    bel_rt_session_revoke(st, revoked);

    row.user = "u3";
    row.expires_at = 1000;
    expired = bel_rt_session_mint(st, &row);

    check(good != NULL && revoked != NULL && expired != NULL, "tokens minted");

    /* Valid token: the preflight resolves, binds the Principal, handler runs. */
    request_with_cookie(req, sizeof req, "GET", "/me", good);
    run_case("auth-valid", &G, &table, req, &co);
    check(co.status == 200, "valid token is 200");
    check(co.has_body && strcmp(co.body, "Me{role: \"Student\", user: \"u1\"}") == 0,
          "valid token binds the row Principal into the body");
    check(co.wire_head[0] != '\0' && strcmp(co.wire_head, "HTTP/1.1 200 OK") == 0,
          "valid token wire is 200");
    check(co.nosniff == 1, "auth response carries nosniff");
    check(handler_hits == 1, "valid token ran the handler once");

    /* Unknown token: 401 before the handler. */
    memset(zero_token, '0', 64);
    zero_token[64] = '\0';
    request_with_cookie(req, sizeof req, "GET", "/me", zero_token);
    run_case("auth-unknown", &G, &table, req, &co);
    check(co.status == 401, "unknown token is 401");
    check(strcmp(co.error, "AuthError.denied") == 0,
          "unknown token error is AuthError.denied");
    check(co.wire_head[0] != '\0' &&
              strcmp(co.wire_head, "HTTP/1.1 401 Unauthorized") == 0,
          "unknown token wire is 401");
    check(handler_hits == 1, "unknown token did not run the handler");

    /* Revoked token: 401 denied. */
    request_with_cookie(req, sizeof req, "GET", "/me", revoked);
    run_case("auth-revoked", &G, &table, req, &co);
    check(co.status == 401, "revoked token is 401");
    check(strcmp(co.error, "AuthError.denied") == 0,
          "revoked token error is AuthError.denied");
    check(handler_hits == 1, "revoked token did not run the handler");

    /* Expired token: 401 expired (the preflight distinguishes the reason). */
    G.clock_at = 1001;
    request_with_cookie(req, sizeof req, "GET", "/me", expired);
    run_case("auth-expired", &G, &table, req, &co);
    check(co.status == 401, "expired token is 401");
    check(strcmp(co.error, "AuthError.expired") == 0,
          "expired token error is AuthError.expired");
    G.clock_at = 0;

    /* No cookie: 401 before any store lookup. */
    run_case("auth-missing", &G, &table,
             "GET /me HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 401, "missing cookie is 401");
    check(strcmp(co.error, "AuthError.denied") == 0,
          "missing cookie error is AuthError.denied");
    check(handler_hits == 1, "no preflight failure ran the handler");

    free(good);
    free(revoked);
    free(expired);
    bel_rt_session_store_free(st);
}

static void mode_paths(void) {
    bel_gym G;
    bel_route_table table;
    case_out co;

    bel_gym_init(&G, 1);
    handler_hits = 0;
    table.entries = path_entries;
    table.nentries = (int)(sizeof path_entries / sizeof path_entries[0]);
    table.sessions = NULL;

    /* Percent-decoding happens BEFORE binding: a space decodes inside the
     * segment, and the handler sees the decoded text. */
    run_case("paths-space", &G, &table,
             "GET /widgets/a%20b HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "decoded space matches :id");
    check(co.has_body && strcmp(co.body, "Echo{id: \"a b\"}") == 0,
          "id binds the decoded space");

    /* %2F decodes to '/', but it cannot forge a new segment: the request had
     * one raw segment, so :id binds "a/b" and the entry matches. */
    run_case("paths-encoded-slash", &G, &table,
             "GET /widgets/a%2Fb HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "%2F does not forge a segment");
    check(co.has_body && strcmp(co.body, "Echo{id: \"a/b\"}") == 0,
          "id binds a decoded slash inside one segment");

    /* A real second segment is a genuine mismatch, never a widened match. */
    run_case("paths-two-segments", &G, &table,
             "GET /widgets/a/b HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 404, "a literal second segment does not match :id");
    check(strcmp(co.error, "LookupError.missing") == 0,
          "two-segment miss is LookupError.missing");

    /* :name binds exactly one NON-EMPTY segment. */
    run_case("paths-empty", &G, &table,
             "GET /widgets/ HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 404, "an empty segment does not bind :id");

    /* An invalid escape keeps the raw segment bytes (the PathUnescape rule). */
    run_case("paths-bad-escape", &G, &table,
             "GET /widgets/%zz HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "invalid escape keeps the raw segment");
    check(co.has_body && strcmp(co.body, "Echo{id: \"%zz\"}") == 0,
          "bad escape binds its raw text");

    /* Literal matching is decode-before-match: /he%61lth is /health. */
    run_case("paths-literal-decode", &G, &table,
             "GET /he%61lth HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "a percent-encoded literal route matches");
    check(co.has_body && strcmp(co.body, "\"ok\"") == 0,
          "health body is the JSON string");

    /* Two parameters bind in pattern order. */
    run_case("paths-two-params", &G, &table,
             "GET /a/one/b/two HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "two :params match");
    check(co.has_body && strcmp(co.body, "Pair{x: \"one\", y: \"two\"}") == 0,
          "both params bind in order");

    run_case("paths-two-short", &G, &table,
             "GET /a/one/b HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 404, "a missing second param segment is a 404");

    /* A typed Int parameter parses strictly; a bad value is a client 400. */
    run_case("paths-int", &G, &table,
             "GET /nums/42 HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "Int param parses");
    check(co.has_body && strcmp(co.body, "Num{n: 42}") == 0,
          "Int param body is an integer");

    run_case("paths-int-bad", &G, &table,
             "GET /nums/4x HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 400, "a bad Int param is 400");
    check(strcmp(co.error, "BadRequest.parameter") == 0,
          "bad Int param error is BadRequest.parameter");
    check(co.wire_head[0] != '\0' &&
              strcmp(co.wire_head, "HTTP/1.1 400 Bad Request") == 0,
          "bad Int param wire is 400");
}

static void mode_hx(void) {
    bel_gym G;
    bel_route_table table;
    case_out co;
    const char *w;

    bel_gym_init(&G, 1);
    handler_hits = 0;
    table.entries = hx_entries;
    table.nentries = (int)(sizeof hx_entries / sizeof hx_entries[0]);
    table.sessions = NULL;

    /* The fragment: 200, text/html, the escaped payload verbatim, one
     * appended newline (the Go Fprintln contract), no HX-* headers. */
    run_case("hx-fragment", &G, &table,
             "GET /hx HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "Hx.fragment is 200");
    check(co.body_type_html == 1, "Hx.fragment body is the text/html shape");
    check(co.has_body && strcmp(co.body, "<p>parity</p>") == 0,
          "Hx.fragment body is the escaped payload verbatim");
    check(strcmp(co.wire_head, "HTTP/1.1 200 OK") == 0,
          "Hx.fragment wire status line is 200");
    w = co.wire;
    check(strstr(w, "Content-Type: text/html; charset=utf-8\\r\\n") != NULL,
          "Hx.fragment Content-Type is text/html; charset=utf-8");
    check(strstr(w, "HX-") == NULL, "Hx.fragment carries no HX-* headers");
    check(strstr(w, "\\r\\n\\r\\n<p>parity</p>\\n") != NULL,
          "Hx.fragment body ends with exactly one newline");
    check(co.hx[0][0] == '\0' && co.hx[1][0] == '\0' && co.hx[2][0] == '\0' &&
              co.hx[3][0] == '\0',
          "Hx.fragment leaves every channel slot omitted");
    check(co.nosniff == 1, "Hx.fragment carries nosniff");
    check(co.freed == 1, "Hx.fragment released its owned strings");
    check(handler_hits == 1, "fragment handler ran once");

    /* The headers case: the non-empty values ride the channel, the empty
     * payloads are omitted, and the emitted order is sorted ASCII
     * (HX-Retarget before HX-Trigger). */
    run_case("hx-headers", &G, &table,
             "GET /hxh HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "Hx.headers is 200");
    check(co.body_type_html == 1, "Hx.headers body is the text/html shape");
    check(co.has_body && strcmp(co.body, "<p>parity</p>") == 0,
          "Hx.headers keeps the fragment body");
    check(strcmp(co.hx[0], "save") == 0, "HX-Trigger rides slot 0");
    check(co.hx[1][0] == '\0' && co.hx[2][0] == '\0',
          "empty HX-Redirect/HX-Push-Url payloads are omitted");
    check(strcmp(co.hx[3], "/resp") == 0, "HX-Retarget rides slot 3");
    w = co.wire;
    {
        const char *ret = strstr(w, "HX-Retarget: /resp\\r\\n");
        const char *trg = strstr(w, "HX-Trigger: save\\r\\n");
        const char *ct = strstr(w, "Content-Type: text/html");
        const char *red = strstr(w, "HX-Redirect:");
        const char *push = strstr(w, "HX-Push-Url:");
        check(ret != NULL && trg != NULL && ct != NULL,
              "Hx.headers emits the validated channel");
        check(red == NULL && push == NULL,
              "Hx.headers omits the empty payloads byte-exactly");
        check(ct != NULL && ret != NULL && trg != NULL && ct < ret &&
                  ret < trg,
              "the channel is sorted after Content-Type");
    }
    check(co.freed == 1, "Hx.headers released its owned channel copies");

    /* All four values: the full sorted ASCII order — HX-Push-Url,
     * HX-Redirect, HX-Retarget, HX-Trigger — byte-exact on the wire. */
    run_case("hx-all", &G, &table,
             "GET /hxall HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "all-slot Hx.headers is 200");
    w = co.wire;
    {
        const char *push = strstr(w, "HX-Push-Url: /push\\r\\n");
        const char *red = strstr(w, "HX-Redirect: /go\\r\\n");
        const char *ret = strstr(w, "HX-Retarget: /ret\\r\\n");
        const char *trg = strstr(w, "HX-Trigger: save\\r\\n");
        check(push != NULL && red != NULL && ret != NULL && trg != NULL,
              "all four HX-* headers emitted");
        check(push < red && red < ret && ret < trg,
              "the four HX-* headers are in sorted ASCII order");
    }
    check(co.freed == 1, "Hx.all released its owned channel copies");

    /* A control byte in a declared value: the coarse 500 + the operator log
     * line (the interpreter's mapHxEnum LogReason shape), never sanitized,
     * never emitted. The log line rides stderr; the Go side asserts it. */
    run_case("hx-bad", &G, &table,
             "GET /hx-bad HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 500, "a control-byte Hx value is the coarse 500");
    check(strcmp(co.error, "internal") == 0, "the 500 carries no detail");
    check(co.body_type_html == 0, "the 500 is not the text/html shape");
    check(co.hx[0][0] == '\0' && co.hx[3][0] == '\0',
          "the 500 carries no HX-* channel");
    check(strstr(co.wire, "HX-") == NULL, "the 500 wire carries no HX-*");
    check(strstr(co.wire, "X-Evil") == NULL,
          "the injected header never reaches the wire");

    /* The EMPTY fragment: writeRouteResult's resp.HTML-not-empty fallthrough —
     * text/plain nil, no text/html, no channel. */
    run_case("hx-empty", &G, &table,
             "GET /hx-empty HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "the empty fragment is still 200");
    check(co.body_type_html == 0, "the empty fragment is not text/html");
    check(co.has_body && strcmp(co.body, "<nil>") == 0,
          "the empty fragment renders the plain-200 nil shape");
    check(strstr(co.wire, "Content-Type: text/plain; charset=utf-8\\r\\n") !=
              NULL,
          "the empty fragment is text/plain");
    check(strstr(co.wire, "HX-") == NULL,
          "the empty fragment carries no HX-* headers");
    check(co.freed == 1, "the empty fragment released its strings");
    check(handler_hits == 5, "each of the five Hx routes ran once");
}

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "mode required\n");
        return 2;
    }
    if (strcmp(argv[1], "noauth") == 0) {
        mode_noauth();
    } else if (strcmp(argv[1], "login") == 0) {
        mode_login();
    } else if (strcmp(argv[1], "auth") == 0) {
        mode_auth();
    } else if (strcmp(argv[1], "paths") == 0) {
        mode_paths();
    } else if (strcmp(argv[1], "hx") == 0) {
        mode_hx();
    } else {
        fprintf(stderr, "unknown mode %s\n", argv[1]);
        return 2;
    }
    return failures > 0 ? 1 : 0;
}
`

// runRouteMode runs one harness mode and fails on a non-zero exit, any FAIL
// line, or a dispatched response that did not release its owned strings. It
// returns stdout and stderr for the caller's canonical-evidence checks (the
// dispatcher's operator-only log reason rides stderr).
func runRouteMode(t *testing.T, bin, mode string, env []string) (string, string) {
	t.Helper()
	stdout, stderr, code := runServeProcess(t, bin, env, mode)
	if code != 0 {
		t.Fatalf("route/%s exit = %d\nstdout:\n%s\nstderr:\n%s",
			mode, code, stdout, stderr)
	}
	if strings.Contains(stdout, "FAIL ") {
		t.Fatalf("route/%s reported a failed assertion:\n%s", mode, stdout)
	}
	if strings.Count(stdout, "freed=1") != strings.Count(stdout, "nosniff=") {
		t.Fatalf("route/%s left an owned response unreleased:\n%s", mode, stdout)
	}
	return stdout, stderr
}

func wantAll(t *testing.T, mode, stdout string, want []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(stdout, w) {
			t.Errorf("route/%s missing %q\nfull output:\n%s", mode, w, stdout)
		}
	}
}

// TestRouteDispatch is the C3-3b-i gate over the compiled dispatcher. Each mode
// must exit 0, print no FAIL, release every owned response, and show its
// canonical evidence.
func TestRouteDispatch(t *testing.T) {
	bin := buildServeBinary(t, routeDispatchHarnessC, "route_dispatch", false)

	t.Run("noauth", func(t *testing.T) {
		out, _ := runRouteMode(t, bin, "noauth", nil)
		wantAll(t, "noauth", out, []string{
			"case=noauth-get status=200 json=0",
			"case=noauth-get body=Item{id: 7, name: \"widget\"}",
			"case=noauth-get wire=HTTP/1.1 200 OK",
			"case=noauth-get nosniff=1",
			"case=noauth-get freed=1",
			"case=noauth-post status=404",
			"case=noauth-post error=LookupError.missing",
			"case=noauth-post wire=HTTP/1.1 404 Not Found",
			"case=noauth-post freed=1",
			"ok handler did not run on the 404",
		})
	})

	t.Run("login", func(t *testing.T) {
		out, _ := runRouteMode(t, bin, "login", nil)
		wantAll(t, "login", out, []string{
			"case=login status=200",
			"case=login cookie=belay_session=",
			"case=login nosniff=1",
			"case=login freed=1",
			"login token_len=64 count=1",
			"ok exactly one session minted",
			"ok minted token resolves live",
			"login row_role=Student row_user=u1 row_write=1",
			"case=login-again status=200",
			"login rotate_distinct=1 count=1",
			"login old=denied new=live",
			"case=login-get status=404",
		})
	})

	t.Run("auth", func(t *testing.T) {
		out, _ := runRouteMode(t, bin, "auth", nil)
		wantAll(t, "auth", out, []string{
			"case=auth-valid status=200",
			"case=auth-valid body=Me{role: \"Student\", user: \"u1\"}",
			"case=auth-valid wire=HTTP/1.1 200 OK",
			"case=auth-valid freed=1",
			"ok valid token ran the handler once",
			"case=auth-unknown status=401",
			"case=auth-unknown error=AuthError.denied",
			"case=auth-unknown wire=HTTP/1.1 401 Unauthorized",
			"case=auth-revoked status=401",
			"case=auth-revoked error=AuthError.denied",
			"case=auth-expired status=401",
			"case=auth-expired error=AuthError.expired",
			"case=auth-missing status=401",
			"case=auth-missing error=AuthError.denied",
			"ok no preflight failure ran the handler",
		})
	})

	t.Run("paths", func(t *testing.T) {
		out, _ := runRouteMode(t, bin, "paths", nil)
		wantAll(t, "paths", out, []string{
			"case=paths-space body=Echo{id: \"a b\"}",
			"case=paths-encoded-slash status=200",
			"case=paths-encoded-slash body=Echo{id: \"a/b\"}",
			"case=paths-two-segments status=404",
			"case=paths-empty status=404",
			"case=paths-bad-escape body=Echo{id: \"%zz\"}",
			"case=paths-literal-decode body=\"ok\"",
			"case=paths-two-params body=Pair{x: \"one\", y: \"two\"}",
			"case=paths-two-short status=404",
			"case=paths-int body=Num{n: 42}",
			"case=paths-int-bad status=400",
			"case=paths-int-bad error=BadRequest.parameter",
			"case=paths-int-bad wire=HTTP/1.1 400 Bad Request",
			"case=paths-int-bad freed=1",
		})
	})

	// The compiled Hx mapping (C-parity increment 3b): the fragment, the
	// validated HX-* channel with omit-empty, the sorted wire order, the
	// control-byte refusal (coarse 500 + the operator log line, mirroring
	// mapHxEnum's LogReason shape), and the empty-fragment fallthrough.
	t.Run("hx", func(t *testing.T) {
		out, stderr := runRouteMode(t, bin, "hx", nil)
		wantAll(t, "hx", out, []string{
			"case=hx-fragment status=200 json=0 btype=0 html=1",
			"case=hx-fragment body=<p>parity</p>",
			"case=hx-fragment wire=HTTP/1.1 200 OK",
			"case=hx-fragment nosniff=1",
			"case=hx-fragment freed=1",
			"case=hx-headers status=200 json=0 btype=0 html=1",
			"case=hx-headers hx0=save",
			"case=hx-headers hx1=-",
			"case=hx-headers hx2=-",
			"case=hx-headers hx3=/resp",
			"case=hx-headers freed=1",
			"case=hx-all status=200 json=0 btype=0 html=1",
			"case=hx-all hx0=save",
			"case=hx-all hx1=/go",
			"case=hx-all hx2=/push",
			"case=hx-all hx3=/ret",
			"case=hx-all freed=1",
			"case=hx-bad status=500 json=0 btype=0 html=0",
			"case=hx-bad error=internal",
			"case=hx-bad freed=1",
			"case=hx-empty status=200 json=0 btype=0 html=0",
			"case=hx-empty body=<nil>",
			"case=hx-empty freed=1",
			"ok the injected header never reaches the wire",
			"ok the empty fragment carries no HX-* headers",
		})
		if !strings.Contains(stderr,
			"belay serve: GET /hx-bad: Hx.headers(HX-Trigger) carries a control byte") {
			t.Errorf("route/hx: the control-byte refusal wrote no operator log line:\nstderr:\n%s",
				stderr)
		}
		if strings.Count(stderr, "carries a control byte") != 1 {
			t.Errorf("route/hx: expected exactly one control-byte log line:\nstderr:\n%s", stderr)
		}
		// The sorted full wires, byte-exact where the increment's contract
		// is exact: the channel after Content-Type, sorted ASCII within.
		wireOf := func(label string) string {
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "case="+label+" wfull=") {
					return strings.TrimPrefix(line, "case="+label+" wfull=")
				}
			}
			t.Fatalf("route/hx: no wfull line for %q", label)
			return ""
		}
		fw := wireOf("hx-all")
		if !strings.Contains(fw, "Content-Type: text/html; charset=utf-8\\r\\nHX-Push-Url: /push\\r\\nHX-Redirect: /go\\r\\nHX-Retarget: /ret\\r\\nHX-Trigger: save\\r\\n") {
			t.Errorf("route/hx: hx-all wire header order diverged:\n%s", fw)
		}
		if !strings.Contains(fw, "\\r\\n\\r\\n<p>parity</p>\\n") {
			t.Errorf("route/hx: hx-all body framing diverged:\n%s", fw)
		}
		hw := wireOf("hx-headers")
		if strings.Contains(hw, "HX-Redirect") || strings.Contains(hw, "HX-Push-Url") {
			t.Errorf("route/hx: the empty payloads were emitted:\n%s", hw)
		}
		if !strings.Contains(hw, "HX-Retarget: /resp\\r\\nHX-Trigger: save\\r\\n") {
			t.Errorf("route/hx: hx-headers channel order diverged:\n%s", hw)
		}
	})
}

// TestASanRouteDispatch is the sanitizer pass over the same four modes. The
// ownership discipline is the target: every case renders, frees the wire, and
// calls bel_rt_http_response_free, so an overrun, double-free, or use-after-free
// on the dispatch-built body/error/cookie/Location strings is caught here.
func TestASanRouteDispatch(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, routeDispatchHarnessC, "route_dispatch_asan", true)

	for _, mode := range []string{"noauth", "login", "auth", "paths", "hx"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, _ := runRouteMode(t, bin, mode, asanRunEnv())
			if strings.Contains(stdout, "dispatch_fail=") ||
				strings.Contains(stdout, "parse_fail=") {
				t.Fatalf("route/%s did not complete its dispatch:\n%s", mode, stdout)
			}
		})
	}
}
