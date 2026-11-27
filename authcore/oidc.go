package authcore

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// OIDC support is deliberately narrow: RS256 ID tokens verified against a
// pinned JWKS, with the claims the production checklist names (iss, aud, exp,
// iat, nonce, azp). Authorization-code + PKCE is the caller's flow; this
// package verifies the resulting ID token and maps its email through the same
// provisioning table as password login. HS256 and alg=none are refused.
//
// This file is optional at the run boundary: a deployment that does not set
// BELAY_OIDC_JWKS never reaches it, and an attempt returns AuthError.unavailable.

// OIDCConfig is the pinned verifier configuration. All fields are
// configuration, never read from the token being verified.
type OIDCConfig struct {
	JWKS     []byte
	Issuer   string
	Audience string
	Nonce    string // optional; when set, the token must match it
}

// OIDCClaims is the subset this core consumes. Extra claims are ignored.
type OIDCClaims struct {
	Subject  string
	Email    string
	Issuer   string
	Audience []string
	Nonce    string
	AZP      string
	Issued   int64
	Expires  int64
}

// VerifyIDToken verifies an RS256 ID token. Returned errors are sentinel
// strings ("denied" / "expired") so the caller can map them to an AuthError
// case without leaking parser detail.
func VerifyIDToken(cfg OIDCConfig, token string, now time.Time) (OIDCClaims, error) {
	if len(cfg.JWKS) == 0 || cfg.Issuer == "" || cfg.Audience == "" {
		return OIDCClaims{}, errors.New("unavailable")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return OIDCClaims{}, errors.New("denied")
	}
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return OIDCClaims{}, errors.New("denied")
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil || header.Alg != "RS256" {
		// No algorithm confusion: only RS256 is accepted, and the key comes
		// from the pinned JWKS, never from the token header.
		return OIDCClaims{}, errors.New("denied")
	}
	if header.Kid == "" {
		// M37: an empty kid is not a wildcard. Without an exact key id there is
		// no safe choice among pinned keys, so the token is refused.
		return OIDCClaims{}, errors.New("denied")
	}
	pub, err := keyFromJWKS(cfg.JWKS, header.Kid)
	if err != nil {
		return OIDCClaims{}, errors.New("denied")
	}
	signed := []byte(parts[0] + "." + parts[1])
	sum := sha256.Sum256(signed)
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig) != nil {
		return OIDCClaims{}, errors.New("denied")
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return OIDCClaims{}, errors.New("denied")
	}
	dec := json.NewDecoder(strings.NewReader(string(claimsJSON)))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return OIDCClaims{}, errors.New("denied")
	}
	c := OIDCClaims{
		Subject: str(raw["sub"]),
		Email:   str(raw["email"]),
		Issuer:  str(raw["iss"]),
		Nonce:   str(raw["nonce"]),
		AZP:     str(raw["azp"]),
		Issued:  num(raw["iat"]),
		Expires: num(raw["exp"]),
	}
	c.Audience = aud(raw["aud"])
	if c.Subject == "" || c.Email == "" {
		return OIDCClaims{}, errors.New("denied")
	}
	if c.Issuer != cfg.Issuer {
		return OIDCClaims{}, errors.New("denied")
	}
	if !contains(c.Audience, cfg.Audience) {
		return OIDCClaims{}, errors.New("denied")
	}
	if c.AZP != "" && c.AZP != cfg.Audience {
		return OIDCClaims{}, errors.New("denied")
	}
	if cfg.Nonce != "" && subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(cfg.Nonce)) != 1 {
		return OIDCClaims{}, errors.New("denied")
	}
	n := now.Unix()
	if c.Expires == 0 || c.Expires <= n-int64(ClockSkew/time.Second) {
		return OIDCClaims{}, errors.New("expired")
	}
	if c.Issued == 0 || c.Issued > n+int64(ClockSkew/time.Second) {
		return OIDCClaims{}, errors.New("denied")
	}
	return c, nil
}

// OIDCLogin verifies an ID token and mints a session for the provisioned user
// whose email the token asserts. The token's email is an input to the
// provisioning map, not an authority: an unprovisioned email is denied.
func OIDCLogin(users []User, store *SessionStore, cfg OIDCConfig, token string, ttl time.Duration, now time.Time) Evidence {
	claims, err := VerifyIDToken(cfg, token, now)
	if err != nil {
		return Evidence{Status: statusFor(err), Provider: "oidc"}
	}
	idx, ok := findUser(users, claims.Email)
	if !ok {
		return Evidence{Status: StatusDenied, Provider: "oidc"}
	}
	_, evidence, err := mintEvidence(store, users[idx], ttl, "oidc")
	if err != nil {
		return Evidence{Status: StatusUnavailable, Provider: "oidc"}
	}
	return evidence
}

// keyFromJWKS finds the RSA key whose kid matches exactly. An empty kid is
// refused (M37): there is no sole-key fallback, because a token without a key id
// must not pick a key out of the pinned set.
func keyFromJWKS(jwks []byte, kid string) (*rsa.PublicKey, error) {
	if kid == "" {
		return nil, fmt.Errorf("authcore: token has no kid")
	}
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(jwks, &set); err != nil {
		return nil, err
	}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || k.Kid != kid {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		e := 0
		for _, b := range eBytes {
			e = e<<8 | int(b)
		}
		if e == 0 {
			continue
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
	}
	return nil, fmt.Errorf("authcore: no RSA key in JWKS")
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, _ := x.Int64()
		return n
	case float64:
		return int64(x)
	}
	return 0
}

func aud(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if subtle.ConstantTimeCompare([]byte(s), []byte(want)) == 1 {
			return true
		}
	}
	return false
}
