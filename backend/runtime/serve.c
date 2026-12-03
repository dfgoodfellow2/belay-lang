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
} bel_buf;

static int buf_reserve(bel_buf *b, size_t extra) {
    size_t need;
    size_t cap;
    char *p;
    if (extra > ((size_t)-1) - b->len) {
        return -1;
    }
    need = b->len + extra;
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
 * and the renderer appends exactly one (the Go Fprintln contract). */
static char *render_response(int status, const char *content_type,
                             const char *location, const char *set_cookie,
                             const char *body, size_t body_len, int emit_length,
                             size_t *out_len) {
    bel_buf b;
    size_t wire_body_len = body_len + 1; /* the appended newline */
    memset(&b, 0, sizeof b);

    if (buf_printf(&b, "HTTP/1.1 %d %s\r\n", status, reason_phrase(status)) != 0) {
        goto fail;
    }
    /* Headers in sorted order (ASCII): Connection, Content-Length,
     * Content-Type, Location, X-Content-Type-Options. Determinism is the point:
     * the replay diff compares these bytes. */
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
    if (buf_putc(&b, '\n') != 0) {
        goto fail;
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
    int status;
    const char *body;
    size_t body_len;
    int json;
    const char *error;

    if (out_len != NULL) {
        *out_len = 0;
    }
    if (resp == NULL) {
        return render_response(500, "application/json", NULL, NULL, NULL, 0, 1,
                               out_len);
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
                               out_len);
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
                                   resp->set_cookie, b.p, b.len - 1, 1, out_len);
            free(b.p);
            return wire;
        }
        return render_response(201, "application/json", resp->location,
                               resp->set_cookie, body, body_len, 1, out_len);
    }

    if (status == 200) {
        const char *ct = json ? "application/json"
                              : "text/plain; charset=utf-8";
        return render_response(200, ct, NULL, resp->set_cookie, body, body_len,
                               1, out_len);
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
                               resp->set_cookie, b.p, b.len - 1, 1, out_len);
        free(b.p);
        return wire;
    }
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
                resp.status = 500;
                resp.error = "internal";
            }
            send_response(fd, &resp);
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

int bel_rt_serve_run(bel_serve_server *srv) {
    if (srv == NULL || srv->fd < 0) {
        errno = EINVAL;
        return -1;
    }
    while (!srv->stop && !bel_serve_signal_stop) {
        struct pollfd pfd;
        int pr;
        int c;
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
            return -1;
        }
        if (wire_len > 0xffffffffu) {
            free(wire);
            errno = EOVERFLOW;
            return -1;
        }
        if (write_u32_be(out, (unsigned int)wire_len) != 0 ||
            fwrite(wire, 1, wire_len, out) != wire_len) {
            free(wire);
            return -1;
        }
        free(wire);
    }
    if (fflush(out) != 0) {
        return -1;
    }
    return 0;
}
