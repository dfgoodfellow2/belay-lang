package main

import (
	"strings"
	"testing"
)

// TestLlmsTxtListsTheAgentIndex pins the llms.txt agent surface: the H1 is
// belay-lang, the agent-index section is present, and every building block is
// listed with its source URL.
func TestLlmsTxtListsTheAgentIndex(t *testing.T) {
	out, err := llmsTxt()
	if err != nil {
		t.Fatalf("llmsTxt() error = %v, want nil", err)
	}
	s := string(out)

	if !strings.HasPrefix(s, "# belay-lang\n") {
		t.Errorf("llms.txt H1 = %q, want \"# belay-lang\"", strings.SplitN(s, "\n", 2)[0])
	}
	if !strings.Contains(s, "## Agent index\n") {
		t.Fatal("llms.txt has no \"## Agent index\" section")
	}
	if !strings.Contains(s, "docs/AGENT-INDEX.md") {
		t.Error("llms.txt does not list docs/AGENT-INDEX.md")
	}
	if !strings.Contains(s, "## Source docs\n") {
		t.Error("llms.txt has no \"## Source docs\" section")
	}

	for _, name := range []string{
		"discipline.md", "gates.md", "checker.md", "db.md", "secrets.md",
		"packs.md", "backend.md", "cli.md", "redteam.md", "site.md",
		"projection.md", "current.md", "map.md",
	} {
		if !strings.Contains(s, "docs/agent/blocks/"+name+")") {
			t.Errorf("llms.txt does not list docs/agent/blocks/%s", name)
		}
	}
}

// TestBlockDescriptionExtraction pins the "what the area IS" extraction: the
// one-line description is the first non-heading, non-blank line after the H1.
func TestBlockDescriptionExtraction(t *testing.T) {
	src := "# Area name\n\nOne sentence that is the area in a line.\n\n## Load-bearing facts\n"
	if got := blockDescription([]byte(src)); got != "One sentence that is the area in a line." {
		t.Errorf("blockDescription() = %q, want the first line after the H1", got)
	}

	empty := "# Title\n"
	if got := blockDescription([]byte(empty)); got != "" {
		t.Errorf("blockDescription() of a title-only block = %q, want empty", got)
	}
}

// TestAgentBlocksWalksTheDirectory pins the dynamic walk: the committed blocks
// directory resolves, is sorted, and every returned block carries a
// non-empty description.
func TestAgentBlocksWalksTheDirectory(t *testing.T) {
	blocks, err := agentBlocks()
	if err != nil {
		t.Fatalf("agentBlocks() error = %v, want nil", err)
	}
	if len(blocks) != 13 {
		t.Errorf("agentBlocks() returned %d blocks, want 13", len(blocks))
	}
	for i := 1; i < len(blocks); i++ {
		if blocks[i-1].Name >= blocks[i].Name {
			t.Errorf("agentBlocks() not sorted: %q before %q", blocks[i-1].Name, blocks[i].Name)
		}
	}
	for _, b := range blocks {
		if b.Desc == "" {
			t.Errorf("agentBlocks(): %s has an empty description", b.Name)
		}
	}
}
