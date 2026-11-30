package authcore

import (
	stderrors "errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func keyBytes(c byte) []byte { return []byte(strings.Repeat(string(c), MinKeyBytes)) }

// pipeKey writes a key to a pipe and returns the read descriptor. The write end
// is closed so reading reaches EOF (the supervisor contract: write, then close).
func pipeKey(t *testing.T, raw []byte) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func writeKeyFile(t *testing.T, path string, raw []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, raw, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestKeyFromSupervisorFD(t *testing.T) {
	want := keyBytes('s')
	f := pipeKey(t, want)
	loaded, err := LoadSigningKey(KeyConfig{
		Tier: TierLocal,
		FD:   int(f.Fd()),
	})
	if err != nil {
		t.Fatalf("LoadSigningKey: %v", err)
	}
	if loaded.Source != KeySourceFD {
		t.Fatalf("source = %q, want %q", loaded.Source, KeySourceFD)
	}
	if string(loaded.Key) != string(want) {
		t.Fatal("fd key bytes differ")
	}
}

// TestFDPrecedenceOverEnvironment: the fd wins even when BELAY_KEY is valid.
func TestFDPrecedenceOverEnvironment(t *testing.T) {
	want := keyBytes('f')
	f := pipeKey(t, want)
	envKey := strings.Repeat("ab", 32) // 32 bytes after hex decode
	loaded, err := LoadSigningKey(KeyConfig{
		Tier:   TierLocal,
		FD:     int(f.Fd()),
		Getenv: func(string) string { return envKey },
	})
	if err != nil {
		t.Fatalf("LoadSigningKey: %v", err)
	}
	if loaded.Source != KeySourceFD {
		t.Fatalf("source = %q, want fd", loaded.Source)
	}
	if string(loaded.Key) != string(want) {
		t.Fatal("fd key did not win over env")
	}
}

// TestConfiguredFDRFailClosed: a short fd key is E_KEY and does NOT fall
// through to a perfectly valid env key.
func TestConfiguredFDFailClosed(t *testing.T) {
	f := pipeKey(t, []byte("short"))
	_, err := LoadSigningKey(KeyConfig{
		Tier:   TierLocal,
		FD:     int(f.Fd()),
		Getenv: func(string) string { return strings.Repeat("ab", 32) },
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("short fd: err = %v, want E_KEY", err)
	}
	if !strings.Contains(err.Error(), "supervisor-fd") && !hintsContain(err, "supervisor-fd") {
		t.Fatalf("error does not name the refused fd source: %v", err)
	}
}

func TestMountPrecedenceOverKeyringAndEnv(t *testing.T) {
	workspace := t.TempDir()
	mountDir := t.TempDir()
	path := filepath.Join(mountDir, "signing.key")
	writeKeyFile(t, path, keyBytes('m'), 0o400)

	loaded, err := LoadSigningKey(KeyConfig{
		Tier:          TierCI,
		FD:            -1,
		MountPath:     path,
		WorkspaceRoot: workspace,
		Keyring:       func() ([]byte, error) { return keyBytes('k'), nil },
		Getenv:        func(string) string { return strings.Repeat("ab", 32) },
	})
	if err != nil {
		t.Fatalf("LoadSigningKey: %v", err)
	}
	if loaded.Source != KeySourceMount {
		t.Fatalf("source = %q, want mount", loaded.Source)
	}
	if string(loaded.Key) != string(keyBytes('m')) {
		t.Fatal("mount key did not win")
	}
}

func TestMountInsideWorkspaceRefused(t *testing.T) {
	workspace := t.TempDir()
	path := filepath.Join(workspace, "agent-writable.key")
	writeKeyFile(t, path, keyBytes('w'), 0o400)

	_, err := LoadSigningKey(KeyConfig{
		Tier:          TierLocal,
		FD:            -1,
		MountPath:     path,
		WorkspaceRoot: workspace,
		Keyring:       func() ([]byte, error) { return keyBytes('k'), nil },
		Getenv:        func(string) string { return strings.Repeat("ab", 32) },
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("mount in workspace: err = %v, want E_KEY", err)
	}
	if !strings.Contains(err.Error(), "agent-writable") {
		t.Fatalf("error does not explain the refusal: %v", err)
	}
}

func TestMountGroupWritableRefused(t *testing.T) {
	workspace := t.TempDir()
	mountDir := t.TempDir()
	path := filepath.Join(mountDir, "group.key")
	writeKeyFile(t, path, keyBytes('g'), 0o666)

	_, err := LoadSigningKey(KeyConfig{
		Tier:          TierCI,
		FD:            -1,
		MountPath:     path,
		WorkspaceRoot: workspace,
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("group-writable mount: err = %v, want E_KEY", err)
	}
}

func TestKeyringPrecedenceOverEnv(t *testing.T) {
	loaded, err := LoadSigningKey(KeyConfig{
		Tier:    TierCI,
		FD:      -1,
		Keyring: func() ([]byte, error) { return keyBytes('r'), nil },
		Getenv:  func(string) string { return strings.Repeat("ab", 32) },
	})
	if err != nil {
		t.Fatalf("LoadSigningKey: %v", err)
	}
	if loaded.Source != KeySourceRing {
		t.Fatalf("source = %q, want keyring", loaded.Source)
	}
}

func TestKeyringFailureNoFallthrough(t *testing.T) {
	_, err := LoadSigningKey(KeyConfig{
		Tier:    TierCI,
		FD:      -1,
		Keyring: func() ([]byte, error) { return nil, stderrors.New("keyring backend unavailable") },
		Getenv:  func(string) string { return strings.Repeat("ab", 32) },
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("keyring failure: err = %v, want E_KEY", err)
	}
}

func TestEnvLocalAllowedWithLoudWarning(t *testing.T) {
	envKey := strings.Repeat("ab", 32)
	loaded, err := LoadSigningKey(KeyConfig{
		Tier:   TierLocal,
		FD:     -1,
		Getenv: func(string) string { return envKey },
	})
	if err != nil {
		t.Fatalf("LoadSigningKey: %v", err)
	}
	if loaded.Source != KeySourceEnv {
		t.Fatalf("source = %q, want env", loaded.Source)
	}
	if len(loaded.Warnings) == 0 {
		t.Fatal("local env transport produced no warning")
	}
	warning := strings.Join(loaded.Warnings, " ")
	if !strings.Contains(warning, "local-tier") {
		t.Fatalf("warning is not tier-conditional: %q", warning)
	}
	if strings.Contains(warning, envKey) {
		t.Fatal("warning leaked key material")
	}
}

func TestEnvRefusedOutsideLocal(t *testing.T) {
	for _, tier := range []Tier{TierCI, TierShared} {
		_, err := LoadSigningKey(KeyConfig{
			Tier:   tier,
			FD:     -1,
			Getenv: func(string) string { return strings.Repeat("ab", 32) },
		})
		if err == nil || !isCode(err, belayerr.EKey) {
			t.Fatalf("%s env: err = %v, want E_KEY", tier, err)
		}
		if !strings.Contains(err.Error(), string(tier)) {
			t.Fatalf("%s env error does not name the tier: %v", tier, err)
		}
	}
}

func TestNoKeyAvailable(t *testing.T) {
	_, err := LoadSigningKey(KeyConfig{
		Tier:   TierLocal,
		FD:     -1,
		Getenv: func(string) string { return "" },
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("no key: err = %v, want E_KEY", err)
	}
}

func TestUnknownTierRefused(t *testing.T) {
	_, err := LoadSigningKey(KeyConfig{Tier: "", FD: -1})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("unknown tier: err = %v, want E_KEY", err)
	}
	if _, err := ParseTier("production"); err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("ParseTier(production) = %v, want E_KEY", err)
	}
	for _, s := range []string{"local", "ci", "shared"} {
		tier, err := ParseTier(s)
		if err != nil || string(tier) != s {
			t.Fatalf("ParseTier(%q) = %q, %v", s, tier, err)
		}
	}
}

func TestWeakMountKeyRefused(t *testing.T) {
	workspace := t.TempDir()
	mountDir := t.TempDir()
	path := filepath.Join(mountDir, "short.key")
	writeKeyFile(t, path, []byte("only-16-bytes-ok!"), 0o400)
	_, err := LoadSigningKey(KeyConfig{
		Tier:          TierCI,
		FD:            -1,
		MountPath:     path,
		WorkspaceRoot: workspace,
	})
	if err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("weak mount key: err = %v, want E_KEY", err)
	}
}

func TestLoadedKeyRedacted(t *testing.T) {
	key := keyBytes('z')
	loaded := LoadedKey{Key: key, Source: KeySourceFD}
	if strings.Contains(loaded.String(), string(key)) {
		t.Fatal("LoadedKey.String leaked key material")
	}
	if strings.Contains(loaded.GoString(), string(key)) {
		t.Fatal("LoadedKey.GoString leaked key material")
	}
	if !strings.Contains(loaded.String(), string(KeySourceFD)) {
		t.Fatal("LoadedKey.String does not report provenance")
	}
}

func hintsContain(err error, want string) bool {
	var diag *belayerr.Err
	if !stderrors.As(err, &diag) {
		return false
	}
	for _, h := range diag.Hints {
		if strings.Contains(h, want) {
			return true
		}
	}
	return false
}
