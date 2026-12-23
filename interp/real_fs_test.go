package interp

// M28b real-fs tier tests. They pin three things independently:
//
//   - confinement is structural: absolute host paths outside a root, `..`
//     traversal, and symlinks that leave a root cannot reach the host;
//   - the sandbox tier is unchanged (the default gym still uses the in-memory
//     map, and the same program produces the same Result shapes in both tiers);
//   - declared roots are content-checked at load time (existence, directory,
//     dedupe), not trusted as spelling.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestConfineRealPath pins the pure path-mapping rules. No filesystem calls:
// this is the deterministic core both the tier and the tests agree on.
func TestConfineRealPath(t *testing.T) {
	roots := []string{"/srv/data"}
	cases := []struct {
		name string
		raw  string
		want string // "" means denied
	}{
		{"relative joins the primary root", "notes/r.txt", "/srv/data/notes/r.txt"},
		{"relative dot", ".", "/srv/data"},
		{"absolute inside a root is a host path", "/srv/data/r.txt", "/srv/data/r.txt"},
		{"absolute outside is rebased (never escapes)", "/etc/passwd", "/srv/data/etc/passwd"},
		{"absolute virtual path", "/notes/r.txt", "/srv/data/notes/r.txt"},
		{"relative escape denied", "../secret.txt", ""},
		{"deep relative escape denied", "../../etc/passwd", ""},
		{"empty denied", "", ""},
		{"nul denied", "a\x00b", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, root, ok := confineRealPath(tc.raw, roots)
			if tc.want == "" {
				if ok {
					t.Fatalf("confineRealPath(%q) = %q, want denial", tc.raw, got)
				}
				return
			}
			if !ok {
				t.Fatalf("confineRealPath(%q) denied, want %q", tc.raw, tc.want)
			}
			if got != tc.want {
				t.Fatalf("confineRealPath(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			if root != roots[0] && !withinRoot(root, got) {
				t.Fatalf("root %q does not contain %q", root, got)
			}
		})
	}

	// A second root is addressable by its host-absolute path, and the primary
	// root still owns relative paths.
	roots = []string{"/srv/data", "/srv/fixtures"}
	if got, root, ok := confineRealPath("/srv/fixtures/x", roots); !ok || got != "/srv/fixtures/x" || root != "/srv/fixtures" {
		t.Fatalf("second root lookup = %q, %q, %v", got, root, ok)
	}
	if got, root, ok := confineRealPath("x", roots); !ok || got != "/srv/data/x" || root != "/srv/data" {
		t.Fatalf("relative lookup = %q, %q, %v, want the primary root", got, root, ok)
	}
	if _, _, ok := confineRealPath("/srv/x", roots); !ok {
		t.Fatal("an absolute path outside every root must be rebased, not denied")
	}
	if _, _, ok := confineRealPath("x", nil); ok {
		t.Fatal("no roots must deny every path")
	}
}

// realGym builds a gym in the real tier confined to roots.
func realGym(t *testing.T, roots ...string) (*Gym, Capability) {
	t.Helper()
	g := NewGym(1, io.Discard)
	g.SetFSRoots(roots)
	g.SetRealFS(true)
	return g, capOf(t, g, "FsCapability")
}

// TestRealFSSandboxDefaultUnchanged pins the default: an unconfigured gym is
// exactly the M22 sandbox, with no roots and no real I/O.
func TestRealFSSandboxDefaultUnchanged(t *testing.T) {
	g := NewGym(1, io.Discard)
	if g.RealFS() {
		t.Fatal("a new gym must default to the sandbox tier")
	}
	if len(g.FSRoots()) != 0 {
		t.Fatalf("a new gym must have no roots, got %v", g.FSRoots())
	}
	fs := capOf(t, g, "FsCapability")
	v, err := fs.Call(nil, "read", []Value{StringValue("/etc/passwd")}, 1, 1)
	if err != nil {
		t.Fatalf("sandbox read of a virtual missing path must be a value: %v", err)
	}
	if got, want := Render(v), "Result.err(LookupError.missing)"; got != want {
		t.Fatalf("sandbox read = %s, want %s", got, want)
	}
}

// TestRealFSConfinement pins the security boundary of the real tier.
func TestRealFSConfinement(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "inside.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "inside.txt"), filepath.Join(root, "alias.txt")); err != nil {
		t.Fatal(err)
	}

	_, fs := realGym(t, root)
	read := func(raw string) string {
		t.Helper()
		v, err := fs.Call(nil, "read", []Value{StringValue(raw)}, 1, 1)
		if err != nil {
			t.Fatalf("read(%q) crashed: %v", raw, err)
		}
		return Render(v)
	}
	wantMissing := "Result.err(LookupError.missing)"

	// The wave-2 hole: an absolute host path outside the root cannot be read.
	if got := read("/etc/passwd"); got != wantMissing {
		t.Errorf("read(/etc/passwd) = %s, want %s", got, wantMissing)
	}
	// `..` traversal cannot leave the root.
	if got := read("../../etc/passwd"); got != wantMissing {
		t.Errorf("read(../../etc/passwd) = %s, want %s", got, wantMissing)
	}
	// A symlink inside the root that points outside is a denial, not a door.
	if got := read("escape/secret.txt"); got != wantMissing {
		t.Errorf("read through escaping symlink = %s, want %s", got, wantMissing)
	}
	// An absolute path that IS inside the root works.
	if got := read(filepath.Join(root, "inside.txt")); got != `Result.ok("hello")` {
		t.Errorf("read(absolute-in-root) = %s", got)
	}
	// A symlink that stays inside the root is fine.
	if got := read("alias.txt"); got != `Result.ok("hello")` {
		t.Errorf("read(alias) = %s", got)
	}
	// exists is the same lookup in Bool form.
	if v, err := fs.Call(nil, "exists", []Value{StringValue("/etc/passwd")}, 1, 1); err != nil || v != BoolValue(false) {
		t.Errorf("exists(/etc/passwd) = %v, %v; want false", v, err)
	}

	// write creates missing parent directories inside the root, and the
	// returned path is the virtual, root-relative form.
	w, err := fs.Call(nil, "write", []Value{StringValue("notes/report.txt"), StringValue("x")}, 1, 1)
	if err != nil {
		t.Fatalf("write inside root: %v", err)
	}
	node, ok := w.(FsNodeValue)
	if !ok || node.Path != "/notes/report.txt" {
		t.Errorf("write returned %#v, want the virtual path /notes/report.txt", w)
	}
	if data, err := os.ReadFile(filepath.Join(root, "notes", "report.txt")); err != nil || string(data) != "x" {
		t.Fatalf("real file = %q, %v; want \"x\"", data, err)
	}
	// The same file is readable through the virtual absolute form.
	if got := read("/notes/report.txt"); got != `Result.ok("x")` {
		t.Errorf("read(virtual absolute) = %s", got)
	}

	// Write denials are E_FS_CONFINE (no Result return to carry a value).
	for _, raw := range []string{"../escape.txt", "escape/pwn.txt"} {
		_, werr := fs.Call(nil, "write", []Value{StringValue(raw), StringValue("x")}, 1, 1)
		if werr == nil || werr.Code != belayerr.EFSConfine {
			t.Errorf("write(%q) = %v, want E_FS_CONFINE", raw, werr)
		}
	}
	// Delete denials are E_FS_CONFINE too; a missing in-root file is E_RUNTIME.
	if _, derr := fs.Call(nil, "delete", []Value{StringValue("../secret.txt")}, 1, 1); derr == nil || derr.Code != belayerr.EFSConfine {
		t.Errorf("delete(../secret.txt) = %v, want E_FS_CONFINE", derr)
	}
	if _, derr := fs.Call(nil, "delete", []Value{StringValue("escape/secret.txt")}, 1, 1); derr == nil || derr.Code != belayerr.EFSConfine {
		t.Errorf("delete through escaping symlink = %v, want E_FS_CONFINE", derr)
	}
	if _, derr := fs.Call(nil, "delete", []Value{StringValue("missing.txt")}, 1, 1); derr == nil || derr.Code != belayerr.ERuntime {
		t.Errorf("delete(missing) = %v, want E_RUNTIME", derr)
	}

	// The host file outside the root is untouched.
	if data, err := os.ReadFile(filepath.Join(outside, "secret.txt")); err != nil || string(data) != "nope" {
		t.Fatalf("outside file = %q, %v; want untouched", data, err)
	}
}

// TestRealFSSandboxParity pins that one program produces the same value shapes
// in both tiers for the operations both tiers implement.
func TestRealFSSandboxParity(t *testing.T) {
	root := t.TempDir()
	sandbox := NewGym(1, io.Discard)
	_, realFS := realGym(t, root)
	sandboxFS := capOf(t, sandbox, "FsCapability")

	type step struct {
		method string
		args   []Value
	}
	steps := []step{
		{"write", []Value{StringValue("notes/report.txt"), StringValue("hello")}},
		{"read", []Value{StringValue("notes/report.txt")}},
		{"exists", []Value{StringValue("notes/report.txt")}},
		{"read", []Value{StringValue("missing.txt")}},
		{"list", []Value{StringValue("/")}},
		{"delete", []Value{StringValue("notes/report.txt")}},
		{"read", []Value{StringValue("notes/report.txt")}},
	}
	for _, s := range steps {
		sv, serr := sandboxFS.Call(nil, s.method, s.args, 1, 1)
		rv, rerr := realFS.Call(nil, s.method, s.args, 1, 1)
		if (serr == nil) != (rerr == nil) {
			t.Fatalf("%s: sandbox err %v, real err %v", s.method, serr, rerr)
		}
		if Render(sv) != Render(rv) {
			t.Errorf("%s: sandbox = %s, real = %s", s.method, Render(sv), Render(rv))
		}
	}
	// The real tier actually wrote the file; the sandbox kept it virtual.
	if _, err := os.Stat(filepath.Join(root, "notes", "report.txt")); err == nil {
		t.Fatal("parity test deleted the file but it is still on disk")
	}
	if len(sandbox.fs) != 0 {
		t.Errorf("sandbox fs = %v, want empty after delete", sandbox.fs)
	}
}

// TestResolveFSRoots content-checks declarations: relative to the source
// directory, must exist and be a directory, duplicates collapse.
func TestResolveFSRoots(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	prog := loadInWorld(t, `world local {
  fs_root: "./data"
  fs_root: "./data/."
  capability FsCapability: FsRead
}

fn main(fs: FsRead) -> Bool
{
  fs.exists("/x")
}
`, "local")
	roots, err := prog.ResolveFSRoots(base)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want, _ := filepath.EvalSymlinks(data)
	if len(roots) != 1 || roots[0] != want {
		t.Fatalf("roots = %v, want [%s] (deduped)", roots, want)
	}

	// A missing root is an E_WORLD configuration defect.
	prog = loadInWorld(t, `world gone {
  fs_root: "./does-not-exist"
}

fn main() -> Int
{
  0
}
`, "gone")
	if _, err := prog.ResolveFSRoots(base); err == nil || err.Code != belayerr.EWorld {
		t.Fatalf("missing root = %v, want E_WORLD", err)
	}

	// A file is not a root.
	file := filepath.Join(base, "file.txt")
	if werr := os.WriteFile(file, []byte("x"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	prog = loadInWorld(t, `world filed {
  fs_root: "./file.txt"
}

fn main() -> Int
{
  0
}
`, "filed")
	if _, err := prog.ResolveFSRoots(base); err == nil || err.Code != belayerr.EWorld ||
		!strings.Contains(err.Msg, "not a directory") {
		t.Fatalf("file root = %v, want E_WORLD not-a-directory", err)
	}
}

// TestRealFSRejectsHardLink closes the w3-02 F2 finding: an in-root hard link
// to an out-of-root inode is indistinguishable from an in-root name by path
// resolution, so M32 fails closed on any multiply-linked file (st_nlink > 1).
// The write case must deny BEFORE truncation, leaving the outside content
// untouched.
func TestRealFSRejectsHardLink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("OUTSIDE-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias.txt")
	if err := os.Link(secret, alias); err != nil {
		t.Skipf("hard links are unavailable on this filesystem: %v", err)
	}

	_, fs := realGym(t, root)
	_, rerr := fs.Call(nil, "read", []Value{StringValue("alias.txt")}, 1, 1)
	if rerr == nil || rerr.Code != belayerr.EFSConfine {
		t.Fatalf("read through hard link = %v, want E_FS_CONFINE", rerr)
	}
	if !strings.Contains(rerr.Msg, "hard link") {
		t.Fatalf("read denial message = %q, want it to name the hard link", rerr.Msg)
	}

	if _, werr := fs.Call(nil, "write", []Value{StringValue("alias.txt"), StringValue("PWNED")}, 1, 1); werr == nil || werr.Code != belayerr.EFSConfine {
		t.Fatalf("write through hard link = %v, want E_FS_CONFINE", werr)
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "OUTSIDE-SECRET" {
		t.Fatalf("outside file = %q, %v; want it untouched", data, err)
	}
	// A hard link created entirely inside the root is also denied: path checks
	// cannot prove the other name is in-root, so the rule is deliberately
	// conservative (fail closed).
	inner := filepath.Join(root, "inner.txt")
	if err := os.WriteFile(inner, []byte("in"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(inner, filepath.Join(root, "inner2.txt")); err != nil {
		t.Skipf("hard links are unavailable on this filesystem: %v", err)
	}
	if _, ierr := fs.Call(nil, "read", []Value{StringValue("inner2.txt")}, 1, 1); ierr == nil || ierr.Code != belayerr.EFSConfine {
		t.Fatalf("read of an in-root hard link = %v, want E_FS_CONFINE (documented conservatism)", ierr)
	}
}

// TestRealFSRejectsFIFO closes the w3-02 F3 finding: a FIFO under a root would
// block os.ReadFile forever, outside the fuel budget. M32 classifies the node
// with O_PATH before any I/O and returns E_FS_CONFINE. The timeout is the
// regression: a hang fails the test instead of wedging the suite.
func TestRealFSRejectsFIFO(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("mkfifo is unavailable: %v", err)
	}
	_, fs := realGym(t, root)

	called := make(chan *belayerr.Err, 1)
	go func() {
		_, rerr := fs.Call(nil, "read", []Value{StringValue("pipe")}, 1, 1)
		called <- rerr
	}()
	select {
	case rerr := <-called:
		if rerr == nil || rerr.Code != belayerr.EFSConfine {
			t.Fatalf("read of a FIFO = %v, want E_FS_CONFINE", rerr)
		}
		if !strings.Contains(rerr.Msg, "FIFO") {
			t.Fatalf("denial message = %q, want it to name the FIFO", rerr.Msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("fs.read of a FIFO blocked; the confinement check did not run before I/O")
	}

	if _, werr := fs.Call(nil, "write", []Value{StringValue("pipe"), StringValue("x")}, 1, 1); werr == nil || werr.Code != belayerr.EFSConfine {
		t.Fatalf("write to a FIFO = %v, want E_FS_CONFINE", werr)
	}
}
