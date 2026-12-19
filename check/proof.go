package check

import (
	"fmt"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// ClaimResult is one claim's proof outcome. VC is retained so callers can
// snapshot the emitted SMT-LIB2 and inspect the translation.
type ClaimResult struct {
	File           string
	Function       string
	Kind           string
	Claim          string
	Callee         string // non-empty for Kind == "call"
	CrossFile      bool   // the callee is declared in another source file
	Line           int
	Col            int
	Verdict        Verdict
	Counterexample *Counterexample
	VC             *VC
	Skips          []Skip
}

// Err converts a non-proven result into a structured diagnostic. A proven
// claim returns nil.
func (r ClaimResult) Err() *belayerr.Err {
	var e *belayerr.Err
	switch r.Verdict.Kind {
	case VerdictViolated:
		var values []string
		if r.Counterexample != nil {
			for _, v := range r.Counterexample.Values {
				values = append(values, v.Name+" = "+v.Value)
			}
		}
		e = belayerr.Counterexample(r.Line, r.Col, r.Claim, values)
	case VerdictUnknown:
		// Law-conformance UNKNOWN is advisory (L3 stage B): the binding's
		// proven guarantees neither entail nor contradict the law claim. No
		// diagnostic — the row is the honest record, and a VIOLATED conformance
		// (a genuine contradiction) is what flows to exit 2 instead.
		if r.Kind == "conformance" {
			return nil
		}
		if r.VC != nil && r.VC.OpaqueCitation && r.VC.Unencodable == "" {
			e = belayerr.UnknownOpaque(r.Line, r.Col, r.Claim, r.reason())
		} else {
			e = belayerr.Unknown(r.Line, r.Col, r.Claim, r.reason())
		}
	default:
		return nil
	}
	if e != nil && r.CrossFile && r.File != "" && r.File != "<src>" && r.File != "<stdin>" {
		e.Hints = append(e.Hints, "call site is in "+r.File+"; the callee is declared in another file")
	}
	return e
}

// reason merges the verdict reason with every skipped construct.
func (r ClaimResult) reason() string {
	parts := []string{}
	if r.Verdict.Reason != "" {
		parts = append(parts, r.Verdict.Reason)
	}
	for _, s := range r.Skips {
		if s.Reason != "" {
			parts = append(parts, "skipped "+s.Claim+": "+s.Reason)
		}
	}
	return strings.Join(parts, "; ")
}

// LawReport is one central law's proof report. A law with no function subjects
// is vacuous only when its terms cannot stand alone: a fully translatable law
// is decided as a translation-level law (M12), which is different from being
// true by lack of subjects.
type LawReport struct {
	Name    string
	Line    int
	Col     int
	Vacuous bool
	Reason  string
	Targets []string
	Claims  []ClaimResult
}

// ProofOptions carries the reserved kernel plumbing. Verdict is the path to a
// kernel spec passed with --verdict; M3 records it but does not consume it.
type ProofOptions struct {
	Verdict string
	// Bitblast enables the bitblast-retry tier (M13): an UNKNOWN claim whose
	// recorded skips include a nonlinear or div/mod construct is re-encoded
	// over (_ BitVec 64) and handed to the solver again. `belay proof` sets
	// this by default; `belay check` and callers that want the fast gate leave
	// it false.
	Bitblast bool
}

// ProofResult is the outcome of proving one file.
type ProofResult struct {
	File       string
	Claims     []ClaimResult
	Laws       []LawReport
	Proven     int
	Violated   int
	Unknown    int
	Vacuous    int
	KernelSpec string
}

// TotalClaims is the number of function, call, and law claims considered.
func (r *ProofResult) TotalClaims() int {
	return len(r.Claims)
}

// appendLoopBoundClaims projects a summary's recorded loop-bound claims into
// the proof result (IT-2). The loop header's `at_most(N)` is a contract clause
// the checker derived, so it must reach the proof door: PROVEN when the z3-free
// prover decided it, UNKNOWN (with the honest reason) otherwise. There is no VC
// and no solver round-trip — the verdict is the check-time one, reused verbatim,
// so check and proof cannot disagree and no claim is ever synthesized as a pass.
func appendLoopBoundClaims(claims []ClaimResult, summary *Summary, file string) []ClaimResult {
	if summary == nil {
		return claims
	}
	for _, fn := range summary.Functions {
		for _, lb := range fn.LoopBounds {
			verdict := Verdict{Kind: VerdictUnknown, Reason: lb.Reason}
			if lb.Status == ClaimProven {
				verdict = Verdict{Kind: VerdictProven}
			}
			claims = append(claims, ClaimResult{
				File:     file,
				Function: fn.Name,
				Kind:     "ensures",
				Claim:    lb.Claim,
				Line:     lb.Line,
				Col:      lb.Col,
				Verdict:  verdict,
			})
		}
	}
	return claims
}

// Prove generates and discharges every verification condition in f:
//
//   - one claim per `ensures` line, with the function's requires as assumptions;
//   - one obligation per same-file call whose callee has requirements, with the
//     caller's arguments substituted into the callee's requires;
//   - one claim per central law, bound over every function whose parameter types
//     match the law's quantifiers.
//
// The M2 Summary (capabilities, effects, calls) is the seam consumed here: the
// call list comes from body checking, not from a second traversal.
func Prove(src []byte, f *syntax.File, solver Solver, opts ProofOptions) *ProofResult {
	res := &ProofResult{File: "<src>", KernelSpec: opts.Verdict}
	if solver == nil {
		solver = NewZ3(0)
	}
	summary := Check(src, f).Summary
	decls := collectDecls(src, f)
	fns := make([]*FnLike, 0, len(decls))
	callees := make(map[string]*FnLike)
	for _, d := range decls {
		if d.fn == nil {
			continue
		}
		fns = append(fns, d.fn)
		callees[d.fn.Name] = d.fn
	}
	auth := authorityFor(f.Decls, syntax.DeclSites(src))
	methods := func(call Call) *FnLike { return methodContracts(auth, call) }
	// The conformance seam (L3 stage B): every law-conformance VC recovers its
	// subject fn's result sort through the SAME full same-file callee table the
	// fn's own ensures VCs used, so a fn whose body is a call composes through
	// the chain exactly like a body in the base fragment. In one file every fn
	// shares the one table.
	fnCallees := make(map[*FnLike]map[string]*FnLike, len(fns))
	for _, fn := range fns {
		fnCallees[fn] = callees
	}

	// The bounded fixpoint over the declaration graph (L3). Every fn sees the
	// FULL same-file callee table — forward references included — and each fn
	// is re-evaluated whenever the accumulated proven table has grown since
	// its last evaluation. That is what makes proofs compose through the call
	// chain: `top`'s result VC may assume `mid`'s PROVEN guarantee, which
	// itself assumed `leaf`'s, so a forward-referencing chain converges to the
	// same composed verdict a declaration-order chain gets. Convergence needs
	// at most len(fns)+1 rounds (a reverse chain of depth k needs exactly
	// k+1); a cycle converges immediately with every member honestly UNKNOWN,
	// because a cycle member's own proof depends on itself and it never gains
	// a PROVEN entry.
	proven := make(map[*FnLike]map[string]bool)
	jobs := make([]fnProofJob, 0, len(fns))
	for _, d := range decls {
		if d.fn == nil {
			continue
		}
		fn, file := d.fn, res.File
		jobs = append(jobs, fnProofJob{
			fn:   fn,
			file: file,
			build: func() (*fnEnv, []*VC) {
				env := newFnEnv(fn)
				env.callees = callees
				env.provenEnsures = proven
				vcs := env.contractVCs()
				if fs, ok := summary.Function(fn.Name); ok {
					vcs = append(vcs, env.callVCs(fn.Body, fs.Calls, callees, methods)...)
				}
				return env, vcs
			},
		})
	}
	results := runProofFixpoint(jobs, proven, solver, opts.Bitblast)
	for i, claims := range results {
		if jobs[i].finalize != nil {
			claims = jobs[i].finalize(claims)
		}
		res.Claims = append(res.Claims, claims...)
	}

	for _, d := range decls {
		if d.law == nil {
			continue
		}
		report := proveLaw(res.File, d.law, d.site, fns, solver, opts.Bitblast, proven, fnCallees)
		res.Laws = append(res.Laws, report)
		if report.Vacuous {
			res.Vacuous++
			continue
		}
		for _, c := range report.Claims {
			res.Claims = append(res.Claims, c)
		}
	}

	// IT-2: the counted loop's derived `at_most` bound is a contract claim the
	// checker recorded on each function summary. Project it into the proof
	// result with its check-time verdict (PROVEN or UNKNOWN only).
	res.Claims = appendLoopBoundClaims(res.Claims, summary, res.File)

	for _, c := range res.Claims {
		switch c.Verdict.Kind {
		case VerdictProven:
			res.Proven++
		case VerdictViolated:
			res.Violated++
		case VerdictUnknown:
			// Law-conformance UNKNOWN is advisory (L3 stage B): the binding's
			// proven guarantees neither entail nor contradict the law claim,
			// which is a decision for a human, not a proof failure. It is
			// never counted as a proof verdict and Err() never surfaces it.
			if c.Kind == "conformance" {
				continue
			}
			res.Unknown++
		default:
			res.Unknown++
		}
	}
	return res
}

// fnProofJob is one function's proof work for the fixpoint. build produces the
// fn's VCs fresh at every evaluation round: each round may assume newly proven
// callees, so the encoding cannot be cached across rounds. finalize receives
// the converged claims and returns the ones that reach the result — it is the
// hook for callers with per-claim bookkeeping (the project's cross-file
// rows); nil means identity.
type fnProofJob struct {
	fn       *FnLike
	file     string
	build    func() (*fnEnv, []*VC)
	finalize func([]ClaimResult) []ClaimResult
}

// runProofFixpoint evaluates the jobs to a bounded fixpoint over the
// declaration graph and returns each job's converged claims.
//
// Every round re-evaluates only the jobs whose evaluation last happened
// before the accumulated proven table grew (a job with nothing new to assume
// would return the verdict it already has). Progress is the table's total
// entry count: recordProvenEnsures is monotone — it only adds entries — so
// count equality implies content equality. The fixpoint stops when a full
// round adds no new PROVEN entry, or at cap len(jobs)+1 rounds: a reverse
// chain of depth k (top → ... → leaf declared last) needs exactly k+1 rounds,
// so the cap is tight but sufficient. A cycle never adds a PROVEN entry (a
// member's proof depends on itself), so it converges in one round with every
// member honestly UNKNOWN.
//
// The shared proven table is the only channel between jobs: a caller's result
// VC assumes exactly the guarantees its same-file callees have PROVEN so far,
// through assumeCalleeEnsures. No verdict is ever guessed or synthesized.
func runProofFixpoint(jobs []fnProofJob, proven map[*FnLike]map[string]bool, solver Solver, allowBitblast bool) [][]ClaimResult {
	out := make([][]ClaimResult, len(jobs))
	// lastEval is the proven-table size at each job's most recent evaluation;
	// -1 marks a job that has not been evaluated yet.
	lastEval := make([]int, len(jobs))
	for i := range lastEval {
		lastEval[i] = -1
	}
	rounds := len(jobs) + 1
	for round := 0; round < rounds; round++ {
		before := provenTableSize(proven)
		for i := range jobs {
			if lastEval[i] == provenTableSize(proven) {
				// Nothing has been proven since this job's last evaluation;
				// re-running it would reproduce the same verdicts.
				continue
			}
			_, vcs := jobs[i].build()
			claims := make([]ClaimResult, 0, len(vcs))
			for _, vc := range vcs {
				vc.File = jobs[i].file
				claims = append(claims, evaluate(vc, solver, allowBitblast))
			}
			out[i] = claims
			recordProvenEnsures(proven, jobs[i].fn, claims)
			lastEval[i] = provenTableSize(proven)
		}
		if provenTableSize(proven) == before {
			// A full round with no new PROVEN entry: the fixpoint is reached.
			break
		}
	}
	return out
}

// provenTableSize is the total number of PROVEN ensures entries across the
// table. The table only ever grows (recordProvenEnsures is monotone), so
// count equality implies content equality; it is the fixpoint's progress
// measure.
func provenTableSize(proven map[*FnLike]map[string]bool) int {
	n := 0
	for _, set := range proven {
		n += len(set)
	}
	return n
}

// recordProvenEnsures records, under fn, every ensures claim this proof pass
// discharged PROVEN. The key text is byte-for-byte the one assumeCalleeEnsures
// looks up ("ensures " + the contract's canonical rendering): contractVCs
// already renders each ensures VC's Claim as `ensures <canonical>`, so the
// ClaimResult's own Claim text is the key.
//
// A claim that spans several paths is PROVEN only when EVERY path VC for it is
// PROVEN: a multi-path claim with one UNKNOWN path is not proven, so nothing is
// assumed at a call site. Claims of another kind (call obligations, loop
// bounds) are ignored — the table is only ever the callee's own guarantees.
func recordProvenEnsures(proven map[*FnLike]map[string]bool, fn *FnLike, claims []ClaimResult) {
	if fn == nil || len(claims) == 0 {
		return
	}
	type tally struct{ total, proven int }
	counts := make(map[string]*tally)
	for _, r := range claims {
		if r.Kind != "ensures" {
			continue
		}
		t := counts[r.Claim]
		if t == nil {
			t = &tally{}
			counts[r.Claim] = t
		}
		t.total++
		if r.Verdict.Kind == VerdictProven {
			t.proven++
		}
	}
	if len(counts) == 0 {
		return
	}
	set, ok := proven[fn]
	if !ok {
		set = make(map[string]bool, len(counts))
		proven[fn] = set
	}
	for claim, t := range counts {
		if t.proven == t.total {
			set[claim] = true
		}
	}
}

// ProveCalls is the `belay check` seam: it returns only same-file call
// requirement obligations. The checker surfaces definite violations; unknown
// obligations stay silent here and are reported by `belay proof`.
func ProveCalls(src []byte, f *syntax.File, summary *Summary, solver Solver) []ClaimResult {
	if summary == nil {
		summary = Check(src, f).Summary
	}
	if solver == nil {
		solver = NewZ3(0)
	}
	decls := collectDecls(src, f)
	callees := make(map[string]*FnLike)
	for _, d := range decls {
		if d.fn != nil {
			callees[d.fn.Name] = d.fn
		}
	}
	auth := authorityFor(f.Decls, syntax.DeclSites(src))
	methods := func(call Call) *FnLike { return methodContracts(auth, call) }
	var out []ClaimResult
	// callees is the full same-file declaration table: a forward reference
	// recovers its result sort exactly like a preceding declaration. No
	// fixpoint is needed here — env.provenEnsures stays nil, and
	// assumeCalleeEnsures no-ops on a nil table — because this seam returns
	// only requirement obligations, which do not assume callee guarantees.
	for _, d := range decls {
		if d.fn == nil {
			continue
		}
		fs, ok := summary.Function(d.fn.Name)
		if ok && len(fs.Calls) > 0 {
			env := newFnEnv(d.fn)
			env.callees = callees
			for _, vc := range env.callVCs(d.fn.Body, fs.Calls, callees, methods) {
				vc.File = "<src>"
				out = append(out, evaluate(vc, solver, false))
			}
		}
	}
	return out
}

// evaluate runs one VC and enforces the honesty rule a second time: a
// satisfiable model over opaque terms is never promoted to a counterexample.
//
// When allowBitblast is set and the Int-path verdict is UNKNOWN for a
// nonlinear/div/mod reason, the claim is retried against its bitblasted twin:
// PROVEN replaces the unknown, a sat model becomes VIOLATED with its int64
// counterexample, and a still-unknown result leaves the original UNKNOWN.
func evaluate(vc *VC, solver Solver, allowBitblast bool) ClaimResult {
	r := ClaimResult{
		File:     vc.File,
		Function: vc.Function,
		Kind:     vc.Kind,
		Claim:    vc.Claim,
		Callee:   vc.Callee,
		Line:     vc.Line,
		Col:      vc.Col,
		VC:       vc,
		Skips:    vc.Skips,
	}
	if vc.Unencodable == "" {
		r.Verdict, r.Counterexample = solver.Check(vc)
		if r.Verdict.Kind == VerdictViolated && vc.Opaque {
			r.Verdict = Verdict{Kind: VerdictUnknown, Reason: "claim uses opaque terms; a satisfiable model is not a counterexample"}
			r.Counterexample = nil
		}
	} else {
		r.Verdict = Verdict{Kind: VerdictUnknown, Reason: vc.Unencodable}
	}

	if allowBitblast && vc.bv != nil && r.Verdict.Kind == VerdictUnknown && needsBitblast(vc.Skips) {
		bv := vc.bv
		verdict, ce := solver.Check(bv)
		if verdict.Kind == VerdictViolated && bv.Opaque {
			verdict = Verdict{Kind: VerdictUnknown, Reason: "bitblasted claim uses opaque terms; a satisfiable model is not a counterexample"}
			ce = nil
		}
		switch verdict.Kind {
		case VerdictProven, VerdictViolated:
			r.Verdict = verdict
			r.Counterexample = ce
			r.VC = bv
			r.Skips = bv.Skips
		default:
			reason := r.Verdict.Reason
			if verdict.Reason != "" {
				if reason != "" {
					reason += "; bitblast: " + verdict.Reason
				} else {
					reason = "bitblast: " + verdict.Reason
				}
			}
			r.Verdict = Verdict{Kind: VerdictUnknown, Reason: reason}
		}
	}
	// Vacuity (the runloop precedent at runlooplaw.go, extended to every
	// solver-decided surface): a PROVEN verdict over a contradictory assumption
	// set proves nothing. z3 answers the negated-goal query because the
	// assumptions admit no model at all, so ANY goal — including an arbitrary
	// claim the function's contracts never supported — comes out "proven" with
	// exit 0. The pass-13 red-team finding (h1c/h1i at the law VC, h1b/h1e
	// through the conformance seam, and the fn-ensures pass that recorded the
	// vacuously-proven guarantees into the shared `proven` table) is this one
	// class at three surfaces, and one check here closes all of them: the
	// downgraded ensures verdict never reaches recordProvenEnsures (the
	// laundering source), the law row is never PROVEN, and the conformance
	// queries are decided over a satisfiable assumption set or not at all.
	//
	// The check is one extra solver query per PROVEN verdict, and only when the
	// VC carries assumptions (an empty assumption set is trivially
	// satisfiable): the probe asserts just the assumptions and asks
	// satisfiability. A VIOLATED verdict is never vacuous — its model satisfies
	// the assumptions — so it skips the probe. A probe that z3 cannot decide
	// (unknown, timeout, error) leaves the verdict alone: the honest downgrade
	// fires only on a demonstrated contradiction, never on an inconclusive
	// probe, so a legitimate proof is not lost to solver trouble.
	if r.Verdict.Kind == VerdictProven && r.VC != nil &&
		r.VC.Unencodable == "" && len(r.VC.Assumptions) > 0 {
		if !assumptionsSatisfiable(r.VC, solver) {
			r.Verdict = Verdict{Kind: VerdictUnknown, Reason: vacuityNote}
			r.Counterexample = nil
			return r
		}
	}
	// A PROVEN verdict over a claim that depends on side conditions (a nonzero
	// divisor, a no-overflow range fact) is honest only when those conditions
	// are ENTAILED by the surrounding assumptions. guardedGoal makes the claim
	// conditional (guards => goal), so the solver only proves it under the
	// guards; here we additionally require the guards to be universally true
	// for the claim's inputs. Otherwise the runtime could divide by zero or wrap
	// under a "proof" — the exact hole the red team found. A VIOLATED verdict
	// already carries a model that satisfies the guards, so it is a genuine
	// counterexample and is left alone. (The vacuity check above already
	// returned when the assumption set is contradictory; guards are trivially
	// entailed by contradictory assumptions, so it must run first.)
	if r.VC != nil && len(r.VC.Guards) > 0 && r.Verdict.Kind != VerdictViolated {
		if ok, reason := guardsEntailed(r.VC, solver); !ok {
			r.Verdict = Verdict{Kind: VerdictUnknown, Reason: reason}
			r.Counterexample = nil
		}
	}
	return r
}

// vacuityNote is the honest-downgrade reason shared by every solver-decided
// surface that can discharge a PROVEN verdict over contradictory assumptions.
// It is the check-package sibling of the runloop precedent's wording
// (runlooplaw.go, "the invariant's assumption set is contradictory; the
// obligation is not vacuously proven"), generalized past the invariant to the
// law VC, the conformance pair, and the fn-ensures pass.
const vacuityNote = "the assumption set is contradictory; the obligation is not vacuously proven"

// assumptionsSatisfiable reports whether vc's assumption set alone admits a
// model. The probe re-uses the VC's own declarations and assertions but strips
// the goal: SMTRows asserts only the assumptions when Goal is empty, so one
// solver round-trip decides satisfiability. Opaque is set so a satisfiable
// probe never extracts a model — the answer's shape is all that matters.
//
// Only an `unsat` probe verdict counts (evaluate downgrades on it); a probe
// that the solver cannot decide leaves the surrounding verdict untouched, so
// the downgrade fires on a demonstrated contradiction and never on solver
// trouble.
func assumptionsSatisfiable(vc *VC, solver Solver) bool {
	probe := &VC{
		Decls:       vc.Decls,
		Assumptions: vc.Assumptions,
		uSort:       vc.uSort,
		Opaque:      true,
	}
	verdict, _ := solver.Check(probe)
	return verdict.Kind != VerdictProven
}

// guardsEntailed reports whether every guard of vc is implied by the VC's
// assumptions. It asks the solver once about the conjunction of guards under
// the same declarations and assumptions; unsat means entailed. A model that
// violates a guard is not needed: the point is only whether the guard holds
// for ALL inputs the assumptions admit, so an opaque satisfiable model still
// means "not entailed".
func guardsEntailed(vc *VC, solver Solver) (bool, string) {
	conj := vc.Guards[0]
	if len(vc.Guards) > 1 {
		conj = "(and " + strings.Join(vc.Guards, " ") + ")"
	}
	gvc := &VC{
		Decls:       vc.Decls,
		Assumptions: vc.Assumptions,
		Goal:        conj,
		uSort:       vc.uSort,
		Opaque:      true,
	}
	verdict, _ := solver.Check(gvc)
	if verdict.Kind == VerdictProven {
		return true, ""
	}
	return false, "claim is conditional on a guard that the assumptions do not establish " +
		"(" + conj + "); the runtime check/wrap may violate it, so the verdict is unknown"
}

// needsBitblast reports whether a claim's recorded skips name a construct the
// bitblast tier can recover: nonlinear multiplication, division/remainder, or
// the divisible_by condition.
func needsBitblast(skips []Skip) bool {
	for _, s := range skips {
		reason := s.Reason
		if strings.Contains(reason, "nonlinear multiplication") ||
			strings.Contains(reason, "division requires the bitblast tier") ||
			strings.Contains(reason, "divisible_by") {
			return true
		}
	}
	return false
}

// proveLaw binds one law over its target functions and discharges each claim.
//
// The M12 vacuous rule: a law whose quantifiers match no function is still
// VACUOUS when its terms depend on opaque constructs (the M3 meaning: true by
// lack of subjects, not proven). But if every claim translates fully with the
// quantifiers as fresh constants — no unencodable construct and no opaque term —
// the law is a translation-level law: it is decided directly, without a
// function binding. That is how `len(a ++ b) == len(a) + len(b)` is PROVEN by
// the len-concat rewrite (the structural lemma needs no subject and no search).
//
// fnCallees maps each bound fn to the full declaration table of the file the fn
// is declared in — the same table the fn's own ensures VCs populated
// fnEnv.callees with. The conformance pass reads it so a subject fn whose body
// is a direct call recovers its result sort exactly as it did when its own
// contract was proven (L3: composition through the call chain, forward
// references included); a nil entry falls back to the L1 opaque behavior.
func proveLaw(file string, law *syntax.LawDecl, site syntax.DeclSite, fns []*FnLike, solver Solver, allowBitblast bool, proven map[*FnLike]map[string]bool, fnCallees map[*FnLike]map[string]*FnLike) LawReport {
	report := LawReport{Name: law.Name, Line: site.Line, Col: site.Col}
	targets, reason := lawTargets(fns, law)
	if len(targets) == 0 {
		if vcs := translationLevelVCs(file, law, site, allowBitblast); vcs != nil {
			report.Targets = []string{"<translation>"}
			for _, vc := range vcs {
				report.Claims = append(report.Claims, evaluate(vc, solver, allowBitblast))
			}
			return report
		}
		report.Vacuous = true
		report.Reason = reason
		return report
	}
	for _, target := range targets {
		if target.fn != nil {
			report.Targets = append(report.Targets, target.fn.Name)
		} else {
			report.Targets = append(report.Targets, "<program>")
		}
		for _, claim := range law.Claims {
			vc := lawVC(file, law, site, target, claim, modeInt)
			if allowBitblast {
				vc.bv = lawVC(file, law, site, target, claim, modeBV)
			}
			report.Claims = append(report.Claims, evaluate(vc, solver, allowBitblast))
		}
		// Law-conformance (L3 stage B): a binding whose fn carries contracts
		// demands the per-binding conformance check — the fn's PROVEN ensures
		// must entail the law claim, and must never entail its negation. The
		// fn's contracts, not its body, are the vocabulary under test.
		if target.fn != nil {
			report.Claims = append(report.Claims, conformanceClaims(file, law, site, target, proven, fnCallees[target.fn], solver, allowBitblast)...)
		}
	}
	return report
}

// translationLevelVCs builds a law's claims with each quantifier bound to a
// fresh constant and no function subjects. It returns nil when any claim is
// unencodable or depends on opaque terms, which keeps the M3 vacuous rule for
// laws whose subjects are absent and whose terms cannot stand alone.
func translationLevelVCs(file string, law *syntax.LawDecl, site syntax.DeclSite, allowBitblast bool) []*VC {
	if len(law.For) == 0 {
		// A quantifier-free law is already a single program-scoped target.
		return nil
	}
	var out []*VC
	for _, claim := range law.Claims {
		vc := lawVC(file, law, site, lawTarget{}, claim, modeInt)
		if vc.Unencodable != "" || vc.Opaque {
			// The Int path cannot stand alone. With the bitblast tier on, a
			// nonlinear claim becomes a translation-level target when its
			// BV64 twin is fully encodable.
			if !allowBitblast {
				return nil
			}
			bv := lawVC(file, law, site, lawTarget{}, claim, modeBV)
			if bv.Unencodable != "" || bv.Opaque {
				return nil
			}
			vc.bv = bv
		}
		out = append(out, vc)
	}
	return out
}

// lawBindingCandidates collects the file's fn-like declarations in source
// order, in the same shape `lawTargets` matches against. The check-side
// binding advisory (L2) uses it because a law may bind functions declared
// after it, which the in-order walk has not seen yet.
func lawBindingCandidates(src []byte, f *syntax.File) []*FnLike {
	decls := collectDecls(src, f)
	fns := make([]*FnLike, 0, len(decls))
	for _, d := range decls {
		if d.fn != nil {
			fns = append(fns, d.fn)
		}
	}
	return fns
}

// lawTarget is one function the law quantifies over, plus the mapping from each
// quantifier name to the parameter that instantiates it.
type lawTarget struct {
	fn       *FnLike
	bindings map[string]string // quantifier name -> parameter name
}

// lawTargets applies the M3 heuristic: a law binds over functions whose
// parameter types match every quantified type. A law with no quantifiers is a
// single program-scoped claim. A law with quantifiers but no matching function
// is a candidate for the M12 translation-level rule (proveLaw): PROVEN when
// every claim translates fully, VACUOUS otherwise.
func lawTargets(fns []*FnLike, law *syntax.LawDecl) ([]lawTarget, string) {
	if len(law.For) == 0 {
		return []lawTarget{{}}, ""
	}
	var targets []lawTarget
	for _, fn := range fns {
		used := make(map[string]bool)
		bindings := make(map[string]string)
		ok := true
		for _, q := range law.For {
			found := ""
			for _, p := range fn.Params {
				if used[p.Name] {
					continue
				}
				if typeMatches(q.Type, p.Type) {
					found = p.Name
					break
				}
			}
			if found == "" {
				ok = false
				break
			}
			used[found] = true
			bindings[q.Name] = found
		}
		if ok {
			targets = append(targets, lawTarget{fn: fn, bindings: bindings})
		}
	}
	if len(targets) > 0 {
		return targets, ""
	}
	types := make([]string, len(law.For))
	for i, q := range law.For {
		types[i] = "`" + q.Type.String() + "`"
	}
	return nil, "no function parameter matches " + strings.Join(types, ", ")
}

// lawVC builds one verification condition for a law claim instantiated at a
// target function, or at a translation-level target (target.fn == nil), where
// each quantifier becomes a fresh constant. The function's requires are
// assumptions when there is a function; the law claim is the goal.
//
// Honesty (law-conformance arc L1): the VC's subject is the LAW, never the
// function the law was bound to. `lawTargets` only guesses a binding by
// parameter types and `lawVC` never reads the bound function's body, so a row
// naming `bigger` claimed a conformance no prover ran. The bound function is
// named in LawReport.Targets, where it is data, not a proof subject.
func lawVC(file string, law *syntax.LawDecl, site syntax.DeclSite, target lawTarget, claim syntax.Expr, mode smtMode) *VC {
	c := newVCContextMode(mode)
	bindings := make(map[string]term)
	var assumptions []string
	if target.fn != nil {
		for _, p := range target.fn.Params {
			c.declareConst(p.Name, p.Name, sortOfType(p.Type))
		}
		for qname, pname := range target.bindings {
			if t, ok := c.symbols[pname]; ok {
				bindings[qname] = t
				c.renameDisplay(t.smt, qname)
			}
		}
		for _, ct := range target.fn.Contracts {
			if ct.Kind != syntax.ContractRequires {
				continue
			}
			t, ok, reason := c.translateVerb(ct.Verb, c.lookup)
			if !ok {
				c.incomplete = true
				c.skip("requires "+ct.Canonical(), reason)
				continue
			}
			assumptions = append(assumptions, t.smt)
		}
	} else {
		// Translation-level target (M12): each quantifier is a fresh constant
		// of its declared sort. There is no function and no requires block, so
		// the claim stands or falls on its terms alone.
		for _, q := range law.For {
			t := c.declareConst(q.Name, q.Name, sortOfType(q.Type))
			bindings[q.Name] = t
		}
	}
	vc := &VC{
		File:     file,
		Function: "law " + law.Name,
		Kind:     "law",
		Claim:    law.Name + ": " + renderExpr(claim),
		Line:     site.Line,
		Col:      site.Col,
		Bitblast: mode == modeBV,
	}
	lookup := func(name string) (term, bool) {
		if t, ok := bindings[name]; ok {
			return t, true
		}
		return c.lookup(name)
	}
	goal, ok, reason := c.translateClaim(claim, lookup)
	if !ok {
		vc.Unencodable = "law claim is outside the M3 decidable fragment: " + reason
		c.skip(vc.Claim, reason)
		vc.Skips = c.skips
		return vc
	}
	assumptions = append(assumptions, c.lenAxioms...)
	vc.Decls = c.decls
	vc.Assumptions = assumptions
	vc.Goal, vc.Guards = c.guardedGoal(goal.smt, assumptions)
	vc.Opaque = c.usesOpaque(assumptions, vc.Goal)
	vc.OpaqueCitation = c.opaqueCitation
	vc.uSort = c.uSort
	vc.Display = c.display
	vc.Skips = c.skips
	return vc
}

// conformanceVC builds the law-conformance verification condition for one law
// claim instantiated at one bound function (arc L3 stage B). It mirrors
// lawVC's encoding — one context off the lawTarget bindings, quantifier names
// displayed as the parameters that instantiate them — with two differences
// forced by the subject change:
//
//   - the subject is the FUNCTION: `result` is declared at the fn's result
//     sort (declResultSort, the same table the fn's own ensures VCs use), so
//     the fn's guarantees encode against the constants they were proven over;
//     the fn's file's FULL callee table is threaded in via callees, so a body
//     that is a direct call recovers its sort through the same sort-recovery
//     path the fn's own contract proof used — forward references included,
//     with the seen-set in callResultSort still guarding cycles;
//   - the assumptions are ONLY the fn's ensures claims already discharged
//     PROVEN in this proof pass (the `proven` table, keyed "ensures " +
//     canonical), each passed through the same guaranteeInstantiable /
//     translate gates assumeCalleeEnsures applies at a call site. Unproven
//     guarantees are never assumed: an over-claim must not buy a conformance
//     proof, so a fn whose contracts are unproven gets an honest UNKNOWN row.
//
// The claim is the goal. The caller runs the two-query entailment pair off
// this one context: query 1 is the returned VC as-is (the runner negates the
// goal itself, so UNSAT there means assumptions ⊨ claim) and the second
// return is query 2's VC, the explicit flip — the negated claim re-wrapped
// through `guardedGoal` so the negation carries the guards in the direction
// the negation needs (nil when the claim did not translate). Query 2 UNSAT
// means assumptions ⊨ the guarded negation, a genuine contradiction.
func conformanceVC(file string, law *syntax.LawDecl, site syntax.DeclSite, target lawTarget, claim syntax.Expr, mode smtMode, provenEnsures map[string]bool, callees map[string]*FnLike) (*VC, *VC) {
	c := newVCContextMode(mode)
	fn := target.fn
	bindings := make(map[string]term)
	var assumptions []string
	for _, p := range fn.Params {
		c.declareConst(p.Name, p.Name, sortOfType(p.Type))
	}
	for qname, pname := range target.bindings {
		if t, ok := c.symbols[pname]; ok {
			bindings[qname] = t
			c.renameDisplay(t.smt, qname)
		}
	}
	// The fn's result constant, at the sort its own ensures VCs used. The
	// fnEnv carries the fn's file's full callee table so declResultSort walks
	// the body through the same call-result recovery the contract proof ran:
	// a body that is a direct call (`fn mid ... { leaf(x) }`) resolves to the
	// callee's sort instead of leaving `result` opaque. Without it the
	// guarantee and the law claim both encode `result` as an opaque U constant
	// and the entailment is undecided even in declaration order.
	env := newFnEnv(fn)
	env.callees = callees
	if s := env.declResultSort(fn, nil); s != sortOpaque {
		c.declareConst("result", "result", s)
	}
	lookup := func(name string) (term, bool) {
		if t, ok := bindings[name]; ok {
			return t, true
		}
		return c.lookup(name)
	}
	for _, ct := range fn.Contracts {
		if ct.Kind != syntax.ContractEnsures {
			continue
		}
		key := "ensures " + ct.Canonical()
		if !provenEnsures[key] {
			continue
		}
		if bad, ok := guaranteeInstantiable(ct, fn.Params); !ok {
			c.skip("assumed "+key, "guarantee cites `"+bad+
				"`, which is neither a function parameter nor `result`; it is not instantiated at the binding")
			continue
		}
		var t term
		var ok bool
		var reason string
		if ct.Claim != nil {
			t, ok, reason = c.translateClaim(ct.Claim, lookup)
		} else {
			t, ok, reason = c.translateVerb(ct.Verb, lookup)
		}
		if !ok {
			c.incomplete = true
			c.skip("assumed "+key, "guarantee is outside the M3 decidable fragment: "+reason)
			continue
		}
		assumptions = append(assumptions, t.smt)
	}
	vc := &VC{
		File:     file,
		Function: fn.Name,
		Kind:     "conformance",
		Claim:    "conformance checked for: " + fn.Name + ": " + renderExpr(claim),
		Line:     site.Line,
		Col:      site.Col,
		Bitblast: mode == modeBV,
	}
	goal, ok, reason := c.translateClaim(claim, lookup)
	if !ok {
		vc.Unencodable = "law claim is outside the M3 decidable fragment: " + reason
		c.skip(vc.Claim, reason)
		vc.Skips = c.skips
		return vc, nil
	}
	assumptions = append(assumptions, c.lenAxioms...)
	vc.Decls = c.decls
	vc.Assumptions = assumptions
	vc.Goal, vc.Guards = c.guardedGoal(goal.smt, assumptions)
	vc.Opaque = c.usesOpaque(assumptions, vc.Goal)
	vc.OpaqueCitation = c.opaqueCitation
	vc.uSort = c.uSort
	vc.Display = c.display
	vc.Skips = c.skips
	// Query 2: the negated claim re-wrapped through guardedGoal — the H2
	// guard asymmetry (findings-security-pass13-lawfixpoint.md). The old
	// negation copied query 1's VC and swapped only the Goal, leaving the
	// ORIGINAL goal's Guards on the copy: guards wrapped around
	// `(guard => claim)` were then applied to an unguarded `(not claim)`,
	// so evaluate's guard-entailment gate decided query 2 against guards
	// guarding the wrong direction — a genuine contradiction fused into a
	// reason-less UNKNOWN, and a wrap artifact (a model outside the guard's
	// range) could read as an honest refutation. Re-running guardedGoal on
	// the negated goal applies the guard-entailment logic symmetrically:
	// PROVEN there means the guarantees entail the guarded negation — every
	// in-range input violates the claim — which is the only shape a hard
	// VIOLATED row may take, and an unentailed guard downgrades to UNKNOWN
	// with the guard's reason instead of either mask.
	neg := *vc
	neg.bv = nil // the twin's goal is the unflipped claim; re-encoding it would answer the wrong query
	neg.Goal, neg.Guards = c.guardedGoal("(not "+goal.smt+")", assumptions)
	return vc, &neg
}

// conformanceClaims discharges the law-conformance obligations for one bound
// function: one row per law claim, decided by the two-query entailment pair
// off a single encoding.
//
//   - query 1 UNSAT (assumptions ⊨ claim): the fn's proven guarantees entail
//     the law claim — conformance PROVEN.
//   - query 2 UNSAT (assumptions ⊨ the guarded negation): the guarantees
//     entail the claim's negation under the claim's own side conditions — a
//     genuine contradiction, conformance VIOLATED (a hard error). The
//     negation is re-wrapped through guardedGoal, so the guard-entailment
//     gate applies symmetrically: a contradiction that only holds outside
//     the guard's range downgrades to UNKNOWN with the guard's reason, never
//     to a wrap-artifact hard error.
//   - both satisfiable: the guarantees neither entail nor contradict the law
//     claim — UNKNOWN, and advisory: it is never counted as a proof verdict
//     and never becomes a diagnostic.
//
// callees is the subject fn's file's FULL declaration table (fileCallees),
// threaded through to conformanceVC's result-sort recovery; a nil table
// degrades honestly — a call-bodied fn's result stays opaque and the row
// stays UNKNOWN — but never weakens a proven row.
//
// A binding with no `ensures` contracts at all is suppressed: L2's
// vocabulary-only advisory already covers it, and a fn whose contracts are
// merely unproven keeps its row (empty assumptions decide nothing) so the two
// cases stay distinguishable.
func conformanceClaims(file string, law *syntax.LawDecl, site syntax.DeclSite, target lawTarget, proven map[*FnLike]map[string]bool, callees map[string]*FnLike, solver Solver, allowBitblast bool) []ClaimResult {
	fn := target.fn
	hasEnsures := false
	for _, ct := range fn.Contracts {
		if ct.Kind == syntax.ContractEnsures {
			hasEnsures = true
			break
		}
	}
	if !hasEnsures {
		return nil
	}
	var out []ClaimResult
	for _, claim := range law.Claims {
		vc, neg := conformanceVC(file, law, site, target, claim, modeInt, proven[fn], callees)
		r := evaluate(vc, solver, allowBitblast)
		if r.Verdict.Kind != VerdictProven && neg != nil {
			// Query 2: the negated claim, guarded in the negation's own
			// direction by conformanceVC. A sat model of query 1 is only
			// "not entailed" — it is never a counterexample of anything,
			// so a query-1 VIOLATED verdict is re-decided below exactly
			// like any other non-proven outcome.
			r2 := evaluate(neg, solver, allowBitblast)
			switch {
			case r2.Verdict.Kind == VerdictProven:
				r.Verdict = Verdict{Kind: VerdictViolated, Reason: "the function's proven guarantees entail the negation of the law claim: the contract contradicts the law it is bound by"}
				r.Counterexample = nil // query 2's model, if any, satisfies the claim — it refutes nothing
			default:
				// Keep a specific downgrade's reason in front of the canned
				// wording. When the binding's assumption set is
				// contradictory, both queries are undecided for the same
				// reason (the vacuity note); when a guard is not entailed by
				// the guarantees alone, the guard-honesty gate's reason says
				// so — the H2 asymmetry. Either way the advisory row must
				// name the class of unknown, not bury a guard asymmetry
				// under a generic "undecided" that reads as a plain
				// non-entailment.
				reason := "conformance undecided: the function's proven guarantees neither entail the law claim nor contradict it under the binding's assumptions"
				switch {
				case r.Verdict.Reason != "":
					reason = r.Verdict.Reason + "; " + reason
				case r2.Verdict.Reason != "":
					reason = r2.Verdict.Reason + "; " + reason
				}
				r.Verdict = Verdict{Kind: VerdictUnknown, Reason: reason}
			}
		}
		out = append(out, r)
	}
	return out
}

// renameDisplay changes the printed name of an SMT constant.
func (c *vcContext) renameDisplay(smt, name string) {
	for i := range c.display {
		if c.display[i].SMT == smt {
			c.display[i].Name = name
			return
		}
	}
}

// declInfo pairs one declaration with its keyword position and, for functions,
// the position-bearing body used by call-site obligations. M4's project pass
// also reads the name and form of every decl to build the shared symbol table.
type declInfo struct {
	site      syntax.DeclSite
	kind      string
	name      string
	fn        *FnLike
	law       *syntax.LawDecl
	foreign   *syntax.ForeignDecl
	verb      *syntax.VerbDecl
	scope     *syntax.ScopeDecl
	impl      *syntax.ImplDecl
	implSites []syntax.ImplMethodSite
}

// collectDecls walks declarations in source order, aligning them with
// DeclSites and BlockSites. Bodies are re-parsed at their real absolute
// positions so call-site diagnostics carry file coordinates.
func collectDecls(src []byte, f *syntax.File) []declInfo {
	if f == nil {
		return nil
	}
	sites := syntax.DeclSites(src)
	blocks := syntax.BlockSites(src)
	implSites := syntax.ImplMethodSites(src, f)
	di, bi, ii := 0, 0, 0
	out := make([]declInfo, 0, len(f.Decls))
	for _, d := range f.Decls {
		var site syntax.DeclSite
		if di < len(sites) {
			site = sites[di]
		}
		di++
		info := declInfo{site: site}
		switch x := d.(type) {
		case *syntax.FnDecl:
			info.kind = "fn"
			info.name = x.Name
			info.fn = &FnLike{
				Name:       x.Name,
				Kind:       "fn",
				TypeParams: x.TypeParams,
				Params:     x.Params,
				Contracts:  x.Contracts,
				Body:       takeBody(&bi, blocks),
				Line:       site.Line,
				Col:        site.Col,
			}
		case *syntax.RouteDecl:
			name := syntax.EffectiveRouteName(x)
			info.kind = "route"
			info.name = name
			info.fn = &FnLike{
				Name:      name,
				Kind:      "route",
				Params:    x.Params,
				Contracts: x.Contracts,
				Body:      takeBody(&bi, blocks),
				Line:      site.Line,
				Col:       site.Col,
			}
		case *syntax.ForeignDecl:
			info.kind = "foreign"
			info.name = x.Name
			info.foreign = x
		case *syntax.VerbDecl:
			info.kind = "verb"
			info.name = x.Name
			info.verb = x
		case *syntax.RoleDecl:
			// M36a: a role is a nominal declaration in the shared namespace.
			// A role and a scope may share a name (two declarations of one
			// concept); two roles or two scopes may not.
			info.kind = "role"
			info.name = x.Name
		case *syntax.ScopeDecl:
			info.kind = "scope"
			info.name = x.Name
			info.scope = x
		case *syntax.TypeDecl:
			info.kind = "type"
			info.name = x.Name
		case *syntax.EnumDecl:
			info.kind = "enum"
			info.name = x.Name
		case *syntax.LawDecl:
			info.kind = "law"
			info.name = x.Name
			info.law = x
		case *syntax.InterfaceDecl:
			info.kind = "interface"
			info.name = x.Name
		case *syntax.CapabilityDecl:
			info.kind = "capability"
			info.name = x.Name
		case *syntax.ImplDecl:
			info.kind = "impl"
			info.impl = x
			if ii < len(implSites) {
				info.implSites = implSites[ii]
			}
			ii++
		case *syntax.RunloopDecl:
			// IT5-1b: a runloop is a top-level name in the shared namespace, so
			// the collision machinery must see it. Its arms block is a
			// declaration body BlockSites already skips: consume no statement
			// body here or the next fn/route body would pair with the wrong
			// block.
			info.kind = "runloop"
			info.name = x.Name
		case *syntax.WorldDecl:
			info.kind = "world"
			info.name = x.Name
		}
		out = append(out, info)
	}
	return out
}

// takeBody parses the next captured block at its absolute position.
func takeBody(i *int, blocks []syntax.BlockSite) *syntax.Body {
	if *i >= len(blocks) {
		return nil
	}
	bs := blocks[*i]
	(*i)++
	body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
	if err != nil {
		return nil
	}
	return body
}

// RenderClaim renders a claim result for the human-readable proof line.
func RenderClaim(r ClaimResult) string {
	where := r.Function
	if where == "" {
		where = "program"
	}
	return fmt.Sprintf("%-9s %s %s %s", r.Verdict.Kind.String(), where, r.Kind, r.Claim)
}

// ProveImplLaws discharges the compound interface laws of each impl (M20)
// against the Base authority table. It is the stable entry point for callers
// that prove the shipped Base implementations (Ordered for Int/String); a
// project proves its own impls through ProveImplLawsWithAuth, which resolves
// against the project-wide table.
func ProveImplLaws(solver Solver, opts ProofOptions, impls []*syntax.ImplDecl) []ClaimResult {
	return ProveImplLawsWithAuth(solver, opts, newAuthorityTable(), impls)
}

// ProveImplLawsWithAuth discharges the compound interface laws of each impl
// (M20) against a supplied authority table (M26).
//
// An interface law such as Ordered's `!less(a, a)` is a statement about the
// method PREDICATE, not about its result value. To prove it for a concrete
// implementor, the impl method's body is inlined as the definition of the
// predicate: `impl Ordered for Int` has `less(a, b) { a < b }`, so the law
// becomes `!(a < a)` over Int, which is linear arithmetic and PROVEN.
//
// The authority table must be the PROJECT table for a user interface: before
// M26 this function built `newAuthorityTable()` (Base only), so
// `auth.Method(impl.Interface, ...)` returned !ok for a project-declared
// interface and the impl's law was skipped entirely (S2). The contracts come
// from MethodContracts, the union over the composed set, so a law declared by
// any interface in the closure is discharged.
//
// Honesty boundary: a law whose inlined body leaves the Int fragment (String's
// byte-order `<`, for example) is reported UNKNOWN, not assumed. Byte-order
// axioms are future work; the runtime parity test covers the semantics.
func ProveImplLawsWithAuth(solver Solver, opts ProofOptions, auth *AuthorityTable, impls []*syntax.ImplDecl) []ClaimResult {
	if solver == nil {
		solver = NewZ3(0)
	}
	if auth == nil {
		auth = newAuthorityTable()
	}
	var out []ClaimResult
	for _, impl := range impls {
		if impl == nil {
			continue
		}
		for i := range impl.Methods {
			m := &impl.Methods[i]
			contracts := auth.MethodContracts(impl.Interface, m.Name)
			if len(contracts) == 0 {
				continue
			}
			body := implMethodBody(m)
			if body == nil || !body.HasResult {
				continue
			}
			bodyExpr, ok := bodyToClaim(body.Result)
			if !ok {
				continue
			}
			for _, ct := range contracts {
				if ct.Claim == nil {
					continue
				}
				closed, ok := inlineMethodCalls(ct.Claim, m.Name, bodyExpr, m.Params)
				if !ok {
					continue
				}
				vc := implLawVC(impl, m, closed, modeInt)
				if opts.Bitblast {
					vc.bv = implLawVC(impl, m, closed, modeBV)
				}
				out = append(out, evaluate(vc, solver, opts.Bitblast))
			}
		}
	}
	return out
}

// implMethodBody returns the parsed body of an impl method. A project impl
// carries a parsed body; a Base impl carries canonical source text and is
// re-parsed at a neutral position (Base has no source coordinates).
func implMethodBody(m *syntax.ImplMethod) *syntax.Body {
	if m == nil {
		return nil
	}
	if m.BodyParsed != nil {
		return m.BodyParsed
	}
	if m.Body == "" {
		return nil
	}
	body, err := syntax.ParseBody(m.Body, 1, 1)
	if err != nil {
		return nil
	}
	return body
}

// declareClaimVars declares a constant for every free bare name in a claim that
// the context does not already bind, using sort for each. It is how an
// interface law's extra quantified variables (c in transitivity) become fresh
// constants of the self type.
func declareClaimVars(e syntax.Expr, c *vcContext, sort sortKind) {
	switch x := e.(type) {
	case *syntax.NameExpr:
		if _, ok := c.symbols[x.Name]; !ok {
			c.declareConst(x.Name, x.Name, sort)
		}
	case *syntax.CallExpr:
		for _, a := range x.Args {
			declareClaimVars(a, c, sort)
		}
	case *syntax.BinaryExpr:
		declareClaimVars(x.Left, c, sort)
		declareClaimVars(x.Right, c, sort)
	case *syntax.NotExpr:
		declareClaimVars(x.Operand, c, sort)
	case *syntax.NegExpr:
		declareClaimVars(x.Operand, c, sort)
	}
}

// bodyToClaim converts a body expression into the claim grammar when the body
// uses only the shared fragment (symbols, literals, operators). A method call
// or another body-only form is not convertible, and the law is left unproven.
func bodyToClaim(e syntax.BodyExpr) (syntax.Expr, bool) {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return bodyToClaim(x.Inner)
	case *syntax.SymExpr:
		return &syntax.NameExpr{Name: x.Name}, true
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return &syntax.LitExpr{Kind: syntax.LitString, Text: x.Text}, true
		}
		return &syntax.LitExpr{Kind: syntax.LitInt, Text: x.Text}, true
	case *syntax.UnaryExpr:
		operand, ok := bodyToClaim(x.Operand)
		if !ok || x.Op != "-" {
			return nil, false
		}
		return &syntax.NegExpr{Operand: operand}, true
	case *syntax.BinExpr:
		left, lok := bodyToClaim(x.Left)
		right, rok := bodyToClaim(x.Right)
		if !lok || !rok {
			return nil, false
		}
		return &syntax.BinaryExpr{Op: x.Op, Left: left, Right: right}, true
	case *syntax.CallBodyExpr:
		// M26: a method predicate body may be a Base condition verb call
		// (`fn ok(x: Int) -> Bool { is_positive(x) }`). A bare-symbol callee
		// converts to a claim call so the inlined interface law is decidable;
		// any other callee shape stays outside the fragment.
		callee, ok := x.Callee.(*syntax.SymExpr)
		if !ok {
			return nil, false
		}
		args := make([]syntax.Expr, len(x.Args))
		for i, a := range x.Args {
			in, ok := bodyToClaim(a)
			if !ok {
				return nil, false
			}
			args[i] = in
		}
		return &syntax.CallExpr{Callee: callee.Name, Args: args}, true
	}
	return nil, false
}

// inlineMethodCalls rewrites every call to method inside the claim to the
// method body, substituting the method's parameters with the call's arguments.
func inlineMethodCalls(claim syntax.Expr, method string, body syntax.Expr, params []syntax.Param) (syntax.Expr, bool) {
	switch x := claim.(type) {
	case *syntax.CallExpr:
		if x.Callee == method {
			if len(x.Args) != len(params) {
				return nil, false
			}
			sub := make(map[string]syntax.Expr, len(params))
			for i, p := range params {
				sub[p.Name] = x.Args[i]
			}
			return substClaim(body, sub), true
		}
		args := make([]syntax.Expr, len(x.Args))
		for i, a := range x.Args {
			in, ok := inlineMethodCalls(a, method, body, params)
			if !ok {
				return nil, false
			}
			args[i] = in
		}
		return &syntax.CallExpr{Callee: x.Callee, Args: args}, true
	case *syntax.BinaryExpr:
		left, lok := inlineMethodCalls(x.Left, method, body, params)
		right, rok := inlineMethodCalls(x.Right, method, body, params)
		if !lok || !rok {
			return nil, false
		}
		return &syntax.BinaryExpr{Op: x.Op, Left: left, Right: right}, true
	case *syntax.NotExpr:
		operand, ok := inlineMethodCalls(x.Operand, method, body, params)
		if !ok {
			return nil, false
		}
		return &syntax.NotExpr{Operand: operand}, true
	case *syntax.NegExpr:
		operand, ok := inlineMethodCalls(x.Operand, method, body, params)
		if !ok {
			return nil, false
		}
		return &syntax.NegExpr{Operand: operand}, true
	}
	return claim, true
}

// substClaim replaces bare names with expressions, copying the tree.
func substClaim(e syntax.Expr, sub map[string]syntax.Expr) syntax.Expr {
	switch x := e.(type) {
	case *syntax.NameExpr:
		if v, ok := sub[x.Name]; ok {
			return v
		}
		return x
	case *syntax.LitExpr:
		return x
	case *syntax.CallExpr:
		args := make([]syntax.Expr, len(x.Args))
		for i, a := range x.Args {
			args[i] = substClaim(a, sub)
		}
		return &syntax.CallExpr{Callee: x.Callee, Args: args}
	case *syntax.BinaryExpr:
		return &syntax.BinaryExpr{Op: x.Op, Left: substClaim(x.Left, sub), Right: substClaim(x.Right, sub)}
	case *syntax.NotExpr:
		return &syntax.NotExpr{Operand: substClaim(x.Operand, sub)}
	case *syntax.NegExpr:
		return &syntax.NegExpr{Operand: substClaim(x.Operand, sub)}
	}
	return e
}

// implLawVC builds the verification condition for one inlined interface law:
// the impl method's parameters are fresh constants, and the law is the goal.
func implLawVC(impl *syntax.ImplDecl, m *syntax.ImplMethod, claim syntax.Expr, mode smtMode) *VC {
	c := newVCContextMode(mode)
	for _, p := range m.Params {
		c.declareConst(p.Name, p.Name, sortOfType(p.Type))
	}
	// An interface law may quantify over more values than the method has
	// parameters (transitivity uses a, b, c while `less` takes two). Those
	// free names are values of the SELF type, so declare each at the method's
	// first parameter sort. For Int that makes the transitive law linear
	// arithmetic; for String it stays an opaque U value and is honestly
	// unencodable.
	if len(m.Params) > 0 {
		declareClaimVars(claim, c, sortOfType(m.Params[0].Type))
	}
	vc := &VC{
		Function: "impl " + impl.Interface + " for " + impl.For + "." + m.Name,
		Kind:     "impl",
		Claim:    "ensures " + syntax.RenderClaim(claim),
		Bitblast: mode == modeBV,
	}
	goal, ok, reason := c.translateClaim(claim, c.lookup)
	if !ok {
		vc.Unencodable = "interface law is outside the M3 decidable fragment for " + impl.For + ": " + reason
		vc.Opaque = true
		c.skip(vc.Claim, reason)
		vc.Skips = c.skips
		return vc
	}
	c.assumptions = nil
	vc.Decls = c.decls
	vc.Assumptions = append([]string(nil), c.lenAxioms...)
	vc.Goal, vc.Guards = c.guardedGoal(goal.smt, vc.Assumptions)
	vc.Opaque = c.usesOpaque(vc.Assumptions, vc.Goal)
	vc.OpaqueCitation = c.opaqueCitation
	vc.uSort = c.uSort
	vc.Display = c.display
	vc.Skips = c.skips
	return vc
}
