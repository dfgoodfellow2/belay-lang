package main

// The corpus-count drift pin (the tidiness pass). The corpus count is stated
// in prose — README.md, docs/agent/blocks/gates.md, the generated skill
// card's source (sitegen/skill.go, the third surface the count drifted on
// once), and docs/AGENT-INDEX.md (the fourth surface, drifted on the same two
// bumps) — and prose drifts silently when the corpus grows. This test
// re-counts the corpus from its own sidecars (every corpus entry is a
// `*.expect` sidecar under testdata/redteam: `name.belay.expect` for a single
// fixture, `door.expect` at a project fixture's root) and refuses any stated
// count that disagrees.
//
// When the corpus grows deliberately, update ALL FOUR in the same commit;
// this test fails loudly otherwise. It does not run the corpus (the corpus
// run itself is gate rung 4); it only pins the stated numbers.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// corpusDir is `belay test`'s default corpus directory. Test binaries run
// with the package directory (cmd/belay) as cwd, hence the two steps up.
var corpusCountDir = filepath.Join("..", "..", "testdata", "redteam")

// corpusCountRoot is the repository root the docs live in.
var corpusCountRoot = filepath.Join("..", "..")

// countStatedRegex matches every stated count in the docs: "163/163 pinned
// verdicts". Both halves must agree with the sidecar count.
var countStatedRegex = regexp.MustCompile(`\b(\d+)/(\d+) pinned verdicts`)

// corpusSidecarCount re-counts the corpus exactly the way cmd/belay/test.go
// enumerates it: every `.expect` file under the corpus dir is one pinned
// verdict (a single fixture's `name.belay.expect` sidecar, or a project
// fixture's door sidecar `check.expect`/`run.expect`/`proof.expect`).
func corpusSidecarCount(t *testing.T) int {
	t.Helper()
	count := 0
	walkErr := filepath.Walk(corpusCountDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(info.Name(), ".expect") {
			return nil
		}
		count++
		return nil
	})
	if walkErr != nil {
		t.Fatalf("count %s sidecars: %v", corpusCountDir, walkErr)
	}
	return count
}

func checkStatedCounts(t *testing.T, file string, want int) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	matches := countStatedRegex.FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		t.Fatalf("%s states no corpus count at all — the count pin needs at least one \"N/N pinned verdicts\" statement", file)
	}
	for _, m := range matches {
		stated, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("%s: unparsable count %q", file, m[0])
		}
		if m[1] != m[2] {
			t.Errorf("%s: %q — the two halves of a stated count must agree", file, m[0])
		}
		if stated != want {
			t.Errorf("%s: %q — the corpus holds %d pinned verdicts; a count change is a deliberate event, never drift (update the docs in the same commit)", file, m[0], want)
		}
	}
}

func TestCorpusCountMatchesDocs(t *testing.T) {
	want := corpusSidecarCount(t)
	checkStatedCounts(t, filepath.Join(corpusCountRoot, "README.md"), want)
	checkStatedCounts(t, filepath.Join(corpusCountRoot, "docs", "agent", "blocks", "gates.md"), want)
	// The skill card is generated, but its SOURCE carries the count (the
	// generated public/skill.md follows the regen): pin the source so the
	// card cannot drift silently again (it held 163 through two count bumps).
	checkStatedCounts(t, filepath.Join(corpusCountRoot, "sitegen", "skill.go"), want)
	// AGENT-INDEX describes the ladder in prose too (it drifted once: it held
	// "the 172 corpus" after two count bumps) — pin it as the fourth surface.
	checkStatedCounts(t, filepath.Join(corpusCountRoot, "docs", "AGENT-INDEX.md"), want)
}
