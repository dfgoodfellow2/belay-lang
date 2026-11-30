package main

// TR-3: the data-plane deployment tier (declared, not detected) and its key
// provenance. The tier is operator configuration: `local` keeps the documented
// trusted-consumer v1 wire (keyless), while `ci`/`shared` require an attested
// v2 scope claim and a signing key from the TR-2 provenance ladder. A declared
// tier that cannot supply a key is a fail-closed E_KEY, never a silent
// downgrade to local. The tier preamble always prints which boundary is in
// force and, in an attested tier, the effective key SOURCE (never material).

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
)

// defaultDeployment reads the declared tier from BELAY_DEPLOYMENT, falling back
// to local (the gym / single-user default). Unknown values are refused by
// authcore.ParseTier, never defaulted.
func defaultDeployment() string {
	if v := strings.TrimSpace(os.Getenv("BELAY_DEPLOYMENT")); v != "" {
		return v
	}
	return string(authcore.TierLocal)
}

// defaultKeyFD reads an explicit supervisor descriptor from BELAY_KEY_FD. The
// default is -1 (unconfigured): the loader's ladder only tries a rung the
// operator configured. For the local tier, no key is loaded at all.
func defaultKeyFD() int {
	raw := strings.TrimSpace(os.Getenv("BELAY_KEY_FD"))
	if raw == "" {
		return -1
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return n
}

// defaultKeyMount reads a read-only secret-mount path from BELAY_KEY_MOUNT.
func defaultKeyMount() string {
	return strings.TrimSpace(os.Getenv("BELAY_KEY_MOUNT"))
}

// resolveDataTier parses the DECLARED tier and resolves the signing key when
// the tier requires attestation. It writes diagnostics (and returns false) on
// any refusal: an unknown tier, or an attested tier with no key (E_KEY naming
// the ladder). It never falls back to the local tier.
func resolveDataTier(tierText string, keyFD int, keyMount string, stderr io.Writer) (interp.DataTrust, bool) {
	// An undeclared tier defaults to local (the gym / single-user default),
	// including a serveConfig built directly by a test or an embedding. A
	// non-empty unknown value is refused, never silently defaulted.
	if strings.TrimSpace(tierText) == "" {
		tierText = string(authcore.TierLocal)
	}
	tier, err := authcore.ParseTier(tierText)
	if err != nil {
		writeDiagnostics(stderr, err)
		return interp.DataTrust{}, false
	}
	trust := interp.DataTrust{Tier: tier}
	if !tier.Attested() {
		// Local tier: the scope wire stays v1, but a SIGNED BELAY_GRANTS token
		// can still be verified when the operator explicitly configured a key
		// source (a local transport is permitted here). With no source, the
		// plain v1 grant remains accepted: the local user is the grantor.
		// A zero-value keyFD (int zero) is a struct default, not stdin: only a
		// positive descriptor is an explicit local key source. Reads from fd 0
		// would consume the program's stdin, so they are never implicit.
		localFD := keyFD
		if localFD <= 0 {
			localFD = -1
		}
		if localFD > 0 || strings.TrimSpace(keyMount) != "" || strings.TrimSpace(os.Getenv(authcore.DefaultKeyEnv)) != "" {
			loaded, lerr := authcore.LoadSigningKey(authcore.KeyConfig{
				Tier:      tier,
				FD:        localFD,
				MountPath: keyMount,
			})
			if lerr != nil {
				writeDiagnostics(stderr, lerr)
				return interp.DataTrust{}, false
			}
			for _, w := range loaded.Warnings {
				fmt.Fprintln(stderr, "belay data tier: note: "+w)
			}
			trust.Key = loaded.Key
			trust.KeySource = loaded.Source
			fmt.Fprintln(stderr, "belay grants: local tier verifies signed BELAY_GRANTS with key source "+
				string(loaded.Source)+"; the scope wire stays v1 (unattested)")
		}
		return trust, true
	}
	loaded, lerr := authcore.LoadSigningKey(authcore.KeyConfig{
		Tier:      tier,
		FD:        keyFD,
		MountPath: keyMount,
	})
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return interp.DataTrust{}, false
	}
	for _, w := range loaded.Warnings {
		fmt.Fprintln(stderr, "belay data tier: note: "+w)
	}
	trust.Key = loaded.Key
	trust.KeySource = loaded.Source
	if keyFD < 0 && strings.TrimSpace(keyMount) == "" {
		// Unreachable with the loader's own E_KEY, kept as a defensive guard:
		// an attested tier never proceeds without a resolved key.
		writeDiagnostics(stderr, belayerr.Key(1, 1, "", "attested tier resolved no signing key",
			"configure a supervisor fd or a read-only secret mount"))
		return interp.DataTrust{}, false
	}
	return trust, true
}

// dataTierLine names the trust boundary in force, unconditionally. The local
// line keeps the phase-1 wording; an attested tier names the effective key
// SOURCE (never material) and states that the foreign clock is authoritative.
func dataTierLine(trust interp.DataTrust) string {
	if trust.Tier.Attested() {
		source := string(trust.KeySource)
		if source == "" {
			source = "unknown"
		}
		return "data tier: attested (key: " + source + "; tier " + string(trust.Tier) +
			"; scope/v1 MAC verified, foreign clock authoritative)"
	}
	return "data tier: trusted-consumer local (unattested v1; keyless) — the file is the boundary"
}

// grantConfigFor carries the resolved tier and key into the checker's grant
// parser. The key is the same TR-2 master the scope claim uses; the grant/v1
// domain label keeps the two claims apart. A local keyless tier passes an empty
// key: plain tokens stay accepted there, while a signed token is absent because
// it cannot be verified (never silently trusted).
func grantConfigFor(trust interp.DataTrust) check.GrantConfig {
	return check.GrantConfig{Tier: trust.Tier, Key: trust.Key, KeySource: trust.KeySource}
}

// resolveGrantConfig resolves the DECLARED tier and key for commands that do
// not otherwise need a data tier (`check`, `proof`). It reads the same
// deployment/key configuration as `run`/`serve`; an attested tier with no key
// is E_KEY, never a silent local downgrade.
func resolveGrantConfig(stderr io.Writer) (check.GrantConfig, bool) {
	trust, ok := resolveDataTier(defaultDeployment(), defaultKeyFD(), defaultKeyMount(), stderr)
	if !ok {
		return check.GrantConfig{}, false
	}
	return grantConfigFor(trust), true
}
