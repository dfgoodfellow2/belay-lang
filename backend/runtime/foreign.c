/* foreign.c — the Belay C runtime's foreign harness unit (C1-2a-ii).
 *
 * This is the third translation unit. Its reason to exist separately from
 * runtime.c is that the subprocess harness needs process control, pipes, and
 * isolation probes that the value runtime does not, and keeping them in their
 * own unit lets the harness grow without widening runtime.c's includes.
 *
 * The body here is a port of interp/foreign.go and interp/osconfine_linux.go.
 * The β2 identical-harness contract is the point: a foreign call compiled by
 * `belay build` must speak the same protocol, build the same request bytes,
 * apply the same isolation, enforce the same caps, and report the same
 * deterministic failures as `belay run`. Anything that drifts here is a
 * cross-tier parity break, not an implementation detail.
 *
 * The pieces, in the order the call uses them:
 *   1. a self-contained SHA-256, because the interpreter hashes the resolved
 *      binary immediately before exec (the pin-before-exec rule) and the C
 *      tier must do the same without adding a dependency;
 *   2. a Go-compatible JSON request builder (sorted object keys, Go's HTML
 *      escaping, U+2028/U+2029, and invalid UTF-8 -> the U+FFFD replacement
 *      rune), so both tiers put byte-identical requests on stdin;
 *   3. a JSON response parser ({ok,result,error}) that produces bel_val with
 *      the interpreter's shapes: objects -> Rows, arrays -> Lists, numbers
 *      only when they are 64-bit integers;
 *   4. the call: pin check, scratch mkdtemp, minimal env, fork/exec with the
 *      interpreter's argv shape, capped non-blocking reads with a poll
 *      deadline, and the interpreter's timeout/exec diagnostics;
 *   5. the preamble recorder;
 *   6. the Landlock shim. The compiled binary re-execs ITSELF with the hidden
 *      argument "__belay-fs-sandbox" before bel_gym_init; the shim applies the
 *      ruleset to itself and then execs the foreign, so the parent process is
 *      never confined. Increment B's emitted main must dispatch argv[1] to
 *      bel_rt_foreign_sandbox_main BEFORE bel_gym_init, exactly as the C test
 *      harness in backend/foreign_runtime_test.go does.
 */

#define _GNU_SOURCE

#include "belay_rt.h"

#include <ctype.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <signal.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#ifndef O_PATH
#define O_PATH 0x200000
#endif
#ifndef O_CLOEXEC
#define O_CLOEXEC 02000000
#endif

/* The interpreter's budget and caps (interp/foreign.go). */
#define FOREIGN_DEFAULT_TIMEOUT_MS 5000
#define FOREIGN_STDOUT_LIMIT ((size_t)1 << 20) /* 1 MiB */
#define FOREIGN_STDERR_LIMIT ((size_t)64 << 10) /* 64 KiB */
#define FOREIGN_SANDBOX_EXIT_BAD_SETUP 125
#define FOREIGN_SANDBOX_EXIT_BAD_EXEC 126

/* Landlock uapi (include/uapi/linux/landlock.h), mirroring
 * interp/osconfine_linux.go. */
#define LL_ACCESS_EXECUTE (UINT64_C(1) << 0)
#define LL_ACCESS_WRITE_FILE (UINT64_C(1) << 1)
#define LL_ACCESS_READ_FILE (UINT64_C(1) << 2)
#define LL_ACCESS_READ_DIR (UINT64_C(1) << 3)
#define LL_ACCESS_REMOVE_DIR (UINT64_C(1) << 4)
#define LL_ACCESS_REMOVE_FILE (UINT64_C(1) << 5)
#define LL_ACCESS_MAKE_CHAR (UINT64_C(1) << 6)
#define LL_ACCESS_MAKE_DIR (UINT64_C(1) << 7)
#define LL_ACCESS_MAKE_REG (UINT64_C(1) << 8)
#define LL_ACCESS_MAKE_SOCK (UINT64_C(1) << 9)
#define LL_ACCESS_MAKE_FIFO (UINT64_C(1) << 10)
#define LL_ACCESS_MAKE_BLOCK (UINT64_C(1) << 11)
#define LL_ACCESS_MAKE_SYM (UINT64_C(1) << 12)
#define LL_ACCESS_REFER (UINT64_C(1) << 13)   /* ABI 2 */
#define LL_ACCESS_TRUNCATE (UINT64_C(1) << 14) /* ABI 3 */

/* C-P2-1: the network half, Landlock ABI 4 (kernel 6.7+) — the interpreter
 * pins BIND_TCP on the served port (interp/selfconfine_linux.go's net half);
 * the compiled tier mirrors exactly that and nothing more. No CONNECT_TCP:
 * egress stays the shared residual both tiers leave unpinned. */
#define LL_ACCESS_NET_BIND_TCP (UINT64_C(1) << 0) /* ABI 4 */

#define LL_CREATE_RULESET_VERSION 1
#define LL_RULE_PATH_BENEATH 1
#define LL_RULE_NET_PORT 2 /* ABI 4 */
#define LL_RO_FILE (LL_ACCESS_READ_FILE)
#define LL_RO_DIR (LL_ACCESS_READ_FILE | LL_ACCESS_READ_DIR | LL_ACCESS_EXECUTE)

#define PR_SET_NO_NEW_PRIVS 38

/* ------------------------------------------------------------------ */
/* Small allocation helpers                                            */
/* ------------------------------------------------------------------ */

static void *xmalloc(size_t n) {
    void *p = malloc(n == 0 ? 1 : n);
    if (p == NULL) {
        bel_rt_die("E_FOREIGN", "out of memory in the foreign harness");
    }
    return p;
}

static void *xrealloc(void *p, size_t n) {
    void *q = realloc(p, n == 0 ? 1 : n);
    if (q == NULL) {
        bel_rt_die("E_FOREIGN", "out of memory in the foreign harness");
    }
    return q;
}

static void *xcalloc(size_t n, size_t sz) {
    void *p = calloc(n == 0 ? 1 : n, sz == 0 ? 1 : sz);
    if (p == NULL) {
        bel_rt_die("E_FOREIGN", "out of memory in the foreign harness");
    }
    return p;
}

static char *xstrndup(const char *s, size_t n) {
    char *p = xmalloc(n + 1);
    if (n > 0) {
        memcpy(p, s, n);
    }
    p[n] = '\0';
    return p;
}

static char *xstrdup(const char *s) {
    return xstrndup(s == NULL ? "" : s, s == NULL ? 0 : strlen(s));
}

static char *fmt_alloc(const char *fmt, ...) {
    va_list ap;
    va_list cp;
    int n;
    char *out;
    va_start(ap, fmt);
    va_copy(cp, ap);
    n = vsnprintf(NULL, 0, fmt, cp);
    va_end(cp);
    if (n < 0) {
        va_end(ap);
        bel_rt_die("E_FOREIGN", "out of memory in the foreign harness");
    }
    out = xmalloc((size_t)n + 1);
    vsnprintf(out, (size_t)n + 1, fmt, ap);
    va_end(ap);
    return out;
}

/* ------------------------------------------------------------------ */
/* SHA-256 (FIPS 180-4), self-contained                                */
/* ------------------------------------------------------------------ */

typedef struct {
    uint32_t h[8];
    uint64_t total;
    unsigned char block[64];
    size_t used;
} sha256_ctx;

static uint32_t rotr32(uint32_t x, unsigned n) {
    return (x >> n) | (x << (32 - n));
}

static void sha256_init(sha256_ctx *c) {
    c->h[0] = UINT32_C(0x6a09e667);
    c->h[1] = UINT32_C(0xbb67ae85);
    c->h[2] = UINT32_C(0x3c6ef372);
    c->h[3] = UINT32_C(0xa54ff53a);
    c->h[4] = UINT32_C(0x510e527f);
    c->h[5] = UINT32_C(0x9b05688c);
    c->h[6] = UINT32_C(0x1f83d9ab);
    c->h[7] = UINT32_C(0x5be0cd19);
    c->total = 0;
    c->used = 0;
}

static void sha256_block(sha256_ctx *c, const unsigned char *p) {
    static const uint32_t k[64] = {
        UINT32_C(0x428a2f98), UINT32_C(0x71374491), UINT32_C(0xb5c0fbcf),
        UINT32_C(0xe9b5dba5), UINT32_C(0x3956c25b), UINT32_C(0x59f111f1),
        UINT32_C(0x923f82a4), UINT32_C(0xab1c5ed5), UINT32_C(0xd807aa98),
        UINT32_C(0x12835b01), UINT32_C(0x243185be), UINT32_C(0x550c7dc3),
        UINT32_C(0x72be5d74), UINT32_C(0x80deb1fe), UINT32_C(0x9bdc06a7),
        UINT32_C(0xc19bf174), UINT32_C(0xe49b69c1), UINT32_C(0xefbe4786),
        UINT32_C(0x0fc19dc6), UINT32_C(0x240ca1cc), UINT32_C(0x2de92c6f),
        UINT32_C(0x4a7484aa), UINT32_C(0x5cb0a9dc), UINT32_C(0x76f988da),
        UINT32_C(0x983e5152), UINT32_C(0xa831c66d), UINT32_C(0xb00327c8),
        UINT32_C(0xbf597fc7), UINT32_C(0xc6e00bf3), UINT32_C(0xd5a79147),
        UINT32_C(0x06ca6351), UINT32_C(0x14292967), UINT32_C(0x27b70a85),
        UINT32_C(0x2e1b2138), UINT32_C(0x4d2c6dfc), UINT32_C(0x53380d13),
        UINT32_C(0x650a7354), UINT32_C(0x766a0abb), UINT32_C(0x81c2c92e),
        UINT32_C(0x92722c85), UINT32_C(0xa2bfe8a1), UINT32_C(0xa81a664b),
        UINT32_C(0xc24b8b70), UINT32_C(0xc76c51a3), UINT32_C(0xd192e819),
        UINT32_C(0xd6990624), UINT32_C(0xf40e3585), UINT32_C(0x106aa070),
        UINT32_C(0x19a4c116), UINT32_C(0x1e376c08), UINT32_C(0x2748774c),
        UINT32_C(0x34b0bcb5), UINT32_C(0x391c0cb3), UINT32_C(0x4ed8aa4a),
        UINT32_C(0x5b9cca4f), UINT32_C(0x682e6ff3), UINT32_C(0x748f82ee),
        UINT32_C(0x78a5636f), UINT32_C(0x84c87814), UINT32_C(0x8cc70208),
        UINT32_C(0x90befffa), UINT32_C(0xa4506ceb), UINT32_C(0xbef9a3f7),
        UINT32_C(0xc67178f2),
    };
    uint32_t w[64];
    uint32_t a, b, cc, d, e, f, g, h;
    int i;
    for (i = 0; i < 16; i++) {
        w[i] = ((uint32_t)p[i * 4] << 24) | ((uint32_t)p[i * 4 + 1] << 16) |
               ((uint32_t)p[i * 4 + 2] << 8) | (uint32_t)p[i * 4 + 3];
    }
    for (i = 16; i < 64; i++) {
        uint32_t s0 = rotr32(w[i - 15], 7) ^ rotr32(w[i - 15], 18) ^
                      (w[i - 15] >> 3);
        uint32_t s1 = rotr32(w[i - 2], 17) ^ rotr32(w[i - 2], 19) ^
                      (w[i - 2] >> 10);
        w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    a = c->h[0];
    b = c->h[1];
    cc = c->h[2];
    d = c->h[3];
    e = c->h[4];
    f = c->h[5];
    g = c->h[6];
    h = c->h[7];
    for (i = 0; i < 64; i++) {
        uint32_t S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
        uint32_t ch = (e & f) ^ ((~e) & g);
        uint32_t t1 = h + S1 + ch + k[i] + w[i];
        uint32_t S0 = rotr32(a, 2) ^ rotr32(a, 13) ^ rotr32(a, 22);
        uint32_t maj = (a & b) ^ (a & cc) ^ (b & cc);
        uint32_t t2 = S0 + maj;
        h = g;
        g = f;
        f = e;
        e = d + t1;
        d = cc;
        cc = b;
        b = a;
        a = t1 + t2;
    }
    c->h[0] += a;
    c->h[1] += b;
    c->h[2] += cc;
    c->h[3] += d;
    c->h[4] += e;
    c->h[5] += f;
    c->h[6] += g;
    c->h[7] += h;
}

static void sha256_update(sha256_ctx *c, const void *data, size_t n) {
    const unsigned char *p = (const unsigned char *)data;
    c->total += (uint64_t)n;
    while (n > 0) {
        size_t room = 64 - c->used;
        size_t take = n < room ? n : room;
        memcpy(c->block + c->used, p, take);
        c->used += take;
        p += take;
        n -= take;
        if (c->used == 64) {
            sha256_block(c, c->block);
            c->used = 0;
        }
    }
}

static void sha256_final(sha256_ctx *c, unsigned char out[32]) {
    uint64_t bits = c->total * UINT64_C(8);
    unsigned char pad[72];
    size_t padlen;
    size_t i;
    pad[0] = 0x80;
    padlen = (c->used < 56) ? (56 - c->used) : (120 - c->used);
    memset(pad + 1, 0, padlen - 1);
    sha256_update(c, pad, padlen);
    for (i = 0; i < 8; i++) {
        pad[i] = (unsigned char)(bits >> (56 - i * 8));
    }
    sha256_update(c, pad, 8);
    for (i = 0; i < 8; i++) {
        out[i * 4] = (unsigned char)(c->h[i] >> 24);
        out[i * 4 + 1] = (unsigned char)(c->h[i] >> 16);
        out[i * 4 + 2] = (unsigned char)(c->h[i] >> 8);
        out[i * 4 + 3] = (unsigned char)(c->h[i]);
    }
}

static char *sha256_hex(const unsigned char digest[32]) {
    static const char hex[] = "0123456789abcdef";
    char *out = xmalloc(65);
    int i;
    for (i = 0; i < 32; i++) {
        out[i * 2] = hex[digest[i] >> 4];
        out[i * 2 + 1] = hex[digest[i] & 0x0f];
    }
    out[64] = '\0';
    return out;
}

/* Public pin primitives. The call uses the file variant; the runtime tests use
 * the buffer variant for the FIPS known vectors. */
char *bel_rt_foreign_sha256_hex(const void *data, size_t n) {
    sha256_ctx c;
    unsigned char digest[32];
    sha256_init(&c);
    sha256_update(&c, data == NULL ? "" : data, n);
    sha256_final(&c, digest);
    return sha256_hex(digest);
}

char *bel_rt_foreign_sha256_file(const char *path) {
    FILE *f;
    sha256_ctx c;
    unsigned char buf[65536];
    unsigned char digest[32];
    size_t n;
    if (path == NULL) {
        return NULL;
    }
    f = fopen(path, "rb");
    if (f == NULL) {
        return NULL;
    }
    sha256_init(&c);
    while ((n = fread(buf, 1, sizeof buf, f)) > 0) {
        sha256_update(&c, buf, n);
    }
    if (ferror(f)) {
        fclose(f);
        return NULL;
    }
    fclose(f);
    sha256_final(&c, digest);
    return sha256_hex(digest);
}

/* ------------------------------------------------------------------ */
/* Growable byte buffer                                                */
/* ------------------------------------------------------------------ */

typedef struct {
    char *p;
    size_t len;
    size_t cap;
} sbuf;

static void sbuf_init(sbuf *b) {
    b->p = NULL;
    b->len = 0;
    b->cap = 0;
}

static void sbuf_reserve(sbuf *b, size_t need) {
    size_t want = b->len + need + 1;
    size_t cap;
    if (want <= b->cap) {
        return;
    }
    cap = b->cap == 0 ? 256 : b->cap;
    while (cap < want) {
        cap *= 2;
    }
    b->p = xrealloc(b->p, cap);
    b->cap = cap;
}

static void sbuf_putc(sbuf *b, char c) {
    sbuf_reserve(b, 1);
    b->p[b->len++] = c;
    b->p[b->len] = '\0';
}

static void sbuf_putn(sbuf *b, const char *s, size_t n) {
    sbuf_reserve(b, n);
    if (n > 0) {
        memcpy(b->p + b->len, s, n);
    }
    b->len += n;
    b->p[b->len] = '\0';
}

static void sbuf_put(sbuf *b, const char *s) { sbuf_putn(b, s, strlen(s)); }

static void sbuf_putf(sbuf *b, const char *fmt, ...) {
    va_list ap;
    va_list cp;
    int n;
    va_start(ap, fmt);
    va_copy(cp, ap);
    n = vsnprintf(NULL, 0, fmt, cp);
    va_end(cp);
    if (n < 0) {
        va_end(ap);
        bel_rt_die("E_FOREIGN", "out of memory building a foreign request");
    }
    sbuf_reserve(b, (size_t)n);
    vsnprintf(b->p + b->len, (size_t)n + 1, fmt, ap);
    b->len += (size_t)n;
    va_end(ap);
}

static char *sbuf_take(sbuf *b) {
    if (b->p == NULL) {
        b->p = xmalloc(1);
        b->p[0] = '\0';
    }
    return b->p;
}

static void sbuf_put_utf8(sbuf *b, uint32_t cp) {
    if (cp < 0x80) {
        sbuf_putc(b, (char)cp);
    } else if (cp < 0x800) {
        sbuf_putc(b, (char)(0xc0 | (cp >> 6)));
        sbuf_putc(b, (char)(0x80 | (cp & 0x3f)));
    } else if (cp < 0x10000) {
        sbuf_putc(b, (char)(0xe0 | (cp >> 12)));
        sbuf_putc(b, (char)(0x80 | ((cp >> 6) & 0x3f)));
        sbuf_putc(b, (char)(0x80 | (cp & 0x3f)));
    } else {
        sbuf_putc(b, (char)(0xf0 | (cp >> 18)));
        sbuf_putc(b, (char)(0x80 | ((cp >> 12) & 0x3f)));
        sbuf_putc(b, (char)(0x80 | ((cp >> 6) & 0x3f)));
        sbuf_putc(b, (char)(0x80 | (cp & 0x3f)));
    }
}

/* ------------------------------------------------------------------ */
/* Go-compatible JSON string escaping                                  */
/* ------------------------------------------------------------------ */

/* Decode one UTF-8 sequence. Returns the code point and stores its byte length
 * in *len; returns 0xFFFFFFFF for an invalid sequence with *len = 1, matching
 * Go's utf8.DecodeRuneInString -> RuneError/size 1 path. */
static uint32_t utf8_decode_one(const unsigned char *p, int *len) {
    unsigned char c = p[0];
    if (c < 0x80) {
        *len = 1;
        return c;
    }
    if (c >= 0xc2 && c <= 0xdf && p[1] != 0 && (p[1] & 0xc0) == 0x80) {
        *len = 2;
        return ((uint32_t)(c & 0x1f) << 6) | (uint32_t)(p[1] & 0x3f);
    }
    if (c >= 0xe0 && c <= 0xef && p[1] != 0 && p[2] != 0 &&
        (p[1] & 0xc0) == 0x80 && (p[2] & 0xc0) == 0x80) {
        uint32_t cp = ((uint32_t)(c & 0x0f) << 12) |
                      ((uint32_t)(p[1] & 0x3f) << 6) |
                      (uint32_t)(p[2] & 0x3f);
        if (cp < 0x800 || (cp >= 0xd800 && cp <= 0xdfff)) {
            *len = 1;
            return UINT32_C(0xFFFFFFFF);
        }
        *len = 3;
        return cp;
    }
    if (c >= 0xf0 && c <= 0xf4 && p[1] != 0 && p[2] != 0 && p[3] != 0 &&
        (p[1] & 0xc0) == 0x80 && (p[2] & 0xc0) == 0x80 &&
        (p[3] & 0xc0) == 0x80) {
        uint32_t cp = ((uint32_t)(c & 0x07) << 18) |
                      ((uint32_t)(p[1] & 0x3f) << 12) |
                      ((uint32_t)(p[2] & 0x3f) << 6) |
                      (uint32_t)(p[3] & 0x3f);
        if (cp < 0x10000 || cp > 0x10ffff) {
            *len = 1;
            return UINT32_C(0xFFFFFFFF);
        }
        *len = 4;
        return cp;
    }
    *len = 1;
    return UINT32_C(0xFFFFFFFF);
}

static void json_write_string(sbuf *b, const char *s) {
    static const char hex[] = "0123456789abcdef";
    const unsigned char *p = (const unsigned char *)(s == NULL ? "" : s);
    sbuf_putc(b, '"');
    while (*p != 0) {
        unsigned char c = *p;
        if (c < 0x80) {
            if (c == '"' || c == '\\') {
                sbuf_putc(b, '\\');
                sbuf_putc(b, (char)c);
            } else if (c == '\b') {
                sbuf_put(b, "\\b");
            } else if (c == '\f') {
                sbuf_put(b, "\\f");
            } else if (c == '\n') {
                sbuf_put(b, "\\n");
            } else if (c == '\r') {
                sbuf_put(b, "\\r");
            } else if (c == '\t') {
                sbuf_put(b, "\\t");
            } else if (c < 0x20 || c == '<' || c == '>' || c == '&') {
                char esc[7];
                esc[0] = '\\';
                esc[1] = 'u';
                esc[2] = '0';
                esc[3] = '0';
                esc[4] = hex[c >> 4];
                esc[5] = hex[c & 0x0f];
                esc[6] = '\0';
                sbuf_put(b, esc);
            } else {
                sbuf_putc(b, (char)c);
            }
            p++;
            continue;
        }
        {
            int n = 0;
            uint32_t cp = utf8_decode_one(p, &n);
            if (cp == UINT32_C(0xFFFFFFFF)) {
                /* Invalid UTF-8 becomes the Unicode replacement rune, exactly
                 * as Go's encoding/json emits it: the UTF-8 bytes EF BF BD,
                 * not the six-character escape spelling. */
                sbuf_put(b, "\xef\xbf\xbd");
                p += 1;
            } else if (cp == 0x2028) {
                sbuf_put(b, "\\u2028");
                p += n;
            } else if (cp == 0x2029) {
                sbuf_put(b, "\\u2029");
                p += n;
            } else {
                sbuf_putn(b, (const char *)p, (size_t)n);
                p += n;
            }
        }
    }
    sbuf_putc(b, '"');
}

/* ------------------------------------------------------------------ */
/* Request builder                                                     */
/* ------------------------------------------------------------------ */

static int bel_field_ptr_cmp(const void *a, const void *b) {
    const bel_field *fa = *(const bel_field *const *)a;
    const bel_field *fb = *(const bel_field *const *)b;
    return strcmp(fa->name, fb->name);
}

static void json_write_value(sbuf *b, bel_val v, int line, int col);

static void json_write_row(sbuf *b, const bel_val *v, int line, int col) {
    bel_field **sorted;
    int i;
    sbuf_putc(b, '{');
    sorted = xcalloc((size_t)v->nfields, sizeof *sorted);
    for (i = 0; i < v->nfields; i++) {
        sorted[i] = &v->fields[i];
    }
    qsort(sorted, (size_t)v->nfields, sizeof *sorted, bel_field_ptr_cmp);
    for (i = 0; i < v->nfields; i++) {
        if (i > 0) {
            sbuf_putc(b, ',');
        }
        json_write_string(b, sorted[i]->name);
        sbuf_putc(b, ':');
        json_write_value(b, *sorted[i]->val, line, col);
    }
    free(sorted);
    sbuf_putc(b, '}');
}

static void json_write_value(sbuf *b, bel_val v, int line, int col) {
    switch (v.tag) {
    case BEL_INT:
        sbuf_putf(b, "%lld", (long long)v.i);
        break;
    case BEL_STRING:
    case BEL_ATOM:
        json_write_string(b, v.s);
        break;
    case BEL_BOOL:
        sbuf_put(b, v.b ? "true" : "false");
        break;
    case BEL_UNIT:
        sbuf_put(b, "null");
        break;
    case BEL_LIST: {
        int i;
        sbuf_putc(b, '[');
        for (i = 0; i < v.nitems; i++) {
            if (i > 0) {
                sbuf_putc(b, ',');
            }
            json_write_value(b, v.items[i], line, col);
        }
        sbuf_putc(b, ']');
        break;
    }
    case BEL_ROW:
        json_write_row(b, &v, line, col);
        break;
    case BEL_FSNODE:
        /* Keys sorted: content, path. */
        sbuf_put(b, "{\"content\":");
        json_write_string(b, v.content);
        sbuf_put(b, ",\"path\":");
        json_write_string(b, v.path);
        sbuf_putc(b, '}');
        break;
    case BEL_AUDIT:
        /* Keys sorted: event, seq. */
        sbuf_put(b, "{\"event\":");
        if (v.evs != NULL && (v.evtag == BEL_STRING || v.evtag == BEL_ATOM)) {
            json_write_string(b, v.evs);
        } else {
            sbuf_put(b, "null");
        }
        sbuf_put(b, ",\"seq\":");
        sbuf_putf(b, "%lld", (long long)v.seq);
        sbuf_putc(b, '}');
        break;
    default:
        bel_rt_die_at("E_FOREIGN", line, col,
                      "foreign argument has no JSON representation "
                      "(capability handles cannot cross the seam)");
        break;
    }
}

char *bel_rt_foreign_request_json(const bel_foreign_decl *d, bel_val *args,
                                  int nargs, int line, int col) {
    sbuf b;
    int want = d == NULL ? 0 : d->nparams;
    int i;
    int *order;
    sbuf_init(&b);
    if (nargs != want) {
        sbuf_take(&b);
        free(b.p);
        bel_rt_die_at("E_FOREIGN", line, col,
                      "foreign argument count does not match the "
                      "declaration's parameter count");
    }
    sbuf_put(&b, "{\"op\":\"call\",\"fn\":");
    json_write_string(&b, d == NULL ? "" : d->name);
    /* Go's `args,omitempty` drops an empty map, so a no-parameter call has no
     * args key at all. That distinction is part of the byte-parity contract. */
    if (want > 0) {
        sbuf_put(&b, ",\"args\":{");
        order = xmalloc((size_t)want * sizeof *order);
        for (i = 0; i < want; i++) {
            order[i] = i;
        }
        /* Go sorts map keys; insertion sort is enough for declaration-sized
         * parameter lists and keeps the comparison byte-exact (strcmp). */
        for (i = 1; i < want; i++) {
            int key = order[i];
            int j = i - 1;
            while (j >= 0 && strcmp(d->params[order[j]], d->params[key]) > 0) {
                order[j + 1] = order[j];
                j--;
            }
            order[j + 1] = key;
        }
        for (i = 0; i < want; i++) {
            if (i > 0) {
                sbuf_putc(&b, ',');
            }
            json_write_string(&b, d->params[order[i]]);
            sbuf_putc(&b, ':');
            json_write_value(&b, args[order[i]], line, col);
        }
        free(order);
        sbuf_putc(&b, '}');
    }
    sbuf_putc(&b, '}');
    return sbuf_take(&b);
}

/* ------------------------------------------------------------------ */
/* JSON response parser                                                */
/* ------------------------------------------------------------------ */

typedef enum {
    J_NULL,
    J_BOOL,
    J_NUM,
    J_STR,
    J_ARR,
    J_OBJ
} jkind;

typedef struct jvalue {
    jkind kind;
    int boolean;
    char *text; /* J_NUM source text or J_STR decoded bytes */
    struct jvalue **items;
    char **keys;
    size_t n;
} jvalue;

typedef struct {
    const char *p;
    const char *end;
    const char *err;
    int depth;
} jparser;

static jvalue *jnew(jkind kind) {
    jvalue *v = xcalloc(1, sizeof *v);
    v->kind = kind;
    return v;
}

static void jfree(jvalue *v) {
    size_t i;
    if (v == NULL) {
        return;
    }
    free(v->text);
    for (i = 0; i < v->n; i++) {
        if (v->keys != NULL) {
            free(v->keys[i]);
        }
        jfree(v->items[i]);
    }
    free(v->items);
    free(v->keys);
    free(v);
}

static void jskip(jparser *js) {
    while (js->p < js->end &&
           (*js->p == ' ' || *js->p == '\t' || *js->p == '\n' ||
            *js->p == '\r')) {
        js->p++;
    }
}

static int jhex(char c) {
    if (c >= '0' && c <= '9') {
        return c - '0';
    }
    if (c >= 'a' && c <= 'f') {
        return c - 'a' + 10;
    }
    if (c >= 'A' && c <= 'F') {
        return c - 'A' + 10;
    }
    return -1;
}

static int jparse_hex4(jparser *js, uint32_t *out) {
    uint32_t cp = 0;
    int i;
    for (i = 0; i < 4; i++) {
        int h;
        if (js->p >= js->end || (h = jhex(*js->p)) < 0) {
            js->err = "invalid \\u escape";
            return 0;
        }
        cp = (cp << 4) | (uint32_t)h;
        js->p++;
    }
    *out = cp;
    return 1;
}

static char *jparse_string_raw(jparser *js) {
    sbuf b;
    if (js->p >= js->end || *js->p != '"') {
        js->err = "expected a string";
        return NULL;
    }
    js->p++;
    sbuf_init(&b);
    while (js->p < js->end && *js->p != '"') {
        unsigned char c = (unsigned char)*js->p;
        if (c < 0x20) {
            js->err = "control character in string";
            free(b.p);
            return NULL;
        }
        if (c != '\\') {
            sbuf_putc(&b, (char)c);
            js->p++;
            continue;
        }
        js->p++;
        if (js->p >= js->end) {
            js->err = "truncated escape";
            free(b.p);
            return NULL;
        }
        switch (*js->p++) {
        case '"':
            sbuf_putc(&b, '"');
            break;
        case '\\':
            sbuf_putc(&b, '\\');
            break;
        case '/':
            sbuf_putc(&b, '/');
            break;
        case 'b':
            sbuf_putc(&b, '\b');
            break;
        case 'f':
            sbuf_putc(&b, '\f');
            break;
        case 'n':
            sbuf_putc(&b, '\n');
            break;
        case 'r':
            sbuf_putc(&b, '\r');
            break;
        case 't':
            sbuf_putc(&b, '\t');
            break;
        case 'u': {
            uint32_t cp;
            if (!jparse_hex4(js, &cp)) {
                free(b.p);
                return NULL;
            }
            if (cp >= 0xd800 && cp <= 0xdbff) {
                uint32_t lo = 0;
                if (js->end - js->p >= 6 && js->p[0] == '\\' &&
                    js->p[1] == 'u') {
                    const char *save = js->p;
                    js->p += 2;
                    if (jparse_hex4(js, &lo) && lo >= 0xdc00 &&
                        lo <= 0xdfff) {
                        cp = 0x10000 + ((cp - 0xd800) << 10) +
                             (lo - 0xdc00);
                    } else {
                        js->p = save;
                        js->err = NULL;
                        cp = 0xfffd;
                    }
                } else {
                    cp = 0xfffd;
                }
            } else if (cp >= 0xdc00 && cp <= 0xdfff) {
                cp = 0xfffd;
            }
            sbuf_put_utf8(&b, cp);
            break;
        }
        default:
            js->err = "unknown escape";
            free(b.p);
            return NULL;
        }
    }
    if (js->p >= js->end || *js->p != '"') {
        js->err = "unterminated string";
        free(b.p);
        return NULL;
    }
    js->p++;
    return sbuf_take(&b);
}

static jvalue *jparse_value(jparser *js);

static jvalue *jparse_object(jparser *js) {
    jvalue *v = jnew(J_OBJ);
    size_t cap = 0;
    js->p++; /* { */
    jskip(js);
    if (js->p < js->end && *js->p == '}') {
        js->p++;
        return v;
    }
    for (;;) {
        char *key;
        jvalue *val;
        jskip(js);
        key = jparse_string_raw(js);
        if (key == NULL) {
            jfree(v);
            return NULL;
        }
        jskip(js);
        if (js->p >= js->end || *js->p != ':') {
            js->err = "expected ':'";
            free(key);
            jfree(v);
            return NULL;
        }
        js->p++;
        val = jparse_value(js);
        if (val == NULL) {
            free(key);
            jfree(v);
            return NULL;
        }
        if (v->n == cap) {
            cap = cap == 0 ? 4 : cap * 2;
            v->items = xrealloc(v->items, cap * sizeof *v->items);
            v->keys = xrealloc(v->keys, cap * sizeof *v->keys);
        }
        v->keys[v->n] = key;
        v->items[v->n] = val;
        v->n++;
        jskip(js);
        if (js->p < js->end && *js->p == ',') {
            js->p++;
            continue;
        }
        if (js->p < js->end && *js->p == '}') {
            js->p++;
            break;
        }
        js->err = "expected ',' or '}'";
        jfree(v);
        return NULL;
    }
    return v;
}

static jvalue *jparse_array(jparser *js) {
    jvalue *v = jnew(J_ARR);
    size_t cap = 0;
    js->p++; /* [ */
    jskip(js);
    if (js->p < js->end && *js->p == ']') {
        js->p++;
        return v;
    }
    for (;;) {
        jvalue *val = jparse_value(js);
        if (val == NULL) {
            jfree(v);
            return NULL;
        }
        if (v->n == cap) {
            cap = cap == 0 ? 4 : cap * 2;
            v->items = xrealloc(v->items, cap * sizeof *v->items);
        }
        v->items[v->n++] = val;
        jskip(js);
        if (js->p < js->end && *js->p == ',') {
            js->p++;
            continue;
        }
        if (js->p < js->end && *js->p == ']') {
            js->p++;
            break;
        }
        js->err = "expected ',' or ']'";
        jfree(v);
        return NULL;
    }
    return v;
}

static jvalue *jparse_number(jparser *js) {
    const char *start = js->p;
    jvalue *v;
    if (js->p < js->end && *js->p == '-') {
        js->p++;
    }
    if (js->p >= js->end) {
        js->err = "truncated number";
        return NULL;
    }
    if (*js->p == '0') {
        js->p++;
    } else if (*js->p >= '1' && *js->p <= '9') {
        while (js->p < js->end && *js->p >= '0' && *js->p <= '9') {
            js->p++;
        }
    } else {
        js->err = "invalid number";
        return NULL;
    }
    if (js->p < js->end && *js->p == '.') {
        js->p++;
        if (js->p >= js->end || *js->p < '0' || *js->p > '9') {
            js->err = "invalid fraction";
            return NULL;
        }
        while (js->p < js->end && *js->p >= '0' && *js->p <= '9') {
            js->p++;
        }
    }
    if (js->p < js->end && (*js->p == 'e' || *js->p == 'E')) {
        js->p++;
        if (js->p < js->end && (*js->p == '+' || *js->p == '-')) {
            js->p++;
        }
        if (js->p >= js->end || *js->p < '0' || *js->p > '9') {
            js->err = "invalid exponent";
            return NULL;
        }
        while (js->p < js->end && *js->p >= '0' && *js->p <= '9') {
            js->p++;
        }
    }
    v = jnew(J_NUM);
    v->text = xstrndup(start, (size_t)(js->p - start));
    return v;
}

static jvalue *jparse_value(jparser *js) {
    jvalue *v;
    jskip(js);
    if (js->p >= js->end) {
        js->err = "unexpected end of input";
        return NULL;
    }
    if (++js->depth > 256) {
        js->err = "nesting too deep";
        js->depth--;
        return NULL;
    }
    switch (*js->p) {
    case '{':
        v = jparse_object(js);
        break;
    case '[':
        v = jparse_array(js);
        break;
    case '"':
        v = jnew(J_STR);
        v->text = jparse_string_raw(js);
        if (v->text == NULL) {
            free(v);
            v = NULL;
        }
        break;
    case 't':
        if (js->end - js->p >= 4 && memcmp(js->p, "true", 4) == 0) {
            js->p += 4;
            v = jnew(J_BOOL);
            v->boolean = 1;
        } else {
            js->err = "invalid literal";
            v = NULL;
        }
        break;
    case 'f':
        if (js->end - js->p >= 5 && memcmp(js->p, "false", 5) == 0) {
            js->p += 5;
            v = jnew(J_BOOL);
            v->boolean = 0;
        } else {
            js->err = "invalid literal";
            v = NULL;
        }
        break;
    case 'n':
        if (js->end - js->p >= 4 && memcmp(js->p, "null", 4) == 0) {
            js->p += 4;
            v = jnew(J_NULL);
        } else {
            js->err = "invalid literal";
            v = NULL;
        }
        break;
    default:
        if (*js->p == '-' || (*js->p >= '0' && *js->p <= '9')) {
            v = jparse_number(js);
        } else {
            js->err = "unexpected character";
            v = NULL;
        }
        break;
    }
    js->depth--;
    return v;
}

/* ------------------------------------------------------------------ */
/* Filesystem and process helpers                                      */
/* ------------------------------------------------------------------ */

static void remove_tree(const char *path) {
    struct stat st;
    if (lstat(path, &st) != 0) {
        return;
    }
    if (S_ISDIR(st.st_mode)) {
        DIR *d = opendir(path);
        if (d != NULL) {
            struct dirent *e;
            while ((e = readdir(d)) != NULL) {
                char *child;
                if (strcmp(e->d_name, ".") == 0 ||
                    strcmp(e->d_name, "..") == 0) {
                    continue;
                }
                child = fmt_alloc("%s/%s", path, e->d_name);
                remove_tree(child);
                free(child);
            }
            closedir(d);
        }
        rmdir(path);
    } else {
        unlink(path);
    }
}

static void foreign_die(const char *scratch, int line, int col,
                        const char *code, const char *fmt, ...) {
    char msg[2048];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(msg, sizeof msg, fmt, ap);
    va_end(ap);
    if (scratch != NULL) {
        remove_tree(scratch);
    }
    bel_rt_die_at(code, line, col, msg);
}

static int foreign_timeout_ms(const bel_foreign_decl *d) {
    if (d != NULL && d->timeout_ms > 0) {
        return d->timeout_ms;
    }
    return FOREIGN_DEFAULT_TIMEOUT_MS;
}

static const char *foreign_timeout_str(const bel_foreign_decl *d) {
    if (d != NULL && d->timeout_str != NULL && d->timeout_str[0] != '\0') {
        return d->timeout_str;
    }
    return "5s";
}

static char *make_scratch(void) {
    const char *base = getenv("TMPDIR");
    char *tmpl;
    if (base == NULL || base[0] == '\0') {
        base = "/tmp";
    }
    tmpl = fmt_alloc("%s/belay-foreign-XXXXXX", base);
    if (mkdtemp(tmpl) == NULL) {
        free(tmpl);
        return NULL;
    }
    return tmpl;
}

static char *look_path(const char *name) {
    const char *path;
    const char *p;
    if (name == NULL || name[0] == '\0') {
        return NULL;
    }
    if (strchr(name, '/') != NULL) {
        struct stat st;
        if (stat(name, &st) == 0 && !S_ISDIR(st.st_mode) &&
            access(name, X_OK) == 0) {
            return xstrdup(name);
        }
        return NULL;
    }
    path = getenv("PATH");
    if (path == NULL) {
        return NULL;
    }
    p = path;
    for (;;) {
        const char *sep = strchr(p, ':');
        size_t n = sep == NULL ? strlen(p) : (size_t)(sep - p);
        char *cand;
        struct stat st;
        /* An empty PATH element means the current directory, exactly as
         * exec.LookPath treats it. */
        if (n == 0) {
            cand = fmt_alloc("./%s", name);
        } else {
            cand = fmt_alloc("%.*s/%s", (int)n, p, name);
        }
        if (stat(cand, &st) == 0 && !S_ISDIR(st.st_mode) &&
            access(cand, X_OK) == 0) {
            return cand;
        }
        free(cand);
        if (sep == NULL) {
            break;
        }
        p = sep + 1;
    }
    return NULL;
}

/* ------------------------------------------------------------------ */
/* Enforcement plan (port of interp.Harness.Enforcement)               */
/* ------------------------------------------------------------------ */

static int unshare_available(void);
static int landlock_available(void);

typedef struct {
    int net_isolated;
    int net_granted;
    int fs_isolated;
    const char *reason;    /* net reason, recorded as a warning */
    const char *fs_reason; /* why filesystem confinement is absent */
} foreign_enforcement;

/* force means bel_rt_foreign_sandbox_dispatch: even a trusted declaration is
 * treated as sandboxed (the caller explicitly asked for confinement). */
static foreign_enforcement enforcement_of(const bel_foreign_decl *d, int force) {
    foreign_enforcement e;
    int trusted = d != NULL && d->trusted && !force;
    int enforce = force || (d != NULL && d->enforce);
    memset(&e, 0, sizeof e);
    if (d == NULL) {
        return e;
    }
    if (trusted) {
        e.net_granted = d->net_bound;
        e.fs_reason = "trusted tier is declared, not enforced";
        return e;
    }
    if (d->net_bound) {
        e.net_granted = 1;
        e.reason = "declared net bounds coarsen to full network in M5a; "
                   "per-endpoint enforcement is future work";
    } else if (!enforce) {
        e.reason = "enforcement disabled (--no-enforce)";
    } else if (!unshare_available()) {
        e.reason = "unshare unavailable; network is not isolated";
    } else {
        e.net_isolated = 1;
    }
    if (!enforce) {
        e.fs_reason = "enforcement disabled (--no-enforce)";
    } else if (!landlock_available()) {
        e.fs_reason = "landlock unavailable";
    } else {
        e.fs_isolated = 1;
    }
    return e;
}

void bel_rt_foreign_preamble(bel_gym *g, const bel_foreign_decl *d, int line,
                             int col) {
    foreign_enforcement e;
    const char *tier;
    const char *net;
    const char *fs;
    int i;
    (void)g;
    (void)line;
    (void)col;
    if (d == NULL) {
        return;
    }
    e = enforcement_of(d, 0);
    tier = d->trusted ? "trusted" : "sandboxed";
    if (e.net_isolated) {
        net = "isolated";
    } else if (e.net_granted) {
        net = "declared (coarsened to allow-all in M5a)";
    } else if (d->trusted) {
        net = "declared";
    } else {
        net = "unrestricted";
    }
    fs = e.fs_isolated ? "landlock (scratch-only)" : "cwd-only";
    printf("harness: foreign %s tier=%s net=%s fs=%s timeout=%s\n",
           d->name == NULL ? "" : d->name, tier, net, fs,
           foreign_timeout_str(d));
    /* The fallback is loud on purpose, exactly as interp.Harness.Records. */
    if (!d->trusted && d->enforce && !e.fs_isolated) {
        printf("harness: fs confinement: cwd-only (landlock unavailable)\n");
    }
    for (i = 0; i < d->nbounds; i++) {
        printf("harness: bound %s: %s\n", d->name == NULL ? "" : d->name,
               d->bounds[i]);
    }
    for (i = 0; i < d->nrisks; i++) {
        printf("harness: accepted_risk %s: %s\n",
               d->name == NULL ? "" : d->name, d->risks[i]);
    }
    if (e.reason != NULL) {
        printf("harness: warning %s: %s\n", d->name == NULL ? "" : d->name,
               e.reason);
    }
    /* Names are recorded; values never are. Go sorts the names, so the C tier
     * sorts its copy too and the preamble stays byte-identical. */
    if (d->trusted && d->nenv > 0) {
        const char **names = xmalloc((size_t)d->nenv * sizeof *names);
        for (i = 0; i < d->nenv; i++) {
            names[i] = d->env_names[i];
        }
        for (i = 1; i < d->nenv; i++) {
            const char *key = names[i];
            int j = i - 1;
            while (j >= 0 && strcmp(names[j], key) > 0) {
                names[j + 1] = names[j];
                j--;
            }
            names[j + 1] = key;
        }
        printf("harness: env %s: ", d->name == NULL ? "" : d->name);
        for (i = 0; i < d->nenv; i++) {
            printf("%s%s", i == 0 ? "" : ", ", names[i]);
        }
        printf(" (values not recorded)\n");
        free(names);
    }
    /* M37: the declaration hash pins text; the binary pin names the executable
     * this run is actually about to run. A declaration-only grant is legal but
     * the preamble says so loudly. */
    if (d->trusted) {
        if (d->binary_sha256 != NULL && d->binary_sha256[0] != '\0') {
            printf("harness: %s binary pinned sha256=%s\n",
                   d->name == NULL ? "" : d->name, d->binary_sha256);
        } else {
            printf("harness: %s binary not pinned (declaration-only grant)\n",
                   d->name == NULL ? "" : d->name);
        }
    }
    fflush(stdout);
}

/* ------------------------------------------------------------------ */
/* Response decoding                                                   */
/* ------------------------------------------------------------------ */

static bel_val jto_val(jvalue *j, const char *name, int line, int col,
                       const char *scratch) {
    switch (j->kind) {
    case J_NULL:
        return bel_unit(NULL);
    case J_BOOL:
        return bel_bool(NULL, j->boolean);
    case J_STR:
        return bel_string(NULL, j->text == NULL ? "" : j->text);
    case J_NUM: {
        char *end = NULL;
        long long n;
        errno = 0;
        n = strtoll(j->text, &end, 10);
        if (errno == ERANGE || end == j->text || (end != NULL && *end != '\0')) {
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: decode result: number %s is not "
                        "a 64-bit integer (bodies have Int only)",
                        name == NULL ? "" : name, j->text);
        }
        return bel_int(NULL, (int64_t)n);
    }
    case J_ARR: {
        size_t i;
        bel_val *items = j->n == 0 ? NULL : xcalloc(j->n, sizeof *items);
        bel_val out;
        for (i = 0; i < j->n; i++) {
            items[i] = jto_val(j->items[i], name, line, col, scratch);
        }
        out = bel_list(NULL, items, (int)j->n);
        free(items);
        return out;
    }
    case J_OBJ: {
        size_t i;
        bel_field *fields = xcalloc(j->n == 0 ? 1 : j->n, sizeof *fields);
        int nf = 0;
        bel_val out;
        for (i = 0; i < j->n; i++) {
            bel_val child = jto_val(j->items[i], name, line, col, scratch);
            int found = -1;
            int k;
            for (k = 0; k < nf; k++) {
                if (strcmp(fields[k].name, j->keys[i]) == 0) {
                    found = k;
                    break;
                }
            }
            if (found >= 0) {
                /* Go decodes into a map: a duplicate key keeps the last value.
                 * Field-append semantics with replacement reproduces that. */
                *fields[found].val = child;
            } else {
                fields[nf].name = xstrdup(j->keys[i]);
                fields[nf].val = xmalloc(sizeof *fields[nf].val);
                *fields[nf].val = child;
                nf++;
            }
        }
        memset(&out, 0, sizeof out);
        out.tag = BEL_ROW;
        out.fields = fields;
        out.nfields = nf;
        return out;
    }
    default:
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: decode result: unsupported JSON value",
                    name == NULL ? "" : name);
        break;
    }
    return bel_unit(NULL);
}

static bel_val decode_response_impl(const char *json, const char *name,
                                    int line, int col, const char *scratch) {
    jparser js;
    jvalue *root;
    jvalue *result = NULL;
    const char *errmsg = NULL;
    int ok = 0;
    int has_result = 0;
    size_t i;

    js.p = json == NULL ? "" : json;
    js.end = js.p + strlen(js.p);
    js.err = NULL;
    js.depth = 0;
    root = jparse_value(&js);
    if (root == NULL) {
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: protocol violation: %s: %.200s",
                    name == NULL ? "" : name,
                    js.err == NULL ? "invalid JSON" : js.err,
                    json == NULL ? "" : json);
    }
    if (root->kind != J_OBJ) {
        jfree(root);
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: protocol violation: response is not "
                    "a JSON object",
                    name == NULL ? "" : name);
    }
    for (i = 0; i < root->n; i++) {
        const char *key = root->keys[i];
        jvalue *val = root->items[i];
        if (strcmp(key, "ok") == 0) {
            if (val->kind != J_BOOL) {
                jfree(root);
                foreign_die(scratch, line, col, "E_FOREIGN",
                            "foreign `%s` failed: protocol violation: `ok` is "
                            "not a boolean",
                            name == NULL ? "" : name);
            }
            ok = val->boolean;
        } else if (strcmp(key, "error") == 0) {
            if (val->kind != J_STR) {
                jfree(root);
                foreign_die(scratch, line, col, "E_FOREIGN",
                            "foreign `%s` failed: protocol violation: `error` "
                            "is not a string",
                            name == NULL ? "" : name);
            }
            errmsg = val->text;
        } else if (strcmp(key, "result") == 0) {
            result = val;
            has_result = 1;
        }
    }
    if (!ok) {
        const char *msg = (errmsg != NULL && errmsg[0] != '\0')
                              ? errmsg
                              : "the foreign reported failure without an error "
                                "message";
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: %s", name == NULL ? "" : name, msg);
    }
    if (!has_result || result == NULL || result->kind == J_NULL) {
        jfree(root);
        return bel_unit(NULL);
    }
    {
        bel_val out = jto_val(result, name, line, col, scratch);
        jfree(root);
        return out;
    }
}

bel_val bel_rt_foreign_decode_response(const char *json, const char *name,
                                       int line, int col) {
    return decode_response_impl(json, name, line, col, NULL);
}

/* ------------------------------------------------------------------ */
/* C3-4: the generic JSON event binder                                */
/* ------------------------------------------------------------------ */
/* The live serve path reads JSONL lines at run time, so it cannot bake typed
 * payload locals the way the static trace does (runloop.go). The dispatch
 * table carries each arm's payload SHAPE as bel_loop_payload_desc; this binder
 * walks that shape into typed Values. It is deliberately non-fatal: the stream
 * reader logs and skips a bad line ("line N: ... skipped"), and the serve loop
 * must survive it. Errors land in one static buffer, overwritten per call. */

static char bind_last_error[512];

const char *bel_rt_json_bind_last_error(void) {
    return bind_last_error[0] == '\0' ? NULL : bind_last_error;
}

static void bind_error(const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(bind_last_error, sizeof bind_last_error, fmt, ap);
    va_end(ap);
}

/* bind_object_get is the last-key-wins member lookup. The parser preserves
 * duplicate keys in order, and Go's json.Unmarshal into a map keeps the last,
 * so the binder must too (exactly jto_val's object rule above). */
static jvalue *bind_object_get(jvalue *obj, const char *key) {
    long found = -1;
    size_t i;
    if (obj == NULL || obj->kind != J_OBJ || key == NULL) {
        return NULL;
    }
    for (i = 0; i < obj->n; i++) {
        if (obj->keys[i] != NULL && strcmp(obj->keys[i], key) == 0) {
            found = (long)i;
        }
    }
    return found < 0 ? NULL : obj->items[found];
}

/* bind_int_text accepts the integer shapes a JSON reader can yield: an exact
 * 64-bit integer, or an integral float (json.Unmarshal decodes every number as
 * float64, so "2", "2.0", and "2e0" are all the Int 2). Full consumption is
 * required in both passes, and the double fallback is range-checked BEFORE the
 * cast so the conversion is never undefined. */
static int bind_int_text(const char *text, int64_t *out) {
    char *end = NULL;
    long long n;
    double d;

    if (text == NULL) {
        return 0;
    }
    errno = 0;
    n = strtoll(text, &end, 10);
    if (end != text && end != NULL && *end == '\0' && errno != ERANGE) {
        *out = (int64_t)n;
        return 1;
    }
    errno = 0;
    end = NULL;
    d = strtod(text, &end);
    if (end == text || end == NULL || *end != '\0' || errno == ERANGE) {
        return 0;
    }
    if (d < -9223372036854775808.0 || d >= 9223372036854775808.0) {
        return 0;
    }
    n = (long long)d;
    if ((double)n != d) {
        return 0;
    }
    *out = (int64_t)n;
    return 1;
}

/* bind_json_value binds one JSON value against one descriptor. Lists recurse
 * through their element descriptor chain, exactly loopPayloadBinder.value. The
 * returned values own no arena (NULL = the GC tier); the caller's event free
 * releases only the payload array and the variant string, which is the
 * runtime's malloc-never-free value discipline. */
static int bind_json_value(const bel_loop_payload_desc *d, jvalue *v,
                           bel_val *out, const char *variant) {
    int64_t n;

    if (d == NULL || v == NULL || out == NULL) {
        bind_error("event `%s`: invalid binding target", variant);
        return -1;
    }
    switch (d->kind) {
    case BEL_PAYLOAD_INT:
        if (v->kind != J_NUM || !bind_int_text(v->text, &n)) {
            bind_error("event `%s` field `%s` is not a 64-bit integer",
                       variant, d->name != NULL ? d->name : "?");
            return -1;
        }
        *out = bel_int(NULL, n);
        return 0;
    case BEL_PAYLOAD_STRING:
        if (v->kind != J_STR) {
            bind_error("event `%s` field `%s` is not a JSON string", variant,
                       d->name != NULL ? d->name : "?");
            return -1;
        }
        *out = bel_string(NULL, v->text != NULL ? v->text : "");
        return 0;
    case BEL_PAYLOAD_TIME:
        if (v->kind != J_STR) {
            bind_error("event `%s` field `%s` is not a Time string", variant,
                       d->name != NULL ? d->name : "?");
            return -1;
        }
        *out = bel_string(NULL, v->text != NULL ? v->text : "");
        return 0;
    case BEL_PAYLOAD_BOOL:
        if (v->kind != J_BOOL) {
            bind_error("event `%s` field `%s` is not JSON true or false",
                       variant, d->name != NULL ? d->name : "?");
            return -1;
        }
        *out = bel_bool(NULL, v->boolean);
        return 0;
    case BEL_PAYLOAD_LIST: {
        bel_val *items = NULL;
        size_t i;
        int rc = 0;

        if (d->elem == NULL) {
            bind_error("event `%s` field `%s`: list has no element descriptor",
                       variant, d->name != NULL ? d->name : "?");
            return -1;
        }
        if (v->kind != J_ARR) {
            bind_error("event `%s` field `%s` is not a JSON array", variant,
                       d->name != NULL ? d->name : "?");
            return -1;
        }
        if (v->n > 0) {
            items = xcalloc(v->n, sizeof *items);
            for (i = 0; i < v->n; i++) {
                if (bind_json_value(d->elem, v->items[i], &items[i],
                                    variant) != 0) {
                    rc = -1;
                    break;
                }
            }
        }
        if (rc == 0) {
            *out = bel_list(NULL, items, (int)v->n);
        }
        free(items);
        return rc;
    }
    }
    bind_error("event `%s`: unknown payload kind %d", variant, (int)d->kind);
    return -1;
}

int bel_rt_json_bind_loop_event(const bel_loop_payload_desc *descs, int ndescs,
                                const char *line_json,
                                bel_loop_trace_event *out_event) {
    jparser js;
    jvalue *root = NULL;
    jvalue *fields = NULL;
    bel_val *payloads = NULL;
    const char *variant = "";
    int rc = -1;
    int k;

    bind_last_error[0] = '\0';
    if (out_event == NULL) {
        bind_error("event binder: no output event");
        return -1;
    }
    memset(out_event, 0, sizeof *out_event);
    if (line_json == NULL) {
        bind_error("event binder: null line");
        return -1;
    }
    if (ndescs < 0 || (ndescs > 0 && descs == NULL)) {
        bind_error("event binder: invalid descriptor array");
        return -1;
    }

    js.p = line_json;
    js.end = line_json + strlen(line_json);
    js.err = NULL;
    js.depth = 0;
    root = jparse_value(&js);
    if (root == NULL) {
        bind_error("invalid JSON: %s", js.err != NULL ? js.err : "invalid value");
        goto done;
    }
    jskip(&js);
    if (js.p != js.end) {
        bind_error("invalid JSON: trailing data after the object");
        goto done;
    }
    if (root->kind != J_OBJ) {
        bind_error("event line is not a JSON object");
        goto done;
    }

    /* The variant is the arm key; without it nothing can be bound. */
    {
        jvalue *v = bind_object_get(root, "variant");
        if (v == NULL) {
            bind_error("event line has no `variant`");
            goto done;
        }
        if (v->kind != J_STR) {
            bind_error("event `variant` is not a JSON string");
            goto done;
        }
        variant = v->text != NULL ? v->text : "";
    }

    /* The run door's shape is {"variant": "...", "fields": {...}}. A flat line
     * (payload fields at the top level, beside "variant") is also accepted so
     * the binder survives both stream dialects; "fields" wins when present. */
    fields = bind_object_get(root, "fields");
    if (fields != NULL && fields->kind != J_OBJ) {
        bind_error("event `%s`: `fields` is not a JSON object", variant);
        goto done;
    }
    if (fields == NULL) {
        fields = root;
    }

    if (ndescs > 0) {
        payloads = xcalloc((size_t)ndescs, sizeof *payloads);
        for (k = 0; k < ndescs; k++) {
            jvalue *v;
            if (descs[k].name == NULL) {
                bind_error("event `%s`: payload descriptor %d has no field name",
                           variant, k);
                goto done;
            }
            v = bind_object_get(fields, descs[k].name);
            if (v == NULL) {
                bind_error("event `%s` is missing field `%s`", variant,
                           descs[k].name);
                goto done;
            }
            if (bind_json_value(&descs[k], v, &payloads[k], variant) != 0) {
                goto done;
            }
        }
    }

    out_event->variant = xstrdup(variant);
    out_event->payloads = payloads;
    out_event->np = ndescs;
    payloads = NULL;
    rc = 0;

done:
    free(payloads);
    jfree(root);
    return rc;
}

int bel_rt_json_bind_loop_event_spec(const bel_runloop_spec *spec,
                                     const char *line_json,
                                     bel_loop_trace_event *out_event) {
    bel_loop_trace_event probe;
    int i;

    bind_last_error[0] = '\0';
    if (spec == NULL) {
        bind_error("event binder: no runloop spec");
        return -1;
    }
    /* A zero-descriptor bind is a pure variant probe: it parses the line and
     * copies the variant, leaving the payload array NULL. */
    if (bel_rt_json_bind_loop_event(NULL, 0, line_json, &probe) != 0) {
        return -1;
    }
    /* Shutdown is the reserved harness marker, not an arm: it carries no
     * payloads and the host's feed performs the bounded drain. */
    if (probe.variant != NULL && strcmp(probe.variant, "Shutdown") == 0) {
        *out_event = probe;
        return 0;
    }
    for (i = 0; i < spec->narms; i++) {
        const bel_loop_dispatch_entry *arm = &spec->arms[i];
        if (arm->variant != NULL && probe.variant != NULL &&
            strcmp(arm->variant, probe.variant) == 0) {
            bel_rt_json_bind_event_free(&probe);
            return bel_rt_json_bind_loop_event(arm->payloads, arm->npayloads,
                                               line_json, out_event);
        }
    }
    bind_error("event variant `%s` is not an arm of runloop `%s`",
               probe.variant != NULL ? probe.variant : "",
               spec->name != NULL ? spec->name : "");
    bel_rt_json_bind_event_free(&probe);
    return -1;
}

void bel_rt_json_bind_event_free(bel_loop_trace_event *event) {
    if (event == NULL) {
        return;
    }
    free((char *)event->variant);
    free(event->payloads);
    event->variant = NULL;
    event->payloads = NULL;
    event->np = 0;
}

/* ------------------------------------------------------------------ */
/* Landlock probe and shim ruleset                                     */
/* ------------------------------------------------------------------ */

static int confine_syscall_nums(long *create, long *add, long *restrict_self) {
#if defined(__x86_64__) || defined(__aarch64__) || defined(__i386__) || \
    (defined(__riscv) && __riscv_xlen == 64)
    *create = 444;
    *add = 445;
    *restrict_self = 446;
    return 1;
#else
    (void)create;
    (void)add;
    (void)restrict_self;
    return 0;
#endif
}

static int landlock_version_cached = -1;

static int landlock_version(void) {
    long create, add, restrict_self;
    long v;
    if (landlock_version_cached >= 0) {
        return landlock_version_cached;
    }
    if (!confine_syscall_nums(&create, &add, &restrict_self)) {
        landlock_version_cached = 0;
        return 0;
    }
    v = syscall(create, (void *)0, (size_t)0, (unsigned int)LL_CREATE_RULESET_VERSION);
    landlock_version_cached = v >= 1 ? (int)v : 0;
    return landlock_version_cached;
}

static int landlock_available(void) { return landlock_version() >= 1; }

static uint64_t landlock_handled(int abi) {
    uint64_t handled = LL_ACCESS_EXECUTE | LL_ACCESS_WRITE_FILE |
                       LL_ACCESS_READ_FILE | LL_ACCESS_READ_DIR |
                       LL_ACCESS_REMOVE_DIR | LL_ACCESS_REMOVE_FILE |
                       LL_ACCESS_MAKE_CHAR | LL_ACCESS_MAKE_DIR |
                       LL_ACCESS_MAKE_REG | LL_ACCESS_MAKE_SOCK |
                       LL_ACCESS_MAKE_FIFO | LL_ACCESS_MAKE_BLOCK |
                       LL_ACCESS_MAKE_SYM;
    if (abi >= 2) {
        handled |= LL_ACCESS_REFER;
    }
    if (abi >= 3) {
        handled |= LL_ACCESS_TRUNCATE;
    }
    return handled;
}

/* C-P2-1: the ABI >= 4 ruleset attribute (16 bytes): the filesystem mask plus
 * the network mask. Older kernels know only the first field, so a zero net
 * mask falls back to the 8-byte create — an older kernel never sees an
 * attribute larger than it knows (the interpreter's landlockCreateNet
 * contract, verbatim). */
struct ll_ruleset_attr_net {
    uint64_t handled_access_fs;
    uint64_t handled_access_net;
};

/* struct landlock_net_port_attr (16 bytes). */
struct ll_net_port_attr {
    uint64_t allowed_access;
    uint64_t port;
};

static int landlock_create_net(uint64_t handled_fs, uint64_t handled_net) {
    long create, add, restrict_self;
    long fd;
    if (!confine_syscall_nums(&create, &add, &restrict_self)) {
        errno = ENOSYS;
        return -1;
    }
    if (handled_net == 0) {
        uint64_t attr = handled_fs;
        fd = syscall(create, &attr, (size_t)sizeof attr, (unsigned int)0);
        return fd < 0 ? -1 : (int)fd;
    }
    {
        struct ll_ruleset_attr_net attr;
        attr.handled_access_fs = handled_fs;
        attr.handled_access_net = handled_net;
        fd = syscall(create, &attr, (size_t)sizeof attr, (unsigned int)0);
        return fd < 0 ? -1 : (int)fd;
    }
}

/* landlock_add_net_port grants one TCP bind port (rule type LL_RULE_NET_PORT,
 * a 16-byte attr, flags zero) — the interpreter's landlockAddNetPort. All
 * other bind ports are denied by omission: Landlock rules are allow-only. */
static int landlock_add_net_port(int ruleset_fd, int port, uint64_t access) {
    long create, add, restrict_self;
    struct ll_net_port_attr attr;
    long rc;
    if (!confine_syscall_nums(&create, &add, &restrict_self)) {
        errno = ENOSYS;
        return -1;
    }
    attr.allowed_access = access;
    attr.port = (uint64_t)port;
    rc = syscall(add, (long)ruleset_fd, (long)LL_RULE_NET_PORT, &attr,
                 (long)0);
    return rc == 0 ? 0 : -1;
}

struct ll_path_beneath_attr {
    uint64_t allowed_access;
    int32_t parent_fd;
} __attribute__((packed));

static int landlock_add_path(int ruleset_fd, const char *path,
                             uint64_t access) {
    long create, add, restrict_self;
    struct ll_path_beneath_attr attr;
    int fd;
    long rc;
    int saved;
    if (!confine_syscall_nums(&create, &add, &restrict_self)) {
        errno = ENOSYS;
        return -1;
    }
    fd = open(path, O_PATH | O_CLOEXEC);
    if (fd < 0) {
        return -1;
    }
    attr.allowed_access = access;
    attr.parent_fd = (int32_t)fd;
    rc = syscall(add, (long)ruleset_fd, (long)LL_RULE_PATH_BENEATH, &attr,
                 (long)0);
    saved = errno;
    close(fd);
    errno = saved;
    return rc == 0 ? 0 : -1;
}

typedef struct {
    const char *path;
    uint64_t access;
} confine_grant;

/* The same read-only runtime grants as interp/osconfine_linux.go. /etc itself
 * is deliberately absent; only the named loader/TLS files are visible. */
static const confine_grant system_grants[] = {
    {"/usr", LL_RO_DIR},
    {"/bin", LL_RO_DIR},
    {"/sbin", LL_RO_DIR},
    {"/lib", LL_RO_DIR},
    {"/lib64", LL_RO_DIR},
    {"/lib32", LL_RO_DIR},
    {"/libx32", LL_RO_DIR},
    {"/etc/ld.so.cache", LL_RO_FILE},
    {"/etc/ld.so.conf", LL_RO_FILE},
    {"/etc/ld.so.conf.d", LL_RO_DIR},
    {"/etc/localtime", LL_RO_FILE},
    {"/etc/ssl", LL_RO_DIR},
    {"/etc/ca-certificates", LL_RO_DIR},
    {"/etc/pki", LL_RO_DIR},
    {"/dev/null", LL_ACCESS_READ_FILE | LL_ACCESS_WRITE_FILE},
    {"/dev/urandom", LL_RO_FILE},
    {"/dev/random", LL_RO_FILE},
    {"/dev/zero", LL_RO_FILE},
};

static char landlock_err[512];

/* C-P2-2: the scratch-grant scoping. The deployment cwd is not the scratch.
 * A grant spelled "." used to hand the confined process the whole directory
 * read/write — a planted .belay-secrets stayed readable after a clean
 * ruleset application — so the capability's promise (a scratch workspace)
 * was wider than its name. Two layers close it:
 *
 *   1. The "." spelling of a scratch grant means the dedicated subtree
 *      ".belay-scratch" under the cwd, created on demand (0700). The
 *      deployment's secret-bearing paths (the cwd itself, .belay-secrets,
 *      .belay-audit, .belay-policy) are never inside the grant.
 *   2. The sensitive-store deny-list: .belay-secrets, .belay-audit and
 *      .belay-policy — the trust-perimeter stores — are refused as grant
 *      targets regardless of spelling. Landlock rules are allow-only, so a
 *      deny cannot subtract from an allowed parent; the honest enforcement
 *      is fail-closed REFUSAL of the grant (a loud note, -1 return) rather
 *      than a kernel deny rule. A scratch directory that directly contains
 *      one of the stores is refused for the same reason (see
 *      bel_rt_self_confine, which can afford the directory scan).
 */
#define BEL_RT_SCRATCH_SUBDIR ".belay-scratch"

static const char *const bel_sensitive_stores[] = {
    ".belay-secrets",
    ".belay-audit",
    ".belay-policy",
};

/* final_component is path's last path component ("./x" -> "x"). */
static const char *final_component(const char *path) {
    const char *slash = strrchr(path, '/');
    return slash != NULL ? slash + 1 : path;
}

/* grant_names_store is the deny-list check on a grant target's spelling: the
 * final path component must not name a sensitive store. Applied to the
 * scratch grant and every declared extra root in landlock_confine. */
static int grant_names_store(const char *path) {
    const char *name = final_component(path);
    size_t i;
    for (i = 0; i < sizeof bel_sensitive_stores / sizeof bel_sensitive_stores[0];
         i++) {
        if (strcmp(name, bel_sensitive_stores[i]) == 0) {
            return 1;
        }
    }
    return 0;
}

/* scratch_holds_store is the planted-store check: the scratch directory's
 * direct entries must not name a sensitive store. A granted parent cannot
 * subtract a child, so a directory grant over a planted store would hand the
 * store over with it; the grant is refused instead. */
static int scratch_holds_store(const char *dirpath, const char **found) {
    DIR *dir = opendir(dirpath);
    struct dirent *ent;
    size_t i;
    if (dir == NULL) {
        return -1;
    }
    while ((ent = readdir(dir)) != NULL) {
        for (i = 0;
             i < sizeof bel_sensitive_stores / sizeof bel_sensitive_stores[0];
             i++) {
            if (strcmp(ent->d_name, bel_sensitive_stores[i]) == 0) {
                closedir(dir);
                *found = bel_sensitive_stores[i];
                return 1;
            }
        }
    }
    closedir(dir);
    return 0;
}

/* landlock_confine builds and applies one ruleset. It is shared by two
 * callers: the foreign exec shim (which may add declared extra roots and
 * passes bind_port 0 — its network isolation is `unshare -n`, not Landlock)
 * and bel_rt_self_confine (which passes the served port). The ruleset is
 * intentionally the same in both: scratch RW, the binary RX, the read-only
 * system runtime grants, no_new_privs, then landlock_restrict_self. The
 * scratch grant and every declared extra root pass the sensitive-store
 * deny-list first (C-P2-2). C-P2-1: on ABI >= 4 a nonzero bind_port adds the
 * handled_access_net BIND_TCP mask (the 16-byte create) and the one-port
 * landlock_add_net_port grant; a zero port or an older ABI builds the exact
 * FS-only ruleset both callers always built. */
static int landlock_confine(const char *scratch, const char *exe, char **extra,
                            int nextra, int bind_port) {
    long create, add, restrict_self;
    int abi;
    uint64_t handled, handled_net;
    int rfd;
    int i;
    char resolved[4096];
    const char *rex;
    landlock_err[0] = '\0';
    if (!confine_syscall_nums(&create, &add, &restrict_self)) {
        snprintf(landlock_err, sizeof landlock_err,
                 "landlock is unavailable on this kernel");
        return -1;
    }
    abi = landlock_version();
    if (abi < 1) {
        snprintf(landlock_err, sizeof landlock_err,
                 "landlock is unavailable on this kernel");
        return -1;
    }
    /* C-P2-2: the deny-list is checked before any ruleset exists, so a grant
     * spelled as a sensitive store is refused with a loud note, never
     * silently narrowed. */
    if (grant_names_store(scratch)) {
        snprintf(landlock_err, sizeof landlock_err,
                 "grant refuses sensitive store %s", scratch);
        errno = EPERM;
        return -1;
    }
    for (i = 0; i < nextra; i++) {
        if (extra[i] == NULL || extra[i][0] == '\0') {
            continue;
        }
        if (grant_names_store(extra[i])) {
            snprintf(landlock_err, sizeof landlock_err,
                     "grant refuses sensitive store %s", extra[i]);
            errno = EPERM;
            return -1;
        }
    }
    handled = landlock_handled(abi);
    /* C-P2-1: the net mask rides only when the caller asks for a port and the
     * ABI can govern it (ABI >= 4, kernel 6.7+). Otherwise handled_net is 0
     * and landlock_create_net falls back to the 8-byte create. */
    handled_net = (bind_port > 0 && abi >= 4) ? LL_ACCESS_NET_BIND_TCP : 0;
    rfd = landlock_create_net(handled, handled_net);
    if (rfd < 0) {
        snprintf(landlock_err, sizeof landlock_err, "create ruleset: %s",
                 strerror(errno));
        return -1;
    }
    if (landlock_add_path(rfd, scratch, handled) != 0) {
        snprintf(landlock_err, sizeof landlock_err, "grant scratch %s: %s",
                 scratch, strerror(errno));
        close(rfd);
        return -1;
    }
    /* RUN-3: a persistent data foreign may need one declared directory (the db
     * root) beyond its scratch cwd. Every other path stays denied. */
    for (i = 0; i < nextra; i++) {
        if (extra[i] == NULL || extra[i][0] == '\0') {
            continue;
        }
        if (landlock_add_path(rfd, extra[i], handled) != 0) {
            snprintf(landlock_err, sizeof landlock_err, "grant root %s: %s",
                     extra[i], strerror(errno));
            close(rfd);
            return -1;
        }
    }
    rex = realpath(exe, resolved) != NULL ? resolved : exe;
    if (landlock_add_path(rfd, rex, LL_ACCESS_EXECUTE | LL_ACCESS_READ_FILE) !=
        0) {
        snprintf(landlock_err, sizeof landlock_err,
                 "grant foreign binary %s: %s", rex, strerror(errno));
        close(rfd);
        return -1;
    }
    for (i = 0; i < (int)(sizeof system_grants / sizeof system_grants[0]); i++) {
        struct stat st;
        uint64_t access = system_grants[i].access;
        if (stat(system_grants[i].path, &st) != 0) {
            continue;
        }
        if (S_ISDIR(st.st_mode)) {
            access = LL_RO_DIR;
        } else if (S_ISREG(st.st_mode)) {
            access = LL_RO_FILE;
        }
        if (landlock_add_path(rfd, system_grants[i].path, access) != 0) {
            if (errno == ENOENT || errno == EACCES) {
                continue;
            }
            snprintf(landlock_err, sizeof landlock_err, "grant runtime %s: %s",
                     system_grants[i].path, strerror(errno));
            close(rfd);
            return -1;
        }
    }
    /* C-P2-1: the single-port BIND_TCP pin, in the interpreter's own position
     * (interp/selfconfine_linux.go adds the net rule after the runtime
     * grants, before no_new_privs). Every other bind port is denied by
     * omission — Landlock rules are allow-only — and connect (egress) is not
     * handled at all: the shared residual both tiers leave unpinned. */
    if (handled_net != 0) {
        if (landlock_add_net_port(rfd, bind_port, LL_ACCESS_NET_BIND_TCP) !=
            0) {
            snprintf(landlock_err, sizeof landlock_err,
                     "grant bind port %d: %s", bind_port, strerror(errno));
            close(rfd);
            return -1;
        }
    }
    if (syscall(SYS_prctl, (long)PR_SET_NO_NEW_PRIVS, (long)1, (long)0,
                (long)0, (long)0) != 0) {
        snprintf(landlock_err, sizeof landlock_err, "set no_new_privs: %s",
                 strerror(errno));
        close(rfd);
        return -1;
    }
    if (syscall(restrict_self, (long)rfd, (long)0, (long)0) != 0) {
        snprintf(landlock_err, sizeof landlock_err,
                 "landlock_restrict_self: %s", strerror(errno));
        close(rfd);
        return -1;
    }
    close(rfd);
    return 0;
}

/* C3-4c: the reusable self-confinement entry. The compiled serve calls this
 * against ITSELF — the same Landlock confinement the interpreter's serve
 * applies (the scratch grant RW, the running binary RX, the read-only system
 * runtime grants, no_new_privs, landlock_restrict_self), now in the compiled
 * tier. C-P2-2 scopes the scratch grant: a "." spelling means the dedicated
 * ".belay-scratch" subtree under the cwd (created on demand, 0700), never the
 * deployment directory itself, and a grant that names or directly contains a
 * sensitive store (.belay-secrets, .belay-audit, .belay-policy) is refused
 * with a loud note instead of being applied.
 *
 * C-P2-1: `bind_port` pins the network half the interpreter pins — on
 * Landlock ABI >= 4 (kernel 6.7+) the ruleset handles BIND_TCP and grants
 * exactly the served port, so every other bind is denied by the kernel
 * (interp/selfconfine_linux.go's net half, mirrored). The caller MUST pass
 * the RESOLVED port (bel_rt_serve_port, the kernel-chosen one when --port 0),
 * not the requested spelling — the interpreter pins listenerPort the same
 * way. The foreign exec shim's confinement path passes 0: its network
 * isolation is `unshare -n`, not Landlock, and its ruleset stays exactly the
 * FS-only shape it always built.
 *
 * The caller MUST invoke this only after the listener is bound and before the
 * first accept. Binding first is what makes the resolved port known, so the
 * net rule can be scoped to exactly the served port (the listener socket
 * itself already exists; accept/recv/send are not operations the BIND_TCP
 * rule governs). Confining before the first accept fixes the ruleset
 * before a single request byte is parsed, so no handler can race it.
 *
 * Returns 0 when the ruleset is applied (clean on ABI >= 4; on ABI 1-3 the
 * FS ruleset applies and the bind-port pin degrades with the interpreter's
 * own loud note), or when this kernel has no Landlock at all (the serve tier
 * degrades loudly, exactly like interp.SelfConfine's Applied=false; the note
 * names the degradation). Returns -1 when a kernel that supports Landlock
 * refuses the ruleset: that is fatal, because a serve must never claim
 * confinement it does not have. */
int bel_rt_self_confine(const char *scratch_path, const char *binary_path,
                        int bind_port) {
    const char *scratch;
    struct stat st;
    const char *held;
    int rc;
    landlock_err[0] = '\0';
    if (scratch_path == NULL || scratch_path[0] == '\0') {
        snprintf(landlock_err, sizeof landlock_err,
                 "self-confine: no scratch path");
        errno = EINVAL;
        return -1;
    }
    if (binary_path == NULL || binary_path[0] == '\0') {
        snprintf(landlock_err, sizeof landlock_err,
                 "self-confine: no running binary path");
        errno = EINVAL;
        return -1;
    }
    if (!landlock_available()) {
        snprintf(landlock_err, sizeof landlock_err,
                 "landlock is unavailable on this kernel; serving unconfined");
        return 0;
    }
    /* C-P2-2 (layer 1): the "." spelling of the scratch grant — the
     * deployment cwd — is scoped to the dedicated subtree. The emitted mains
     * now name ".belay-scratch" directly; this mapping keeps the promise
     * holding even for a caller that reintroduces ".". */
    scratch = strcmp(scratch_path, ".") == 0 ? "./" BEL_RT_SCRATCH_SUBDIR
                                             : scratch_path;
    /* The grant's spelling must not name a sensitive store (deny-list,
     * C-P2-2 layer 2). Checked before the on-demand creation below so a
     * refused grant never creates anything. */
    if (grant_names_store(scratch)) {
        snprintf(landlock_err, sizeof landlock_err,
                 "self-confine: refusing scratch grant %s: it names a "
                 "sensitive store",
                 scratch);
        errno = EPERM;
        return -1;
    }
    /* The writable root is created on demand (0700) when absent; an existing
     * non-directory is refused. */
    if (stat(scratch, &st) == 0) {
        if (!S_ISDIR(st.st_mode)) {
            snprintf(landlock_err, sizeof landlock_err,
                     "self-confine: scratch %s is not a directory", scratch);
            errno = ENOTDIR;
            return -1;
        }
    } else if (mkdir(scratch, 0700) != 0) {
        snprintf(landlock_err, sizeof landlock_err,
                 "self-confine: create scratch %s: %s", scratch,
                 strerror(errno));
        return -1;
    }
    /* C-P2-2 (layer 2, planted-store class): a scratch directory that
     * directly contains a sensitive store would hand the store over with the
     * directory grant — Landlock cannot subtract a child from an allowed
     * parent — so the grant is refused, loud and fail-closed. The scan runs
     * here, before any restriction, where the directory is still readable;
     * the shared landlock_confine stays scan-free so the post-confinement
     * sandbox child never pays for a read it may no longer afford. */
    rc = scratch_holds_store(scratch, &held);
    if (rc != 0) {
        if (rc < 0) {
            snprintf(landlock_err, sizeof landlock_err,
                     "self-confine: scan scratch %s: %s", scratch,
                     strerror(errno));
            return -1;
        }
        snprintf(landlock_err, sizeof landlock_err,
                 "self-confine: refusing scratch grant %s: it holds the "
                 "sensitive store %s",
                 scratch, held);
        errno = EPERM;
        return -1;
    }
    rc = landlock_confine(scratch, binary_path, NULL, 0, bind_port);
    if (rc != 0) {
        return rc;
    }
    /* C-P2-1: the honest degradation below ABI 4 — the FS ruleset still
     * applied, the port unruled, the interpreter's own linuxConfinementStatus
     * note mirrored byte-for-byte (the clean ABI >= 4 path leaves the note
     * empty, exactly the interpreter's default branch). */
    if (bind_port > 0 && landlock_version() < 4) {
        snprintf(landlock_err, sizeof landlock_err,
                 "confinement: landlock ABI %d — paths only (bindable-port "
                 "pin needs ABI 4, kernel 6.7+)",
                 landlock_version());
    }
    return 0;
}

/* The note or failure text from the last bel_rt_self_confine call. Empty after
 * a clean application; a degradation note when Landlock is unavailable; the
 * reason on failure. The returned pointer is process-global and valid until the
 * next call. */
const char *bel_rt_self_confine_note(void) { return landlock_err; }

/* The hidden argv[1] the compiled binary dispatches before bel_gym_init. */
#define FOREIGN_SANDBOX_ARG "__belay-fs-sandbox"

int bel_rt_foreign_sandbox_main(int argc, char **argv) {
    const char *scratch;
    const char *target;
    char *cargv[2];
    if (argc < 4) {
        fprintf(stderr,
                "belay fs sandbox: expected <scratch-dir> <foreign-binary> "
                "[extra-root...]\n");
        return FOREIGN_SANDBOX_EXIT_BAD_SETUP;
    }
    scratch = argv[2];
    target = argv[3];
    if (landlock_confine(scratch, target, argv + 4, argc - 4, 0) != 0) {
        fprintf(stderr, "belay fs sandbox: %s\n", landlock_err);
        return FOREIGN_SANDBOX_EXIT_BAD_SETUP;
    }
    cargv[0] = (char *)target;
    cargv[1] = NULL;
    execv(target, cargv);
    fprintf(stderr, "belay fs sandbox: exec %s: %s\n", target, strerror(errno));
    return FOREIGN_SANDBOX_EXIT_BAD_EXEC;
}

/* ------------------------------------------------------------------ */
/* Unshare probe and capped reads                                      */
/* ------------------------------------------------------------------ */

static int unshare_available(void) {
    char *path = look_path("unshare");
    pid_t pid;
    int status;
    if (path == NULL) {
        return 0;
    }
    pid = fork();
    if (pid < 0) {
        free(path);
        return 0;
    }
    if (pid == 0) {
        execl(path, "unshare", "-r", "-n", "true", (char *)NULL);
        _exit(127);
    }
    while (waitpid(pid, &status, 0) < 0) {
        if (errno != EINTR) {
            free(path);
            return 0;
        }
    }
    free(path);
    return WIFEXITED(status) && WEXITSTATUS(status) == 0;
}

typedef struct {
    char *data;
    size_t len;
    size_t limit;
    int dropped;
} capbuf;

static void capbuf_init(capbuf *b, size_t limit) {
    b->data = xmalloc(limit + 1);
    b->data[0] = '\0';
    b->len = 0;
    b->limit = limit;
    b->dropped = 0;
}

static void capbuf_append(capbuf *b, const char *p, size_t n) {
    size_t room = b->limit - b->len;
    if (n <= room) {
        memcpy(b->data + b->len, p, n);
        b->len += n;
        b->data[b->len] = '\0';
    } else {
        if (room > 0) {
            memcpy(b->data + b->len, p, room);
            b->len += room;
            b->data[b->len] = '\0';
        }
        b->dropped = 1;
    }
}

static long long now_ms(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (long long)ts.tv_sec * 1000LL + (long long)(ts.tv_nsec / 1000000L);
}

static void trim_to(char *out, size_t outsz, const capbuf *b) {
    size_t start = 0;
    size_t end = b->len;
    size_t n;
    while (start < end && isspace((unsigned char)b->data[start])) {
        start++;
    }
    while (end > start && isspace((unsigned char)b->data[end - 1])) {
        end--;
    }
    n = end - start;
    if (n > outsz - 1) {
        n = outsz - 1;
    }
    if (n > 0) {
        memcpy(out, b->data + start, n);
    }
    out[n] = '\0';
}

/* ------------------------------------------------------------------ */
/* The call                                                            */
/* ------------------------------------------------------------------ */

static void move_fd(int from, int to) {
    if (from != to) {
        if (dup2(from, to) < 0) {
            _exit(FOREIGN_SANDBOX_EXIT_BAD_SETUP);
        }
        close(from);
    }
}

static char **build_env(const bel_foreign_decl *d, const char *scratch) {
    int n = 5 + (d->trusted ? d->nenv : 0);
    char **env = xcalloc((size_t)n + 1, sizeof *env);
    int k = 0;
    int i;
    const char *path = getenv("PATH");
    env[k++] = fmt_alloc("PATH=%s", path == NULL ? "" : path);
    env[k++] = fmt_alloc("HOME=%s", scratch);
    env[k++] = fmt_alloc("TMPDIR=%s", scratch);
    env[k++] = xstrdup("LANG=C");
    env[k++] = xstrdup("TZ=UTC");
    if (d->trusted) {
        for (i = 0; i < d->nenv; i++) {
            env[k++] = fmt_alloc("%s=%s", d->env_names[i],
                                 d->env_values == NULL ||
                                         d->env_values[i] == NULL
                                     ? ""
                                     : d->env_values[i]);
        }
    }
    env[k] = NULL;
    return env;
}

static void free_env(char **env) {
    int i;
    if (env == NULL) {
        return;
    }
    for (i = 0; env[i] != NULL; i++) {
        free(env[i]);
    }
    free(env);
}

static bel_val foreign_call_impl(bel_gym *g, const bel_foreign_decl *d,
                                 bel_val *args, int nargs, int line, int col,
                                 int force) {
    foreign_enforcement e;
    char *scratch;
    char *request;
    char *unshare = NULL;
    char self[4096];
    ssize_t self_len = -1;
    char *argv[8];
    int ai = 0;
    char **envp;
    FILE *req;
    int outp[2];
    int errp[2];
    pid_t pid;
    int status = 0;
    int timed_out = 0;
    int open_out = 1;
    int open_err = 1;
    capbuf outb;
    capbuf errb;
    long long deadline;
    int timeout_ms;
    (void)g;

    if (d == NULL) {
        foreign_die(NULL, line, col, "E_FOREIGN",
                    "foreign declaration is missing");
    }
    if (d->binary == NULL || d->binary[0] == '\0') {
        foreign_die(NULL, line, col, "E_FOREIGN",
                    "no binary provided for foreign `%s`",
                    d->name == NULL ? "" : d->name);
    }

    /* Pin-before-exec: hash the resolved path the process is about to run, so
     * a substituted binary cannot stand behind a reviewed declaration. */
    if (d->binary_sha256 != NULL && d->binary_sha256[0] != '\0') {
        char *got = bel_rt_foreign_sha256_file(d->binary);
        if (got == NULL || strcasecmp(got, d->binary_sha256) != 0) {
            char gotbuf[65];
            if (got == NULL) {
                gotbuf[0] = '\0';
            } else {
                snprintf(gotbuf, sizeof gotbuf, "%s", got);
            }
            free(got);
            foreign_die(NULL, line, col, "E_FOREIGN",
                        "binary for trusted foreign `%s` does not match its "
                        "audit pin (resolved: %s, pinned: %s, computed: %s)",
                        d->name == NULL ? "" : d->name, d->binary,
                        d->binary_sha256, gotbuf);
        }
        free(got);
    }

    scratch = make_scratch();
    if (scratch == NULL) {
        foreign_die(NULL, line, col, "E_FOREIGN",
                    "foreign `%s` failed: create scratch dir: %s",
                    d->name == NULL ? "" : d->name, strerror(errno));
    }
    request = bel_rt_foreign_request_json(d, args, nargs, line, col);

    e = enforcement_of(d, force);
    if (e.net_isolated) {
        unshare = look_path("unshare");
        if (unshare == NULL) {
            free(request);
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: network isolation was planned "
                        "but `unshare` is not on PATH",
                        d->name == NULL ? "" : d->name);
        }
        argv[ai++] = unshare;
        argv[ai++] = "-r";
        argv[ai++] = "-n";
    }
    if (e.fs_isolated) {
        self_len = readlink("/proc/self/exe", self, sizeof self - 1);
        if (self_len < 0) {
            free(request);
            free(unshare);
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: filesystem confinement was "
                        "planned but the interpreter executable cannot be "
                        "located: %s",
                        d->name == NULL ? "" : d->name, strerror(errno));
        }
        self[self_len] = '\0';
        argv[ai++] = self;
        argv[ai++] = FOREIGN_SANDBOX_ARG;
        argv[ai++] = scratch;
        argv[ai++] = (char *)d->binary;
    } else {
        argv[ai++] = (char *)d->binary;
    }
    argv[ai] = NULL;

    envp = build_env(d, scratch);

    req = tmpfile();
    if (req == NULL) {
        free(request);
        free(unshare);
        free_env(envp);
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: create request file: %s",
                    d->name == NULL ? "" : d->name, strerror(errno));
    }
    if (fwrite(request, 1, strlen(request), req) != strlen(request) ||
        fputc('\n', req) == EOF || fflush(req) != 0) {
        fclose(req);
        free(request);
        free(unshare);
        free_env(envp);
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: write request: %s",
                    d->name == NULL ? "" : d->name, strerror(errno));
    }
    rewind(req);
    if (pipe(outp) != 0 || pipe(errp) != 0) {
        fclose(req);
        free(request);
        free(unshare);
        free_env(envp);
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: create pipes: %s",
                    d->name == NULL ? "" : d->name, strerror(errno));
    }

    pid = fork();
    if (pid < 0) {
        close(outp[0]);
        close(outp[1]);
        close(errp[0]);
        close(errp[1]);
        fclose(req);
        free(request);
        free(unshare);
        free_env(envp);
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: fork: %s",
                    d->name == NULL ? "" : d->name, strerror(errno));
    }
    if (pid == 0) {
        int reqfd = fileno(req);
        close(outp[0]);
        close(errp[0]);
        if (chdir(scratch) != 0) {
            fprintf(stderr, "belay foreign: chdir %s: %s\n", scratch,
                    strerror(errno));
            _exit(127);
        }
        move_fd(reqfd, 0);
        move_fd(outp[1], 1);
        move_fd(errp[1], 2);
        execve(argv[0], argv, envp);
        fprintf(stderr, "belay foreign: exec %s: %s\n", argv[0],
                strerror(errno));
        _exit(127);
    }
    close(outp[1]);
    close(errp[1]);
    fclose(req);
    free(request);
    free(unshare);
    free_env(envp);

    {
        int flags = fcntl(outp[0], F_GETFL, 0);
        if (flags >= 0) {
            fcntl(outp[0], F_SETFL, flags | O_NONBLOCK);
        }
        flags = fcntl(errp[0], F_GETFL, 0);
        if (flags >= 0) {
            fcntl(errp[0], F_SETFL, flags | O_NONBLOCK);
        }
    }
    capbuf_init(&outb, FOREIGN_STDOUT_LIMIT);
    capbuf_init(&errb, FOREIGN_STDERR_LIMIT);
    timeout_ms = foreign_timeout_ms(d);
    deadline = now_ms() + timeout_ms;

    while (open_out || open_err) {
        struct pollfd p[2];
        int map[2];
        int nfds = 0;
        int pr;
        long long left = deadline - now_ms();
        if (left <= 0) {
            timed_out = 1;
            break;
        }
        if (open_out) {
            p[nfds].fd = outp[0];
            p[nfds].events = POLLIN;
            p[nfds].revents = 0;
            map[nfds++] = 0;
        }
        if (open_err) {
            p[nfds].fd = errp[0];
            p[nfds].events = POLLIN;
            p[nfds].revents = 0;
            map[nfds++] = 1;
        }
        pr = poll(p, (nfds_t)nfds, (int)left);
        if (pr < 0) {
            if (errno == EINTR) {
                continue;
            }
            break;
        }
        if (pr == 0) {
            timed_out = 1;
            break;
        }
        {
            int i;
            for (i = 0; i < nfds; i++) {
                int fd;
                if (!(p[i].revents & (POLLIN | POLLHUP | POLLERR))) {
                    continue;
                }
                fd = map[i] == 0 ? outp[0] : errp[0];
                for (;;) {
                    char tmp[8192];
                    ssize_t n = read(fd, tmp, sizeof tmp);
                    if (n > 0) {
                        if (map[i] == 0) {
                            capbuf_append(&outb, tmp, (size_t)n);
                        } else {
                            capbuf_append(&errb, tmp, (size_t)n);
                        }
                        continue;
                    }
                    if (n == 0) {
                        if (map[i] == 0) {
                            open_out = 0;
                        } else {
                            open_err = 0;
                        }
                    } else if (errno != EAGAIN && errno != EWOULDBLOCK &&
                               errno != EINTR) {
                        if (map[i] == 0) {
                            open_out = 0;
                        } else {
                            open_err = 0;
                        }
                    }
                    break;
                }
            }
        }
    }
    if (timed_out) {
        kill(pid, SIGKILL);
    }
    close(outp[0]);
    close(errp[0]);
    while (waitpid(pid, &status, 0) < 0) {
        if (errno != EINTR) {
            status = -1;
            break;
        }
    }

    if (timed_out) {
        foreign_die(scratch, line, col, "E_FOREIGN",
                    "foreign `%s` failed: call exceeded its %s timeout and was "
                    "killed",
                    d->name == NULL ? "" : d->name, foreign_timeout_str(d));
    }
    if (status == -1 || !WIFEXITED(status) || WEXITSTATUS(status) != 0) {
        char detail[512];
        char tail[401];
        detail[0] = '\0';
        if (errb.len > 0) {
            trim_to(tail, sizeof tail, &errb);
            if (tail[0] != '\0') {
                snprintf(detail, sizeof detail, ": %s", tail);
            }
        } else if (errb.dropped) {
            snprintf(detail, sizeof detail, ": [output truncated by the harness]");
        }
        if (status == -1) {
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: spawn or execution failed: %s%s",
                        d->name == NULL ? "" : d->name, "wait failed", detail);
        } else if (WIFEXITED(status)) {
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: spawn or execution failed: exit "
                        "status %d%s",
                        d->name == NULL ? "" : d->name,
                        WEXITSTATUS(status), detail);
        } else if (WIFSIGNALED(status)) {
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: spawn or execution failed: "
                        "signal %d%s",
                        d->name == NULL ? "" : d->name, WTERMSIG(status),
                        detail);
        } else {
            foreign_die(scratch, line, col, "E_FOREIGN",
                        "foreign `%s` failed: spawn or execution failed%s",
                        d->name == NULL ? "" : d->name, detail);
        }
    }

    {
        bel_val out = decode_response_impl(outb.data, d->name, line, col,
                                          scratch);
        free(outb.data);
        free(errb.data);
        remove_tree(scratch);
        free(scratch);
        return out;
    }
}

bel_val bel_rt_foreign_call(bel_gym *g, const bel_foreign_decl *d,
                            bel_val *args, int nargs, int line, int col) {
    return foreign_call_impl(g, d, args, nargs, line, col, 0);
}

bel_val bel_rt_foreign_sandbox_dispatch(bel_gym *g, const bel_foreign_decl *d,
                                        bel_val *args, int nargs, int line,
                                        int col) {
    return foreign_call_impl(g, d, args, nargs, line, col, 1);
}
