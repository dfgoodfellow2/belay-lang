# The multi-file arc — one construct, three consumers

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-12-01. No repository change; no code has been generated from this note. Nothing under `Personal/belay` was modified during recon — read-only at `4ee406b`. The arc opens with this note: the lead and user ratify §4 and §6 before any batch starts.

**Status:** DRAFT — NOT APPROVED (design note, 2026-12-01).
**Repo:** `~/Projects/Personal/belay` @ `4ee406b` ("the `*_by` aggregate family"), read-only recon; this pass wrote only under `.redteam/`.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — the M19 landing block at **1215**, the implicit legacy boundary at **1218**, the type-reference limitation at **1220**, the runtime boundary at **1221**, the `Call.Target` proof-plumbing fix at **1224**, and the 2026-12-01 positions at **1766–1770**.
**Inputs (read-only):** `docs/GRAMMAR.md` (M19 at 1134; rules 1–10 at 1149–1205); `check/project.go` (`Project` 95–137; `ProjectFunction` 139; `ResolvedCall` 184; `registerModules` 534; `validateExposes` 602; `moduleContext` 622; `implicitModuleName` 648; `moduleItems` 660; `checkNames` 747; `indexFunctions` 913; `resolveCalls` 951; `resolveCallTarget` 1005); `interp/program.go` (`Program` 80–100; `LoadInWorld` 122; the qualifier hook 134–146; `IsSelfQualifier` 274); `interp/interp.go` (unknown symbol 1306); `backend/emit.go` (`Emit` 43; `Instantiation` 64; `EmitWithInstantiations` 77; the one-file `interp.Load` at 79); `backend/cc.go` (41); `cmd/belay/{run.go:220, build.go:39, serve.go:207, test.go:147,230, gate.go:25, main.go:370,647}`; `check/check.go` (instantiations 24; implicit module 62–171; spawn deferral 2899–2910); `check/modules_test.go`, `syntax/module_test.go`.
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** record the multi-file decision — the three layers, the removal of the legacy implicit module, what crosses at runtime, the doors, cross-file spawn, the C backend, the pins, the ten ratified decisions, the costs, the batches, and the sequencing. **Not in scope:** implementing the arc, touching the repo, designing packs, scheduling anything past MF-4, or amending the type system.

---

## 0. The frame — the project has no artifact

M19 gave the checker a project. It gave the runtime nothing. The asymmetry is visible in the code: `check.Project` holds the module table, the one shared dictionary, provenance, and the resolved call graph (`check/project.go:95–137`), while the interpreter builds its own `interp.Program` from exactly one `*syntax.File` (`interp/program.go:117–160`) and the C emitter calls that same one-file loader before it lowers anything (`backend/emit.go:79`). Two halves of one program model were built in two places, and only one of them knows the program is more than a file.

MF names the missing artifact. A **construct** is the neutral resolved program: every declaration from every file, the module table, exposure, qualified-call resolution, provenance, bodies, routes, foreigns, types, and worlds — decided once, deterministically, before either a verdict or an execution exists. Three layers consume it:

| Layer | Input | Owns | Does not own |
|---|---|---|---|
| **CONSTRUCT** (new, shared) | N sources | parsing, the module table, exposure, qualified-call resolution, provenance, declarations/bodies/routes/foreigns/types/worlds, collision refusal | claims, summaries, `LoopBounds`, execution |
| **CHECK** (existing) | the construct | summaries, claims, `LoopBounds`, instantiations, obligations, every diagnostic that judges the program | resolution; it must not re-resolve |
| **RUN / BUILD / SERVE** (existing engines) | the construct | interpretation, C emission, listeners | resolution, visibility, a second module table |

The invariant is structural: **"the runtime sees what the checker sees" is true by construction sharing, not by a promise kept in two code paths.** There is one resolution of `users.balance_of`; the checker proves against it, the interpreter calls it, the emitter emits it, the server dispatches it. No engine re-derives which file owns a name.

Why this does not collapse the differential. Belay's differential is two independent **semantic** implementations over one program: the checker/prover reasons statically, the interpreter executes, the C backend emits and the native binary executes. MF shares the **pre-semantic** artifact — which declarations exist, what a qualifier names, which file owns a name — and leaves the semantic judgments independent. What disappears is accidental divergence (the runtime failing to see a declaration the checker saw); what remains, and gets stronger, is semantic divergence detection (execution disagreeing with a claim). The two engines are now compared on the *same resolved program* instead of on two one-file approximations of it. That is why layer 2 survives: the construct carries no verdict.

One sentence: **resolve N files once; judge them twice; execute them independently.**

---

## 1. The pulled record — what the discovery found

The discovery's load-bearing findings are recorded here in its own terms. Where a finding quotes the grammar, the quote is verbatim and the citation is exact.

### 1.1 M19's rules, as written

`docs/GRAMMAR.md` opens the section at 1134. The ten rules are the contract MF must consume or replace; the quotes below are the normative sentences.

| Rule | Text (verbatim) | Consequence for MF |
|---|---|---|
| **1. Header shape** (1149) | "The module header is the first declaration in a file … `module users exposing (balance_of, Account)`. The expose list keeps **authored order**; growth appends." | The construct records authored expose order; determinism never reorders the list, only the file set. |
| **2. File is the namespace** (1156) | "`users.belay` must declare `module users`; a mismatch is `E_PARSE` with the rename hint. … Duplicate `module NAME` across two files is `E_COLLISION`." | Construct refuses a mismatch and a duplicate; the filename check survives the legacy removal for real files. |
| **3. Imports and qualification** (1160) | "A cross-module reference must be qualified … An unqualified reference between two **explicit** modules is `E_PRIVATE` (`balance_of` is declared in module `users`) with the qualified spelling as the repair." | Qualified resolution moves into the construct; the repair string is produced once. |
| **4. Two-state visibility** (1168) | "Exposure is enforced **cross-module only**: inside its own module every declaration is reachable, qualified or not — so a module may self-qualify a private call." | The construct's resolution must allow a self-qualified private call; the runtime inherits it. |
| **5. Monotone exposure** (1175) | "Appending a name to the expose list is free and makes it newly citable; removing one narrows visibility and is a reviewed expose-list diff. The compiler records the list but does not gate the narrowing." | Exposure is recorded, never inferred from use; no gate is introduced. |
| **6. Non-exposable kinds** (1179) | "Only `fn`, `type`, and `enum` names may appear in an expose list. Routes … foreigns … laws … verbs … worlds … interfaces and capabilities … Exposing one is `E_UNMATCHED_WORD`." | The construct enforces the kind rule once; every engine inherits it. |
| **7. The implicit legacy boundary** (1185) | "A file with no module header is an implicit module named by its basename that **exposes everything**. … This is the M1–M19 back-compat boundary. … The explicit header is the idiom; implicit is legacy." | **Removed by this arc** (§3.5); the rule is deleted, not projected. |
| **8. One dictionary** (1191) | "Modules add visibility and provenance, not a second declaration dictionary: the project keeps one shared top-level name table, so a duplicate item name across modules remains `E_COLLISION`." | The construct has one dictionary; provenance is metadata, not a second scope. |
| **9. Type-reference limitation** (1195) | "Qualified type and enum construction … is supported and exposure-checked, but an unqualified cross-module **type reference** in a signature or `let` annotation remains allowed in M19 … The intentional narrowing is deferred." | The construct's type table is project-global, so no engine can enforce more than the checker. |
| **10. Runtime boundary** (1201) | "The interpreter and C backend run one file, so they resolve a **self-qualified** call or construction against that file's own declarations; true cross-file runtime resolution is out of scope (there is no multi-file runtime)." | The rule this arc rewrites; the boundary is the gap, not a design constraint. |

### 1.2 The runtime gap is broader than qualifiers

The discovery found that M19 is check-only in more places than the rule-10 sentence admits. At `4ee406b` the interpreter builds its whole `Program` from one file's declarations — `Fns`, `Foreigns`, `Types`, `Bodies`, `Capabilities/Kinds/Methods`, `FSRoots`, `Routes` (`interp/program.go:117–160`) — so every cross-file shape fails, not just the qualified call.

| What a green two-file project may contain | What the runtime does |
|---|---|
| A qualified cross-file call, `users.balance_of(...)` | Fails `E_UNMATCHED_WORD` "unknown symbol" (`interp/interp.go:1306`). The qualified hook holds only the file's own module name and self-import aliases (`interp/program.go:134–146`); `IsSelfQualifier` is explicitly "the runtime's one-file view of M19 qualification" (`:274`). |
| An unqualified cross-file call (the legacy path) | Fails too. The legacy path is **checker-only**: a project that checks green because both files are listed has no runtime path at all, because the callee is not in the one file's `Fns`. This is the sharpest form of the gap: accepted and unrunnable. |
| A cross-file type or enum construction | Fails. `buildTypeInfo(f.Decls)` sees one file's types (`interp/program.go:124`). |
| A `foreign` declared in another file | Missing from `p.Foreigns`; the map is filled from the one file's declarations (`interp/program.go:209–210`). |
| A project-declared world, interface, or capability in another file | Missing. `buildWorldTables(f.Decls, world)` reads one file (`interp/program.go:128`). |
| A route declared in another file | Missing from the dispatch table; routes are appended from one file's declarations (`interp/program.go:174–195`). |

And the record has **zero committed runtime tests for M19**. At recon, 15 of the 212 `.belay` files under `testdata/` carry a `module` header, and none is a runtime multi-file test; `cmd/belay`, `interp`, and `backend` test sources declare no module at all. The self-qualified run/build claim — "self-qualified calls run in interp/C" — is manual verification, not a pinned test. `check/modules_test.go` and `syntax/module_test.go` test the checker and the parser only.

### 1.3 The exact refusals

The five doors do not merely lack a feature; three of them refuse the input shape outright, one already accepts it (`check`), and the fifth silently does something else.

```text
cmd/belay/run.go:220     belay run: expected at most one file
cmd/belay/build.go:39    belay build: expected at most one file
cmd/belay/serve.go:207   belay serve: expected at most one file
```

**MF-2 removal record (2026-12-01).** These three refusals were deleted when
the doors took the explicit sorted source list (D-MF-4). The exact strings
`belay run: expected at most one file`, `belay build: expected at most one
file`, and `belay serve: expected at most one file` no longer exist in the
repository; the doors now accept `belay check|run|build|serve|test [flags]
<source>...`, where a `<source>` is a `.belay` file or a directory that expands
to its immediately contained `*.belay` files, sorted.

`belay test` is different and worse for a project: it loops over the paths and calls `testOneFile` for each, and `testOneFile` constructs its own one-source project (`cmd/belay/test.go:147`, `:230`). N named files are therefore N independent programs, not one project — a test run can never see a cross-file claim.

### 1.4 The machinery that already exists

The arc is an extraction and a rewiring, not a new subsystem. The pieces:

- **The project table.** `Project` already carries `Files`, `Funcs`, `Foreign`, `Summary`, `Auth`, `Worlds`, `World`, `RouteLaw`, `Modules`, `DeclModules`, and the audit state (`check/project.go:95–137`). `registerModules` (534) builds the M19 module table; `validateExposes` (602) enforces the kind rule; `moduleContext` (622) gives the checker a per-file view; `moduleItems` (660) records every kind so a qualified reference can explain why a route or foreign is not exposed.
- **Resolution.** `resolveCalls` (951) and `resolveCallTarget` (1005) reduce every recorded call to the shared-dictionary name. `ResolvedCall` (184) carries both the authored `Callee` (provenance) and the bare `Target`; the `Call.Target` fix (vault 1224) is what keeps cross-file proof obligations from being silently dropped. This is the resolved call table the runtime needs and does not have.
- **The runtime hook.** `Program.Qualifiers` (`interp/program.go:93–100`) is the exact seam the construct generalizes: today it is the file's own module plus self-import aliases, enough only for self-qualification.
- **The one gate.** `gateProject` (`cmd/belay/gate.go:25`) is already the single obligation surface every door calls; the doors differ only in what they do after the gate.
- **The file-list plumbing.** `belay check` and `belay proof` already read N sources into `[]check.Source` and call the project loader (`cmd/belay/main.go:370`, `:647`). Only run/build/serve/test are one-file.
- **The single translation unit.** `backend.Emit` already returns one C source string (`backend/emit.go:43`), and `backend.Build` compiles one source (`backend/cc.go:41`). The emitter is one TU today; it is one *file's* TU.
- **Unambiguous entry selection.** The shared dictionary makes two `main`s across files `E_COLLISION` already (`ProjectFunction`: "the first declaration of a name wins; later duplicates are reported as `E_COLLISION`", `check/project.go:139–145`). Once the project is one dictionary, there is no entry ambiguity to resolve.

### 1.5 What the record leaves

Three facts, and the arc is the response to all three.

1. **Accepted is not runnable.** The checker's project semantics have no runtime counterpart, so the strongest static claim the language makes can end at a program that cannot execute.
2. **There is a second rule set.** The implicit legacy module exists only to preserve a pre-M19 call shape, and it would have to be mirrored at runtime — an exception in the very layer whose job is to remove exceptions.
3. **Nothing is pinned.** The one runtime behavior that does exist (self-qualification) is verified by hand, so a regression would be found by a human remembering to look.

---

## 2. Best-in-class survey — who compiles a project, and who defers

The question is narrow: where does "which declaration does this name mean?" get decided? Every system that answers it before execution has a construct-like artifact; every system that answers it during execution has Python's failure modes.

| System | Compilation unit | Visibility | Resolution time | Lesson for MF |
|---|---|---|---|---|
| **Elm** | the whole program | module `exposing` lists; qualified imports | compile time; no runtime modules | **Closest.** M19 is Elm-shaped: expose list, qualifier, whole-program compilation, one artifact. Elm's compiler *is* the construct. |
| **Go** | package (one directory) | exported by capitalization | compile time per package; acyclic imports | Sorted file lists and deterministic package loading; a hashable unit is what lets a build cache attach later. |
| **Rust** | crate | `pub` at module boundaries | compile time; crates compile separately | Monomorphization is project-wide by nature; privacy is a compile-time fact the runtime never sees. |
| **C** | translation unit | linkage and `static` | link time | One TU is the idiomatic *unity build*; it gives whole-program optimization. Today's cross-file collisions would be linker errors; MF makes them compile errors earlier. |
| **Python** | module at import | naming convention | **runtime** (`import`, `sys.path`) | The anti-example: runtime resolution produces shadowing, circular-import failures, and "works on my machine." |

**Elm is the model, not an influence.** Elm's compiler takes the whole program, resolves every module, checks exposure at the use site, and emits one artifact with no module system left at runtime. M19 already borrowed the surface (header, expose list, qualified import, duplicate-module refusal); MF borrows the *architecture*: resolution is a compile-time pass over the whole program, and the runtime receives a program with no unresolved names. The difference is that Belay has two independent execution engines and a static prover, so the construct must be neutral among three consumers rather than being "the compiler's IR."

**Go contributes the unit and the cache story.** A Go package is a directory, loaded as a sorted file set, compiled to a hashable artifact. MF adopts the sorted file set and the hashable construct digest, and deliberately does **not** adopt per-package incremental compilation yet (§3.12, §5). The point of citing Go is that the deferral is honest: the best-in-class incremental system exists, and the construct is designed so a cache can be added without re-architecting.

**Rust contributes the monomorphization fact.** Rust's generic code is instantiated across the crate, not per module; a per-file monomorphization plan would emit duplicate or missing copies. MF's plan is project-wide for the same reason: `fn_sort__Int` is one function no matter which file calls it.

**C contributes the assembly shape and the collision lesson.** A C program is normally many TUs and a linker; a unity build is one TU assembled from many sources. MF takes the unity build because the construct already proves top-level name uniqueness, so the TU has no duplicate symbols to resolve. The one-TU choice is also the differential's friend: interp and the native binary see exactly the same project.

**Python is the negative proof.** Python defers resolution to import time, which is why a renamed file, a stale `__pycache__`, or a `sys.path` shadow can change what a name means without a source change. Belay's whole premise is that the program's meaning is decided before it runs. MF is the point where that premise reaches the project scale; leaving resolution to runtime would be the Python bug with a Belay accent.

---

## 3. The design

### 3.1 The three layers, precisely

The layers are separated by *what they know*, not by process boundaries.

```text
N sources ──► CONSTRUCT ──► one neutral resolved Program
                              │
                 ┌────────────┼────────────────┐
                 ▼            ▼                ▼
               CHECK        RUN              BUILD / SERVE
            (annotate)   (interpret)      (emit C / listen)
```

**CONSTRUCT** answers: what files are in the program, what module does each declare, which names exist, which module owns each name, which names are exposed, what does each qualifier name, which call resolves to which declaration, and where did every declaration come from. It also carries the parsed bodies, routes, foreigns, types, and worlds — the resolved program, not just an index.

**CHECK** answers: what does the program claim, what can be proven, what must be checked at runtime, what is summarized for later calls, and what is wrong with the program's meaning. It reads the construct and writes annotations; it never writes back into the construct.

**RUN / BUILD / SERVE** answer: what does the program do. The interpreter executes it; the C backend emits it as one translation unit; the server listens on its routes. They read the same construct and never resolve a name.

The rule that keeps the layers honest: **a name is resolved exactly once, in the construct; every later layer looks it up.** A second resolution anywhere is a bug, because it is a second answer to a question that must have one.

### 3.2 CONSTRUCT — the neutral resolved program

The artifact is deliberately boring: a resolved syntax tree with provenance, no verdicts, no policy.

```go
// construct.Program is the neutral resolved program. It carries no verdict.
type Program struct {
    Files    []*File            // sorted by canonical name; stable order
    Modules  map[string]*Module // duplicate name = E_COLLISION
    Decls    map[string]*Decl   // one dictionary; duplicate name = E_COLLISION
    Fns      map[string]*Fn     // bodies parsed at real source positions
    Types    map[string]*Type   // project-global, exactly as the checker sees it
    Worlds   map[string]*World
    Ifaces   map[string]*Interface
    Caps     map[string]*Capability
    Routes   []*Route           // sorted by (method, path)
    Foreigns map[string]*Foreign
    Calls    []ResolvedCall     // Callee provenance + bare Target
    Schemas  []*RowsSchema      // declarations carried; selection recorded (§8)
    Entry    string             // the unique entry declaration, or ""
}
```

Five properties define it.

**Deterministic.** Sources are sorted by canonical display name before any pass, and every exported iteration is sorted (modules, declarations, routes, the instantiation plan, diagnostics). Two runs over the same set in any order produce the same program and the same bytes. This is not a nicety: the C emitter's output and the diagnostic stream are both observable, so both must be order-independent.

**Collision-refusing.** A duplicate module name, a duplicate top-level item across modules, a duplicate foreign, a duplicate world, or two entries is `E_COLLISION` — never last-wins, never silently one-of. The diagnostic names both provenances (file, line, column) so the repair is a rename, not a guess. The one-dictionary rule (M19 rule 8) is what makes this total: there is no "same name in two namespaces" case to adjudicate.

**Provenance-carrying.** Every declaration records its file, module, line, column, and exposed bit. Diagnose from provenance, not from a reconstructed position; the checker already depends on this for `E_PRIVATE` repairs and for the qualified spelling.

**Neutral.** No `Summary`, no `Claim`, no `LoopBounds`, no obligation set, no fuel, no gym. The construct may not import the checker, the interpreter, or the backend. If a field only one consumer needs, it belongs in that consumer's annotation, not here.

**Parse-complete.** Bodies are parsed here, at their real source positions, once. Today `interp.Load` re-parses every function body and the emitter calls `interp.Load` again; that duplication is a construct responsibility, not an engine's.

**Resolution diagnostics are construct diagnostics.** The construct emits the diagnostics that say the program does not *resolve*: `E_PARSE`, `E_COLLISION`, `E_UNMATCHED_WORD` (unknown module, unknown qualifier), and `E_PRIVATE` (visibility). These are facts about whether a program exists, not judgments about what it means. The checker keeps every diagnostic that is a judgment — types, claims, effects, taint, worlds, GET-safety — and the split is recorded here because it is the one place the "diagnostics stay in the checker" shorthand needs precision: the checker keeps every diagnostic it alone can justify; resolution carries its own.

### 3.3 CHECK consumes and annotates

`check.LoadProject*` becomes a thin adapter over `construct.Load`. The checker no longer builds a module table, an implicit module, or a call graph; it reads `Modules`, `Decls`, `Calls`, and provenance from the construct and produces its per-file results. Everything that is a *judgment* stays:

- function summaries and the call summary chain;
- claims and their verdicts (the proof pipeline);
- `LoopBounds` and the termination fragment;
- `Instantiations` (the monomorphization plan, `check/check.go:24`);
- obligations and the runtime field checks;
- every semantic, capability, taint, world, and route diagnostic.

The checker must not mutate the construct. If it needs a derived index, it builds one beside the construct, not inside it. That keeps the construct reusable by engines that never run the checker and keeps the checker's annotations from becoming a de facto second program model.

### 3.4 RUN / BUILD / SERVE consume

**RUN** loads the construct into an interpreter program and executes the unique entry. The call table is already resolved: a call site carries a target declaration, so the interpreter dispatches by declaration, not by name lookup. Self-qualification and cross-file qualification are the same mechanism now, which is why the `Qualifiers` hook stops being an M19 special case.

**BUILD** consumes the construct, merges the project-wide instantiation plan, emits one C translation unit, and compiles it. It no longer calls `interp.Load(src, f)`; the bodies are in the construct.

**SERVE** consumes the construct and builds the listener from the project's route table, foreign table, and selected world. A route declared in another file is a route; a foreign declared in another file is a foreign; a world declared in another file is a world.

No engine may hold a `*syntax.File` as its program. The file is a source artifact; the program is the construct.

### 3.5 The legacy implicit module is removed

The implicit module is removed outright. The replacement rule:

> **Every `.belay` source declares `module NAME` on its first declaration line.** A source with no header is `E_PARSE`. A real file whose header name differs from its basename is `E_PARSE` with the rename hint. Duplicate module names are `E_COLLISION`. A cross-file **call or construction** is qualified or it is `E_PRIVATE` — there is no legacy exception, and therefore no runtime exemption to mirror. The rule-9 unqualified type reference in a signature or annotation is the one recorded exception, unchanged (D-MF-8).

Why removal is the cheap choice, not the harsh one: the language is unpublished, so there is no user code to preserve; and the implicit module is the only reason the runtime would need to distinguish "explicit modules enforce qualification" from "implicit modules do not." Removing it deletes a rule from the language and a branch from every consumer. The user's position is recorded: nothing uses the implicit module.

The deletion list is concrete:

- `implicitModuleName` (`check/project.go:648`) and its call site in `registerModules`;
- the implicit branch of `registerModules`'s first pass (`check/project.go:537–556`) — every file now has a header;
- `Module.Explicit` (`check/project.go:55`) and every consumer: `ExposesItem`'s implicit-true branch (`:62–75`), `moduleContext.Explicit` (`:628`), `check.go:110`, `:153–171` (the synthetic implicit module constructor);
- the `check.go:62` comment that a headerless program needs no header;
- the M19 tests that pin the implicit legacy boundary — replaced by one test that a headerless source is `E_PARSE`;
- the interpretive carve-outs that exist only to describe the implicit case (`moduleLine`/`moduleCol` returning 1 for an implicit module, `check/project.go:699–714`).

The file/basename match survives for real files. A **display name** such as `<stdin>` has no basename to match, so the match is skipped — but the header is still required. This is a small CLI consequence worth stating: `belay run < file` and the `paths = []string{""}` default in `check`/`proof` now need a `module` header in the piped source. The exempted thing is the *match*, not the *declaration*.

**Test-file migration.** At `4ee406b`, 197 of 212 `.belay` files under `testdata/` are headerless. The migration is mechanical and wide but shallow:

- a single-file fixture gains `module <basename> exposing ()` — its own module can reach every declaration, and nothing cross-file cites it, so the empty expose list preserves behavior exactly;
- a multi-file legacy fixture gains authored expose lists for the items its callers cite, and its call sites gain the qualifier — this is the one place where a fixture's source changes shape rather than gaining a line;
- `.expect` verdicts are unchanged, except a diagnostic that pinned a line or column shifted by the inserted header (re-baseline those, and only those).

No user-facing migration exists, because there are no users.

### 3.6 What crosses at runtime

The M19 expose lists govern, and the runtime enforces exactly what the checker enforces — by construction, not by duplication. The enforcement points are all construct-time:

1. **Qualified construction is exposure-checked.** `users.Account(...)` and `users.State.case` resolve through the module table and the expose set. A private target is `E_PRIVATE` with "expose it in the module header."
2. **Unqualified cross-file is `E_PRIVATE`.** With the implicit module removed there is no exception, so there is no runtime exception either. The repair is the qualified spelling.
3. **Two-state visibility is cross-module only.** A module may self-qualify a private call; the construct admits it, and every engine inherits it.
4. **Non-exposable kinds stay non-exposable.** A route, foreign, law, verb, world, interface, or capability in an expose list is `E_UNMATCHED_WORD`; a qualified reference to one is `E_PRIVATE` with the kind's rationale.
5. **The type-reference limitation stays.** Rule 9 is not narrowed by this arc. Qualified type and enum *construction* is exposure-checked; an unqualified cross-module type reference in a signature or `let` annotation is allowed, because the construct's type table is project-global. This is the one place a careless implementation could make the runtime **stricter** than the checker, and the design forbids it: the construct carries the same type table the checker reads, so there is no runtime type-visibility rule to disagree with.

The general invariant: **the only calls and constructions in the program are the ones resolution admitted.** An engine cannot "fail to see" a declaration, and it cannot enforce a visibility rule the checker did not enforce, because it does not perform resolution at all. That is what "the runtime sees what the checker sees" means operationally.

### 3.7 The doors — one explicit sorted source list

All five doors take the same shape:

```text
belay check|run|build|serve|test [flags] <source>...
```

- A `<source>` is a `.belay` file or a directory.
- A directory expands to its **immediately contained** `*.belay` files, sorted; nested directories are not followed. A project is an explicit list, not a directory walk that guesses a closure. Recursive expansion is a named future, not a v1 behavior.
- The construct sorts the final set by canonical name before resolving, so the authored order of the arguments never changes the program, the diagnostics, or the emitted C.
- A single file is a project of one. A program that already declares its header is byte-for-byte the same program it was; the door is isomorphic, and its expected verdicts are unchanged. A headerless single-file fixture gains its header in §3.5's migration and keeps its verdict.
- `belay test` gains project mode: named files form **one** project for the gate and the claims, and each file's laws/claims are still reported per file; a directory tests that project. Single-file behavior is the project-of-one case, so the existing record shape and counts are unchanged. Corpus mode keeps each fixture directory as its own project, which is what lets a corpus fixture be multi-file.

The four refusals in §1.3 and their usage strings are deleted. `belay build`'s `reorderBuildArgs` already tolerates flags before files, so the list shape needs no new parsing trick. The one judgment call recorded here: **the list is the unit of truth, not the directory tree.** A tool that wants a subtree lists it; a tool that lists a file gets exactly that file.

### 3.8 Cross-file spawn lands with MF

The checker's spawn deferral is removed, not re-deferred. Today `check/check.go:2899–2910` requires a task to be a same-file `fn` and hints "cross-file spawn is deferred with the multi-file runtime." With the construct, a task name resolves through the shared dictionary like any other function name, and the exposure rule applies: a task is an `fn`, so a cross-module spawn requires the task to be exposed.

The runtime side is small because the deterministic task model already exists: the scheduler starts a `*Fn` by declaration from the project table, and the seeded pick, pump, and rendezvous are unchanged. The C backend continues to refuse tasks (`backend/emit.go`'s spawn refusal), so the cross-file spawn pin is interpreter-only and the refusal stays honest.

### 3.9 The C backend — one translation unit, project-wide plans

The emitter changes shape, not semantics:

- `backend.EmitProgram(prog *construct.Program, seed, obs, insts)` replaces the `(src []byte, f *syntax.File)` entry points as the door's path. The one-file `Emit`/`EmitWithObligations`/`EmitWithInstantiations` may remain as test adapters over a one-source construct.
- **One TU.** All functions, types, tables, and the dispatch preamble are assembled into one C source in deterministic order. This is the existing output shape (`backend.Emit` already returns one string; `backend.Build` compiles one file), extended from one file to the project.
- **Project-wide monomorphization.** The checker records `Instantiations` per file; the door merges them into one plan, deduplicated by `(Function, TypeArgs)` (the checker's `Key()` is the canonical combination string, `check/check.go:525–527`). The backend's `callSite{caller, line, col}` already keys on the project-global caller name, so no file prefix is needed; `monoCopy` dedupes by C name (`fn_sort__Int`), so two files instantiating one generic emit one copy.
- **Differential parity extends.** The multi-file fixtures are executed under the interpreter and as native binaries, and the outputs are compared byte-for-byte, exactly as single-file fixtures are today. The construct makes this a fair comparison: both engines received the same program.

The refusals that remain are unchanged and are not weakened by MF: channels are interpreter-only, tasks are interpreter-only, and the C backend refuses every foreign. A multi-file project does not make any of those semantics emittable.

### 3.10 Determinism, pinned

Determinism is a property of the construct and a test of the arc:

- sort the source set by canonical name before any pass;
- sort every exported iteration (modules, declarations, routes, schemas, the instantiation plan);
- sort diagnostics by (canonical file order, line, column, code);
- expose a `Digest()` over the canonical artifact — a cheap pin today and the key a future build cache would use.

The pin is one test that permutes the source list and asserts identical construct digest, identical diagnostics, and identical emitted C. If any pass iterates a map without sorting, the shuffle finds it.

### 3.11 The pinned tests

The arc's acceptance is a committed matrix, not a manual claim. Each row is a fixture plus a test under `cmd/belay/multifile_test.go` (and engine-level tests where the pin is internal).

| Pin | Door | Asserts |
|---|---|---|
| Self-qualified call | run | A module calls its own `fn` qualified and the program runs. (Today: manual verification only.) |
| Self-qualified call | build | The same program builds; native output equals interpreter output. |
| Cross-file qualified call | run + build | `caller.belay` calls `callee.belay`'s exposed `fn`; run and native agree. |
| Cross-file unqualified | check + run | Both report `E_PRIVATE` with the same code and the qualified-spelling repair. |
| Cross-file private qualified | check | `E_PRIVATE` "not exposed", with the expose hint. |
| Cross-file type/enum construction | run + build | Qualified construction resolves and executes/emits. |
| Type-reference allowance (rule 9) | check | An unqualified cross-module type in a signature is still accepted. |
| Cross-file foreign | serve | A foreign declared in another file is in the runtime's foreign table and executes. |
| Cross-file world/interface/capability | check + serve | A project-declared world in another file is selected and enforced. |
| Cross-file route | serve | A route declared in another file dispatches. |
| Cross-file spawn | run | A task declared in another module starts under the seeded scheduler; C refuses it. |
| Determinism | construct | A shuffled source list yields identical digest, diagnostics, and C. |
| Single-file isomorphism | check + run + build | Migrated single-file fixtures keep their verdicts and output. |

### 3.12 What is explicitly NOT in the arc

- **Incremental checking/compilation.** Deferred and named (§5). The construct digest is the hook; the cache is not built.
- **Separate compilation.** One project, one construct, one TU. No per-file object files, no linking stage beyond the C compiler's.
- **A runtime module system.** No `import` at runtime, no loader, no `sys.path`. The runtime has no module concept; that is the point.
- **Import-cycle detection.** There is nothing to cycle: the construct resolves a flat project with one dictionary, and `use` is a qualifier binding, not a dependency edge. "Acyclic" is trivially true and is not a feature.
- **Type-reference narrowing.** Rule 9 stays as written; a future note may narrow it.
- **Pack loading.** MF makes code libraries *designable*; it does not load packs.
- **Foreigns in the C backend.** Still refused, now per project rather than per file.

---

## 4. The ratified decisions

The ten decisions, as refined by the discussion. The refinements are the point: two of the discovery's items change shape under the ratified spine.

| ID | Decision | State and refinement |
|---|---|---|
| **D-MF-1** | **The legacy implicit module is removed.** Every file declares `module NAME`; a headerless file is `E_PARSE`; unqualified cross-file references are always `E_PRIVATE`; there is no runtime exception to mirror. | **Ratified; simplified by removal.** The discovery put the implicit module on the table as a boundary the runtime would have to mirror. The discussion removed the boundary instead: the language is unpublished, nothing uses it, and deleting it shrinks both the language and the runtime. |
| **D-MF-2** | **The runtime enforces exactly what the checker enforces.** | **Superseded in mechanism by the CONSTRUCT extraction.** The original shape was a projection: carry the expose lists into the runtime and check there. A shared resolved program makes projection unnecessary — exposure is decided once and every consumer inherits it. The invariant survives as structure; the projection cost dissolves. |
| **D-MF-3** | **Three layers: CONSTRUCT, CHECK, RUN/BUILD/SERVE.** The construct is the one neutral resolved program; CHECK annotates; the engines execute/emit/listen and never resolve. | **Ratified as the spine.** The differential is preserved because the shared layer is pre-semantic. |
| **D-MF-4** | **The five doors take one explicit sorted source list.** A single file is a project of one; `belay test` gains project mode while keeping single-file behavior. | **Ratified.** Directory expansion is immediate and sorted; recursion is a named future. |
| **D-MF-5** | **Cross-file spawn lands with MF.** The `check.go:2899` deferral is deleted. | **Ratified.** A task is an `fn`; exposure applies; the C backend's task refusal is unchanged. |
| **D-MF-6** | **The pins become committed tests.** The self-qualified run/build claim, plus cross-file run/build/serve pins. | **Ratified.** The full matrix is §3.11. |
| **D-MF-7** | **The C backend assembles one TU; monomorphization is project-wide; parity extends to multi-file fixtures.** | **Ratified.** One TU is the existing output shape extended; the plan merges and dedupes by type combination. |
| **D-MF-8** | **The type-reference limitation (rule 9) stays.** | **Ratified.** The construct's type table is project-global, so no engine can enforce more than the checker. |
| **D-MF-9** | **Determinism is pinned; incremental checking is deferred.** | **Ratified.** The construct digest is the future cache key; the cache itself is a named future (Go's build cache is the bar). |
| **D-MF-10** | **MF before packs; the pack design is redone against MF's reality; pass 8 audits after.** | **Ratified.** One design, one build: this note is ratified once and executed in four batches. |

Two boundary notes the table implies:

- **Resolution diagnostics move with resolution.** `E_PRIVATE`, `E_UNMATCHED_WORD` (module/qualifier), `E_COLLISION`, and `E_PARSE` are produced by the construct; every judgment diagnostic stays in the checker. This is a precise reading of "diagnostics stay in the checker," recorded so the implementation does not try to make the runtime re-render exposure errors.
- **No engine owns a `*syntax.File` program.** The file is a source; the construct is the program. Any engine API that still takes `(src, *syntax.File)` is an adapter, not the door's path.

---

## 5. The costs

The lead's original analysis carried a projection line — mirroring the expose lists into the runtime. That cost is gone. What remains is one moderate refactor and three moderate seams; there is no large item.

| Cost | What it is | Size | Note |
|---|---|---|---|
| **The projection** | Carrying M19 visibility into a runtime visitor/check | — | **DISSOLVED** by the CONSTRUCT extraction (D-MF-2). |
| **CONSTRUCT extraction** | Move `registerModules`, `validateExposes`, `moduleContext`, `resolveCalls`, `resolveCallTarget`, and `interp.Load`'s program build into a neutral package; make check and interp consumers | **Moderate** | A move plus adapters, not new semantics. MF-1 keeps behavior identical so the refactor is provably neutral. |
| **The load rewrite** | Five doors read N sources, construct, then branch; directory expansion; stdin header | **Moderate** | The file-list plumbing exists in check/proof (`cmd/belay/main.go:370`, `:647`); the work is run/build/serve/test plus usage/refusal cleanup. |
| **The emitter project-wide** | `EmitProgram` consumes the construct; one TU; merge and dedupe the instantiation plan | **Moderate** | The output is already one C string; the change is the input shape and the plan merge. |
| **Determinism pinning** | Sorted input and iteration; `Digest()`; the shuffle test | **Small** | Finds unsorted map iteration cheaply. |
| **Type-surface alignment** | Project-global type table; qualified-construction exposure check; rule 9 unchanged | **Small** | The construct carries what the checker already has; no new type rule. |
| **Cross-file spawn** | Delete the deferral; resolve via the dictionary; start by declaration | **Small** | Split across MF-2 (check) and MF-3 (runtime pin). |
| **Migration** | 197 of 212 fixtures gain a header; multi-file legacy fixtures gain expose lists and qualifiers; implicit tests replaced; stdin; docs | **Small in risk, wide in files** | Scriptable for single-file fixtures; authored for the few multi-file ones. No user code exists. |
| **Incremental checking** | Not built | **Deferred** | Named future; the construct is hashable so a cache can attach without a redesign. |

The shape of the estimate: MF-1 is the only refactor that touches both existing halves; MF-2 and MF-3 are seams where a single-file path becomes a project path; MF-4 is pins and prose. The risk concentrates in MF-1 (a neutral extraction is easy to get subtly wrong) and in the emitter's plan merge (duplicate or missing monomorphizations), which is why both get dedicated exit criteria.

---

## 6. The batches

Four batches. Each lands its own pins; MF-4 completes the matrix. Exit criteria are testable and named.

### MF-1 — extract the construct (behavior-preserving)

**Scope.** Create the `construct` package and move the resolution halves into it: the module table and exposure from `check/project.go`, the program build (bodies, types, foreigns, routes, worlds) from `interp/program.go`. `check.LoadProject*` delegates; `interp.Load*` becomes a consumer or a thin compatibility view. The legacy implicit module is **still present** in this batch, so any behavior change is a bug in the move, not a feature.

**Exit criteria.**

- `construct.Load(sources, opts)` returns a `*Program` with the §3.2 shape; it imports neither the checker nor the interpreter nor the backend.
- `belay check`, `run`, `build`, `serve`, and `test` produce identical behavior and diagnostics for every existing fixture.
- Single-file construct digests are pinned; the shuffle test passes.
- `gofmt -l .` is empty and `go vet ./...` is clean.
- No semantic rule has moved: the implicit module still resolves as before.

### MF-2 — the semantic cut (legacy, doors, spawn check)

**Scope.** Delete the implicit module and its machinery; make the header mandatory; make the five doors take the source list; give `belay test` project mode; delete the cross-file spawn deferral; migrate the corpus; rewrite the grammar rules.

**Exit criteria.**

- A headerless source is `E_PARSE`; the implicit legacy tests are replaced by that pin.
- `belay check|run|build|serve a.belay b.belay` accept the list; the three "expected at most one file" strings are gone from the repo.
- A cross-file qualified call checks, and an unqualified cross-file call is `E_PRIVATE` from **both** check and run, with the same code and repair.
- `belay test dir/` runs one project; single-file test records and counts are unchanged.
- Cross-file spawn checks (the runtime pin is MF-3).
- The corpus is green after migration; single-file fixture verdicts are unchanged except re-baselined positions.
- `docs/GRAMMAR.md` has no implicit rule and a rewritten runtime-boundary rule.

### MF-3 — the engines (spawn run, C TU, serve)

**Scope.** Execute the construct in the interpreter; start cross-file tasks; resolve cross-file foreigns, worlds, interfaces, and capabilities in serve; emit one TU from the project; merge the monomorphization plan; extend differential parity.

**Exit criteria.**

- The cross-file run/build/serve pins pass: qualified calls, type construction, foreigns, worlds, routes.
- Interpreter and native output are byte-identical for every multi-file executable fixture.
- A cross-file spawn runs deterministically under the seeded scheduler; the C backend still refuses tasks.
- Serve dispatches a route declared in another file and uses a foreign declared in another file.
- The C refusals (channels, tasks, foreigns) are unchanged and still honest.

### MF-4 — the pins, the docs, the pass-8 handoff

**Scope.** Complete the §3.11 matrix, including the self-qualified run/build pins and the determinism pin; add the multi-file fixture corpus in the §8 format; finalize the grammar and the vault entry; write the pass-8 audit brief.

**Exit criteria.**

- Every row of §3.11 is a committed test with a fixture.
- `gofmt`, `go vet`, and the full suite are green; corpus counts are recorded.
- The grammar and the vault position match the shipped behavior.
- The pass-8 audit brief names the new surface: the construct (one resolution), the door (a new input shape), the TU (project-wide emission), and cross-file spawn.

---

## 7. Sequencing

**One design, one build.** This note is ratified once and executed as MF-1 through MF-4. If a batch finds a fork the note did not decide, the batch stops and returns to the note; it does not improvise a second design mid-build. The four-batch split exists so each step has a provable invariant: MF-1 is behavior-preserving, MF-2 changes the language rule, MF-3 changes the engines, MF-4 proves the whole.

**MF before packs.** The pack thread's v1 registry half is independent, but its code-library half is gated on the multi-file runtime (`pack-ecosystem-design.md:18`, `:458–461`), and the pack design must be **redone against MF's reality** when MF lands. Designing packs against the current one-file runtime would design around a boundary that is about to disappear. Sequence: MF-1..MF-4, then the pack note revisited.

**MF is on the web-backend critical path.** A web backend is a multi-file project by nature: routes, handlers, and shared types do not live in one file. `serve` must accept a project before a web backend can be built honestly. MF is therefore not a cleanup batch that can wait behind feature work; it is the prerequisite.

**Pass 8 audits after.** MF adds a shared resolution surface, a new door shape, a project-wide emitter, and cross-file spawn — new assurance terrain. Auditing during the build would audit a moving target; auditing after MF-4 audits the final surface. Pass 7 closed with the highest open grade at Low; pass 8 opens after MF-4, with the brief in MF-4 as its seed.

---

## 8. Open questions (minimal)

Three, and each is a mechanics question rather than a design fork.

**Q1 — where the `rows` schema attaches to the construct.** The `rows NAME { ... }` declaration is check-time: it is not a type, it has no constructors or values, and the checker validates aggregate field references against it. The construct carries the declaration (it is a declaration, with provenance). What is open is the **selection**: the schema is one per program and "the lexicographically-smallest schema name wins deterministically across files" (vault 1766–1770). Cross-file selection is resolution, so the recommendation is that the construct records all `rows` declarations and the deterministic winner, and the checker validates fields against the winner. Two sub-questions are genuinely open: whether two `rows` declarations with the *same* name are `E_COLLISION` under the one-dictionary rule (distinct names are clearly a legal set), and whether more than one declaration deserves a warning even though the selection is deterministic. The note does not decide the warning.

**Q2 — the C TU assembly mechanics.** One TU means a deterministic concatenation of declarations, tables, and the preamble. The top-level namespace is safe (the construct refuses duplicates, and top-level functions are already `fn_<cIdent>` mangled, `backend/emit.go:1548`). The open mechanics are the per-file helpers: whether temporaries and file-local statics are function-scoped (today's `fe.temp`/`newLocal` counters suggest yes, `backend/emit.go:623–636`) or can collide when bodies from many files share one TU; how string/table preambles merge; and whether the output is one `.c` or a generated header plus `.c`. The recommendation is one `.c`, existing mangling, and a helper-scoping test; the assembly details are implementation, not design.

**Q3 — the multi-file fixture format.** The `p7_b4a` directory pattern is the precedent: `testdata/redteam/p7_b4a_mass_expiry/src/p7_b4a_mass_expiry.belay` plus a `.belay.expect` sidecar and a `.belay-policy` above `src/`. A multi-file fixture should follow it: `testdata/redteam/<name>/src/*.belay` for the project, and a sidecar per door (`<name>.expect` for check, and run/build/serve expectations in the same records-with-`tool` shape). The open part is whether the corpus runner treats a fixture directory as one project (it should) and how a fixture declares its door list and its expected cross-file outputs. The recommendation is the directory-as-project rule and per-door sidecars; the exact sidecar keys are settled when MF-4 writes the first fixture.

---

## Appendix A — sources

| Source | Lines | What was taken |
|---|---|---|
| `docs/GRAMMAR.md` | 1134–1205 | M19 rules 1–10, quoted in §1.1. |
| `check/project.go` | 95–137, 139–145, 184, 534, 602, 622, 648, 660, 747, 913, 951, 1005 | The project table, the shared dictionary, module registration, exposure, provenance, and call resolution. |
| `interp/program.go` | 80–100, 117–160, 209–210, 274 | The one-file `Program`, the `Qualifiers` hook, `IsSelfQualifier`, and the one-file tables. |
| `interp/interp.go` | 1306 | The `unknown symbol` refusal for a qualified cross-file call. |
| `backend/emit.go` | 43, 64, 77, 79, 623–636, 1475–1520, 1548 | One-string emission, the instantiation plan, the one-file `interp.Load`, the call-site key, and the `fn_` mangling. |
| `backend/cc.go` | 41 | `Build` compiles one C source. |
| `cmd/belay/run.go` / `build.go` / `serve.go` | 220 / 39 / 207 | The "expected at most one file" refusals. |
| `cmd/belay/test.go` | 147, 230 | The per-path independent-project loop. |
| `cmd/belay/gate.go` | 25 | `gateProject`, the one obligation surface. |
| `cmd/belay/main.go` | 370, 647 | The existing multi-source plumbing in check and proof. |
| `check/check.go` | 24, 62–171, 525–527, 2899–2910 | Instantiations, the implicit-module code, the instantiation key, the spawn deferral. |
| `check/modules_test.go`, `syntax/module_test.go` | — | The checker/parser-only M19 coverage; no runtime pin. |
| Vault | 1215, 1218, 1220, 1221, 1224, 1766–1770 | The M19 landing record, the implicit boundary, rule 9, the runtime boundary, the `Call.Target` fix, and the current positions. |
| `.redteam/pack-ecosystem-design.md` | 18, 458–461 | The code-library half gated on the multi-file runtime. |
| The MF discovery report | — | The facts recorded in §1; every load-bearing claim was re-verified against `4ee406b` at the code lines cited. |
