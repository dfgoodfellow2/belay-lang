package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// This file is M29: `belay test`, the CI story. It turns the two claim shapes
// the project already trusts into tests an ordinary pipeline can run:
//
//   - laws (central, human-owned universal claims) are evaluated against a
//     bounded, deterministic sample of concrete inputs using the interpreter's
//     own claim evaluator. A sample that falsifies a law is a real
//     counterexample, so it fails; a passing sample is evidence, not a proof
//     (the SMT gate stays `belay proof`);
//   - contract claims reuse the z3-free checker's advisory verdicts: violated
//     fails, unproven is recorded and non-fatal, matching `belay check`;
//   - the red-team corpus in testdata/redteam is executed with an explicit
//     sidecar expectation per fixture (`name.belay.expect`), so every regression
//     pins its verdict instead of relying on a naming convention.
//
// Every outcome is an explicit record (rule 10). A law outside the sampler's
// honest fragment is `unsampleable`, never silently skipped. The exit code is
// 0 when no record failed and 1 otherwise.

// defaultTestSeed is the fixed seed used when --seed is not given. It keeps CI
// reproducible by default; --seed explores different concrete samples and
// scheduler interleavings.
const defaultTestSeed int64 = 1

// defaultCorpusDir is where `belay test` looks when no files are named.
const defaultCorpusDir = "testdata/redteam"

// testVerdict is one structured test outcome. The vocabulary deliberately
// mirrors the proof verdicts: pass is a decided success, fail is a decided
// failure, unproven is an honest "the gate could not decide", and unsampleable
// is an honest "the concrete sampler cannot stand in for this claim". sampled
// (M30) is evidence: the law held on every concrete input the bounded sampler
// tried, which is NOT a proof and must never be counted as `pass`.
type testVerdict string

const (
	testPass         testVerdict = "pass"
	testFail         testVerdict = "fail"
	testSampled      testVerdict = "sampled"
	testUnproven     testVerdict = "unproven"
	testUnsampleable testVerdict = "unsampleable"
)

// testKind names the source of a test record.
type testKind string

const (
	testLaw    testKind = "law"
	testClaim  testKind = "claim"
	testCorpus testKind = "corpus"
)

// testRecord is one structured test result.
type testRecord struct {
	Name    string      `json:"name"`
	Kind    testKind    `json:"kind"`
	Verdict testVerdict `json:"verdict"`
	Reason  string      `json:"reason,omitempty"`
}

// testCounts summarizes a run. Total counts every record. pass and sampled are
// separate counts: a sampled-only law is evidence, not a decision, so it never
// satisfies an all-pass CI bar (M30).
type testCounts struct {
	Pass         int `json:"pass"`
	Fail         int `json:"fail"`
	Sampled      int `json:"sampled"`
	Unproven     int `json:"unproven"`
	Unsampleable int `json:"unsampleable"`
	Total        int `json:"total"`
}

// testSummary is the one-line JSON document `belay test` writes to stdout.
type testSummary struct {
	Seed   int64        `json:"seed"`
	Tests  []testRecord `json:"tests"`
	Counts testCounts   `json:"counts"`
}

// corpusExpectation is the sidecar format: content-anchored, explicit, and
// readable. `tool` selects the gate; `expect` is either "ok" or a diagnostic
// code (for example "E_TAINT", "E_COUNTEREXAMPLE", "E_UNKNOWN").
//
// `world` (M40) is an optional capability world for the gate, defaulting to
// `demo` exactly as the CLI does. A fixture that declares its own project world
// (for example `world local`) must select it here, because the gate rejects a
// signature naming a capability the target world does not provide (E_WORLD).
// Redeclaring `world demo` inside the fixture is NOT the fix: a duplicate world
// is E_COLLISION (M34). `world` applies to `check` and `run`; `proof` is
// world-independent, so a `world` on a `proof` entry is ignored.
type corpusExpectation struct {
	Tool   string `json:"tool"`
	Expect string `json:"expect"`
	World  string `json:"world,omitempty"`
	// Args are extra CLI arguments for a `run` entry (T-1 uses `--route` and
	// `--json-body`). They are written in the human-owned sidecar beside the
	// expectation, so a fixture pins its invocation as well as its verdict.
	//
	// A relative `--events` path is resolved against the FIXTURE ROOT (the
	// sidecar's directory), not the process CWD, so a project fixture can own
	// its trace beside its sources and still be run from anywhere.
	//
	// `{TMP}` (any arg) expands to the OS temp dir (`os.TempDir()`) when the
	// runner prepares the invocation: it is for fixtures needing a
	// platform-honest absolute path — on Windows a sidecar literal like
	// `/tmp/x.sqlite` is rooted but NOT absolute (filepath.IsAbs false), so a
	// gate that demands an absolute path refuses it for the wrong reason.
	Args []string `json:"args,omitempty"`
	// Stdout is an optional exact-stdout pin for a `run` entry. When present,
	// the door's first-run stdout must equal it byte for byte; together with the
	// two-run determinism check this turns a sample replay into a committed
	// expectation. It is intentionally exact: per-event fuel and mint receipts
	// are part of what the fixture pins.
	Stdout string `json:"stdout,omitempty"`
	// Claims optionally pins advisory contract-claim rows on a `check` entry
	// (I7 §9.2.3): the advisory lints and the z3-free prover record green,
	// exit-neutral ContractClaims, which a plain `expect` verdict cannot see.
	// Each entry must equal some summary claim's `Function + " " + Claim`
	// text exactly, so the advisory's presence AND its wording are counted
	// verdicts — an advisory that goes silent or drifts is a hard failure,
	// exactly like a refusal text drift.
	Claims []string `json:"claims,omitempty"`
}

// runTest implements `belay test`. Named files contribute law and contract
// tests. The corpus is run when no files are named (the default directory) or
// when --corpus is given explicitly; a named file run does not silently pull in
// the whole corpus.
func runTest(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.Int64("seed", defaultTestSeed, "sampling and scheduler seed; the default is fixed so CI is reproducible")
	corpus := fs.String("corpus", defaultCorpusDir, "red-team corpus directory with .belay fixtures and .belay.expect sidecars")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay test [--seed N] [--corpus DIR] [source ...]  (no sources runs the default corpus; - names stdin)\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	corpusSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "corpus" {
			corpusSet = true
		}
	})

	paths := fs.Args()
	var tests []testRecord
	if len(paths) > 0 {
		// MF-2/D-MF-4: named files (or a directory) are ONE project for the
		// gate and the claims. Each file's laws and contract claims are still
		// reported per file, so single-file records and counts are unchanged.
		tests = append(tests, testProject(paths, stdin, *seed)...)
	}

	// No arguments means the default corpus. With named files, the corpus is
	// opt-in via --corpus so testing one scratch file does not run 45
	// unrelated fixtures.
	if len(paths) == 0 || corpusSet {
		if *corpus == "" {
			tests = append(tests, testRecord{
				Name:    "corpus",
				Kind:    testCorpus,
				Verdict: testFail,
				Reason:  "--corpus is empty; name a directory or omit the flag for the default",
			})
		} else {
			tests = append(tests, runCorpus(*corpus, *seed)...)
		}
	}

	if len(tests) == 0 {
		// A run that tested nothing must say so rather than print an empty
		// success (rule 10). This can happen when a named file has no claims
		// and the corpus is not selected.
		tests = append(tests, testRecord{
			Name:    "test",
			Kind:    testClaim,
			Verdict: testUnsampleable,
			Reason:  "no laws, contract claims, or corpus entries were selected",
		})
	}

	sum := testSummary{Seed: *seed, Tests: tests, Counts: countTests(tests)}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(sum); err != nil {
		fmt.Fprintf(stderr, "belay test: write summary: %v\n", err)
		return 1
	}
	if sum.Counts.Fail > 0 {
		return 1
	}
	return 0
}

// countTests tallies every verdict. It is a separate walk so the printed
// counts can never drift from the records.
func countTests(tests []testRecord) testCounts {
	c := testCounts{Total: len(tests)}
	for _, t := range tests {
		switch t.Verdict {
		case testPass:
			c.Pass++
		case testFail:
			c.Fail++
		case testSampled:
			c.Sampled++
		case testUnproven:
			c.Unproven++
		case testUnsampleable:
			c.Unsampleable++
		}
	}
	return c
}

// testProject parses a named source list (or directory) as ONE project, runs
// the SAME project gate as `belay check`/`belay run` (M30), and reports each
// file's check claims and sampled laws. A program the static gate rejects is a
// failing test record — not a green one produced by a weaker checker
// configuration — and a cross-file claim is visible because the files are one
// project, not N independent programs.
func testProject(paths []string, stdin io.Reader, seed int64) []testRecord {
	sources, err := readSources(paths, stdin)
	if err != nil {
		return []testRecord{{
			Name:    strings.Join(paths, " "),
			Kind:    testClaim,
			Verdict: testFail,
			Reason:  err.Error(),
		}}
	}
	if len(sources) == 0 {
		return nil
	}
	project := gateProject(sources, "demo", check.ProjectOptions{
		AuditAnchor: sources[0].Name,
	})
	var tests []testRecord
	for _, pf := range project.Files {
		tests = append(tests, testProjectFile(pf, seed)...)
	}
	if len(tests) == 0 {
		// A project with no law and no contract claim tested nothing. Say so
		// honestly (rule 10): a synthetic `pass` would hide an empty suite.
		name := sources[0].Name
		if len(sources) > 1 {
			name = "project"
		}
		tests = append(tests, testRecord{
			Name:    name,
			Kind:    testClaim,
			Verdict: testUnsampleable,
			Reason:  "no laws or contract claims were selected",
		})
	}
	return tests
}

// testProjectFile records one project file's check claims and samples every
// central law it declares. Empty files contribute no record; testProject owns
// the "tested nothing" record for the whole project.
func testProjectFile(pf *check.ProjectFile, seed int64) []testRecord {
	name := pf.Name

	var tests []testRecord
	if len(pf.Errors) > 0 {
		reason := "check: " + renderErrorCodes(pf.Errors)
		if pf.AST == nil && len(pf.Errors) == 1 {
			reason = "parse: " + pf.Errors[0].Msg
		}
		tests = append(tests, testRecord{
			Name:    name,
			Kind:    testClaim,
			Verdict: testFail,
			Reason:  reason,
		})
	}
	if pf.Result != nil {
		for _, c := range pf.Result.Claims {
			claimName := c.Function + " " + c.Claim
			if strings.HasPrefix(c.Function, "law ") {
				claimName = c.Claim
			}
			rec := testRecord{
				Name:   claimName,
				Kind:   testClaim,
				Reason: c.Reason,
			}
			switch c.Status {
			case check.ClaimProven:
				rec.Verdict = testPass
				rec.Reason = "proven by the z3-free prover"
			case check.ClaimViolated:
				rec.Verdict = testFail
			default:
				rec.Verdict = testUnproven
				if rec.Reason == "" {
					rec.Reason = "outside the z3-free fragment; `belay proof` is the enforcing gate"
				}
			}
			tests = append(tests, rec)
		}
	}

	if pf.AST != nil {
		for _, d := range pf.AST.Decls {
			law, ok := d.(*syntax.LawDecl)
			if !ok {
				continue
			}
			sample := interp.SampleLaw(law, seed, interp.DefaultLawSamples)
			rec := testRecord{
				Name:   law.Name,
				Kind:   testLaw,
				Reason: sample.Reason,
			}
			switch sample.Verdict {
			case interp.LawViolated:
				rec.Verdict = testFail
			case interp.LawSampled:
				// M30: passing samples are evidence, not proof. The verdict is
				// `sampled`, visibly distinct from `pass`, so a sampled-only law
				// never satisfies an all-pass CI bar.
				rec.Verdict = testSampled
			default:
				rec.Verdict = testUnsampleable
			}
			tests = append(tests, rec)
		}
	}

	return tests
}

// renderErrorCodes renders the codes of a diagnostic list compactly, preserving
// order and duplicates so a repeated failure is visible.
func renderErrorCodes(errs belayerr.List) string {
	codes := make([]string, len(errs))
	for i, e := range errs {
		codes[i] = string(e.Code)
	}
	return strings.Join(codes, ", ")
}

// runCorpus executes every fixture under dir with its sidecar expectation,
// walking subdirectories recursively (M30). A nested fixture is executed, not
// silently skipped: a missing sidecar or an orphaned sidecar at any depth is an
// explicit fail record (rule 10). Display names are relative to dir so nested
// entries stay unambiguous.
//
// MF-4: a directory fixture (one containing `src/`) is ONE project, not one
// fixture per contained source. Its door sidecars live at the directory root
// (`check.expect`, `run.expect`, ...), and its sources come from an explicit
// `sources` manifest when present, else from the immediately contained
// `src/*.belay` files in sorted order. The corpus never guesses a source
// closure; the manifest is the explicit list, and `src/` is the default one.
func runCorpus(dir string, seed int64) []testRecord {
	type fixture struct {
		path    string
		rel     string
		project bool
	}
	var fixtures []fixture
	sidecars := make(map[string]bool)
	walkErr := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == dir {
				return nil
			}
			rel, rerr := filepath.Rel(dir, path)
			if rerr != nil {
				rel = d.Name()
			}
			if isProjectFixture(path) {
				fixtures = append(fixtures, fixture{path: path, rel: rel, project: true})
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			rel = d.Name()
		}
		name := d.Name()
		switch {
		case strings.HasSuffix(name, ".belay.expect"):
			sidecars[rel] = true
		case strings.HasSuffix(name, ".belay"):
			fixtures = append(fixtures, fixture{path: path, rel: rel})
		}
		return nil
	})
	if walkErr != nil {
		return []testRecord{{
			Name:    "corpus " + dir,
			Kind:    testCorpus,
			Verdict: testFail,
			Reason:  "read corpus: " + walkErr.Error(),
		}}
	}
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].rel < fixtures[j].rel })

	var tests []testRecord
	seen := make(map[string]bool, len(fixtures))
	for _, f := range fixtures {
		if f.project {
			tests = append(tests, runCorpusProject(f.path, f.rel, seed, seen)...)
			continue
		}
		seen[f.rel+".expect"] = true
		tests = append(tests, runCorpusEntry(f.path, f.rel, seed))
	}

	// Orphaned sidecars would otherwise accumulate silently after a rename.
	orphans := make([]string, 0)
	for name := range sidecars {
		if !seen[name] {
			orphans = append(orphans, name)
		}
	}
	sort.Strings(orphans)
	for _, name := range orphans {
		tests = append(tests, testRecord{
			Name:    name,
			Kind:    testCorpus,
			Verdict: testFail,
			Reason:  "expectation has no matching .belay fixture",
		})
	}
	return tests
}

// isProjectFixture reports whether dir is a multi-file project fixture. The
// marker is a `src/` subdirectory: that is the p7_b4a layout (policy above,
// sources beneath), and it keeps a single-file fixture and a project
// unambiguous without a second naming convention.
func isProjectFixture(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "src"))
	return err == nil && info.IsDir()
}

// projectFixtureSources returns the source list for one project fixture. An
// explicit `sources` manifest at the fixture root wins: one relative path per
// line, blank lines and `#` comments ignored, sorted before use. Without a
// manifest the project is the immediately contained `src/*.belay` files,
// matching the door's directory-expansion rule (no recursion, no guessing).
func projectFixtureSources(root string) ([]string, error) {
	manifest := filepath.Join(root, "sources")
	data, err := os.ReadFile(manifest)
	if err == nil {
		var out []string
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			out = append(out, filepath.Join(root, filepath.FromSlash(line)))
		}
		sort.Strings(out)
		if len(out) == 0 {
			return nil, fmt.Errorf("%s lists no sources", manifest)
		}
		return out, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %v", manifest, err)
	}
	srcDir := filepath.Join(root, "src")
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %v", srcDir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".belay") {
			continue
		}
		out = append(out, filepath.Join(srcDir, e.Name()))
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("%s contains no .belay files", srcDir)
	}
	return out, nil
}

// runCorpusProject executes one project fixture: the whole source list is one
// project, and each root `*.expect` sidecar selects one door over it. Every
// root sidecar is marked in seen so the orphan check treats it as claimed; a
// project with no sidecar is an explicit fail, never a silent skip.
func runCorpusProject(root, rel string, seed int64, seen map[string]bool) []testRecord {
	entries, err := os.ReadDir(root)
	if err != nil {
		return []testRecord{{
			Name:    rel,
			Kind:    testCorpus,
			Verdict: testFail,
			Reason:  "read project fixture: " + err.Error(),
		}}
	}
	var sidecars []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".expect") {
			continue
		}
		sidecars = append(sidecars, e.Name())
	}
	sort.Strings(sidecars)

	sources, srcErr := projectFixtureSources(root)
	if len(sidecars) == 0 {
		return []testRecord{{
			Name:    rel,
			Kind:    testCorpus,
			Verdict: testFail,
			Reason:  "project fixture has no door sidecar (*.expect at the fixture root)",
		}}
	}
	var tests []testRecord
	if srcErr != nil {
		for _, name := range sidecars {
			seen[filepath.Join(rel, name)] = true
			tests = append(tests, testRecord{
				Name:    rel + "/" + name,
				Kind:    testCorpus,
				Verdict: testFail,
				Reason:  "project sources: " + srcErr.Error(),
			})
		}
		return tests
	}
	for _, name := range sidecars {
		seen[filepath.Join(rel, name)] = true
		tests = append(tests, runCorpusExpectation(
			filepath.Join(root, name), rel+"/"+name, sources, seed))
	}
	return tests
}

// runCorpusEntry reads one file fixture's sidecar and executes the chosen gate
// over that one source. name is the fixture's path relative to the corpus root
// (used in records and reasons); path is the filesystem path (used to read the
// fixture and sidecar).
func runCorpusEntry(path, name string, seed int64) testRecord {
	return runCorpusExpectation(path+".expect", name, []string{path}, seed)
}

// runCorpusExpectation reads one sidecar and executes its gate over the given
// source list. A single-file fixture passes one path; a project fixture passes
// its whole explicit source list. Both share one expectation and one
// determinism rule.
func runCorpusExpectation(sidecarPath, name string, sources []string, seed int64) testRecord {
	rec := testRecord{Name: name, Kind: testCorpus}
	data, err := os.ReadFile(sidecarPath)
	if err != nil {
		rec.Verdict = testFail
		rec.Reason = "missing expectation sidecar " + filepath.Base(sidecarPath)
		return rec
	}
	var exp corpusExpectation
	if err := json.Unmarshal(data, &exp); err != nil {
		rec.Verdict = testFail
		rec.Reason = "decode " + filepath.Base(sidecarPath) + ": " + err.Error()
		return rec
	}
	if exp.Expect == "" {
		rec.Verdict = testFail
		rec.Reason = filepath.Base(sidecarPath) + " has no `expect` value"
		return rec
	}

	args := expandTmpArgs(exp.Args)
	if exp.Tool == "run" {
		// A fixture owns its trace: resolve a relative --events path against the
		// sidecar's directory so the corpus is runnable from any CWD.
		args = resolveFixtureArgs(args, filepath.Dir(sidecarPath))
	}

	actual, code, out, errOut, ok := runCorpusTool(exp.Tool, sources, seed, exp.World, args)
	if !ok {
		rec.Verdict = testFail
		rec.Reason = "unknown tool in " + filepath.Base(sidecarPath) + ": " + strconv.Quote(exp.Tool) + " (want check, proof, or run)"
		return rec
	}

	// A run outcome must also be reproducible at the pinned seed. This is the
	// corpus's concurrency check: a task program that interleaves differently
	// on a second execution is a determinism bug, even if both runs exit 0.
	if exp.Tool == "run" {
		actual2, code2, out2, errOut2, _ := runCorpusTool(exp.Tool, sources, seed, exp.World, args)
		if actual2 != actual || code2 != code || out2 != out || errOut2 != errOut {
			rec.Verdict = testFail
			rec.Reason = fmt.Sprintf("non-deterministic at seed %d: first %s (exit %d), second %s (exit %d)",
				seed, actual, code, actual2, code2)
			return rec
		}
	}

	// A committed exact-stdout pin is the stronger claim: the first-run bytes
	// must equal the human-owned expectation, not merely repeat themselves.
	if exp.Stdout != "" && out != exp.Stdout {
		rec.Verdict = testFail
		rec.Reason = fmt.Sprintf("%s: stdout drifted from the committed expectation", exp.Tool)
		return rec
	}

	// A committed advisory-claims pin (I7 §9.2.3): every named claim row must
	// appear in the check summary, byte-exact. Advisory rows are green and
	// exit-neutral, so the verdict alone cannot carry them; the sidecar does.
	if len(exp.Claims) > 0 {
		missing := missingSummaryClaims(out, exp.Claims)
		if len(missing) > 0 {
			rec.Verdict = testFail
			rec.Reason = fmt.Sprintf("%s: advisory claim(s) drifted from the committed expectation: %s", exp.Tool, strings.Join(missing, "; "))
			return rec
		}
	}

	if exp.Expect == "ok" {
		if actual == "ok" {
			rec.Verdict = testPass
			rec.Reason = exp.Tool + " ok"
			return rec
		}
		rec.Verdict = testFail
		rec.Reason = fmt.Sprintf("%s: want ok, got %s (exit %d)", exp.Tool, actual, code)
		return rec
	}

	if actual == exp.Expect {
		rec.Verdict = testPass
		rec.Reason = fmt.Sprintf("%s: %s (exit %d)", exp.Tool, actual, code)
		return rec
	}
	rec.Verdict = testFail
	rec.Reason = fmt.Sprintf("%s: want %s, got %s (exit %d)", exp.Tool, exp.Expect, actual, code)
	return rec
}

// missingSummaryClaims parses a `check` door's stdout (one summary JSON line
// per file) and reports every expected claim text absent from it. The
// comparison is exact against `Function + " " + Claim`; a summary line that
// fails to decode counts every expected claim as missing (an unreadable
// summary can never satisfy the pin).
func missingSummaryClaims(checkStdout string, want []string) []string {
	have := make(map[string]bool)
	for _, line := range strings.Split(strings.TrimSpace(checkStdout), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var s summary
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			continue
		}
		for _, c := range s.Claims {
			have[c.Function+" "+c.Claim] = true
		}
	}
	missing := make([]string, 0, len(want))
	for _, w := range want {
		if !have[w] {
			missing = append(missing, strconv.Quote(w))
		}
	}
	return missing
}

// tmpPlaceholder is the corpus-runner's platform-honest path affordance: a
// sidecar arg containing it gets the OS temp dir substituted when the runner
// prepares the invocation (expandTmpArgs). See the corpusExpectation.Args doc
// and testdata/redteam/README.md.
const tmpPlaceholder = "{TMP}"

// expandTmpArgs expands the {TMP} placeholder in every sidecar arg to
// os.TempDir(). A fixture that needs a scratch file (a --db-path, a trace)
// pins "{TMP}/name.ext" and stays OS-neutral, while the path the gate sees is
// always absolute on the host: on Windows the substitution yields a
// drive-lettered path (filepath.IsAbs true), on POSIX `/tmp` resolves as
// before. The substitution happens in the runner, so no shell is involved.
func expandTmpArgs(args []string) []string {
	out := append([]string(nil), args...)
	for i, a := range out {
		out[i] = strings.ReplaceAll(a, tmpPlaceholder, os.TempDir())
	}
	return out
}

// resolveFixtureArgs rewrites a run entry's relative `--events` path so it is
// resolved against the fixture root rather than the process working directory.
// The trace is fixture-owned data (a project fixture keeps it beside `src/`), so
// the sidecar's directory is the only honest base. Absolute paths, and every
// other argument, are passed through unchanged.
func resolveFixtureArgs(args []string, root string) []string {
	out := append([]string(nil), args...)
	for i := 0; i < len(out); i++ {
		switch {
		case out[i] == "--events" && i+1 < len(out):
			out[i+1] = resolveFixturePath(root, out[i+1])
			i++
		case strings.HasPrefix(out[i], "--events="):
			out[i] = "--events=" + resolveFixturePath(root, strings.TrimPrefix(out[i], "--events="))
		}
	}
	return out
}

// resolveFixturePath joins a relative path to the fixture root. An absolute
// path or an empty value is returned verbatim.
func resolveFixturePath(root, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

// runCorpusTool runs one corpus entry's gate in-process, reusing the real
// subcommand implementations so `belay test` exercises the same wiring as a
// human invocation. ok is false only for an unknown tool name. world selects
// the capability world for `check` and `run`; an empty string keeps the CLI
// default (`demo`). `proof` has no world flag, so world is ignored there.
//
// TR-5: the tier is not re-declared here. Each door resolves it from the
// world's declared deployment (primary) with BELAY_DEPLOYMENT as a loud
// override, exactly as a direct invocation would, so `belay test` inherits one
// consistent tier/source across check, proof, and run.
func runCorpusTool(tool string, paths []string, seed int64, world string, extra []string) (actual string, code int, stdout, stderr string, ok bool) {
	var out, errOut strings.Builder
	withWorld := func(args []string) []string {
		if world == "" {
			return args
		}
		// Flags must precede the positional path: the flag package stops
		// parsing at the first non-flag argument.
		return append([]string{"--world", world}, args...)
	}
	switch tool {
	case "check":
		code = runCheck(withWorld(append([]string(nil), paths...)), strings.NewReader(""), &out, &errOut)
	case "proof":
		code = runProof(append([]string(nil), paths...), strings.NewReader(""), &out, &errOut)
	case "run":
		args := []string{"--seed", strconv.FormatInt(seed, 10)}
		args = append(args, extra...)
		args = append(args, paths...)
		code = runRun(withWorld(args), strings.NewReader(""), &out, &errOut)
	default:
		return "", 0, "", "", false
	}
	if code == 0 {
		return "ok", 0, out.String(), errOut.String(), true
	}
	actual = firstErrorCode(errOut.String())
	if actual == "" {
		actual = fmt.Sprintf("E_EXIT_%d", code)
	}
	return actual, code, out.String(), errOut.String(), true
}

// firstErrorCode extracts the first diagnostic code from a structured stderr
// stream. A diagnostic is one JSON object (runtime) or one JSON array (check);
// anything else falls back to the exit code so the outcome is never blank.
func firstErrorCode(stream string) string {
	text := strings.TrimSpace(stream)
	if text == "" {
		return ""
	}
	var one belayerr.Err
	if err := json.Unmarshal([]byte(text), &one); err == nil && one.Code != "" {
		return string(one.Code)
	}
	var list belayerr.List
	if err := json.Unmarshal([]byte(text), &list); err == nil && len(list) > 0 {
		return string(list[0].Code)
	}
	return ""
}
