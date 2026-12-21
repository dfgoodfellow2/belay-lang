package backend

// The body-binder arc, increment 2: the error parity is LANDED. These tests
// drive bel_rt_body_bind and the two operator-log helpers
// (bel_rt_body_fault_is_decode / bel_rt_body_fault_text,
// runtime/body_bind.c) through hand-built schema tables — the same shape the
// emitter emits (backend/route_emit.go's emitBodySchemaTables) — and pin the
// parity contract the design note states
// (.redteam/design-body-binder-catchup.md §1/§2):
//
//   - the happy path binds a flat record, the full DAG (a nested named body
//     and a List<named-body>), every leaf type (Tainted<String>, Int, Bool,
//     Decimal<scale>, List), and escaped strings/keys exactly as
//     encoding/json + bindBodyValue would;
//   - every refusal is the compiled twin of an interpreter refusal, with the
//     same FIRST-FAULT ORDER: decode-level faults (malformed, depth, array
//     cap, duplicate key) beat bind-level faults anywhere in the document,
//     and bind-level faults resolve by declared-field order (the earliest
//     failing declared field, then the first missing field, then the first
//     unknown key);
//   - the caps are the interpreter's: nesting depth 8, one array's element
//     count 1024, and the 64 record-descent backstop;
//   - the operator-log shapes are the interpreter's, exactly: `text` mode
//     pins bel_rt_body_fault_text's two shapes per kind — the bind-level
//     bodyFieldErr message (route `POST /claims` JSON body field `value`
//     must be a JSON integer; a FRACTION/SCALE leaf quoting the raw number
//     like strconv.Quote) and the decode-level adapter-decoder one-liner
//     (`malformed: duplicate object key a`, `depth: object nesting exceeds
//     8`, `array: an array exceeds 1024 elements`) — and
//     bel_rt_body_fault_is_decode's kind classification.
//
// The dispatcher wiring (the 415 Content-Type gate, the decode-beats-parameter
// fault order, and the body_refuse log lines) is pinned by
// TestBodyBindServesThroughDispatch; the wire parity itself is the harness
// cells in parity_test.go (world/response).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const bodyBindHarnessC = `#include "belay_rt.h"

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

/* The schema tables, hand-built exactly as the emitter emits them. */

/* body Note { text: Tainted<String> } */
static const bel_body_type bt_note_text = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_field bf_note[] = {
    {"text", &bt_note_text},
};
static const bel_body_schema bs_note = { "Note", bf_note, 1 };

/* body Sub { tag: Tainted<String> } */
static const bel_body_type bt_sub_tag = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_field bf_sub[] = {
    {"tag", &bt_sub_tag},
};
static const bel_body_schema bs_sub = { "Sub", bf_sub, 1 };

/* body Nums { xs: List<Int> } */
static const bel_body_type bt_nums_xs_e = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_type bt_nums_xs = { BEL_BODY_LIST, 0, &bt_nums_xs_e, NULL };
static const bel_body_field bf_nums[] = {
    {"xs", &bt_nums_xs},
};
static const bel_body_schema bs_nums = { "Nums", bf_nums, 1 };

/* body Pair { a: Int, b: Int } — the ordering-pins schema. */
static const bel_body_type bt_pair_a = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_type bt_pair_b = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_field bf_pair[] = {
    {"a", &bt_pair_a},
    {"b", &bt_pair_b},
};
static const bel_body_schema bs_pair = { "Pair", bf_pair, 2 };

/* body Clean { s: String } — the checker-backstop tag (hand-built only). */
static const bel_body_type bt_clean_s = { BEL_BODY_CSTRING, 0, NULL, NULL };
static const bel_body_field bf_clean[] = {
    {"s", &bt_clean_s},
};
static const bel_body_schema bs_clean = { "Clean", bf_clean, 1 };

/* body Deep { d: Deep } — a hand-built CYCLIC table. The checker refuses
 * recursion; the parser must still terminate (the input bounds the walk). */
static const bel_body_schema bs_deep;
static const bel_body_type bt_deep_d = { BEL_BODY_RECORD, 0, NULL, &bs_deep };
static const bel_body_field bf_deep[] = {
    {"d", &bt_deep_d},
};
static const bel_body_schema bs_deep = { "Deep", bf_deep, 1 };

/* body Broken { x: <NULL type> } — a hand-built malformed table. */
static const bel_body_field bf_broken[] = {
    {"x", NULL},
};
static const bel_body_schema bs_broken = { "Broken", bf_broken, 1 };

/* body Claim { name: Tainted<String>, value: Int, ok: Bool,
 *              amount: Decimal<2>, tags: List<Tainted<String>>, sub: Sub } */
static const bel_body_type bt_claim_name = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_type bt_claim_value = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_type bt_claim_ok = { BEL_BODY_BOOL, 0, NULL, NULL };
static const bel_body_type bt_claim_amount = { BEL_BODY_DECIMAL, 2, NULL, NULL };
static const bel_body_type bt_claim_tags_e = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_type bt_claim_tags = { BEL_BODY_LIST, 0, &bt_claim_tags_e, NULL };
static const bel_body_type bt_claim_sub = { BEL_BODY_RECORD, 0, NULL, &bs_sub };
static const bel_body_field bf_claim[] = {
    {"name", &bt_claim_name},
    {"value", &bt_claim_value},
    {"ok", &bt_claim_ok},
    {"amount", &bt_claim_amount},
    {"tags", &bt_claim_tags},
    {"sub", &bt_claim_sub},
};
static const bel_body_schema bs_claim = { "Claim", bf_claim, 6 };

/* body Team { members: List<Sub> } — a List over a named body (the DAG). */
static const bel_body_type bt_team_members_e = { BEL_BODY_RECORD, 0, NULL, &bs_sub };
static const bel_body_type bt_team_members = { BEL_BODY_LIST, 0, &bt_team_members_e, NULL };
static const bel_body_field bf_team[] = {
    {"members", &bt_team_members},
};
static const bel_body_schema bs_team = { "Team", bf_team, 1 };

/* body Chain6 { n: Chain5 } ... down to body Chain0 { v: Int } — a six-deep
 * named-ref chain that must bind inside the depth cap. */
static const bel_body_type bt_chain0_v = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_field bf_chain0[] = { {"v", &bt_chain0_v} };
static const bel_body_schema bs_chain0 = { "Chain0", bf_chain0, 1 };
static const bel_body_type bt_chain1_n = { BEL_BODY_RECORD, 0, NULL, &bs_chain0 };
static const bel_body_field bf_chain1[] = { {"n", &bt_chain1_n} };
static const bel_body_schema bs_chain1 = { "Chain1", bf_chain1, 1 };
static const bel_body_type bt_chain2_n = { BEL_BODY_RECORD, 0, NULL, &bs_chain1 };
static const bel_body_field bf_chain2[] = { {"n", &bt_chain2_n} };
static const bel_body_schema bs_chain2 = { "Chain2", bf_chain2, 1 };
static const bel_body_type bt_chain3_n = { BEL_BODY_RECORD, 0, NULL, &bs_chain2 };
static const bel_body_field bf_chain3[] = { {"n", &bt_chain3_n} };
static const bel_body_schema bs_chain3 = { "Chain3", bf_chain3, 1 };
static const bel_body_type bt_chain4_n = { BEL_BODY_RECORD, 0, NULL, &bs_chain3 };
static const bel_body_field bf_chain4[] = { {"n", &bt_chain4_n} };
static const bel_body_schema bs_chain4 = { "Chain4", bf_chain4, 1 };
static const bel_body_type bt_chain5_n = { BEL_BODY_RECORD, 0, NULL, &bs_chain4 };
static const bel_body_field bf_chain5[] = { {"n", &bt_chain5_n} };
static const bel_body_schema bs_chain5 = { "Chain5", bf_chain5, 1 };

static int bind_ok(const bel_body_schema *s, const char *json, bel_val *out,
                   const char *label) {
    bel_body_refusal ref;
    if (bel_rt_body_bind(s, json, strlen(json), out, &ref) != 0) {
        printf("FAIL %s: refused kind=%d path=%s detail=%s\n", label,
               (int)ref.kind, ref.path, ref.detail);
        failures++;
        return 0;
    }
    return 1;
}

static int bind_refuse(const bel_body_schema *s, const char *json,
                       bel_body_fault kind, const char *path,
                       const char *detail_all, const char *label) {
    bel_val v;
    bel_body_refusal ref;
    if (bel_rt_body_bind(s, json, strlen(json), &v, &ref) == 0) {
        printf("FAIL %s: bound a value that must be refused\n", label);
        failures++;
        return 0;
    }
    if (ref.kind != kind) {
        printf("FAIL %s: kind=%d want %d\n", label, (int)ref.kind, (int)kind);
        failures++;
        return 0;
    }
    if (strcmp(ref.path, path) != 0) {
        printf("FAIL %s: path=%s want %s\n", label, ref.path, path);
        failures++;
        return 0;
    }
    if (detail_all != NULL && strcmp(detail_all, "") != 0 &&
        strstr(ref.detail, detail_all) == NULL) {
        printf("FAIL %s: detail=%s want it to contain %s\n", label, ref.detail,
               detail_all);
        failures++;
        return 0;
    }
    return 1;
}

static bel_val claim_field(bel_val rec, const char *name) {
    int i;
    for (i = 0; i < rec.nfields; i++) {
        if (strcmp(rec.fields[i].name, name) == 0) {
            return *rec.fields[i].val;
        }
    }
    {
        bel_val z;
        memset(&z, 0, sizeof z);
        return z;
    }
}

static int mode_happy(void) {
    bel_gym G;
    bel_val v;
    bel_val sub;
    bel_gym_init(&G, 1);

    /* Flat record: one Tainted<String> field. */
    if (bind_ok(&bs_note, "{\"text\":\"hi\"}", &v, "flat")) {
        check(v.tag == BEL_RECORD && v.type_name != NULL &&
                  strcmp(v.type_name, "Note") == 0 && v.nfields == 1,
              "flat record is Note{text}");
        check(v.fields[0].val->tag == BEL_STRING &&
                  strcmp(v.fields[0].val->s, "hi") == 0,
              "text binds the plain string");
    }

    /* The full DAG: every leaf, a List, and a nested named body. */
    if (bind_ok(&bs_claim,
                "{\"name\":\"ada\",\"value\":42,\"ok\":true,\"amount\":12.5,"
                "\"tags\":[\"a\",\"b\"],\"sub\":{\"tag\":\"t\"}}",
                &v, "claim")) {
        check(v.tag == BEL_RECORD && strcmp(v.type_name, "Claim") == 0 &&
                  v.nfields == 6,
              "claim record carries all six fields in declaration order");
        check(claim_field(v, "name").tag == BEL_STRING &&
                  strcmp(claim_field(v, "name").s, "ada") == 0,
              "name binds a plain string (static taint discharge)");
        check(claim_field(v, "value").tag == BEL_INT &&
                  claim_field(v, "value").i == 42,
              "value binds an Int");
        check(claim_field(v, "ok").tag == BEL_BOOL && claim_field(v, "ok").b == 1,
              "ok binds a Bool");
        check(claim_field(v, "amount").tag == BEL_DECIMAL &&
                  claim_field(v, "amount").i == 1250 &&
                  claim_field(v, "amount").scale == 2,
              "amount captures 12.5 exactly at scale 2");
        check(claim_field(v, "tags").tag == BEL_LIST &&
                  claim_field(v, "tags").nitems == 2 &&
                  claim_field(v, "tags").items[1].tag == BEL_STRING &&
                  strcmp(claim_field(v, "tags").items[1].s, "b") == 0,
              "tags binds the list in order");
        sub = claim_field(v, "sub");
        check(sub.tag == BEL_RECORD && strcmp(sub.type_name, "Sub") == 0 &&
                  sub.nfields == 1 && sub.fields[0].val->tag == BEL_STRING &&
                  strcmp(sub.fields[0].val->s, "t") == 0,
              "sub binds the named body reference");
    }

    /* Exact Decimal capture: an integer JSON number pads zeros to scale. */
    if (bind_ok(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":false,\"amount\":7,"
                "\"tags\":[],\"sub\":{\"tag\":\"t\"}}",
                &v, "claim-int-amount")) {
        check(claim_field(v, "amount").i == 700, "amount 7 captures as 7.00");
        check(claim_field(v, "tags").tag == BEL_LIST &&
                  claim_field(v, "tags").nitems == 0,
              "an empty list binds an empty BEL_LIST");
        check(claim_field(v, "ok").b == 0, "ok binds false");
    }

    /* Escapes decode exactly as encoding/json: in strings and in keys. */
    if (bind_ok(&bs_note, "{\"\\u0074ext\":\"a\\\"b\\\\c\\n\"}", &v,
                "escapes")) {
        check(strcmp(v.fields[0].val->s, "a\"b\\c\n") == 0,
              "escaped key matches text and the string decodes");
    }
    if (bind_ok(&bs_note, "{\"text\":\"\\uD83D\\uDE00\"}", &v, "surrogate")) {
        check(strcmp(v.fields[0].val->s, "\xF0\x9F\x98\x80") == 0,
              "a surrogate pair decodes to its UTF-8");
    }

    /* List<named-body>: the DAG descent through a list. */
    if (bind_ok(&bs_team,
                "{\"members\":[{\"tag\":\"a\"},{\"tag\":\"b\"}]}", &v,
                "team")) {
        check(v.tag == BEL_RECORD && v.nfields == 1 &&
                  v.fields[0].val->tag == BEL_LIST &&
                  v.fields[0].val->nitems == 2 &&
                  v.fields[0].val->items[0].tag == BEL_RECORD &&
                  strcmp(v.fields[0].val->items[0].type_name, "Sub") == 0,
              "List<Sub> binds the nested named bodies");
    }

    /* A six-schema named-ref chain (Chain5..Chain0, five n hops) binds —
     * the depth cap is 8, so five record descents clear it. */
    if (bind_ok(&bs_chain5,
                "{\"n\":{\"n\":{\"n\":{\"n\":{\"n\":{\"v\":3}}}}}}", &v,
                "chain")) {
        bel_val cur = v;
        int i;
        for (i = 0; i < 5; i++) {
            cur = claim_field(cur, "n");
        }
        check(cur.tag == BEL_RECORD &&
                  claim_field(cur, "v").i == 3,
              "the six-schema chain binds to the innermost Int");
    }

    /* A body with no fields binds an empty record (no members, no keys). */
    return failures != 0;
}

static int mode_refuse(void) {
    bel_gym G;
    bel_gym_init(&G, 1);

    /* Unknown field (fail-closed), named by path. */
    bind_refuse(&bs_note, "{\"text\":\"x\",\"junk\":1}", BEL_BODY_UNKNOWN,
                "junk", "is not a declared body field", "unknown");
    /* Missing field. */
    bind_refuse(&bs_note, "{}", BEL_BODY_MISSING, "text",
                "is required; the JSON object is missing it", "missing");
    /* Duplicate declared key (decode-level). */
    bind_refuse(&bs_pair, "{\"a\":1,\"a\":2}", BEL_BODY_DUP, "", "a",
                "duplicate declared key");
    /* Mistyped leaves, one per tag. */
    bind_refuse(&bs_note, "{\"text\":5}", BEL_BODY_TYPE, "text",
                "must be a JSON string", "string-type");
    bind_refuse(&bs_pair, "{\"a\":\"x\",\"b\":1}", BEL_BODY_TYPE, "a",
                "must be a JSON integer", "int-type");
    bind_refuse(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":1,\"amount\":1,\"tags\":[],"
                "\"sub\":{\"tag\":\"t\"}}",
                BEL_BODY_TYPE, "ok",
                "must be \140true\140 or \140false\140", "bool-type");
    bind_refuse(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":\"x\","
                "\"tags\":[],\"sub\":{\"tag\":\"t\"}}",
                BEL_BODY_TYPE, "amount", "must be a JSON number",
                "decimal-type");
    bind_refuse(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1,"
                "\"tags\":\"x\",\"sub\":{\"tag\":\"t\"}}",
                BEL_BODY_TYPE, "tags", "must be a JSON array", "list-type");
    bind_refuse(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1,"
                "\"tags\":[],\"sub\":5}",
                BEL_BODY_NOT_OBJECT, "", "must be a JSON object",
                "record-type");
    /* Null is refused for every declared type. */
    bind_refuse(&bs_note, "{\"text\":null}", BEL_BODY_NULL, "text",
                "may not be null", "null");
    /* A fractional Int is refused, never truncated, with the raw text. */
    bind_refuse(&bs_pair, "{\"a\":1.5,\"b\":1}", BEL_BODY_FRACTION, "a", "1.5",
                "fractional int");
    bind_refuse(&bs_pair, "{\"a\":1e2,\"b\":1}", BEL_BODY_FRACTION, "a", "1e2",
                "exponent int");
    bind_refuse(&bs_pair, "{\"a\":99999999999999999999,\"b\":1}",
                BEL_BODY_FRACTION, "a", "99999999999999999999",
                "overflowing int");
    /* A Decimal that does not fit the scale, with the raw text. */
    bind_refuse(&bs_claim,
                "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1.005,"
                "\"tags\":[],\"sub\":{\"tag\":\"t\"}}",
                BEL_BODY_SCALE, "amount", "1.005", "scale mismatch");
    /* Malformed shapes. */
    bind_refuse(&bs_note, "", BEL_BODY_MALFORMED, "", "the body is empty",
                "empty");
    bind_refuse(&bs_note, "{\"text\":\"x\"} extra", BEL_BODY_MALFORMED, "",
                "trailing token", "trailing");
    bind_refuse(&bs_note, "{\"text\":}", BEL_BODY_MALFORMED, "", NULL,
                "malformed value");
    bind_refuse(&bs_note, "{\"text\":\"x\"", BEL_BODY_MALFORMED, "", NULL,
                "unterminated object");
    bind_refuse(&bs_note, "[1,2]", BEL_BODY_NOT_OBJECT, "",
                "must be a JSON object", "not-object-array");
    bind_refuse(&bs_note, "\"x\"", BEL_BODY_NOT_OBJECT, "",
                "must be a JSON object", "not-object-string");
    /* The clean-String backstop refuses even a valid string value. */
    bind_refuse(&bs_clean, "{\"s\":\"x\"}", BEL_BODY_CLEAN_STRING, "s", NULL,
                "clean string");
    /* A hand-built malformed table is refused (a server fault, not a 400
     * shape). */
    bind_refuse(&bs_broken, "{\"x\":1}", BEL_BODY_TABLE, "", NULL,
                "broken table");
    return failures != 0;
}

static int mode_order(void) {
    bel_gym G;
    bel_gym_init(&G, 1);

    /* Declaration order: the earliest failing declared field wins over a
     * later one; a missing field beats a failing field only when its
     * declaration is earlier; an unknown key loses to every declared-field
     * fault. */
    bind_refuse(&bs_pair, "{\"a\":\"x\",\"b\":1}", BEL_BODY_TYPE, "a", NULL,
                "earlier failing declared field");
    bind_refuse(&bs_pair, "{\"a\":\"bad\",\"b\":\"worse\"}", BEL_BODY_TYPE, "a",
                NULL, "earliest failing wins");
    bind_refuse(&bs_pair, "{\"b\":1}", BEL_BODY_MISSING, "a", NULL,
                "missing earlier beats nothing");
    bind_refuse(&bs_pair, "{\"b\":\"x\"}", BEL_BODY_MISSING, "a", NULL,
                "missing earlier beats a later failure");
    bind_refuse(&bs_pair, "{\"a\":\"x\"}", BEL_BODY_TYPE, "a", NULL,
                "an earlier failure beats a later missing field");
    bind_refuse(&bs_pair, "{\"b\":1,\"zz\":2}", BEL_BODY_MISSING, "a", NULL,
                "a missing field beats an unknown key");
    bind_refuse(&bs_pair, "{\"a\":\"x\",\"zz\":2}", BEL_BODY_TYPE, "a", NULL,
                "a declared failure beats an unknown key");
    bind_refuse(&bs_pair, "{\"a\":1,\"b\":2,\"zz\":2}", BEL_BODY_UNKNOWN, "zz",
                "is not a declared body field", "unknown fires when all bound");

    /* Decode-level beats bind-level, wherever it sits. */
    bind_refuse(&bs_pair, "{\"a\":\"x\",\"zz\":{\"zz\":1,\"zz\":2}}",
                BEL_BODY_TYPE, "a", NULL,
                "an unknown key's schema-free dup loses to a bind fault");
    bind_refuse(&bs_pair, "{\"a\":1,\"b\":2,\"zz\":{\"zz\":1,\"zz\":2}}",
                BEL_BODY_UNKNOWN, "zz", NULL,
                "a schema-free dup is refused as the unknown-key fault");
    bind_refuse(&bs_pair, "{\"b\":1} x", BEL_BODY_MALFORMED, "",
                "trailing token", "trailing beats a bind fault");
    bind_refuse(&bs_pair, "{\"a\":\"x\"} [", BEL_BODY_MALFORMED, "", NULL,
                "trailing beats a bind fault (parse fault)");
    return failures != 0;
}

static int mode_caps(void) {
    bel_gym G;
    bel_gym_init(&G, 1);

    /* Depth: the ninth nested container is refused (the decoder's cap 8) —
     * through a legitimate schema (an unknown key's value walks freely, and
     * the walk still caps) and through a hand-built cyclic table. */
    {
        char json[256];
        int i;
        strcpy(json, "{\"a\":1,\"junk\":");
        for (i = 0; i < 9; i++) {
            strcat(json, "[");
        }
        strcat(json, "1");
        for (i = 0; i < 9; i++) {
            strcat(json, "]");
        }
        strcat(json, "}");
        bind_refuse(&bs_pair, json, BEL_BODY_DEPTH, "", "nesting exceeds 8",
                    "depth cap");
    }
    /* Array cap: the 1025th element of one array is refused. */
    {
        char *json = (char *)malloc(6 * 1030);
        int i;
        strcpy(json, "{\"xs\":[");
        for (i = 0; i < 1025; i++) {
            strcat(json, i == 0 ? "0" : ",0");
        }
        strcat(json, "]}");
        bind_refuse(&bs_nums, json, BEL_BODY_ARRAY, "",
                    "an array exceeds 1024 elements", "array cap");
        free(json);
    }
    /* The array cap fires even under an unknown key (decode-level). */
    {
        char *json = (char *)malloc(6 * 1030);
        int i;
        strcpy(json, "{\"text\":\"x\",\"junk\":[");
        for (i = 0; i < 1025; i++) {
            strcat(json, i == 0 ? "0" : ",0");
        }
        strcat(json, "]}");
        bind_refuse(&bs_note, json, BEL_BODY_ARRAY, "", NULL,
                    "array cap under an unknown key");
        free(json);
    }
    /* Exactly 1024 elements bind. */
    {
        char *json = (char *)malloc(6 * 1030);
        int i;
        bel_val v;
        strcpy(json, "{\"xs\":[");
        for (i = 0; i < 1024; i++) {
            strcat(json, i == 0 ? "0" : ",0");
        }
        strcat(json, "]}");
        if (bind_ok(&bs_nums, json, &v, "array cap exactly")) {
            check(v.fields[0].val->tag == BEL_LIST &&
                      v.fields[0].val->nitems == 1024,
                  "1024 elements bind");
        }
        free(json);
    }
    /* A cyclic hand-built table terminates (the input bounds the walk) and
     * is refused by the depth cap, not by looping forever. */
    {
        char json[256];
        int i;
        strcpy(json, "");
        for (i = 0; i < 12; i++) {
            strcat(json, "{\"d\":");
        }
        strcat(json, "1");
        for (i = 0; i < 12; i++) {
            strcat(json, "}");
        }
        bind_refuse(&bs_deep, json, BEL_BODY_DEPTH, "", NULL,
                    "cyclic table terminates at the depth cap");
    }
    return failures != 0;
}

/* text_case binds one refusing body and pins the rendered operator-log text
 * exactly (bel_rt_body_fault_text) plus the is_decode classification
 * (bel_rt_body_fault_is_decode). */
static int text_case(const bel_body_schema *s, const char *json,
                     const char *label, const char *route_label,
                     const char *want, int decode) {
    bel_val v;
    bel_body_refusal ref;
    char buf[768];
    if (bel_rt_body_bind(s, json, strlen(json), &v, &ref) == 0) {
        printf("FAIL %s: bound a value that must be refused\n", label);
        failures++;
        return 0;
    }
    if (bel_rt_body_fault_is_decode(ref.kind) != decode) {
        printf("FAIL %s: is_decode=%d want %d (kind=%d)\n", label,
               bel_rt_body_fault_is_decode(ref.kind), decode, (int)ref.kind);
        failures++;
        return 0;
    }
    bel_rt_body_fault_text(&ref, route_label, buf, sizeof buf);
    if (strcmp(buf, want) != 0) {
        printf("FAIL %s:\n  got  %s\n  want %s\n", label, buf, want);
        failures++;
        return 0;
    }
    return 1;
}

static int mode_text(void) {
    bel_gym G;
    bel_val v;
    bel_body_refusal ref;
    char buf[768];
    char small[8];
    char deep[256];
    int i;
    bel_gym_init(&G, 1);

    /* The bind-level shape is bodyFieldErr's message, per kind, with the
     * FRACTION/SCALE leaves quoting the raw number like strconv.Quote. */
    text_case(&bs_pair, "{\"a\":\"x\"}", "int-type", "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "must be a JSON integer", 0);
    text_case(&bs_pair, "{\"a\":1.5,\"b\":1}", "fractional-int", "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "is not a 64-bit integer: \"1.5\"", 0);
    text_case(&bs_pair, "{\"a\":1e2,\"b\":1}", "exponent-int", "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "is not a 64-bit integer: \"1e2\"", 0);
    text_case(&bs_pair, "{\"a\":99999999999999999999,\"b\":1}", "overflow-int",
              "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "is not a 64-bit integer: \"99999999999999999999\"", 0);
    text_case(&bs_claim,
              "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1.005,"
              "\"tags\":[],\"sub\":{\"tag\":\"t\"}}",
              "scale", "POST /claims",
              "route \140POST /claims\140 JSON body field \140amount\140 "
              "does not fit \140Decimal<2>\140: \"1.005\"", 0);
    text_case(&bs_pair, "{}", "missing", "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "is required; the JSON object is missing it", 0);
    text_case(&bs_pair, "{\"a\":1,\"b\":2,\"zz\":2}", "unknown", "POST /claims",
              "route \140POST /claims\140 JSON body field \140zz\140 "
              "is not a declared body field", 0);
    text_case(&bs_pair, "{\"a\":null,\"b\":1}", "null", "POST /claims",
              "route \140POST /claims\140 JSON body field \140a\140 "
              "may not be null; every declared field is required", 0);
    text_case(&bs_pair, "[1]", "not-object", "POST /claims",
              "route \140POST /claims\140 JSON body the JSON body "
              "must be a JSON object", 0);
    text_case(&bs_note, "{\"text\":5}", "string-type", "POST /claims",
              "route \140POST /claims\140 JSON body field \140text\140 "
              "must be a JSON string", 0);
    text_case(&bs_claim,
              "{\"name\":\"x\",\"value\":1,\"ok\":1,\"amount\":1,\"tags\":[],"
              "\"sub\":{\"tag\":\"t\"}}",
              "bool-type", "POST /claims",
              "route \140POST /claims\140 JSON body field \140ok\140 "
              "must be \140true\140 or \140false\140", 0);
    text_case(&bs_claim,
              "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":\"x\","
              "\"tags\":[],\"sub\":{\"tag\":\"t\"}}",
              "decimal-type", "POST /claims",
              "route \140POST /claims\140 JSON body field \140amount\140 "
              "must be a JSON number", 0);
    text_case(&bs_claim,
              "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1,"
              "\"tags\":\"x\",\"sub\":{\"tag\":\"t\"}}",
              "list-type", "POST /claims",
              "route \140POST /claims\140 JSON body field \140tags\140 "
              "must be a JSON array", 0);
    text_case(&bs_claim,
              "{\"name\":\"x\",\"value\":1,\"ok\":true,\"amount\":1,"
              "\"tags\":[],\"sub\":5}",
              "record-type", "POST /claims",
              "route \140POST /claims\140 JSON body the JSON body "
              "must be a JSON object", 0);
    text_case(&bs_clean, "{\"s\":\"x\"}", "clean-string", "POST /notes",
              "route \140POST /notes\140 JSON body field \140s\140 "
              "is a clean \140String\140; JSON request strings enter as "
              "\140Tainted<String>\140", 0);

    /* The decode-level shape is the adapter decoder's one-liner. The
     * structural messages (duplicate key, depth, array cap, the empty body)
     * match the adapter decoder's text exactly. */
    text_case(&bs_pair, "{\"a\":1,\"a\":2}", "duplicate", "POST /claims",
              "malformed: duplicate object key a", 1);
    strcpy(deep, "{\"a\":1,\"junk\":");
    for (i = 0; i < 9; i++) {
        strcat(deep, "[");
    }
    strcat(deep, "1");
    for (i = 0; i < 9; i++) {
        strcat(deep, "]");
    }
    strcat(deep, "}");
    text_case(&bs_pair, deep, "depth", "POST /claims",
              "depth: array nesting exceeds 8", 1);
    {
        char *json = (char *)malloc(6 * 1030);
        strcpy(json, "{\"xs\":[");
        for (i = 0; i < 1025; i++) {
            strcat(json, i == 0 ? "0" : ",0");
        }
        strcat(json, "]}");
        text_case(&bs_nums, json, "array-cap", "POST /claims",
                  "array: an array exceeds 1024 elements", 1);
        free(json);
    }
    text_case(&bs_note, "", "empty", "POST /claims",
              "malformed: the body is empty", 1);
    text_case(&bs_pair, "{\"a\":1} x", "trailing", "POST /claims",
              "malformed: trailing token after the JSON value", 1);
    text_case(&bs_broken, "{\"x\":1}", "table", "POST /claims",
              "malformed: the schema table is malformed", 1);

    /* The builder truncates without ever writing past the buffer. */
    if (bel_rt_body_bind(&bs_pair, "[1]", 3, &v, &ref) == 0) {
        printf("FAIL text-truncation: bound a value that must be refused\n");
        failures++;
    } else {
        bel_rt_body_fault_text(&ref, "POST /claims", buf, sizeof buf);
        if (strlen(buf) >= sizeof buf) {
            printf("FAIL text-truncation: the buffer is not NUL-terminated\n");
            failures++;
        }
        memset(small, 'Z', sizeof small);
        bel_rt_body_fault_text(&ref, "POST /claims", small, sizeof small);
        check(small[sizeof small - 1] == '\0',
              "a small buffer stays NUL-terminated (truncating append)");
        check(small[0] == 'r' && small[1] == 'o',
              "the truncating append never writes past the cursor");
    }
    return failures != 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "happy";
    int rc;
    if (strcmp(mode, "happy") == 0) {
        rc = mode_happy();
    } else if (strcmp(mode, "refuse") == 0) {
        rc = mode_refuse();
    } else if (strcmp(mode, "order") == 0) {
        rc = mode_order();
    } else if (strcmp(mode, "caps") == 0) {
        rc = mode_caps();
    } else if (strcmp(mode, "text") == 0) {
        rc = mode_text();
    } else {
        fprintf(stderr, "unknown mode %s\n", mode);
        return 2;
    }
    if (rc != 0 || failures != 0) {
        return 1;
    }
    printf("OK %s\n", mode);
    return 0;
}
`

func TestBodyBindParser(t *testing.T) {
	// The strict pass is scoped to the new translation unit: body_bind.c must
	// compile clean under -Wall -Wextra -Werror, while the shipped runtime
	// units keep their ordinary (warning-free-by-Build) shape — runtime.c and
	// foreign.c carry pre-existing -Wformat-truncation notes under -O2 that a
	// global -Werror would fail for reasons unrelated to this arc.
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping runtime harness")
	}
	strictDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(strictDir, "belay_rt.h"), runtimeHeader, 0o644); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if err := os.WriteFile(filepath.Join(strictDir, "body_bind.c"), bodyBindSource, 0o644); err != nil {
		t.Fatalf("write body_bind.c: %v", err)
	}
	strictCmd := exec.Command(cc, "-std=c11", "-O2", "-Wall", "-Wextra",
		"-Werror", "-c", "-o", filepath.Join(strictDir, "body_bind.o"),
		"body_bind.c")
	strictCmd.Dir = strictDir
	if out, err := strictCmd.CombinedOutput(); err != nil {
		t.Fatalf("body_bind.c is not clean under -Wall -Wextra -Werror: %v\n%s",
			err, out)
	}

	bin := buildRuntimeHarness(t, bodyBindHarnessC, "body_bind")
	for _, mode := range []string{"happy", "refuse", "order", "caps", "text"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runHarness(t, bin, mode)
			if code != 0 {
				t.Fatalf("body_bind/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
			if stderr != "" {
				t.Fatalf("body_bind/%s wrote stderr:\n%s", mode, stderr)
			}
			if !strings.Contains(stdout, "OK "+mode) {
				t.Fatalf("body_bind/%s missing the canonical evidence:\n%s", mode, stdout)
			}
			if strings.Contains(stdout, "FAIL") {
				t.Fatalf("body_bind/%s reported FAIL lines:\n%s", mode, stdout)
			}
		})
	}
}

const bodyDispatchHarnessC = `#include "belay_rt.h"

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

/* body Note { text: Tainted<String>, value: Int } — the schema table, spelled
 * exactly as the emitter emits it. */
static const bel_body_type bt_note_text = { BEL_BODY_STRING, 0, NULL, NULL };
static const bel_body_type bt_note_value = { BEL_BODY_INT, 0, NULL, NULL };
static const bel_body_field bf_note[] = {
    {"text", &bt_note_text},
    {"value", &bt_note_value},
};
static const bel_body_schema bs_note = { "Note", bf_note, 2 };

/* The body handler: the bound record is the LAST parameter (the synthetic
 * body binding order), and the handler echoes it back. */
static bel_val echo_body_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)nparams;
    handler_hits++;
    return params[0];
}

static const bel_route_entry body_entries[] = {
    {"POST", "/note", "note", NULL, 0, 0, 0, echo_body_handler, INT64_C(0),
     &bs_note},
};

/* A route WITHOUT a body schema keeps the zero-filled member (a positional
 * hand-built table compiles unchanged). */
static bel_val health_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)params;
    (void)nparams;
    handler_hits++;
    return bel_string(NULL, "ok");
}

static const bel_route_entry plain_entries[] = {
    {"GET", "/health", "health", NULL, 0, 0, 0, health_handler},
};

/* A route with a typed path parameter AND a body schema: the fault-order
 * pins (a decode-level body fault beats a parameter fault — the interp
 * decodes the whole body before binding any parameter — while a bind-level
 * body fault resolves after the parameters, the body being
 * bindRouteArgs's LAST parameter). */
static bel_val param_body_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)g;
    (void)nparams;
    handler_hits++;
    return params[1];
}

static const bel_route_param param_body_params[] = {
    {"n", BEL_PARAM_INT, NULL, 0, NULL, NULL},
};

static const bel_route_entry param_entries[] = {
    {"POST", "/p/:n", "p", param_body_params, 1, 0, 0, param_body_handler,
     INT64_C(0), &bs_note},
};

typedef struct case_out {
    int status;
    int has_body;
    size_t body_len;
    char body[1024];
    char error[128];
    char wire_head[128];
    /* The full wire with CR/LF escaped, so the Go side can assert the exact
     * header shapes byte-exactly. */
    char wire[2048];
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
    size_t j = 0;
    size_t k = 0;
    int i = 0;

    memset(co, 0, sizeof *co);
    memset(&req, 0, sizeof req);
    if (bel_rt_http_parse(raw, strlen(raw), &req, hs, BEL_HTTP_MAX_HEADERS,
                          &consumed) <= 0) {
        printf("FAIL %s: request parses\n", label);
        failures++;
        return;
    }
    if (bel_rt_serve_route_dispatch(g, &req, table, &resp) != 0) {
        printf("FAIL %s: dispatch completes\n", label);
        failures++;
        return;
    }

    co->status = resp.status;
    if (resp.body != NULL) {
        co->has_body = 1;
        co->body_len = resp.body_len;
        snprintf(co->body, sizeof co->body, "%.*s", (int)resp.body_len,
                 resp.body);
    }
    if (resp.error != NULL) {
        snprintf(co->error, sizeof co->error, "%s", resp.error);
    }

    /* Render and read the wire BEFORE freeing: the renderer borrows the owned
     * strings. */
    wire = bel_rt_serve_format_response(&resp, &wire_len);
    if (wire != NULL) {
        while (i + 1 < (int)sizeof co->wire_head && i < (int)wire_len &&
               wire[i] != '\r' && wire[i] != '\n') {
            co->wire_head[i] = wire[i];
            i++;
        }
        co->wire_head[i] = '\0';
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

    free(wire);
    bel_rt_http_response_free(&resp);
    co->freed = resp.body == NULL && resp.body_owned == NULL &&
                resp.location == NULL && resp.location_owned == NULL &&
                resp.set_cookie == NULL && resp.set_cookie_owned == NULL &&
                resp.error == NULL && resp.error_owned == NULL;
}

static int mode_dispatch(void) {
    bel_gym G;
    bel_route_table table;
    case_out co;

    bel_gym_init(&G, 1);
    table.entries = body_entries;
    table.nentries = (int)(sizeof body_entries / sizeof body_entries[0]);
    table.sessions = NULL;

    /* The happy path: the body binds, the handler runs with the record as
     * the last parameter, and the 200 is the deterministic JSON body (a
     * body-declaring route answers application/json). */
    run_case("body-happy", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n"
             "Content-Length: 23\r\n\r\n{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 200, "a bound body is 200");
    check(co.has_body && strcmp(co.body, "{\"text\":\"hi\",\"value\":7}") == 0,
          "the bound record renders in declaration order");
    check(strstr(co.wire, "Content-Type: application/json\\r\\n") != NULL,
          "a body route's 200 is application/json");
    check(co.freed == 1, "the response released its owned strings");
    check(handler_hits == 1, "the handler ran once");

    /* An unknown field is the 400 BadRequest.json literal — the body's own
     * namespace, distinct from BadRequest.parameter. */
    run_case("body-unknown", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 29\r\n\r\n"
             "{\"text\":\"hi\",\"value\":7,\"j\":1}",
             &co);
    check(co.status == 400, "an unknown body field is 400");
    check(strcmp(co.error, "BadRequest.json") == 0,
          "a body fault answers BadRequest.json");
    check(handler_hits == 1, "a refused body did not run the handler");

    /* A missing body: the request carried no JSON body. */
    run_case("body-missing", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 0\r\n\r\n",
             &co);
    check(co.status == 400, "a missing body is 400");
    check(strcmp(co.error, "BadRequest.json") == 0,
          "a missing body answers BadRequest.json");

    /* A malformed body: 400 BadRequest.json. */
    run_case("body-malformed", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 8\r\n\r\n{\"text\":",
             &co);
    check(co.status == 400, "a malformed body is 400");
    check(strcmp(co.error, "BadRequest.json") == 0,
          "a malformed body answers BadRequest.json");

    /* A body that is not an object: 400 BadRequest.json. */
    run_case("body-not-object", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\n[1]",
             &co);
    check(co.status == 400, "a non-object body is 400");
    check(strcmp(co.error, "BadRequest.json") == 0,
          "a non-object body answers BadRequest.json");

    /* The 415 Content-Type gate (jsonRequestContentTypeOK's twin): an
     * absent header is treated as JSON, an explicit application/json —
     * with parameters, and case-insensitively — is accepted, and any other
     * explicit media type is 415 UnsupportedMediaType, never guessed. */
    run_case("body-ct-absent", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Length: 23\r\n\r\n"
             "{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 200, "an absent Content-Type is treated as JSON");
    run_case("body-ct-params", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: application/json; charset=utf-8\r\n"
             "Content-Length: 23\r\n\r\n{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 200, "application/json with parameters is accepted");
    run_case("body-ct-upper", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: APPLICATION/JSON\r\n"
             "Content-Length: 23\r\n\r\n{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 200, "the media type compares case-insensitively");
    run_case("body-ct-wrong", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Type: text/plain\r\n"
             "Content-Length: 23\r\n\r\n{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 415, "an explicit non-JSON media type is 415");
    check(strcmp(co.error, "UnsupportedMediaType") == 0,
          "a 415 answers UnsupportedMediaType");
    run_case("body-ct-noslash", &G, &table,
             "POST /note HTTP/1.1\r\nHost: x\r\nContent-Type: junk\r\n"
             "Content-Length: 23\r\n\r\n{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 415, "a media type without a separator is refused, never guessed");
    check(handler_hits == 4, "the handler ran once per accepted request only");

    /* The fault order: a decode-level body fault beats a parameter fault
     * (the interp decodes the whole body before binding any parameter),
     * while a bind-level body fault resolves after the parameters (the
     * body is bindRouteArgs's LAST parameter). */
    table.entries = param_entries;
    table.nentries = (int)(sizeof param_entries / sizeof param_entries[0]);
    handler_hits = 0;
    run_case("decode-beats-param", &G, &table,
             "POST /p/abc HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: application/json\r\nContent-Length: 19\r\n\r\n"
             "{\"text\":1,\"text\":2}",
             &co);
    check(co.status == 400 && strcmp(co.error, "BadRequest.json") == 0,
          "a decode-level body fault beats a bad parameter");
    check(handler_hits == 0, "no handler ran on a decode-level refusal");
    run_case("bind-after-param", &G, &table,
             "POST /p/abc HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: application/json\r\nContent-Length: 13\r\n\r\n"
             "{\"text\":\"hi\"}",
             &co);
    check(co.status == 400 && strcmp(co.error, "BadRequest.parameter") == 0,
          "a bind-level body fault loses to a bad parameter");
    check(handler_hits == 0, "no handler ran on a parameter refusal");
    run_case("bind-after-param-ok", &G, &table,
             "POST /p/7 HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: application/json\r\nContent-Length: 13\r\n\r\n"
             "{\"text\":\"hi\"}",
             &co);
    check(co.status == 400 && strcmp(co.error, "BadRequest.json") == 0,
          "a bind-level body fault resolves after good parameters");
    run_case("param-ok-body-ok", &G, &table,
             "POST /p/7 HTTP/1.1\r\nHost: x\r\n"
             "Content-Type: application/json\r\nContent-Length: 23\r\n\r\n"
             "{\"text\":\"hi\",\"value\":7}",
             &co);
    check(co.status == 200, "good parameters and a bound body reach the handler");
    check(handler_hits == 1, "the handler ran once for the accepted request");

    /* A route without a body schema is untouched by the arc. */
    table.entries = plain_entries;
    table.nentries = (int)(sizeof plain_entries / sizeof plain_entries[0]);
    handler_hits = 0;
    run_case("plain", &G, &table, "GET /health HTTP/1.1\r\nHost: x\r\n\r\n", &co);
    check(co.status == 200, "a bodyless route is untouched");
    check(co.has_body && strcmp(co.body, "\"ok\"") == 0,
          "a plain string still renders its canonical shape");
    check(handler_hits == 1, "the plain handler ran once");
    return 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "dispatch";
    int rc;
    if (strcmp(mode, "dispatch") == 0) {
        rc = mode_dispatch();
    } else {
        fprintf(stderr, "unknown mode %s\n", mode);
        return 2;
    }
    if (rc != 0 || failures != 0) {
        return 1;
    }
    printf("OK %s\n", mode);
    return 0;
}
`

// TestBodyBindServesThroughDispatch pins the dispatcher wiring end to end:
// the bound body flows through the real route dispatcher into the handler
// and the response, the 415 Content-Type gate refuses before any binding,
// the decode-level/parameter fault order holds, and the refusals write the
// interpreter's operator-log lines to stderr (the body_refuse shapes — the
// wire stays the coarse literal, the anti-oracle rule). The stderr is no
// longer empty: a served refusal logs, exactly like the interp's run().
func TestBodyBindServesThroughDispatch(t *testing.T) {
	requireCC(t)
	bin := buildServeBinary(t, bodyDispatchHarnessC, "body_bind_dispatch", false)
	stdout, stderr, code := runServeProcess(t, bin, nil, "dispatch")
	if code != 0 {
		t.Fatalf("body dispatch exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "OK dispatch") || strings.Contains(stdout, "FAIL") {
		t.Fatalf("body dispatch missing the canonical evidence:\n%s", stdout)
	}
	// The operator-log shapes: the decode-level one-liner (the duplicate key
	// is the adapter decoder's structural refusal, named exactly as the
	// adapter decoder names it) and the bind-level two lines (the E_RUNTIME
	// code line, then the bodyFieldErr message with the route's DECLARED
	// label — the interp's rt.Label() spelling, the declared pattern, not the
	// request's concrete path).
	for _, want := range []string{
		"belay serve: POST /p/:n: malformed: duplicate object key text",
		"belay serve: POST /note: malformed: the body is empty",
		"belay serve: POST /note: E_RUNTIME",
		"belay serve: route `POST /note` JSON body field `j` is not a declared body field",
		"belay serve: POST /p/:n: E_RUNTIME",
		"belay serve: route `POST /p/:n` JSON body field `value` is required; the JSON object is missing it",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the body refusals did not log the interp's shape %q:\n%s", want, stderr)
		}
	}
}

// TestBodyBindPlatformNeutral pins the parser's platform story: it is
// platform-neutral C11 (libc string/stdlib only, no OS surface), so the
// emitted serve binary's body path compiles unchanged across the GOOS matrix
// the Go side declares. A new include here is a platform claim and needs its
// own honest matrix entry.
func TestBodyBindPlatformNeutral(t *testing.T) {
	src := string(bodyBindSource)
	for _, line := range strings.Split(src, "\n") {
		if !strings.HasPrefix(line, "#include") {
			continue
		}
		switch {
		case strings.Contains(line, `"belay_rt.h"`),
			strings.Contains(line, "<stddef.h>"),
			strings.Contains(line, "<stdint.h>"),
			strings.Contains(line, "<stdlib.h>"),
			strings.Contains(line, "<string.h>"):
		default:
			t.Errorf("body_bind.c includes %q: the parser is platform-neutral C11 (libc only); a new include is a platform claim", line)
		}
	}
	for _, banned := range []string{"fork(", "socket(", "Landlock", "sysctl", "windows.h", "unistd.h", "fcntl.h"} {
		if strings.Contains(src, banned) {
			t.Errorf("body_bind.c references %q: the parser must stay transport-free and platform-neutral", banned)
		}
	}
}
