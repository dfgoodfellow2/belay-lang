package backend

// The body-binder arc, increment 1: sanitizer presence for the schema-directed
// JSON body parser (runtime/body_bind.c) and its dispatcher wiring — the same
// harness pattern as asan_minmax_test.go, one harness, a mode dispatch, and a
// run per mode under ASan+UBSan. The audited surface is exactly the one the
// increment's discipline names: allocation is bounded (a decoded string by
// its raw length, a list by the element cap, a record's temp slots by the
// field cap) and every temp is freed after the constructor call, so overflow,
// UAF, and double-free are the failures to catch — the malloc-never-freed
// tier is not audited for leaks (C-1 §6.3).

import (
	"strings"
	"testing"
)

const asanBodyBindHarnessC = `#include "belay_rt.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bel_gym G;

static const bel_body_type bt_note_text = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_field bf_note[] = {
    {"text", &bt_note_text},
};
static const bel_body_schema bs_note = { "Note", bf_note, 1 };

static const bel_body_type bt_sub_tag = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_field bf_sub[] = {
    {"tag", &bt_sub_tag},
};
static const bel_body_schema bs_sub = { "Sub", bf_sub, 1 };

static const bel_body_type bt_team_members_e = { BEL_BODY_RECORD, 0, NULL, &bs_sub };
static const bel_body_type bt_team_members = { BEL_BODY_LIST, 0, &bt_team_members_e, NULL };
static const bel_body_field bf_team[] = {
    {"members", &bt_team_members},
};
static const bel_body_schema bs_team = { "Team", bf_team, 1 };

static const bel_body_type bt_claim_name = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_type bt_claim_value = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_type bt_claim_amount = { BEL_BODY_DECIMAL, 2, NULL, NULL };
static const bel_body_type bt_claim_tags_e = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_type bt_claim_tags = { BEL_BODY_LIST, 0, &bt_claim_tags_e, NULL };
static const bel_body_type bt_claim_sub = { BEL_BODY_RECORD, 0, NULL, &bs_sub };
static const bel_body_field bf_claim[] = {
    {"name", &bt_claim_name},
    {"value", &bt_claim_value},
    {"amount", &bt_claim_amount},
    {"tags", &bt_claim_tags},
    {"sub", &bt_claim_sub},
};
static const bel_body_schema bs_claim = { "Claim", bf_claim, 5 };

static const bel_body_type bt_nums_xs_e = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_type bt_nums_xs = { BEL_BODY_LIST, 0, &bt_nums_xs_e, NULL };
static const bel_body_field bf_nums[] = {
    {"xs", &bt_nums_xs},
};
static const bel_body_schema bs_nums = { "Nums", bf_nums, 1 };

static const bel_body_schema bs_deep;
static const bel_body_type bt_deep_d = { BEL_BODY_RECORD, 0, NULL, &bs_deep };
static const bel_body_field bf_deep[] = {
    {"d", &bt_deep_d},
};
static const bel_body_schema bs_deep = { "Deep", bf_deep, 1 };

/* The happy path binds and drops: every constructor, list growth, nested
 * record, and escape decode runs under the sanitizer. */
static int mode_bind(void) {
    bel_val v;
    char json[512];
    int i;
    bel_gym_init(&G, 1);

    if (bel_rt_body_bind(&bs_note, "{\"text\":\"hi\"}", 13, &v, NULL) != 0) {
        fprintf(stderr, "flat bind failed\n");
        return 1;
    }
    if (bel_rt_body_bind(&bs_claim,
                         "{\"name\":\"ada\",\"value\":42,\"amount\":12.5,"
                         "\"tags\":[\"a\",\"b\"],\"sub\":{\"tag\":\"t\"}}",
                         strlen("{\"name\":\"ada\",\"value\":42,\"amount\":12.5,"
                                "\"tags\":[\"a\",\"b\"],\"sub\":{\"tag\":\"t\"}}"),
                         &v, NULL) != 0) {
        fprintf(stderr, "claim bind failed\n");
        return 1;
    }
    if (bel_rt_body_bind(&bs_team,
                         "{\"members\":[{\"tag\":\"a\"},{\"tag\":\"b\"}]}",
                         strlen("{\"members\":[{\"tag\":\"a\"},{\"tag\":\"b\"}]}"),
                         &v, NULL) != 0) {
        fprintf(stderr, "team bind failed\n");
        return 1;
    }
    /* An escaped string longer than the stack scratch (the malloc path). */
    strcpy(json, "{\"text\":\"");
    for (i = 0; i < 120; i++) {
        strcat(json, "\\n");
    }
    strcat(json, "\"}");
    if (bel_rt_body_bind(&bs_note, json, strlen(json), &v, NULL) != 0) {
        fprintf(stderr, "escaped bind failed\n");
        return 1;
    }
    printf("OK bind\n");
    return 0;
}

/* The refusals: every bounded-allocation path under malformed and adversarial
 * input, including the rewinds (a deferred bind fault re-scans its value). */
static int mode_refuse(void) {
    bel_val v;
    bel_body_refusal ref;
    char *json;
    int i;
    bel_gym_init(&G, 1);

    /* Unknown + rewind + the refused re-scan. */
    if (bel_rt_body_bind(&bs_claim,
                         "{\"name\":\"x\",\"value\":1,\"amount\":1,"
                         "\"tags\":\"notalist\",\"junk\":{\"a\":[1,2]}}",
                         strlen("{\"name\":\"x\",\"value\":1,\"amount\":1,"
                                "\"tags\":\"notalist\",\"junk\":{\"a\":[1,2]}}"),
                         &v, &ref) == 0) {
        fprintf(stderr, "a mistyped list bound\n");
        return 1;
    }
    /* Malformed in the middle of a deep walk. */
    json = (char *)malloc(4096);
    if (json == NULL) {
        return 1;
    }
    strcpy(json, "{\"name\":\"x\",\"value\":1,\"amount\":1,\"tags\":[");
    for (i = 0; i < 300; i++) {
        strcat(json, "\"x\",");
    }
    strcat(json, "]");
    if (bel_rt_body_bind(&bs_claim, json, strlen(json), &v, &ref) == 0) {
        fprintf(stderr, "an unterminated body bound\n");
        free(json);
        return 1;
    }
    /* The array cap under an unknown key (the skip walk). */
    strcpy(json, "{\"text\":\"x\",\"junk\":[");
    for (i = 0; i < 2000; i++) {
        strcat(json, "1,");
    }
    strcat(json, "1]}");
    if (bel_rt_body_bind(&bs_note, json, strlen(json), &v, &ref) == 0) {
        fprintf(stderr, "an over-cap array bound\n");
        free(json);
        return 1;
    }
    free(json);
    /* The depth cap through a cyclic hand-built table. */
    json = (char *)malloc(4096);
    if (json == NULL) {
        return 1;
    }
    json[0] = '\0';
    for (i = 0; i < 100; i++) {
        strcat(json, "{\"d\":");
    }
    strcat(json, "1");
    for (i = 0; i < 100; i++) {
        strcat(json, "}");
    }
    if (bel_rt_body_bind(&bs_deep, json, strlen(json), &v, &ref) == 0) {
        fprintf(stderr, "a cyclic body bound\n");
        free(json);
        return 1;
    }
    free(json);
    /* An empty and a truncated body. */
    if (bel_rt_body_bind(&bs_note, "", 0, &v, &ref) == 0) {
        fprintf(stderr, "an empty body bound\n");
        return 1;
    }
    if (bel_rt_body_bind(&bs_note, "{\"tex", 6, &v, &ref) == 0) {
        fprintf(stderr, "a truncated body bound\n");
        return 1;
    }
    printf("OK refuse\n");
    return 0;
}

/* The oversized path: a 1024-element list (the cap's edge) binds, one more
 * element refuses — both bounded allocations at their limit. */
static int mode_edge(void) {
    bel_val v;
    bel_body_refusal ref;
    char *json;
    int i;
    bel_gym_init(&G, 1);

    json = (char *)malloc(6 * 1200);
    if (json == NULL) {
        return 1;
    }
    strcpy(json, "{\"xs\":[");
    for (i = 0; i < 1024; i++) {
        strcat(json, i == 0 ? "0" : ",0");
    }
    strcat(json, "]}");
    if (bel_rt_body_bind(&bs_nums, json, strlen(json), &v, &ref) != 0) {
        fprintf(stderr, "the cap-edge list refused: kind=%d\n", (int)ref.kind);
        free(json);
        return 1;
    }
    strcpy(json, "{\"xs\":[");
    for (i = 0; i < 1025; i++) {
        strcat(json, i == 0 ? "0" : ",0");
    }
    strcat(json, "]}");
    if (bel_rt_body_bind(&bs_nums, json, strlen(json), &v, &ref) == 0) {
        fprintf(stderr, "an over-cap list bound\n");
        free(json);
        return 1;
    }
    free(json);
    printf("OK edge\n");
    return 0;
}

/* The dispatcher wiring: the bound body flows through the real route
 * dispatcher into the handler and the response — the whole allocation
 * surface, ownership included. */
static bel_val echo_body_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)nparams;
    return params[0];
}

static const bel_route_entry body_entries[] = {
    {"POST", "/note", "note", NULL, 0, 0, 0, echo_body_handler, INT64_C(0),
     &bs_claim},
};

static int mode_dispatch(void) {
    bel_gym G2;
    bel_route_table table;
    bel_http_header hs[BEL_HTTP_MAX_HEADERS];
    bel_http_request req;
    bel_http_response resp;
    size_t consumed = 0;
    char raw[1024];
    const char *body = "{\"name\":\"ada\",\"value\":42,\"amount\":1,"
                       "\"tags\":[\"a\",\"b\"],\"sub\":{\"tag\":\"t\"}}";
    char *wire;
    size_t wire_len = 0;
    bel_gym_init(&G2, 1);
    table.entries = body_entries;
    table.nentries = 1;
    table.sessions = NULL;

    snprintf(raw, sizeof raw,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: %zu\r\n\r\n%s",
             strlen(body), body);
    if (bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS,
                          &consumed) <= 0) {
        fprintf(stderr, "parse failed\n");
        return 1;
    }
    if (bel_rt_serve_route_dispatch(&G2, &req, &table, &resp) != 0) {
        fprintf(stderr, "dispatch failed\n");
        return 1;
    }
    if (resp.status != 200 || resp.body == NULL) {
        fprintf(stderr, "the bound body did not reach the wire (status=%d)\n",
                resp.status);
        return 1;
    }
    wire = bel_rt_serve_format_response(&resp, &wire_len);
    free(wire);
    bel_rt_http_response_free(&resp);

    /* The refusal path through the dispatcher. */
    snprintf(raw, sizeof raw,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\n[1]");
    if (bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS,
                          &consumed) <= 0) {
        fprintf(stderr, "parse failed\n");
        return 1;
    }
    if (bel_rt_serve_route_dispatch(&G2, &req, &table, &resp) != 0) {
        fprintf(stderr, "dispatch failed\n");
        return 1;
    }
    if (resp.status != 400 || resp.error == NULL ||
        strcmp(resp.error, "BadRequest.json") != 0) {
        fprintf(stderr, "a body fault is not BadRequest.json (status=%d)\n",
                resp.status);
        return 1;
    }
    bel_rt_http_response_free(&resp);
    printf("OK dispatch\n");
    return 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "bind";
    int rc;
    if (strcmp(mode, "bind") == 0) {
        rc = mode_bind();
    } else if (strcmp(mode, "refuse") == 0) {
        rc = mode_refuse();
    } else if (strcmp(mode, "edge") == 0) {
        rc = mode_edge();
    } else if (strcmp(mode, "dispatch") == 0) {
        rc = mode_dispatch();
    } else {
        fprintf(stderr, "unknown mode %s\n", mode);
        return 2;
    }
    if (rc != 0) {
        return 1;
    }
    return 0;
}
`

func TestASanBodyBind(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, asanBodyBindHarnessC, "asan_body_bind")
	for _, mode := range []string{"bind", "refuse", "edge", "dispatch"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "body_bind/"+mode, stderr)
			if code != 0 {
				t.Fatalf("body_bind/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
			if !strings.Contains(stdout, "OK "+mode) {
				t.Fatalf("body_bind/%s missing the canonical evidence:\n%s", mode, stdout)
			}
		})
	}
}
