package interp

// M28b: the real-filesystem tier. The gym's virtual scratch filesystem is the
// default and stays byte-for-byte unchanged. A world that declares `fs_root`
// entries is runtime-backed by the same gym, and `belay run --fs-real` is the
// human grant that switches the fs verbs from the in-memory map to the REAL
// host filesystem — confined, structurally, to those declared roots.
//
// Confinement is path-shaped, not cwd-shaped:
//
//   - A relative path resolves against the PRIMARY (first declared) root, and
//     the cleaned result must stay inside it. `..` traversal that would leave
//     the root is denied.
//   - An absolute path that is already inside a declared root is used as the
//     host path. This is the "absolute-in-root works" case.
//   - Any other absolute path is treated as a VIRTUAL path and rebased into the
//     primary root (`/notes/r.txt` -> `<root>/notes/r.txt`). That is what keeps
//     one program portable between the sandbox and the real tier, and it is why
//     `/etc/passwd` can never reach the host: it means `<root>/etc/passwd`.
//   - Symlinks are resolved and the RESOLVED target must stay inside a declared
//     root. A link inside a root that points outside is a confinement denial,
//     not a back door.
//
// The failure model follows the M16/M22 split. `fs.read`, `fs.exists`, and
// `fs.list` are lookups, so a confined miss is an ordinary value:
// Result.err(LookupError.missing), false, and the empty list. `fs.write` and
// `fs.delete` return no Result, so a denial is `E_FS_CONFINE` — a distinct
// program-visible diagnostic, not a silent signature change and not an
// E_RUNTIME law violation (rule 10's diagnostic side).
//
// Honesty: the user-space containment checks are resolution-time. M32 layers
// two OS mechanisms underneath them. Every real-fs open is now performed with
// openat2(2) and RESOLVE_IN_ROOT against a declared root directory fd, so `..`
// is clamped at the root, absolute symlinks are reinterpreted inside it, and
// magic links are refused; a resolution race can no longer escape. After each
// open, fstat applies the two policies a path check cannot see: a FIFO, socket,
// or device node is E_FS_CONFINE (a read could block forever outside fuel), and
// a multiply-linked regular file is E_FS_CONFINE (an in-root hard link can
// share its inode with a name outside the root, and no path check can prove
// otherwise). On a kernel without openat2 the user-space checks remain and the
// special-node/hard-link post-checks still run; only race-proof resolution is
// lost. The foreign harness has its own Landlock sandbox (M32).

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	belayerr "github.com/belay-lang/belay/errors"
)

// errFSConfined is the internal sentinel for a path-resolution denial. It is
// never returned to a program: write/delete map it to E_FS_CONFINE, and
// read/exists/list map it to their value-shaped miss.
var errFSConfined = errors.New("path is outside the declared fs roots")

// confineDenial is an E_FS_CONFINE cause with a program-facing reason. It
// matches errFSConfined so the existing errors.Is mapping keeps working while
// the diagnostic can say why the OS layer refused (a FIFO, a device, a hard
// link, a cross-device node).
type confineDenial struct{ reason string }

func (d *confineDenial) Error() string { return d.reason }

func (d *confineDenial) Is(target error) bool { return target == errFSConfined }

func denyConfined(reason string) error { return &confineDenial{reason: reason} }

// confineReason extracts the program-facing denial reason for E_FS_CONFINE.
func confineReason(err error) string {
	var d *confineDenial
	if errors.As(err, &d) {
		return d.reason
	}
	return "the path is outside the declared fs roots"
}

// ResolveFSRoots content-checks and absolutizes the selected world's declared
// roots (rule 11: content, not spelling). Relative declarations are resolved
// against baseDir (the source file's directory). A root must exist, be a
// directory, and survive symlink resolution; duplicates collapse in
// declaration order. The first surviving root is the PRIMARY root: relative and
// virtual-absolute paths resolve there.
//
// This runs at load time, in both sandbox and real mode. A world declaration is
// a claim about the deployment, so a root that does not exist is an E_WORLD
// configuration defect even when `--fs-real` was not granted.
func (p *Program) ResolveFSRoots(baseDir string) ([]string, *belayerr.Err) {
	if p == nil || len(p.FSRoots) == 0 {
		return nil, nil
	}
	if baseDir == "" {
		baseDir = "."
	}
	seen := make(map[string]bool, len(p.FSRoots))
	out := make([]string, 0, len(p.FSRoots))
	for _, r := range p.FSRoots {
		raw := r.Path
		if raw == "" || strings.ContainsRune(raw, 0) {
			return nil, belayerr.WorldDefect(r.Line, r.Col,
				"world `"+p.World+"` declares an invalid fs_root path",
				"a root is a non-empty path string",
				"try `fs_root: \"./data\"`")
		}
		candidate := raw
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(baseDir, candidate)
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return nil, belayerr.WorldDefect(r.Line, r.Col,
				"world `"+p.World+"` fs_root "+strconv.Quote(raw)+" cannot be resolved",
				"a declared root is content-checked at load",
				err.Error())
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, belayerr.WorldDefect(r.Line, r.Col,
				"world `"+p.World+"` fs_root "+strconv.Quote(raw)+" does not exist",
				"a declared root is content-checked at load: the directory must exist",
				"create it, or fix the declaration",
				"resolved from: "+abs)
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.IsDir() {
			return nil, belayerr.WorldDefect(r.Line, r.Col,
				"world `"+p.World+"` fs_root "+strconv.Quote(raw)+" is not a directory",
				"a root is a directory the world may read and write inside",
				"resolved to: "+resolved)
		}
		if seen[resolved] {
			continue
		}
		seen[resolved] = true
		out = append(out, resolved)
	}
	return out, nil
}

// SetFSRoots installs the resolved, content-checked roots on the gym. The order
// matters: the first root is primary.
func (g *Gym) SetFSRoots(roots []string) {
	g.fsRoots = append([]string(nil), roots...)
}

// SetRealFS selects the tier: true means the fs verbs hit the real host
// filesystem confined to fsRoots; false (the default) keeps the virtual scratch
// filesystem exactly as before.
func (g *Gym) SetRealFS(on bool) { g.fsReal = on }

// RealFS reports whether the gym is in the real-filesystem tier.
func (g *Gym) RealFS() bool { return g.fsReal }

// FSRoots returns a copy of the gym's resolved roots.
func (g *Gym) FSRoots() []string { return append([]string(nil), g.fsRoots...) }

// realAddr is one confined existing location. requested is the cleaned host
// path as the program asked for it (a symlink stays a symlink here); resolved
// is EvalSymlinks(requested); root is the declared root that owns resolved.
type realAddr struct {
	requested string
	resolved  string
	root      string
}

// confineRealPath maps a requested path to a host path inside a declared root.
// It performs string-level confinement only (no filesystem calls), which is
// what makes the semantics testable and deterministic. Symlinks are checked by
// the callers that need existence.
func confineRealPath(raw string, roots []string) (requested, root string, ok bool) {
	if raw == "" || strings.ContainsRune(raw, 0) || len(roots) == 0 {
		return "", "", false
	}
	clean := filepath.Clean(raw)
	if filepath.IsAbs(raw) {
		for _, r := range roots {
			if withinRoot(r, clean) {
				return clean, r, true
			}
		}
		// Not a host-absolute path inside a root: treat it as the sandbox's
		// virtual absolute path and rebase it into the primary root.
		rel := strings.TrimLeft(clean, string(filepath.Separator))
		cand := filepath.Clean(filepath.Join(roots[0], rel))
		if withinRoot(roots[0], cand) {
			return cand, roots[0], true
		}
		return "", "", false
	}
	cand := filepath.Clean(filepath.Join(roots[0], raw))
	if !withinRoot(roots[0], cand) {
		return "", "", false
	}
	return cand, roots[0], true
}

// withinRoot reports whether p is root or a descendant of it. It is the one
// containment predicate every real-fs path check uses.
func withinRoot(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." ||
		(rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
			!filepath.IsAbs(rel))
}

// rootFor returns the first declared root containing p, or "".
func (g *Gym) rootFor(p string) string {
	for _, r := range g.fsRoots {
		if withinRoot(r, p) {
			return r
		}
	}
	return ""
}

// virtualFSName renders a host path as the virtual, root-relative form the
// sandbox uses (`/notes/r.txt`). It is what keeps FsNode.Path and list results
// portable between the tiers.
func virtualFSName(root, host string) string {
	rel, err := filepath.Rel(root, host)
	if err != nil {
		return filepath.ToSlash(host)
	}
	if rel == "." {
		return "/"
	}
	return "/" + filepath.ToSlash(rel)
}

// realExisting resolves an existing confined path. A missing path and a path
// that escapes every root both return ok=false; the callers turn that into
// their value-shaped miss (reads) or their no-such-file diagnostic (delete).
func (g *Gym) realExisting(raw string) (realAddr, bool) {
	req, _, ok := confineRealPath(raw, g.fsRoots)
	if !ok {
		return realAddr{}, false
	}
	resolved, err := filepath.EvalSymlinks(req)
	if err != nil {
		return realAddr{}, false
	}
	root := g.rootFor(resolved)
	if root == "" {
		return realAddr{}, false
	}
	return realAddr{requested: req, resolved: resolved, root: root}, true
}

// realWriteTarget resolves a path for writing, creating missing parent
// directories INSIDE a root. It resolves the deepest existing ancestor before
// creating anything, so a symlink that points outside a root cannot be used to
// escape while the parents are made. The final target is re-checked after
// MkdirAll, and an existing symlink target must itself be inside a root.
//
// A returned errFSConfined is an authority denial (E_FS_CONFINE); any other
// error is an I/O failure (E_RUNTIME).
func (g *Gym) realWriteTarget(raw string) (string, error) {
	req, _, ok := confineRealPath(raw, g.fsRoots)
	if !ok {
		return "", errFSConfined
	}
	// The deepest existing ancestor: its resolved form is the only directory
	// tree MkdirAll may extend.
	anc := req
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		anc = parent
	}
	resolvedAnc, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return "", err
	}
	if g.rootFor(resolvedAnc) == "" {
		return "", errFSConfined
	}
	rel, err := filepath.Rel(anc, req)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errFSConfined
	}
	target := filepath.Clean(filepath.Join(resolvedAnc, rel))
	if g.rootFor(target) == "" {
		return "", errFSConfined
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	// Re-resolve after creation: the parent must still be inside a root.
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	if g.rootFor(resolvedParent) == "" {
		return "", errFSConfined
	}
	target = filepath.Join(resolvedParent, filepath.Base(target))
	if fi, err := os.Lstat(target); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		resolvedTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", err
		}
		if g.rootFor(resolvedTarget) == "" {
			return "", errFSConfined
		}
	}
	return target, nil
}

// callFSReal implements the fs family against the host filesystem. It mirrors
// callFS's argument checking and Result shapes; only the storage differs.
func (c *gymCap) callFSReal(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	g := c.g
	switch method {
	case "write":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		raw, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		content, err := argString(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		target, derr := g.realWriteTarget(raw)
		if derr != nil {
			if errors.Is(derr, errFSConfined) {
				return nil, belayerr.Confined(line, col, method, raw, g.fsRoots)
			}
			return nil, belayerr.Runtime(line, col,
				"fs.write "+strconv.Quote(raw)+": "+derr.Error())
		}
		root := g.rootFor(target)
		if root == "" {
			return nil, belayerr.Confined(line, col, method, raw, g.fsRoots)
		}
		// Open without O_TRUNC: a multiply-linked target must be rejected
		// before its inode is touched. Truncation happens only after the
		// post-open verification passes.
		fd, oerr := openConfined(root, target, syscall.O_WRONLY|syscall.O_CREAT, 0o644, false)
		if oerr != nil {
			if errors.Is(oerr, errFSConfined) {
				return nil, belayerr.ConfinedBy(line, col, method, raw, confineReason(oerr), g.fsRoots)
			}
			return nil, belayerr.Runtime(line, col,
				"fs.write "+strconv.Quote(raw)+": "+oerr.Error())
		}
		f := os.NewFile(uintptr(fd), target)
		if terr := f.Truncate(0); terr != nil {
			f.Close()
			return nil, belayerr.Runtime(line, col,
				"fs.write "+strconv.Quote(raw)+": "+terr.Error())
		}
		if _, werr := f.Write([]byte(content)); werr != nil {
			f.Close()
			return nil, belayerr.Runtime(line, col,
				"fs.write "+strconv.Quote(raw)+": "+werr.Error())
		}
		if cerr := f.Close(); cerr != nil {
			return nil, belayerr.Runtime(line, col,
				"fs.write "+strconv.Quote(raw)+": "+cerr.Error())
		}
		return FsNodeValue{Path: virtualFSName(root, target), Content: content}, nil
	case "read":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		raw, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		addr, ok := g.realExisting(raw)
		if !ok {
			// M22/M28b: a confined miss is an expected lookup failure, a value.
			return resultErr("missing"), nil
		}
		fd, oerr := openConfined(addr.root, addr.resolved, syscall.O_RDONLY, 0, false)
		if oerr != nil {
			switch {
			case errors.Is(oerr, errFSConfined):
				// M32: a node the OS layer cannot confine (FIFO, device,
				// socket, hard link) fails closed. It is not a missing value.
				return nil, belayerr.ConfinedBy(line, col, method, raw, confineReason(oerr), g.fsRoots)
			case errors.Is(oerr, syscall.ENOENT), os.IsNotExist(oerr):
				return resultErr("missing"), nil
			default:
				return nil, belayerr.Runtime(line, col,
					"fs.read "+strconv.Quote(raw)+": "+oerr.Error())
			}
		}
		f := os.NewFile(uintptr(fd), addr.resolved)
		data, rerr := io.ReadAll(f)
		f.Close()
		if rerr != nil {
			if os.IsNotExist(rerr) {
				return resultErr("missing"), nil
			}
			return nil, belayerr.Runtime(line, col,
				"fs.read "+strconv.Quote(raw)+": "+rerr.Error())
		}
		return resultOK(StringValue(string(data))), nil
	case "exists":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		raw, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		_, ok := g.realExisting(raw)
		return BoolValue(ok), nil
	case "list":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		raw, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		addr, ok := g.realExisting(raw)
		if !ok {
			// A confined or missing prefix lists nothing, like the sandbox.
			return ListValue{}, nil
		}
		info, serr := os.Stat(addr.resolved)
		if serr != nil {
			return ListValue{}, nil
		}
		if !info.IsDir() {
			return ListValue{StringValue(virtualFSName(addr.root, addr.resolved))}, nil
		}
		// Structurally confine the directory before walking it. The walk itself
		// stays on the resolved, in-root tree and never follows symlinks. The
		// OS-layer gate is the platform hook confineDirForWalk (fsreal_linux.go
		// and its shims): on Linux it is the M32 openat2/RESOLVE_IN_ROOT open
		// with O_DIRECTORY; the non-Linux shims degrade or refuse honestly.
		if oerr := confineDirForWalk(addr.root, addr.resolved); oerr != nil {
			if errors.Is(oerr, errFSConfined) {
				return nil, belayerr.ConfinedBy(line, col, method, raw, confineReason(oerr), g.fsRoots)
			}
			return nil, belayerr.Runtime(line, col,
				"fs.list "+strconv.Quote(raw)+": "+oerr.Error())
		}
		var names []string
		walkErr := filepath.Walk(addr.resolved, func(p string, fi os.FileInfo, werr error) error {
			if werr != nil {
				// An unreadable entry is a lookup miss, not a crash; the
				// sandbox has no permission failures to compare against.
				return nil
			}
			if fi.IsDir() {
				return nil
			}
			names = append(names, virtualFSName(addr.root, p))
			return nil
		})
		if walkErr != nil {
			return nil, belayerr.Runtime(line, col,
				"fs.list "+strconv.Quote(raw)+": "+walkErr.Error())
		}
		sort.Strings(names)
		out := make(ListValue, len(names))
		for i, n := range names {
			out[i] = StringValue(n)
		}
		return out, nil
	case "delete":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		raw, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		req, root, ok := confineRealPath(raw, g.fsRoots)
		if !ok {
			return nil, belayerr.Confined(line, col, method, raw, g.fsRoots)
		}
		// The delete denial model (M30, documented): a path that lexically
		// escapes the roots is E_FS_CONFINE; a path whose symlink resolution
		// fails (a dangling link or a missing target) is E_RUNTIME
		// "no such file in the confined fs"; a path that resolves through a
		// link to outside every root is E_FS_CONFINE again. Missing-in-root is
		// a value-shaped absence, while an escape is an authority denial.
		resolved, rerr := filepath.EvalSymlinks(req)
		if rerr != nil {
			return nil, belayerr.Runtime(line, col,
				"no such file in the confined fs: "+strconv.Quote(raw))
		}
		if g.rootFor(resolved) == "" {
			// The path exists but resolves through a symlink to outside every
			// root. That is authority denial, not a missing file.
			return nil, belayerr.Confined(line, col, method, raw, g.fsRoots)
		}
		if derr := removeConfined(root, req); derr != nil {
			if errors.Is(derr, errFSConfined) {
				return nil, belayerr.Confined(line, col, method, raw, g.fsRoots)
			}
			return nil, belayerr.Runtime(line, col,
				"fs.delete "+strconv.Quote(raw)+": "+derr.Error())
		}
		return UnitValue{}, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `fs` has no method `"+method+"`")
}
