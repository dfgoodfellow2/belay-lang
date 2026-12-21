#define _GNU_SOURCE

/* serve.c — C3-2: the serve perimeter (sockets + HTTP parsing).
 *
 * This translation unit is the compiled serve tier's lowest layer. It is the C
 * counterpart of the transport/parse half of cmd/belay/serve.go:
 *
 *   socket/bind/listen/accept + one-connection-at-a-time loop
 *       -> serve.go's net.Listen + http.Server with the serialized handler
 *   picohttpparser -> method/path/headers/body request view
 *   bel_rt_serve_format_response
 *       -> serve.go's writeRouteResult (content-type derivation, 201 Location
 *          validation, 204's no-body rule, the D-RESP error JSON, nosniff)
 *   bel_rt_serve_replay
 *       -> the differential net's serve extension (c3-serve-design §7)
 *
 * WHAT IS NOT HERE, DELIBERATELY: routes, sessions, cookies, and the runloop
 * host are C3-3/C3-4. The dispatch seam (`bel_serve_dispatch`) is the whole
 * surface those steps fill. Landlock self-confinement is C3-4. TLS is refused
 * in-TCB; the reverse proxy terminates it (c3-serve-design §6).
 *
 * THE PARSER'S CONTRACT. picohttpparser allocates nothing and returns slices
 * into the caller's buffer. Every bound is therefore enforced here, around it:
 *   - at most BEL_HTTP_MAX_HEADERS header entries (pico returns -1 past that);
 *   - at most BEL_HTTP_MAX_HEADER_BYTES of header block;
 *   - at most BEL_HTTP_MAX_BODY declared body bytes;
 *   - at most BEL_HTTP_MAX_REQUEST bytes in the socket receive buffer.
 * A request that mixes Content-Length with Transfer-Encoding, or repeats
 * Content-Length with conflicting values, is MALFORMED: request framing must
 * have exactly one interpretation or it fails closed rather than picking one.
 *
 * CHUNKED BODIES are recognized (the flag is exposed) but not decoded. The
 * interpreter's net/http decodes them for free; the C tier defers the chunked
 * decoder to the step that needs it (C3-3/C3-4) rather than smuggling a second
 * framing implementation into the parse layer now. A dispatch can refuse
 * req->chunked; nothing in this file pretends a chunked body is absent.
 *
 * SINGLE-THREADED, SERIALIZED. The accept loop serves one connection at a
 * time, then closes it. That mirrors the interpreter's one-mutex run (the gym
 * is a deterministic single-run runtime, not a concurrent server) and honours
 * c3-serve-design §8's refusal of real threads. A stop flag (set by the signal
 * handlers or bel_rt_serve_stop) is polled at a 200 ms boundary, so shutdown is
 * graceful: the in-flight connection finishes, then the loop exits.
 *
 * LOOPBACK ONLY. serve.go's RUN-2 v1 refuses a non-loopback bind; this open
 * does the same by checking the resolved sockaddr, not the spelling, and fails
 * closed when no loopback address is available. C3-4 adds Landlock on top;
 * this is the transport-level refusal the design inherits.
 *
 * DETERMINISM. The response renderer emits a canonical HTTP/1.1 byte string:
 * a status line, headers in sorted order, Content-Length framing, and the body
 * with exactly one trailing newline (matching the Go renderer's Fprintln). It
 * emits no Date header and reads no clock, because the replay driver must be
 * reproducible. The replay frame (u32 big-endian length + bytes) is the
 * differential net's unit of comparison.
 */

#include "belay_rt.h"
#include "picohttpparser.h"

#include <arpa/inet.h>
#include <errno.h>
#include <netdb.h>
#include <netinet/in.h>
#include <poll.h>
#include <signal.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/types.h>
#include <unistd.h>

/* The poll cadence is the graceful-stop boundary: a stop request is noticed
 * within this interval even though accept itself blocks. 200 ms is the
 * interpreter's --loop-events poll cadence, reused here so one number names
 * both serving cadences. */
#define BEL_SERVE_POLL_MS 200
#define BEL_SERVE_BACKLOG 16
#define BEL_SERVE_RECV_TIMEOUT_S 5
#define BEL_SERVE_SEND_TIMEOUT_S 30

/* ------------------------------------------------------------------ */
/* Request parsing                                                     */
/* ------------------------------------------------------------------ */

static int ascii_ieq(const char *a, size_t an, const char *b, size_t bn) {
    size_t i;
    if (an != bn) {
        return 0;
    }
    for (i = 0; i < an; i++) {
        unsigned char x = (unsigned char)a[i];
        unsigned char y = (unsigned char)b[i];
        if (x >= 'A' && x <= 'Z') {
            x = (unsigned char)(x + ('a' - 'A'));
        }
        if (y >= 'A' && y <= 'Z') {
            y = (unsigned char)(y + ('a' - 'A'));
        }
        if (x != y) {
            return 0;
        }
    }
    return 1;
}

static int ascii_icontains(const char *hay, size_t hn, const char *needle) {
    size_t nn = strlen(needle);
    size_t i;
    if (nn == 0 || hn < nn) {
        return 0;
    }
    for (i = 0; i + nn <= hn; i++) {
        if (ascii_ieq(hay + i, nn, needle, nn)) {
            return 1;
        }
    }
    return 0;
}

/* Strict decimal Content-Length. No sign, no whitespace, no overflow. */
static int parse_content_length(const char *v, size_t n, size_t *out) {
    size_t val = 0;
    size_t i;
    if (n == 0) {
        return -1;
    }
    for (i = 0; i < n; i++) {
        unsigned char c = (unsigned char)v[i];
        size_t digit;
        if (c < '0' || c > '9') {
            return -1;
        }
        digit = (size_t)(c - '0');
        if (val > ((size_t)-1 - digit) / 10) {
            return -1;
        }
        val = val * 10 + digit;
    }
    *out = val;
    return 0;
}

int bel_rt_http_parse(const char *buf, size_t len, bel_http_request *out,
                      bel_http_header *headers, size_t max_headers,
                      size_t *consumed) {
    const char *method = NULL;
    const char *path = NULL;
    size_t method_len = 0;
    size_t path_len = 0;
    int minor_version = 0;
    struct phr_header raw[BEL_HTTP_MAX_HEADERS];
    size_t rawcap;
    size_t nheaders;
    int header_bytes;
    size_t body_len = 0;
    size_t header_len;
    size_t total;
    size_t i;
    int has_content_length = 0;
    int has_transfer_encoding = 0;
    int chunked = 0;

    if (out == NULL || headers == NULL || max_headers == 0) {
        return BEL_HTTP_PARSE_MALFORMED;
    }
    memset(out, 0, sizeof *out);
    if (consumed != NULL) {
        *consumed = 0;
    }
    if (len == 0) {
        return BEL_HTTP_PARSE_INCOMPLETE;
    }

    /* picohttpparser writes its own struct phr_header entries; parse into a
     * local array of that type and copy the borrowed slices into the public
     * bel_http_header view. This keeps the runtime's header type independent of
     * the vendored parser's ABI (the public header must not include
     * picohttpparser.h). The design cap is BEL_HTTP_MAX_HEADERS, so a caller
     * asking for more is clamped to it. */
    rawcap = max_headers > BEL_HTTP_MAX_HEADERS ? BEL_HTTP_MAX_HEADERS
                                                : max_headers;
    nheaders = rawcap;
    header_bytes = phr_parse_request(buf, len, &method, &method_len, &path,
                                     &path_len, &minor_version, raw,
                                     &nheaders, 0);
    if (header_bytes == -2) {
        return BEL_HTTP_PARSE_INCOMPLETE;
    }
    if (header_bytes < 0) {
        return BEL_HTTP_PARSE_MALFORMED;
    }
    header_len = (size_t)header_bytes;
    if (header_len > BEL_HTTP_MAX_HEADER_BYTES) {
        return BEL_HTTP_PARSE_TOO_LARGE;
    }

    for (i = 0; i < nheaders; i++) {
        headers[i].name = raw[i].name;
        headers[i].name_len = raw[i].name_len;
        headers[i].value = raw[i].value;
        headers[i].value_len = raw[i].value_len;
    }

    out->method = method;
    out->method_len = method_len;
    out->path = path;
    out->path_len = path_len;
    out->minor_version = minor_version;
    out->headers = headers;
    out->nheaders = nheaders;
    out->raw = buf;
    out->body = buf + header_len;

    /* Exactly one framing interpretation, or the request fails closed. A
     * duplicate Content-Length is accepted only when every value agrees;
     * a mismatch is the classic smuggling ambiguity and is malformed. */
    for (i = 0; i < nheaders; i++) {
        const bel_http_header *h = &headers[i];
        if (h->name == NULL) {
            continue; /* a continuation line; pico has already folded it */
        }
        if (ascii_ieq(h->name, h->name_len, "Content-Length",
                       sizeof "Content-Length" - 1)) {
            size_t declared = 0;
            if (parse_content_length(h->value, h->value_len, &declared) != 0) {
                return BEL_HTTP_PARSE_MALFORMED;
            }
            if (has_content_length && declared != body_len) {
                return BEL_HTTP_PARSE_MALFORMED;
            }
            body_len = declared;
            has_content_length = 1;
        } else if (ascii_ieq(h->name, h->name_len, "Transfer-Encoding",
                              sizeof "Transfer-Encoding" - 1)) {
            has_transfer_encoding = 1;
            if (ascii_icontains(h->value, h->value_len, "chunked")) {
                chunked = 1;
            }
        }
    }
    if (has_content_length && has_transfer_encoding) {
        return BEL_HTTP_PARSE_MALFORMED;
    }
    if (has_transfer_encoding && !chunked) {
        return BEL_HTTP_PARSE_MALFORMED;
    }
    if (chunked) {
        out->chunked = 1;
        out->body = buf + header_len;
        out->body_len = 0;
        out->raw_len = header_len;
        if (consumed != NULL) {
            *consumed = header_len;
        }
        return (int)header_len;
    }

    if (body_len > BEL_HTTP_MAX_BODY) {
        return BEL_HTTP_PARSE_TOO_LARGE;
    }
    total = header_len + body_len;
    if (total > BEL_HTTP_MAX_REQUEST) {
        return BEL_HTTP_PARSE_TOO_LARGE;
    }
    if (total > len) {
        return BEL_HTTP_PARSE_INCOMPLETE;
    }
    out->body_len = body_len;
    out->raw_len = total;
    if (consumed != NULL) {
        *consumed = total;
    }
    return (int)total;
}

const bel_http_header *bel_rt_http_header(const bel_http_request *req,
                                          const char *name) {
    size_t i;
    size_t nlen;
    if (req == NULL || name == NULL) {
        return NULL;
    }
    nlen = strlen(name);
    for (i = 0; i < req->nheaders; i++) {
        const bel_http_header *h = &req->headers[i];
        if (h->name != NULL && ascii_ieq(h->name, h->name_len, name, nlen)) {
            return h;
        }
    }
    return NULL;
}

/* ------------------------------------------------------------------ */
/* C3-3 cookies                                                        */
/* ------------------------------------------------------------------ */

/* A cookie name/value byte that cannot split a header: no controls, no
 * semicolon, comma, quote, or space. The token is hex, so this is a belt. */
static int cookie_atom_ok(const char *s) {
    const unsigned char *p;
    for (p = (const unsigned char *)s; *p != '\0'; p++) {
        if (*p <= 0x20 || *p == 0x7f || *p == ';' || *p == ',' || *p == '"') {
            return 0;
        }
    }
    return 1;
}

/* Parse the exact cookie `name` from the request's Cookie header. The header is
 * a semicolon-separated list of name=value pairs; surrounding whitespace is
 * trimmed and the first exact match wins. Returns a malloc'd value (caller
 * owns) or NULL when absent/malformed. A suffix or prefix is never a match. */
char *bel_rt_cookie_get(const bel_http_request *req, const char *name) {
    size_t nlen;
    size_t i;
    if (req == NULL || name == NULL) {
        return NULL;
    }
    nlen = strlen(name);
    if (nlen == 0) {
        return NULL;
    }
    for (i = 0; i < req->nheaders; i++) {
        const bel_http_header *h = &req->headers[i];
        const char *p;
        const char *end;
        if (h->name == NULL ||
            !ascii_ieq(h->name, h->name_len, "Cookie", sizeof "Cookie" - 1)) {
            continue;
        }
        p = h->value;
        end = h->value + h->value_len;
        while (p < end) {
            const char *seg;
            const char *eq = NULL;
            const char *nm_end;
            const char *val_start;
            const char *val_end;
            while (p < end && (*p == ' ' || *p == '\t' || *p == ';')) {
                p++;
            }
            seg = p;
            while (p < end && *p != ';') {
                if (*p == '=' && eq == NULL) {
                    eq = p;
                }
                p++;
            }
            if (eq == NULL) {
                continue; /* a valueless pair is ignored */
            }
            nm_end = eq;
            while (nm_end > seg && (nm_end[-1] == ' ' || nm_end[-1] == '\t')) {
                nm_end--;
            }
            val_start = eq + 1;
            while (val_start < p && (*val_start == ' ' || *val_start == '\t')) {
                val_start++;
            }
            val_end = p;
            while (val_end > val_start &&
                   (val_end[-1] == ' ' || val_end[-1] == '\t')) {
                val_end--;
            }
            if ((size_t)(nm_end - seg) == nlen &&
                memcmp(seg, name, nlen) == 0) {
                size_t vn = (size_t)(val_end - val_start);
                char *out = (char *)malloc(vn + 1);
                if (out == NULL) {
                    return NULL;
                }
                memcpy(out, val_start, vn);
                out[vn] = '\0';
                return out;
            }
        }
    }
    return NULL;
}

/* Render Set-Cookie's value: `name=value; Path=/; HttpOnly; SameSite=Lax`.
 * Returns a malloc'd string (caller owns) or NULL when a part is invalid. */
char *bel_rt_cookie_render(const char *name, const char *value) {
    static const char suffix[] = "; Path=/; HttpOnly; SameSite=Lax";
    size_t nl;
    size_t vl;
    char *out;
    if (name == NULL || value == NULL) {
        return NULL;
    }
    if (!cookie_atom_ok(name) || !cookie_atom_ok(value)) {
        return NULL;
    }
    nl = strlen(name);
    vl = strlen(value);
    out = (char *)malloc(nl + 1 + vl + (sizeof suffix - 1) + 1);
    if (out == NULL) {
        return NULL;
    }
    memcpy(out, name, nl);
    out[nl] = '=';
    memcpy(out + nl + 1, value, vl);
    memcpy(out + nl + 1 + vl, suffix, sizeof suffix); /* includes NUL */
    return out;
}

/* ------------------------------------------------------------------ */
/* Response rendering (the serve.go writeRouteResult port)             */
/* ------------------------------------------------------------------ */

typedef struct bel_buf {
    char *p;
    size_t len;
    size_t cap;
    size_t limit; /* 0 = unbounded; the JSON encoder sets BEL_HTTP_MAX_BODY */
} bel_buf;

static int buf_reserve(bel_buf *b, size_t extra) {
    size_t need;
    size_t cap;
    char *p;
    if (extra > ((size_t)-1) - b->len) {
        return -1;
    }
    need = b->len + extra;
    if (b->limit != 0 && need > b->limit) {
        return -1; /* a bounded renderer refuses to grow past its cap */
    }
    if (need <= b->cap) {
        return 0;
    }
    cap = b->cap == 0 ? 256 : b->cap;
    while (cap < need) {
        if (cap > ((size_t)-1) / 2) {
            return -1;
        }
        cap *= 2;
    }
    p = (char *)realloc(b->p, cap);
    if (p == NULL) {
        return -1;
    }
    b->p = p;
    b->cap = cap;
    return 0;
}

static int buf_append(bel_buf *b, const char *s, size_t n) {
    if (n == 0) {
        return 0;
    }
    if (buf_reserve(b, n) != 0) {
        return -1;
    }
    memcpy(b->p + b->len, s, n);
    b->len += n;
    return 0;
}

static int buf_puts(bel_buf *b, const char *s) {
    return buf_append(b, s, strlen(s));
}

static int buf_putc(bel_buf *b, char c) {
    if (buf_reserve(b, 1) != 0) {
        return -1;
    }
    b->p[b->len++] = c;
    return 0;
}

static int buf_printf(bel_buf *b, const char *fmt, ...) {
    va_list ap;
    va_list ap2;
    int n;
    va_start(ap, fmt);
    va_copy(ap2, ap);
    n = vsnprintf(NULL, 0, fmt, ap);
    va_end(ap);
    if (n < 0) {
        va_end(ap2);
        return -1;
    }
    if (buf_reserve(b, (size_t)n + 1) != 0) {
        va_end(ap2);
        return -1;
    }
    (void)vsnprintf(b->p + b->len, b->cap - b->len, fmt, ap2);
    va_end(ap2);
    b->len += (size_t)n;
    return 0;
}

/* The status-line reason phrases. They match Go's net/http StatusText spellings
 * because the parity harness renders the Go side with the same words; a
 * mismatch here would be a replay diff, not a style choice. */
static const char *reason_phrase(int status) {
    switch (status) {
    case 200:
        return "OK";
    case 201:
        return "Created";
    case 204:
        return "No Content";
    case 400:
        return "Bad Request";
    case 401:
        return "Unauthorized";
    case 403:
        return "Forbidden";
    case 404:
        return "Not Found";
    case 405:
        return "Method Not Allowed";
    case 409:
        return "Conflict";
    case 413:
        return "Request Entity Too Large";
    case 415:
        return "Unsupported Media Type";
    case 422:
        return "Unprocessable Entity";
    case 431:
        return "Request Header Fields Too Large";
    case 500:
        return "Internal Server Error";
    default:
        return "Unknown Status";
    }
}

/* serve.go: validLocation. A rooted relative path, never protocol-relative,
 * with no CR/LF or other control byte that could split a header. */
static int valid_location(const char *loc) {
    const unsigned char *p;
    if (loc == NULL || loc[0] != '/') {
        return 0;
    }
    if (loc[1] == '/') {
        return 0;
    }
    for (p = (const unsigned char *)loc; *p != '\0'; p++) {
        if (*p == '\r' || *p == '\n' || *p < 0x20 || *p == 0x7f) {
            return 0;
        }
    }
    return 1;
}

/* serve.go: ValidHeaderValue. The header-value twin of valid_location: no
 * CR/LF or other control byte that could split or forge an HTTP header, but no
 * rooted-path shape — an Hx header value needs no leading `/` (the checker
 * already refused a literal control byte at construction; a bad value reaching
 * the runtime is a server bug, refused loud, never sanitized). */
static int valid_header_value(const char *v) {
    const unsigned char *p;
    if (v == NULL) {
        return 0;
    }
    for (p = (const unsigned char *)v; *p != '\0'; p++) {
        if (*p == '\r' || *p == '\n' || *p < 0x20 || *p == 0x7f) {
            return 0;
        }
    }
    return 1;
}

/* A minimal JSON string escaper for the D-RESP error body. The message is a
 * fixed literal from the runtime, never request data, but escaping it here
 * keeps the formatter total even if a future caller passes a longer reason. */
static int buf_json_string(bel_buf *b, const char *s) {
    const unsigned char *p;
    if (buf_putc(b, '"') != 0) {
        return -1;
    }
    for (p = (const unsigned char *)s; *p != '\0'; p++) {
        switch (*p) {
        case '"':
            if (buf_puts(b, "\\\"") != 0) {
                return -1;
            }
            break;
        case '\\':
            if (buf_puts(b, "\\\\") != 0) {
                return -1;
            }
            break;
        case '\n':
            if (buf_puts(b, "\\n") != 0) {
                return -1;
            }
            break;
        case '\r':
            if (buf_puts(b, "\\r") != 0) {
                return -1;
            }
            break;
        case '\t':
            if (buf_puts(b, "\\t") != 0) {
                return -1;
            }
            break;
        default:
            if (*p < 0x20) {
                if (buf_printf(b, "\\u%04x", (unsigned)*p) != 0) {
                    return -1;
                }
            } else if (buf_putc(b, (char)*p) != 0) {
                return -1;
            }
            break;
        }
    }
    return buf_putc(b, '"');
}

/* Build the D-RESP body: {"status":N,"error":"..."}\n. This is writeRouteError
 * in serve.go, with the same literal shape. */
static int build_error_body(bel_buf *b, int status, const char *msg) {
    if (buf_puts(b, "{\"status\":") != 0 ||
        buf_printf(b, "%d", status) != 0 ||
        buf_puts(b, ",\"error\":") != 0 ||
        buf_json_string(b, msg != NULL ? msg : "internal") != 0 ||
        buf_puts(b, "}\n") != 0) {
        return -1;
    }
    return 0;
}

/* Emit the canonical response. `content_type` NULL means no Content-Type
 * header. `emit_length` is false only for 204. `body`/`body_len` are the exact
 * payload bytes; callers pass the rendered value WITHOUT a trailing newline,
 * and the renderer appends exactly one (the Go Fprintln contract). `hx` is the
 * closed Hx channel in payload order (NULL slots omitted); the 200 text/html
 * branch is the only caller that passes values — no other status carries the
 * channel in either tier. */
static char *render_response(int status, const char *content_type,
                             const char *location, const char *set_cookie,
                             const char *body, size_t body_len, int emit_length,
                             const char *const hx[BEL_HTTP_RESPONSE_HX_SLOTS],
                             size_t *out_len) {
    bel_buf b;
    size_t wire_body_len = body_len + 1; /* the appended newline */
    int i;
    memset(&b, 0, sizeof b);

    if (buf_printf(&b, "HTTP/1.1 %d %s\r\n", status, reason_phrase(status)) != 0) {
        goto fail;
    }
    /* Headers in sorted order (ASCII): Connection, Content-Length,
     * Content-Type, the Hx HX-* channel, Location, Set-Cookie,
     * X-Content-Type-Options. Determinism is the point: the replay diff
     * compares these bytes, and Go's sorted header writer puts the
     * interpreter's HX-* headers in the same slot ("H" sorts after "C",
     * before "L"). Within the channel the fixed names are pre-sorted:
     * HX-Push-Url, HX-Redirect, HX-Retarget, HX-Trigger. */
    if (buf_puts(&b, "Connection: close\r\n") != 0) {
        goto fail;
    }
    if (emit_length) {
        if (buf_printf(&b, "Content-Length: %zu\r\n", wire_body_len) != 0) {
            goto fail;
        }
    }
    if (content_type != NULL) {
        if (buf_puts(&b, "Content-Type: ") != 0 ||
            buf_puts(&b, content_type) != 0 ||
            buf_puts(&b, "\r\n") != 0) {
            goto fail;
        }
    }
    for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
        static const char *const hx_sorted[BEL_HTTP_RESPONSE_HX_SLOTS] = {
            "HX-Push-Url", "HX-Redirect", "HX-Retarget", "HX-Trigger"};
        /* Payload slot -> sorted name: 2=Push-Url, 1=Redirect, 3=Retarget,
         * 0=Trigger. */
        static const int hx_sorted_slot[BEL_HTTP_RESPONSE_HX_SLOTS] = {2, 1, 3, 0};
        const char *value = hx[hx_sorted_slot[i]];
        if (value == NULL) {
            continue;
        }
        if (buf_puts(&b, hx_sorted[i]) != 0 ||
            buf_puts(&b, ": ") != 0 ||
            buf_puts(&b, value) != 0 ||
            buf_puts(&b, "\r\n") != 0) {
            goto fail;
        }
    }
    if (location != NULL) {
        if (buf_puts(&b, "Location: ") != 0 ||
            buf_puts(&b, location) != 0 ||
            buf_puts(&b, "\r\n") != 0) {
            goto fail;
        }
    }
    /* C3-3: Set-Cookie sorts after Location and before
     * X-Content-Type-Options. The value is already the finished
     * `name=value; Path=/; HttpOnly; SameSite=Lax` text. */
    if (set_cookie != NULL) {
        if (buf_puts(&b, "Set-Cookie: ") != 0 ||
            buf_puts(&b, set_cookie) != 0 ||
            buf_puts(&b, "\r\n") != 0) {
            goto fail;
        }
    }
    /* T-2: every response refuses MIME sniffing, including 204 and errors. */
    if (buf_puts(&b, "X-Content-Type-Options: nosniff\r\n\r\n") != 0) {
        goto fail;
    }
    if (body_len > 0 && body != NULL) {
        if (buf_append(&b, body, body_len) != 0) {
            goto fail;
        }
    }
    /* The trailing newline is the Go Fprintln contract — it rides a BODY. A
     * 204 (emit_length 0, no body, RFC 9110) carries no body bytes at all:
     * appending the newline unconditionally left a stray byte after the
     * empty body where the interpreter writes none (C-parity increment 1's
     * reply-no-content divergence). Every emit_length caller has a body, so
     * the gate is the same flag that gates Content-Length. */
    if (emit_length) {
        if (buf_putc(&b, '\n') != 0) {
            goto fail;
        }
    }

    /* NUL-terminate for callers that want strlen, without counting it in the
     * wire length. */
    if (buf_reserve(&b, 1) != 0) {
        goto fail;
    }
    b.p[b.len] = '\0';
    if (out_len != NULL) {
        *out_len = b.len;
    }
    return b.p;

fail:
    free(b.p);
    return NULL;
}

char *bel_rt_serve_format_response(const bel_http_response *resp,
                                   size_t *out_len) {
    /* The all-omitted channel: every status except the validated 200 carries
     * no Hx headers in either tier. */
    static const char *const no_hx[BEL_HTTP_RESPONSE_HX_SLOTS] = {
        NULL, NULL, NULL, NULL};
    const char *hx[BEL_HTTP_RESPONSE_HX_SLOTS];
    int status;
    const char *body;
    size_t body_len;
    int json;
    const char *error;
    int i;

    if (out_len != NULL) {
        *out_len = 0;
    }
    for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
        hx[i] = resp != NULL ? resp->hx[i] : NULL;
    }
    if (resp == NULL) {
        return render_response(500, "application/json", NULL, NULL, NULL, 0, 1,
                               no_hx, out_len);
    }

    status = resp->status;
    body = resp->body;
    body_len = body != NULL ? resp->body_len : 0;
    json = resp->json || resp->body_type_json;
    error = resp->error != NULL ? resp->error : "internal";

    if (status == 204) {
        /* No body, no Content-Type, no Content-Length (RFC 9110). A Set-Cookie,
         * when present, is still a response header and is emitted. */
        return render_response(204, NULL, NULL, resp->set_cookie, NULL, 0, 0,
                               no_hx, out_len);
    }

    if (status == 201) {
        /* Defense in depth: a bad Location is a server bug, refused loud as a
         * 500 internal exactly as serve.go does. */
        if (!valid_location(resp->location)) {
            bel_buf b;
            char *wire;
            memset(&b, 0, sizeof b);
            if (build_error_body(&b, 500, "internal") != 0) {
                free(b.p);
                return NULL;
            }
            /* b.p already ends with '\n'; pass len-1 because render_response
             * appends the one newline. */
            wire = render_response(500, "application/json", NULL,
                                   resp->set_cookie, b.p, b.len - 1, 1, no_hx,
                                   out_len);
            free(b.p);
            return wire;
        }
        return render_response(201, "application/json", resp->location,
                               resp->set_cookie, body, body_len, 1, no_hx,
                               out_len);
    }

    if (status == 200) {
        const char *ct;
        /* writeRouteResult's defense-in-depth twin (C-parity increment 3b): a
         * bad Hx header value is a server bug, refused loud as the coarse 500
         * internal — never sanitized, never emitted, exactly like the 201's
         * invalid Location above. The mapper already refused its own values;
         * this is the boundary for a response built by hand. */
        for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
            if (hx[i] != NULL && !valid_header_value(hx[i])) {
                bel_buf b;
                char *wire;
                memset(&b, 0, sizeof b);
                if (build_error_body(&b, 500, "internal") != 0) {
                    free(b.p);
                    return NULL;
                }
                wire = render_response(500, "application/json", NULL,
                                       resp->set_cookie, b.p, b.len - 1, 1,
                                       no_hx, out_len);
                free(b.p);
                return wire;
            }
        }
        /* The derived Content-Type, never chosen by the route: an Hx fragment
         * outcome is text/html; a Reply/JSON shape is application/json; a
         * plain 200 value is text/plain canonical Render. */
        ct = resp->body_type_html ? "text/html; charset=utf-8"
             : json               ? "application/json"
                                  : "text/plain; charset=utf-8";
        return render_response(200, ct, NULL, resp->set_cookie, body, body_len,
                               1, hx, out_len);
    }

    /* Every other status is the coarse D-RESP error shape. */
    {
        bel_buf b;
        char *wire;
        memset(&b, 0, sizeof b);
        if (build_error_body(&b, status, error) != 0) {
            free(b.p);
            return NULL;
        }
        /* build_error_body ends with '\n'; render_response adds one more, so
         * pass the body without its final byte. */
        wire = render_response(status, "application/json", NULL,
                               resp->set_cookie, b.p, b.len - 1, 1, no_hx,
                               out_len);
        free(b.p);
        return wire;
    }
}

/* ------------------------------------------------------------------ */
/* C3-3b-i: the route dispatch                                        */
/* ------------------------------------------------------------------ */

/* The opaque session cookie name. It matches serve.go's serveCookieName, so a
 * token minted by either tier is addressed the same way by a client. */
#define BEL_ROUTE_COOKIE "belay_session"

/* Segment matching is bounded. A path with more segments than this cannot match
 * any table entry; the bound is far above a realistic route and keeps the
 * matcher allocation-light. */
#define BEL_ROUTE_MAX_SEGMENTS 128

/* The JSON body cap: a rendered route body is bounded like an inbound request
 * body, so a malformed/oversized value cannot grow the renderer without a
 * stated maximum. */
#define BEL_ROUTE_JSON_MAX BEL_HTTP_MAX_BODY

void bel_rt_http_response_free(bel_http_response *resp) {
    if (resp == NULL) {
        return;
    }
    free(resp->body_owned);
    free(resp->location_owned);
    free(resp->set_cookie_owned);
    free(resp->error_owned);
    resp->body_owned = NULL;
    resp->location_owned = NULL;
    resp->set_cookie_owned = NULL;
    resp->error_owned = NULL;
    {
        int i;
        for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
            free(resp->hx_owned[i]);
            resp->hx_owned[i] = NULL;
            /* The borrowed views named the freed bytes; drop them so a later
             * reader cannot reach them. */
            resp->hx[i] = NULL;
        }
    }
    resp->body_type_html = 0;
    /* The borrowed views named the freed bytes; drop them so a later reader
     * cannot reach them. */
    resp->body = NULL;
    resp->body_len = 0;
    resp->location = NULL;
    resp->set_cookie = NULL;
    resp->error = NULL;
}

static int bel_hex_val(int c) {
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

/* Length of a valid UTF-8 sequence at p (n bytes available), or 0 when the
 * bytes are not a well-formed scalar. Mirrors Go's utf8.DecodeRune, so an
 * invalid byte becomes one U+FFFD, never a raw ill-formed byte. */
static size_t bel_utf8_seq(const unsigned char *p, size_t n) {
    unsigned c = p[0];
    size_t len;
    size_t i;
    uint32_t cp;
    if (c < 0x80) {
        return 1;
    }
    if (c >= 0xc2 && c <= 0xdf) {
        len = 2;
        cp = c & 0x1f;
    } else if (c >= 0xe0 && c <= 0xef) {
        len = 3;
        cp = c & 0x0f;
    } else if (c >= 0xf0 && c <= 0xf4) {
        len = 4;
        cp = c & 0x07;
    } else {
        return 0;
    }
    if (len > n) {
        return 0;
    }
    for (i = 1; i < len; i++) {
        if ((p[i] & 0xc0) != 0x80) {
            return 0;
        }
        cp = (cp << 6) | (p[i] & 0x3f);
    }
    if (len == 2 && cp < 0x80) {
        return 0;
    }
    if (len == 3 && cp < 0x800) {
        return 0;
    }
    if (len == 4 && cp < 0x10000) {
        return 0;
    }
    if (cp >= 0xd800 && cp <= 0xdfff) {
        return 0;
    }
    if (cp > 0x10ffff) {
        return 0;
    }
    return len;
}

/* JSON-escape one string as encoding/json does: the short control escapes, the
 * HTML-safe `<`, `>`, `&`, U+2028/U+2029, `\u00XX` for the remaining controls,
 * and U+FFFD for each invalid UTF-8 byte. */
static int json_escape(bel_buf *b, const char *s) {
    const unsigned char *p = (const unsigned char *)(s == NULL ? "" : s);
    size_t n = strlen((const char *)p);
    size_t i = 0;
    if (buf_putc(b, '"') != 0) {
        return -1;
    }
    while (i < n) {
        unsigned char c = p[i];
        if (c < 0x80) {
            switch (c) {
            case '"':
                if (buf_puts(b, "\\\"") != 0) return -1;
                break;
            case '\\':
                if (buf_puts(b, "\\\\") != 0) return -1;
                break;
            case '\n':
                if (buf_puts(b, "\\n") != 0) return -1;
                break;
            case '\r':
                if (buf_puts(b, "\\r") != 0) return -1;
                break;
            case '\t':
                if (buf_puts(b, "\\t") != 0) return -1;
                break;
            case '\b':
                if (buf_puts(b, "\\b") != 0) return -1;
                break;
            case '\f':
                if (buf_puts(b, "\\f") != 0) return -1;
                break;
            case '<':
                if (buf_puts(b, "\\u003c") != 0) return -1;
                break;
            case '>':
                if (buf_puts(b, "\\u003e") != 0) return -1;
                break;
            case '&':
                if (buf_puts(b, "\\u0026") != 0) return -1;
                break;
            default:
                if (c < 0x20) {
                    if (buf_printf(b, "\\u%04x", (unsigned)c) != 0) return -1;
                } else if (buf_putc(b, (char)c) != 0) {
                    return -1;
                }
                break;
            }
            i++;
        } else {
            size_t len = bel_utf8_seq(p + i, n - i);
            if (len == 0) {
                if (buf_puts(b, "\\ufffd") != 0) return -1;
                i++;
            } else if (len == 3 && p[i] == 0xe2 && p[i + 1] == 0x80 &&
                       (p[i + 2] == 0xa8 || p[i + 2] == 0xa9)) {
                if (buf_puts(b, p[i + 2] == 0xa8 ? "\\u2028" : "\\u2029") != 0) {
                    return -1;
                }
                i += 3;
            } else {
                if (buf_append(b, (const char *)(p + i), len) != 0) return -1;
                i += len;
            }
        }
    }
    return buf_putc(b, '"');
}

static int field_name_cmp(const void *pa, const void *pb) {
    const bel_field *a = *(const bel_field *const *)pa;
    const bel_field *b = *(const bel_field *const *)pb;
    return strcmp(a->name == NULL ? "" : a->name, b->name == NULL ? "" : b->name);
}

/* A map key as a JSON object key: a String/Atom is its own text; every other
 * value keeps its canonical Render text (interp.RenderJSON's jsonKey). */
static int json_key(bel_gym *g, bel_buf *b, bel_val k) {
    if (k.tag == BEL_STRING || k.tag == BEL_ATOM) {
        return json_escape(b, k.s);
    }
    {
        bel_val s = bel_interp(g, k, 0, 0);
        return json_escape(b, s.s);
    }
}

/* One value as JSON, matching interp.RenderJSON:
 *   - Unit -> null; Int/Bool scalar; String/Atom JSON string;
 *   - List in order; Map in INSERTION order; Row keys SORTED; Record fields in
 *     DECLARATION order;
 *   - enums and opaque runtime values render their canonical text as a JSON
 *     string (no unrepresentable value ever enters the body unescaped). */
static int json_value(bel_gym *g, bel_buf *b, bel_val v) {
    int i;
    switch (v.tag) {
    case BEL_UNIT:
        return buf_puts(b, "null");
    case BEL_INT:
        return buf_printf(b, "%lld", (long long)v.i);
    case BEL_BOOL:
        return buf_puts(b, v.b ? "true" : "false");
    case BEL_STRING:
    case BEL_ATOM:
        return json_escape(b, v.s);
    case BEL_LIST:
        if (buf_putc(b, '[') != 0) {
            return -1;
        }
        for (i = 0; i < v.nitems; i++) {
            if (i > 0 && buf_putc(b, ',') != 0) {
                return -1;
            }
            if (json_value(g, b, v.items[i]) != 0) {
                return -1;
            }
        }
        return buf_putc(b, ']');
    case BEL_MAP:
        if (buf_putc(b, '{') != 0) {
            return -1;
        }
        for (i = 0; i < v.nmap; i++) {
            if (i > 0 && buf_putc(b, ',') != 0) {
                return -1;
            }
            if (json_key(g, b, v.keys[i]) != 0 ||
                buf_putc(b, ':') != 0 ||
                json_value(g, b, v.values[i]) != 0) {
                return -1;
            }
        }
        return buf_putc(b, '}');
    case BEL_ROW: {
        bel_field **sorted;
        if (v.nfields <= 0) {
            return buf_puts(b, "{}");
        }
        sorted = (bel_field **)calloc((size_t)v.nfields, sizeof *sorted);
        if (sorted == NULL) {
            return -1;
        }
        for (i = 0; i < v.nfields; i++) {
            sorted[i] = &v.fields[i];
        }
        qsort(sorted, (size_t)v.nfields, sizeof *sorted, field_name_cmp);
        if (buf_putc(b, '{') != 0) {
            free(sorted);
            return -1;
        }
        for (i = 0; i < v.nfields; i++) {
            if ((i > 0 && buf_putc(b, ',') != 0) ||
                json_escape(b, sorted[i]->name) != 0 ||
                buf_putc(b, ':') != 0 ||
                json_value(g, b, *sorted[i]->val) != 0) {
                free(sorted);
                return -1;
            }
        }
        free(sorted);
        return buf_putc(b, '}');
    }
    case BEL_RECORD:
        if (v.nfields <= 0) {
            return buf_puts(b, "{}");
        }
        if (buf_putc(b, '{') != 0) {
            return -1;
        }
        for (i = 0; i < v.nfields; i++) {
            if ((i > 0 && buf_putc(b, ',') != 0) ||
                json_escape(b, v.fields[i].name) != 0 ||
                buf_putc(b, ':') != 0 ||
                json_value(g, b, *v.fields[i].val) != 0) {
                return -1;
            }
        }
        return buf_putc(b, '}');
    default: {
        /* Enum, FsNode, AuditEntry, Cap, Principal, Session, Arena: the
         * canonical display text as a JSON string (RenderJSON's default). */
        bel_val s = bel_interp(g, v, 0, 0);
        return json_escape(b, s.s);
    }
    }
}

/* The bounded JSON document. Returns a malloc'd NUL-terminated body and its
 * length (excluding the NUL), or NULL when it would exceed BEL_ROUTE_JSON_MAX. */
char *bel_render_json(bel_gym *g, bel_val v, size_t *out_len) {
    bel_buf b;
    memset(&b, 0, sizeof b);
    b.limit = BEL_ROUTE_JSON_MAX;
    if (json_value(g, &b, v) != 0) {
        free(b.p);
        return NULL;
    }
    if (buf_reserve(&b, 1) != 0) {
        free(b.p);
        return NULL;
    }
    b.p[b.len] = '\0';
    if (out_len != NULL) {
        *out_len = b.len;
    }
    return b.p;
}

/* ------------------------------------------------------------------ */
/* The route matcher (serve.go's requestSegments + matchRoutePath)     */
/* ------------------------------------------------------------------ */

typedef struct bel_path_seg {
    const char *p;
    size_t n;
} bel_path_seg;

/* Copy the request-target without its query/fragment. The caller owns the
 * buffer; the returned length is the path portion. */
static char *request_path_copy(const bel_http_request *req, size_t *out_len) {
    size_t n = req->path_len;
    size_t i;
    char *copy;
    if (req->path == NULL) {
        n = 0;
    }
    for (i = 0; i < n; i++) {
        if (req->path[i] == '?' || req->path[i] == '#') {
            n = i;
            break;
        }
    }
    copy = (char *)malloc(n + 1);
    if (copy == NULL) {
        return NULL;
    }
    if (n > 0) {
        memcpy(copy, req->path, n);
    }
    copy[n] = '\0';
    if (out_len != NULL) {
        *out_len = n;
    }
    return copy;
}

/* Split a mutable path on '/' into (start,len) segments. One leading slash is
 * trimmed; an empty path has no segments. Returns (size_t)-1 when the segment
 * cap is exceeded. */
static size_t path_split(char *s, bel_path_seg *out, size_t max) {
    char *start;
    char *p;
    size_t n = 0;
    if (s == NULL) {
        return 0;
    }
    start = s;
    if (*start == '/') {
        start++;
    }
    if (*start == '\0') {
        return 0;
    }
    p = start;
    for (;;) {
        if (*p == '/' || *p == '\0') {
            if (n >= max) {
                return (size_t)-1;
            }
            out[n].p = start;
            out[n].n = (size_t)(p - start);
            n++;
            if (*p == '\0') {
                break;
            }
            start = p + 1;
        }
        p++;
    }
    return n;
}

/* Split a read-only pattern the same way (no decoding, no mutation). */
static size_t pattern_split(const char *s, bel_path_seg *out, size_t max) {
    const char *start;
    const char *p;
    size_t n = 0;
    if (s == NULL) {
        return 0;
    }
    start = s;
    if (*start == '/') {
        start++;
    }
    if (*start == '\0') {
        return 0;
    }
    p = start;
    for (;;) {
        if (*p == '/' || *p == '\0') {
            if (n >= max) {
                return (size_t)-1;
            }
            out[n].p = start;
            out[n].n = (size_t)(p - start);
            n++;
            if (*p == '\0') {
                break;
            }
            start = p + 1;
        }
        p++;
    }
    return n;
}

/* Percent-decode one segment in place. Mirrors url.PathUnescape: if any `%` is
 * not followed by two hex digits the WHOLE segment keeps its raw bytes (the Go
 * helper falls back to the raw segment on a decode error). Decoding only shrinks
 * the segment, so writing within its original bounds is safe and cannot forge a
 * new `/`. */
static void decode_segment(bel_path_seg *seg) {
    const char *src = seg->p;
    size_t n = seg->n;
    size_t i;
    size_t o = 0;
    for (i = 0; i < n; i++) {
        if (src[i] == '%') {
            if (i + 2 >= n || bel_hex_val(src[i + 1]) < 0 ||
                bel_hex_val(src[i + 2]) < 0) {
                return; /* invalid escape: keep the raw segment */
            }
            i += 2;
        }
    }
    for (i = 0; i < n;) {
        if (src[i] == '%') {
            ((char *)seg->p)[o++] =
                (char)((bel_hex_val(src[i + 1]) << 4) | bel_hex_val(src[i + 2]));
            i += 3;
        } else {
            ((char *)seg->p)[o++] = src[i++];
        }
    }
    seg->n = o;
}

/* Match one entry's pattern against the decoded request segments. On success,
 * fills the `:name` bindings in declaration-free segment order and returns 1. */
static int match_pattern(const bel_path_seg *actual, size_t nactual,
                         const bel_path_seg *pat, size_t npat,
                         bel_path_seg *bname, bel_path_seg *bval,
                         int *nbound) {
    size_t i;
    int nb = 0;
    if (npat != nactual) {
        return 0;
    }
    for (i = 0; i < npat; i++) {
        if (pat[i].n > 1 && pat[i].p[0] == ':') {
            if (actual[i].n == 0) {
                return 0;
            }
            if (nb >= BEL_ROUTE_MAX_SEGMENTS) {
                return 0;
            }
            bname[nb].p = pat[i].p + 1;
            bname[nb].n = pat[i].n - 1;
            bval[nb] = actual[i];
            nb++;
        } else if (pat[i].n != actual[i].n ||
                   memcmp(pat[i].p, actual[i].p, pat[i].n) != 0) {
            return 0;
        }
    }
    *nbound = nb;
    return 1;
}

static const bel_route_entry *match_entry(const bel_route_table *table,
                                          const bel_http_request *req,
                                          char *pathbuf,
                                          bel_path_seg *bname,
                                          bel_path_seg *bval, int *nbound) {
    bel_path_seg actual[BEL_ROUTE_MAX_SEGMENTS];
    bel_path_seg pat[BEL_ROUTE_MAX_SEGMENTS];
    size_t nactual;
    size_t i;
    int e;

    nactual = path_split(pathbuf, actual, BEL_ROUTE_MAX_SEGMENTS);
    if (nactual == (size_t)-1) {
        return NULL;
    }
    for (i = 0; i < nactual; i++) {
        decode_segment(&actual[i]);
    }
    for (e = 0; e < table->nentries; e++) {
        const bel_route_entry *entry = &table->entries[e];
        size_t npat;
        size_t mlen;
        if (entry->method == NULL) {
            continue;
        }
        mlen = strlen(entry->method);
        if (req->method == NULL || req->method_len != mlen ||
            memcmp(req->method, entry->method, mlen) != 0) {
            continue;
        }
        npat = pattern_split(entry->path, pat, BEL_ROUTE_MAX_SEGMENTS);
        if (npat == (size_t)-1) {
            continue;
        }
        if (match_pattern(actual, nactual, pat, npat, bname, bval, nbound)) {
            return entry;
        }
    }
    return NULL;
}

static int find_bound(const bel_path_seg *names, int n, const char *name) {
    size_t nl = strlen(name == NULL ? "" : name);
    int i;
    for (i = 0; i < n; i++) {
        if (names[i].n == nl &&
            memcmp(names[i].p, name == NULL ? "" : name, nl) == 0) {
            return i;
        }
    }
    return -1;
}

/* A NUL-terminated copy of one bound segment, or NULL. */
static char *bound_dup(const bel_path_seg *names, const bel_path_seg *vals,
                       int n, const char *name) {
    int i = find_bound(names, n, name);
    char *out;
    if (i < 0) {
        return NULL;
    }
    out = (char *)malloc(vals[i].n + 1);
    if (out == NULL) {
        return NULL;
    }
    memcpy(out, vals[i].p, vals[i].n);
    out[vals[i].n] = '\0';
    return out;
}

/* A strict 64-bit signed decimal, matching strconv.ParseInt(raw, 10, 64):
 * optional sign, digits only, no whitespace, no overflow. */
static int parse_int64(const char *s, int64_t *out) {
    const char *p = s == NULL ? "" : s;
    int neg = 0;
    int any = 0;
    uint64_t v = 0;
    if (*p == '+' || *p == '-') {
        neg = (*p == '-');
        p++;
    }
    while (*p >= '0' && *p <= '9') {
        unsigned d = (unsigned)(*p - '0');
        if (v > (UINT64_MAX - d) / 10) {
            return -1;
        }
        v = v * 10 + d;
        any = 1;
        p++;
    }
    if (!any || *p != '\0') {
        return -1;
    }
    if (neg) {
        if (v > (uint64_t)INT64_MAX + 1) {
            return -1;
        }
        *out = (v == (uint64_t)INT64_MAX + 1) ? INT64_MIN : -(int64_t)v;
    } else {
        if (v > (uint64_t)INT64_MAX) {
            return -1;
        }
        *out = (int64_t)v;
    }
    return 0;
}

/* ------------------------------------------------------------------ */
/* The body-binder arc, increment 2: the Content-Type gate and the      */
/* operator-log shapes                                                  */
/* ------------------------------------------------------------------ */

/* body_content_type_ok is jsonRequestContentTypeOK's compiled twin (the
 * ratified T-1 rule): an absent Content-Type is treated as JSON (many
 * clients omit it); an explicit `application/json`, compared
 * case-insensitively after `;parameters` are stripped and the media type is
 * trimmed, is accepted; any other explicit media type is refused with 415
 * rather than guessed. Bounded and allocation-free, on the borrowed header
 * view. A value mime.ParseMediaType would refuse (no '/' separator) is
 * refused too — never guessed. */
static int body_content_type_ok(const bel_http_request *req) {
    const bel_http_header *h;
    const char *v;
    size_t n;
    size_t start;
    size_t end;
    size_t i;
    static const char json_mt[] = "application/json";
    if (req == NULL) {
        return 1; /* no request view: the gate is not this layer's */
    }
    h = bel_rt_http_header(req, "Content-Type");
    if (h == NULL || h->value == NULL) {
        return 1; /* absent: JSON */
    }
    v = h->value;
    n = h->value_len;
    /* Trim OWS on both ends of the whole value. */
    start = 0;
    while (start < n && (v[start] == ' ' || v[start] == '\t')) {
        start++;
    }
    while (n > start && (v[n - 1] == ' ' || v[n - 1] == '\t')) {
        n--;
    }
    /* The media type is everything before the first ';'. */
    for (i = start; i < n; i++) {
        if (v[i] == ';') {
            break;
        }
    }
    end = i;
    while (end > start && (v[end - 1] == ' ' || v[end - 1] == '\t')) {
        end--;
    }
    if (end == start) {
        return 1; /* an empty value is the absent-header case */
    }
    /* mime.ParseMediaType refuses a media type without a '/' separator. */
    {
        int slash = 0;
        for (i = start; i < end; i++) {
            if (v[i] == '/') {
                slash = 1;
                break;
            }
        }
        if (!slash) {
            return 0;
        }
    }
    return ascii_ieq(v + start, end - start, json_mt, sizeof json_mt - 1);
}

/* body_refuse writes one body refusal's operator-log lines in the
 * interpreter's shapes — the anti-oracle rule: the diagnostic is
 * operator-only, the wire stays the coarse 400 `BadRequest.json` the caller
 * sets. Two shapes, read from the reference:
 *
 *   - a decode-level fault is ONE line, the readJSONBody derr shape:
 *     `belay serve: METHOD PATH: malformed: duplicate object key a` — the
 *     adapter decoder refused the whole document before any binding;
 *   - a bind-level fault is TWO lines, the run() shape: the E_RUNTIME code
 *     line, then the bodyFieldErr message — the body is bindRouteArgs's
 *     LAST parameter, so the fault resolves inside the run.
 */
static void body_refuse(const bel_route_entry *entry,
                        const bel_body_refusal *ref) {
    const char *method = entry->method != NULL ? entry->method : "?";
    const char *path = entry->path != NULL ? entry->path : "?";
    char label[512];
    char text[768];
    snprintf(label, sizeof label, "%s %s", method, path);
    bel_rt_body_fault_text(ref, label, text, sizeof text);
    if (bel_rt_body_fault_is_decode(ref->kind)) {
        fprintf(stderr, "belay serve: %s: %s\n", label, text);
        return;
    }
    fprintf(stderr, "belay serve: %s: E_RUNTIME\n", label);
    fprintf(stderr, "belay serve: %s\n", text);
}

/* ------------------------------------------------------------------ */
/* The D-RESP response mapping (interp.MapRouteResponse)               */
/* ------------------------------------------------------------------ */

typedef struct route_result {
    int status;
    int has_value;
    bel_val value;
    const char *error;
    const char *location;
    /* The mapping's JSON flag (interp's RouteResponse.JSON): a Reply outcome
     * renders its body as JSON regardless of the route kind; a Result.ok or a
     * plain 200 value renders text/plain canonical Render
     * (writeRouteResult's jsonBody = route body declared || resp.JSON; the
     * dispatcher applies the body-declared half after the mapping, since the
     * body declaration is a route fact the value alone cannot carry). */
    int json;
    /* C-parity increment 3b: the Hx fragment mapping (mapHxEnum). `html` is
     * the escaped-at-construction payload 0, taken verbatim; the closed
     * four-slot channel is payload-ordered like bel_http_response's (NULL =
     * that header omitted). The interpreter's writeRouteResult switches on
     * `resp.HTML != ""`, so an EMPTY html payload falls THROUGH to the plain
     * 200 shape with a nil value — text/plain `<nil>` on the wire, no HX-*
     * headers emitted even when the headers case filled them; `nil_body`
     * carries that exact fallthrough. */
    const char *html;
    const char *hx[BEL_HTTP_RESPONSE_HX_SLOTS];
    int nil_body;
    /* The operator-only log reason (RouteResponse.LogReason): a mapped refusal
     * names itself to the log and NEVER to the network body. The dispatcher
     * prints it with the route label (serve.go's LogReason line). */
    char log_reason[96];
} route_result;

/* The closed Hx header channel (hxHeaderFields, interp/route.go): each fixed
 * header name and its payload index in the `headers` case. The set is fixed —
 * a route can never reach an arbitrary header, so it cannot touch Set-Cookie,
 * Location, or Content-Type directly (the anti-oracle discipline the 201
 * Location validation already encodes). Slot order matches
 * bel_http_response's. */
static const struct {
    const char *key;
    int index;
} hx_field_slots[BEL_HTTP_RESPONSE_HX_SLOTS] = {
    {"HX-Trigger", 1},
    {"HX-Redirect", 2},
    {"HX-Push-Url", 3},
    {"HX-Retarget", 4},
};

static bel_val enum_payload(bel_val v, int i) {
    if (v.tag == BEL_ENUM && i >= 0 && i < v.nitems) {
        return v.items[i];
    }
    return bel_unit(NULL);
}

static const char *enum_payload_string(bel_val v, int i) {
    bel_val p = enum_payload(v, i);
    return p.tag == BEL_STRING ? p.s : "";
}

static int enum_is(bel_val v, const char *type, const char *cas) {
    return v.tag == BEL_ENUM && v.type_name != NULL && v.case_name != NULL &&
           strcmp(v.type_name, type) == 0 && strcmp(v.case_name, cas) == 0;
}

static void map_route_err(bel_val p, route_result *rr) {
    memset(rr, 0, sizeof *rr);
    rr->status = 500;
    rr->error = "internal";
    if (p.tag == BEL_ENUM && p.type_name != NULL && p.case_name != NULL) {
        const char *t = p.type_name;
        const char *c = p.case_name;
        if (strcmp(t, "AuthError") == 0) {
            if (strcmp(c, "denied") == 0) {
                rr->status = 401;
                rr->error = "AuthError.denied";
            } else if (strcmp(c, "expired") == 0) {
                rr->status = 401;
                rr->error = "AuthError.expired";
            } else if (strcmp(c, "csrf") == 0) {
                rr->status = 403;
                rr->error = "AuthError.csrf";
            }
        } else if (strcmp(t, "LookupError") == 0 && strcmp(c, "missing") == 0) {
            rr->status = 404;
            rr->error = "LookupError.missing";
        } else if (strcmp(t, "DbError") == 0 &&
                   (strcmp(c, "conflict") == 0 || strcmp(c, "stale") == 0)) {
            rr->status = 409;
            rr->error = "Conflict";
        }
    }
}

/* mapHxEnum (interp/route.go): the closed Hx fragment vocabulary. The html
 * payload was already escaped at construction (the checker's rule), so the
 * runtime takes it verbatim. Each non-empty HX-* value is re-validated here as
 * defense in depth — a bad value is a hand-built program (a server bug),
 * refused loud as the coarse 500 with an operator-only log reason naming the
 * header, never sanitized and never emitted. An EMPTY html payload falls
 * through to the plain-200 nil shape, exactly as writeRouteResult's
 * `resp.HTML != ""` switch does (the nil fallthrough carries no HX-* headers
 * even when the headers case filled them). */
static void map_hx_enum(bel_val v, route_result *rr) {
    const char *html = enum_payload_string(v, 0);
    const char *c = v.case_name == NULL ? "" : v.case_name;
    int i;
    if (strcmp(c, "fragment") != 0 && strcmp(c, "headers") != 0) {
        rr->status = 500;
        rr->error = "internal";
        rr->has_value = 0;
        return;
    }
    if (strcmp(c, "headers") == 0) {
        for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
            const char *value = enum_payload_string(v, hx_field_slots[i].index);
            if (value[0] == '\0') {
                continue; /* an empty payload is that header omitted */
            }
            if (!valid_header_value(value)) {
                memset(rr, 0, sizeof *rr);
                rr->status = 500;
                rr->error = "internal";
                snprintf(rr->log_reason, sizeof rr->log_reason,
                         "Hx.headers(%s) carries a control byte",
                         hx_field_slots[i].key);
                return;
            }
            rr->hx[i] = value;
        }
    }
    if (html[0] == '\0') {
        /* writeRouteResult's fallthrough: HTML == "" is the plain-200 nil
         * shape (text/plain `<nil>`), not an empty text/html body. */
        rr->nil_body = 1;
        return;
    }
    rr->html = html;
}

/* Map one route value through D-RESP. A non-Result, non-Reply value is a 200
 * body. A conflict/unprocessable reason is operator-only and never enters the
 * outward body (the anti-oracle rule). */
static void map_route_value(bel_val v, route_result *rr) {
    memset(rr, 0, sizeof *rr);
    rr->status = 200;
    rr->has_value = 1;
    rr->value = v;
    if (v.tag == BEL_ENUM && v.type_name != NULL) {
        if (strcmp(v.type_name, "Result") == 0) {
            if (enum_is(v, "Result", "ok")) {
                rr->value = enum_payload(v, 0);
            } else if (enum_is(v, "Result", "err")) {
                map_route_err(enum_payload(v, 0), rr);
            } else {
                rr->status = 500;
                rr->error = "internal";
                rr->has_value = 0;
            }
            return;
        }
        if (strcmp(v.type_name, "Reply") == 0) {
            const char *c = v.case_name == NULL ? "" : v.case_name;
            if (strcmp(c, "ok") == 0) {
                rr->status = 200;
                rr->value = enum_payload(v, 0);
                rr->json = 1;
            } else if (strcmp(c, "created") == 0) {
                rr->status = 201;
                rr->value = enum_payload(v, 0);
                rr->location = enum_payload_string(v, 1);
                rr->json = 1;
            } else if (strcmp(c, "no_content") == 0) {
                rr->status = 204;
                rr->has_value = 0;
                rr->json = 1;
            } else if (strcmp(c, "conflict") == 0) {
                rr->status = 409;
                rr->error = "Conflict";
                rr->has_value = 0;
                rr->json = 1;
            } else if (strcmp(c, "unprocessable") == 0) {
                rr->status = 422;
                rr->error = "Unprocessable";
                rr->has_value = 0;
                rr->json = 1;
            } else if (strcmp(c, "err") == 0) {
                map_route_err(enum_payload(v, 0), rr);
                rr->json = 1;
            } else {
                rr->status = 500;
                rr->error = "internal";
                rr->has_value = 0;
            }
            return;
        }
        if (strcmp(v.type_name, "Hx") == 0) {
            /* mapHxEnum: the closed fragment vocabulary maps to a text/html
             * body plus the fixed HX-* channel (C-parity increment 3b). */
            rr->has_value = 0;
            map_hx_enum(v, rr);
            return;
        }
    }
}

/* ------------------------------------------------------------------ */
/* The dispatcher                                                     */
/* ------------------------------------------------------------------ */

static void set_owned_error(bel_http_response *resp, int status,
                            const char *msg) {
    bel_rt_http_response_free(resp);
    resp->status = status;
    if (msg != NULL) {
        char *copy = strdup(msg);
        if (copy != NULL) {
            resp->error_owned = copy;
            resp->error = copy;
            return;
        }
    }
    resp->error = "internal";
}

/* Bind one declared parameter. Returns 0 on success and -1 on a client fault
 * (reported through *bad as "BadRequest.parameter"). `bname`/`bval` carry the
 * path bindings; `row`/`have_row` carry the resolved session. */
static int bind_param(bel_gym *g, const bel_route_param *p,
                      const bel_path_seg *bname, const bel_path_seg *bval,
                      int nbound, const bel_session_row *row, int have_row,
                      bel_val *out) {
    char *raw;
    int bad = 0;
    switch (p->kind) {
    case BEL_PARAM_STRING:
        raw = bound_dup(bname, bval, nbound, p->name);
        *out = bel_string(NULL, raw == NULL ? "" : raw);
        free(raw);
        return 0;
    case BEL_PARAM_INT: {
        int64_t n = 0;
        raw = bound_dup(bname, bval, nbound, p->name);
        if (raw == NULL || parse_int64(raw, &n) != 0) {
            bad = 1;
        }
        free(raw);
        if (bad) {
            return -1;
        }
        *out = bel_int(NULL, n);
        return 0;
    }
    case BEL_PARAM_BOOL:
        raw = bound_dup(bname, bval, nbound, p->name);
        if (raw != NULL && strcmp(raw, "true") == 0) {
            *out = bel_bool(NULL, 1);
        } else if (raw != NULL && strcmp(raw, "false") == 0) {
            *out = bel_bool(NULL, 0);
        } else {
            bad = 1;
        }
        free(raw);
        return bad ? -1 : 0;
    case BEL_PARAM_PRINCIPAL:
        if (g == NULL || !have_row) {
            return -1;
        }
        *out = bel_rt_principal_mint_session(
            g, row->role == NULL ? "" : row->role,
            row->user == NULL ? "" : row->user,
            row->school == NULL ? "" : row->school, row->write,
            row->expires_at);
        return 0;
    case BEL_PARAM_SESSION:
        if (have_row) {
            *out = bel_session(NULL, row->role == NULL ? "" : row->role,
                               row->user == NULL ? "" : row->user, row->write,
                               row->expires_at);
        } else {
            *out = bel_session(NULL, "Guest", "", 0, 0);
        }
        return 0;
    case BEL_PARAM_CAP:
        *out = bel_cap(NULL, p->cap_kind == NULL ? "" : p->cap_kind,
                       p->cap_label == NULL ? "" : p->cap_label);
        return 0;
    default:
        *out = bel_unit(NULL);
        return 0;
    }
}

int bel_rt_serve_route_dispatch(bel_gym *g, const bel_http_request *request,
                                const bel_route_table *table,
                                bel_http_response *resp) {
    char *pathbuf = NULL;
    bel_path_seg bname[BEL_ROUTE_MAX_SEGMENTS];
    bel_path_seg bval[BEL_ROUTE_MAX_SEGMENTS];
    int nbound = 0;
    const bel_route_entry *entry;
    char *token = NULL;
    bel_session_row row;
    int have_row = 0;
    const char *resolve_status = NULL;
    bel_val *vals = NULL;
    bel_val outv;
    route_result rr;
    char *body = NULL;
    size_t body_len = 0;
    int i;

    if (resp == NULL) {
        return -1;
    }
    memset(resp, 0, sizeof *resp);
    if (request == NULL || table == NULL || table->entries == NULL) {
        set_owned_error(resp, 500, "internal");
        return 0;
    }
    memset(&row, 0, sizeof row);

    /* AP-2b-ii: the identity/session dispatch context, per request. The gym
     * borrows the serve store; the previous request's side-channel token is
     * cleared so it can never leak across requests, and `request_token` is set
     * once the cookie is read below. */
    if (g != NULL) {
        g->sessions = table->sessions;
        if (g->login_token != NULL) {
            free(g->login_token);
            g->login_token = NULL;
        }
        g->request_token = NULL;
    }

    pathbuf = request_path_copy(request, NULL);
    if (pathbuf == NULL) {
        set_owned_error(resp, 500, "internal");
        return 0;
    }

    entry = match_entry(table, request, pathbuf, bname, bval, &nbound);
    if (entry == NULL) {
        /* serve.go's handle: an unknown method/path is a coarse 404, never a
         * route inventory or a method list. */
        set_owned_error(resp, 404, "LookupError.missing");
        free(pathbuf);
        return 0;
    }

    /* The session preflight. Resolving the cookie is transport, and a route
     * with no Principal needs no store at all. */
    if (table->sessions != NULL) {
        token = bel_rt_cookie_get(request, BEL_ROUTE_COOKIE);
    }
    if (g != NULL) {
        /* Runtime knowledge only: the tokenless Session/logout/principal path
         * needs the presented token, which the program can never read. */
        g->request_token = token;
    }
    if (table->sessions != NULL && token != NULL) {
        resolve_status = bel_rt_session_resolve(
            table->sessions, token, g != NULL ? bel_now_millis(g) : 0, &row);
        if (resolve_status != NULL && resolve_status[0] == '\0') {
            have_row = 1;
        }
    }

    if (entry->needs_principal) {
        const char *fail = NULL;
        int fail_status = 401;
        if (table->sessions == NULL || token == NULL) {
            fail = "AuthError.denied";
        } else if (!have_row) {
            fail = (resolve_status != NULL &&
                    strcmp(resolve_status, "expired") == 0)
                       ? "AuthError.expired"
                       : "AuthError.denied";
        } else {
            /* The principalFailure port: a wrong role is denied (401); a live
             * session missing a required write bit is csrf (403). */
            for (i = 0; i < entry->nparams; i++) {
                const bel_route_param *p = &entry->params[i];
                if (p->kind != BEL_PARAM_PRINCIPAL) {
                    continue;
                }
                if (row.role == NULL ||
                    strcmp(row.role, p->role == NULL ? "" : p->role) != 0) {
                    fail = "AuthError.denied";
                    break;
                }
                if (p->write && !row.write) {
                    fail = "AuthError.csrf";
                    fail_status = 403;
                    break;
                }
            }
        }
        if (fail != NULL) {
            set_owned_error(resp, fail_status, fail);
            free(token);
            free(pathbuf);
            return 0;
        }
    }

    /* AP-3: the freshness window. A route with `requires fresh(p, window)`
     * refuses a presented session that is not recent: no live session, or a
     * session older than the window, is 403 AuthError.stale (the re-auth is the
     * repair). The session's `created` is the last full-authentication instant;
     * rotation preserves it. */
    if (entry->fresh_window > 0) {
        int stale = 0;
        if (table->sessions == NULL || !have_row) {
            stale = 1;
        } else if (bel_now_millis(g) - row.created > entry->fresh_window) {
            stale = 1;
        }
        if (stale) {
            set_owned_error(resp, 403, "AuthError.stale");
            free(token);
            free(pathbuf);
            return 0;
        }
    }

    /* The body-binder arc, increment 2: the Content-Type gate. It sits after
     * the preflight/freshness gates and before any parameter binding, exactly
     * as handle() refuses before readJSONBody: an explicit non-JSON media
     * type is 415 `UnsupportedMediaType`, never guessed; an absent header is
     * treated as JSON. No operator log line: the coarse refusal is the whole
     * observable (the interp logs nothing here either). */
    if (entry->body_schema != NULL && !body_content_type_ok(request)) {
        set_owned_error(resp, 415, "UnsupportedMediaType");
        free(token);
        free(pathbuf);
        return 0;
    }

    /* Bind every declared parameter in declaration order. A bad typed value is
     * a client fault, never a 500. The body binder runs FIRST so a
     * decode-level body fault keeps the decode-first precedence (the interp
     * decodes the whole body before bindRouteArgs binds any parameter), while
     * a BIND-level fault — the synthetic `body` is bindRouteArgs's LAST
     * parameter — is deferred and resolves only after the parameters bound. */
    int nvals = entry->nparams;
    if (entry->body_schema != NULL) {
        /* The body-binder arc: the declared JSON body is the LAST parameter —
         * the synthetic `body` binding order interp/program.go appends — so
         * the emitted wrapper forwards it positionally. */
        nvals += 1;
    }
    if (nvals > 0) {
        vals = (bel_val *)calloc((size_t)nvals, sizeof *vals);
        if (vals == NULL) {
            set_owned_error(resp, 500, "internal");
            free(token);
            free(pathbuf);
            return 0;
        }
    }
    bel_body_refusal br;
    memset(&br, 0, sizeof br);
    int body_failed = 0;
    if (entry->body_schema != NULL) {
        /* The schema-directed body binder (design §2). Both fault classes
         * answer the JSON-body 400 literal — the body is a separate
         * namespace from the typed path/query parameters'
         * `BadRequest.parameter`, never collapsed with it. The oversized
         * gate (413) is the HTTP parse layer's own refusal; this binder
         * never sees an over-cap body. */
        if (bel_rt_body_bind(entry->body_schema,
                             request->body != NULL ? request->body : "",
                             request->body_len, &vals[entry->nparams],
                             &br) != 0) {
            if (bel_rt_body_fault_is_decode(br.kind)) {
                /* Decode-level: the adapter decoder's refusal — it beat the
                 * params because the decode is done before binding starts. */
                body_refuse(entry, &br);
                set_owned_error(resp, 400, "BadRequest.json");
                free(vals);
                free(token);
                free(pathbuf);
                return 0;
            }
            body_failed = 1; /* deferred: the body is the LAST parameter */
        }
    }
    for (i = 0; i < entry->nparams; i++) {
        if (bind_param(g, &entry->params[i], bname, bval, nbound, &row, have_row,
                       &vals[i]) != 0) {
            set_owned_error(resp, 400, "BadRequest.parameter");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
    }
    if (body_failed) {
        /* Bind-level: the body's fault resolves after the parameters (its
         * binding order), so a parameter fault still wins over it. */
        body_refuse(entry, &br);
        set_owned_error(resp, 400, "BadRequest.json");
        free(vals);
        free(token);
        free(pathbuf);
        return 0;
    }

    if (entry->handler == NULL) {
        set_owned_error(resp, 500, "internal");
        free(vals);
        free(token);
        free(pathbuf);
        return 0;
    }
    outv = entry->handler(g, vals, nvals);
    map_route_value(outv, &rr);
    /* The JSON response flag (design §1): a body-declaring route's 200 is
     * application/json — writeRouteResult's `jsonBody = route body declared
     * || resp.JSON`. The body declaration is a route fact the value alone
     * cannot carry, so the dispatcher applies it here. */
    if (entry->body_schema != NULL) {
        rr.json = 1;
    }

    /* T-2: an operator-only log reason is written to the log here and NEVER
     * enters the network body (the anti-oracle rule) — serve.go's LogReason
     * line, the compiled tier's one copy. */
    if (rr.log_reason[0] != '\0') {
        fprintf(stderr, "belay serve: %s %s: %s\n",
                entry->method != NULL ? entry->method : "?",
                entry->path != NULL ? entry->path : "?", rr.log_reason);
    }

    /* The Hx fragment body (C-parity increment 3b): the checker escaped the
     * payload at construction, so the runtime takes it verbatim, bounded by
     * the same cap as the rendered bodies — an oversized fragment is a server
     * fault, refused as the coarse 500. The closed four-slot channel rides
     * along; a 500 from a bad value carries neither body nor channel. */
    if (rr.status == 200 && rr.html != NULL) {
        size_t n = strlen(rr.html);
        int bad = 0;
        if (n > BEL_ROUTE_JSON_MAX) {
            bad = 1;
        }
        if (!bad) {
            char *copy = strdup(rr.html);
            if (copy == NULL) {
                bad = 1;
            } else {
                resp->body_owned = copy;
                resp->body = copy;
                resp->body_len = n;
                resp->body_type_html = 1;
            }
        }
        if (!bad) {
            for (i = 0; i < BEL_HTTP_RESPONSE_HX_SLOTS; i++) {
                char *copy;
                if (rr.hx[i] == NULL) {
                    continue;
                }
                copy = strdup(rr.hx[i]);
                if (copy == NULL) {
                    bad = 1;
                    break;
                }
                resp->hx_owned[i] = copy;
                resp->hx[i] = copy;
            }
        }
        if (bad) {
            set_owned_error(resp, 500, "internal");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
    } else if (rr.status == 200 && rr.nil_body) {
        /* writeRouteResult's `resp.HTML != ""` fallthrough: an EMPTY html
         * payload is the plain-200 nil shape — text/plain `<nil>` — with no
         * HX-* channel even when the headers case filled one (the borrowed
         * literal needs no owned copy). */
        resp->body = "<nil>";
        resp->body_len = 5;
    } else if ((rr.status == 200 || rr.status == 201) && rr.has_value) {
        if (rr.json) {
            body = bel_render_json(g, rr.value, &body_len);
        } else {
            body = bel_render_canon(rr.value, &body_len);
            /* The plain body is bounded by the same cap as the JSON one: an
             * oversized render is a server fault, refused as the coarse 500. */
            if (body != NULL && body_len > BEL_ROUTE_JSON_MAX) {
                free(body);
                body = NULL;
            }
        }
        if (body == NULL) {
            set_owned_error(resp, 500, "internal");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
        resp->body_owned = body;
        resp->body = body;
        resp->body_len = body_len;
        resp->json = rr.json;
        body = NULL; /* ownership moved to resp */
    }

    resp->status = rr.status;
    if (rr.status == 201 && rr.location != NULL) {
        char *loc = strdup(rr.location);
        if (loc == NULL) {
            set_owned_error(resp, 500, "internal");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
        resp->location_owned = loc;
        resp->location = loc;
        resp->json = 1;
    }

    /* Login shape: a guest-accepting route whose 200 value is a Session sets the
     * cookie. AP-2b-ii: prefer the request-scoped side-channel token that
     * `identity.login` minted for THIS request (last-mint-wins); fall back to
     * the legacy rotate/mint-from-value shape for a hand-built handler that
     * returns a bare Session. The token stays server-side; it never enters the
     * value model (D-SESS), and the app never sees it (A-S4: the kernel issues
     * the token, the transport carries it). */
    if (rr.status == 200 && rr.has_value && rr.value.tag == BEL_SESSION &&
        entry->accepts_guest && table->sessions != NULL) {
        bel_session_row srow;
        char *fresh = NULL;
        char *cookie = NULL;
        if (g != NULL && g->login_token != NULL) {
            fresh = g->login_token;
            g->login_token = NULL; /* consumed: ownership moves to `fresh` */
        } else {
            memset(&srow, 0, sizeof srow);
            srow.role = rr.value.s == NULL ? "" : rr.value.s;
            srow.user = rr.value.label == NULL ? "" : rr.value.label;
            srow.school = "";
            srow.write = (uint8_t)(rr.value.b != 0);
            /* F-E: mint an HONEST record, not the legacy zero-record. The
             * emitted login mints via the side channel; this fallback is for a
             * hand-built table returning a bare Session, and it must still
             * carry a real created instant, lineage, and the gym's dual TTLs. */
            if (g != NULL) {
                int64_t now = bel_now_millis(g);
                srow.lineage = g->lineage_next++;
                srow.created = now;
                srow.idle_ttl = g->session_idle_ttl;
                srow.idle_expires_at = srow.idle_ttl > 0 ? now + srow.idle_ttl : 0;
                srow.expires_at = g->session_ttl > 0 ? now + g->session_ttl : 0;
            } else {
                srow.expires_at = rr.value.i;
            }
            if (token != NULL) {
                fresh = bel_rt_session_rotate(table->sessions, token);
            }
            if (fresh == NULL) {
                fresh = bel_rt_session_mint(table->sessions, &srow);
            }
        }
        if (fresh == NULL) {
            set_owned_error(resp, 500, "internal");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
        cookie = bel_rt_cookie_render(BEL_ROUTE_COOKIE, fresh);
        free(fresh);
        if (cookie == NULL) {
            set_owned_error(resp, 500, "internal");
            free(vals);
            free(token);
            free(pathbuf);
            return 0;
        }
        resp->set_cookie_owned = cookie;
        resp->set_cookie = cookie;
    } else if (rr.status != 200 && rr.status != 201 && rr.status != 204) {
        set_owned_error(resp, rr.status, rr.error != NULL ? rr.error : "internal");
    }

    /* A login minted but the body did not yield a 200 Session (e.g. it returned
     * an error after logging in): drop the unconsumed side-channel token so it
     * cannot leak into the next request. Its store slot is left to normal
     * expiry/reclamation, exactly as a mint whose cookie is never delivered. */
    if (g != NULL) {
        if (g->login_token != NULL) {
            free(g->login_token);
            g->login_token = NULL;
        }
        g->request_token = NULL;
    }

    free(vals);
    free(token);
    free(pathbuf);
    return 0;
}

/* ------------------------------------------------------------------ */
/* The serialized listener                                             */
/* ------------------------------------------------------------------ */

struct bel_serve_server {
    int fd;
    int port;
    volatile sig_atomic_t stop;
    bel_serve_dispatch dispatch;
    void *ctx;
    char *buf;
    size_t bufcap;
    /* C3-4b: the stream tick. `tick` runs at the top of each poll iteration,
     * before the listener is polled, so the loop is never starved by accepts.
     * `tick_done` latches the hook's nonzero return: the runtime stops calling
     * it but the listener keeps running, because a loop Shutdown ends the
     * stream, not the server. */
    bel_serve_tick_fn tick;
    void *tick_ctx;
    int tick_done;
};

static volatile sig_atomic_t bel_serve_signal_stop = 0;

static void bel_serve_signal_handler(int signo) {
    (void)signo;
    bel_serve_signal_stop = 1;
}

void bel_rt_serve_install_signal_handlers(void) {
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_handler = bel_serve_signal_handler;
    sigemptyset(&sa.sa_mask);
    sa.sa_flags = 0; /* no SA_RESTART: poll returns EINTR and the flag is read */
    (void)sigaction(SIGINT, &sa, NULL);
    (void)sigaction(SIGTERM, &sa, NULL);
    (void)signal(SIGPIPE, SIG_IGN);
}

static int sockaddr_is_loopback(const struct sockaddr *sa) {
    if (sa == NULL) {
        return 0;
    }
    if (sa->sa_family == AF_INET) {
        const struct sockaddr_in *in = (const struct sockaddr_in *)sa;
        return ((ntohl(in->sin_addr.s_addr) >> 24) & 0xff) == 127;
    }
    if (sa->sa_family == AF_INET6) {
        const struct sockaddr_in6 *in6 = (const struct sockaddr_in6 *)sa;
        return IN6_IS_ADDR_LOOPBACK(&in6->sin6_addr) ? 1 : 0;
    }
    return 0;
}

static int bound_port(int fd) {
    struct sockaddr_storage ss;
    socklen_t slen = sizeof ss;
    memset(&ss, 0, sizeof ss);
    if (getsockname(fd, (struct sockaddr *)&ss, &slen) != 0) {
        return -1;
    }
    if (ss.ss_family == AF_INET) {
        return (int)ntohs(((const struct sockaddr_in *)&ss)->sin_port);
    }
    if (ss.ss_family == AF_INET6) {
        return (int)ntohs(((const struct sockaddr_in6 *)&ss)->sin6_port);
    }
    return -1;
}

bel_serve_server *bel_rt_serve_open(const char *host, int port,
                                    bel_serve_dispatch dispatch, void *ctx) {
    char portstr[16];
    struct addrinfo hints;
    struct addrinfo *res = NULL;
    struct addrinfo *rp;
    bel_serve_server *srv = NULL;
    int fd = -1;
    int gai;
    int one = 1;

    if (dispatch == NULL || port < 0 || port > 65535) {
        errno = EINVAL;
        return NULL;
    }
    if (host == NULL) {
        host = "127.0.0.1";
    }
    (void)snprintf(portstr, sizeof portstr, "%d", port);

    memset(&hints, 0, sizeof hints);
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = SOCK_STREAM;
    hints.ai_flags = AI_NUMERICSERV;
    gai = getaddrinfo(host, portstr, &hints, &res);
    if (gai != 0) {
        errno = EADDRNOTAVAIL;
        return NULL;
    }

    for (rp = res; rp != NULL; rp = rp->ai_next) {
        if (!sockaddr_is_loopback(rp->ai_addr)) {
            continue; /* RUN-2 v1: loopback only, checked at the sockaddr */
        }
        fd = socket(rp->ai_family, rp->ai_socktype, rp->ai_protocol);
        if (fd < 0) {
            continue;
        }
        (void)setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
        if (bind(fd, rp->ai_addr, rp->ai_addrlen) == 0) {
            break;
        }
        close(fd);
        fd = -1;
    }
    freeaddrinfo(res);

    if (fd < 0) {
        errno = EADDRNOTAVAIL;
        return NULL;
    }
    if (listen(fd, BEL_SERVE_BACKLOG) != 0) {
        close(fd);
        return NULL;
    }

    srv = (bel_serve_server *)calloc(1, sizeof *srv);
    if (srv == NULL) {
        close(fd);
        return NULL;
    }
    srv->bufcap = BEL_HTTP_MAX_REQUEST;
    srv->buf = (char *)malloc(srv->bufcap);
    if (srv->buf == NULL) {
        close(fd);
        free(srv);
        return NULL;
    }
    srv->fd = fd;
    srv->port = bound_port(fd);
    srv->dispatch = dispatch;
    srv->ctx = ctx;
    (void)signal(SIGPIPE, SIG_IGN);
    return srv;
}

int bel_rt_serve_port(const bel_serve_server *srv) {
    return srv != NULL ? srv->port : -1;
}

void bel_rt_serve_stop(bel_serve_server *srv) {
    if (srv != NULL) {
        srv->stop = 1;
    }
}

void bel_rt_serve_set_tick(bel_serve_server *srv, bel_serve_tick_fn hook,
                           void *ctx) {
    if (srv == NULL) {
        return;
    }
    /* A set (or clear) starts a fresh stream: the latch belongs to the hook it
     * was armed for, never to a later one. Passing NULL clears both the hook
     * and its context. */
    srv->tick = hook;
    srv->tick_ctx = hook != NULL ? ctx : NULL;
    srv->tick_done = 0;
}

void bel_rt_serve_free(bel_serve_server *srv) {
    if (srv == NULL) {
        return;
    }
    if (srv->fd >= 0) {
        close(srv->fd);
        srv->fd = -1;
    }
    free(srv->buf);
    free(srv);
}

static void set_io_timeouts(int fd) {
    struct timeval rv;
    struct timeval sv;
    rv.tv_sec = BEL_SERVE_RECV_TIMEOUT_S;
    rv.tv_usec = 0;
    sv.tv_sec = BEL_SERVE_SEND_TIMEOUT_S;
    sv.tv_usec = 0;
    (void)setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &rv, sizeof rv);
    (void)setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &sv, sizeof sv);
}

static int send_all(int fd, const char *p, size_t n) {
    size_t off = 0;
    while (off < n) {
        ssize_t w = send(fd, p + off, n - off, 0);
        if (w < 0) {
            if (errno == EINTR) {
                continue;
            }
            return -1;
        }
        if (w == 0) {
            return -1;
        }
        off += (size_t)w;
    }
    return 0;
}

/* Render and send one response. A formatting failure is silent (the connection
 * is closed); the process is short-lived and the request path has no log sink
 * until C3-3. */
static void send_response(int fd, const bel_http_response *resp) {
    size_t len = 0;
    char *wire = bel_rt_serve_format_response(resp, &len);
    if (wire == NULL) {
        return;
    }
    (void)send_all(fd, wire, len);
    free(wire);
}

/* A parse failure's coarse response, matching the interpreter's D-RESP shape. */
static void send_parse_error(int fd, int parse_result) {
    bel_http_response resp;
    memset(&resp, 0, sizeof resp);
    if (parse_result == BEL_HTTP_PARSE_TOO_LARGE) {
        resp.status = 413;
        resp.error = "PayloadTooLarge";
    } else {
        resp.status = 400;
        resp.error = "BadRequest";
    }
    send_response(fd, &resp);
}

static void serve_connection(bel_serve_server *srv, int fd) {
    size_t used = 0;
    bel_http_header headers[BEL_HTTP_MAX_HEADERS];
    bel_http_request req;

    for (;;) {
        size_t consumed = 0;
        int parsed = bel_rt_http_parse(srv->buf, used, &req, headers,
                                       BEL_HTTP_MAX_HEADERS, &consumed);
        if (parsed >= 0) {
            bel_http_response resp;
            memset(&resp, 0, sizeof resp);
            if (srv->dispatch(srv->ctx, &req, &resp) != 0) {
                /* The dispatcher could not answer; a borrowed literal is the
                 * caller's coarse 500 (no owned string to release). */
                resp.status = 500;
                resp.error = "internal";
            }
            send_response(fd, &resp);
            bel_rt_http_response_free(&resp);
            return;
        }
        if (parsed != BEL_HTTP_PARSE_INCOMPLETE) {
            send_parse_error(fd, parsed);
            return;
        }
        if (used == srv->bufcap) {
            send_parse_error(fd, BEL_HTTP_PARSE_TOO_LARGE);
            return;
        }
        {
            ssize_t n = recv(fd, srv->buf + used, srv->bufcap - used, 0);
            if (n < 0) {
                if (errno == EINTR) {
                    continue;
                }
                return; /* timeout or peer error: close quietly */
            }
            if (n == 0) {
                if (used > 0) {
                    send_parse_error(fd, BEL_HTTP_PARSE_MALFORMED);
                }
                return;
            }
            used += (size_t)n;
        }
    }
}

/* C3-4c: THE PINNED STARTUP ORDER. A compiled serve initializes the gym, then
 * binds and listens (bel_rt_serve_open), then confines ITSELF
 * (bel_rt_self_confine), and only then enters this accept loop. The order is
 * load-bearing twice:
 *
 *   - bind BEFORE confine: the listener already exists, so the ruleset needs
 *     no bind-port rule. accept/recv/send are not file operations Landlock
 *     restricts, so a socket created before the ruleset keeps working under
 *     it. This is also why the compiled tier needs no ABI >= 4 network rule.
 *   - confine BEFORE the first accept: the ruleset is fixed before a single
 *     request byte is parsed or dispatched, so no handler can race the
 *     confinement.
 *
 * The generated route-serve main wires the middle call and refuses to enter
 * this loop when bel_rt_self_confine failed. The TCP loopback-only policy is
 * this unit's (bel_rt_serve_open); the confinement is the caller's, because
 * only the caller knows the binary path and the writable scratch root. */
int bel_rt_serve_run(bel_serve_server *srv) {
    if (srv == NULL || srv->fd < 0) {
        errno = EINVAL;
        return -1;
    }
    while (!srv->stop && !bel_serve_signal_stop) {
        struct pollfd pfd;
        int pr;
        int c;
        /* C3-4b: advance the stream BEFORE polling the listener. A tick that
         * feeds and pumps the loop therefore cannot be starved by a busy
         * accept queue. Once the hook reports the loop is done we stop calling
         * it but keep serving: Shutdown ends the stream, not the listener. */
        if (srv->tick != NULL && !srv->tick_done) {
            if (srv->tick(srv->tick_ctx) != 0) {
                srv->tick_done = 1;
            }
        }
        pfd.fd = srv->fd;
        pfd.events = POLLIN;
        pfd.revents = 0;
        pr = poll(&pfd, 1, BEL_SERVE_POLL_MS);
        if (pr < 0) {
            if (errno == EINTR) {
                continue;
            }
            return -1;
        }
        if (pr == 0) {
            continue;
        }
        c = accept(srv->fd, NULL, NULL);
        if (c < 0) {
            if (errno == EINTR || errno == ECONNABORTED) {
                continue;
            }
            return -1;
        }
        set_io_timeouts(c);
        serve_connection(srv, c);
        close(c);
    }
    return 0;
}

/* ------------------------------------------------------------------ */
/* The replay driver (the differential net's serve extension)          */
/* ------------------------------------------------------------------ */

static int write_u32_be(FILE *out, unsigned int v) {
    unsigned char b[4];
    b[0] = (unsigned char)((v >> 24) & 0xffu);
    b[1] = (unsigned char)((v >> 16) & 0xffu);
    b[2] = (unsigned char)((v >> 8) & 0xffu);
    b[3] = (unsigned char)(v & 0xffu);
    return fwrite(b, 1, sizeof b, out) == sizeof b ? 0 : -1;
}

int bel_rt_serve_replay(bel_serve_dispatch dispatch, void *ctx,
                        const bel_serve_replay_request *trace, int nrequests,
                        FILE *out) {
    int i;
    if (dispatch == NULL || out == NULL || nrequests < 0 ||
        (nrequests > 0 && trace == NULL)) {
        errno = EINVAL;
        return -1;
    }
    for (i = 0; i < nrequests; i++) {
        bel_http_header headers[BEL_HTTP_MAX_HEADERS];
        bel_http_request req;
        bel_http_response resp;
        size_t consumed = 0;
        size_t wire_len = 0;
        char *wire;
        int parsed;

        memset(&resp, 0, sizeof resp);
        parsed = bel_rt_http_parse(trace[i].data, trace[i].len, &req, headers,
                                   BEL_HTTP_MAX_HEADERS, &consumed);
        if (parsed < 0) {
            resp.status = parsed == BEL_HTTP_PARSE_TOO_LARGE ? 413 : 400;
            resp.error = parsed == BEL_HTTP_PARSE_TOO_LARGE ? "PayloadTooLarge"
                                                             : "BadRequest";
        } else if (dispatch(ctx, &req, &resp) != 0) {
            resp.status = 500;
            resp.error = "internal";
        }

        wire = bel_rt_serve_format_response(&resp, &wire_len);
        if (wire == NULL) {
            bel_rt_http_response_free(&resp);
            return -1;
        }
        if (wire_len > 0xffffffffu) {
            free(wire);
            bel_rt_http_response_free(&resp);
            errno = EOVERFLOW;
            return -1;
        }
        if (write_u32_be(out, (unsigned int)wire_len) != 0 ||
            fwrite(wire, 1, wire_len, out) != wire_len) {
            free(wire);
            bel_rt_http_response_free(&resp);
            return -1;
        }
        free(wire);
        bel_rt_http_response_free(&resp);
    }
    if (fflush(out) != 0) {
        return -1;
    }
    return 0;
}
