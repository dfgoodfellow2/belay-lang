package backend

// The C3-1 vendored-TCB gate: the pin check and the compile-and-run smoke.
//
// docs/VENDORED.md is the manifest; this file is the machine enforcement of it.
// The two failure modes the manifest rules out are exactly what these two tests
// catch:
//
//   - TestVendoredPins is the anti-float check. It hashes the *embedded* bytes
//     (VendoredFiles, the same slice Build stages) and compares them to the
//     recorded SHA-256s. A one-byte change to a vendored file voids the audit
//     claim, so it fails here before it can reach a build.
//   - TestVendoredSmoke is the anti-"compiles but is not what we think" check.
//     The pin proves the bytes are upstream's; the smoke proves those bytes
//     actually provide the primitives we vendor them for. It compiles the real
//     monocypher.c + picohttpparser.c through the same FindCC/t.TempDir seam the
//     other C targets use and runs a known-answer program.
//
// Neither test re-audits upstream. They check our use (the primitive answers we
// rely on) and the pin — the two things the vendor-and-pin rule says are ours.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// vendoredPins is the SHA-256 manifest, duplicated from docs/VENDORED.md on
// purpose: the document is the human record, and this table is the executable
// copy that fails the build when the two drift. Change a pin in both places, or
// neither. The names are the VendoredFile.Name values Build writes.
var vendoredPins = map[string]string{
	"vendor/monocypher.c":     "57eb914fc88136119bd41655cccb8c250048bf54d470540625186f8ab16f64be",
	"vendor/monocypher.h":     "c494da712122da7ff679fdcf318a5317e84972b6c950fe9d896212947797facd",
	"vendor/picohttpparser.c": "8aacb701e60a3a5c600f51845d9554463773eafed88f9c4f47472ed5dac6a942",
	"vendor/picohttpparser.h": "1fc9074dd12418b2b91e55ef3a8279bccf8d3577b790dea6f2f908ab2a157f1c",
}

// TestVendoredPins hashes the embedded vendored bytes and compares each to the
// manifest. It also asserts the embedded set is exactly the pinned set, so a
// file added to VendoredFiles without a pin (or a pin without a file) is a
// failure rather than a silent gap in coverage.
func TestVendoredPins(t *testing.T) {
	files := VendoredFiles()
	if len(files) != len(vendoredPins) {
		t.Fatalf("VendoredFiles returned %d files, manifest pins %d", len(files), len(vendoredPins))
	}
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		want, ok := vendoredPins[f.Name]
		if !ok {
			t.Errorf("%s is embedded but not pinned in docs/VENDORED.md or vendoredPins", f.Name)
			continue
		}
		seen[f.Name] = true
		sum := sha256.Sum256(f.Data)
		got := hex.EncodeToString(sum[:])
		if got != want {
			t.Errorf("%s hash = %s, want %s (the vendored bytes changed; the audit claim in docs/VENDORED.md is void until the delta is reviewed)",
				f.Name, got, want)
		}
	}
	for name := range vendoredPins {
		if !seen[name] {
			t.Errorf("%s is pinned but not returned by VendoredFiles", name)
		}
	}
}

// smokeCSource is the known-answer program compiled against the vendored units.
// Each printf line is a claim TestVendoredSmoke checks by substring, so a
// primitive that silently returns the wrong shape fails with a readable diff.
//
//   - BLAKE2b-512("abc") is the RFC 7693 / standard unkeyed vector. It is the
//     MAC foundation of the serve tier (keyed BLAKE2b is the MAC).
//   - The ChaCha20 line is the RFC 8439 §2.3.2 keystream (zero key, zero nonce,
//     counter 0): the first 16 bytes must be 76b8e0ada0f13d90.
//   - crypto_verify16 must report equality as 0 and any difference as non-zero;
//     the serve tier relies on it being constant-time, and this proves the call
//     convention and the return polarity we use.
//   - The parse line drives a minimal `GET /hello?x=1 HTTP/1.1` through
//     phr_parse_request: the method, path (query included), HTTP minor version,
//     and header count are the values the C3-2 request loop will read.
const smokeCSource = `
#include <stdio.h>
#include <stdint.h>
#include <string.h>

#include "monocypher.h"
#include "picohttpparser.h"

static void print_hex(const uint8_t *p, size_t n) {
    for (size_t i = 0; i < n; i++) printf("%02x", p[i]);
}

int main(void) {
    /* BLAKE2b-512("abc"), unkeyed. */
    uint8_t hash[64];
    crypto_blake2b(hash, sizeof hash, (const uint8_t *)"abc", 3);
    printf("blake2b ");
    print_hex(hash, sizeof hash);
    printf("\n");

    /* ChaCha20 keystream: zero key, zero 12-byte nonce, counter 0. */
    uint8_t key[32] = {0};
    uint8_t nonce[12] = {0};
    uint8_t zeros[64] = {0};
    uint8_t stream[64];
    crypto_chacha20_ietf(stream, zeros, sizeof stream, key, nonce, 0);
    printf("chacha20 ");
    print_hex(stream, 16);
    printf("\n");

    /* crypto_verify16: equal -> 0, differing -> non-zero. */
    uint8_t a[16] = {0};
    uint8_t b[16] = {0};
    int equal = crypto_verify16(a, b);
    b[15] = 1;
    int differ = crypto_verify16(a, b);
    printf("verify16 eq=%d ne=%d\n", equal, differ != 0);

    /* Minimal request through picohttpparser. */
    const char *req = "GET /hello?x=1 HTTP/1.1\r\nHost: example\r\n\r\n";
    const char *method = NULL;
    const char *path = NULL;
    size_t method_len = 0;
    size_t path_len = 0;
    int minor = -1;
    struct phr_header headers[8];
    size_t num_headers = 8;
    int consumed = phr_parse_request(req, strlen(req), &method, &method_len,
                                     &path, &path_len, &minor, headers,
                                     &num_headers, 0);
    printf("parse consumed=%d method=%.*s path=%.*s minor=%d headers=%zu\n",
           consumed, (int)method_len, method, (int)path_len, path, minor,
           num_headers);
    return 0;
}
`

// TestVendoredSmoke compiles the vendored Monocypher and picohttpparser with
// their vendored headers and runs the known-answer program above. It skips
// cleanly when no C compiler is present, matching the rest of the C targets.
//
// The compile mirrors Build's shape: the same C11/-O2 flags and the vendor
// directory on the include path, so a smoke pass describes the same compilation
// the shipped build performs.
func TestVendoredSmoke(t *testing.T) {
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping vendored smoke test")
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o755); err != nil {
		t.Fatalf("mkdir vendor: %v", err)
	}
	for _, f := range VendoredFiles() {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), f.Data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.Name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "smoke.c"), []byte(smokeCSource), 0o644); err != nil {
		t.Fatalf("write smoke.c: %v", err)
	}

	bin := filepath.Join(dir, "vendored_smoke")
	cmd := exec.Command(cc, "-std=c11", "-O2", "-I", "vendor", "-o", bin,
		"smoke.c", "vendor/monocypher.c", "vendor/picohttpparser.c")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile vendored smoke: %v\n%s", err, out)
	}

	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("run vendored smoke: %v\n%s", err, out)
	}
	stdout := string(out)

	for _, want := range []string{
		// BLAKE2b-512("abc").
		"blake2b ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923",
		// ChaCha20 zero-key/zero-nonce keystream prefix.
		"chacha20 76b8e0ada0f13d90",
		// Constant-time equality: equal is 0, a difference is non-zero.
		"verify16 eq=0 ne=1",
		// phr_parse_request on `GET /hello?x=1 HTTP/1.1`.
		"method=GET",
		"path=/hello?x=1",
		"minor=1",
		"headers=1",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("vendored smoke missing %q\nfull output:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stdout, "parse consumed=") {
		t.Errorf("phr_parse_request did not consume the request\nfull output:\n%s", stdout)
	}
}
