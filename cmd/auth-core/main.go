// Command auth-core is Belay's production authentication foreign,
// `go.auth_core`. It speaks the harness protocol exactly:
//
//	{"op":"call","fn":"go.auth_core","args":{"op":".login","id":"...","secret":"..."}}
//	{"ok":true,"result":{... AuthEvidence ...}}
//
// One request per process invocation, one JSON response on stdout. Auth
// failures are evidence values (`status: "denied"`), never a non-zero exit and
// never a stack trace. Protocol failures (bad JSON, unknown op) are ok:false.
//
// The binary reads deployment configuration only from the environment names
// the harness forwards explicitly (trusted tier):
//
//	BELAY_AUTH_USERS           JSON array of provisioned users (id/email/role/scope/hash)
//	BELAY_AUTH_KEY             HMAC-SHA256 session key, >= 32 bytes (hex or raw)
//	BELAY_AUTH_STATE_DIR       optional durable revocation directory
//	BELAY_AUTH_TTL_SECONDS     optional session lifetime
//	BELAY_OIDC_JWKS            optional pinned JWKS JSON
//	BELAY_OIDC_ISSUER          optional expected issuer
//	BELAY_OIDC_AUDIENCE        optional expected audience
//	BELAY_OIDC_NONCE           optional expected nonce
//
// It never prints a password, secret, token, or key. docs/AUTH-AUDIT.md is the
// review guide for this file and the authcore package.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/belay-lang/belay/authcore"
)

// now is the wall clock at the foreign boundary. It is a function so a test
// build can substitute it without changing the dispatch shape.
var now = time.Now

type request struct {
	Op   string                     `json:"op"`
	Fn   string                     `json:"fn"`
	Args map[string]json.RawMessage `json:"args"`
}

type response struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func main() {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	if err != nil && strings.TrimSpace(string(line)) == "" {
		emit(response{Error: "protocol: no request on stdin"})
		return
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		emit(response{Error: "protocol: invalid request"})
		return
	}
	if req.Op != "call" {
		emit(response{Error: "protocol: unknown op"})
		return
	}
	op := strings.TrimPrefix(argString(req.Args, "op"), ".")
	evidence, ferr := dispatch(op, req.Args)
	if ferr != nil {
		emit(response{Error: ferr.Error()})
		return
	}
	emit(response{OK: true, Result: evidence})
}

// dispatch runs one auth op. A configuration or parse failure is
// `unavailable` evidence (a value), not an ok:false protocol error: the caller
// must see an AuthError it can handle. The evidence also carries the reason,
// and the reason is echoed to stderr, so an operator sees WHY the core is
// unavailable instead of a bare status (M39/S1/A1). Neither the reason nor the
// stderr line ever includes a password, token, or key.
func dispatch(op string, args map[string]json.RawMessage) (authcore.Evidence, error) {
	users, uerr := authcore.LoadUsers(os.Getenv("BELAY_AUTH_USERS"))
	if uerr != nil {
		return unavailable(uerr.Error()), nil
	}
	store, serr := authcore.NewSessionStoreFromEnv()

	switch op {
	case "login":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.Login(users, store, argString(args, "id"), argString(args, "secret"), authcore.TTLFromEnv()), nil
	case "validate":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.ValidateToken(store, tokenArg(args)), nil
	case "destroy":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.DestroyToken(store, tokenArg(args)), nil
	case "verify":
		return authcore.VerifyPrincipal(users, argString(args, "id"), argString(args, "secret")), nil
	case "mint":
		// AP-2b: mint for a verified principal. The wire reuses the two string
		// slots: `id` is the subject, `secret` carries the verified role.
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.MintFromPrincipal(users, store, argString(args, "id"), argString(args, "secret")), nil
	case "bind":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.Bind(store, tokenArg(args)), nil
	case "verify_csrf":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		return authcore.VerifyCSRF(store, tokenArg(args), csrfArg(args)), nil
	case "oidc":
		if serr != nil {
			return unavailable(serr.Error()), nil
		}
		cfg := authcore.OIDCConfig{
			JWKS:     []byte(os.Getenv("BELAY_OIDC_JWKS")),
			Issuer:   os.Getenv("BELAY_OIDC_ISSUER"),
			Audience: os.Getenv("BELAY_OIDC_AUDIENCE"),
			Nonce:    os.Getenv("BELAY_OIDC_NONCE"),
		}
		return authcore.OIDCLogin(users, store, cfg, tokenArg(args), authcore.TTLFromEnv(), now()), nil
	case "health":
		return authcore.Evidence{Status: authcore.StatusOK, Provider: "auth_core"}, nil
	default:
		return authcore.Evidence{}, fmt.Errorf("unknown auth op")
	}
}

// unavailable renders a configuration failure as evidence the caller can
// handle, carrying the reason and reporting it to the operator's stderr. The
// status stays `unavailable`; the detail is additive, never a protocol error.
func unavailable(reason string) authcore.Evidence {
	if reason != "" {
		fmt.Fprintln(os.Stderr, "auth-core: unavailable: "+reason)
	}
	return authcore.Evidence{Status: authcore.StatusUnavailable, Reason: reason}
}

// tokenArg reads the opaque session token. The audited declaration names its
// two data parameters `id` and `secret` (the login shape); session operations
// reuse the same positional slots. Accept both spellings so the wire contract
// is explicit rather than accidental.
func tokenArg(args map[string]json.RawMessage) string {
	if v := argString(args, "token"); v != "" {
		return v
	}
	return argString(args, "id")
}

// csrfArg reads the CSRF token from the second data slot.
func csrfArg(args map[string]json.RawMessage) string {
	if v := argString(args, "csrf"); v != "" {
		return v
	}
	return argString(args, "secret")
}

// argString reads one string argument. Missing or non-string is "".
func argString(args map[string]json.RawMessage, name string) string {
	raw, ok := args[name]
	if !ok || len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func emit(resp response) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(resp)
}
