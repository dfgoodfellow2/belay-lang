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
	"github.com/belay-lang/belay/syntax"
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
		// Unreachable with the loader's own E_DEPLOYMENT, kept as a defensive
		// guard: an attested tier never proceeds without a resolved key.
		writeDiagnostics(stderr, belayerr.Deployment(1, 1, string(tier), "signing key",
			"attested tier resolved no signing key"))
		return interp.DataTrust{}, false
	}
	return trust, true
}

// tierChoice records the effective data tier and where it came from. TR-5
// makes the operator-owned world declaration the PRIMARY source; an explicit
// flag or environment value is an override that is printed loudly when it
// contradicts the world (never silently preferred, never silently dropped).
type tierChoice struct {
	// Tier is the effective tier text, as declared (parsed later by
	// authcore.ParseTier, which refuses an unknown value).
	Tier string
	// World is the selected world name.
	World string
	// Declared is the world's declared tier, empty when undeclared.
	Declared string
	// Source is "world", "default", "--deployment", or "BELAY_DEPLOYMENT".
	Source string
	// Override reports that an explicit flag/env value replaced the world's
	// declaration; Mismatch reports that the two differed.
	Override bool
	Mismatch bool
}

// provenance is the tier-source label the preamble prints, with the world named
// first: the world is the operator-owned profile.
func (c tierChoice) provenance() string {
	declared := c.Declared
	if declared == "" {
		declared = "undeclared"
	}
	out := "world " + c.World + ": declared " + declared
	if c.Override {
		out += ", overridden by " + c.Source + "=" + c.Tier
	}
	return out
}

// tierTextEqual compares two declared tiers without case/whitespace noise.
func tierTextEqual(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// chooseTier resolves the effective tier. The world declaration is primary; an
// explicit --deployment (flagExplicit) or BELAY_DEPLOYMENT (envExplicit) is an
// override. A contradicting override is printed loudly and used, because the
// operator asked for it deliberately; it is never applied silently.
//
// flagValue is the parsed --deployment value (which already defaults through
// BELAY_DEPLOYMENT), so an env-only override still carries the env value here.
func chooseTier(world, declared, flagValue string, flagExplicit, envExplicit bool, stderr io.Writer) tierChoice {
	world = strings.TrimSpace(world)
	if world == "" {
		world = "demo"
	}
	declared = strings.TrimSpace(declared)
	choice := tierChoice{Tier: declared, World: world, Declared: declared, Source: "world"}
	if choice.Tier == "" {
		choice.Tier = string(authcore.TierLocal)
		choice.Source = "default"
	}
	if !flagExplicit && !envExplicit {
		return choice
	}
	override := strings.TrimSpace(flagValue)
	if override == "" {
		override = string(authcore.TierLocal)
	}
	source := "BELAY_DEPLOYMENT"
	if flagExplicit {
		source = "--deployment"
	}
	choice.Tier = override
	choice.Source = source
	choice.Override = true
	choice.Mismatch = declared != "" && !tierTextEqual(override, declared)
	if choice.Mismatch {
		fmt.Fprintf(stderr,
			"belay deployment: WARNING: %s=%s overrides world %q declared deployment: %s — the world is operator-owned; an explicit override is deliberate\n",
			source, override, world, declared)
	}
	return choice
}

// declaredWorldDeployment returns the tier the selected world declares in these
// sources. A parse failure is ignored here (the gate owns it) and an undeclared
// world falls back to the local gym default. The base `demo` world declares
// local explicitly.
func declaredWorldDeployment(sources []check.Source, world string) string {
	world = strings.TrimSpace(world)
	if world == "" {
		world = "demo"
	}
	for _, s := range sources {
		f, err := syntax.Parse(s.Name, s.Src)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			wd, ok := d.(*syntax.WorldDecl)
			if !ok || wd.Name != world {
				continue
			}
			if tier := strings.TrimSpace(wd.Deployment); tier != "" {
				return tier
			}
		}
	}
	if world == "demo" {
		return string(authcore.TierLocal)
	}
	return ""
}

// declaredDeploymentAny returns the first non-empty deployment tier declared in
// these sources, together with its world name. `belay proof` is
// world-independent, so a project that declares one deployment world still gets
// that tier's grant rules.
func declaredDeploymentAny(sources []check.Source) (world, tier string) {
	for _, s := range sources {
		f, err := syntax.Parse(s.Name, s.Src)
		if err != nil {
			continue
		}
		for _, d := range f.Decls {
			wd, ok := d.(*syntax.WorldDecl)
			if !ok {
				continue
			}
			if t := strings.TrimSpace(wd.Deployment); t != "" {
				return wd.Name, t
			}
		}
	}
	return "", ""
}

// dataTierLine names the trust boundary in force, unconditionally. It carries
// the tier SOURCE (the world declaration, or the explicit override) and, in an
// attested tier, the effective key SOURCE (never material).
func dataTierLine(c tierChoice, trust interp.DataTrust) string {
	prov := c.provenance()
	if trust.Tier.Attested() {
		source := string(trust.KeySource)
		if source == "" {
			source = "unknown"
		}
		return "data tier: attested (" + prov + "; key: " + source + "; tier " + string(trust.Tier) +
			"; scope/v3 MAC verified, foreign clock authoritative)"
	}
	return "data tier: trusted-consumer local (" + prov + "; unattested v1; keyless) — the file is the boundary"
}

// defaultTierChoice is the keyless local choice for callers that have no world
// context (tests, an embedding's zero value).
func defaultTierChoice() tierChoice {
	return tierChoice{Tier: string(authcore.TierLocal), World: "demo", Declared: string(authcore.TierLocal), Source: "default"}
}

// grantConfigFor carries the resolved tier and key into the checker's grant
// parser. The key is the same TR-2 master the scope claim uses; the grant/v1
// domain label keeps the two claims apart. A local keyless tier passes an empty
// key: plain tokens stay accepted there, while a signed token is absent because
// it cannot be verified (never silently trusted).
func grantConfigFor(trust interp.DataTrust) check.GrantConfig {
	return check.GrantConfig{Tier: trust.Tier, Key: trust.Key, KeySource: trust.KeySource}
}

// resolveGrantConfigFor resolves the EFFECTIVE tier and key for commands that do
// not otherwise need a data tier (`check`, `proof`). The caller has already
// chosen the tier (world primary, flag/env override); an attested tier with no
// key is E_DEPLOYMENT, never a silent local downgrade.
func resolveGrantConfigFor(tierText string, keyFD int, keyMount string, stderr io.Writer) (check.GrantConfig, bool) {
	trust, ok := resolveDataTier(tierText, keyFD, keyMount, stderr)
	if !ok {
		return check.GrantConfig{}, false
	}
	return grantConfigFor(trust), true
}

// resolveGrantConfig keeps the env-only entry point for callers that have no
// parsed world (tests, embeddings). CLI doors use resolveGrantConfigFor with
// the world-derived choice.
func resolveGrantConfig(stderr io.Writer) (check.GrantConfig, bool) {
	return resolveGrantConfigFor(defaultDeployment(), defaultKeyFD(), defaultKeyMount(), stderr)
}
