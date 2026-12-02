package pack

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
)

// WriteLock merges a resolved closure's `(name, content hash)` pairs into the
// consumer's pin file. The lockfile IS the audit file (R5): the `pack` lines of
// `.belay-audit` are the lock, and this function is the write path PK-4 owns.
// PK-5 (install) consumes the result; nothing here fetches, installs, or runs
// pack code.
//
// The merge contract, stated once so the write path cannot drift:
//
//   - Every non-pack line is emitted byte for byte, in its original order. The
//     audit file's other lines (the `trusted` grants, comments, notes) grant
//     nothing to a pack, but they are human-owned and are never touched.
//   - A `pack` line whose name is in the closure becomes the canonical
//     `pack <name> sha256:<hex>` spelling at that position. The alternate
//     `pack <name> hash sha256:<hex>` spelling parses the same; locking emits
//     the canonical one so the pin file has one spelling.
//   - A `pack` line whose name is NOT in the closure is removed. Locking is
//     authoritative over pack lines: the resolved closure is what the project
//     reaches, so a pin it no longer reaches is stale by definition and is
//     rewritten away. The diff the caller prints names every removal.
//   - Pins with no existing line are appended sorted by name, before a trailing
//     newline when the file has one, so repeated locking is byte-identical.
//
// The counts are partial on purpose: `added` counts names that had no pin,
// `unchanged` counts names already pinned at the same hash, and `removed` counts
// pins the closure no longer contains. An "updated" pin (same name, new hash) is
// neither added nor unchanged; the caller that has the previous pin set can
// derive it as `len(closure.Packs) - added - unchanged`, which is what the CLI's
// diff does.
//
// WriteLock refuses to merge into a file whose `pack` lines are malformed or
// ambiguous (ParsePins' E_PACK_MANIFEST / E_PACK_DUPLICATE): the human must
// repair the pin file, because guessing which of two pins is the truth is
// exactly the silent override the pin file must not permit. A missing file is
// created (the audit file is the lockfile; the first lock authors it). When the
// merged bytes equal the existing bytes the file is not rewritten at all, so a
// no-op lock is a no-op on disk.
func WriteLock(auditPath string, closure *Closure) (added, removed, unchanged int, err error) {
	if closure == nil {
		return 0, 0, 0, fmt.Errorf("pack: cannot write a lock from a nil closure")
	}
	if auditPath == "" {
		return 0, 0, 0, fmt.Errorf("pack: the pin file path is empty")
	}

	wanted := closure.Hashes()
	for name, hash := range wanted {
		if !validName(name) {
			return 0, 0, 0, fmt.Errorf("pack: closure name %q is not a two-segment pack path", name)
		}
		if !validHash(hash) {
			return 0, 0, 0, fmt.Errorf("pack: closure hash %q for %s is not `sha256:<64 lowercase hex>`", hash, name)
		}
	}

	previous, readErr := os.ReadFile(auditPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return 0, 0, 0, fmt.Errorf("read %s: %w", auditPath, readErr)
	}
	pins, parseErr := ParsePins(previous)
	if parseErr != nil {
		// Never merge into a pin file whose pack lines are ambiguous: the human
		// must repair them first.
		return 0, 0, 0, parseErr
	}
	before := pins.Hashes()

	for name, hash := range wanted {
		old, pinned := before[name]
		switch {
		case !pinned:
			added++
		case old == hash:
			unchanged++
		}
	}
	for name := range before {
		if _, live := wanted[name]; !live {
			removed++
		}
	}

	merged := mergePackLines(previous, wanted)
	if bytes.Equal(merged, previous) {
		return added, removed, unchanged, nil
	}

	perm := os.FileMode(0o644)
	if info, statErr := os.Stat(auditPath); statErr == nil {
		perm = info.Mode().Perm()
	}
	if writeErr := os.WriteFile(auditPath, merged, perm); writeErr != nil {
		return 0, 0, 0, fmt.Errorf("write %s: %w", auditPath, writeErr)
	}
	return added, removed, unchanged, nil
}

// mergePackLines rebuilds the pin file text from the existing bytes and the
// closure's name -> hash map. See WriteLock for the contract.
func mergePackLines(original []byte, wanted map[string]string) []byte {
	lines := strings.Split(string(original), "\n")
	out := make([]string, 0, len(lines)+len(wanted))
	emitted := make(map[string]bool, len(wanted))

	for _, line := range lines {
		name, isPack := packLineName(line)
		if !isPack {
			out = append(out, line)
			continue
		}
		hash, live := wanted[name]
		if !live {
			// Stale pin: locking is authoritative over pack lines.
			continue
		}
		if emitted[name] {
			// An identical duplicate parse accepted; the canonical form keeps
			// exactly one line per name.
			continue
		}
		emitted[name] = true
		out = append(out, canonicalPin(name, hash))
	}

	missing := make([]string, 0, len(wanted))
	for name := range wanted {
		if !emitted[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return []byte(strings.Join(out, "\n"))
	}
	sort.Strings(missing)
	appended := make([]string, len(missing))
	for i, name := range missing {
		appended[i] = canonicalPin(name, wanted[name])
	}

	// Insert the new pins before a trailing empty element so the file keeps
	// its trailing newline and no stray blank line appears before the pins.
	insertAt := len(out)
	if insertAt > 0 && out[insertAt-1] == "" {
		insertAt--
	}
	merged := make([]string, 0, len(out)+len(appended))
	merged = append(merged, out[:insertAt]...)
	merged = append(merged, appended...)
	merged = append(merged, out[insertAt:]...)
	return []byte(strings.Join(merged, "\n"))
}

// packLineName reports whether line is a `pack` directive and returns the pack
// name it names. It mirrors ParsePins' line discipline (a `#` starts a comment;
// fields are whitespace-separated). ParsePins has already validated every pack
// line before mergePackLines runs, so fields[1] is a well-formed two-segment
// name.
func packLineName(line string) (string, bool) {
	if i := strings.IndexByte(line, '#'); i >= 0 {
		line = line[:i]
	}
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "pack" {
		return "", false
	}
	return fields[1], true
}

// canonicalPin renders the one pin spelling locking emits:
//
//	pack <owner/ident> sha256:<64 lowercase hex>
func canonicalPin(name, hash string) string {
	return "pack " + name + " " + hash
}
