<!-- generated — run `go run ./cmd/belay map` to regenerate. Do not edit by hand. -->

# Repository map

This file is generated — a pure function of the Go tree: the same tree renders
the same bytes. It ranks the module's packages so an agent can decide where
to read first without walking the tree. Regenerate with `go run ./cmd/belay
map`; never hand-edit it (the drift gate fails closed on a stale file).

- Ranking: personalized PageRank over the in-module import graph, seeded by
  the **mechanical door rule** — every `main` package is a door (discovered
  by `go list ./...`, never a maintained list); importance flows from
  importers to imported. Plain fan-in rides beside the score as the
  mechanical cross-check.
- Determinism: sorted keys everywhere, fixed-iteration scoring — two runs
  on the same tree produce identical bytes.
- Boundary (v1): the map reads **Go source only** (`go list` for packages
  and imports, the std-lib go/parser for exported top-level symbols;
  methods fold into their receiver type). Belay-language sources are a
  future extension, not v1 coverage — the absence is stated scope.
- Budget: the map is token-budgeted; the ranked tail truncates at the cap
  with an explicit line, never a silent cut.

- Packages: **24** · doors: **7** · in-module import edges: **60**
- Module: `github.com/belay-lang/belay` (package paths below drop this prefix)

## Doors (the seed)

Discovered mechanically: every package `go list ./...` reports with
`Name == "main"` — the tree's binaries, not a maintained list.

- `cmd/auth-core`
- `cmd/belay`
- `cmd/belay-db`
- `cmd/belay-db-pg`
- `cmd/belay-net`
- `cmd/foreign-demo`
- `sitegen`

## Ranked packages

Score: personalized PageRank (door seed). Fan-in: in-module importers.

1. **`errors`** — score 0.0662 · fan-in 10 · 226 exported symbols
   types: `Code` `Err` `List` · funcs: `AggField` `AggType` `AssignIDs` `BodyFieldTaint` `BodyFieldType` `BoundExceeded` `BoundUnsatisfied` `Build` `CannotInferTypeArg` · +214 more
2. **`authcore`** — score 0.0406 · fan-in 7 · 72 exported symbols
   types: `Claim` `Claims` `Evidence` `GrantClaim` `KeyConfig` `KeySource` `KeyringLookup` `LoadedKey` `OIDCClaims` `OIDCConfig` `ScopeClaim` `SessionStore` · +60 more
3. **`internal/dbproto`** — score 0.0315 · fan-in 4 · 54 exported symbols
   types: `FieldMeta` `Request` `Response` `Row` `SchemaMeta` `Scope` `Value` · funcs: `ErrorAttestedRawOp` `ErrorBadFieldName` `ErrorBadFieldType` `ErrorBadTableName` `ErrorDuplicateField` · +42 more
4. **`cmd/auth-core`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
5. **`cmd/belay`** — score 0.0214 · fan-in 0 · 1 exported symbol · door
   consts: `ToolchainVersion`
6. **`cmd/belay-db`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
7. **`cmd/belay-db-pg`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
8. **`cmd/belay-net`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
9. **`cmd/foreign-demo`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
10. **`sitegen`** — score 0.0214 · fan-in 0 · 0 exported symbols · door
11. **`internal/dbseal`** — score 0.0166 · fan-in 4 · 29 exported symbols
   types: `EnvelopeBody` `FieldEnvelope` `Keyring` `Mode` · funcs: `FieldKey` `GenerateKey` `IsFieldEnvelope` `IsSealed` `OpenStoredFields` `ParseFieldEnvelope` `ParseKeyEnv` `PlainModeRefusal` · +17 more
12. **`syntax`** — score 0.0116 · fan-in 9 · 264 exported symbols
   types: `Arg` `ArgKind` `AtomExpr` `BinExpr` `BinaryExpr` `BlockSite` `Body` `BodyDecl` `BodyExpr` `CallBodyExpr` `CallExpr` `CapabilityDecl` · +252 more
13. **`check`** — score 0.0064 · fan-in 4 · 184 exported symbols
   types: `AuditConfig` `AuditGrant` `AuthorityTable` `Call` `CalleeKind` `CapabilityHeadline` `CapabilityInfo` `CapabilityRequirement` `CaseInfo` `CheckOptions` `ClaimResult` `ContractClaim` · +172 more
14. **`pack`** — score 0.0056 · fan-in 3 · 34 exported symbols
   types: `Closure` `Content` `DirMap` `File` `Locator` `Manifest` `Pin` `PinSet` `Requirement` `ResolvedPack` `SignatureVerifier` · funcs: `ContentHash` · +22 more
15. **`tracepin`** — score 0.0056 · fan-in 3 · 7 exported symbols
   types: `Event` `Record` · funcs: `Encode` `Parse` `StateDigest` · consts: `FormatVersion` `StateDomain`
16. **`interp`** — score 0.0051 · fan-in 3 · 147 exported symbols
   types: `Admission` `AggStatus` `ArenaValue` `AtomValue` `AuditEntryValue` `BoolValue` `BuiltinVerb` `CapValue` `Capability` `CaseInfo` `ChanValue` `DBSeal` · +135 more
17. **`sitegen/checkbridge`** — score 0.0031 · fan-in 1 · 6 exported symbols
   types: `Diagnostic` `Diagnostics` · funcs: `Check` `CheckJSON` `CheckWithPins` `Header`
18. **`fmt`** — score 0.0025 · fan-in 2 · 2 exported symbols
   funcs: `Format` `FormatSource`
19. **`builtins`** — score 0.0022 · fan-in 3 · 21 exported symbols
   types: `Function` `Method` · funcs: `IsMethodName` `IsRecv` `Lookup` `Names` `ReceiversOf` `ResultOf` `Substitute` · consts: `Bool` `Int` `List` · +9 more
20. **`construct`** — score 0.0020 · fan-in 3 · 93 exported symbols
   types: `AuthorityTable` `CalleeKind` `CapabilityInfo` `CaseInfo` `FieldInfo` `File` `FileContext` `FlowKind` `FnLike` `ForeignSig` `FuncSignature` `Function` · +81 more
21. **`backend`** — score 0.0016 · fan-in 1 · 34 exported symbols
   types: `ForeignConfig` `ForeignSpec` `Instantiation` `RCBinding` `RCBody` `RCClass` `RCKind` `RCSite` `RCSummary` `VendoredFile` · funcs: `AnalyzeRC` `BodyBindSource` · +22 more
22. **`migrate`** — score 0.0016 · fan-in 1 · 4 exported symbols
   types: `Proposal` `Result` · funcs: `Migrate` `UnifiedDiff`
23. **`secretsstore`** — score 0.0016 · fan-in 1 · 15 exported symbols
   types: `Handle` · funcs: `Generate` `Init` `List` `Open` `Set` `StoreRoot` · consts: `FileName` · vars: `ErrCorrupt` `ErrDuplicate` `ErrEmptyValue` `ErrExists` · +3 more
24. **`telemetry`** — score 0.0016 · fan-in 1 · 34 exported symbols
   types: `Event` · funcs: `Emit` `EmitAll` `Enabled` `NewRunID` `OffNotice` `OutcomeForExit` `Path` `ReadEvents` `Write` · consts: `ClassGate` `ClassRun` · +22 more
