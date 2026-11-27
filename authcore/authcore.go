// Package authcore is Belay's production authentication core: the audited
// trust boundary that password verification and session cryptography live
// behind. It is deliberately a plain Go package shipped in this repository so
// a human can read exactly what the `go.auth_core` foreign executes.
//
// Nothing here is proved by Belay's checker. That is the point: Argon2id
// parameter correctness, HMAC key handling, and token expiry are claims a type
// system cannot make, so they live outside the language in a hash-pinned
// foreign (design §2.10, rule 11 — no pretending).
//
// Audit surface (see docs/AUTH-AUDIT.md):
//   - Hash/Verify: Argon2id, m = 19 MiB, t = 2, p = 1, 16-byte salt, 32-byte
//     key, PHC string encoding, constant-time comparison.
//   - DummyVerify: a fixed dummy hash is computed for unknown users so an
//     unknown email and a wrong password take the same KDF path.
//   - Session tokens are HMAC-SHA256 over a versioned base64url payload with a
//     per-deployment key from BELAY_AUTH_KEY. The key is never logged and has
//     no default.
//   - No function in this package writes a password, secret, token, or key to
//     stdout, stderr, or an error string.
package authcore

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters. These are the OWASP-recommended 19 MiB / t=2 / p=1
// profile (design §2.10). They are exported so the audit doc and tests can
// pin the exact numbers and a deployment cannot silently weaken them.
const (
	ArgonMemoryKiB = 19 * 1024
	ArgonTime      = 2
	ArgonThreads   = 1
	SaltLength     = 16
	KeyLength      = 32
)

// ErrMalformedHash is returned when a stored PHC string cannot be parsed. It
// deliberately carries no password or hash material.
var ErrMalformedHash = errors.New("authcore: malformed argon2id hash")

// Hash derives an Argon2id PHC string for password. The salt is fresh from
// crypto/rand on every call. The returned string is safe to store; the
// password is never included.
func Hash(password string) (string, error) {
	salt := make([]byte, SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("authcore: read salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, ArgonTime, ArgonMemoryKiB, ArgonThreads, KeyLength)
	return encodePHC(salt, key), nil
}

// Verify reports whether password matches the PHC-encoded Argon2id hash. It
// recomputes the key with the parameters encoded in the hash and compares in
// constant time. A malformed hash is false, never an error that could leak
// whether the account exists.
func Verify(encoded, password string) bool {
	salt, want, memory, timeCost, threads, keyLen, err := decodePHC(encoded)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLen)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyOnce computes the fixed dummy hash once. It is a real Argon2id hash of
// a random throwaway credential, so Verify against it burns the same memory
// and time as a real check.
var dummyOnce = sync.OnceValue(func() string {
	h, err := Hash("belay-dummy-credential-not-a-secret")
	if err != nil {
		// A failure here is a broken host RNG, not an auth outcome. Use a
		// syntactically valid hash with a zero key so Verify still runs the
		// KDF rather than returning instantly.
		return encodePHC(make([]byte, SaltLength), make([]byte, KeyLength))
	}
	return h
})

// DummyVerify runs a full Argon2id verification against a fixed dummy hash.
// The login path calls it for an unknown email so the response time does not
// reveal whether the account exists. The result is intentionally ignored.
func DummyVerify(password string) {
	_ = Verify(dummyOnce(), password)
}

// encodePHC renders the standard PHC string:
//
//	$argon2id$v=19$m=19456,t=2,p=1$<salt-b64>$<hash-b64>
func encodePHC(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, ArgonMemoryKiB, ArgonTime, ArgonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

// decodePHC parses an Argon2id PHC string. Only v=19 (the current version) and
// the argon2id variant are accepted; argon2i/argon2d are rejected so a stored
// hash cannot downgrade the algorithm. Parameters are read from the string (a
// deployment may choose the 46 MiB/t=1 profile); bounds keep a hostile stored
// value from asking for absurd memory.
func decodePHC(encoded string) (salt, key []byte, memory, timeCost uint32, threads uint8, keyLen uint32, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	var m, t uint64
	var p uint64
	for _, field := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			return nil, nil, 0, 0, 0, 0, ErrMalformedHash
		}
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return nil, nil, 0, 0, 0, 0, ErrMalformedHash
		}
		switch k {
		case "m":
			m = n
		case "t":
			t = n
		case "p":
			p = n
		default:
			return nil, nil, 0, 0, 0, 0, ErrMalformedHash
		}
	}
	if m < 8 || m > 1<<20 || t < 1 || t > 64 || p < 1 || p > 255 {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	key, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	return salt, key, uint32(m), uint32(t), uint8(p), uint32(len(key)), nil
}
