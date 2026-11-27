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
// is an honest "the concrete sampler cannot stand in for this claim".
type testVerdict string

const (
	testPass         testVerdict = "pass"
	testFail         testVerdict = "fail"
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

// testCounts summarizes a run. Total counts every record.
type testCounts struct {
	Pass         int `json:"pass"`
	Fail         int `json:"fail"`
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
type corpusExpectation struct {
	Tool   string `json:"tool"`
	Expect string `json:"expect"`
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
		AuditDir: filepath.Dir(path),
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
				rec.Verdict = testPass
			default:
				rec.Verdict = testUnsampleable
			}
			tests = append(tests, rec)
		}
	}

	if len(tests) == 0 {
		tests = append(tests, testRecord{
			Name:    name,
			Kind:    testClaim,
			Verdict: testPass,
			Reason:  "no laws or contract claims",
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

// runCorpus executes every fixture in dir with its sidecar expectation. The
// fixture set and sidecars are both enumerated so a missing or orphaned
// expectation is a visible failure, not a silent skip.
func runCorpus(dir string, seed int64) []testRecord {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []testRecord{{
			Name:    "corpus " + dir,
			Kind:    testCorpus,
			Verdict: testFail,
			Reason:  "read corpus: " + err.Error(),
		}}
	}

	fixtures := make([]string, 0, len(entries))
	sidecars := make(map[string]bool)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".belay") {
			fixtures = append(fixtures, filepath.Join(dir, name))
		}
		if strings.HasSuffix(name, ".belay.expect") {
			sidecars[name] = true
		}
	}
	sort.Strings(fixtures)

	var tests []testRecord
	seen := make(map[string]bool, len(fixtures))
	for _, path := range fixtures {
		base := filepath.Base(path)
		seen[base+".expect"] = true
		tests = append(tests, runCorpusEntry(path, seed))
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

// runCorpusEntry reads one fixture's sidecar and executes the chosen gate.
func runCorpusEntry(path string, seed int64) testRecord {
	base := filepath.Base(path)
	sidecarPath := path + ".expect"
	rec := testRecord{Name: base, Kind: testCorpus}
	data, err := os.ReadFile(sidecarPath)
	if err != nil {
		rec.Verdict = testFail
		rec.Reason = "missing expectation sidecar " + base + ".expect"
		return rec
	}
	var exp corpusExpectation
	if err := json.Unmarshal(data, &exp); err != nil {
		rec.Verdict = testFail
		rec.Reason = "decode " + base + ".expect: " + err.Error()
		return rec
	}
	if exp.Expect == "" {
		rec.Verdict = testFail
		rec.Reason = base + ".expect has no `expect` value"
		return rec
	}

	actual, code, out, errOut, ok := runCorpusTool(exp.Tool, path, seed)
	if !ok {
		rec.Verdict = testFail
		rec.Reason = "unknown tool in " + base + ".expect: " + strconv.Quote(exp.Tool) + " (want check, proof, or run)"
		return rec
	}

	// A run outcome must also be reproducible at the pinned seed. This is the
	// corpus's concurrency check: a task program that interleaves differently
	// on a second execution is a determinism bug, even if both runs exit 0.
	if exp.Tool == "run" {
		actual2, code2, out2, errOut2, _ := runCorpusTool(exp.Tool, path, seed)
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
// human invocation. ok is false only for an unknown tool name.
func runCorpusTool(tool, path string, seed int64) (actual string, code int, stdout, stderr string, ok bool) {
	var out, errOut strings.Builder
	switch tool {
	case "check":
		code = runCheck([]string{path}, strings.NewReader(""), &out, &errOut)
	case "proof":
		code = runProof([]string{path}, strings.NewReader(""), &out, &errOut)
	case "run":
		code = runRun([]string{"--seed", strconv.FormatInt(seed, 10), path}, strings.NewReader(""), &out, &errOut)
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
