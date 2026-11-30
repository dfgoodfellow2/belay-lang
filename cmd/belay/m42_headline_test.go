package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

const m42HeadlineProgram = `world local {
  fs_root: "./data"
  capability FsCapability: FsRead, FsWrite
}

route POST /report public_write (fs: FsCapability, id: Int) -> Result<String, LookupError>
  requires at_most(10, id)
{
  fs.read("notes/report.txt")
}
`

// TestM42CheckHeadlinePlain pins the human-readable CLI surface: one flag
// prints the machine-derived consent summary instead of the JSON summary.
func TestM42CheckHeadlinePlain(t *testing.T) {
	prog := writeRepoProgram(t, "report.belay", m42HeadlineProgram)
	code, stdout, stderr := runCLI(t, "", "check", "--world", "local", "--headline", prog)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "headline:") {
		t.Fatalf("stdout = %q, want the headline first", stdout)
	}
	for _, want := range []string{"1 route", "1 public_write", "filesystem access", "FsCapability", "needs:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("headline = %q, missing %q", stdout, want)
		}
	}
	if strings.Contains(stdout, `"ok": true`) {
		t.Fatalf("stdout = %q, want the headline instead of the check summary", stdout)
	}
}

// TestM42CheckHeadlineJSON pins the machine-readable surface.
func TestM42CheckHeadlineJSON(t *testing.T) {
	prog := writeRepoProgram(t, "report.belay", m42HeadlineProgram)
	code, stdout, stderr := runCLI(t, "", "check", "--world", "local", "--headline-json", prog)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	var h check.Headline
	if err := json.Unmarshal([]byte(stdout), &h); err != nil {
		t.Fatalf("decode headline: %v\n%s", err, stdout)
	}
	if h.Routes.Total != 1 || h.Routes.PublicWrite != 1 {
		t.Fatalf("routes = %#v, want 1 route and 1 public_write", h.Routes)
	}
	if len(h.Capabilities) == 0 || !strings.Contains(h.Capabilities[0].Plain, "filesystem") {
		t.Fatalf("capabilities = %#v, want the fs capability", h.Capabilities)
	}
	if len(h.Requests) != 1 || h.Requests[0].Capability != "--fs-real" {
		t.Fatalf("requests = %#v, want the --fs-real request", h.Requests)
	}
}

// TestM42CheckHeadlineStable: the same program prints byte-identical text on a
// second check.
func TestM42CheckHeadlineStable(t *testing.T) {
	prog := writeRepoProgram(t, "report.belay", m42HeadlineProgram)
	_, first, _ := runCLI(t, "", "check", "--world", "local", "--headline", prog)
	_, second, _ := runCLI(t, "", "check", "--world", "local", "--headline", prog)
	if first != second {
		t.Fatalf("headline changed:\n%s\n---\n%s", first, second)
	}
}
