package authcore

// Signing-key provenance (trust-arc TR-2, §4.3).
//
// Attestation only helps if the key is outside the agent's reach. A MAC whose
// key sits in the environment the agent can write is a speed bump, not a
// boundary. This loader is therefore a fail-closed LADDER, tried in this order:
//
//  1. supervisor fd       — fd 3 by convention, or the fd named by --key-fd.
//                           The supervisor writes the secret and never exposes
//                           a path the agent can reopen.
//  2. read-only secret    — an operator-mounted file (Kubernetes secret volume,
//     mount path            systemd LoadCredential, a 0400 file outside the
//                           workspace). A path inside the repository or
//                           workspace is refused: that is agent-writable.
//  3. keyring             — a deployment-supplied lookup (kernel keyring,
//                           secret service). The adapter is a function so the
//                           audited loader has no ambient dependency.
//  4. BELAY_KEY env       — LOCAL TIER ONLY. The environment is transport here,
//                           never authority. In ci/shared the loader refuses it
//                           even when it is the only configured source.
//
// A configured rung that fails does NOT fall through to a weaker one: that is
// the fail-closed rule. Only an unconfigured rung is skipped.
//
// The key is never logged, formatted, serialized, or placed in an error. The
// loader returns a redacted source name and warnings; the bytes live only in
// the caller's LoadedKey.

import (
	"bytes"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// SupervisorKeyFD is the conventional supervisor key descriptor.
const SupervisorKeyFD = 3

// DefaultKeyEnv is the local-tier environment transport.
const DefaultKeyEnv = "BELAY_KEY"

// maxKeyBytes bounds a key read so a hostile descriptor cannot force an
// unbounded allocation. A key is 32 bytes; 4 KiB is generous for hex text and
// accidental newlines.
const maxKeyBytes = 4096

// Tier is the declared deployment tier (trust-arc §4.6/§4.7). The tier is
// declared by the operator, not sniffed from the host: detection by uid or
// container marker is ambient and fragile.
type Tier string

const (
	// TierLocal is a single-user local run. Documented trusted consumer; env
	// transport is permitted (with a loud warning).
	TierLocal Tier = "local"
	// TierCI is an ephemeral runner. Attestation is required; env is refused.
	TierCI Tier = "ci"
	// TierShared is a shared host or multi-tenant server. Attestation is
	// required; env is refused.
	TierShared Tier = "shared"
)

// Attested reports whether the tier requires a key outside the environment.
func (t Tier) Attested() bool { return t == TierCI || t == TierShared }

// Valid reports whether the tier is one of the three declared values.
func (t Tier) Valid() bool {
	return t == TierLocal || t == TierCI || t == TierShared
}

// ParseTier turns a declared string into a Tier. Unknown values are refused;
// they never silently default to local.
func ParseTier(s string) (Tier, error) {
	t := Tier(strings.TrimSpace(strings.ToLower(s)))
	if !t.Valid() {
		return "", belayerr.Key(1, 1, "", "unknown deployment tier "+strconv.Quote(s), "declared tiers are local, ci, shared")
	}
	return t, nil
}

// KeySource names the rung that supplied a key. It never contains material.
type KeySource string

const (
	KeySourceFD    KeySource = "supervisor-fd"
	KeySourceMount KeySource = "secret-mount"
	KeySourceRing  KeySource = "keyring"
	KeySourceEnv   KeySource = "env"
)

// KeyringLookup resolves a key from a deployment keyring. It is a function so
// the audited loader stays free of a Linux-only syscall or an external process;
// the production adapter is a thin wrapper over the kernel keyring or secret
// service and returns the raw key bytes.
type KeyringLookup func() ([]byte, error)

// KeyConfig is the explicit provenance configuration. No field is ambient
// except the environment lookup (overridable for tests) and the current
// working directory when no workspace root is named.
type KeyConfig struct {
	// Tier is required; an empty tier is refused rather than defaulted.
	Tier Tier
	// FD is the supervisor descriptor. -1 (or any negative) means unconfigured.
	// 0 is stdin and is deliberately allowed only when named explicitly: the
	// caller owns the descriptor, not this loader.
	FD int
	// MountPath is a read-only secret mount. Empty means unconfigured.
	MountPath string
	// Keyring is a deployment-supplied lookup. nil means unconfigured.
	Keyring KeyringLookup
	// EnvVar is the environment name for the local transport; empty selects
	// DefaultKeyEnv.
	EnvVar string
	// Getenv overrides the environment lookup for tests; nil selects os.Getenv.
	Getenv func(string) string
	// WorkspaceRoot is the agent-writable root that a mount path must not sit
	// under. Empty selects the current working directory (and its repository
	// root, discovered by walking up for .git / .belay-policy).
	WorkspaceRoot string
	// ProtectedRoots are additional agent-writable roots a mount path must not
	// sit under (a foreign's declared fs_root, a temp workspace, etc.).
	ProtectedRoots []string
}

// LoadedKey is a resolved signing key plus redacted provenance. The key is
// returned to the caller and to no one else; String/GoString print only the
// source.
type LoadedKey struct {
	Key      []byte
	Source   KeySource
	Warnings []string
}

// String reports provenance without key material.
func (k LoadedKey) String() string {
	if k.Source == "" {
		return "LoadedKey{unset}"
	}
	return "LoadedKey{source:" + string(k.Source) + ", redacted}"
}

// GoString mirrors String for %#v.
func (k LoadedKey) GoString() string { return k.String() }

// LoadSigningKey resolves the deployment key through the provenance ladder.
// Every failure is E_KEY; no failure falls through to a weaker source.
func LoadSigningKey(cfg KeyConfig) (LoadedKey, error) {
	if !cfg.Tier.Valid() {
		return LoadedKey{}, belayerr.Key(1, 1, "", "signing key loader has no valid deployment tier",
			"set the world's declared deployment: local | ci | shared")
	}

	warnings := make([]string, 0, 1)

	// 1. Supervisor fd.
	if cfg.FD >= 0 {
		raw, err := readFD(cfg.FD)
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceFD, err.Error())
		}
		key, err := normalizeKeyMaterial(raw)
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceFD, err.Error())
		}
		return LoadedKey{Key: key, Source: KeySourceFD, Warnings: warnings}, nil
	}

	// 2. Read-only secret mount.
	if strings.TrimSpace(cfg.MountPath) != "" {
		raw, err := readMount(cfg)
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceMount, err.Error())
		}
		key, err := normalizeKeyMaterial(raw)
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceMount, err.Error())
		}
		return LoadedKey{Key: key, Source: KeySourceMount, Warnings: warnings}, nil
	}

	// 3. Keyring.
	if cfg.Keyring != nil {
		raw, err := cfg.Keyring()
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceRing, err.Error())
		}
		key, err := normalizeKeyMaterial(raw)
		if err != nil {
			return LoadedKey{}, keySourceErr(KeySourceRing, err.Error())
		}
		return LoadedKey{Key: key, Source: KeySourceRing, Warnings: warnings}, nil
	}

	// 4. Environment — local tier only.
	envVar := cfg.EnvVar
	if envVar == "" {
		envVar = DefaultKeyEnv
	}
	getenv := cfg.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	raw := getenv(envVar)
	if strings.TrimSpace(raw) == "" {
		if cfg.Tier.Attested() {
			// TR-5: attestation is required but the deployment supplied no
			// element at all. That is E_DEPLOYMENT (the tier cannot be
			// honoured), not E_KEY (a configured source that failed).
			return LoadedKey{}, belayerr.Deployment(1, 1, string(cfg.Tier), "signing key",
				"no signing key is configured for the attested tier",
				"an attested tier cannot verify a scope or grant claim without a key")
		}
		return LoadedKey{}, belayerr.Key(1, 1, "", "no signing key available",
			"configure a supervisor fd, a read-only secret mount, or a keyring",
			"BELAY_KEY is available only in the declared local tier")
	}
	if cfg.Tier.Attested() {
		return LoadedKey{}, belayerr.Key(1, 1,
			envVar+" is not acceptable in the "+string(cfg.Tier)+" tier",
			"the environment is agent-writable transport, never authority in ci/shared",
			"provision the key by supervisor fd, read-only secret mount, or keyring")
	}
	key, err := LoadKey(raw)
	if err != nil {
		return LoadedKey{}, keySourceErr(KeySourceEnv, "environment key is empty or shorter than 32 bytes")
	}
	warnings = append(warnings,
		"BELAY_KEY local-tier transport: the key is readable by an agent that can read this process's environment; use a supervisor fd or read-only secret mount outside the local tier")
	return LoadedKey{Key: key, Source: KeySourceEnv, Warnings: warnings}, nil
}

// readFD reads at most maxKeyBytes from fd without closing it (the descriptor
// belongs to the supervisor/caller).
func readFD(fd int) ([]byte, error) {
	if fd < 0 {
		return nil, belayerr.Key(1, 1, "", "key fd is negative")
	}
	f := os.NewFile(uintptr(fd), "belay-signing-key")
	if f == nil {
		return nil, belayerr.Key(1, 1, "", "key fd "+strconv.Itoa(fd)+" is not open")
	}
	// Do not Close: the supervisor owns the descriptor and may reuse it.
	data, err := io.ReadAll(io.LimitReader(f, maxKeyBytes+1))
	if err != nil {
		return nil, belayerr.Key(1, 1, "", "read key fd "+strconv.Itoa(fd)+": "+err.Error())
	}
	if len(data) == 0 {
		return nil, belayerr.Key(1, 1, "", "key fd "+strconv.Itoa(fd)+" is empty")
	}
	if len(data) > maxKeyBytes {
		return nil, belayerr.Key(1, 1, "", "key fd "+strconv.Itoa(fd)+" is larger than any key")
	}
	return data, nil
}

// readMount reads a secret-mount file after proving it is not agent-writable:
// it must not resolve under the workspace, repository, or another protected
// root, must be a regular file, and must not be group/other writable.
func readMount(cfg KeyConfig) ([]byte, error) {
	path := cfg.MountPath
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, belayerr.Key(1, 1, "", "key mount path is not absolute-able")
	}
	real := abs
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		real = resolved
	}
	for _, root := range protectedRoots(cfg) {
		if within(root, real) || within(root, abs) {
			return nil, belayerr.Key(1, 1,
				"key mount path is inside agent-writable territory: "+root,
				"a key file under the repository or workspace is refused; use a supervisor fd or a read-only mount outside it")
		}
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, belayerr.Key(1, 1, "", "key mount is unreadable")
	}
	if !info.Mode().IsRegular() {
		return nil, belayerr.Key(1, 1, "", "key mount is not a regular file")
	}
	if info.Mode().Perm()&0o022 != 0 {
		return nil, belayerr.Key(1, 1, "", "key mount is group/other-writable",
			"mount it read-only (mode 0400 or 0600, no group/other write)")
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, belayerr.Key(1, 1, "", "key mount is unreadable")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxKeyBytes+1))
	if err != nil {
		return nil, belayerr.Key(1, 1, "", "read key mount: "+err.Error())
	}
	if len(data) == 0 {
		return nil, belayerr.Key(1, 1, "", "key mount is empty")
	}
	if len(data) > maxKeyBytes {
		return nil, belayerr.Key(1, 1, "", "key mount is larger than any key")
	}
	return data, nil
}

// protectedRoots is the set of agent-writable roots. It includes the declared
// workspace (or cwd), every ancestor that looks like a repository root, and the
// caller's extra roots.
func protectedRoots(cfg KeyConfig) []string {
	roots := make([]string, 0, len(cfg.ProtectedRoots)+2)
	if strings.TrimSpace(cfg.WorkspaceRoot) != "" {
		roots = appendRoot(roots, cfg.WorkspaceRoot)
		return append(roots, cfg.ProtectedRoots...)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return append(roots, cfg.ProtectedRoots...)
	}
	roots = appendRoot(roots, cwd)
	for dir := cwd; ; {
		if isRepoRoot(dir) {
			roots = appendRoot(roots, dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return append(roots, cfg.ProtectedRoots...)
}

func appendRoot(roots []string, root string) []string {
	abs, err := filepath.Abs(root)
	if err != nil {
		return roots
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	for _, r := range roots {
		if r == abs {
			return roots
		}
	}
	return append(roots, abs)
}

func isRepoRoot(dir string) bool {
	for _, marker := range []string{".git", ".belay-policy", ".belay-audit"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

// within reports whether path is root or beneath it.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// normalizeKeyMaterial turns a provisioned key into bytes: a trailing CR/LF is
// stripped (secret files end with a newline), a 64-character hex string is
// decoded, and the 32-byte floor is enforced. Only the trailing newline is
// removed so a raw binary key is not silently altered.
func normalizeKeyMaterial(raw []byte) ([]byte, error) {
	raw = bytes.TrimRight(raw, "\r\n")
	if len(raw) == 2*MinKeyBytes && isHex(raw) {
		decoded := make([]byte, MinKeyBytes)
		if _, err := hex.Decode(decoded, raw); err == nil {
			return decoded, nil
		}
	}
	if len(raw) < MinKeyBytes {
		return nil, belayerr.Key(1, 1,
			"signing key is shorter than "+strconv.Itoa(MinKeyBytes)+" bytes",
			"got "+strconv.Itoa(len(raw))+" bytes")
	}
	return append([]byte(nil), raw...), nil
}

func isHex(b []byte) bool {
	for _, c := range b {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// keySourceErr wraps a rung's reason in E_KEY. message never contains the key.
func keySourceErr(source KeySource, msg string) error {
	hints := []string{
		"the provenance ladder does not fall through: a configured source that fails refuses the key",
	}
	return belayerr.Key(1, 1, string(source), msg, hints...)
}
