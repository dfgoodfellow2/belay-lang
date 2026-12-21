/* body_bind.c — the schema-directed JSON body binder (the body-binder arc,
 * design .redteam/design-body-binder-catchup.md §2).
 *
 * The interpreter binds a JSON body in two phases: the adapter decodes the
 * document into a neutral tree (cmd/belay/jsonbody.go), then
 * interp/route.go's bindBodyRecord/bindBodyValue walk the schema over the
 * tree. That shape is a consequence of Go's stdlib. The compiled tier instead
 * emits the declared schema as a static table (backend/route_emit.go) and
 * binds the buffered request body AGAINST the table directly: there is no
 * intermediate DOM, no seen-map, no second walk. The schema is the grammar.
 *
 * The parity contract (design §1) is the interpreter's observable behavior:
 * every refusal in this file is the compiled twin of a refusal the
 * interpreter makes, with the same accept/refuse set and — for the
 * bind-level faults — the same FIRST-FAULT ORDER, so the operator-log
 * diagnostic increment 2 wires can name the field the interpreter names:
 *
 *   - decode-level faults (malformed JSON, over-depth, an over-cap array, a
 *     duplicate declared key) fire IMMEDIATELY at the offending byte, the way
 *     the adapter decoder refuses the whole document before binding starts;
 *   - bind-level faults (missing / unknown / null / mistyped / a failing
 *     nested record) are DEFERRED to the enclosing object's end and resolved
 *     by declared-field order, the way bindBodyRecord's two loops order them:
 *     the earliest failing declared field wins over a later one, a missing
 *     field beats a failing field only when its declaration is earlier, and
 *     an unknown key loses to every declared-field fault (the interp reports
 *     unknowns in a second loop, after all declared fields bound);
 *   - a bind-level fault anywhere in the document still loses to a
 *     decode-level fault LATER in it (the trailing-token case included),
 *     because the interp decodes everything first. A deferred failure
 *     therefore rewinds and re-scans its own value before it is accepted, so
 *     a later byte can still take precedence.
 *
 * BOUNDS. The input is already capped at the HTTP parse layer
 * (BEL_HTTP_MAX_BODY). The walk adds the decoder's two caps — nesting depth 8
 * (BEL_BODY_MAX_DEPTH) and one array's element count 1024
 * (BEL_BODY_MAX_ARRAY) — and the binder's own record-descent backstop at 64
 * (BEL_BODY_MAX_RECORD_DEPTH, mirroring bindBodyRecord's `depth > 64`). No
 * allocation is unbounded: a decoded string is bounded by its own raw length
 * (escapes never expand: \uXXXX is six bytes into at most three), a list's
 * temp slot array is capped at the element cap, a record's temp value slots
 * at the field cap, and the per-object key/seen bookkeeping is fixed-size
 * stack. Parsed values are constructed on the GC tier (arena NULL) through
 * the ordinary constructors, exactly as the dispatcher's bind_param does;
 * construction transfers each fresh value's payload into the record/list, so
 * the temporaries are freed after the constructor call.
 *
 * RECORDED CORNERS (the accept/refuse set holds; the wire literal is the same
 * 400 either way, and increment 2 renders the bind-level shapes exactly — the
 * corners that remain are operator-log-local, never wire-visible):
 *   - a duplicate UNdeclared key is refused as BEL_BODY_UNKNOWN (its first
 *     occurrence), where the interp's decoder refuses it as a duplicate. This
 *     is structural, not a message tweak: the directed parser refuses an
 *     unknown key inline at its FIRST occurrence, before the repeat exists in
 *     the bytes it has read — reconciling it would mean a full pre-scan
 *     against the schema-directed shape. Documented and pinned as the known
 *     corner; the status (400 BadRequest.json) is identical.
 *   - a schema-free object (only possible under an unknown key's value)
 *     cannot duplicate-check its keys (no table to match), so a duplicate
 *     there is refused as the unknown-key fault instead.
 *   - the MALFORMED details are the directed parser's own phrasing (the
 *     interp's decode messages are encoding/json's); the structural decode
 *     messages (duplicate key, depth, array cap, the empty body) DO match the
 *     adapter decoder's text.
 *
 * This file is platform-neutral C11: libc string/stdlib only, no OS surface,
 * so the emitted serve binary's body path compiles unchanged across the
 * platform matrix. */

#include "belay_rt.h"

#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

/* The longest declared field name the key matcher will consider (keys decode
 * into one fixed buffer; a longer name is a table fault at bind entry). */
#define BEL_BODY_KEY_MAX 256

/* The walk state. `p`/`end` frame the buffered body (already capped at
 * BEL_HTTP_MAX_BODY by the HTTP parse layer); `depth` counts enclosing
 * containers exactly as decodeJSONValue does (the top-level document is
 * depth 0); `recdepth` counts record descents for the binder backstop. */
typedef struct {
    const char *p;
    const char *end;
    int depth;
    int recdepth;
    bel_body_refusal *ref;
} bel_body_ctx;

/* The per-object deferral state: at most one deferred bind-level refusal
 * (the earliest failing declared field) and the first undeclared key's
 * decoded text. The missing-field scan runs at the object's end. */
typedef struct {
    bel_body_refusal fail;
    int fail_idx;      /* its declaration index; -1 when unset */
    char unknown[BEL_BODY_KEY_MAX];
    int have_unknown;
} bel_body_defer;

/* ------------------------------------------------------------------ */
/* Refusal recording                                                   */
/* ------------------------------------------------------------------ */

static void refuse_fill(bel_body_refusal *r, bel_body_fault kind,
                        const char *path, size_t path_len,
                        const char *detail, size_t detail_len) {
    if (r == NULL) {
        return;
    }
    r->kind = kind;
    r->scale = 0; /* only the SCALE site carries a scale */
    if (path_len >= sizeof r->path) {
        path_len = sizeof r->path - 1;
    }
    if (path_len > 0) {
        memcpy(r->path, path, path_len);
    }
    r->path[path_len] = '\0';
    if (detail_len >= sizeof r->detail) {
        detail_len = sizeof r->detail - 1;
    }
    if (detail_len > 0) {
        memcpy(r->detail, detail, detail_len);
    }
    r->detail[detail_len] = '\0';
}

static void refuse_str(bel_body_refusal *r, bel_body_fault kind,
                       const char *path, const char *detail) {
    refuse_fill(r, kind,
                path, path != NULL ? strlen(path) : 0,
                detail, detail != NULL ? strlen(detail) : 0);
}

/* refuse_array_cap records the adapter decoder's array-cap refusal with the
 * cap spelled from the macro, so the message can never lie about the bound
 * (the interp's text: "an array exceeds 1024 elements"). */
static void refuse_array_cap(bel_body_refusal *r) {
    char msg[48];
    static const char pre[] = "an array exceeds ";
    static const char post[] = " elements";
    size_t n = 0;
    size_t i;
    int capnum = BEL_BODY_MAX_ARRAY;
    char digits[12];
    int nd = 0;
    if (r == NULL) {
        return;
    }
    for (i = 0; i < sizeof pre - 1; i++) {
        if (n + 1 < sizeof msg) {
            msg[n++] = pre[i];
        }
    }
    if (capnum == 0) {
        digits[nd++] = '0';
    }
    while (capnum > 0 && nd < (int)sizeof digits) {
        digits[nd++] = (char)('0' + capnum % 10);
        capnum /= 10;
    }
    while (nd > 0) {
        if (n + 1 < sizeof msg) {
            msg[n++] = digits[--nd];
        } else {
            nd--;
        }
    }
    for (i = 0; i < sizeof post - 1; i++) {
        if (n + 1 < sizeof msg) {
            msg[n++] = post[i];
        }
    }
    msg[n] = '\0';
    refuse_fill(r, BEL_BODY_ARRAY, "", 0, msg, n);
}

/* copy_bounded stores src[0..n) into dst (capacity cap), truncating. */
static void copy_bounded(char *dst, size_t cap, const char *src, size_t n) {
    if (cap == 0) {
        return;
    }
    if (n >= cap) {
        n = cap - 1;
    }
    memcpy(dst, src, n);
    dst[n] = '\0';
}

/* is_bind_level reports whether a fault is a BIND-level one — the class a
 * later decode-level fault in the same document still beats (the interp
 * decodes everything before binding starts). */
static int is_bind_level(bel_body_fault k) {
    switch (k) {
    case BEL_BODY_NOT_OBJECT: case BEL_BODY_MISSING: case BEL_BODY_UNKNOWN:
    case BEL_BODY_NULL: case BEL_BODY_TYPE: case BEL_BODY_CLEAN_STRING:
    case BEL_BODY_FRACTION: case BEL_BODY_SCALE:
        return 1;
    default:
        return 0;
    }
}

/* ------------------------------------------------------------------ */
/* The JSON tokenizer (strict RFC 8259, matching encoding/json)        */
/* ------------------------------------------------------------------ */

static void skip_ws(bel_body_ctx *c) {
    while (c->p < c->end &&
           (*c->p == ' ' || *c->p == '\t' || *c->p == '\n' || *c->p == '\r')) {
        c->p++;
    }
}

/* scan_hex4 reads exactly four hex digits. Returns 0 on success. */
static int scan_hex4(bel_body_ctx *c, uint32_t *out) {
    uint32_t v = 0;
    int i;
    if (c->end - c->p < 4) {
        return -1;
    }
    for (i = 0; i < 4; i++) {
        char ch = c->p[i];
        v <<= 4;
        if (ch >= '0' && ch <= '9') {
            v |= (uint32_t)(ch - '0');
        } else if (ch >= 'a' && ch <= 'f') {
            v |= (uint32_t)(ch - 'a' + 10);
        } else if (ch >= 'A' && ch <= 'F') {
            v |= (uint32_t)(ch - 'A' + 10);
        } else {
            return -1;
        }
    }
    c->p += 4;
    *out = v;
    return 0;
}

/* utf8_put encodes one codepoint as UTF-8 into dst[0..3] and returns its
 * length. Unpaired surrogates encode as U+FFFD — encoding/json's decoder
 * does the same, so a bound string is the same bytes the interpreter's
 * StringValue carries. */
static int utf8_put(char *dst, uint32_t cp) {
    if (cp <= 0x7F) {
        dst[0] = (char)cp;
        return 1;
    }
    if (cp <= 0x7FF) {
        dst[0] = (char)(0xC0 | (cp >> 6));
        dst[1] = (char)(0x80 | (cp & 0x3F));
        return 2;
    }
    if (cp >= 0xD800 && cp <= 0xDFFF) {
        cp = 0xFFFD;
    }
    if (cp <= 0xFFFF) {
        dst[0] = (char)(0xE0 | (cp >> 12));
        dst[1] = (char)(0x80 | ((cp >> 6) & 0x3F));
        dst[2] = (char)(0x80 | (cp & 0x3F));
        return 3;
    }
    dst[0] = (char)(0xF0 | (cp >> 18));
    dst[1] = (char)(0x80 | ((cp >> 12) & 0x3F));
    dst[2] = (char)(0x80 | ((cp >> 6) & 0x3F));
    dst[3] = (char)(0x80 | (cp & 0x3F));
    return 4;
}

/* scan_string consumes one JSON string starting at the opening quote. On
 * success the quote pair is consumed and *raw_len is the whole raw span
 * (quotes included); *escapes reports whether any backslash appeared.
 * Syntax only: the decode is the caller's. */
static int scan_string(bel_body_ctx *c, size_t *raw_len, int *escapes) {
    const char *start = c->p;
    int esc = 0;
    if (c->p >= c->end || *c->p != '"') {
        return -1;
    }
    c->p++;
    while (c->p < c->end) {
        unsigned char ch = (unsigned char)*c->p;
        if (ch == '"') {
            c->p++;
            *raw_len = (size_t)(c->p - start);
            *escapes = esc;
            return 0;
        }
        if (ch == '\\') {
            esc = 1;
            c->p++;
            if (c->p >= c->end) {
                return -1;
            }
            switch (*c->p) {
            case '"': case '\\': case '/': case 'b': case 'f':
            case 'n': case 'r': case 't':
                c->p++;
                break;
            case 'u': {
                uint32_t cp;
                c->p++;
                if (scan_hex4(c, &cp) != 0) {
                    return -1;
                }
                if (cp >= 0xD800 && cp <= 0xDBFF && c->end - c->p >= 6 &&
                    c->p[0] == '\\' && c->p[1] == 'u') {
                    uint32_t lo;
                    const char *save = c->p;
                    c->p += 2;
                    if (scan_hex4(c, &lo) == 0 && lo >= 0xDC00 &&
                        lo <= 0xDFFF) {
                        /* the surrogate pair is consumed as one unit */
                    } else {
                        /* not a low surrogate: rewind so the second escape
                         * is scanned as its own (encoding/json decodes it
                         * separately, to U+FFFD when unpaired) */
                        c->p = save;
                    }
                }
                break;
            }
            default:
                return -1;
            }
            continue;
        }
        if (ch < 0x20) {
            /* encoding/json refuses raw control characters in strings */
            return -1;
        }
        c->p++;
    }
    return -1;
}

/* decode_string_bounded decodes the raw span raw[0..raw_len) (quotes
 * included) into buf (capacity cap). It writes at most cap-1 bytes (then
 * stops storing) and returns the FULL decoded length, so the caller can
 * detect a key that did not fit — such a key matches no declared name,
 * whose length is capped at the same bound at bind entry. */
static size_t decode_string_bounded(const char *raw, size_t raw_len,
                                    char *buf, size_t cap) {
    const char *p = raw + 1;
    const char *end = raw + raw_len - 1; /* the closing quote */
    size_t n = 0;
    while (p < end) {
        unsigned char ch = (unsigned char)*p;
        char unit[4];
        size_t len;
        size_t k;
        if (ch != '\\') {
            unit[0] = (char)ch;
            len = 1;
            p++;
        } else {
            p++;
            switch (*p) {
            case '"': unit[0] = '"'; p++; len = 1; break;
            case '\\': unit[0] = '\\'; p++; len = 1; break;
            case '/': unit[0] = '/'; p++; len = 1; break;
            case 'b': unit[0] = '\b'; p++; len = 1; break;
            case 'f': unit[0] = '\f'; p++; len = 1; break;
            case 'n': unit[0] = '\n'; p++; len = 1; break;
            case 'r': unit[0] = '\r'; p++; len = 1; break;
            case 't': unit[0] = '\t'; p++; len = 1; break;
            case 'u': {
                uint32_t cp = 0;
                int i;
                p++;
                for (i = 0; i < 4; i++) {
                    char h = p[i];
                    cp <<= 4;
                    if (h >= '0' && h <= '9') {
                        cp |= (uint32_t)(h - '0');
                    } else if (h >= 'a' && h <= 'f') {
                        cp |= (uint32_t)(h - 'a' + 10);
                    } else {
                        cp |= (uint32_t)(h - 'A' + 10);
                    }
                }
                p += 4;
                if (cp >= 0xD800 && cp <= 0xDBFF && end - p >= 6 &&
                    p[0] == '\\' && p[1] == 'u') {
                    uint32_t lo = 0;
                    int ok = 1;
                    for (i = 0; i < 4; i++) {
                        char h = p[2 + i];
                        lo <<= 4;
                        if (h >= '0' && h <= '9') {
                            lo |= (uint32_t)(h - '0');
                        } else if (h >= 'a' && h <= 'f') {
                            lo |= (uint32_t)(h - 'a' + 10);
                        } else if (h >= 'A' && h <= 'F') {
                            lo |= (uint32_t)(h - 'A' + 10);
                        } else {
                            ok = 0;
                            break;
                        }
                    }
                    if (ok && lo >= 0xDC00 && lo <= 0xDFFF) {
                        cp = 0x10000 + ((cp - 0xD800) << 10) + (lo - 0xDC00);
                        p += 6;
                    } else {
                        cp = 0xFFFD; /* the pair is rescanned separately */
                    }
                } else if (cp >= 0xD800 && cp <= 0xDFFF) {
                    cp = 0xFFFD;
                }
                len = (size_t)utf8_put(unit, cp);
                break;
            }
            default:
                /* unreachable: scan_string validated every escape */
                unit[0] = '?';
                p++;
                len = 1;
                break;
            }
        }
        for (k = 0; k < len; k++) {
            if (n + 1 < cap) {
                buf[n] = unit[k];
            }
            n++;
        }
    }
    if (n < cap) {
        buf[n] = '\0';
    } else if (cap > 0) {
        buf[cap - 1] = '\0';
    }
    return n;
}

/* bind_string_value consumes one JSON string and builds the BEL_STRING. The
 * temp buffer is bounded by the raw span (escapes never expand); the
 * constructor copies, so the temporary is freed. */
static int bind_string_value(bel_body_ctx *c, bel_val *out) {
    size_t raw_len = 0;
    int escapes = 0;
    char scratch[192];
    bel_val v;

    if (scan_string(c, &raw_len, &escapes) != 0) {
        return -1;
    }
    if (!escapes && raw_len - 2 < sizeof scratch) {
        memcpy(scratch, c->p - raw_len + 1, raw_len - 2);
        scratch[raw_len - 2] = '\0';
        *out = bel_string(NULL, scratch);
        return 0;
    }
    {
        char *buf = (char *)malloc(raw_len + 1);
        if (buf == NULL) {
            refuse_str(c->ref, BEL_BODY_TABLE, "", "allocation failed");
            return -1;
        }
        if (escapes) {
            decode_string_bounded(c->p - raw_len, raw_len, buf, raw_len + 1);
        } else {
            memcpy(buf, c->p - raw_len + 1, raw_len - 2);
            buf[raw_len - 2] = '\0';
        }
        v = bel_string(NULL, buf);
        free(buf);
        *out = v;
    }
    return 0;
}

/* scan_number consumes one JSON number (strict RFC 8259: no leading zeros,
 * no bare '-', no trailing dot or bare exponent). On success *start frames
 * the raw text — the exact bytes the interpreter keeps (never truncated). */
static int scan_number(bel_body_ctx *c, const char **start, size_t *num_len) {
    const char *s = c->p;
    const char *p = c->p;
    if (p >= c->end) {
        return -1;
    }
    if (*p == '-') {
        p++;
    }
    if (p >= c->end || *p < '0' || *p > '9') {
        return -1;
    }
    if (*p == '0') {
        p++;
    } else {
        while (p < c->end && *p >= '0' && *p <= '9') {
            p++;
        }
    }
    if (p < c->end && *p == '.') {
        p++;
        if (p >= c->end || *p < '0' || *p > '9') {
            return -1;
        }
        while (p < c->end && *p >= '0' && *p <= '9') {
            p++;
        }
    }
    if (p < c->end && (*p == 'e' || *p == 'E')) {
        p++;
        if (p < c->end && (*p == '+' || *p == '-')) {
            p++;
        }
        if (p >= c->end || *p < '0' || *p > '9') {
            return -1;
        }
        while (p < c->end && *p >= '0' && *p <= '9') {
            p++;
        }
    }
    c->p = p;
    *start = s;
    *num_len = (size_t)(p - s);
    return 0;
}

/* parse_int64_raw is strconv.ParseInt(s, 10, 64) over the raw number text:
 * an optional '-', at least one digit, and a 64-bit range check. The scan
 * already proved the grammar, so only the range can refuse (an exponent
 * digit fails the digit walk, exactly as ParseInt refuses "1e2"). */
static int parse_int64_raw(const char *s, size_t n, int64_t *out) {
    uint64_t acc = 0;
    size_t i = 0;
    int neg = 0;
    if (n == 0) {
        return -1;
    }
    if (s[0] == '-') {
        neg = 1;
        i = 1;
    }
    if (i >= n) {
        return -1;
    }
    for (; i < n; i++) {
        unsigned d = (unsigned)(s[i] - '0');
        if (s[i] < '0' || s[i] > '9' || acc > (uint64_t)0x0FFFFFFFFFFFFFFFull) {
            return -1;
        }
        acc = acc * 10 + d;
        if (acc > (neg ? (uint64_t)0x8000000000000000ull
                       : (uint64_t)0x7FFFFFFFFFFFFFFFull)) {
            return -1;
        }
    }
    *out = neg ? (int64_t)(0ull - acc) : (int64_t)acc;
    return 0;
}

static int all_digits(const char *s, size_t n) {
    size_t i;
    for (i = 0; i < n; i++) {
        if (s[i] < '0' || s[i] > '9') {
            return 0;
        }
    }
    return n > 0;
}

/* parse_decimal_raw is interp.parseJSONDecimal over the raw number text:
 * optional sign, integer and optional fraction digits (an exponent digit
 * fails the digit walk), the fraction must fit the declared scale, and the
 * scaled digits must fit a 64-bit signed integer. No float, no truncation,
 * ever. */
static int parse_decimal_raw(const char *s, size_t n, int scale, int64_t *out) {
    size_t i = 0;
    size_t intn;
    size_t fracn = 0;
    const char *intp;
    const char *frac = NULL;
    char digits[80];
    size_t nd = 0;
    int neg = 0;
    int64_t acc = 0;
    size_t k;

    if (scale < 0 || scale > 18) {
        return -1;
    }
    if (n == 0) {
        return -1;
    }
    if (s[0] == '-' || s[0] == '+') {
        neg = (s[0] == '-');
        i = 1;
    }
    if (i >= n) {
        return -1;
    }
    intp = s + i;
    intn = n - i;
    for (k = i; k < n; k++) {
        if (s[k] == '.') {
            intn = k - i;
            frac = s + k + 1;
            fracn = n - (size_t)(frac - s);
            break;
        }
    }
    if (intn == 0 || !all_digits(intp, intn)) {
        return -1;
    }
    if (frac != NULL && !all_digits(frac, fracn)) {
        return -1;
    }
    if (fracn > (size_t)scale) {
        return -1;
    }
    /* digits = intpart ++ frac ++ zeros to the scale, with the sign — the
     * interp's scaled-Int assembly. intn <= 19 and scale <= 18 fit the
     * buffer; a longer integer part overflows a 64-bit value anyway. */
    if (intn + (size_t)scale + 2 > sizeof digits) {
        return -1;
    }
    memcpy(digits + nd, intp, intn);
    nd += intn;
    if (frac != NULL) {
        memcpy(digits + nd, frac, fracn);
        nd += fracn;
    }
    while (nd < intn + (size_t)scale) {
        digits[nd++] = '0';
    }
    digits[nd] = '\0';
    if (neg) {
        int j;
        for (j = (int)nd; j > 0; j--) {
            digits[j] = digits[j - 1];
        }
        digits[0] = '-';
        nd++;
        digits[nd] = '\0';
    }
    for (i = neg ? 1 : 0; i < nd; i++) {
        int64_t d = (int64_t)(digits[i] - '0');
        if (acc > (int64_t)0x0CCCCCCCCCCCCCCCll) {
            return -1;
        }
        acc = acc * 10 + d;
        if (acc < 0) {
            return -1; /* signed overflow */
        }
    }
    *out = neg ? -acc : acc;
    return 0;
}

/* ------------------------------------------------------------------ */
/* Paths                                                               */
/* ------------------------------------------------------------------ */

/* The field path for a refusal: a bare field name for record fields (the
 * interp does NOT prefix nested record paths), `name[i]` for a list
 * element. */
static void path_join(char *dst, size_t cap, const char *part) {
    size_t pl = part != NULL ? strlen(part) : 0;
    size_t n = 0;
    if (pl >= cap) {
        pl = cap - 1;
    }
    memcpy(dst, part, pl);
    n = pl;
    dst[n] = '\0';
}

static void path_elem(char *dst, size_t cap, const char *base, long i) {
    size_t n = 0;
    char tail[24];
    size_t tl = 0;
    long v = i;
    size_t bl = strlen(base);
    tail[tl++] = '[';
    if (v < 0) {
        tail[tl++] = '-';
        v = -v;
    }
    {
        char tmp[20];
        size_t tn = 0;
        if (v == 0) {
            tmp[tn++] = '0';
        }
        while (v > 0) {
            tmp[tn++] = (char)('0' + (v % 10));
            v /= 10;
        }
        while (tn > 0) {
            tail[tl++] = tmp[--tn];
        }
    }
    tail[tl++] = ']';
    tail[tl] = '\0';
    if (bl > cap - 1) {
        bl = cap - 1;
    }
    memcpy(dst, base, bl);
    n = bl;
    dst[n] = '\0';
    if (n + tl < cap) {
        memcpy(dst + n, tail, tl + 1);
    }
}

/* ------------------------------------------------------------------ */
/* The schema walk                                                     */
/* ------------------------------------------------------------------ */

static int bind_value(bel_body_ctx *c, const bel_body_type *t,
                      const char *path, bel_val *out);
static int skip_value(bel_body_ctx *c);

/* entry_depth refuses a new container past the nesting cap, exactly as
 * decodeJSONValue does (a container is entered at depth+1; the top-level
 * document is depth 0). `kind_word` names the container — "object" or
 * "array" — so the refusal's detail matches the adapter decoder's message
 * ("object nesting exceeds 8" / "array nesting exceeds 8"). */
static int entry_depth(bel_body_ctx *c, const char *kind_word) {
    if (c->depth + 1 > BEL_BODY_MAX_DEPTH) {
        char msg[40];
        size_t n = 0;
        size_t i;
        static const char tail[] = " nesting exceeds ";
        for (i = 0; kind_word[i] != '\0'; i++) {
            if (n + 1 < sizeof msg) {
                msg[n++] = kind_word[i];
            }
        }
        for (i = 0; i < sizeof tail - 1; i++) {
            if (n + 1 < sizeof msg) {
                msg[n++] = tail[i];
            }
        }
        if (n + 1 < sizeof msg) {
            msg[n++] = (char)('0' + BEL_BODY_MAX_DEPTH);
        }
        msg[n] = '\0';
        refuse_fill(c->ref, BEL_BODY_DEPTH, "", 0, msg, n);
        return -1;
    }
    c->depth++;
    return 0;
}

/* bind_object binds one JSON object against one schema table. */
static int bind_object(bel_body_ctx *c, const bel_body_schema *s,
                       const char *path, bel_val *out) {
    bel_body_defer d;
    unsigned char seen[(BEL_BODY_MAX_FIELDS + 7) / 8];
    const char *names[BEL_BODY_MAX_FIELDS];
    bel_val *vals = NULL;
    bel_val v;
    int i;
    int nfields;

    if (s == NULL || s->nfields < 0 || s->nfields > BEL_BODY_MAX_FIELDS ||
        (s->nfields > 0 && s->fields == NULL)) {
        refuse_str(c->ref, BEL_BODY_TABLE, path,
                   "the schema table is malformed");
        return -1;
    }
    nfields = s->nfields;
    if (nfields > 0) {
        vals = (bel_val *)malloc((size_t)nfields * sizeof *vals);
        if (vals == NULL) {
            refuse_str(c->ref, BEL_BODY_TABLE, path,
                       "allocation failed");
            return -1;
        }
        memset(vals, 0, (size_t)nfields * sizeof *vals);
    }
    if (entry_depth(c, "object") != 0) {
        free(vals);
        return -1;
    }
    memset(&d, 0, sizeof d);
    d.fail_idx = -1;
    memset(seen, 0, sizeof seen);

    skip_ws(c);
    if (c->p >= c->end || *c->p != '{') {
        /* interp.bindBodyRecord: "must be a JSON object" — the message drops
         * the field path, so the refusal carries none either. */
        refuse_str(c->ref, BEL_BODY_NOT_OBJECT, "", "must be a JSON object");
        free(vals);
        return -1;
    }
    c->p++;
    skip_ws(c);
    if (c->p < c->end && *c->p == '}') {
        c->p++;
        c->depth--;
        goto resolve;
    }
    for (;;) {
        size_t raw_len = 0;
        int escapes = 0;
        char kbuf[BEL_BODY_KEY_MAX];
        size_t klen;
        int idx = -1;
        const char *vstart;
        int saved_depth;
        int saved_rec;

        if (c->p >= c->end || *c->p != '"') {
            refuse_str(c->ref, BEL_BODY_MALFORMED, "",
                       "an object key is not a string");
            free(vals);
            return -1;
        }
        if (scan_string(c, &raw_len, &escapes) != 0) {
            refuse_str(c->ref, BEL_BODY_MALFORMED, "", "malformed object key");
            free(vals);
            return -1;
        }
        klen = decode_string_bounded(c->p - raw_len, raw_len, kbuf,
                                     sizeof kbuf);
        /* A key at or past the key bound matches nothing: every declared
         * name is validated below the same bound. */
        if (klen < BEL_BODY_KEY_MAX) {
            for (i = 0; i < nfields; i++) {
                if (s->fields[i].name == NULL ||
                    strlen(s->fields[i].name) >= BEL_BODY_KEY_MAX) {
                    refuse_str(c->ref, BEL_BODY_TABLE, path,
                               "the schema table is malformed");
                    free(vals);
                    return -1;
                }
                if (strcmp(kbuf, s->fields[i].name) == 0) {
                    idx = i;
                    break;
                }
            }
        } else {
            for (i = 0; i < nfields; i++) {
                if (s->fields[i].name == NULL ||
                    strlen(s->fields[i].name) >= BEL_BODY_KEY_MAX) {
                    refuse_str(c->ref, BEL_BODY_TABLE, path,
                               "the schema table is malformed");
                    free(vals);
                    return -1;
                }
            }
        }
        if (idx < 0 && !d.have_unknown) {
            copy_bounded(d.unknown, sizeof d.unknown, kbuf, klen);
            d.have_unknown = 1;
        }
        if (idx >= 0 && (seen[idx >> 3] & (unsigned char)(1u << (idx & 7)))) {
            /* decode-level: a duplicate declared key fires immediately, as
             * the adapter decoder's duplicate refusal does. The decoded key
             * IS the declared field name, so the evidence is its text. */
            refuse_str(c->ref, BEL_BODY_DUP, path, s->fields[idx].name);
            free(vals);
            return -1;
        }
        if (idx >= 0) {
            seen[idx >> 3] |= (unsigned char)(1u << (idx & 7));
        }

        skip_ws(c);
        if (c->p >= c->end || *c->p != ':') {
            refuse_str(c->ref, BEL_BODY_MALFORMED, "",
                       "an object member has no ':'");
            free(vals);
            return -1;
        }
        c->p++;
        skip_ws(c);

        if (idx < 0) {
            /* The value under an unknown key is still parsed (the document
             * must be well-formed JSON within the caps, exactly as the
             * adapter decoder refuses before binding), but binds nothing. */
            if (skip_value(c) != 0) {
                free(vals);
                return -1;
            }
        } else {
            const bel_body_field *f = &s->fields[idx];
            char fpath[256];
            int rc;
            if (f->type == NULL) {
                refuse_str(c->ref, BEL_BODY_TABLE, path,
                           "the schema table is malformed");
                free(vals);
                return -1;
            }
            path_join(fpath, sizeof fpath, f->name);
            saved_depth = c->depth;
            saved_rec = c->recdepth;
            vstart = c->p;
            rc = bind_value(c, f->type, fpath, &v);
            if (rc != 0) {
                if (!is_bind_level(c->ref->kind)) {
                    /* a decode-level fault already fired */
                    free(vals);
                    return -1;
                }
                /* Rewind and re-scan the value: a decode-level fault later
                 * in it (or later in the document) still beats this bind
                 * fault, exactly as the interp's decode-first order says. */
                c->p = vstart;
                c->depth = saved_depth;
                c->recdepth = saved_rec;
                if (skip_value(c) != 0) {
                    free(vals);
                    return -1;
                }
                if (d.fail_idx < 0 || idx < d.fail_idx) {
                    d.fail = *c->ref;
                    d.fail_idx = idx;
                }
            } else {
                vals[idx] = v;
            }
        }

        skip_ws(c);
        if (c->p < c->end && *c->p == ',') {
            c->p++;
            skip_ws(c);
            continue;
        }
        if (c->p < c->end && *c->p == '}') {
            c->p++;
            break;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "unterminated object");
        free(vals);
        return -1;
    }
    c->depth--;

resolve:
    /* The interp's order: the earliest failing declared field, then the
     * first missing declared field, then the first unknown key — with the
     * missing/failed precedence by declaration index. */
    {
        int first_missing = -1;
        for (i = 0; i < nfields; i++) {
            if (!(seen[i >> 3] & (unsigned char)(1u << (i & 7)))) {
                first_missing = i;
                break;
            }
        }
        if (d.fail_idx >= 0 &&
            (first_missing < 0 || d.fail_idx < first_missing)) {
            *c->ref = d.fail;
            free(vals);
            return -1;
        }
        if (first_missing >= 0) {
            refuse_str(c->ref, BEL_BODY_MISSING, s->fields[first_missing].name,
                       "is required; the JSON object is missing it");
            free(vals);
            return -1;
        }
    }
    if (d.have_unknown) {
        refuse_str(c->ref, BEL_BODY_UNKNOWN, d.unknown,
                   "is not a declared body field");
        free(vals);
        return -1;
    }
    {
        bel_val rec;
        const char *tname = s->name != NULL ? s->name : "";
        if (nfields > 0) {
            for (i = 0; i < nfields; i++) {
                names[i] = s->fields[i].name;
            }
            rec = bel_record(NULL, tname, names, vals, nfields);
        } else {
            rec = bel_record(NULL, tname, NULL, NULL, 0);
        }
        free(vals);
        *out = rec;
    }
    return 0;
}

static int bind_array(bel_body_ctx *c, const bel_body_type *t,
                      const char *path, bel_val *out) {
    bel_val *items = NULL;
    long nitems = 0;
    long cap = 0;
    bel_val v;

    if (t->elem == NULL) {
        refuse_str(c->ref, BEL_BODY_TABLE, path,
                   "the schema table is malformed");
        return -1;
    }
    skip_ws(c);
    if (c->p >= c->end || *c->p != '[') {
        refuse_str(c->ref, BEL_BODY_TYPE, path, "must be a JSON array");
        return -1;
    }
    if (entry_depth(c, "array") != 0) {
        return -1;
    }
    c->p++;
    skip_ws(c);
    if (c->p < c->end && *c->p == ']') {
        c->p++;
        c->depth--;
        *out = bel_list(NULL, NULL, 0);
        return 0;
    }
    for (;;) {
        char epath[256];
        if (nitems >= BEL_BODY_MAX_ARRAY) {
            /* decode-level: the adapter decoder's array-cap refusal */
            refuse_array_cap(c->ref);
            free(items);
            return -1;
        }
        if (nitems >= cap) {
            long ncap = cap > 0 ? cap * 2 : 8;
            bel_val *grown;
            if (ncap > BEL_BODY_MAX_ARRAY) {
                ncap = BEL_BODY_MAX_ARRAY;
            }
            grown = (bel_val *)realloc(items, (size_t)ncap * sizeof *grown);
            if (grown == NULL) {
                refuse_str(c->ref, BEL_BODY_TABLE, "",
                           "allocation failed");
                free(items);
                return -1;
            }
            items = grown;
            cap = ncap;
        }
        path_elem(epath, sizeof epath, path, nitems);
        if (bind_value(c, t->elem, epath, &v) != 0) {
            /* the element's refusal propagates: the list binds as a unit */
            free(items);
            return -1;
        }
        items[nitems++] = v;
        skip_ws(c);
        if (c->p < c->end && *c->p == ',') {
            c->p++;
            skip_ws(c);
            continue;
        }
        if (c->p < c->end && *c->p == ']') {
            c->p++;
            break;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "unterminated array");
        free(items);
        return -1;
    }
    c->depth--;
    {
        bel_val list;
        bel_val *slots = (bel_val *)malloc((size_t)nitems * sizeof *slots);
        long i;
        if (slots == NULL) {
            refuse_str(c->ref, BEL_BODY_TABLE, "", "allocation failed");
            free(items);
            return -1;
        }
        for (i = 0; i < nitems; i++) {
            slots[i] = items[i];
        }
        list = bel_list(NULL, slots, (int)nitems);
        free(slots);
        free(items);
        *out = list;
    }
    return 0;
}

/* bind_value binds one value against one declared type node. `t == NULL` is
 * the unknown-key walk (validated, never bound). */
static int bind_value(bel_body_ctx *c, const bel_body_type *t,
                      const char *path, bel_val *out) {
    if (t == NULL) {
        return skip_value(c);
    }
    skip_ws(c);
    if (c->p < c->end && *c->p == 'n') {
        /* null is refused for every declared type before the tag dispatch —
         * interp.bindBodyValue's null check runs first. */
        if (c->end - c->p >= 4 && memcmp(c->p, "null", 4) == 0) {
            c->p += 4;
            refuse_str(c->ref, BEL_BODY_NULL, path,
                       "may not be null; every declared field is required");
            return -1;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "invalid literal");
        return -1;
    }
    switch (t->tag) {
    case BEL_BODY_STRING:
        if (c->p >= c->end || *c->p != '"') {
            refuse_str(c->ref, BEL_BODY_TYPE, path, "must be a JSON string");
            return -1;
        }
        if (bind_string_value(c, out) != 0) {
            refuse_str(c->ref, BEL_BODY_MALFORMED, "", "malformed string");
            return -1;
        }
        return 0;
    case BEL_BODY_CSTRING:
        /* The checker's clean-String backstop (interp.bindBodyValue refuses
         * before it even looks at the value). The emitter never emits this
         * tag; a hand-built table may. */
        refuse_str(c->ref, BEL_BODY_CLEAN_STRING, path,
                   "is a clean `String`; JSON request strings enter as "
                   "`Tainted<String>`");
        return -1;
    case BEL_BODY_INT: {
        const char *start;
        size_t n;
        int64_t iv;
        if (scan_number(c, &start, &n) != 0) {
            refuse_str(c->ref, BEL_BODY_TYPE, path, "must be a JSON integer");
            return -1;
        }
        if (parse_int64_raw(start, n, &iv) != 0) {
            refuse_fill(c->ref, BEL_BODY_FRACTION, path, strlen(path),
                        start, n);
            return -1;
        }
        *out = bel_int(NULL, iv);
        return 0;
    }
    case BEL_BODY_BOOL:
        if (c->end - c->p >= 4 && memcmp(c->p, "true", 4) == 0) {
            c->p += 4;
            *out = bel_bool(NULL, 1);
            return 0;
        }
        if (c->end - c->p >= 5 && memcmp(c->p, "false", 5) == 0) {
            c->p += 5;
            *out = bel_bool(NULL, 0);
            return 0;
        }
        refuse_str(c->ref, BEL_BODY_TYPE, path, "must be `true` or `false`");
        return -1;
    case BEL_BODY_DECIMAL: {
        const char *start;
        size_t n;
        int64_t dv;
        if (scan_number(c, &start, &n) != 0) {
            refuse_str(c->ref, BEL_BODY_TYPE, path, "must be a JSON number");
            return -1;
        }
        if (parse_decimal_raw(start, n, t->scale, &dv) != 0) {
            refuse_fill(c->ref, BEL_BODY_SCALE, path, strlen(path), start, n);
            /* The interp's message spells `Decimal<scale>`; the refusal
             * carries the declared scale for bel_rt_body_fault_text. */
            if (c->ref != NULL) {
                c->ref->scale = t->scale;
            }
            return -1;
        }
        *out = bel_decimal(NULL, dv, t->scale);
        return 0;
    }
    case BEL_BODY_LIST:
        return bind_array(c, t, path, out);
    case BEL_BODY_RECORD:
        if (t->ref == NULL) {
            refuse_str(c->ref, BEL_BODY_TABLE, path,
                       "the schema table is malformed");
            return -1;
        }
        if (c->recdepth + 1 > BEL_BODY_MAX_RECORD_DEPTH) {
            refuse_str(c->ref, BEL_BODY_DEPTH, "", "nesting is too deep");
            return -1;
        }
        c->recdepth++;
        {
            int rc = bind_object(c, t->ref, path, out);
            c->recdepth--;
            return rc;
        }
    default:
        refuse_str(c->ref, BEL_BODY_TABLE, path,
                   "the schema table is malformed");
        return -1;
    }
}

/* skip_value validates one value's syntax and caps without binding it (the
 * value under an unknown key). Decode-level faults still fire, exactly as
 * the adapter decoder refuses the whole document before any binding. A
 * schema-free nested object (only possible here) cannot duplicate-check its
 * keys — the recorded corner above. */
static int skip_value(bel_body_ctx *c) {
    skip_ws(c);
    if (c->p >= c->end) {
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "the body is empty");
        return -1;
    }
    switch (*c->p) {
    case '"': {
        size_t raw_len;
        int escapes;
        if (scan_string(c, &raw_len, &escapes) != 0) {
            refuse_str(c->ref, BEL_BODY_MALFORMED, "", "malformed string");
            return -1;
        }
        return 0;
    }
    case 't':
        if (c->end - c->p >= 4 && memcmp(c->p, "true", 4) == 0) {
            c->p += 4;
            return 0;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "invalid literal");
        return -1;
    case 'f':
        if (c->end - c->p >= 5 && memcmp(c->p, "false", 5) == 0) {
            c->p += 5;
            return 0;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "invalid literal");
        return -1;
    case 'n':
        if (c->end - c->p >= 4 && memcmp(c->p, "null", 4) == 0) {
            c->p += 4;
            return 0;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "invalid literal");
        return -1;
    case '{': {
        if (entry_depth(c, "object") != 0) {
            return -1;
        }
        c->p++;
        skip_ws(c);
        if (c->p < c->end && *c->p == '}') {
            c->p++;
            c->depth--;
            return 0;
        }
        for (;;) {
            size_t raw_len;
            int escapes;
            if (c->p >= c->end || *c->p != '"') {
                refuse_str(c->ref, BEL_BODY_MALFORMED, "",
                           "an object key is not a string");
                return -1;
            }
            if (scan_string(c, &raw_len, &escapes) != 0) {
                refuse_str(c->ref, BEL_BODY_MALFORMED, "",
                           "malformed object key");
                return -1;
            }
            skip_ws(c);
            if (c->p >= c->end || *c->p != ':') {
                refuse_str(c->ref, BEL_BODY_MALFORMED, "",
                           "an object member has no ':'");
                return -1;
            }
            c->p++;
            if (skip_value(c) != 0) {
                return -1;
            }
            skip_ws(c);
            if (c->p < c->end && *c->p == ',') {
                c->p++;
                skip_ws(c);
                continue;
            }
            if (c->p < c->end && *c->p == '}') {
                c->p++;
                break;
            }
            refuse_str(c->ref, BEL_BODY_MALFORMED, "", "unterminated object");
            return -1;
        }
        c->depth--;
        return 0;
    }
    case '[':
        if (entry_depth(c, "array") != 0) {
            return -1;
        }
        c->p++;
        skip_ws(c);
        if (c->p < c->end && *c->p == ']') {
            c->p++;
            c->depth--;
            return 0;
        }
        {
            long nitems = 0;
            for (;;) {
                if (nitems >= BEL_BODY_MAX_ARRAY) {
                    /* decode-level: the adapter decoder's array-cap refusal
                     * applies to the whole document */
                    refuse_array_cap(c->ref);
                    return -1;
                }
                if (skip_value(c) != 0) {
                    return -1;
                }
                nitems++;
                skip_ws(c);
                if (c->p < c->end && *c->p == ',') {
                    c->p++;
                    skip_ws(c);
                    continue;
                }
                if (c->p < c->end && *c->p == ']') {
                    c->p++;
                    break;
                }
                refuse_str(c->ref, BEL_BODY_MALFORMED, "", "unterminated array");
                return -1;
            }
        }
        c->depth--;
        return 0;
    default: {
        const char *start;
        size_t n;
        if (scan_number(c, &start, &n) == 0) {
            return 0;
        }
        refuse_str(c->ref, BEL_BODY_MALFORMED, "", "an unexpected JSON token");
        return -1;
    }
    }
}

int bel_rt_body_bind(const bel_body_schema *schema, const char *json,
                     size_t len, bel_val *out, bel_body_refusal *refusal) {
    bel_body_ctx c;
    bel_body_refusal r;
    bel_body_refusal *ref = refusal != NULL ? refusal : &r;
    bel_val v;
    int i;

    memset(ref, 0, sizeof *ref);
    if (schema == NULL || out == NULL) {
        refuse_str(ref, BEL_BODY_TABLE, "", "the schema table is malformed");
        return -1;
    }
    for (i = 0; i < schema->nfields; i++) {
        if (schema->fields == NULL || schema->fields[i].name == NULL ||
            strlen(schema->fields[i].name) >= BEL_BODY_KEY_MAX ||
            schema->fields[i].type == NULL) {
            refuse_str(ref, BEL_BODY_TABLE, "",
                       "the schema table is malformed");
            return -1;
        }
    }
    memset(&c, 0, sizeof c);
    c.ref = ref;
    c.p = json != NULL ? json : "";
    c.end = c.p + len;

    skip_ws(&c);
    if (c.p >= c.end) {
        refuse_str(ref, BEL_BODY_MALFORMED, "", "the body is empty");
        return -1;
    }
    if (*c.p != '{') {
        /* The whole document must still be well-formed: the adapter
         * decoder's malformed refusal (a trailing token included) precedes
         * binding, exactly as the interp does. */
        if (skip_value(&c) != 0) {
            return -1;
        }
        skip_ws(&c);
        if (c.p < c.end) {
            refuse_str(ref, BEL_BODY_MALFORMED, "",
                       "trailing token after the JSON value");
            return -1;
        }
        refuse_str(ref, BEL_BODY_NOT_OBJECT, "", "must be a JSON object");
        return -1;
    }
    if (bind_object(&c, schema, "", &v) != 0) {
        /* A bind-level fault at the top level still loses to a decode-level
         * fault later in the document (the trailing token included). */
        skip_ws(&c);
        if (c.p < c.end && is_bind_level(ref->kind)) {
            refuse_str(ref, BEL_BODY_MALFORMED, "",
                       "trailing token after the JSON value");
        }
        return -1;
    }
    skip_ws(&c);
    if (c.p < c.end) {
        refuse_str(ref, BEL_BODY_MALFORMED, "",
                   "trailing token after the JSON value");
        return -1;
    }
    *out = v;
    return 0;
}

/* ------------------------------------------------------------------ */
/* Increment 2: the interpreter's operator-log shapes                  */
/* ------------------------------------------------------------------ */
/* The dispatcher (serve.c) maps one refusal to the coarse 400
 * `BadRequest.json` and, before answering, prints the diagnostic the
 * interpreter prints — the anti-oracle rule: the message is operator-only,
 * never a network body. Two shapes, both read from the reference:
 *
 *   - a DECODE-level fault is the adapter decoder's one-line error text
 *     (`malformed: duplicate object key a`, `depth: object nesting exceeds
 *     8`, `array: an array exceeds 1024 elements`) — the jsonBodyError
 *     `kind + ": " + msg` shape the adapter logs when the decode refuses
 *     the whole document before any binding starts;
 *   - a BIND-level fault is bodyFieldErr's message (`route `POST /claims`
 *     JSON body field `value` must be a JSON integer`) — the run() shape,
 *     because the body is bindRouteArgs's LAST parameter and the fault
 *     resolves inside the run.
 *
 * bel_rt_body_fault_text renders both shapes so the dispatcher has exactly
 * one source of the message; the helpers below are its bounded-append
 * internals (a fixed buffer, a truncating cursor, no allocation). */

static void text_putn(char *buf, size_t cap, size_t *n, const char *s,
                      size_t len) {
    size_t room;
    if (buf == NULL || cap == 0 || s == NULL || *n + 1 >= cap) {
        return;
    }
    room = cap - 1 - *n;
    if (len > room) {
        len = room;
    }
    memcpy(buf + *n, s, len);
    *n += len;
    buf[*n] = '\0';
}

static void text_put(char *buf, size_t cap, size_t *n, const char *s) {
    if (s != NULL) {
        text_putn(buf, cap, n, s, strlen(s));
    }
}

/* text_put_uint renders one small non-negative decimal (the declared
 * Decimal scale: 0..18 by the checker's own bound). */
static void text_put_uint(char *buf, size_t cap, size_t *n, unsigned v) {
    char tmp[12];
    size_t k = 0;
    if (v == 0) {
        tmp[k++] = '0';
    }
    while (v > 0 && k < sizeof tmp) {
        tmp[k++] = (char)('0' + (v % 10));
        v /= 10;
    }
    while (k > 0) {
        text_putn(buf, cap, n, tmp + k - 1, 1);
        k--;
    }
}

/* text_put_quote appends the raw number text exactly as strconv.Quote
 * renders it for the JSON number alphabet the parser refuses: the raw text
 * is printable ASCII in [-+.0-9eE], so the quote pair is the whole story.
 * The control-byte escapes are a defensive tail for a hand-built refusal
 * struct (the walk itself can never produce one); a non-printable byte
 * escapes as \xNN, strconv.Quote's spelling for the non-UTF8 case. */
static void text_put_quote(char *buf, size_t cap, size_t *n, const char *s,
                           size_t len) {
    size_t i;
    static const char hexd[] = "0123456789abcdef";
    text_putn(buf, cap, n, "\"", 1);
    for (i = 0; i < len; i++) {
        unsigned char c = (unsigned char)s[i];
        if (c == '"') {
            text_putn(buf, cap, n, "\\\"", 2);
        } else if (c == '\\') {
            text_putn(buf, cap, n, "\\\\", 2);
        } else if (c == '\n') {
            text_putn(buf, cap, n, "\\n", 2);
        } else if (c == '\r') {
            text_putn(buf, cap, n, "\\r", 2);
        } else if (c == '\t') {
            text_putn(buf, cap, n, "\\t", 2);
        } else if (c < 0x20 || c >= 0x7f) {
            char esc[4];
            esc[0] = '\\';
            esc[1] = 'x';
            esc[2] = hexd[c >> 4];
            esc[3] = hexd[c & 0xf];
            text_putn(buf, cap, n, esc, 4);
        } else {
            text_putn(buf, cap, n, s + i, 1);
        }
    }
    text_putn(buf, cap, n, "\"", 1);
}

int bel_rt_body_fault_is_decode(bel_body_fault kind) {
    switch (kind) {
    case BEL_BODY_MALFORMED:
    case BEL_BODY_DEPTH:
    case BEL_BODY_ARRAY:
    case BEL_BODY_DUP:
    case BEL_BODY_TABLE: /* a hand-built malformed table is refused immediately */
        return 1;
    default:
        return 0;
    }
}

const char *bel_rt_body_fault_text(const bel_body_refusal *refusal,
                                   const char *route_label, char *buf,
                                   size_t cap) {
    size_t n = 0;
    if (buf != NULL && cap > 0) {
        buf[0] = '\0';
    }
    if (refusal == NULL || buf == NULL || cap == 0) {
        return buf;
    }
    if (bel_rt_body_fault_is_decode(refusal->kind)) {
        /* The decode-level one-liner: `kind: msg`, the adapter decoder's
         * own error shape. The structural messages (a duplicate key, the
         * depth and array caps, the empty body) match the adapter decoder's
         * text exactly; the remaining MALFORMED phrasings are the directed
         * parser's own — the recorded operator-log-local corner. */
        switch (refusal->kind) {
        case BEL_BODY_DEPTH:
            text_put(buf, cap, &n, "depth: ");
            break;
        case BEL_BODY_ARRAY:
            text_put(buf, cap, &n, "array: ");
            break;
        case BEL_BODY_DUP:
            text_put(buf, cap, &n, "malformed: duplicate object key ");
            break;
        default:
            text_put(buf, cap, &n, "malformed: ");
            break;
        }
        text_put(buf, cap, &n, refusal->detail);
        return buf;
    }
    /* The bind-level shape is bodyFieldErr's message:
     *   route `LABEL` JSON body <name> <detail>
     * where <name> is `field `path`` for a named field and `the JSON body`
     * for the top-level refusals (the interp's empty-field spelling). */
    text_put(buf, cap, &n, "route `");
    text_put(buf, cap, &n, route_label != NULL ? route_label : "");
    text_put(buf, cap, &n, "` JSON body ");
    if (refusal->path[0] != '\0') {
        text_put(buf, cap, &n, "field `");
        text_put(buf, cap, &n, refusal->path);
        text_put(buf, cap, &n, "` ");
    } else {
        text_put(buf, cap, &n, "the JSON body ");
    }
    switch (refusal->kind) {
    case BEL_BODY_FRACTION:
        text_put(buf, cap, &n, "is not a 64-bit integer: ");
        text_put_quote(buf, cap, &n, refusal->detail, strlen(refusal->detail));
        break;
    case BEL_BODY_SCALE:
        text_put(buf, cap, &n, "does not fit `Decimal<");
        text_put_uint(buf, cap, &n,
                      (unsigned)(refusal->scale < 0 ? 0
                                                    : (unsigned)refusal->scale));
        text_put(buf, cap, &n, ">`: ");
        text_put_quote(buf, cap, &n, refusal->detail, strlen(refusal->detail));
        break;
    default:
        text_put(buf, cap, &n, refusal->detail);
        break;
    }
    return buf;
}
