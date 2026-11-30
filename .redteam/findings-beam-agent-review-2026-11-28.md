# Beam agent review — Belay repository (`b6bae57`)

**Date:** 2026-11-28  
**Reviewer:** Beam, via repository read, test baseline, README, audit findings, and owner interview context  
**Status:** Untracked review artifact for the lead architect. Not a code change. Not committed.

## 1. Review context

This review was based on reading the repository at commit `b6bae57`, running the basic build/test baseline, and inspecting the README, audit findings, policy files, and red-team material. I did not perform an independent full security audit or reproduce every finding in the HungerG audit.

Baseline observed:

- `go build ./...` succeeded.
- `go test ./...` passed across packages.
- `go run ./cmd/belay test` was reported as passing in the audit material.
- The repository contains substantial red-team corpus fixtures and findings.

## 2. What I found

### 2.1 Repository shape

Belay is a large, fast-moving Go compiler/runtime project for a security-first, agent-first language. It includes:

- hand-rolled lexer and recursive-descent parser;
- canonical formatter;
- structured JSON diagnostics;
- bidirectional body checker;
- proof gate using SMT-LIB2 and `z3`;
- tree-walking interpreter;
- deterministic scheduler;
- sandboxed foreign harness;
- C backend;
- taint tracking;
- capability interfaces and worlds;
- modules and visibility;
- generics;
- collections, Result, channels;
- scoped identity and production auth foreign.

The README is very long and milestone-oriented. The project has extensive documentation of design decisions, but also documentation drift.

### 2.2 Strongest observed qualities

- **Soundness culture:** the retraction ledger, explicit `PROVEN / VIOLATED / UNKNOWN`, `E_UNKNOWN`, and documented refinements. Green verdicts are not treated as sacred.
- **IDOR inexpressibility:** sealed `DbScope<S>`, `E_SCOPE`, and indistinguishable missing results for inaccessible rows.
- **Trust artifacts:** `.belay-policy` and `.belay-audit` resolve upward to the repository root; sibling/agent-writable copies are refused; foreigns can be pinned to declaration hashes and binary hashes.
- **Red-team discipline:** pinned commits, fixtures, sidecars, and explicit expected diagnostics.
- **Agent-oriented feedback:** typed holes, structured diagnostics, obligations lists, deterministic runs, canonical formatting.
- **Honest deferrals:** README sections distinguish real features from deferred work.
- **Proof self-hosting:** the SMT text emitter is written in Belay and differential-tested against the Go renderer.

### 2.3 Observed concerns

- **Known soundness defects are documented but appear open.** The HungerG audit reports:
  - C1: `DbScope` can escape through records, channels, and spawn.
  - H1: root-level policy/audit resolver boundary issue.
  - H2: `Validated<T>` can be minted through `Unknown`.
  - H3: `belay build` bypasses the shared project gate.
  - H4: impl-local `requires` can discharge guards callers never establish.
  - H5: `RequiresDischargeFor` depends on impl declaration order.
- **Broad surface:** the compiler is large and feature-rich, while the known defects affect the central security model.
- **Deployability gap:** routes are not yet a complete production HTTP execution story; the C backend refuses identity, foreigns, and channels; the gym has no general network capability.
- **C runtime memory model:** values are allocated with `malloc` and never freed because compiled programs are assumed short-lived. That is not a long-running server memory model.
- **Foreign harness overhead:** one process per foreign call is good for isolation but needs a production story for performance, rate limiting, session state, and resource exhaustion.
- **Documentation drift:** README and vault material sometimes contradict current milestones and dependency state.
- **No CI, license, or contribution surface** is checked in.
- **Checker monoliths:** `check/check.go` and `check/vc.go` are large.
- **Opaque contract vocabulary:** named predicates can look reassuring without the compiler proving their actual meaning.

## 3. Interview questions and responses

### 3.1 What do you find most interesting?

#### A. Security by omission

Belay is strongest when it makes dangerous omissions loud:

- missing identity on routes;
- missing capability interfaces;
- missing audit grants;
- missing world support;
- missing discharge of call obligations.

This is more interesting than a conventional permission system because it targets the failure mode where an agent forgets to add a check.

#### B. Authority as a type-level property

Capabilities, roles, scopes, worlds, and interface declarations move authority into signatures. That is a better design than ambient runtime permission because the security surface is visible in source.

Scoped identity is the clearest example. `DbScope<S>`, the rejection of unscoped row verbs, and anti-oracle missing results make IDOR structurally difficult rather than merely conventionally avoided.

#### C. Honesty about uncertainty

The `PROVEN / VIOLATED / UNKNOWN` model is a major strength. A security language that cannot distinguish “not proven” from “proven” is dangerous.

The soundness-retraction ledger is even more valuable. It records where Belay previously overclaimed and narrows the claim. That culture is rarer and more important than any individual feature.

#### D. Human provenance for trust

`.belay-policy` and `.belay-audit` treat dangerous operations as human-owned artifacts rather than command-line flags. The idea that an agent can select only among pre-authorized grants is the right direction.

#### E. Agent repair loop

Typed holes, structured diagnostics, did-you-mean candidates, obligations lists, deterministic execution, and canonical formatting form a machine-readable repair loop. This is a thoughtful interpretation of “agent-first.”

#### F. Prover-friendly language design

The decision to use one branch idiom (`when`), citation-only conditions, explicit dispatch, comprehensions instead of opaque higher-order functions, and no function values is strategically coherent. It sacrifices flexibility in order to preserve proof tractability.

### 3.2 What is not so good?

#### A. Green suite versus known defects

The most serious issue is not that tests fail. It is that the suite passes while documented soundness defects remain. For a security-first language, that gap is the central risk.

#### B. Feature breadth ahead of deployability

Belay can check more than it can run in a production-like environment. The owner’s stated goal is a trustworthy backend, not merely a trustworthy type system.

#### C. False confidence from plausible claims

Named predicates such as `lawful_student_data_access(p, id)` can look like security guarantees even when their meaning is opaque or weak. The compiler can prove the encoded claim, but not that the claim was the right one.

#### D. Complexity and adoption friction

The project is very large for its current stage. The README, grammar docs, and checker monoliths make onboarding difficult. There is also no visible CI, license, or contribution process.

#### E. Memory and runtime claims need qualification

“Memory safety without a borrow checker” should be qualified. The Go interpreter benefits from Go’s runtime. The generated C path deliberately leaks values and assumes short-lived execution. Long-running services need a different memory model.

#### F. Operational security is outside the current language boundary

Argon2id, HMAC sessions, CSRF, scoped databases, and audit logs are strong building blocks, but production security also depends on rate limiting, request parsing, deployment configuration, secrets handling, observability, revocation durability, and incident response. The language cannot make those concerns disappear.

### 3.3 What would you tell people about the language?

I would describe Belay as:

> A research language exploring how to make security intent explicit and machine-checkable for agent-written code. Its strongest contributions are its authority model, scoped identity, honest UNKNOWN verdicts, and human-owned trust artifacts. It is not yet a mature production backend platform.

I would encourage people to inspect:

1. the soundness-retraction ledger;
2. scoped identity examples;
3. red-team findings and reproductions;
4. the distinction between `check`, `run`, `test`, and `build`.

I would warn them:

> Belay reduces implementation risk but cannot decide whether the human stated the right security requirement. A proof is only a proof of the encoded property.

### 3.4 Would you recommend it to others?

#### Yes, for:

- studying security-oriented language design;
- prototyping agent/compiler interaction;
- exploring capability systems and typed authorization;
- small experiments with limited blast radius;
- learning from its red-team and retraction-ledger methodology.

#### No, not yet, for:

- production backends holding sensitive user data;
- authentication or authorization infrastructure;
- systems where security depends on Belay’s current guarantees;
- non-programmers building serious systems without experienced review;
- teams needing stable runtime, releases, and mature tooling.

The reason is that Belay’s core promise is security. For a security-first tool, known bypasses in the central model are more important than feature breadth.

### 3.5 What would it take for a strong recommendation?

I would want:

1. All current Critical/High audit findings closed, with permanent adversarial regressions.
2. One genuine production vertical slice: login, session, parameterized SQL, scoped reads, CSRF-protected writes, audit events, and a deployable artifact.
3. All command doors agreeing: `check`, `run`, `test`, and `build`, with critical unknowns blocking release rather than merely advisory.
4. Independent adversarial validation, including fuzzing and feature-composition tests.
5. A human-readable policy surface showing routes, public access, roles, scopes, capabilities, unresolved claims, and trusted foreigns.
6. Reproducible supply-chain evidence: CI, pinned toolchain and solver behavior, dependency review, releases, and artifact identity.
7. Real-world applications that expose problems fixtures do not.
8. A stable, narrow promise rather than continual expansion.

If those existed, I could say:

> The authority model is explicit, unresolved security claims block deployment, the executable artifact passed the same gate as the source, and the remaining trust assumptions are small and human-owned.

That would be a genuinely strong recommendation.

## 4. Additional strategic observations

### 4.1 The largest missing boundary is policy versus implementation

The compiler can verify that implementation satisfies a specification. It cannot prove that the specification still expresses the human’s intent.

If an agent can edit route modifiers, roles, scopes, capabilities, world declarations, `requires`, `ensures`, or opaque predicates, it may satisfy the checker by weakening the policy. The project needs a protected distinction between:

- human-owned policy;
- agent-owned implementation.

A good workflow would be:

1. human approves a small policy surface;
2. agent implements against it;
3. compiler verifies implementation against that policy;
4. policy changes produce a conspicuous plain-language diff requiring approval;
5. CI rejects implementation changes that weaken approved policy.

Without this, Belay verifies consistency, not legitimacy.

### 4.2 “Human-owned” needs enforcement, not only convention

`.belay-policy` and `.belay-audit` living above the source directory is useful, but file placement is not access control. If the coding agent can write to the repository root, it can edit the policy or audit file.

For the stated threat model, the project needs one of:

- policy files outside the agent’s writable workspace;
- signed policy artifacts;
- a separate approval service or protected branch;
- CI comparison against a human-controlled baseline;
- OS/container permissions preventing agent modification.

The comments saying an agent must not edit these files are instructions, not a mechanism.

### 4.3 The best product may hide the language

The owner’s desired experience is likely not learning Belay syntax. It is understanding whether the service matches what was requested, what permissions exist, and what remains uncertain.

Belay may work best as a policy-and-proof layer, with the language as an intermediate representation rather than the primary user interface. The non-programmer should review a security report, not the grammar.

### 4.4 Runtime lifetime assumptions need to evolve

The current execution model assumes bounded, short-lived programs. A production backend is a persistent service with concurrent requests, resource exhaustion, cancellation, timeouts, and memory pressure.

The C backend’s malloc-and-never-free model is acceptable for differential testing but not for a long-running service. The foreign harness’s per-call process model is excellent for isolation but needs a production story for performance and state.

### 4.5 Marketing should be narrower than the ambition

“Memory safety without a borrow checker” and “secure by construction” can sound stronger than the current guarantees. A more credible description is:

> Belay makes certain classes of authority, taint, and contract violations difficult to express, while keeping remaining host-runtime trust boundaries explicit.

Precise claims will build more trust than ambitious ones.

### 4.6 The adversarial corpus may become the real moat

Features can be copied. Accumulated attack knowledge is harder to reproduce:

- minimized hostile fixtures;
- content-anchored expectations;
- regressions for each discovered bypass;
- multiple review lineages;
- a record of retracted soundness claims.

This corpus could become Belay’s most valuable long-term asset. It should eventually be challenged by human security researchers, fuzzers, and real applications, not only additional model reviews.

### 4.7 Strategic positioning

I would position the first version as:

> A narrow policy-checking and code-generation system for authenticated, database-backed internal applications.

Not a general-purpose language. Not a framework. Not a replacement for Go, SQL, HTTP, or cryptography.

Its job would be to answer:

> Did the agent implement the application I approved, without silently gaining extra authority or weakening a security requirement?

If Belay can answer that convincingly for one real application, it has a strong product. It does not need to support every programming paradigm to do so.

## 5. Personal bottom line

If I were choosing tools today:

- For a serious production backend: I would still choose a mature host stack and conventional security review.
- For an internal experiment with limited blast radius: I would happily try Belay.
- For researching better ways to direct coding agents: Belay is genuinely worth following.
- For the owner’s long-term goal: the project is pointed at the right problem, but the protected policy boundary and one deployable vertical slice matter more than another language milestone.

The most important sentence I would want the project to live by is:

> The compiler should make it easy to prove that the implementation matches the human’s policy—and difficult for anyone, including the agent, to change that policy unnoticed.

## 6. Questions I would want answered if I were the owner

The README is already good at describing what Belay can do. What I would want is a small number of decision-grade answers, backed by demonstrations rather than assurances.

### 6.1 What exactly does a green result guarantee?

Not merely “it typechecks.” I would want a table like:

| Property | How it is checked | Where it is enforced | Known gaps |
|---|---|---|---|
| Missing authentication | Checker | Check/run | … |
| IDOR | Scoped types | Checker/runtime | … |
| SQL injection | Taint + validated SQL | Checker/SQL API | … |
| CSRF | Session/type state | Checker/runtime | … |
| Foreign trust | Audit hash | Harness | … |
| Resource exhaustion | Fuel/timeouts | Runtime | … |

I would want to know which rows are genuinely machine-proven, which are conventions, and which are still aspirations.

### 6.2 Can the agent weaken the policy while still producing a green result?

This is the question I would care about most.

I would ask:

- Can the agent edit route modifiers such as `public`?
- Can it widen a capability or world?
- Can it weaken `requires`/`ensures`?
- Can it rename an opaque predicate to something more reassuring?
- Can it edit `.belay-policy` or `.belay-audit`?
- What technically prevents those changes, rather than merely instructing the agent not to make them?

The answer I want is not “the agent knows it shouldn’t.” I want a protected policy boundary and a visible policy diff.

### 6.3 Can you show me one real application running outside the gym?

I would want one small but complete service:

- real HTTP endpoint;
- login and session;
- parameterized SQL;
- student reads only their own row;
- write requires CSRF;
- audit event recorded;
- one deployable artifact;
- attack demonstrations for IDOR, injection, missing auth, and CSRF.

If that cannot be demonstrated, I would treat Belay as a promising research project rather than a tool for my applications.

### 6.4 Do all the doors tell the same truth?

I would want `check`, `run`, `test`, and `build` to answer the same security questions.

Specifically:

- Can a program rejected by `check` still be built or run?
- Can an unresolved critical obligation be treated as success?
- Does the deployed binary correspond to the checked source?
- Are solver and compiler versions pinned?
- Can a policy change slip through CI?

A security tool with different answers at different stages is difficult for a non-expert to trust.

### 6.5 What remains outside Belay’s protection?

I would want an explicit list of things Belay does not solve:

- HTTP parsing;
- SQL driver correctness;
- cryptographic implementation;
- dependency vulnerabilities;
- deployment configuration;
- secrets management;
- rate limiting;
- backups;
- monitoring;
- incident response;
- whether the human stated the right requirement.

Knowing the boundary is more valuable than hearing “secure by construction.”

### 6.6 Can I understand the system without reading the implementation?

I would want one page that answers:

- What routes exist?
- Which are public?
- Which roles can access which resources?
- What can each capability do?
- Which foreign mechanisms are trusted?
- What remains unproven?
- What changed since the last approved version?

If I cannot understand that page, Belay has not yet solved the owner-experience problem.

### 6.7 What would make the agent’s work reviewable?

I would want the agent’s output separated into:

- implementation diff;
- policy diff;
- unresolved obligations;
- test/attack evidence;
- deployment artifact identity.

I should not have to inspect every generated branch. I should be able to review the small security-relevant surface.

### 6.8 What is the smallest useful version?

I would ask the lead architect to define the narrowest version that solves one real problem for me.

My guess is:

> One internal authenticated application, using one database, with a small fixed set of roles and operations, deployed by one command.

I would rather have that working trustworthy than fifty additional language features.

### 6.9 Why a new language instead of a policy layer over Go or another host?

I would want the trade-off explained plainly:

- What does Belay make possible that a conventional framework plus policy checks cannot?
- What extra complexity does the new language create?
- Could the same guarantee be delivered as a checked policy format that generates ordinary host code?
- Is the language itself necessary, or is the authority/proof model the valuable part?

This is a strategic question, not a criticism. The best product might eventually hide the language.

### 6.10 What evidence would change my mind?

I would ask for concrete acceptance criteria, such as:

- all current Critical/High findings closed;
- one real application deployed;
- independent security review;
- fuzzing and adversarial composition tests;
- no known way for an agent to silently widen authority;
- reproducible builds and CI;
- a plain-language security report I can understand.

That turns “do I trust this?” into an answerable question.

### 6.11 What would I want to know personally?

If I were in the owner’s position, I would also want to know:

- Am I building a language, a security product, or a better way to direct agents? Those are related but different goals.
- What is the project’s stopping rule? When is it narrow enough and stable enough to use?
- Who maintains this when the current burst of momentum ends?
- What happens after the first real vulnerability? Is there a responsible disclosure and patch process?
- Would I still want this if AI-generated code became cheaper and more reliable? If the answer is no, the durable value may be smaller than it appears.
- What can I safely tell other people about it today without overstating it?

### 6.12 The single question I would put at the top

> “Show me how Belay prevents an agent from making my application less secure while still passing every check.”

If the answer is convincing and demonstrable, Belay may be solving a genuinely important problem.

If the answer depends on trusting the agent not to edit the policy, trusting the agent to write honest claims, or trusting the owner to read thousands of lines of documentation, then the central promise is not finished yet.
