package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMissingDataAreValuesCompiled pins the C runtime half of the M22 crash-set
// narrowing: fs.read/db.row misses render the same `Result.err(...)` values the
// interpreter produces, and the happy path renders `Result.ok(...)`. The
// fixtures are the Kimi finding-6 regressions.
func TestMissingDataAreValuesCompiled(t *testing.T) {
	requireCC(t)
	cases := []struct {
		file string
		want string
	}{
		{"kimi_missing_fs_read.belay", "Result.err(LookupError.missing)"},
		// M36a: the db fixture is identity-bound and interpreter-only.
		// {"kimi_missing_db_row.belay", "Result.err(LookupError.missing)"},
		{"kimi_missing_happy.belay", `Result.ok("here")`},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("..", "testdata", "redteam", tc.file))
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
			}
			got := strings.TrimSpace(runCompiled(t, string(src), 1))
			if got != tc.want {
				t.Fatalf("%s compiled output = %q, want %q", tc.file, got, tc.want)
			}
		})
	}
}
