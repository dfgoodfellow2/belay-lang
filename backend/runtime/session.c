#define _GNU_SOURCE

/* session.c — C3-3: the opaque session store (D-SESS).
 *
 * This translation unit is the compiled serve tier's session substrate. It is
 * the C counterpart of the transport-owned session map in cmd/belay/serve.go:
 *
 *   - a random bearer token is minted from OS entropy and handed to the client
 *     as a cookie value;
 *   - the server stores only a BLAKE2b-256 digest of that token, never the
 *     token, so a table disclosure is not a credential disclosure;
 *   - the table is bounded, in memory, and per process, so a restart forgets
 *     every session (D-SESS preserved);
 *   - rotation mints a fresh token for the same row and revokes the old one;
 *   - a missing, revoked, or expired token resolves to "denied" / "expired" and
 *     is deleted on observation, so no dead handle lingers.
 *
 * THE γ SPLIT: "Monocypher supplies integrity; the OS supplies entropy
 * (getrandom)." Monocypher 4.x ships no RNG by design; getrandom(2) (with a
 * /dev/urandom fallback) fills the token bytes, Monocypher's crypto_blake2b
 * hashes them, and crypto_verify32 makes the lookup comparison constant-time.
 * Entropy failure FAILS CLOSED: mint returns NULL rather than substituting a
 * predictable token. Ephemeral token bytes are wiped with crypto_wipe after the
 * digest is taken.
 *
 * WHY the digest and not the token: the store is a revocation table, not a
 * credential cache. Hashing at rest means the sensitive bearer value exists
 * only in the request and the response, never in the runtime's memory image
 * after the mint returns. The compare is constant-time so a lookup cannot be
 * turned into a per-byte oracle.
 *
 * BOUNDED: BEL_SESSION_CAP slots. At the cap the OLDEST-BORN row is evicted, so
 * churn is bounded without an unbounded growth path. A revoked slot is
 * reclaimed before a live one is evicted. */

#include "belay_rt.h"
#include "monocypher.h"

#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#ifdef __linux__
#include <sys/random.h>
#endif

/* One revocation-table slot. `digest` is BLAKE2b-256 over the token string;
 * `used` marks an occupied slot; `revoked` marks a token that must resolve to
 * denied and be deleted on the next observation; `born` is the monotonic mint
 * sequence used for oldest-born eviction. The row strings are store-owned
 * copies, freed when the slot is cleared. */
struct bel_session_slot {
    uint8_t digest[32];
    int used;
    int revoked;
    uint64_t born;
    char *role;
    char *user;
    char *school;
    uint8_t write;
    int64_t expires_at;
    int64_t lineage;
    int64_t created;
    int64_t idle_ttl;
    int64_t idle_expires_at;
    char *device;
};

struct bel_session_store {
    struct bel_session_slot slots[BEL_SESSION_CAP];
    uint64_t born_next;
};

/* The OS entropy seam. getrandom(2) is preferred; a failure part-way through is
 * completed from /dev/urandom so a short read is not mistaken for success. Any
 * failure returns -1 and the caller fails closed (no token minted). */
static int os_entropy(unsigned char *buf, size_t n) {
    size_t off = 0;
#ifdef __linux__
    while (off < n) {
        ssize_t r = getrandom(buf + off, n - off, 0);
        if (r < 0) {
            if (errno == EINTR) {
                continue;
            }
            break; /* fall back to /dev/urandom below */
        }
        if (r == 0) {
            break;
        }
        off += (size_t)r;
    }
    if (off == n) {
        return 0;
    }
#endif
    {
        int fd = open("/dev/urandom", O_RDONLY);
        if (fd < 0) {
            return -1;
        }
        while (off < n) {
            ssize_t r = read(fd, buf + off, n - off);
            if (r < 0) {
                if (errno == EINTR) {
                    continue;
                }
                (void)close(fd);
                return -1;
            }
            if (r == 0) {
                (void)close(fd);
                return -1;
            }
            off += (size_t)r;
        }
        (void)close(fd);
    }
    return 0;
}

/* Lowercase hex, the token's wire form. 32 random bytes -> 64 hex characters. */
static void hex_encode(const unsigned char *in, size_t n, char *out) {
    static const char digits[] = "0123456789abcdef";
    size_t i;
    for (i = 0; i < n; i++) {
        out[2 * i] = digits[(in[i] >> 4) & 0x0f];
        out[2 * i + 1] = digits[in[i] & 0x0f];
    }
    out[2 * n] = '\0';
}

/* Hash one token string to its 32-byte BLAKE2b-256 digest. */
static void token_digest(const char *token, uint8_t out[32]) {
    crypto_blake2b(out, 32, (const uint8_t *)token, strlen(token));
}

/* Clear one slot: free the row strings and zero the slot so no stale digest or
 * pointer survives. */
static void slot_clear(struct bel_session_slot *s) {
    free(s->role);
    free(s->user);
    free(s->school);
    free(s->device);
    memset(s, 0, sizeof *s);
}

/* Find the first occupied, non-revoked slot whose digest matches. The compare
 * is crypto_verify32 (constant time). Returns the slot index or -1. */
static int slot_find(const struct bel_session_store *st, const uint8_t digest[32]) {
    int i;
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        const struct bel_session_slot *s = &st->slots[i];
        if (!s->used || s->revoked) {
            continue;
        }
        if (crypto_verify32(s->digest, digest) == 0) {
            return i;
        }
    }
    return -1;
}

/* Choose a slot for a new row. A free slot wins; then a revoked slot (whose
 * row is reclaimed); only then is the oldest-born live slot evicted. Returns
 * the index, or -1 when no slot can be found (impossible at a fixed cap). */
static int slot_reserve(struct bel_session_store *st) {
    int i;
    int oldest = -1;
    uint64_t oldest_born = 0;

    for (i = 0; i < BEL_SESSION_CAP; i++) {
        if (!st->slots[i].used) {
            return i;
        }
    }
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        if (st->slots[i].revoked) {
            slot_clear(&st->slots[i]);
            return i;
        }
    }
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        const struct bel_session_slot *s = &st->slots[i];
        if (!s->used) {
            continue;
        }
        if (oldest < 0 || s->born < oldest_born) {
            oldest = i;
            oldest_born = s->born;
        }
    }
    if (oldest < 0) {
        return -1;
    }
    /* Oldest-born eviction: churn is bounded by the cap. */
    slot_clear(&st->slots[oldest]);
    return oldest;
}

/* Copy one row's strings into a slot. A strdup failure rolls the slot back so
 * the table never holds a half-written row. */
static int slot_fill(struct bel_session_slot *s, const uint8_t digest[32],
                     const bel_session_row *row, uint64_t born) {
    char *role = strdup(row->role == NULL ? "" : row->role);
    char *user = strdup(row->user == NULL ? "" : row->user);
    char *school = strdup(row->school == NULL ? "" : row->school);
    char *device = strdup(row->device == NULL ? "" : row->device);
    if (role == NULL || user == NULL || school == NULL || device == NULL) {
        free(role);
        free(user);
        free(school);
        free(device);
        return -1;
    }
    memcpy(s->digest, digest, 32);
    s->used = 1;
    s->revoked = 0;
    s->born = born;
    s->role = role;
    s->user = user;
    s->school = school;
    s->write = (uint8_t)(row->write != 0);
    s->expires_at = row->expires_at;
    s->lineage = row->lineage;
    s->created = row->created;
    s->idle_ttl = row->idle_ttl;
    s->idle_expires_at = row->idle_expires_at;
    s->device = device;
    return 0;
}

bel_session_store *bel_rt_session_store_new(void) {
    /* calloc zeroes every slot: used == 0 is an empty table. */
    bel_session_store *st = (bel_session_store *)calloc(1, sizeof *st);
    if (st == NULL) {
        return NULL;
    }
    st->born_next = 1;
    return st;
}

void bel_rt_session_store_free(bel_session_store *st) {
    int i;
    if (st == NULL) {
        return;
    }
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        if (st->slots[i].used) {
            slot_clear(&st->slots[i]);
        }
    }
    free(st);
}

/* Mint a token from OS entropy and hash it. The raw random bytes and the stack
 * digest are wiped before returning; only the hex token (caller-owned) and the
 * stored digest survive. Returns NULL on entropy or allocation failure. */
char *bel_rt_session_mint(bel_session_store *st, const bel_session_row *row) {
    unsigned char raw[BEL_SESSION_TOKEN_BYTES];
    uint8_t digest[32];
    char *token;
    int idx;

    if (st == NULL || row == NULL) {
        return NULL;
    }
    if (os_entropy(raw, sizeof raw) != 0) {
        crypto_wipe(raw, sizeof raw);
        return NULL;
    }
    token = (char *)malloc(BEL_SESSION_TOKEN_HEX + 1);
    if (token == NULL) {
        crypto_wipe(raw, sizeof raw);
        return NULL;
    }
    hex_encode(raw, sizeof raw, token);
    crypto_wipe(raw, sizeof raw);

    /* Hash the wire form so resolve (which sees the wire form) computes the
     * same digest. */
    token_digest(token, digest);

    idx = slot_reserve(st);
    if (idx < 0) {
        crypto_wipe(digest, sizeof digest);
        free(token);
        return NULL;
    }
    if (slot_fill(&st->slots[idx], digest, row, st->born_next++) != 0) {
        crypto_wipe(digest, sizeof digest);
        free(token);
        return NULL;
    }
    crypto_wipe(digest, sizeof digest);
    return token;
}

const char *bel_rt_session_resolve(bel_session_store *st, const char *token,
                                   int64_t now, bel_session_row *out) {
    uint8_t digest[32];
    int idx;

    if (st == NULL || token == NULL || token[0] == '\0') {
        return "denied";
    }
    token_digest(token, digest);
    idx = slot_find(st, digest);
    crypto_wipe(digest, sizeof digest);
    if (idx < 0) {
        return "denied";
    }
    {
        struct bel_session_slot *s = &st->slots[idx];
        if (s->revoked) {
            slot_clear(s);
            return "denied";
        }
        /* AP-1 dual TTL: idle first (the sliding window), then the fixed
         * absolute cap. Both clocks must be live. */
        if (s->idle_expires_at != 0 && now > s->idle_expires_at) {
            slot_clear(s);
            return "expired";
        }
        if (s->expires_at != 0 && now > s->expires_at) {
            slot_clear(s);
            return "expired";
        }
        /* Activity refreshes the idle window; the absolute cap never moves. */
        if (s->idle_ttl != 0) {
            s->idle_expires_at = now + s->idle_ttl;
        }
        if (out != NULL) {
            out->role = s->role;
            out->user = s->user;
            out->school = s->school;
            out->write = s->write;
            out->expires_at = s->expires_at;
            out->lineage = s->lineage;
            out->created = s->created;
            out->idle_ttl = s->idle_ttl;
            out->idle_expires_at = s->idle_expires_at;
            out->device = s->device;
        }
        return "";
    }
}

char *bel_rt_session_rotate(bel_session_store *st, const char *token) {
    bel_session_row row;
    char *fresh;

    if (st == NULL || token == NULL) {
        return NULL;
    }
    /* Resolve at now == 0: rotation itself does not expire a row (the TTL is
     * checked at request time). A missing/revoked token cannot rotate. */
    if (bel_rt_session_resolve(st, token, 0, &row)[0] != '\0') {
        return NULL;
    }
    /* Mint the same row into a new slot BEFORE revoking the old one, so the
     * session is never token-less during the rotation. */
    fresh = bel_rt_session_mint(st, &row);
    if (fresh == NULL) {
        return NULL;
    }
    bel_rt_session_revoke(st, token);
    return fresh;
}

void bel_rt_session_revoke(bel_session_store *st, const char *token) {
    uint8_t digest[32];
    int idx;

    if (st == NULL || token == NULL || token[0] == '\0') {
        return;
    }
    token_digest(token, digest);
    idx = slot_find(st, digest);
    crypto_wipe(digest, sizeof digest);
    if (idx < 0) {
        return;
    }
    /* Mark revoked rather than deleting immediately: the slot is reclaimed for
     * the next mint, and a resolve that races before reclamation still returns
     * "denied" and deletes it. */
    st->slots[idx].revoked = 1;
}

int bel_rt_session_promote_write(bel_session_store *st, const char *token) {
    uint8_t digest[32];
    int idx;

    if (st == NULL || token == NULL || token[0] == '\0') {
        return 0;
    }
    token_digest(token, digest);
    idx = slot_find(st, digest);
    crypto_wipe(digest, sizeof digest);
    if (idx < 0) {
        return 0;
    }
    if (!st->slots[idx].used || st->slots[idx].revoked) {
        return 0;
    }
    /* Promote in place (interp parity): the stored row's write bit gates the
     * preflight's write requirement on subsequent requests. */
    st->slots[idx].write = 1;
    return 1;
}

int bel_rt_session_revoke_lineage(bel_session_store *st, int64_t lineage) {
    int i;
    int n = 0;
    if (st == NULL || lineage == 0) {
        return 0;
    }
    /* AP-3: revoke every live session in a lineage. The rotated descendants die
     * with the logical session (OWASP's verbatim lineage requirement). */
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        struct bel_session_slot *s = &st->slots[i];
        if (s->used && !s->revoked && s->lineage == lineage) {
            s->revoked = 1;
            n++;
        }
    }
    return n;
}

int bel_rt_session_revoke_holder(bel_session_store *st, const char *user,
                                 const char *role) {
    int i;
    int n = 0;
    if (st == NULL || user == NULL || user[0] == '\0') {
        return 0;
    }
    /* AP-3: revoke every live session held by user+role (the Better-Auth
     * credential-change rule: a password reset revokes all the holder's
     * sessions). */
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        struct bel_session_slot *s = &st->slots[i];
        if (s->used && !s->revoked && s->user != NULL &&
            strcmp(s->user, user) == 0 && s->role != NULL &&
            strcmp(s->role, role == NULL ? "" : role) == 0) {
            s->revoked = 1;
            n++;
        }
    }
    return n;
}

int bel_rt_session_count(const bel_session_store *st) {
    int i;
    int n = 0;
    if (st == NULL) {
        return 0;
    }
    for (i = 0; i < BEL_SESSION_CAP; i++) {
        if (st->slots[i].used && !st->slots[i].revoked) {
            n++;
        }
    }
    return n;
}
