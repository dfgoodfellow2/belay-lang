// Command sitegen renders the Belay website into public/.
//
// The build is deterministic and offline: it copies the adopted SVG assets,
// emits the stylesheet, and renders every page in the pages table from
// embedded html/template files. It removes public/ before writing so stale
// output cannot accumulate and two consecutive runs are byte-identical.
package main

import (
	"bytes"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed templates/*.html static/* content/measurements/*.md content/blog/*.md
var siteFS embed.FS

// asset is a read-only input copied verbatim from the repository into public/.
type asset struct {
	Src string // relative to repo root
	Dst string // relative to public/
}

// adoptedAssets is the complete list of identity files shipped in stage 1.
// The two SVGs live in-repo under sitegen/assets/ so the site identity travels
// with the generator; nothing else from the design inputs is part of it.
var adoptedAssets = []asset{
	{Src: "sitegen/assets/b-belay-l85-weight.svg", Dst: "assets/b-belay-l85-weight.svg"},
	{Src: "sitegen/assets/knot2-badge.svg", Dst: "assets/knot2-badge.svg"},
}

// page describes one rendered page. Each entry names a matching
// templates/<Template> file; the base layout handles the rest.
type page struct {
	Path        string // output path relative to public/, e.g. "index.html"
	Template    string // file name under templates/
	Title       string
	Description string
	Content     any    // page-specific payload exposed to the content template
	Colophon    string // optional footer note; defaults to the content-pages claim
}

// colophonContent is the shared footer note for every JavaScript-free page.
// The playground overrides it through page.Colophon because it is the site's
// one JS page and carries its own on-page exception banner.
const colophonContent = "Content pages are static: no JavaScript, no analytics, no third-party requests. They render offline."

// colophonPlayground is the footer note for the one JS page, matching its
// on-page exception banner: only local checker assets, nothing leaves the page.
const colophonPlayground = "Playground exception: this one page loads only the site's local checker (wasm_exec.js + checkwasm.js, the checker embedded as base64) and a small vanilla glue script — no analytics, no third-party requests, no network calls."

// pageData is the dot passed to the base layout. Root is the "../"-style
// prefix that keeps the layout's relative hrefs correct on nested pages
// (everything under blog/): empty for root-level pages.
type pageData struct {
	Title        string
	Description  string
	Path         string
	Root         string
	Nav          []navItem
	Footer       []footerLink
	Content      any
	ColophonNote string
}

type navItem struct {
	Label string
	Href  string
}

type footerLink struct {
	Label string
	Href  string
}

func nav() []navItem {
	return []navItem{
		{Label: "Landing", Href: "index.html"},
		{Label: "Why", Href: "why.html"},
		{Label: "Blog", Href: "blog/index.html"},
		{Label: "Tour", Href: "tour.html"},
		{Label: "Frontends", Href: "frontends.html"},
		{Label: "Playground", Href: "playground.html"},
		{Label: "Packs", Href: "packs.html"},
		{Label: "Docs", Href: "docs.html"},
		{Label: "Install", Href: "install.html"},
	}
}

func footerLinks() []footerLink {
	return []footerLink{
		{Label: "Docs", Href: "docs.html"},
		{Label: "GitHub", Href: repoURL},
		{Label: "Prior art & influences", Href: "influences.html"},
		{Label: "llms.txt", Href: "llms.txt"},
	}
}

func pages(gate snippetGateResult, catalog *packCatalog) ([]page, error) {
	tour, err := tourPage()
	if err != nil {
		return nil, err
	}
	rules, err := rulesPage()
	if err != nil {
		return nil, err
	}
	skills, err := skillsPage()
	if err != nil {
		return nil, err
	}
	builtins, err := builtinsPage()
	if err != nil {
		return nil, err
	}
	diagnostics, err := diagnosticsPage()
	if err != nil {
		return nil, err
	}
	why, err := whyPage()
	if err != nil {
		return nil, err
	}
	measurements, err := measurementsPage()
	if err != nil {
		return nil, err
	}
	posts, err := blogPosts()
	if err != nil {
		return nil, err
	}
	out := []page{
		landingPage(gate),
		why,
		tour,
		frontendsPage(),
		influencesPage(),
		rules,
		skills,
		builtins,
		diagnostics,
		playgroundPage(gate),
		packsPage(catalog),
		docsPage(),
		installPage(),
		measurements,
	}
	out = append(out, blogIndexPage(posts))
	out = append(out, blogPostPages(posts)...)
	return out, nil
}

func landingPage(gate snippetGateResult) page {
	return page{
		Path:        "index.html",
		Template:    "index.html",
		Title:       "Belay",
		Description: "Belay is a language for code that agents write and people approve without reading it line by line. Trustworthy backends, built by agents, governed by humans.",
		Content:     landingContent(gate),
	}
}

func main() {
	root, err := repoRoot()
	if err != nil {
		log.Fatal(err)
	}
	if err := build(root); err != nil {
		log.Fatal(err)
	}
}

func build(root string) error {
	// Snippet gate: the canonical snippets must be check-green / pinned
	// diagnostic against the real compiler before any output is rewritten.
	// The verified result feeds the landing page's featured section.
	gate, err := verifySnippetGate()
	if err != nil {
		return err
	}

	// Skill gate: every fenced snippet the agent skill card serves must be
	// check-green / pinned-diagnostic against the real compiler before any
	// output is rewritten. The verified sources feed skillMd() below.
	skillGate, err := verifySkillGate()
	if err != nil {
		return err
	}

	// Pack gate: every pack under the repo's packs/ tree is loaded through the
	// compiler's pack package and its content hash is recomputed over the
	// exact bytes. A mismatch fails the build before public/ is touched, the
	// same discipline as the snippet gate above.
	catalog, err := loadPackCatalog(root)
	if err != nil {
		return err
	}

	publicDir := filepath.Join(root, "public")
	if err := os.RemoveAll(publicDir); err != nil {
		return fmt.Errorf("clear %s: %w", publicDir, err)
	}
	if err := os.MkdirAll(filepath.Join(publicDir, "assets"), 0o755); err != nil {
		return fmt.Errorf("create output tree: %w", err)
	}

	for _, a := range adoptedAssets {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(a.Src)))
		if err != nil {
			return fmt.Errorf("read asset %s: %w", a.Src, err)
		}
		if err := writeFile(filepath.Join(publicDir, filepath.FromSlash(a.Dst)), data); err != nil {
			return err
		}
	}

	// Check bridge for the browser: build the in-repo checker bridge to WASM
	// and copy the matching js/wasm support shim from the local GOROOT.
	// playground.html is the only page that references these assets, alongside
	// static/playground.js, and carries the on-page JS exception banner.
	if err := buildWasm(root); err != nil {
		return err
	}

	// Every file under static/ is emitted verbatim into public/assets/,
	// including the playground glue (playground.js) with the stylesheet.
	static, err := fs.ReadDir(siteFS, "static")
	if err != nil {
		return fmt.Errorf("read embedded static dir: %w", err)
	}
	for _, entry := range static {
		if entry.IsDir() {
			continue
		}
		data, err := fs.ReadFile(siteFS, "static/"+entry.Name())
		if err != nil {
			return fmt.Errorf("read embedded static/%s: %w", entry.Name(), err)
		}
		if err := writeFile(filepath.Join(publicDir, "assets", entry.Name()), data); err != nil {
			return err
		}
	}

	// The docs pages render directly from the repo's docs/ tree: every
	// mirrored doc is emitted verbatim to public/docs/ so the raw markdown
	// lives at stable URLs, byte-identical to the source the renderer read.
	for _, name := range mirroredDocs {
		data, err := os.ReadFile(filepath.Join(root, "docs", name))
		if err != nil {
			return fmt.Errorf("read docs/%s: %w", name, err)
		}
		if err := writeFile(filepath.Join(publicDir, "docs", name), data); err != nil {
			return err
		}
	}

	// Every measurement receipt under content/measurements/ is emitted
	// verbatim to public/measurements/ so the raw record lives at a stable
	// URL, byte-identical to the embedded snapshot the renderer reads.
	rawMeasurements, err := fs.ReadDir(siteFS, "content/measurements")
	if err != nil {
		return fmt.Errorf("read embedded content/measurements: %w", err)
	}
	for _, entry := range rawMeasurements {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		data, err := fs.ReadFile(siteFS, "content/measurements/"+entry.Name())
		if err != nil {
			return fmt.Errorf("read embedded content/measurements/%s: %w", entry.Name(), err)
		}
		if err := writeFile(filepath.Join(publicDir, "measurements", entry.Name()), data); err != nil {
			return err
		}
	}

	// Every blog post under content/blog/ is emitted verbatim to public/blog/
	// alongside its rendered page, so the raw markdown of each post lives at a
	// stable URL (/blog/<slug>.md), byte-identical to the embedded source the
	// renderer read. The post's relative links are authored blog-relative and
	// resolve identically from the page and the raw file.
	rawBlog, err := fs.ReadDir(siteFS, "content/blog")
	if err != nil {
		return fmt.Errorf("read embedded content/blog: %w", err)
	}
	for _, entry := range rawBlog {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		data, err := fs.ReadFile(siteFS, "content/blog/"+entry.Name())
		if err != nil {
			return fmt.Errorf("read embedded content/blog/%s: %w", entry.Name(), err)
		}
		if err := writeFile(filepath.Join(publicDir, "blog", entry.Name()), data); err != nil {
			return err
		}
	}

	pageList, err := pages(gate, catalog)
	if err != nil {
		return err
	}
	for _, p := range pageList {
		rendered, err := renderPage(p)
		if err != nil {
			return fmt.Errorf("render %s: %w", p.Path, err)
		}
		if err := writeFile(filepath.Join(publicDir, filepath.FromSlash(p.Path)), rendered); err != nil {
			return err
		}
	}

	llms, err := llmsTxt()
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(publicDir, "llms.txt"), llms); err != nil {
		return err
	}

	// The agent skill card: the SKILL.md install for coding agents, served at
	// the site root (/skill.md) like llms.txt. Its fenced snippets come only
	// from the skill gate's verified result (verifySkillGate, run above with
	// the snippet gate), so the card is emitted from the checked sources and
	// cannot drift from the compiler.
	skill, err := skillMd(skillGate)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(publicDir, "skill.md"), skill); err != nil {
		return err
	}

	// Agent surface for the pack catalog: the same verified inventory as
	// packs.json (machine) and packs.md (raw markdown table), at stable URLs.
	packsJSON, err := catalog.JSON()
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(publicDir, "packs.json"), packsJSON); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(publicDir, "packs.md"), catalog.Markdown()); err != nil {
		return err
	}
	return nil
}

// buildWasm compiles sitegen/wasm (the thin belayCheck shell over the in-repo
// check bridge) with GOOS=js GOARCH=wasm and writes public/assets/check.wasm,
// then embeds the same bytes as base64 in public/assets/checkwasm.js so the
// playground works from file:// (no fetch, no CORS) as well as over http(s),
// then copies wasm_exec.js from the local GOROOT so the JS shim always matches
// the Go toolchain that built the module. The standalone check.wasm asset is
// kept for http(s) deployments that prefer streaming. -trimpath keeps build
// paths out of the binary and -buildvcs=false keeps Go's git revision stamp
// out so the output is byte-stable across runs and checkout states; the
// determinism check in README covers the full public/ tree including
// check.wasm and checkwasm.js.
func buildWasm(root string) error {
	out := filepath.Join(root, "public", "assets", "check.wasm")
	build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", out, "./wasm")
	build.Dir = filepath.Join(root, "sitegen")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if output, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build wasm: %w\n%s", err, output)
	}
	// go build marks its output executable; the static asset needs 0644 like
	// every other file emitted into public/.
	if err := os.Chmod(out, 0o644); err != nil {
		return fmt.Errorf("chmod %s: %w", out, err)
	}

	// Embed the compiled wasm as a base64 script global. The playground
	// decodes this in memory instead of fetching check.wasm, so it behaves
	// identically from file:// (null origin, where fetch is blocked) and
	// over http(s). Deterministic because check.wasm is byte-stable.
	wasmBytes, err := os.ReadFile(out)
	if err != nil {
		return fmt.Errorf("read %s: %w", out, err)
	}
	embedded := []byte("var CHECK_WASM_BASE64 = \"" + base64.StdEncoding.EncodeToString(wasmBytes) + "\";\n")
	if err := writeFile(filepath.Join(root, "public", "assets", "checkwasm.js"), embedded); err != nil {
		return err
	}

	gorootCmd := exec.Command("go", "env", "GOROOT")
	gorootOut, err := gorootCmd.Output()
	if err != nil {
		return fmt.Errorf("go env GOROOT: %w", err)
	}
	goroot := strings.TrimSpace(string(gorootOut))
	if goroot == "" {
		return fmt.Errorf("go env GOROOT returned an empty path")
	}
	shim, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return fmt.Errorf("read wasm_exec.js from GOROOT %s: %w", goroot, err)
	}
	if err := writeFile(filepath.Join(root, "public", "assets", "wasm_exec.js"), shim); err != nil {
		return err
	}
	return nil
}

func renderPage(p page) ([]byte, error) {
	// html/template strips literal HTML comments at parse time, so placeholder
	// comments are emitted through the "comment" helper to survive into public/.
	funcs := template.FuncMap{
		"comment": func(text string) template.HTML {
			return template.HTML("<!-- " + strings.ReplaceAll(text, "--", "—") + " -->")
		},
		"inline": inlineCode,
		// rooted prefixes a nav/footer href with the page's depth prefix,
		// leaving absolute URLs and anchors untouched (the footer links to
		// GitHub and llms.txt is a root-level file).
		"rooted": func(root, href string) string {
			for _, skip := range []string{"#", "http://", "https://", "mailto:"} {
				if strings.HasPrefix(href, skip) {
					return href
				}
			}
			return root + href
		},
	}
	tmpl, err := template.New("site").Funcs(funcs).Option("missingkey=error").ParseFS(siteFS,
		"templates/base.html",
		"templates/"+p.Template,
	)
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	colophon := p.Colophon
	if colophon == "" {
		colophon = colophonContent
	}
	data := pageData{
		Title:        p.Title,
		Description:  p.Description,
		Path:         p.Path,
		Root:         rootPrefix(p.Path),
		Nav:          nav(),
		Footer:       footerLinks(),
		Content:      p.Content,
		ColophonNote: colophon,
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "base", data); err != nil {
		return nil, fmt.Errorf("execute base: %w", err)
	}
	return buf.Bytes(), nil
}

// rootPrefix returns the relative prefix that walks from a page's output
// location back to the site root: "" at the root, "../" one level deep
// (blog/index.html, blog/<slug>.html). The base layout prefixes its asset,
// brand, nav, and footer hrefs with it so one template serves every depth.
func rootPrefix(pagePath string) string {
	depth := strings.Count(pagePath, "/")
	if depth == 0 {
		return ""
	}
	return strings.Repeat("../", depth)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create dir for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// readEmbedded reads one file from the sitegen embed FS (templates, static,
// and the external-artifact measurements receipt).
func readEmbedded(path string) ([]byte, error) {
	data, err := fs.ReadFile(siteFS, path)
	if err != nil {
		return nil, fmt.Errorf("read embedded %s: %w", path, err)
	}
	return data, nil
}

// repoRoot finds the repository root from the working directory or the source
// file location, so both `go run ./sitegen` and a built binary work.
func repoRoot() (string, error) {
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		starts = append(starts, filepath.Dir(file))
	}
	for _, start := range starts {
		for dir := start; ; dir = filepath.Dir(dir) {
			if isRepoRoot(dir) {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
		}
	}
	return "", fmt.Errorf("cannot locate repository root (expected go.mod, docs/, and sitegen/); run `go run ./sitegen` from the belay repository root")
}

func isRepoRoot(dir string) bool {
	for _, rel := range []string{"go.mod", "docs", "sitegen"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			return false
		}
	}
	return true
}
