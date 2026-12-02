package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
)

const packsUsage = `belay packs — the consumer's pack closure and pin file (PK-4)

Usage:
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

The lockfile IS the audit file (R5). ` + "`belay packs lock`" + ` is the only
command that edits ` + "`pack`" + ` lines; ` + "`check`" + ` never fetches and never
updates a pin (R3). A missing pin is a refusal naming the dependency and its
parent, never a reason to resolve differently.
`

// runPacks dispatches the `belay packs` door. Both subcommands need project
// source files (a path is how the audit root and the vendored store are found),
// so stdin alone is not a project here.
func runPacks(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, packsUsage)
		return 2
	}
	switch args[0] {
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
// Nothing is written unless the whole closure resolves.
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
	closure, code := resolveClosureForLock(check.ConsumerPackUses(sources), store, pack.DirMap(store), stderr)
	if code != 0 {
		// A partial lock is not a lock. Refuse before touching the audit file.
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
// pins strictly (PK-2 semantics). It never fetches and never updates: an absent
// pin is E_PACK_UNPINNED naming the dependency and its parent, and a changed
// byte is E_PACK_HASH_MISMATCH naming both hashes.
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
		closure, cerr := pack.Resolve(dir, pins, loc)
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
// consulting the pins (pack.ResolveForLock). A root with no vendored tree, or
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
		closure, err := pack.ResolveForLock(dir, loc)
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
