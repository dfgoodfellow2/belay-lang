> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Pass 11 — Lane C register: the collection family + the Map semantic + RK-1

Repo `Personal/belay` @ `efd7684` (main). Scope: the collection deltas — R3a `contains` (25df70e), R3b `Set<T>` (0fba4d7), R3c map comprehensions (3adaa96), the sorted-key Map semantic (372cb9c), RK-1 record keys (bb88eb9), the family arc concat/sort/merge/union (270785d). Discipline: design-as-ratified behavior is not a finding; every CONFIRMED has an exact repro or exact file:line evidence. Named futures (sort_by, intersect, merge_with, the Map-result comprehension form, binary-search lookup, composite Set elements) are noted, not audited.

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P11-DC-1 | Low | **CONFIRMED (file:line + empirical x4)** | `mapSetValue`'s doc comment (interp/collections.go:424-425) still reads "An existing key keeps its insertion position; a new key is appended" — stale since 372cb9c; the code below it inserts at the SORTED position and updates duplicates at the sorted position. The function is the single write path for maps/sets in the interpreter; the comment contradicts the ratified semantic it implements. |
| 2 | P11-HI-1 | Low | **CONFIRMED (empirical x4, two fixtures)** | The expected-type annotation does not propagate into a `[:]` receiver of a `.set(...)` chain under `let`: `let m2: Map<String, Int> = [:].set("z", 26)...` is refused `E_TYPE "got collection literal, want an annotated List<T> or Map<K,V>"` with the hint "collection literal requires a type — annotate the binding" — but the binding IS annotated. The hint names the wrong repair. Workaround (annotated empty map, then chain) is the corpus idiom. Repro verbatim in §Empirical. |
| 3 | P11-RC-1 | Low | **CONFIRMED (code analysis; bounded)** | The C tier never frees a Set's items array: `bel_set_from_list`/`bel_set_insert` allocate with `bel_xmalloc` (headerless, uncounted), and the RC ledger has no `BEL_SET` case in `bel_rc_drop_contents` (runtime.c:296-320) or `bel_rc_reuse_release` (runtime.c:340-380) — both hit `default: break`. Every surviving Set leaks one items array in the compiled tier. Bounded and benign for pinned-runloop programs (scalar payloads are headerless-immortal per C2-1, so nothing dangles — see P11-C22 closure), but it becomes real when the C tier gains long-lived processes (serve is interp-only today). |
| — | P11-STAB-1 | — | **CONFIRMED-POSITIVE (note)** | `List.sort()`'s STABLE property is unobservable in v1: the Ordered domain is scalars only (Int/String/Bool/Decimal), where equal elements are indistinguishable values. Both tiers are stable by construction (interp `sort.SliceStable`, collections.go:197-204; C insertion sort, runtime.c:4125-4145), so the claim cannot be violated empirically at the value level — it is a forward-compatibility promise for the named-future record sort (sort_by), and the two implementations already agree on the mechanism that will matter then. |

## Landed-clean verdicts (no finding)

- **The Map semantic's canonicality (372cb9c): HELD under the extended adversarial (both tiers, byte-identical).** Three construction paths of the same content — scrambled literal, reverse-order `set()` chain, merge of overlapping maps — render BYTE-IDENTICAL sorted maps; duplicate literals last-wins AT THE SORTED POSITION (`["b": 9, "a": 9, "b": 2, "a": 1]` → `["a": 1, "b": 2]`); adversarial byte-lex keys verified (empty string sorts first, `"A" < "B" < "a" < "aa" < "ab" < "b" < "z"` uppercase-before-lowercase byte order); negative Int keys numeric (`-100 < -3 < -1 < 0 < 7`); Bool `false < true`; merge right-wins with values key-aligned; `keys()`/`values()` sorted and aligned.
- **The per-type key order (372cb9c): no inconsistent compare found.** Read-verified plus empirically exercised: Int numeric, String/Atom byte-lex (`strings.Compare` / `strcmp` — AtomValue is a Go string, content-shaped not interned-id, exactly as the commit states), Bool false<true, Unit trivial, Decimal raw-N (scale-homogeneous per map, so `bel_key_eq`'s extra `a.scale == b.scale` check and the scale-blind `N` compare coincide), records same-type positional/`Order`-field lex. Cross-type pairs return 0 in compare and false in equal on BOTH tiers (`bel_key_cmp` runtime.c:4053 `if (a.tag != b.tag) return 0`; interp keyCompare collections.go:449-517), and the checker's per-map homogeneity (checked literals element-wise, `check/check.go:1936-1957`) blocks every cross-type key path — the "checker never produces one" premise holds.
- **cmp/eq consistency: HELD.** The sorted invariant needs `compare == 0 ⟺ equal` per key type; both tiers satisfy it on every homogeneous path (scalars trivially; Decimal same-scale N-equality; records same-type field-lex vs field-equality). The `bel_map` construction compaction (sort, then `bel_key_eq` against the previous kept key, runtime.c:4183-4196) and `bel_map_set`'s duplicate-vs-insert split (`bel_map_index` for eq, first `cmp > 0` for position) are correct given it. Interp `mapSetValue` mirrors both.
- **The family verbs (270785d): match the documented table, operands immutable.** `[3,1,2,1,0,-5,100,-5].sort()` → `[-5, -5, 0, 1, 1, 2, 3, 100]` with the receiver printed unchanged; String byte-lex sort (`""` first, `Apple < Pear < a < apple < pear < zz`); `List<Decimal<2>>` numeric sort; Bool sort; `concat` left-then-right, operands unchanged; `merge` right-wins, BOTH operands printed unchanged after the call.
- **`contains` (R3a): aligned with `get` on both tiers** — `merged.contains("b")` → true, `contains("q")` → false, matching `get`'s Result.err on the same miss.
- **Set-as-view (R3b): one backing, two names, dedupe + sorted.** `set_from_list([3,1,3,2,1,-7,3])` → `Set{-7, 1, 2, 3}` with the source list unchanged; `insert` immutable (present element a no-op); `union` immutable (both operands unchanged after the call); empty `set()`; string-set dedupe sorted. Structurally the view claim is exact: interp `SetValue` IS `MapValue` (collections.go:374 `sv := MapValue(recv.(SetValue))`); C `BEL_SET` ops delegate to the key helpers.
- **RK-1 (bb88eb9): all legs re-pinned green.** (1) Acceptance: structural-lex order `(1,2) < (1,9) < (2,1)`, duplicate record key last-wins at the sorted position, upsert keeps the sorted position (len 3), fresh key `(0,5)` inserts at the front, `contains` by structural equality across construction paths. (2) Nested refusal: `Map<Outer, Cell>` with `Outer(inner: Inner(x: 1))` → `E_TYPE "got Inner, want a scalar key field"` + "a key record is ONE level of scalars … nested records/lists/maps are refused (R3d)", check exit 2. (3) Cross-type: `m.contains(KeyB(x: 1))` against `Map<KeyA, Cell>` → `E_TYPE "got KeyB, want KeyA"`, check exit 2. No nested key slips any path.
- **Map comprehensions (R3c): two-binder rule + sorted iteration, refused at CHECK not runtime.** `[k for k, v in m]` iterates the sorted backing (`["a","m","z"]` with values `[2,3,1]` key-aligned); `where` filters (`[2,3]` via `is_greater_than`); the binder errors are checker-level `E_TYPE` with the rule named (GRAMMAR: "A one-binder comprehension over a map, or a two-binder comprehension over a list, is E_TYPE"): two-binder-on-list → "want a list comprehension source" + "a list comprehension takes one binder", one-binder-on-map → "want a map comprehension source" + "a map comprehension binds both key and value" — both exit 2 at check. (3adaa96's commit message says "iteration is insertion order (the pillar at this commit)" — superseded by 372cb9c eight minutes later; the code is correct, the commit prose is historical.)
- **Atom keys and Decimal keys: admitted and canonical (both tiers).** `[.zebra: 1, .alpha: 2]` → `[.alpha: 2, .zebra: 1]`; `[2.00: 1, 10.00: 2, 1.00: 3, 2.00: 9]` → `[1.00: 3, 2.00: 9, 10.00: 2]` (numeric order, duplicate 2.00 last-wins); `[2.00, 10.00, 1.00].sort()` → `[1.00, 2.00, 10.00]`.
- **Set element domain: scalar-only at the checker — the C2-2 watchpoint CLOSES.** `Set<CellKey>` is refused: `E_TYPE "got Set<CellKey>, want Set<scalar>"` + "set elements are the Map key domain: Int, String, Bool, Atom, or Unit; composite/record elements ride the typed-keys design (R3d)". Since elements can only be headerless-immortal scalars (C2-1), `bel_set_insert`/`bel_set_from_list`'s raw element stores (no `bel_store_update`/`bel_pool_store`, unlike `bel_map_set`) are safe: no region can ever reach a set (no `BEL_SET` constructor takes an arena — `bel_set`/`bel_set_from_list`/`bel_set_insert` are the only producers and none sets region except from another set), and no counted payload can dangle. What remains is only the bounded array leak (P11-RC-1).

## Empirical section (verbatim)

All probes at HEAD efd7684, binary `/tmp/opencode/belay` (built clean: `go build -o /tmp/opencode/belay ./cmd/belay` exit 0). Scratch rigs under /tmp/opencode/p11/. Both tiers: `belay run` (interp gym) vs `belay build -o bin_X` + exec (the C compiled tier).

### The two-tier diff — 6/6 fixtures BYTE-IDENTICAL

| fixture | lines | verdict |
|---|---|---|
| a_canon (canonicality adversarial) | 15 | BYTE-IDENTICAL |
| b_family (sort/concat) | 10 | BYTE-IDENTICAL |
| c_set (Set view/union) | 14 | BYTE-IDENTICAL |
| d_rk1 (record keys) | 10 | BYTE-IDENTICAL |
| e_comp (comprehensions) | 8 | BYTE-IDENTICAL |
| f_atom (Atom + Decimal keys) | 6 | BYTE-IDENTICAL |

`diff run_X.out c_X.out` empty for all six (`fail=0`). No fixture was interp-only; the supported fragment covered the whole battery. The refusal fixtures (below) are check-tier and tier-neutral by construction.

### a_canon — canonicality + merge + immutability (interp output; C identical)

```
m1 (scrambled literal):  ["": 0, "A": 8, "B": 9, "a": 1, "aa": 4, "ab": 3, "b": 2, "z": 26]
m2 (reverse set chain):  ["": 0, "A": 8, "B": 9, "a": 1, "aa": 4, "ab": 3, "b": 2, "z": 26]   <- byte-identical
m3 (dup literals):       ["a": 1, "b": 2]                    <- last-wins at sorted position
i1/i2 (neg Int keys):    [-100: 5, -3: 1, -1: 3, 0: 2, 7: 4] <- both paths identical
b1 (Bool dup):           [false: 1, true: 3]
merged:                  ["a": 7, "b": 2, "c": 3, "d": 4]    <- right-wins, values key-aligned
left after merge:        ["a": 1, "b": 99, "d": 4]           <- UNCHANGED
right after merge:       ["a": 7, "b": 2, "c": 3]            <- UNCHANGED
keys/values:             ["a","b","c","d"] / [7, 2, 3, 4]    <- sorted, aligned
contains:                true / false
```

### b_family — sort/concat + immutability

```
[3, 1, 2, 1, 0, -5, 100, -5].sort() -> [-5, -5, 0, 1, 1, 2, 3, 100]
xs after sort()                     -> [3, 1, 2, 1, 0, -5, 100, -5]   <- unchanged
["pear","Apple","apple","Pear","","zz","a"].sort() -> ["", "Apple", "Pear", "a", "apple", "pear", "zz"]
ss after sort()                     -> unchanged
[2.50, 1.00, 10.00, 0.50, 2.50].sort() -> [0.50, 1.00, 2.50, 2.50, 10.00]
[true, false, true].sort()          -> [false, true, true]
l1.concat(l2).concat(e)             -> [1, 2, 3, 4]; l1 unchanged -> [1, 2]
```

### c_set — the Set view

```
set_from_list([3,1,3,2,1,-7,3]) -> Set{-7, 1, 2, 3};  xs -> [3, 1, 3, 2, 1, -7, 3] (unchanged)
contains(3)/contains(4)          -> true / false
s.insert(4).insert(1)            -> Set{-7, 1, 2, 3, 4};  s unchanged -> Set{-7, 1, 2, 3}
s.union(s2)                      -> Set{-7, 1, 2, 3, 4};  s and s2 both unchanged
set(); insert(9).insert(9)       -> len 0, then Set{9}
set_from_list(["b","a","b"])     -> Set{"a", "b"}
```

### d_rk1 — record keys

```
[CK(2,1):21, CK(1,9):19, CK(1,2):12, CK(1,2):99]
  -> [CellKey{row: 1, col: 2}: 99, CellKey{row: 1, col: 9}: 19, CellKey{row: 2, col: 1}: 21]  (lex; dup last-wins)
contains(CK(1,2)) / contains(CK(1,0)) -> true / false
up = m.set(CK(1,2), 7)  -> upsert at sorted position, len 3: [CK{1,2}: 7, CK{1,9}: 19, CK{2,1}: 21]
ins = m.set(CK(0,5), 5) -> [CK{0,5}: 5, CK{1,2}: 99, CK{1,9}: 19, CK{2,1}: 21]
k1.contains(CK(3,0)) / k2.keys() -> true / [CellKey{row: 3, col: 0}]
```

### e_comp — comprehensions

```
["z": 1, "a": 2, "m": 3]  ->  [k for k, v in m] = ["a", "m", "z"] ; [v for k, v in m] = [2, 3, 1]  (sorted, aligned)
where is_greater_than(v, 1) -> [2, 3]
list source one binder      -> [6, 2, 4] (doubled), [3, 1] (odd filter)
```

### f_atom — Atom and Decimal keys

```
[.zebra: 1, .alpha: 2, .mid: 3]              -> [.alpha: 2, .mid: 3, .zebra: 1]
abase.set(.mid, 3).set(.alpha, 2).set(.zebra, 1) -> [.alpha: 2, .mid: 3, .zebra: 1]  (byte-identical)
[2.00: 1, 10.00: 2, 1.00: 3, 2.00: 9]        -> [1.00: 3, 2.00: 9, 10.00: 2]
[2.00, 10.00, 1.00].sort()                   -> [1.00, 2.00, 10.00]
```

### The refusal matrix (check exit 2 each)

| fixture | refusal (verbatim core) |
|---|---|
| r_nested (nested record key field) | "got Inner, want a scalar key field" + "record key `Outer` field `inner` is `Inner`" + "a key record is ONE level of scalars (Int/String/Bool/Atom/Unit/Decimal); nested records/lists/maps are refused (R3d)" |
| r_cross (KeyB against Map<KeyA,Cell>) | "got KeyB, want KeyA" + "signature: `Map.contains(arg1: KeyA) -> Bool`" |
| r_two_on_list | "got List<Int>, want a list comprehension source" + "a list comprehension takes one binder: `[x for x in xs]`" + "a map comprehension binds two: `[v for k, v in m]`" |
| r_one_on_map | "got Map<String, Int>, want a map comprehension source" + "a map comprehension binds both key and value: `[v for k, v in m]`" |

### P11-HI-1 — the annotation-propagation refusal (x4)

```
let m2: Map<String, Int> = [:].set("z", 26).set("A", 8)...   (a_canon.belay:8)
[{"id":"E_TYPE-1",...,"message":"type mismatch: got collection literal, want an annotated `List<T>` or `Map<K, V>`",
  "hints":["collection literal requires a type — annotate the binding",...]}]   check exit 2

same refusal for: a_canon.belay i2 (Map<Int,Int>), d_rk1.belay k2 (Map<CellKey,Int>),
                  f_atom.belay am2 (Map<Atom,Int>) — the binding IS annotated in all four.
```

Mechanism (reading): `checkMap` (check/check.go:1936-1957) receives the expected type only when the literal is checked directly; a `[:]` inside a method chain is checked as the receiver of `.set` without the outer expected type, so it takes the no-expected branch (`collectionNeedsType`) whose hint asserts an unannotated binding. Cosmetic: the value-level workaround (`let base: Map<K,V> = [:]` then chain) is standard, and pass 10's own probe used it via a helper-fn parameter (expected type propagates through call arguments).

### Test suites

`go test ./interp/ -run 'Collection|Set|Map|Sort|RK1|RecordKey' -count=1` → ok 0.706s; `go test ./check/ -run 'RecordKey|MapKey' -count=1` → ok.

## Per-surface verdict

| Surface | Verdict |
|---|---|
| The sorted-key Map semantic (372cb9c) | **APPROVE-WITH-NOTES** — canonicality held on both tiers under the extended adversarial (byte-identity 6/6); the notes are the stale `mapSetValue` comment (P11-DC-1) and the annotation-propagation refusal (P11-HI-1). |
| The family arc (270785d) | **APPROVE** — verbs match the documented table, operands immutable, the STABLE property is unobservable-but-consistently-implemented (P11-STAB-1 note). |
| contains / Set (R3a/R3b) | **APPROVE-WITH-NOTES** — membership aligned with get; the view claim exact; the notes are the scalar-only element domain closing C2-2 and the bounded items-array leak (P11-RC-1). |
| RK-1 (bb88eb9) | **APPROVE** — acceptance + both refusals + cmp/eq consistency all green. |
| Map comprehensions (R3c) | **APPROVE** — two-binder rule refused at CHECK with the rule named; sorted iteration pinned both tiers. |

## Fix candidates (priority order)

- **F1 — P11-DC-1 (Low):** rewrite `mapSetValue`'s comment (interp/collections.go:424-425) to the ratified rule: "an existing key's value is replaced at its sorted position; a new key is inserted at its sorted position." One-line diff; pin nothing (the behavior is already pinned by the differential fixtures).
- **F2 — P11-HI-1 (Low):** propagate the expected type into a `[:]` receiver of a `.set(...)` chain (pass the annotation down the method-chain check), or at minimum change the hint to name the real repair ("split the chain: annotate the empty map, then `.set`"). Pin one annotated-chain acceptance and the current refusal.
- **F3 — P11-RC-1 (Low):** add a `BEL_SET` case to `bel_rc_drop_contents`/`bel_rc_reuse_release` freeing (or stashing, `BEL_RC_KIND_ITEMS`) the `bel_xmalloc`'d items array. Zero behavioral change today; closes the leak before the C tier grows long-lived processes. A natural BELAY_ASAN leak-gate assertion would pin it.
- **F4 — P10-ASAN carry-over (Low, process):** unchanged from pass 10 — `bel_key_cmp`/`bel_key_eq`/`bel_list_sort`/`bel_map_merge`/`bel_set_*` still have no sanitizer harness; this pass's differential evidence (6/6 byte-identity) narrows but does not replace that gate.

## Final verdict

**APPROVE-WITH-NO-BLOCKING-FINDINGS (Lane C).** The collection family, the sorted-key Map semantic, and RK-1 survived the adversarial battery with zero soundness findings: canonicality is byte-identical across three construction paths on BOTH tiers (6/6 diff-clean), the per-type key order admits no inconsistent compare, cmp==0 and equality coincide on every homogeneous path, the family verbs match the ratified table with operands immutable, record keys refuse at the one-level boundary and the type layer, and the comprehension binder rule is refused at check with the rule named. The three real findings are cosmetic or bounded: the stale `mapSetValue` comment contradicting the semantic it implements (P11-DC-1), the annotation-propagation refusal whose hint names the wrong repair (P11-HI-1), and the never-freed set items array in the compiled tier (P11-RC-1, bounded, benign today). The C2-2 region question opened by the raw set stores CLOSED on the checker's scalar-only element domain — the refusal message even names the boundary ("composite/record elements ride the typed-keys design (R3d)"), which is exactly the honesty this audit exists to test.
