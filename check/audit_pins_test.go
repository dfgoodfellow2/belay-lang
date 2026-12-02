package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestResolveAuditConfigPackPins pins PK-2's consumer surface: a valid `pack`
// line in the canonical `.belay-audit` populates cfg.PackPins with the chosen
// content hash, and grants in the same file still parse independently.
func TestResolveAuditConfigPackPins(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	hash := "sha256:" + strings.Repeat("a", 64)
	writeFile(t, filepath.Join(root, ".belay-audit"),
		"trusted host.x hash abcdef\npack acme/auth "+hash+"\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if cfg.PackPins == nil {
		t.Fatal("PackPins = nil, want the consumer's pin set")
	}
	if got, ok := cfg.PackPins.Lookup("acme/auth"); !ok || got != hash {
		t.Fatalf("pin = %q, %v; want %q", got, ok, hash)
	}
	if cfg.PackPins.LineOf("acme/auth") != 2 {
		t.Errorf("pin line = %d, want 2", cfg.PackPins.LineOf("acme/auth"))
	}
	if len(cfg.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none for a valid pin", cfg.Diagnostics)
	}
}

// TestResolveAuditConfigPackPinMalformed: a bad `pack` line is E_PACK_MANIFEST,
// names the offending line, and leaves PackPins nil (no partial pin set).
func TestResolveAuditConfigPackPinMalformed(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"),
		"trusted host.x hash abcdef\npack acme auth sha256:deadbeef\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if cfg.PackPins != nil {
		t.Fatalf("PackPins = %v, want nil on a malformed pin line", cfg.PackPins)
	}
	if len(cfg.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want one malformed-pin diagnostic", cfg.Diagnostics)
	}
	e := cfg.Diagnostics[0]
	if e.Code != belayerr.EPackManifest {
		t.Fatalf("code = %s, want E_PACK_MANIFEST", e.Code)
	}
	if e.Line != 2 {
		t.Errorf("line = %d, want 2 (the offending pin line)", e.Line)
	}
	text := e.Error()
	if !strings.Contains(text, "pack acme auth sha256:deadbeef") {
		t.Errorf("diagnostic does not name the offending line:\n%s", text)
	}
	if !strings.Contains(text, "pack <owner/ident> sha256:<64 lowercase hex>") {
		t.Errorf("diagnostic does not state the canonical spelling:\n%s", text)
	}
}
