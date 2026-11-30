package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

const m42FSProgram = `capability FsReadCapability: FsRead

world local {
  fs_root: "./data"
  capability FsReadCapability: FsRead
}

route GET /report public (fs: FsReadCapability) -> Result<String, LookupError>
{
  fs.read("notes/report.txt")
}
`

const m42ForeignProgram = `foreign trusted go.auth_core
  (op: String, id: Tainted<String>) -> String

fn verify(op: String, id: Tainted<String>) -> String
{
  go.auth_core(op, id)
}
`

// TestM42CheckWritesFSGrantRequest pins the CLI surface: `belay check
// --obligations` in an fs-root world without the human --fs-real grant writes a
// grant request whose reason is derived from the program's route and path.
func TestM42CheckWritesFSGrantRequest(t *testing.T) {
	prog := writeRepoProgram(t, "report.belay", m42FSProgram)
	t.Chdir(t.TempDir())

	code, _, stderr := runCLI(t, "", "check", "--world", "local", "--obligations", prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	doc := decodeObligations(t, "obligations.json")
	var found bool
	for _, o := range doc.Obligations {
		if o.Kind != "grant" || o.Capability != "--fs-real" {
			continue
		}
		found = true
		if !strings.Contains(o.Reason, "report route") || !strings.Contains(o.Reason, "reads") {
			t.Errorf("reason = %q, want the route and fs verb", o.Reason)
		}
		if !strings.Contains(o.Reason, "data/") {
			t.Errorf("reason = %q, want the declared root", o.Reason)
		}
		if !strings.HasPrefix(o.RequestID, "req-") {
			t.Errorf("request_id = %q, want a stable req- id", o.RequestID)
		}
	}
	if !found {
		t.Fatalf("obligations = %#v, want a --fs-real grant request", doc.Obligations)
	}
}

// TestM42CheckWritesAuditGrantRequest pins the trusted-foreign artifact at the
// CLI door: the E_FOREIGN diagnostic and the request are written together.
func TestM42CheckWritesAuditGrantRequest(t *testing.T) {
	prog := writeRepoProgram(t, "auth.belay", m42ForeignProgram)
	t.Chdir(t.TempDir())

	code, _, stderr := runCLI(t, "", "check", "--obligations", prog)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_FOREIGN") {
		t.Fatalf("stderr = %q, want E_FOREIGN", stderr)
	}
	doc := decodeObligations(t, "obligations.json")
	var found bool
	for _, o := range doc.Obligations {
		if o.Kind == "grant" && o.Capability == "trusted foreign" && o.Scope == "go.auth_core" {
			found = true
			if !strings.Contains(o.Reason, "auth foreign") {
				t.Errorf("reason = %q, want the auth-foreign need", o.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("obligations = %#v, want a trusted-foreign grant request", doc.Obligations)
	}
}

// TestM42AllGrantsWritesNoRequests pins consent: the same program with both
// human grants produces an empty work list.
func TestM42AllGrantsWritesNoRequests(t *testing.T) {
	src := m42FSProgram + "\n" + m42ForeignProgram
	prog := writeRepoProgram(t, "all.belay", src, "--fs-real")
	root := filepath.Dir(policyPathFor(prog))

	f, err := syntax.Parse("all.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var fd *syntax.ForeignDecl
	for _, d := range f.Decls {
		if x, ok := d.(*syntax.ForeignDecl); ok {
			fd = x
		}
	}
	if fd == nil {
		t.Fatal("fixture has no foreign declaration")
	}
	audit := "trusted go.auth_core hash " + check.ForeignHash(fd) + "\n"
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"), []byte(audit), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())
	code, _, stderr := runCLI(t, "", "check", "--world", "local", "--obligations", prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	doc := decodeObligations(t, "obligations.json")
	if len(doc.Obligations) != 0 {
		t.Fatalf("obligations = %#v, want none with every grant present", doc.Obligations)
	}
}

// TestM42RequestIDStableAcrossCheckRuns pins the id a human conversation can
// cite: the same program yields the same request id on a second check.
func TestM42RequestIDStableAcrossCheckRuns(t *testing.T) {
	prog := writeRepoProgram(t, "report.belay", m42FSProgram)
	t.Chdir(t.TempDir())

	if code, _, stderr := runCLI(t, "", "check", "--world", "local", "--obligations", prog); code != 0 {
		t.Fatalf("first check exit = %d (stderr %q)", code, stderr)
	}
	first := requestIDFor(t, "obligations.json", "--fs-real")
	if code, _, stderr := runCLI(t, "", "check", "--world", "local", "--obligations", prog); code != 0 {
		t.Fatalf("second check exit = %d (stderr %q)", code, stderr)
	}
	second := requestIDFor(t, "obligations.json", "--fs-real")
	if first != second {
		t.Fatalf("request id changed: %q vs %q", first, second)
	}
}

func requestIDFor(t *testing.T, path, capability string) string {
	t.Helper()
	doc := decodeObligations(t, path)
	for _, o := range doc.Obligations {
		if o.Kind == "grant" && o.Capability == capability {
			return o.RequestID
		}
	}
	t.Fatalf("no grant request for %q in %#v", capability, doc.Obligations)
	return ""
}

// TestM42EPolicyWritesRequest pins the E_POLICY branch: a governed flag on the
// command line without its grant still writes the request artifact, and the
// diagnostic points at it.
func TestM42EPolicyWritesRequest(t *testing.T) {
	prog := writeRepoProgram(t, "bare.belay", "fn main() -> Int { 1 }\n")
	t.Chdir(t.TempDir())

	code, _, stderr := runCLI(t, "", "check", "--allow-unaudited-trusted", "--obligations", prog)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_POLICY") {
		t.Fatalf("stderr = %q, want E_POLICY", stderr)
	}
	if !strings.Contains(stderr, "see obligations.json") {
		t.Errorf("stderr = %q, want the request reference hint", stderr)
	}
	doc := decodeObligations(t, "obligations.json")
	if len(doc.Obligations) != 1 || doc.Obligations[0].Kind != "grant" || doc.Obligations[0].Capability != "--allow-unaudited-trusted" {
		t.Fatalf("obligations = %#v, want one --allow-unaudited-trusted grant request", doc.Obligations)
	}
}
