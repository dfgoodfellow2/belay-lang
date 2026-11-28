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
// Audit surface (see docs/AUTH-AUDIT.md) is the WHOLE authcore/ package, not
// one file:
//   - authcore.go: Argon2id Hash/Verify, PHC encode/decode, the dummy hash.
//   - session.go: HMAC-SHA256 session mint/validate/destroy, CSRF derivation,
//     and file-backed revocation.
//   - evidence.go: the AuthEvidence wire record and the login/validate/destroy
//     operations built on the two files above.
//   - oidc.go: optional RS256 ID-token verification against a pinned JWKS.
//   - cmd/auth-core/main.go: the harness-protocol wrapper for go.auth_core.
//
// Session cryptography lives in session.go. It is the same package as the
// password code and is audited together with it; a review that stops at
// authcore.go has not seen the trust boundary.
//
// Hash/Verify is Argon2id at the OWASP 19 MiB / t=2 / p=1 profile with a fresh
// 16-byte salt and a 32-byte key. A stored hash below that profile's floors is
// refused, so a legacy hash needs an explicit re-hash migration and is never
// silently accepted. A stored hash above the deployment's memory budget is
// refused before any KDF allocation, so a hostile stored value cannot force an
// unbounded allocation.
//
// DummyVerify computes one fixed dummy hash for unknown users so an unknown
// email and a wrong password take the same KDF path.
//
// Session tokens are HMAC-SHA256 over a versioned base64url payload with a
// per-deployment key from BELAY_AUTH_KEY. The key is never logged and has no
// default. No function in this package writes a password, secret, token, or key
// to stdout, stderr, or an error string.
package authcore

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters. These are the OWASP-recommended 19 MiB / t=2 / p=1
// profile (design §2.10). They are exported so the audit doc and tests can
// pin the exact numbers and a deployment cannot silently weaken them.
//
// They are also the policy floor: Hash always produces at least these values,
// and Verify refuses a stored hash that is below any of them (see Verify).
const (
	ArgonMemoryKiB = 19 * 1024
	ArgonTime      = 2
	ArgonThreads   = 1
	SaltLength     = 16
	KeyLength      = 32

	// DefaultArgonMaxMiB is the default deployment budget for a stored hash's
	// memory parameter. It replaces the former 1 GiB decode ceiling: 1 GiB per
	// verification is an attacker-controlled denial-of-service, not a
	// legitimate profile. A deployment whose reviewed profile needs more sets
	// BELAY_ARGON_MAX_MIB at process start; anything above 1 GiB is still
	// refused, and anything below the 19 MiB floor falls back to this default.
	DefaultArgonMaxMiB = 128
)

// argonMaxKiB is the memory ceiling resolved once at package initialization
// (process start) from BELAY_ARGON_MAX_MIB. It is a var only so authcore's own
// tests can exercise the knob; production never mutates it.
//
// The variable is the transport, not the authority: the belay driver fills it
// from the project's human-owned `.belay-policy` (`argon_max_mib N`) and only
// forwards it to the trusted foreign. An ambient BELAY_ARGON_MAX_MIB in the
// operator's shell is not consulted by a policy-gated run (M39).
var argonMaxKiB = ResolveArgonMaxKiB(os.Getenv("BELAY_ARGON_MAX_MIB"), os.Stderr)

// ResolveArgonMaxKiB turns a BELAY_ARGON_MAX_MIB value into a KiB ceiling and
// reports an invalid configuration loudly. An empty value is the documented
// default (128 MiB), not an error. An unparseable, below-floor, or above-1-GiB
// value falls back to the default rather than weakening or bricking
// authentication, but the fallback is never silent: warn receives a line that
// names the rejected value and the budget actually in force (S1/A1). A nil
// warn discards the line.
func ResolveArgonMaxKiB(raw string, warn io.Writer) uint32 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultArgonMaxMiB * 1024
	}
	const (
		minMiB = (ArgonMemoryKiB + 1023) / 1024 // 19 MiB, the baseline floor
		maxMiB = 1 << 10                        // 1 GiB, the hard ceiling
	)
	fallback := uint32(DefaultArgonMaxMiB * 1024)
	n, err := strconv.ParseUint(raw, 10, 32)
	switch {
	case err != nil:
		warnArgon(warn, "BELAY_ARGON_MAX_MIB=%q is not an integer; using the %d MiB default", raw, DefaultArgonMaxMiB)
		return fallback
	case n < minMiB:
		warnArgon(warn, "BELAY_ARGON_MAX_MIB=%d is below the %d MiB floor; using the %d MiB default", n, minMiB, DefaultArgonMaxMiB)
		return fallback
	case n > maxMiB:
		warnArgon(warn, "BELAY_ARGON_MAX_MIB=%d is above the %d MiB cap; using the %d MiB default", n, maxMiB, DefaultArgonMaxMiB)
		return fallback
	}
	return uint32(n) * 1024
}

// warnArgon writes one loud fallback line. It never includes a secret; the
// value is deployment configuration.
func warnArgon(w io.Writer, format string, args ...any) {
	if w == nil {
		return
	}
	fmt.Fprintf(w, "authcore: "+format+"\n", args...)
}

// resolveArgonMaxKiB is the silent form kept for the package's own resolution
// tests. It has the same fail-safe direction as ResolveArgonMaxKiB; production
// paths use the loud form above.
func resolveArgonMaxKiB(raw string) uint32 {
	return ResolveArgonMaxKiB(raw, nil)
}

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
// constant time. A malformed hash, a hash below the policy floor, or a hash
// above the deployment memory budget is false, never an error that could leak
// whether the account exists.
//
// The policy floor is the documented baseline: m >= ArgonMemoryKiB,
// t >= ArgonTime, salt >= SaltLength, key >= KeyLength. A legacy hash below the
// floor (for example the older 46 MiB / t=1 or a short-salt record) is not
// accepted for authentication. The migration path is explicit: verify the
// password against the legacy scheme with a dedicated, reviewed code path, then
// Hash and store the new PHC string on successful login. Never lower the floor
// to make a legacy record work.
//
// Verify must be called only with a stored hash from deployment configuration,
// never with a hash string supplied by a client. The ceiling, duplicate-key,
// and malformed checks are a fast-fail safety net behind that boundary, not a
// substitute for it (docs/AUTH-AUDIT.md).
func Verify(encoded, password string) bool {
	salt, want, memory, timeCost, threads, keyLen, err := decodePHC(encoded)
	if err != nil {
		return false
	}
	if memory < ArgonMemoryKiB || timeCost < ArgonTime || len(salt) < SaltLength || keyLen < KeyLength {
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
// hash cannot downgrade the algorithm. Each of m, t, and p must appear exactly
// once: a duplicate parameter is malformed, not last-wins. Parameters are read
// from the string, but m is bounded by the deployment budget resolved from
// BELAY_ARGON_MAX_MIB (128 MiB by default) so a hostile stored value cannot
// ask for an expensive allocation. The 8-64 byte salt / 16-64 byte key ranges
// here are the parser's absolute bounds; Verify applies the stricter policy
// floor (16 / 32).
func decodePHC(encoded string) (salt, key []byte, memory, timeCost uint32, threads uint8, keyLen uint32, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	var m, t, p uint64
	var seenM, seenT, seenP bool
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
			if seenM {
				return nil, nil, 0, 0, 0, 0, ErrMalformedHash
			}
			seenM = true
			m = n
		case "t":
			if seenT {
				return nil, nil, 0, 0, 0, 0, ErrMalformedHash
			}
			seenT = true
			t = n
		case "p":
			if seenP {
				return nil, nil, 0, 0, 0, 0, ErrMalformedHash
			}
			seenP = true
			p = n
		default:
			return nil, nil, 0, 0, 0, 0, ErrMalformedHash
		}
	}
	if !seenM || !seenT || !seenP {
		return nil, nil, 0, 0, 0, 0, ErrMalformedHash
	}
	if m < 8 || m > uint64(argonMaxKiB) || t < 1 || t > 64 || p < 1 || p > 255 {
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
