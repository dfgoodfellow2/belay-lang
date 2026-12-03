package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// skillsBlock is one fenced `belay` program in docs/SKILLS.md.
type skillsBlock struct {
	startLine int    // 1-based line of the opening fence
	run       bool   // ```belay run: execute after a green check
	wantErr   string // ```belay error=CODE: the named door must fail with this code
	code      string
}

// errorDoor picks the CLI door an error fence pins. Nearly every diagnostic is
// a check-time refusal, so `check` is the default. E_BUILD is the C backend's
// refusal, which only exists on the `build` door; it fires before any C
// compiler is invoked, so pinning it needs no toolchain.
func errorDoor(code string) string {
	if code == string(belayerr.EBuild) {
		return "build"
	}
	return "check"
}

// TestSkillsSnippets keeps the agent-facing skills card from lying: every
// fenced `belay` block is written to a temp file and checked with the real
// driver. A runnable block is also executed; an error block must fail with the
// named code on the door that owns it (`check`, or `build` for E_BUILD). A
// fragment in a `belay` fence would fail here, so the doc's fences stay
// complete programs.
func TestSkillsSnippets(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "docs", "SKILLS.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	blocks := parseSkillsBlocks(t, string(data))
	if len(blocks) < 6 {
		t.Fatalf("found %d belay snippets in %s, want at least 6 (the test would be vacuous)", len(blocks), path)
	}

	for i, block := range blocks {
		name := fmt.Sprintf("skills_%02d_%d.belay", i, block.startLine)
		prog := writeTemp(t, name, block.code)

		var code int
		var stdout, stderr string
		if block.wantErr != "" {
			door := errorDoor(block.wantErr)
			if door == "build" {
				out := filepath.Join(t.TempDir(), "skills_out")
				code, stdout, stderr = runCLI(t, "", "build", "-o", out, prog)
			} else {
				code, stdout, stderr = runCLI(t, "", "check", prog)
			}
			checkSkillsError(t, block, door, code, stderr)
			continue
		}

		code, stdout, stderr = runCLI(t, "", "check", prog)
		if code != 0 {
			t.Fatalf("docs/SKILLS.md:%d: `belay check` exited %d, want green\nstderr: %s", block.startLine, code, stderr)
		}
		if block.run {
			code, stdout, stderr = runCLI(t, "", "run", prog)
			if code != 0 {
				t.Fatalf("docs/SKILLS.md:%d: `belay run` exited %d, want green\nstdout: %s\nstderr: %s", block.startLine, code, stdout, stderr)
			}
		}
	}
}

// checkSkillsError asserts the failing block reports the pinned diagnostic on
// the fence's named door. The doc names one code per block; a different
// failure is a stale snippet. The message names the door so a check-time
// failure never masquerades as a build refusal (or the reverse).
func checkSkillsError(t *testing.T, block skillsBlock, door string, code int, stderr string) {
	t.Helper()
	if code != 2 {
		t.Fatalf("docs/SKILLS.md:%d: `belay %s` exited %d, want 2 for %s\nstderr: %s", block.startLine, door, code, block.wantErr, stderr)
	}
	errs := decodeSkillsDiagnostics(t, stderr)
	for _, e := range errs {
		if string(e.Code) == block.wantErr {
			return
		}
	}
	t.Fatalf("docs/SKILLS.md:%d: `belay %s` want a %s diagnostic, got %v", block.startLine, door, block.wantErr, errs)
}

// decodeSkillsDiagnostics accepts either shape a skills door emits: the check
// door writes a JSON array of diagnostics, while the build door reports a
// single refusal as one JSON object. The rest of the CLI error contract is
// unchanged, so the skills verifier is the only consumer that must span both.
func decodeSkillsDiagnostics(t *testing.T, stream string) belayerr.List {
	t.Helper()
	var list belayerr.List
	if err := json.Unmarshal([]byte(stream), &list); err == nil {
		return list
	}
	var one belayerr.Err
	if err := json.Unmarshal([]byte(stream), &one); err != nil {
		t.Fatalf("decode diagnostics %q: %v", stream, err)
	}
	return belayerr.List{&one}
}

// parseSkillsBlocks extracts every fenced block whose info string begins with
// `belay`. The fence grammar is deliberately small: `belay`, `belay run`, and
// `belay error=CODE`. A fragment, a typo, or an unclosed fence is a test
// failure at the fence's opening line.
func parseSkillsBlocks(t *testing.T, doc string) []skillsBlock {
	t.Helper()
	lines := strings.Split(doc, "\n")
	var blocks []skillsBlock
	inFence := false
	var info string
	var start int
	var body []string

	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			if !inFence {
				info = strings.TrimSpace(strings.TrimPrefix(line, "```"))
				if info == "" {
					t.Fatalf("docs/SKILLS.md:%d: fence has no info string", i+1)
				}
				inFence = true
				start = i + 1
				body = body[:0]
				continue
			}
			if strings.HasPrefix(info, "belay") {
				blocks = append(blocks, newSkillsBlock(t, start, info, strings.Join(body, "\n")))
			}
			inFence = false
			info = ""
			continue
		}
		if inFence {
			body = append(body, line)
		}
	}
	if inFence {
		t.Fatalf("docs/SKILLS.md:%d: unterminated fence", start)
	}
	return blocks
}

// newSkillsBlock parses the fence info string. Unknown fields fail loudly so a
// mistyped annotation cannot silently skip verification.
func newSkillsBlock(t *testing.T, start int, info, code string) skillsBlock {
	t.Helper()
	block := skillsBlock{startLine: start, code: code}
	fields := strings.Fields(info)
	if fields[0] != "belay" {
		return block // not a Belay program; the caller filters
	}
	for _, field := range fields[1:] {
		switch {
		case field == "run":
			block.run = true
		case strings.HasPrefix(field, "error="):
			block.wantErr = strings.TrimPrefix(field, "error=")
			if block.wantErr == "" {
				t.Fatalf("docs/SKILLS.md:%d: `error=` has no code", start)
			}
		default:
			t.Fatalf("docs/SKILLS.md:%d: unknown fence annotation %q", start, field)
		}
	}
	if block.run && block.wantErr != "" {
		t.Fatalf("docs/SKILLS.md:%d: a fence cannot be both runnable and an error", start)
	}
	return block
}
