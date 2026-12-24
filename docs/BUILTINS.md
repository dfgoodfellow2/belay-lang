<!-- generated — run `belay verbs --markdown` to regenerate. Do not edit by hand. -->

# Built-ins and primitives

This reference is machine-derived from the compiler's dispatch tables and Base
registries (`interp.BuiltinVerbs`): capability verbs from
`capabilityMethods`/`methodSignature`, condition verbs from
`syntax.BaseConditionVerbs`, and primitive methods/free builtins from
`builtins.Methods` and `builtins.Functions`.
Because it is generated, it cannot rot: if a dispatched verb changes, this file
changes with it. Run `belay verbs` for the canonical list.

## Base types and primitives

Base types are reserved names present in every program (`syntax.BaseTypeNames`):

`Arena`, `AuditEntry`, `AuthError`, `ChanError`, `DbError`, `DbScope`, `DbTable`, `FsNode`, `Hx`, `LookupError`, `NetHost`, `Principal`, `RegionBuf`, `Reply`, `Response`, `Result`, `Row`, `Session`, `TaskStatus`, `Unit`, `chan`, `task`.

Base enums (`syntax.BaseEnums`):

| Enum | Cases |
| --- | --- |
| `Result<T, E>` | `ok(value: T)`, `err(reason: E)` |
| `Reply<T, E>` | `ok(value: T)`, `created(value: T, location: String)`, `no_content`, `conflict(reason: E)`, `unprocessable(reason: E)`, `err(reason: E)` |
| `Hx` | `fragment(html: String)`, `headers(html: String, trigger: String, redirect: String, push_url: String, retarget: String)` |
| `LookupError` | `out_of_bounds`, `empty`, `missing_key`, `missing` |
| `ChanError` | `closed`, `full`, `empty` |
| `AuthError` | `denied`, `expired`, `stale`, `csrf`, `locked`, `missing`, `unavailable` |
| `NetError` | `status`, `timeout`, `refused`, `disabled` |
| `DbError` | `denied`, `conflict`, `stale` |
| `TaskStatus` | `running`, `ok`, `crashed(reason: String)` |

### Type-directed methods

Primitive methods are resolved by the receiver's inferred type and share one
table across the checker, interpreter, and C backend.

### `Int`

| Method | Signature | Ensures |
| --- | --- | --- |
| `Int.to_str` | `to_str() -> String` | - |
| `Int.to_time_str` | `to_time_str() -> String` | fixed shape `YYYY-MM-DDTHH:MM:SSZ`; UTC-only (no locale, no host clock); total: values outside year 0001-9999 saturate at 0001-01-01T00:00:00Z / 9999-12-31T23:59:59Z; reverse-parse is deferred (no parse method in this arc) |

### `List`

| Method | Signature | Ensures |
| --- | --- | --- |
| `List.avg` | `avg() -> Result<Int, LookupError>` | - |
| `List.concat` | `concat(List<$E>) -> List<$E>` | - |
| `List.count` | `count() -> Int` | - |
| `List.first` | `first() -> Result<$E, LookupError>` | - |
| `List.get` | `get(Int) -> Result<$E, LookupError>` | - |
| `List.join` | `join(String) -> String` | - |
| `List.len` | `len() -> Int` | - |
| `List.max` | `max() -> Result<$E, LookupError>` | - |
| `List.min` | `min() -> Result<$E, LookupError>` | - |
| `List.push` | `push($E) -> List<$E>` | - |
| `List.sort` | `sort() -> List<$E>` | - |
| `List.sum` | `sum() -> Int` | - |

### `Map`

| Method | Signature | Ensures |
| --- | --- | --- |
| `Map.contains` | `contains($K) -> Bool` | - |
| `Map.get` | `get($K) -> Result<$V, LookupError>` | - |
| `Map.keys` | `keys() -> List<$K>` | - |
| `Map.len` | `len() -> Int` | - |
| `Map.merge` | `merge(Map<$K, $V>) -> Map<$K, $V>` | - |
| `Map.set` | `set($K, $V) -> Map<$K, $V>` | - |
| `Map.values` | `values() -> List<$V>` | - |

### `Set`

| Method | Signature | Ensures |
| --- | --- | --- |
| `Set.contains` | `contains($E) -> Bool` | - |
| `Set.insert` | `insert($E) -> Set<$E>` | - |
| `Set.len` | `len() -> Int` | - |
| `Set.to_list` | `to_list() -> List<$E>` | - |
| `Set.union` | `union(Set<$E>) -> Set<$E>` | - |

### `String`

| Method | Signature | Ensures |
| --- | --- | --- |
| `String.contains` | `contains(String) -> Bool` | - |
| `String.ends_with` | `ends_with(String) -> Bool` | - |
| `String.html` | `html() -> String` | escapes the five metacharacters `<`, `>`, `&`, `"`, `'` to their entities; one pass: never double-escapes within a call, so `&amp;` -> `&amp;amp;` (idempotence is visible); the taint-consuming escape: a Tainted<String> receiver yields a clean String (the escape IS the decontamination) |
| `String.len` | `len() -> Int` | - |
| `String.lower` | `lower() -> String` | - |
| `String.prefix` | `prefix(Int) -> String` | - |
| `String.quote` | `quote() -> String` | - |
| `String.replace` | `replace(String, String) -> String` | - |
| `String.split` | `split(String) -> List<String>` | - |
| `String.starts_with` | `starts_with(String) -> Bool` | - |
| `String.suffix` | `suffix(Int) -> String` | - |
| `String.trim` | `trim() -> String` | - |
| `String.upper` | `upper() -> String` | - |

### `scalar`

| Method | Signature | Ensures |
| --- | --- | --- |
| `max` | `max<T: Ordered>(a: T, b: T) -> T` | `a <= max(a, b)` and `b <= max(a, b)`; totality: `max(a, b) == a or max(a, b) == b`; associativity: `max(max(a, b), c) == max(a, max(b, c))` |
| `min` | `min<T: Ordered>(a: T, b: T) -> T` | `min(a, b) <= a` and `min(a, b) <= b`; totality: `min(a, b) == a or min(a, b) == b`; associativity: `min(min(a, b), c) == min(a, min(b, c))` |


## Condition verbs

Base condition verbs are `when` citations and Bool-valued expressions. Argument
sorts are declared in the same table the proof translator reads.

| Verb | Signature | Ensures |
| --- | --- | --- |
| `divisible_by` | `divisible_by(value: Int, divisor: Int) -> Bool` | - |
| `expired` | `expired(now: Int, t: Int) -> Bool` | - |
| `in_range` | `in_range(value: Int, lo: Int, hi: Int) -> Bool` | - |
| `is_at_least` | `is_at_least(a: Int, b: Int) -> Bool` | - |
| `is_at_most` | `is_at_most(a: Int, b: Int) -> Bool` | - |
| `is_empty` | `is_empty(value: String) -> Bool` | - |
| `is_equal` | `is_equal(a: Any, b: Any) -> Bool` | - |
| `is_greater_than` | `is_greater_than(a: Int, b: Int) -> Bool` | - |
| `is_less_than` | `is_less_than(a: Int, b: Int) -> Bool` | - |
| `is_negative` | `is_negative(value: Int) -> Bool` | - |
| `is_not_equal` | `is_not_equal(a: Any, b: Any) -> Bool` | - |
| `is_positive` | `is_positive(value: Int) -> Bool` | - |
| `is_zero` | `is_zero(value: Int) -> Bool` | - |
| `nonempty` | `nonempty(value: String) -> Bool` | - |

## Capability verbs

Capability verbs dispatch through the gym's family tables. A family is the
authority a capability parameter grants; `net` deliberately has no verbs in v1.

### `arena`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `arena.alloc` | `alloc(sz: Int) -> RegionBuf` | - |
| `arena.copy` | `copy(value: T) -> T` | - |
| `arena.free_region` | `free_region() -> Unit` | - |
| `arena.new` | `new(quota: Int) -> Arena` | - |

### `audit`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `audit.count` | `count() -> Int` | - |
| `audit.entries` | `entries() -> List<AuditEntry>` | - |
| `audit.record` | `record(event: Atom \| String) -> AuditEntry` | - |

### `chan`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `chan.close` | `close(ch: chan<T>) -> Result<Unit, ChanError>` | - |
| `chan.new` | `new(capacity: Int) -> chan<T>` | - |
| `chan.recv` | `recv(ch: chan<T>) -> Result<T, ChanError>` | - |
| `chan.send` | `send(ch: chan<T>, value: T) -> Result<Unit, ChanError>` | - |

### `clock`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `clock.iso` | `iso() -> String` | - |
| `clock.now` | `now() -> Int` | - |

### `db`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `db.avg_by_for` | `avg_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>` | - |
| `db.avg_for` | `avg_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>` | - |
| `db.count` | `count() -> Int` | - |
| `db.count_by_for` | `count_by_for(p: Principal<R>, group: Atom) -> Map<String, Int>` | - |
| `db.count_for` | `count_for(p: Principal<R>) -> Int` | - |
| `db.delete_for` | `delete_for(p: Principal<R, Write>, id: Int) -> Result<Unit, DbError>` | - |
| `db.delete_for_key` | `delete_for_key(p: Principal<R, Write>, key) -> Result<Unit, DbError>` | - |
| `db.insert_for` | `insert_for(p: Principal<R, Write>, row: Row \| List<Row>) -> Result<Row \| List<Row>, DbError>` | - |
| `db.max_by_for` | `max_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>` | - |
| `db.max_for` | `max_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>` | - |
| `db.min_by_for` | `min_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>` | - |
| `db.min_for` | `min_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>` | - |
| `db.row` | `row(id: Int) -> Row` | - |
| `db.row_for` | `row_for(p: Principal<R>, id: Int) -> Result<Row, LookupError>` | - |
| `db.row_for_key` | `row_for_key(p: Principal<R>, key) -> Result<Row, DbError>` | - |
| `db.rows` | `rows() -> List<Row>` | - |
| `db.rows_for` | `rows_for(p: Principal<R>) -> List<Row>` | - |
| `db.scoped` | `scoped(p: Principal<R>) -> DbScope<R>` | - |
| `db.sum_by_for` | `sum_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>` | - |
| `db.sum_for` | `sum_for(p: Principal<R>, field: Atom) -> Int` | - |
| `db.update_for` | `update_for(p: Principal<R, Write>, id: Int, row: Row) -> Result<Row, DbError>` | - |
| `db.upsert_for` | `upsert_for(p: Principal<R, Write>, row: Row) -> Result<Row, DbError>` | - |

### `fs`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `fs.delete` | `delete(path: String) -> Unit` | - |
| `fs.exists` | `exists(path: String) -> Bool` | - |
| `fs.list` | `list(path: String) -> List<String>` | - |
| `fs.read` | `read(path: String) -> String` | - |
| `fs.write` | `write(path: String, content: String) -> FsNode` | - |

### `identity`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `identity.bind` | `bind(email, device_secret) -> Result<Principal<R>, AuthError>` | - |
| `identity.login` | `login(p: Principal<R>) -> Result<Session<R>, AuthError>` | - |
| `identity.logout` | `logout(session) -> Result<Unit, AuthError>` | - |
| `identity.principal` | `principal(session) -> Result<Principal<R>, AuthError>` | - |
| `identity.revoke_all` | `revoke_all(p: Principal<R>) -> Result<Int, AuthError>` | - |
| `identity.revoke_lineage` | `revoke_lineage(session) -> Result<Int, AuthError>` | - |
| `identity.verify` | `verify(email, secret) -> Result<Principal<R>, AuthError>` | - |
| `identity.verify_csrf` | `verify_csrf(session, token) -> Result<Session<R, Write>, AuthError>` | - |

### `print`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `print.print` | `print(value) -> Unit` | - |
| `print.write` | `write(value) -> Unit` | - |

### `random`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `random.int` | `int(max: Int) -> Int` | - |
| `random.next` | `next() -> Int` | - |

### `spawn`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `spawn.poll` | `poll(t: task) -> TaskStatus` | - |
| `spawn.spawn` | `spawn(name: String, args...) -> task` | - |

### `time`

| Verb | Signature | Ensures |
| --- | --- | --- |
| `time.now` | `now() -> Int` | - |


## Governed flags

The dangerous-operation flag inventory is sealed in `check/defaults.go`
(`check.GovernedFlags`) and is intentionally not duplicated here. That file is
the source of truth: a flag is refused until a human `.belay-policy` grant names
it, and the structural pin lives in `check/defaults_test.go`.
