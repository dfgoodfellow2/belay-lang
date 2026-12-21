package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPackCatalogFromPin proves the pack gate against the repo's real packs:
// all five packs load through the compiler's pack package, their content
// hashes recompute to the manifest declarations, and the catalog carries the
// expected kinds, foreign declarations, and install commands.
func TestPackCatalogFromPin(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("repoRoot() error = %v", err)
	}
	catalog, err := loadPackCatalog(root)
	if err != nil {
		t.Fatalf("loadPackCatalog() error = %v", err)
	}
	if len(catalog.Packs) != 5 {
		t.Fatalf("catalog has %d pack(s), want 5", len(catalog.Packs))
	}
	wantNames := []string{"acme/auth", "belay/auth", "belay/htmx", "belay/net", "belay/postgres"}
	byName := make(map[string]packEntry, len(catalog.Packs))
	for i, p := range catalog.Packs {
		if p.Name != wantNames[i] {
			t.Errorf("pack[%d] = %q, want %q (sorted)", i, p.Name, wantNames[i])
		}
		if !strings.HasPrefix(p.ContentHash, "sha256:") || len(p.ContentHash) != len("sha256:")+64 {
			t.Errorf("%s: malformed content hash %q", p.Name, p.ContentHash)
		}
		if !strings.HasPrefix(p.ContentHashShort, "sha256:") || !strings.HasSuffix(p.ContentHashShort, "…") {
			t.Errorf("%s: malformed short content hash %q", p.Name, p.ContentHashShort)
		}
		if p.TrustState != "hash verified at site build" {
			t.Errorf("%s: trust state = %q", p.Name, p.TrustState)
		}
		if len(p.Install.Commands) == 0 {
			t.Errorf("%s: no install commands", p.Name)
		} else {
			joined := strings.Join(p.Install.Commands, "\n")
			for _, want := range []string{
				"belay packs install " + p.Name + " --from ",
				"belay packs lock ",
				"use pack " + p.Name + " as ",
				"clone the upstream repo first; v1 installs from a local directory only",
			} {
				if !strings.Contains(joined, want) {
					t.Errorf("%s: install commands missing %q", p.Name, want)
				}
			}
		}
		byName[p.Name] = p
	}

	// acme/auth has a full manifest contents listing and the foreign decl.
	acme := byName["acme/auth"]
	if acme.Kinds["fn"] != 5 || acme.Kinds["verb"] != 4 || acme.Kinds["law"] != 1 ||
		acme.Kinds["type"] != 1 || acme.Kinds["foreign"] != 1 {
		t.Errorf("acme/auth kinds = %v, want 5 fns, 4 verbs, 1 law, 1 type, 1 foreign", acme.Kinds)
	}
	if len(acme.Contents) != 12 {
		t.Errorf("acme/auth contents = %d entries, want 12", len(acme.Contents))
	}
	if len(acme.Foreigns) != 1 {
		t.Fatalf("acme/auth foreigns = %d, want 1", len(acme.Foreigns))
	}
	f := acme.Foreigns[0]
	if f.Name != "go.google_oauth" {
		t.Errorf("acme/auth foreign name = %q, want go.google_oauth", f.Name)
	}
	if got := strings.Join(f.AcceptedRisks, ","); got != "jwks_cache_age,token_replay" {
		t.Errorf("acme/auth accepted risks = %q, want jwks_cache_age,token_replay", got)
	}
	if f.Audit != "declaration present; the executable never travels with the pack" {
		t.Errorf("acme/auth foreign audit = %q", f.Audit)
	}

	// The two belay packs have empty manifest contents; their summary is
	// derived from the .belay source files.
	auth := byName["belay/auth"]
	if auth.Kinds["route"] != 3 || auth.Kinds["fn"] != 2 {
		t.Errorf("belay/auth kinds = %v, want 3 routes, 2 fns", auth.Kinds)
	}
	if len(auth.Sources) != 3 {
		t.Errorf("belay/auth derived sources = %d, want 3", len(auth.Sources))
	}
	if len(auth.Foreigns) != 0 {
		t.Errorf("belay/auth foreigns = %d, want 0", len(auth.Foreigns))
	}

	net := byName["belay/net"]
	if net.Kinds["fn"] != 2 || net.Kinds["type"] != 3 {
		t.Errorf("belay/net kinds = %v, want 2 fns, 3 types", net.Kinds)
	}
	if len(net.Sources) != 2 {
		t.Errorf("belay/net derived sources = %d, want 2", len(net.Sources))
	}

	// The htmx pack: the example-content pack for the shipped htmx door. Its
	// manifest `contents` is empty (the shipped vocabulary-pack shape), so the
	// summary is derived from the one source's three routes; it declares no
	// foreign, so the catalog's foreign column is none.
	htmx := byName["belay/htmx"]
	if htmx.Kinds["route"] != 3 || htmx.Kinds["type"] != 1 {
		t.Errorf("belay/htmx kinds = %v, want 3 routes, 1 type", htmx.Kinds)
	}
	if len(htmx.Sources) != 1 {
		t.Errorf("belay/htmx derived sources = %d, want 1", len(htmx.Sources))
	}
	if len(htmx.Foreigns) != 0 {
		t.Errorf("belay/htmx foreigns = %d, want 0 (no foreign seam)", len(htmx.Foreigns))
	}

	// The engine pack: the whole checked surface is ONE foreign declaration
	// naming the postgres engine (pack-ization increment 5). Its manifest
	// `contents` is explicit, so the catalog lists the foreign from it; the
	// derived-sources fallback is for manifests with an empty contents.
	pg := byName["belay/postgres"]
	if pg.Kinds["foreign"] != 1 {
		t.Errorf("belay/postgres kinds = %v, want exactly 1 foreign", pg.Kinds)
	}
	if len(pg.Contents) != 1 {
		t.Errorf("belay/postgres contents = %d entries, want 1", len(pg.Contents))
	}
	if len(pg.Foreigns) != 1 || pg.Foreigns[0].Name != "go.postgres" {
		t.Errorf("belay/postgres foreigns = %+v, want the go.postgres declaration", pg.Foreigns)
	}

	if catalog.ThirdParty.Label != "author-declared hash — verify at install" {
		t.Errorf("third-party label = %q", catalog.ThirdParty.Label)
	}
	if len(catalog.ThirdParty.Entries) != 0 {
		t.Errorf("third-party entries = %d, want empty scaffold", len(catalog.ThirdParty.Entries))
	}
	if !strings.Contains(catalog.TrustModel, "no curated index in v1; the consumer's pin is the trust root") {
		t.Errorf("trust model missing the required note: %q", catalog.TrustModel)
	}
}

// TestPackHashGateFailsOnTamper is the negative control: copy the repo's
// packs tree to a temporary directory, change one byte of a pack source, and
// prove the same gate the build calls fails with a content-hash mismatch
// (leaving public/ untouched in a real run).
func TestPackHashGateFailsOnTamper(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("repoRoot() error = %v", err)
	}
	srcPacks := filepath.Join(root, "packs")
	tmp := t.TempDir()
	dstPacks := filepath.Join(tmp, "packs")
	if err := copyTree(srcPacks, dstPacks); err != nil {
		t.Fatalf("copyTree() error = %v", err)
	}

	// Sanity: the untouched copy passes the gate.
	if _, err := loadPackCatalogFrom(dstPacks, "https://example.invalid/packs/"); err != nil {
		t.Fatalf("untouched copy failed the gate: %v", err)
	}

	// Tamper one byte of a source file in a pack.
	target := filepath.Join(dstPacks, "acme", "auth", "src", "oauth.belay")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read tamper target: %v", err)
	}
	if err := os.WriteFile(target, append(data, '\n'), 0o644); err != nil {
		t.Fatalf("write tamper target: %v", err)
	}

	_, err = loadPackCatalogFrom(dstPacks, "https://example.invalid/packs/")
	if err == nil {
		t.Fatal("tampered pack passed the gate; build would have succeeded on a hash mismatch")
	}
	if !strings.Contains(err.Error(), "content hash mismatch") {
		t.Fatalf("tamper error = %v, want content hash mismatch", err)
	}
	if !strings.Contains(err.Error(), "acme/auth") {
		t.Errorf("tamper error does not name the pack: %v", err)
	}
}

// TestPackSurfaces checks the machine and raw-markdown surfaces parse and
// carry the catalog inventory.
func TestPackSurfaces(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("repoRoot() error = %v", err)
	}
	catalog, err := loadPackCatalog(root)
	if err != nil {
		t.Fatalf("loadPackCatalog() error = %v", err)
	}

	data, err := catalog.JSON()
	if err != nil {
		t.Fatalf("catalog.JSON() error = %v", err)
	}
	var parsed struct {
		TrustModel string `json:"trust_model"`
		Submission string `json:"submission"`
		Packs      []struct {
			Name        string         `json:"name"`
			ContentHash string         `json:"content_hash"`
			TrustState  string         `json:"trust_state"`
			Kinds       map[string]int `json:"kinds"`
			Foreigns    []struct {
				Name          string   `json:"name"`
				AcceptedRisks []string `json:"accepted_risks"`
			} `json:"foreigns"`
			Install struct {
				Commands []string `json:"commands"`
			} `json:"install"`
		} `json:"packs"`
		ThirdParty struct {
			Label string `json:"label"`
		} `json:"third_party"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("packs.json is not valid JSON: %v", err)
	}
	if len(parsed.Packs) != 5 {
		t.Fatalf("packs.json has %d packs, want 5", len(parsed.Packs))
	}
	if parsed.TrustModel == "" || parsed.Submission == "" {
		t.Error("packs.json missing top-level trust_model or submission note")
	}

	md := string(catalog.Markdown())
	for _, p := range catalog.Packs {
		if !strings.Contains(md, "`"+p.Name+"`") {
			t.Errorf("packs.md missing pack %s", p.Name)
		}
	}
	if !strings.Contains(md, "author-declared hash — verify at install") {
		t.Error("packs.md missing third-party label")
	}
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
}
