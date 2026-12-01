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
	Args []string `json:"args,omitempty"`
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
		fmt.Fprint(fs.Output(), "usage: belay test [--seed N] [--corpus DIR] [file ...]\n")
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
	for _, path := range paths {
		tests = append(tests, testOneFile(path, *seed)...)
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

// testOneFile parses one file, records its check claims, and samples every
// central law. It runs the SAME project gate as `belay check`/`belay run`
// (M30), so a program the static gate rejects is a failing test record — not a
// green one produced by a weaker checker configuration. A parse or check
// failure is an explicit failing record; the law samples still run when parsing
// succeeded, because each law is an independent test.
func testOneFile(path string, seed int64) []testRecord {
	src, err := os.ReadFile(path)
	if err != nil {
		return []testRecord{{
			Name:    path,
			Kind:    testClaim,
			Verdict: testFail,
			Reason:  "read: " + err.Error(),
		}}
	}
	name := path
	project := gateProject([]check.Source{{Name: name, Src: src}}, "demo", check.ProjectOptions{
		AuditAnchor: path,
	})
	pf := project.Files[0]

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

	if len(tests) == 0 {
		// A named file with no law and no contract claim tested nothing. Say so
		// honestly (rule 10): a synthetic `pass` would hide an empty or
		// accidentally filtered suite (Kimi wave-3 F4).
		tests = append(tests, testRecord{
			Name:    name,
			Kind:    testClaim,
			Verdict: testUnsampleable,
			Reason:  "no laws or contract claims were selected",
		})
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
func runCorpus(dir string, seed int64) []testRecord {
	type fixture struct {
		path string
		rel  string
	}
	var fixtures []fixture
	sidecars := make(map[string]bool)
	walkErr := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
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

// runCorpusEntry reads one fixture's sidecar and executes the chosen gate. name
// is the fixture's path relative to the corpus root (used in records and
// reasons); path is the filesystem path (used to read the fixture and sidecar).
func runCorpusEntry(path, name string, seed int64) testRecord {
	sidecarPath := path + ".expect"
	rec := testRecord{Name: name, Kind: testCorpus}
	data, err := os.ReadFile(sidecarPath)
	if err != nil {
		rec.Verdict = testFail
		rec.Reason = "missing expectation sidecar " + name + ".expect"
		return rec
	}
	var exp corpusExpectation
	if err := json.Unmarshal(data, &exp); err != nil {
		rec.Verdict = testFail
		rec.Reason = "decode " + name + ".expect: " + err.Error()
		return rec
	}
	if exp.Expect == "" {
		rec.Verdict = testFail
		rec.Reason = name + ".expect has no `expect` value"
		return rec
	}

	actual, code, out, errOut, ok := runCorpusTool(exp.Tool, path, seed, exp.World, exp.Args)
	if !ok {
		rec.Verdict = testFail
		rec.Reason = "unknown tool in " + name + ".expect: " + strconv.Quote(exp.Tool) + " (want check, proof, or run)"
		return rec
	}

	// A run outcome must also be reproducible at the pinned seed. This is the
	// corpus's concurrency check: a task program that interleaves differently
	// on a second execution is a determinism bug, even if both runs exit 0.
	if exp.Tool == "run" {
		actual2, code2, out2, errOut2, _ := runCorpusTool(exp.Tool, path, seed, exp.World, exp.Args)
		if actual2 != actual || code2 != code || out2 != out || errOut2 != errOut {
			rec.Verdict = testFail
			rec.Reason = fmt.Sprintf("non-deterministic at seed %d: first %s (exit %d), second %s (exit %d)",
				seed, actual, code, actual2, code2)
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
func runCorpusTool(tool, path string, seed int64, world string, extra []string) (actual string, code int, stdout, stderr string, ok bool) {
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
		code = runCheck(withWorld([]string{path}), strings.NewReader(""), &out, &errOut)
	case "proof":
		code = runProof([]string{path}, strings.NewReader(""), &out, &errOut)
	case "run":
		args := []string{"--seed", strconv.FormatInt(seed, 10)}
		args = append(args, extra...)
		args = append(args, path)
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
