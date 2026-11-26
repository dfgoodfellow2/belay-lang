package interp

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRedteamMissingDataAreValues pins the M22 crash-set narrowing: a missing
// scratch file and a missing ScratchDb row are expected, data-dependent
// failures. They are Result values (`Result.err(LookupError.missing)`), not
// E_RUNTIME crashes. The happy path stays `Result.ok(...)`.
func TestRedteamMissingDataAreValues(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{"kimi_missing_fs_read.belay", "Result.err(LookupError.missing)"},
		{"kimi_missing_db_row.belay", "Result.err(LookupError.missing)"},
		{"kimi_missing_happy.belay", `Result.ok("here")`},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("..", "testdata", "redteam", tc.file))
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
			}
			res := runSource(t, string(src), 1, Options{})
			if res.err != nil {
				t.Fatalf("%s: expected a value, got crash %v", tc.file, res.err)
			}
			if got := Render(res.val); got != tc.want {
				t.Fatalf("%s value = %s, want %s", tc.file, got, tc.want)
			}
		})
	}
}
