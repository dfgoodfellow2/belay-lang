package main

import (
	"strings"
	"testing"
)

// TestSkillGate proves the skill card's snippets against the in-module
// compiler: every case in skillSnippetCases() must satisfy its expectation
// (check-green or the pinned code), and the verified result must carry an
// exact source for each case name.
func TestSkillGate(t *testing.T) {
	gate, err := verifySkillGate()
	if err != nil {
		t.Fatalf("verifySkillGate() error = %v, want nil", err)
	}
	cases := skillSnippetCases()
	if len(gate.Sources) != len(cases) {
		t.Fatalf("skillGateResult has %d source(s), want %d (one per case)", len(gate.Sources), len(cases))
	}
	for _, tc := range cases {
		if gate.Sources[tc.Name] != tc.Source {
			t.Errorf("skill gate source %q does not round-trip the case source", tc.Name)
		}
	}
}

// TestSkillMdFrontmatter pins the card's install shape: YAML frontmatter with
// name: belay and a one-paragraph "Use when..." description on a single line.
func TestSkillMdFrontmatter(t *testing.T) {
	out, err := skillMd(gateForSkillMd(t))
	if err != nil {
		t.Fatalf("skillMd() error = %v, want nil", err)
	}
	s := string(out)

	if !strings.HasPrefix(s, "---\n") {
		t.Fatal("skill.md does not open with YAML frontmatter")
	}
	end := strings.Index(s[4:], "\n---\n")
	if end < 0 {
		t.Fatal("skill.md frontmatter is not closed")
	}
	front := s[4 : 4+end]
	if !strings.Contains(front, "name: belay\n") {
		t.Errorf("frontmatter is missing `name: belay`:\n%s", front)
	}
	var description string
	for _, line := range strings.Split(front, "\n") {
		if strings.HasPrefix(line, "description: ") {
			description = strings.TrimPrefix(line, "description: ")
		}
	}
	if description == "" {
		t.Fatalf("frontmatter has no single-line description:\n%s", front)
	}
	if !strings.HasPrefix(description, "Use when writing, reviewing, or debugging Belay programs and backends") {
		t.Errorf("description does not open in the Use-when form: %q", description[:60])
	}
	if !strings.Contains(description, "review unit is the signature") {
		t.Error("description does not carry the thesis (the review unit is the signature)")
	}
}

// TestSkillMdSnippetsAreTheGatedOnes is the drift pin for the card's fences:
// the emitted file's fenced ```belay blocks must be exactly the skill gate's
// verified sources — every fence accounted for, no ungated fence, no drift.
func TestSkillMdSnippetsAreTheGatedOnes(t *testing.T) {
	gate, err := verifySkillGate()
	if err != nil {
		t.Fatalf("verifySkillGate() error = %v, want nil", err)
	}
	out, err := skillMd(gate)
	if err != nil {
		t.Fatalf("skillMd() error = %v, want nil", err)
	}
	s := string(out)

	emitted := map[string]int{} // fence content -> count
	rest := s
	for {
		start := strings.Index(rest, "```belay\n")
		if start < 0 {
			break
		}
		body := rest[start+len("```belay\n"):]
		end := strings.Index(body, "```")
		if end < 0 {
			t.Fatal("skill.md has an unterminated ```belay fence")
		}
		emitted[body[:end]]++
		rest = body[end:]
	}

	want := map[string]string{}
	for _, tc := range skillSnippetCases() {
		want[tc.Source] = tc.Name
	}
	if len(emitted) != len(want) {
		t.Errorf("skill.md serves %d distinct fence(s), want %d", len(emitted), len(want))
	}
	for src, name := range want {
		if emitted[src] != 1 {
			t.Errorf("gated snippet %q appears %d time(s) in skill.md, want exactly 1", name, emitted[src])
		}
	}
	for src := range emitted {
		if _, ok := want[src]; !ok {
			t.Errorf("skill.md carries a fence that is not a gated snippet (first 60 bytes): %q", src[:60])
		}
	}
}

// TestSkillMdProgressiveDisclosure pins the card's closing pointers: it
// distills rather than dumps, and ends with links to the full docs — the Tour,
// the golden path (SKILLS.md), the docs mirror, and the pack catalog.
func TestSkillMdProgressiveDisclosure(t *testing.T) {
	out, err := skillMd(gateForSkillMd(t))
	if err != nil {
		t.Fatalf("skillMd() error = %v, want nil", err)
	}
	s := string(out)
	for _, pointer := range []string{
		"[tour.html](tour.html)", "[skills.html](skills.html)",
		"[docs.html](docs.html)", "[packs.html](packs.html)",
		"docs/TOUR.md", "docs/SKILLS.md",
	} {
		if !strings.Contains(s, pointer) {
			t.Errorf("skill.md does not point at %q", pointer)
		}
	}
	if strings.Contains(s, "## 11. References") {
		t.Error("skill.md duplicates SKILLS.md wholesale instead of distilling")
	}
}

// TestSkillMdRefusesUngatedSnippets is the negative control: an emitter run
// without a verified gate result fails instead of emitting a placeholder.
func TestSkillMdRefusesUngatedSnippets(t *testing.T) {
	if _, err := skillMd(skillGateResult{Sources: map[string]string{}}); err == nil {
		t.Fatal("skillMd() with an empty gate result passed; the card can be emitted ungated")
	}
	partial := skillGateResult{Sources: map[string]string{"skill_shape": skillShapeSnippet}}
	if _, err := skillMd(partial); err == nil {
		t.Fatal("skillMd() with a partial gate result passed; a missing snippet is silent")
	}
}

// gateForSkillMd runs the skill gate and returns its verified result for the
// emitter tests.
func gateForSkillMd(t *testing.T) skillGateResult {
	t.Helper()
	gate, err := verifySkillGate()
	if err != nil {
		t.Fatalf("verifySkillGate() error = %v, want nil", err)
	}
	return gate
}

// TestLlmsTxtPointsAtTheSkillCard pins the llms.txt line that routes agents
// from the agent index to the card.
func TestLlmsTxtPointsAtTheSkillCard(t *testing.T) {
	out, err := llmsTxt()
	if err != nil {
		t.Fatalf("llmsTxt() error = %v, want nil", err)
	}
	if !strings.Contains(string(out), "[Agent skill card](skill.md)") {
		t.Error("llms.txt does not link the agent skill card at skill.md")
	}
}
