# Vendored TCB Components

Status: **C3-1 — vendored and pinned.** This document is the vendor manifest for
the two third-party members of the compiled serve tier's trusted computing base
(c3-serve-design.md §1, §10; c1-audit.md §10). It records the exact revision, the
content hash, the upstream audit basis, and the reason each file is here.

## Why vendor-and-pin

The rule is the SQLite-amalgamation pattern: **take a fixed upstream revision,
record its hash, and never write-and-audit crypto or HTTP parsing ourselves.**
Two failure modes this rules out:

- **Write-and-audit.** A hand-written crypto primitive or HTTP parser puts a new,
  unaudited, security-critical surface in the TCB. The audit budget would be
  spent re-deriving a result that already exists and has already been attacked.
- **Float-and-forget.** An unpinned vendored dependency is an unaudited one: the
  bytes can change without the audit claim changing. The pin (version + SHA-256)
  is the load-bearing fact. If a file's hash differs from the manifest, the
  audit claim is void until the delta is reviewed.

The audit story per file is therefore: **pin + upstream audit + a call-site
inventory**, and nothing more. We audit *our use* and *the pin*; we do not
re-audit the upstream implementation from scratch.

## Manifest

All four files live in `backend/runtime/vendor/`. They are embedded verbatim by
`backend/runtime_embed.go` and staged into each build by `backend/cc.go`; the
compiler never reads them from disk at build time.

| File | Upstream | Version / revision | SHA-256 |
|---|---|---|---|
| `monocypher.c` | [LoupVaillant/Monocypher](https://github.com/LoupVaillant/Monocypher) | 4.0.3 | `57eb914fc88136119bd41655cccb8c250048bf54d470540625186f8ab16f64be` |
| `monocypher.h` | same | 4.0.3 | `c494da712122da7ff679fdcf318a5317e84972b6c950fe9d896212947797facd` |
| `picohttpparser.c` | [h2o/picohttpparser](https://github.com/h2o/picohttpparser) | commit `dd573d8fa9264c646a400e96ce9f07dea6f156e4` | `8aacb701e60a3a5c600f51845d9554463773eafed88f9c4f47472ed5dac6a942` |
| `picohttpparser.h` | same | commit `dd573d8fa9264c646a400e96ce9f07dea6f156e4` | `1fc9074dd12418b2b91e55ef3a8279bccf8d3577b790dea6f2f908ab2a157f1c` |

**Line census (2026-12-04): 4,120 lines total** — Monocypher 3,309 (2,988
`monocypher.c` + 321 `monocypher.h`); picohttpparser 811 (715
`picohttpparser.c` + 96 `picohttpparser.h`).

The bytes are unmodified upstream. Local changes are forbidden; a needed fix is
a new pin with a new hash and a note here, never an in-place edit.

## Monocypher 4.0.3

- **Source URL:** <https://github.com/LoupVaillant/Monocypher/releases/download/4.0.3/monocypher-4.0.3.tar.gz>
  (the official release asset; `src/monocypher.c`, `src/monocypher.h`). The
  tarball's `src/monocypher.c` begins `// Monocypher version 4.0.3`, which is
  how the release asset is distinguished from a raw git checkout (whose header
  still says `__git__`).
- **Licence:** BSD-2-Clause OR CC0-1.0 (dual, in the file header).
- **Audit by reference:** Cure53, *Audit-Report Monocypher Crypto Library*,
  June 2020 (published 07/08/20), <https://cure53.de/pentest-report_monocypher.pdf>.
  The report audited **Monocypher 3.1.1**. Our pin is **4.0.3**, the successor
  line: 4.x replaced the signature API and added streaming AEAD, and the
  upstream changelog records the intervening fixes (including the 4.0.3 timing
  leak fix in EdDSA/Ed25519). The by-reference claim is therefore: the audited
  design and its findings were inherited and fixed forward; this exact 4.0.3
  revision is what we ship, and its hash is the pin. **Residual risk:** the
  Cure53 report does not cover 4.0.3 line-by-line; C3-5's audit update records
  that delta explicitly rather than overstating the reference.
- **Role in the serve tier (c3-serve-design.md §2):** integrity and hashing
  primitives — BLAKE2b (keyed BLAKE2b is the MAC), ChaCha20/Poly1305 AEAD,
  constant-time comparison, and wiping. Monocypher 4.x deliberately ships **no
  RNG**: entropy comes from the OS (`getrandom(2)`) at the call site and is
  mixed/used through these primitives. The design note's "Monocypher CSPRNG"
  shorthand is operationalized as **OS entropy + Monocypher primitives**, and
  the opaque session token stays a random token in a server-side revocation
  table (D-SESS preserved). This is a note for C3-3, not a change to the pin.
- **Call-site inventory (C3-1):** none yet. C3-2/C3-3 add the first call sites
  and must extend this list. The vendored unit is compiled and linked now so
  the pin is exercised by the build before anything depends on it.

## picohttpparser (`dd573d8`)

- **Source URL:** <https://github.com/h2o/picohttpparser> at commit
  `dd573d8fa9264c646a400e96ce9f07dea6f156e4` (2026-10-27, "reject status codes
  below 100 or above 599"). Files fetched from
  `https://raw.githubusercontent.com/h2o/picohttpparser/dd573d8fa9264c646a400e96ce9f07dea6f156e4/{picohttpparser.c,picohttpparser.h}`.
- **Licence:** MIT OR Perl (dual, in the file header).
- **Provenance:** written by Kazuho Oku (h2o), a single-file, allocation-free C
  HTTP/1.x parser. It belongs to the **C HTTP-parser family** — the same
  nginx-adjacent, high-performance-server camp and the http-parser/llhttp
  lineage of small C parsers that Node.js's llhttp descends from. It is an
  independent implementation, **not** a fork of llhttp; the provenance claim is
  family membership, not ancestry. Its small surface (one `.c`, one `.h`) and
  the pin are the audit basis.
- **Audit basis:** the single-file surface plus the pin. There is no external
  third-party audit to cite; the honest claim is that the parser allocates
  nothing, trusts nothing, and every parse is bounded by the caller's buffer.
  We audit our *use* (buffer bounds, header-count caps, request-size limits) and
  the pin.
- **Call-site inventory (C3-2):** exactly one call site, `phr_parse_request`,
  in `backend/runtime/serve.c`'s `bel_rt_http_parse` (the only function in the
  runtime that names the parser). The header is included only by that
  translation unit; the public `belay_rt.h` never includes it. Every input
  bound is enforced by the caller around the allocation-free parse:
  - at most `BEL_HTTP_MAX_HEADERS` (64) entries: pico writes into a local
    `struct phr_header raw[BEL_HTTP_MAX_HEADERS]` and returns -1 past the cap,
    which `bel_rt_http_parse` maps to `BEL_HTTP_PARSE_MALFORMED`; the borrowed
    name/value slices are then copied into the public `bel_http_header` view.
  - at most `BEL_HTTP_MAX_HEADER_BYTES` (64 KiB) of header block: the parsed
    header length is checked after a successful parse.
  - at most `BEL_HTTP_MAX_BODY` (1 MiB) declared `Content-Length`, and at most
    `BEL_HTTP_MAX_REQUEST` (header + body cap) total: both checked before the
    body is accepted.
  - at most `BEL_HTTP_MAX_REQUEST` bytes in the socket receive buffer; the
    listener stops reading at the cap and answers 413.
  Framing ambiguities (`Content-Length` together with `Transfer-Encoding`, or
  conflicting duplicate `Content-Length` values) fail closed as malformed
  rather than picking an interpretation. The same bounded parse is used by the
  socket loop and the replay driver.

## Verification

The pin is checked mechanically by `backend/vendor_test.go`:

- `TestVendoredPins` hashes the embedded bytes and compares them to the table
  above; a changed byte fails the test.
- `TestVendoredSmoke` compiles `monocypher.c` + `picohttpparser.c` with the
  vendored headers and runs a smoke program: a BLAKE2b-512 known vector, a
  ChaCha20 keystream vector, a constant-time-compare check, and a minimal
  `GET` request parsed through `phr_parse_request`.

To re-verify by hand:

```sh
sha256sum backend/runtime/vendor/*
```

## Changing a pin

1. Fetch the new upstream revision and replace the file byte-for-byte.
2. Update this manifest: version, source URL, SHA-256, audit basis, and any
   change to the by-reference claim.
3. Update the expected hashes in `backend/vendor_test.go`.
4. If the upstream audit no longer covers the new revision, say so here; do not
   inherit the reference silently.
