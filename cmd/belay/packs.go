package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
)

const packsUsage = `belay packs — install a pack tree, then pin it and verify the closure

Usage:
  belay packs install [--root DIR] [--force] <owner/ident> --from <source>
        copy a local pack directory into ` + "`<root>/packs/<owner>/<ident>/`" + `,
        recompute the content hash over the copied bytes, and print it as the
        consent line. Install materializes bytes only: no pin is written, and
        the installed tree is inert until it is locked and admitted. ` + "`--force`" + `
        is the update event; run ` + "`belay packs lock`" + ` afterwards to record the
        new hash.
  belay packs lock [--root DIR] <source>...
        resolve the project's ` + "`use pack`" + ` closure from the vendored
        ` + "`<root>/packs/`" + ` trees and write every node's content hash as a
        ` + "`pack <owner/ident> sha256:<hex>`" + ` line in ` + "`<root>/.belay-audit`" + `.
        Locking is the explicit human-approved event: it prints the added,
        updated, and removed pins, and it preserves every non-pack line byte
        for byte.
  belay packs verify [--root DIR] <source>...
        resolve the closure against the pins strictly (no fetch, no update)
        and report ok or the refusals.

The human flow is install → lock → use. Install copies bytes and prints the
hash it recomputed; the hash is the consent line. Locking is the trust event:
it writes the pin. ` + "`check`" + ` admits only pinned bytes, so an installed but
unlocked tree grants nothing. The lockfile IS the audit file (R5):
` + "`belay packs lock`" + ` is the only command that edits ` + "`pack`" + ` lines;
` + "`check`" + ` never fetches and never updates a pin (R3). A missing pin is a
refusal naming the dependency and its parent, never a reason to resolve
differently.
`

// runPacks dispatches the `belay packs` door. Install names a pack path and a
// local source; lock and verify name project source files (a path is how the
// audit root and the vendored store are found), so stdin alone is not a
// project here.
func runPacks(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, packsUsage)
		return 2
	}
	switch args[0] {
	case "install":
		return runPacksInstall(args[1:], stdout, stderr)
	case "lock":
		return runPacksLock(args[1:], stdin, stdout, stderr)
	case "verify":
		return runPacksVerify(args[1:], stdin, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, packsUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "belay packs: unknown subcommand %q\n\n", args[0])
		fmt.Fprint(stderr, packsUsage)
		return 2
	}
}

// runPacksLock resolves the project's `use pack` closure from the consumer's
// vendored trees and writes the resolved content hashes as the pins. It is the
// explicit human-approved event: the pins come from the bytes the human
// vendored, the diff names every change, and the audit file is the record.
// Nothing is written unless the whole closure resolves AND every requested
// `use pack` name is present in it: a requested-but-failed pack is refused,
// never treated as removed, so its pin survives a failed lock (P8-S1-1).
func runPacksLock(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("packs lock", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootFlag := fs.String("root", "", "project root holding `.belay-audit` and `packs/` (default: the nearest repository root above the first source)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay packs lock [--root DIR] <source>...\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(fs.Args()) == 0 {
		fmt.Fprintln(stderr, "belay packs lock: name at least one project source (stdin has no pack closure)")
		return 2
	}
	sources, rerr := readSources(fs.Args(), stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay packs lock: %v\n", rerr)
		return 1
	}
	root, err := packsProjectRoot(sources, *rootFlag)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs lock: %v\n", err)
		return 1
	}

	store := check.PackStore(root)
	uses := check.ConsumerPackUses(sources)
	closure, code := resolveClosureForLock(uses, store, pack.DirMap(store), stderr)
	if code != 0 {
		// A partial lock is not a lock. Refuse before touching the audit file.
		return code
	}
	// Every requested `use pack` name must be present in the merged closure.
	// Resolution already refuses a store tree that names a different pack, but
	// this guard is the lock's own promise: a requested name that failed for
	// any reason is never silently dropped, so its existing pin is never
	// removed as if the project no longer used it.
	for _, name := range packNames(uses) {
		if _, ok := closure.ByName[name]; !ok {
			writeDiagnostics(stderr, belayerr.PackManifest(1, 1, "name", name,
				"requested pack `"+name+"` is absent from the resolved closure",
				"locking writes only the resolved closure; a requested pack that did not resolve is refused, never unpinned",
				"fix the pack's tree or manifest, then lock again"))
			code = atLeast(code, 2)
		}
	}
	if code != 0 {
		return code
	}

	auditPath := filepath.Join(root, pack.TrustAuditFile)
	before, lerr := pack.LoadPins(root)
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return 2
	}
	if len(closure.Packs) == 0 && before.Len() == 0 {
		fmt.Fprintln(stdout, "packs lock: no `use pack` statements and no pins; nothing to write")
		return 0
	}

	// The diff is computed before anything is printed, so the output has one
	// shape: header, change lines, unchanged count. WriteLock's own triple is
	// the merge's count; the diff is what the human reads.
	changes := lockChanges(before, closure)
	_, _, unchanged, werr := pack.WriteLock(auditPath, closure)
	if werr != nil {
		if e, ok := werr.(*belayerr.Err); ok {
			writeDiagnostics(stderr, e)
			return 2
		}
		fmt.Fprintf(stderr, "belay packs lock: %v\n", werr)
		return 1
	}

	fmt.Fprintf(stdout, "packs lock: %s\n", auditPath)
	for _, c := range changes {
		fmt.Fprintf(stdout, "%-10s%s\n", c.verb, c.line)
	}
	fmt.Fprintf(stdout, "packs lock: %d pin(s) unchanged\n", unchanged)
	return 0
}

// runPacksVerify resolves the project's `use pack` roots against the consumer's
// pins strictly (PK-2 semantics). Each root is resolved under the name the
// statement asked for, so a vendored tree whose manifest names a different pack
// is E_PACK_MANIFEST before any pin comparison. It never fetches and never
// updates: an absent pin is E_PACK_UNPINNED naming the dependency and its
// parent, and a changed byte is E_PACK_HASH_MISMATCH naming both hashes.
func runPacksVerify(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("packs verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootFlag := fs.String("root", "", "project root holding `.belay-audit` and `packs/` (default: the nearest repository root above the first source)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay packs verify [--root DIR] <source>...\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(fs.Args()) == 0 {
		fmt.Fprintln(stderr, "belay packs verify: name at least one project source (stdin has no pack closure)")
		return 2
	}
	sources, rerr := readSources(fs.Args(), stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay packs verify: %v\n", rerr)
		return 1
	}
	root, err := packsProjectRoot(sources, *rootFlag)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs verify: %v\n", err)
		return 1
	}

	pins, perr := pack.LoadPins(root)
	if perr != nil {
		writeDiagnostics(stderr, perr)
		return 2
	}
	names := packNames(check.ConsumerPackUses(sources))
	if len(names) == 0 {
		fmt.Fprintln(stdout, "packs verify: no `use pack` statements in the project")
		return 0
	}

	store := check.PackStore(root)
	loc := pack.DirMap(store)
	admitted := make(map[string]*pack.ResolvedPack)
	code := 0
	for _, name := range names {
		pinHash, pinned := pins.Lookup(name)
		if !pinned {
			// Pin before bytes, matching the admission seam: an absent pin must
			// not look like a missing tree.
			writeDiagnostics(stderr, belayerr.PackUnpinned(1, 1, name, "", "the project"))
			code = atLeast(code, 2)
			continue
		}
		dir, ok := store[name]
		if !ok {
			if _, lerr := loc.Locate(name, pinHash); lerr != nil {
				writeDiagnostics(stderr, lerr)
			}
			code = atLeast(code, 2)
			continue
		}
		closure, cerr := pack.Resolve(dir, name, pins, loc)
		if cerr != nil {
			writeDiagnostics(stderr, cerr)
			code = atLeast(code, 2)
			continue
		}
		for _, node := range closure.Packs {
			if _, seen := admitted[node.Name]; !seen {
				admitted[node.Name] = node
			}
		}
	}
	if code != 0 {
		return code
	}

	nodes := make([]*pack.ResolvedPack, 0, len(admitted))
	for _, node := range admitted {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	for _, node := range nodes {
		label := ""
		if node.Version != "" {
			label = " " + node.Version
		}
		fmt.Fprintf(stdout, "packs verify: %s%s %s ok\n", node.Name, label, node.Hash)
	}
	fmt.Fprintf(stdout, "packs verify: %d pack(s) ok\n", len(nodes))
	return 0
}

// resolveClosureForLock resolves every distinct `use pack` root without
// consulting the pins (pack.ResolveForLock). Each tree is resolved under the
// name its statement requested, so a store directory holding a different pack
// is refused before a lock can move the pin. A root with no vendored tree, or
// any manifest/requirement inconsistency, is a refusal; the returned code is
// non-zero and the caller must not write.
func resolveClosureForLock(uses []check.PackUse, store pack.DirMap, loc pack.Locator, stderr io.Writer) (*pack.Closure, int) {
	merged := &pack.Closure{ByName: make(map[string]*pack.ResolvedPack)}
	code := 0
	for _, name := range packNames(uses) {
		dir, ok := store[name]
		if !ok {
			writeDiagnostics(stderr, belayerr.PackManifest(1, 1, "path", name,
				"pack `"+name+"` is not vendored under `packs/`",
				"place the exact bytes at `packs/<owner>/<ident>/`; locking hashes the bytes you vendored"))
			code = atLeast(code, 2)
			continue
		}
		closure, err := pack.ResolveForLock(dir, name, loc)
		if err != nil {
			writeDiagnostics(stderr, err)
			code = atLeast(code, 2)
			continue
		}
		if merr := mergeClosure(merged, closure); merr != nil {
			writeDiagnostics(stderr, merr)
			code = atLeast(code, 2)
		}
	}
	return merged, code
}

// mergeClosure folds one resolved closure into a project-wide one. One name at
// two content hashes is E_PACK_DUPLICATE: the same rule strict resolution
// applies within a closure, applied across roots.
func mergeClosure(dst, src *pack.Closure) error {
	for _, node := range src.Packs {
		if prev, ok := dst.ByName[node.Name]; ok {
			if prev.Hash != node.Hash {
				return belayerr.PackDuplicate(1, 1, node.Name, prev.Hash, node.Hash,
					"two `use pack` roots resolved the same name to different content hashes")
			}
			continue
		}
		dst.ByName[node.Name] = node
		dst.Packs = append(dst.Packs, node)
	}
	sort.Slice(dst.Packs, func(i, j int) bool { return dst.Packs[i].Name < dst.Packs[j].Name })
	return nil
}

// lockChange is one printed line of a lock's diff: the verb and the rest of
// the line. The verbs are fixed so a caller can both print and count changes.
type lockChange struct {
	verb string
	line string
}

// lockChanges computes the whole diff between the pins on disk and the closure
// the lock is about to write: additions, updates (same name, new hash), then
// removals, in that order. Computing it up front lets the caller print the
// header first and the unchanged count last, with no line emitted before the
// path it belongs to.
func lockChanges(before *pack.PinSet, closure *pack.Closure) []lockChange {
	var changes []lockChange
	for _, node := range closure.Packs {
		old, pinned := before.Lookup(node.Name)
		switch {
		case !pinned:
			changes = append(changes, lockChange{"added", node.Name + " " + node.Hash})
		case old != node.Hash:
			changes = append(changes, lockChange{"updated", node.Name + " " + old + " -> " + node.Hash})
		}
	}
	for _, pin := range before.Entries() {
		if _, live := closure.ByName[pin.Name]; !live {
			changes = append(changes, lockChange{"removed", pin.Name + " " + pin.Hash})
		}
	}
	return changes
}

// packNames returns the distinct pack names a project's `use pack` statements
// mention, sorted. Aliases are a construct concern; locking keys on the pack.
func packNames(uses []check.PackUse) []string {
	seen := make(map[string]bool, len(uses))
	names := make([]string, 0, len(uses))
	for _, u := range uses {
		if seen[u.Name] {
			continue
		}
		seen[u.Name] = true
		names = append(names, u.Name)
	}
	sort.Strings(names)
	return names
}

// packsProjectRoot finds the consumer root that holds `.belay-audit` and the
// vendored `packs/` store. The explicit --root override wins; otherwise the
// canonical audit root (the directory the resolver already chose) is used, and
// when no audit file exists yet the nearest repository root above the first
// source is. A pin file is human-owned territory, so a source outside any
// repository is refused rather than silently written beside the source.
func packsProjectRoot(sources []check.Source, override string) (string, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", fmt.Errorf("resolve --root %s: %v", override, err)
		}
		return abs, nil
	}
	if len(sources) == 0 {
		return "", fmt.Errorf("no project sources")
	}
	anchor := sources[0].Name
	if anchor == "" || anchor == "<stdin>" {
		return "", fmt.Errorf("`%s` has no directory: pass project source files, or --root DIR", anchor)
	}
	if cfg := check.ResolveAuditConfig(anchor, false); cfg.Root != "" {
		return cfg.Root, nil
	}
	abs, err := filepath.Abs(anchor)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(abs)
	for d := dir; ; {
		if _, statErr := os.Stat(filepath.Join(d, ".git")); statErr == nil {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", fmt.Errorf("no repository root above %s: `.belay-audit` is human-owned and must live inside a repository (or pass --root DIR)", anchor)
}

const packsInstallUsage = `usage: belay packs install [--root DIR] [--force] <owner/ident> --from <source>

Copy a local pack directory into <root>/packs/<owner>/<ident>/, refuse any
pack tree that carries a trust file, recompute the content hash over the copied
bytes, and print it as the consent line. Install writes no pin: the installed
tree is inert until ` + "`belay packs lock`" + ` records the hash and ` + "`check`" + `
admits it. --force replaces an existing installed tree; it is the update event.
`

// packsInstallArgs is one parsed `belay packs install` invocation. The pack
// path is positional while --from/--root are flags; the parser accepts either
// order so the documented `install <owner/ident> --from <source>` spelling and
// the flag-first form both work.
type packsInstallArgs struct {
	name  string
	from  string
	root  string
	force bool
}

// runPacksInstall materializes a pack tree in the consumer's vendored store.
// It is the byte-materialization half of consent, never the trust half:
//
//   - The source is a local pack directory. It is loaded through pack.LoadDir,
//     so a trust file anywhere in the tree is E_PACK_TRUSTFILE before anything
//     is written, and the manifest is parsed and validated before anything is
//     written.
//   - The manifest's declared content hash must equal the hash recomputed over
//     the source bytes: a pack cannot lie about its own content.
//   - The tree is copied into a staging directory beside the store, re-loaded
//     from the copied bytes, and its hash recomputed again. Only then is it
//     renamed into `<root>/packs/<owner>/<ident>/`, so a failed copy never
//     touches an installed tree.
//   - An existing tree is refused without --force. --force replaces it
//     atomically (backup, rename, remove), which is the update event; the pin
//     is left alone until the human runs `belay packs lock`.
//   - No pin is written. Install alone grants nothing: `check` still refuses
//     the installed-but-unpinned bytes with E_PACK_UNPINNED.
//
// The printed content hash is the consent line: it is what the human pins.
func runPacksInstall(args []string, stdout, stderr io.Writer) int {
	a, err := parsePacksInstallArgs(args)
	if err == flag.ErrHelp {
		fmt.Fprint(stdout, packsInstallUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: %v\n", err)
		fmt.Fprint(stderr, packsInstallUsage)
		return 2
	}

	if !pack.ValidName(a.name) {
		fmt.Fprintf(stderr, "belay packs install: %q is not a pack name; the name is exactly two segments, `owner/ident`, with lowercase identifiers (for example `acme/auth`)\n", a.name)
		return 2
	}
	root, err := packsInstallRoot(a.root)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: %v\n", err)
		return 1
	}
	if packSourceLooksRemote(a.from) {
		fmt.Fprintf(stderr, "belay packs install: --from %q is a remote source; v1 installs from a local pack directory only\n", a.from)
		fmt.Fprintln(stderr, "  clone or vendor the exact bytes yourself, then install the local path: the curated index and remote fetch are deferred (Q1)")
		return 2
	}

	src, err := filepath.Abs(a.from)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: resolve --from %s: %v\n", a.from, err)
		return 1
	}
	info, err := os.Stat(src)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: cannot read source %s: %v\n", src, err)
		return 2
	}
	if !info.IsDir() {
		fmt.Fprintf(stderr, "belay packs install: source %s is not a directory; name the pack root that holds `%s`\n", src, pack.ManifestFile)
		return 2
	}

	owner, ident, _ := strings.Cut(a.name, "/")
	dest := filepath.Join(root, "packs", owner, ident)
	absDest, err := filepath.Abs(dest)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: resolve destination %s: %v\n", dest, err)
		return 1
	}
	if samePath(src, absDest) {
		fmt.Fprintf(stderr, "belay packs install: source and destination are the same directory (%s); install from the tree you are copying, not onto itself\n", src)
		return 2
	}
	if pathWithin(absDest, src) {
		fmt.Fprintf(stderr, "belay packs install: destination %s is inside the source tree %s; install from a source outside the vendored store\n", absDest, src)
		return 2
	}

	// Load and validate the source FIRST. Nothing is written until the tree is
	// clean (no trust file) and its manifest is valid and truthful.
	m, files, err := pack.LoadDir(src)
	if err != nil {
		writeDiagnostics(stderr, err)
		return 2
	}
	if m.Name != a.name {
		writeDiagnostics(stderr, belayerr.PackManifest(1, 1, "name", m.Name,
			"the source tree's manifest names a different pack than the install argument",
			"argument: "+a.name,
			"a pack's directory name and manifest name are the same two-segment path"))
		return 2
	}
	sourceHash := pack.ContentHash(files, m.World)
	if sourceHash != m.ContentHash {
		writeDiagnostics(stderr, belayerr.PackManifest(1, 1, "content_hash", m.ContentHash,
			"the manifest's content_hash does not match the pack's bytes",
			"declared: "+m.ContentHash,
			"computed: "+sourceHash,
			"recompute with pack.ContentHash over every admitted file and the selected world"))
		return 2
	}

	// Refuse an overwrite before doing any copy work. --force is the update
	// event; without it an existing tree is left exactly as it was.
	replaced := false
	if _, statErr := os.Lstat(dest); statErr == nil {
		if !a.force {
			fmt.Fprintf(stderr, "belay packs install: %s is already installed at %s; refusing to overwrite\n", a.name, absDest)
			fmt.Fprintln(stderr, "  --force is the update event; after it, run `belay packs lock` to record the new content hash")
			return 2
		}
		replaced = true
	} else if !os.IsNotExist(statErr) {
		fmt.Fprintf(stderr, "belay packs install: inspect destination %s: %v\n", absDest, statErr)
		return 1
	}

	// The manifest is canonical by construction: ParseManifest re-encodes and
	// requires byte equality, so Encode reproduces the source bytes exactly.
	manifestBytes, err := m.Encode()
	if err != nil {
		writeDiagnostics(stderr, err)
		return 2
	}

	staging, err := os.MkdirTemp(root, ".belay-install-")
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: create a staging directory under %s: %v\n", root, err)
		return 1
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(staging)
		}
	}()

	if err := writePackTree(staging, manifestBytes, files); err != nil {
		fmt.Fprintf(stderr, "belay packs install: copy the pack tree: %v\n", err)
		return 1
	}

	// Recompute from the copied bytes, not from the source's in-memory files.
	// This proves the copy is byte-exact (and re-runs the trust-file refusal
	// over what will actually be installed).
	m2, copiedFiles, err := pack.LoadDir(staging)
	if err != nil {
		writeDiagnostics(stderr, err)
		return 2
	}
	installedHash := pack.ContentHash(copiedFiles, m2.World)
	if installedHash != sourceHash || installedHash != m2.ContentHash {
		writeDiagnostics(stderr, belayerr.PackManifest(1, 1, "content_hash", installedHash,
			"the copied pack bytes do not reproduce the source content hash",
			"source:    "+sourceHash,
			"installed: "+installedHash,
			"declared:  "+m2.ContentHash))
		return 2
	}

	wasReplaced, exists, err := commitPackTree(staging, dest, a.force)
	if err != nil {
		fmt.Fprintf(stderr, "belay packs install: install %s: %v\n", absDest, err)
		return 1
	}
	if exists && !a.force {
		// A tree appeared after the pre-check; the pre-check's refusal is the
		// one the human sees, and the staged copy is discarded.
		fmt.Fprintf(stderr, "belay packs install: %s is already installed at %s; refusing to overwrite\n", a.name, absDest)
		fmt.Fprintln(stderr, "  --force is the update event; after it, run `belay packs lock` to record the new content hash")
		return 2
	}
	committed = true
	replaced = replaced || wasReplaced

	// Consent honesty: print what was read, what was written, and the hash
	// recomputed from the installed bytes. The last line is the one to pin.
	action := "installed"
	if replaced {
		action = "replaced"
	}
	fmt.Fprintf(stdout, "packs install: %s %s\n", m.Name, m.Version)
	fmt.Fprintf(stdout, "packs install: source %s\n", src)
	fmt.Fprintf(stdout, "packs install: %s %s\n", action, absDest)
	fmt.Fprintf(stdout, "packs install: %s content_hash %s — pin it with: belay packs lock\n", m.Name, installedHash)
	fmt.Fprintf(stderr, "packs install: WARNING: %s is not curator-blessed (no curated index exists in v1); review the bytes and pin the hash yourself — the pin is the trust root\n", m.Name)
	return 0
}

// parsePacksInstallArgs parses the install door's arguments. Flags may appear
// before or after the positional pack path.
func parsePacksInstallArgs(args []string) (packsInstallArgs, error) {
	var a packsInstallArgs
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return a, flag.ErrHelp
		case arg == "--force" || arg == "-force":
			a.force = true
		case arg == "--from" || arg == "-from":
			i++
			if i >= len(args) {
				return a, fmt.Errorf("%s needs a source path", arg)
			}
			a.from = args[i]
		case strings.HasPrefix(arg, "--from="):
			a.from = strings.TrimPrefix(arg, "--from=")
		case strings.HasPrefix(arg, "-from="):
			a.from = strings.TrimPrefix(arg, "-from=")
		case arg == "--root" || arg == "-root":
			i++
			if i >= len(args) {
				return a, fmt.Errorf("%s needs a directory", arg)
			}
			a.root = args[i]
		case strings.HasPrefix(arg, "--root="):
			a.root = strings.TrimPrefix(arg, "--root=")
		case strings.HasPrefix(arg, "-root="):
			a.root = strings.TrimPrefix(arg, "-root=")
		case strings.HasPrefix(arg, "-") && arg != "-":
			return a, fmt.Errorf("unknown flag %q", arg)
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) != 1 {
		return a, fmt.Errorf("name exactly one pack as `owner/ident` (got %d)", len(positional))
	}
	if a.from == "" {
		return a, fmt.Errorf("--from is required: name the local pack directory to install")
	}
	a.name = positional[0]
	return a, nil
}

// packsInstallRoot finds the consumer root that holds `packs/` and the
// human-owned `.belay-audit`. Install has no source file to derive the root
// from, so --root wins and otherwise the nearest repository root above the
// working directory is used. Outside a repository it refuses: the vendored
// store and the pin file are repository territory.
func packsInstallRoot(override string) (string, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", fmt.Errorf("resolve --root %s: %v", override, err)
		}
		return abs, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve the current directory: %v", err)
	}
	for d := cwd; ; {
		if _, statErr := os.Stat(filepath.Join(d, ".git")); statErr == nil {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", fmt.Errorf("no repository root above %s: install writes into `<root>/packs/`, so run it inside a repository (or pass --root DIR)", cwd)
}

// packSourceLooksRemote reports whether a --from value is a remote URL. v1
// installs only from a local directory: the curated index and remote fetch are
// deferred (Q1), and an install that silently ran a network fetch would be a
// second acquisition path with no consent surface.
func packSourceLooksRemote(s string) bool {
	lowered := strings.ToLower(strings.TrimSpace(s))
	for _, prefix := range []string{"http://", "https://", "git://", "ssh://", "file://"} {
		if strings.HasPrefix(lowered, prefix) {
			return true
		}
	}
	return strings.HasPrefix(lowered, "git@")
}

// samePath compares two absolute paths after cleaning. It does not resolve
// symlinks: an install is copying bytes, and a symlinked source is read through
// LoadDir like any other source directory.
func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// pathWithin reports whether path is strictly inside dir.
func pathWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writePackTree writes the admitted files and the canonical manifest into
// staging. The file set already came from pack.LoadDir, so it contains only
// ordinary files and no trust file; the IsLocal guard is defense in depth
// against a name that would escape the destination.
func writePackTree(staging string, manifest []byte, files []pack.File) error {
	for _, f := range files {
		rel := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("pack file %q escapes the pack root", f.Name)
		}
		path := filepath.Join(staging, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.Bytes, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(staging, pack.ManifestFile), manifest, 0o644)
}

// commitPackTree moves the verified staging tree into dest. When dest exists it
// is refused unless force is set; with force, the existing tree is renamed
// aside, the staged tree renamed into place, and the backup removed. A failure
// during the swap restores the backup, so an update never leaves a hole.
//
// It re-checks existence because another install may have won the race since
// the caller's early refusal; exists reports that case so the caller can print
// the same refusal without classifying it as an I/O error.
func commitPackTree(staging, dest string, force bool) (replaced, exists bool, err error) {
	_, statErr := os.Lstat(dest)
	switch {
	case statErr == nil:
		if !force {
			return false, true, nil
		}
		backup, berr := reserveSibling(dest)
		if berr != nil {
			return false, true, berr
		}
		if rerr := os.Rename(dest, backup); rerr != nil {
			return false, true, rerr
		}
		if rerr := os.Rename(staging, dest); rerr != nil {
			_ = os.Rename(backup, dest)
			return false, true, rerr
		}
		if rerr := os.RemoveAll(backup); rerr != nil {
			return true, true, fmt.Errorf("installed %s but could not remove the backup %s: %v", dest, backup, rerr)
		}
		return true, true, nil
	case os.IsNotExist(statErr):
		if merr := os.MkdirAll(filepath.Dir(dest), 0o755); merr != nil {
			return false, false, merr
		}
		if rerr := os.Rename(staging, dest); rerr != nil {
			return false, false, rerr
		}
		return false, false, nil
	default:
		return false, false, statErr
	}
}

// reserveSibling returns a non-existent path beside dest for the backup
// rename. MkdirTemp gives a unique name; removing the empty directory turns it
// into a free path on the same filesystem, so the following rename is atomic.
func reserveSibling(dest string) (string, error) {
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".belay-backup-")
	if err != nil {
		return "", err
	}
	if err := os.Remove(tmp); err != nil {
		return "", err
	}
	return tmp, nil
}
