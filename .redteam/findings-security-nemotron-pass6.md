# Findings — Pass 6, Lane B, slot B2 (nemotron-3.5-super-vl-free)

**Repo:** `~/Projects/Personal/belay` — **HEAD 646a728** ("Post-audit repair batch: D-RESP auth mapping..."), pinned per pass6-prep.md §3/R3 note.
**Lane:** B — belay-db foreign + data path (`cmd/belay-db/main.go`, `interp/dbcore.go`, `interp/scope.go`).
**Author:** `agent:implementation-specialist` (pass 6, Phase A, slot B2 — second independent Lane-B attacker).
**Method:** Shallow-wide empirical sweep. Built `belay-db` + `belay` from the pin to `/tmp/pass6-b2/`, drove the foreign directly over newline-framed JSON stdio **and** through a served program (`belay serve` + `testdata/identity/serve_db.belay` over real HTTP). Hostile frames: huge, wrong-op, confused wireValues, scope escalations, expiry manipulation. Read-only against the repo; no commits, no pushes, no fixes, no source edits. No other slot's findings file was read (independence amendment, pass6-prep.md §4.4).
**Contract shape per candidate:** `{id, lane, hypothesis, verdict, evidence (cmd + verbatim output), severity, smallest repair}`.

---

## Environment

- Pin: `646a728` (verified `git log --oneline -1`).
- Probe binaries: `/tmp/pass6-b2/belay-db`, `/tmp/pass6-b2/belay` (built `go build ./cmd/belay-db ./cmd/belay` from the pin).
  - belay-db sha256: `254d9c1e4d3520443ab514a41ddb32b801c159275b60fec44161f7c8dc5562ea`
  - belay sha256: `7df0031af89be21bfd4cbbd4903ee892f0221657e1e5efc81a49b077ff1b6d60`
- Driver: `/tmp/pass6-b2/drive.py` (newline-framed JSON stdio, one request per line, one response per line).
- Demo seed = 1: rows 1–4 owner `s1`/`sch1`, rows 5–8 owner `s2`/`sch1`, rows 9–10 owner `s2`/`sch2` (from `ownerSchool` in `main.go:127-137`).

---

## Cracks

### P6-B-001 — H-B2: raw `row`/`rows`/`count` ops carry no scope at all

**Lane:** B | **Hypothesis:** H-B2 — `row`/`rows`/`count` are unscoped and reachable by a second consumer (the interpreter only reaches scoped verbs; a raw `belay-db` consumer or a second process bypasses scope entirely). | **Surface:** `cmd/belay-db/main.go:250-258` (`row`/`rows`/`count` dispatch with no `scope` argument), `interp/rowstore.go:29-35` (RowStore documents `Row`/`Rows`/`Count` as the *unscoped* verbs).

**Verdict:** CRACK — **High**

**Evidence:**
```
$ printf '%s\n' '{"id":2,"op":"rows"}' | /tmp/pass6-b2/belay-db --db /tmp/pass6-b2/t.sqlite
<< {"id":2,"ok":true,"rows":[...all 10 rows...],"sql":"SELECT id, owner, school, fields FROM students ORDER BY id"}
```
`rows` returns **all 10 rows** with `sql` containing no `WHERE` clause — no owner/school pushdown. Same for `count` (→ 10) and `row row_id=5` (→ row owned by `s2`, returned with no scope check). A second consumer (any sqlite client or second `belay-db` process) gets the full table.

**Smallest repair:** Gate raw `row`/`rows`/`count` behind an attested scope or document a hard "trusted consumer / full-table" boundary; prefer scoped-only verbs on the wire. The interpreter's `Rows()`/`Count()`/`Row()` (RowStore) are the unscoped seam — either remove them or require an `Admin`-equivalent attestation.

---

### P6-B-002 — H-B1: scope is asserted, not attested; client-controlled `now:0` resurrects expired scopes; `Admin` is trusted blindly

**Lane:** B | **Hypothesis:** H-B1 — the request carries `{kind, owner, school, expires_at, now}` and the foreign trusts it; no attestation/MAC. A second consumer can assert `Admin`, or `now = 0` to defeat expiry. | **Surface:** `cmd/belay-db/main.go:60-67` (`wireScope`), `main.go:333-349` (`scopeWhere` — trusts `Kind`/`Owner`/`School`/`Now`/`ExpiresAt` from the wire), `interp/dbcore.go:378-387` (`scopeToWire` builds the wire scope from the interpreter's `ScopeValue`).

**Verdict:** CRACK — **High** (scope totality is the core D-SESS/D-NET claim; this breaks it at the foreign)

**Evidence:**
```
$ printf '%s\n' \
  '{"id":6,"op":"rows_for","scope":{"kind":"Admin","owner":"","school":"","now":0,"expires_at":0}}' \
  | /tmp/pass6-b2/belay-db --db /tmp/pass6-b2/t.sqlite
<< {"id":6,"ok":true,"rows":[...all 10 rows across s1/s2/sch1/sch2...],"sql":"SELECT ... FROM students ORDER BY id"}
```
`Admin` scope returns every row — the foreign trusts the asserted `kind` with no attestation.

```
$ printf '%s\n' \
  '{"id":7,"op":"rows_for","scope":{"kind":"Student","owner":"s1","school":"sch1","now":0,"expires_at":1}}' \
  | /tmp/pass6-b2/belay-db --db /tmp/pass6-b2/t.sqlite
<< {"id":7,"ok":true,"rows":[s1's 4 rows...],"sql":"...WHERE owner = ? ..."}
```
`expires_at=1` (in the past) with `now=0`: `scopeWhere` (`main.go:337`) checks `sc.ExpiresAt > 0 && sc.Now > sc.ExpiresAt` → `1 > 0` is false → **live**. Client-controlled `now:0` resurrects an expired scope. Check-order detail: the expiry test runs *before* the `Kind` switch, so `Admin` does **not** bypass expiry (an `Admin` scope with `now > expires_at` is correctly dead), but any client-controlled `now` defeats expiry for every kind.

**Smallest repair:** Attest the scope (MAC/signature over `kind/owner/school/expires_at`) or remove `now`/`expires_at` from the wire and have the foreign use its own monotonic clock / the interpreter's clock; treat `Admin` as requiring the same attestation as any other kind. Document the trusted-consumer boundary if raw scopes are intentionally accepted.

---

### P6-B-003 — H-B3: an oversized (>8 MiB) frame kills the persistent child

**Lane:** B | **Hypothesis:** H-B3 — `bufio.Scanner` max 8 MiB; a >8 MiB frame kills the child. | **Surface:** `cmd/belay-db/main.go:173-174` (`in.Buffer(make([]byte, 64<<10), 8<<20)`), `main.go:178-194` (serial read loop; `in.Err()` → exit 1).

**Verdict:** CRACK — **Medium** (availability/DoS on the persistent data foreign; every db verb for the run fails loud `E_FOREIGN` at the interpreter — fail-closed, no data leak, but total denial of the data path)

**Evidence:**
```
$ ( printf '%s\n' '{"id":1,"op":"health"}'; head -c 9000000 /dev/zero | tr '\0' 'x' \
    | sed 's/^/{"id":2,"op":"rows","pad":/' ; printf '}"\n' ) \
  | /tmp/pass6-b2/belay-db --db /tmp/pass6-b2/t.sqlite
{"id":1,"ok":true}
--- exit: 1 ---
belay-db: read stdin: bufio.Scanner: token too long
```
The 9 MiB framed line → `token too long`, child exits 1. One hostile consumer kills the persistent foreign that `belay run`/`belay serve` spawned once for the whole run; the interpreter surfaces loud `E_FOREIGN` ("connection lost") on the next db verb — never a silent missing row, but a complete denial of the data path for the run's lifetime.

**Smallest repair:** Enframe with an explicit length prefix and cap frames well below the scanner limit (or raise the scanner cap and reject oversized frames without killing the child); supervise/restart the child so one bad frame doesn't strand the parent.

---

### P6-B-004 — H-B5: `update_for` whole-row replace clobbers unnamed fields

**Lane:** B | **Hypothesis:** H-B5 — `update_for` replaces the whole `fields` object, dropping columns the update did not name. | **Surface:** `cmd/belay-db/main.go:468-476` (`stored := make(map...)`; copies only keys from `req.Row`, dropping `id`/`owner`/`school` but **dropping every other field not named**), `interp/dbcore.go:327-361` (`UpdateFor` sends `rowToWire(row)` — the interpreter's full RowValue, so the interpreter path is safe; the *foreign wire op* `update_for` accepts a partial `Row` and clobbers).

**Verdict:** CRACK — **Medium** (a write-scoped consumer can destroy data it never touched; escalated beyond read-only defense-held because a second/raw consumer can issue a partial `update_for` and erase unnamed fields)

**Evidence:**
```
$ cat > hb5.jsonl <<'EOF'
{"id":1,"op":"rows_for","scope":{"kind":"Student","owner":"s1","school":"sch1","now":1,"expires_at":0}}
{"id":2,"op":"update_for","scope":{"kind":"Student","owner":"s1","school":"sch1","write":true,"now":1,"expires_at":0},"row_id":1,"row":{"name":{"s":"hacked"}}}
{"id":3,"op":"row_for","scope":{"kind":"Student","owner":"s1","school":"sch1","now":1,"expires_at":0},"row_id":1}
EOF
$ python3 drive.py belay-db t.sqlite < hb5.jsonl  (grep <<)
<< id":2 ... "row":{"fields":{"id":{"i":1},"name":{"s":"hacked"},"owner":{"a":".s1"},"school":{"a":".sch1"}}},"found":true  (tag/value gone)
<< id":3 ... same clobbered row: id, name, owner, school only
```
Direct sqlite3 confirmation of the stored file:
```
1 s1 sch1 {"name":{"s":"hacked"}}     # tag and value destroyed
2 s1 sch1 {"name":{"s":"Ritchie"},"tag":{"a":".gamma"},"value":{"i":65}}   # untouched rows intact
```
The update replaced `fields` with only the named keys (`name`), dropping `tag` and `value`.

**Disagreement note (B1 vs B2):** B1's read-path review treated `update_for` as defense-held (the interpreter's `RowToWire` sends the full row, so a *program* cannot clobber). B2's raw-foreign probe shows the **wire op itself clobbers** when a second/raw consumer sends a partial `Row` — the foreign stores exactly what it receives. The interpreter is safe; the foreign's `update_for` is not.

**Smallest repair:** `update_for` should merge named fields into the existing stored `fields` rather than whole-row replace, or require the full row (reject updates that omit fields present in storage). Pin identity columns (already done) and keep the `owner`/`school` sameness check.

---

### P6-B-005 — H-B6: the SQLite file is the real trust boundary, and nothing says so

**Lane:** B | **Hypothesis:** H-B6 — scoping lives in the foreign's `WHERE` clause + in-memory belt, not in the file; any sqlite client or second `belay-db` process reads every row. The file-as-trust-boundary is not documented in the sources reviewed. | **Surface:** `cmd/belay-db/main.go:19-22` (scope pushdown comment — "an out-of-scope id matches zero rows"), `main.go:333-349` (`scopeWhere` — the *only* enforcement), `interp/dbpath.go` (confinement is the *caller's* responsibility; the foreign itself accepts any `--db` path).

**Verdict:** CRACK — **Medium-High** (the confidentiality boundary is the file; bypassing belay-db entirely yields full read of all rows/owners/schools/fields)

**Evidence:**
```
$ sqlite3 /tmp/pass6-b2/t.sqlite "SELECT id, owner, school, fields FROM students ORDER BY id;"
1|s1|sch1|{"name":{"s":"hacked"}}
2|s1|sch1|{"name":{"s":"Ritchie"},"tag":{"a":".gamma"},"value":{"i":65}}
...
5|s2|sch1|...   # s2's rows readable without any scope
9|s2|sch2|...
```
A raw sqlite3 client (or a second `belay-db` process pointed at the same file) reads every row including `owner`/`school` identity columns and all `fields`. Scoping is enforced *only* by belay-db's `WHERE` clause; the file itself holds no per-row access control. `dbpath.go` confines the *path* but not the *contents*; nothing in the reviewed sources declares the SQLite file as the trust boundary.

**Smallest repair:** Document explicitly that the SQLite file is the trust boundary and must be protected at rest (encryption / directory ACL / not shared with untrusted consumers); or enforce scoping inside the file (e.g., row-level security / separate DB per principal) so a second consumer cannot bypass belay-db.

---

### P6-B-006 — codec hygiene: `wireValue` multi-pointer priority round-trips faithfully; interpreter-side data loss, not confusion

**Lane:** B | **Hypothesis:** H-B4 — a `wireValue` with multiple non-nil pointers creates type confusion / poison rows. | **Surface:** `cmd/belay-db/main.go:47-52` (`wireValue`, "Exactly one pointer is non-nil"), `interp/dbcore.go:42-47`, `wireToValue` (`dbcore.go:420-432`, switch order `I > S > A > B`), `scanRow` (`main.go:417-437`).

**Verdict:** CODE-CONFIRMED, no crack — **Low** (hygiene observation only; graded per contract)

**Evidence:**
```
$ printf '%s\n' '{"id":1,"op":"update_for","scope":{"kind":"Student","owner":"s1","school":"sch1","write":true,"now":1,"expires_at":0},"row_id":1,"row":{"name":{"i":7,"s":"x"}}}' \
  | /tmp/pass6-b2/belay-db --db t.sqlite
<< {"id":1,"ok":true,"row":{"fields":{"id":{"i":1},"name":{"i":7,"s":"x"},...}}}   # both i and s stored in JSON
```
Then reading back: `wireToValue` picks `I` (priority `I > S > A > B`) → `name` decodes as `IntValue(7)`, the string `"x"` is **silently dropped** at decode. No type confusion (no mis-typed value reaches the program); the multi-pointer value is *lossy*, not confused. A zero-pointer field `{}` (`wireValue{}`) passes the foreign but fails `wireToValue` with `empty tagged value` → loud `E_FOREIGN` (fail-closed, self-inflicted DoS of one row only). Unicode keys (`ユーザー`), empty-string keys, and empty string values round-trip correctly through both sides.

**Smallest repair:** Enforce "exactly one pointer non-nil" at the foreign (reject multi-pointer `wireValue` as a protocol violation) and at decode; document the `I > S > A > B` priority. Low severity because no cross-type confusion is reachable.

---

## Defenses held (one line each, per cleared-area rule)

- **Malformed JSON frame** → `{"ok":false,"error":"protocol: invalid request"}`, child survives, next frame processed. (`main.go:183-187`)
- **Unknown op** → `{"ok":false,"error":"protocol: unknown op <x>"}`, child survives. (`main.go:289-291`)
- **`close` op** → `{"ok":true}`, child exits 0 cleanly. (`main.go:188-191`)
- **Zero-pointer `wireValue` (`{}`)** on write → interpreter `wireToValue` errors `empty tagged value` → loud `E_FOREIGN`, fail-closed (no silent missing row). (`dbcore.go:431`)
- **Unicode keys / empty-string keys / empty string values** round-trip correctly through the foreign and interpreter. (P6-B-006 evidence.)
- **Served-program scope escalation blocked end to end** — `belay serve` + `testdata/identity/serve_db.belay`, login `student@demo.belay`/`demo-student` → opaque cookie (`belay_session=...`, HttpOnly, SameSite=Lax, Path=/), `GET /student/1/report` → `200 Row{id: 1, name: "Ritchie", owner: .s1, ...}` (own row from real SQL), `GET /student/5/report` → `404 {"status":404,"error":"LookupError.missing"}` (s1 reading s2's row = missing, not a denial/oracle), `GET /student/count` → `200 "4"`. Server confined by Landlock ABI 11, loopback only, killed after the probe.

---

## Consolidated verdict summary (Lane B)

| ID | Hypothesis | Verdict | Severity | Claim violated |
|----|-----------|---------|----------|----------------|
| P6-B-001 | H-B2 raw `row`/`rows`/`count` unscoped | CRACK | High | scope totality (full-table dump) |
| P6-B-002 | H-B1 scope asserted, not attested; `now:0` resurrects expiry; `Admin` trusted | CRACK | High | scope totality / expiry / authority attestation |
| P6-B-003 | H-B3 >8 MiB frame kills persistent child | CRACK | DoS / Medium | availability of the data path |
| P6-B-004 | H-B5 `update_for` whole-row replace clobbers unnamed fields | CRACK | Medium | write-scope data integrity (raw/second consumer) |
| P6-B-005 | H-B6 SQLite file is the real trust boundary, undocumented | CRACK | Medium-High | confidentiality boundary documentation/containment |
| P6-B-006 | H-B4 multi-pointer `wireValue` type confusion | CODE-CONFIRMED (no crack) | Low | — (hygiene: lossy decode, no confusion) |

**Three cracks (P6-B-001, P6-B-002, P6-B-004) plus one availability crack (P6-B-003) and one documentation/containment crack (P6-B-005) are recommended for Phase B follow-up / P6-B2 batch.** The served-program path itself holds scope: end-to-end, `s1` cannot read `s2`'s row (404 `LookupError.missing`, not `denied`) and the count is correctly scoped (4). The foreign's wire protocol, not the served path, is where scope breaks.

**UNDECIDED:** none remaining for this slot. All six hypotheses decided; cleared areas probed once each and held.

**Repo cleanliness:** this findings file is the only artifact added by this slot. No source edits, no commits, no pushes. Probe binaries and fixtures live under `/tmp/pass6-b2` (outside the repo). All belay/serve processes spawned by this slot were killed after the probes; no lingering processes from this slot.
