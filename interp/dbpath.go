package interp

// RUN-3: the data foreign's file lives inside a declared world fs root. The
// interpreter resolves the configured path BEFORE spawning the child and passes
// only the resolved absolute path, so the child never receives a traversal
// primitive. A path that escapes every root is E_FS_CONFINE, the same authority
// denial the real-fs tier reports, not a missing database.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// DefaultDBFileName is the database created in the primary root when the world
// maps the data foreign but the operator gives no --db-path. It is deployment
// configuration, not a language constant.
const DefaultDBFileName = "belay.sqlite"

// ResolveDBPath content-checks a configured database path against roots. An
// empty raw path selects DefaultDBFileName in the primary root. The returned
// path is absolute and lexically plus symlink-resolved inside a root; a missing
// final file is allowed (the foreign creates it), as long as its deepest
// existing ancestor resolves inside a root.
func (p *Program) ResolveDBPath(raw string, roots []string) (string, *belayerr.Err) {
	if len(roots) == 0 {
		// The demo world is the deterministic test surface and has no declared
		// roots. There, an EXPLICIT absolute --db-path is the harness affordance
		// (the temp .sqlite file the caller names). A project world always
		// confines the file to a declared fs_root.
		if p != nil && p.World == "demo" && raw != "" && filepath.IsAbs(raw) {
			clean := filepath.Clean(raw)
			parent, err := filepath.EvalSymlinks(filepath.Dir(clean))
			if err == nil {
				if info, derr := os.Stat(parent); derr == nil && info.IsDir() {
					return filepath.Join(parent, filepath.Base(clean)), nil
				}
			}
			return "", belayerr.WorldDefect(1, 1,
				"the demo data file's parent directory does not exist",
				"pass --db-path with an absolute path in an existing directory",
				"the demo world creates the file, not its parent directory")
		}
		hints := []string{
			"the database file is confined to a declared root, like every real-fs write",
			"declare a root: `world local { fs_root: \"./data\" ... }`",
			"or run in the demo world with an explicit absolute --db-path (test surface)",
		}
		if hint := dbpathRootedHint(raw); hint != "" {
			hints = append(hints, hint)
		}
		return "", belayerr.WorldDefect(1, 1,
			"the data foreign needs a world with a declared fs_root",
			hints...)
	}
	if raw == "" {
		raw = DefaultDBFileName
	}
	path, ok := resolveConfinedTarget(raw, roots)
	if !ok {
		return "", belayerr.DBConfined(1, 1, raw, roots,
			"pass --db-path with a path inside a declared root",
			"or omit --db-path to create "+DefaultDBFileName+" in the primary root")
	}
	return path, nil
}

// dbpathRootedHint is the one-line diagnostic honesty hint for the E_WORLD
// refusal above: on Windows a leading `/tmp/…` is rooted but NOT absolute
// (filepath.IsAbs false), so the "needs a declared fs_root" message does not
// name the real problem. The hint appears only on Windows and only for a
// slash-rooted path, so on POSIX (where `/tmp/…` IS absolute) the diagnostic
// stays exactly as it was. No new E-code.
func dbpathRootedHint(raw string) string {
	if runtime.GOOS == "windows" && strings.HasPrefix(raw, "/") {
		return "on this platform, `/tmp/…` is not an absolute path — pass a drive-lettered path"
	}
	return ""
}

// resolveConfinedTarget maps a path into a root with confineRealPath and then
// resolves the deepest existing ancestor (and the target itself when it exists)
// through symlinks, requiring the resolved form to stay inside a root. It never
// creates directories: the database parent must be a declared, existing root
// (or a directory the world already made).
func resolveConfinedTarget(raw string, roots []string) (string, bool) {
	req, _, ok := confineRealPath(raw, roots)
	if !ok {
		return "", false
	}
	anc := req
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			return "", false
		}
		anc = parent
	}
	resolved, err := filepath.EvalSymlinks(anc)
	if err != nil || !insideAnyRoot(resolved, roots) {
		return "", false
	}
	if _, err := os.Lstat(req); err == nil {
		full, err := filepath.EvalSymlinks(req)
		if err != nil || !insideAnyRoot(full, roots) {
			return "", false
		}
	}
	return req, true
}

func insideAnyRoot(path string, roots []string) bool {
	for _, root := range roots {
		if withinRoot(root, path) {
			return true
		}
	}
	return false
}
