// Package check turns source files into a checked project: it parses, resolves
// modules, and adds judgment diagnostics. Pack admission (PK-3) is part of the
// same door.
//
// # Pack admission
//
// A consumer admits a pack with `use pack <owner/ident> as <alias>`. Admission
// is a check-time step that runs after the consumer files and the audit config
// are parsed, and before the construct is built: it resolves the consumer's
// pin against `<audit root>/packs/<owner>/<ident>/`, expands the resolved
// closure's `.belay` files into the project's source list, and tags every such
// source with its pack provenance.
//
// The consumer-config choice is deliberate: `<audit root>/packs/<owner>/<ident>/`
// is the vendored layout, where `<audit root>` is the directory holding the
// canonical `.belay-audit` (the human-owned file that carries the `pack` pin
// lines). The pack trees live under that same root, so the pin and the bytes it
// names are reviewed together, above agent-writable source directories. The
// resolver never fetches and never trusts a pack tree: the pin is authority and
// every explicit byte is re-hashed before admission.
//
// A pack source's display name is `<owner/ident>/<file path>` (for example
// `acme/auth/src/auth.belay`). Keeping the pack-relative path means the file's
// basename still matches the pack module's header, so the M19
// file-is-the-namespace rule holds for pack modules exactly as it does for
// consumer files.
package check

import (
	"os"
	"path/filepath"
	"sort"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

// consumerPack is one parsed `use pack` statement and the consumer file that
// wrote it. The file name is the source's display name, which is also the key
// the check project uses to attach diagnostics.
type consumerPack struct {
	file string
	decl syntax.UsePackDecl
}

// consumerModule is one explicitly declared consumer module, the namespace a
// pack alias must not shadow.
type consumerModule struct {
	file string
	line int
	col  int
}

// admitPacks resolves every `use pack` statement in the consumer sources and
// returns the admitted pack sources plus diagnostics keyed by the consumer
// file's display name.
//
// The order is fixed by PK-3:
//
//   - The pin is checked BEFORE pack.Resolve. Resolve loads the tree before it
//     checks the pin, so an absent pin must be refused here or a pinned-looking
//     project would do the work before failing. An absent pin is
//     E_PACK_UNPINNED naming the project as the parent, attached at the
//     `use pack` statement.
//   - The pack tree is located at `<audit root>/packs/<owner>/<ident>/`. A
//     pinned pack with no tree is the resolver's structured refusal.
//   - pack.Resolve verifies the recomputed content hash and the whole closure's
//     pins. Its E_PACK_HASH_MISMATCH / E_PACK_DUPLICATE / E_PACK_UNPINNED
//     refusals are attached at the use-pack statement that required the root.
//   - Every resolved node's manifest `contents` foreign entries are enforced
//     against the declarations the node's sources actually carry
//     (verifyManifestForeigns): an authored foreign hash that is not the
//     declaration's ForeignHash, or a foreign declaration with no listing,
//     refuses the closure at the use-pack statement.
//   - Closures are merged by `(name, hash)`: one name at two hashes is
//     E_PACK_DUPLICATE (the resolver catches this within one closure; the merge
//     catches it across two roots).
//   - An alias that shadows an explicitly declared consumer module is a
//     collision naming both sites. A pack alias is how its items are cited, so
//     it lives in the same qualifier namespace as an imported module.
//
// A source without `use pack` statements returns no extra sources and no
// diagnostics.
func admitPacks(sources []Source, cfg AuditConfig) ([]Source, map[string]belayerr.List) {
	consumers, modules := parseConsumerPacks(sources)
	if len(consumers) == 0 {
		return nil, nil
	}

	diags := make(map[string]belayerr.List)
	add := func(file string, e *belayerr.Err) {
		diags[file] = append(diags[file], e)
	}

	pins := cfg.PackPins
	if pins == nil {
		pins = pack.NewPinSet(nil)
	}
	dirs := PackStore(cfg.Root)
	loc := pack.DirMap(dirs)

	admitted := make(map[string]*pack.ResolvedPack)
	for _, c := range consumers {
		u := c.decl
		hash, pinned := pins.Lookup(u.Name)
		// A pack alias is the citation door for the pack's items
		// (`alias.item`), so it lives in the same qualifier namespace as an
		// explicitly declared consumer module. The diagnostic names both the
		// pack (with the pin hash, its content identity) and the module site.
		if m, ok := modules[u.Alias]; ok {
			add(c.file, belayerr.PackAliasCollision(u.Line, u.Col, u.Alias, u.Name, hash,
				c.file, m.file, m.line, m.col))
			continue
		}
		if !pinned {
			add(c.file, belayerr.PackUnpinned(u.Line, u.Col, u.Name, "", "the project"))
			continue
		}

		dir, ok := dirs[u.Name]
		if !ok {
			// Locate owns the "not available to the resolver" wording and
			// hints; use it rather than inventing a second spelling.
			if _, err := loc.Locate(u.Name, hash); err != nil {
				add(c.file, atPackStatement(err, u))
			}
			continue
		}

		closure, err := pack.Resolve(dir, u.Name, pins, loc)
		if err != nil {
			add(c.file, atPackStatement(err, u))
			continue
		}
		// The manifest's authored foreign hashes are claims about the pack's
		// own source (design-pack-format §2.4). The pre-pass runs before any
		// node is admitted, so a node whose contents listing disagrees with
		// its declarations refuses the whole closure: none of its files enter
		// the construct.
		foreignsOK := true
		for _, node := range closure.Packs {
			if err := verifyManifestForeigns(node); err != nil {
				add(c.file, atPackStatement(err, u))
				foreignsOK = false
				break
			}
		}
		if !foreignsOK {
			continue
		}
		// The resolver already refuses a root whose manifest names a different
		// pack (loadResolved's name check). This is a defensive post-check:
		// admission keys on the requested name, so a closure that somehow lacks
		// it must refuse rather than admit a node under the wrong name.
		if _, ok := closure.ByName[u.Name]; !ok {
			add(c.file, atPackStatement(belayerr.PackNameMismatch(1, 1, u.Name, "", dir), u))
			continue
		}
		for _, node := range closure.Packs {
			if prev, ok := admitted[node.Name]; ok {
				if prev.Hash != node.Hash {
					add(c.file, belayerr.PackDuplicate(u.Line, u.Col, node.Name,
						prev.Hash, node.Hash, "required by "+u.Name))
				}
				continue
			}
			admitted[node.Name] = node
		}
	}

	var out []Source
	consumerNames := make(map[string]bool, len(sources))
	for _, src := range sources {
		if src.PackName == "" {
			consumerNames[src.Name] = true
		}
	}
	names := make([]string, 0, len(admitted))
	for name := range admitted {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		node := admitted[name]
		ref := name
		if node.Version != "" {
			ref = name + "@" + node.Version
		}
		for _, f := range node.Files {
			if !isBelaySource(f.Name) {
				continue
			}
			display := name + "/" + f.Name
			// A pack source's display name is `<owner/ident>/<file>`. If a
			// consumer source already owns that name, admitting the pack file
			// would shadow it (and the construct would later report a module
			// collision naming the same file twice). Refuse here, naming both
			// provenances, and skip only the colliding file.
			if consumerNames[display] {
				diags[display] = append(diags[display],
					belayerr.PackSourceNameCollision(1, 1, display, ref, f.Name, display))
				continue
			}
			out = append(out, Source{
				Name:     display,
				Src:      f.Bytes,
				Pack:     ref,
				PackName: name,
			})
		}
	}
	return out, diags
}

// verifyManifestForeigns closes the content-hash gap the pack-format design
// note names (§2.4): a manifest's authored `contents` entry for a foreign
// declaration is a claim about the pack's own source, and admission is where
// the claim is checked. The content hash over the file set proves the bytes;
// this check proves that the `foreign:<name>:<hash>` line the human read in
// the manifest is the hash of the declaration those bytes carry:
//
//   - every `foreign` contents entry must name a foreign declaration the
//     pack's `.belay` files actually declare, and its authored hash must
//     equal that declaration's canonical ForeignHash (the same value the
//     consumer's `trusted` audit line pins);
//   - every foreign declaration the pack carries must be listed, because an
//     unlisted foreign is a seam the reviewed manifest never showed the
//     human.
//
// The check is honest about absence in both directions: a manifest hash can
// never be absent (Validate requires one per entry), so the missing side of
// the claim is a missing listing — and a missing listing is refused too.
//
// A pack file that fails to parse contributes no declarations here: the
// construct re-parses it and reports the syntax diagnostic, so admission does
// not duplicate it. A pack declaring the same foreign name twice is compared
// against both declarations' hashes and must agree with all of them; the
// construct independently refuses the duplicate.
func verifyManifestForeigns(node *pack.ResolvedPack) error {
	m := node.Manifest
	if m == nil {
		return nil
	}
	entries := make(map[string]string, len(m.Contents))
	for _, c := range m.Contents {
		if c.Kind == pack.KindForeign {
			entries[c.Name] = c.Hash
		}
	}

	declared := make(map[string][]string)
	for _, f := range node.Files {
		if !isBelaySource(f.Name) {
			continue
		}
		pf, err := syntax.Parse(f.Name, f.Bytes)
		if err != nil || pf == nil {
			continue
		}
		for _, d := range pf.Decls {
			fd, ok := d.(*syntax.ForeignDecl)
			if !ok {
				continue
			}
			// ForeignHash returns the bare sha256 hex the consumer's `trusted`
			// audit line pins; the manifest's contents entry spells the same
			// digest with the `sha256:` prefix, so the comparison and every
			// hint carry the prefixed form.
			declared[fd.Name] = append(declared[fd.Name], pack.ContentHashPrefix+ForeignHash(fd))
		}
	}

	// The manifest's authored hash is compared against the resolved
	// declaration's computed hash: the same canonical text the consumer's
	// own `trusted` line pins.
	for _, c := range m.Contents {
		if c.Kind != pack.KindForeign {
			continue
		}
		hashes, ok := declared[c.Name]
		if !ok {
			return belayerr.PackManifest(1, 1, "contents", "foreign:"+c.Name,
				"the manifest's contents lists foreign `"+c.Name+"`, but the pack declares no such foreign",
				"the contents listing must name the foreign declarations the pack's .belay files carry")
		}
		for _, computed := range hashes {
			if computed != c.Hash {
				return belayerr.PackManifest(1, 1, "contents.hash", c.Hash,
					"the manifest's contents hash for foreign `"+c.Name+"` does not match the declaration the pack carries",
					"authored: "+c.Hash,
					"declaration: "+computed,
					"recompute with check.ForeignHash over the declaration's canonical text",
					"a pack manifest's foreign hash and the audited declaration are one claim")
			}
		}
	}

	// The reverse direction, sorted so the same tree refuses the same way: a
	// foreign declaration with no contents entry is a seam the reviewed
	// manifest never showed.
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := entries[name]; !ok {
			return belayerr.PackManifest(1, 1, "contents", name,
				"the pack declares foreign `"+name+"`, but the manifest's contents listing does not name it",
				"a foreign declaration the reviewed manifest never showed is a seam the human could not have audited",
				"list it as `foreign:"+name+":"+declared[name][0]+"`")
		}
	}
	return nil
}

// parseConsumerPacks parses every consumer source for `use pack` statements and
// explicit module headers. Pack-admitted sources are skipped (they are not
// consumers). A source that fails to parse contributes nothing here: the
// construct re-parses it and reports the syntax diagnostic, so admission must
// not duplicate it.
func parseConsumerPacks(sources []Source) ([]consumerPack, map[string]consumerModule) {
	var consumers []consumerPack
	modules := make(map[string]consumerModule)
	for _, src := range sources {
		if src.PackName != "" {
			continue
		}
		f, err := syntax.Parse(src.Name, src.Src)
		if err != nil || f == nil {
			continue
		}
		if f.Module != nil {
			modules[f.Module.Name] = consumerModule{
				file: src.Name,
				line: f.Module.Line,
				col:  f.Module.Col,
			}
		}
		for _, u := range f.UsePacks {
			consumers = append(consumers, consumerPack{file: src.Name, decl: u})
		}
	}
	return consumers, modules
}

// PackUse is one `use pack` statement discovered in the consumer sources. It
// carries the pack name, the explicit alias the consumer bound, and the source
// position of the statement. PK-4's lock and verify doors consume this shape so
// the command surface and the admission seam cannot disagree about which packs
// a project uses.
type PackUse struct {
	Name  string
	Alias string
	File  string
	Line  int
	Col   int
}

// ConsumerPackUses discovers every `use pack` statement in the consumer
// sources, sorted by (file, line, column). Pack-admitted sources are skipped
// (they are not consumers). A source that fails to parse contributes nothing:
// the construct re-parses it and reports the syntax diagnostic, so discovery
// must not duplicate it. The admission seam and PK-4's `belay packs lock` /
// `belay packs verify` share this one walk.
func ConsumerPackUses(sources []Source) []PackUse {
	uses, _ := parseConsumerPacks(sources)
	out := make([]PackUse, 0, len(uses))
	for _, u := range uses {
		out = append(out, PackUse{
			Name:  u.decl.Name,
			Alias: u.decl.Alias,
			File:  u.file,
			Line:  u.decl.Line,
			Col:   u.decl.Col,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		if out[i].Col != out[j].Col {
			return out[i].Col < out[j].Col
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// PackStore enumerates the vendored pack store beneath `<audit root>/packs/`:
// exactly two levels, `<owner>/<ident>/`. The map is a pack.DirMap keyed by the
// two-segment pack name. A missing or unreadable store is an empty map; a pin
// that names no tree then fails at Locate with the resolver's own diagnostic.
// PK-4's lock and verify doors use the same store the admission seam uses.
func PackStore(root string) pack.DirMap {
	dirs := pack.DirMap{}
	if root == "" {
		return dirs
	}
	store := filepath.Join(root, "packs")
	owners, err := os.ReadDir(store)
	if err != nil {
		return dirs
	}
	for _, owner := range owners {
		if !owner.IsDir() {
			continue
		}
		ownerDir := filepath.Join(store, owner.Name())
		idents, err := os.ReadDir(ownerDir)
		if err != nil {
			continue
		}
		for _, ident := range idents {
			if !ident.IsDir() {
				continue
			}
			name := owner.Name() + "/" + ident.Name()
			dirs[name] = filepath.Join(ownerDir, ident.Name())
		}
	}
	return dirs
}

// atPackStatement attaches a resolver diagnostic to the `use pack` statement
// that required the root. The resolver reports at 1:1 because it reasons about
// bytes, not source positions; the admission seam knows the statement.
func atPackStatement(err error, u syntax.UsePackDecl) *belayerr.Err {
	e, ok := err.(*belayerr.Err)
	if !ok {
		return belayerr.PackManifest(u.Line, u.Col, "path", u.Name,
			err.Error(),
			"the pack could not be admitted",
			"check the vendored tree under `<audit root>/packs/`")
	}
	e.Line, e.Col = u.Line, u.Col
	return e
}

// isBelaySource reports whether a pack-relative path is a Belay source file.
// A pack may carry supporting files; only `.belay` files become construct
// sources.
func isBelaySource(name string) bool {
	return len(name) > len(".belay") && name[len(name)-len(".belay"):] == ".belay"
}
