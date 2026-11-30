# Lane B — belay-db foreign and data path (pass 6, slot B1)

- Slot: B1
- Model: beam-free
- Lane: B
- Pin: HEAD 646a72886ac5a13ccf889a7fe168b38bd9472da8
- Surface probed: `cmd/belay-db/main.go`, `interp/dbcore.go`, `interp/rowstore.go`, `interp/dbpath.go`, docs/GRAMMAR.md
- Probe method: direct stdio (framed JSON) against a built `/tmp/opencode/belay-db` binary driving a real SQLite file. The served-program path (`testdata/identity/serve_db.belay` / `serve_project_db.belay`) was NOT driven this slot — see escalation question at the end.

## Findings

### P6-B-001
- id: P6-B-001
- lane: B
- hypothesis: H-B1 — scope is asserted, not attested (a second consumer can send Admin/now:0)
- verdict: CONFIRMED
- surface: `cmd/belay-db/main.go:333-349` (`scopeWhere`), `wireScope` (lines 60-67); `interp/dbcore.go:378-387` (`scopeToWire`)
- claim attacked: "The WHERE clause is the authority; the in-memory filter is the belt" (docs/GRAMMAR.md:3410-3415) implies scope totality, but the scope travels as plain JSON with no attestation/MAC.
- evidence:
  - cmd: `printf '{"id":1,"op":"rows_for","scope":{"kind":"Admin"}}\n' | /tmp/opencode/belay-db --db /tmp/opencode/dbtest/test.sqlite --seed 1`
    observed: `{"id":1,"ok":true,"rows":[...10 rows...],"sql":"SELECT id, owner, school, fields FROM students ORDER BY id"}`
  - cmd: `printf '{"id":2,"op":"rows_for","scope":{"kind":"Student","owner":"s1","expires_at":1,"now":0}}\n' | /tmp/opencode/belay-db --db ...`
    observed: `{"id":2,"ok":true,"rows":[...4 rows for s1...]}` — expiry defeated because `scopeWhere` checks `sc.Now > sc.ExpiresAt` and `0 > 1` is false.
  - cmd: `printf '{"id":3,"op":"rows_for","scope":{"kind":"Student","owner":"s1","expires_at":9999999999999,"now":0}}\n'` → all of s1's rows returned; a second consumer asserts `kind=Admin` or `now=0` freely.
- severity: HIGH
- smallest repair: Document the trusted-consumer boundary (belay-db trusts its caller) OR MAC-bind the scope to the interpreter's minted principal; minimally, state in docs/GRAMMAR.md and an AUTH-AUDIT-style note that belay-db trusts its caller and the SQLite file is the real trust boundary.

### P6-B-002
- id: P6-B-002
- lane: B
- hypothesis: H-B2 — rows/row/count are unscoped and reachable by a second consumer
- verdict: CONFIRMED
- surface: `cmd/belay-db/main.go:247-258` (`dispatch`: `row`/`rows`/`count` carry no scope param)
- claim attacked: "an out-of-scope read is the same answer as a missing row" (rowstore.go:20-24) — but the raw verbs bypass scope entirely.
- evidence:
  - cmd: `printf '{"id":1,"op":"rows"}\n{"id":2,"op":"row","row_id":5}\n{"id":3,"op":"count"}\n' | /tmp/opencode/belay-db --db /tmp/opencode/dbtest/test.sqlite --seed 1`
    observed: `{"id":1,"ok":true,"rows":[...10 rows...],...}` then `{"id":2,"ok":true,"row":{"fields":{"id":{"i":5},...}},...}` then `{"id":3,"ok":true,"count":10,...}`.
  - No scope field exists on these ops; any process with the db path reads every row.
- severity: HIGH
- smallest repair: Gate raw verbs behind the trusted-consumer boundary or document them as admin-only ops; consider removing `row`/`rows`/`count` from the foreign protocol (the interpreter's RowStore already distinguishes scoped from unscoped at the verb layer, but the foreign exposes both).

### P6-B-003
- id: P6-B-003
- lane: B
- hypothesis: H-B3 — an 8 MiB frame kills the child
- verdict: CONFIRMED
- surface: `cmd/belay-db/main.go:173-174` (`bufio.Scanner` 8 MiB cap), `main.go:195-198` (exit on read error)
- claim attacked: persistent child stays alive across requests; a crashed/protocol-violating child is a loud E_FOREIGN (docs/GRAMMAR.md:3405-3408).
- evidence:
  - cmd: `python3 -c "print('{\"id\":1,\"op\":\"health\",\"pad\":\"'+'a'*(9*1024*1024)+'\"}')" > /tmp/opencode/dbtest/big.txt; /tmp/opencode/belay-db --db /tmp/opencode/dbtest/test.sqlite < /tmp/opencode/dbtest/big.txt; echo "EXIT=$?"`
    observed: `belay-db: read stdin: bufio.Scanner: token too long` and `EXIT=1`.
  - The child exits on an oversized frame; the interpreter's `call()` sees connection lost → `shutdownLocked` → `E_FOREIGN`.
- severity: MEDIUM
- smallest repair: Treat an oversized frame as a protocol error (emit an error response or skip the line) without terminating the process; or document the 8 MiB limit and have the interpreter bound request size. At minimum, make the limit a documented contract.

### P6-B-004
- id: P6-B-004
- lane: B
- hypothesis: H-B4 — fields can carry a multi-pointer wireValue (type confusion)
- verdict: CONFIRMED
- surface: `cmd/belay-db/main.go:44-52` (`wireValue`), `interp/dbcore.go:420-432` (`wireToValue` precedence I>S>A>B), `main.go:417-437` (`scanRow`)
- claim attacked: "wireValue is one tagged language value. Exactly one pointer is non-nil" (main.go:44-46) — enforced by convention only.
- evidence:
  - cmd: `printf '{"id":1,"op":"update_for","scope":{"kind":"Admin","write":true},"row_id":1,"row":{"name":{"i":999,"s":"INJECTED"}}}\n{"id":2,"op":"row_for","scope":{"kind":"Admin"},"row_id":1}\n' | /tmp/opencode/belay-db --db /tmp/opencode/dbtest/test.sqlite --seed 1`
    observed: `{"id":1,"ok":true,"row":{"fields":{"id":{"i":1},"name":{"i":999,"s":"INJECTED"},...}},...}` then `{"id":2,...,"name":{"i":999,"s":"INJECTED"},...}` — the multi-pointer value is stored and echoed verbatim; the interpreter's `wireToValue` would read it as IntValue 999, silently dropping the string.
  - cmd: `printf '{"id":1,"op":"update_for","scope":{"kind":"Admin","write":true},"row_id":1,"row":{"name":{}}}\n...'` → stored `{"name":{}}`; the interpreter's `wireToValue` returns "empty tagged value" → `setErr` → E_FOREIGN (a poison row can take down a run).
- severity: MEDIUM
- smallest repair: Reject multi-pointer and zero-pointer wireValues at unmarshal time in both the foreign (custom UnmarshalJSON on wireValue) and the interpreter (custom UnmarshalJSON on dbWireValue), so a malformed or hostile value never crosses the seam.

### P6-B-005
- id: P6-B-005
- lane: B
- hypothesis: H-B5 — update_for clobbers unnamed fields
- verdict: DEFENSE-HELD (usability note)
- surface: `cmd/belay-db/main.go:468-475` (stored built only from req.Row keys); `interp/scratchdb.go:113-131` (ScratchDB.Update replaces the whole row); `interp/rowstore.go:45` ("UpdateFor replaces an in-scope row's fields")
- claim attacked: none — behavior is consistent with the RowStore contract ("replaces").
- evidence:
  - cmd: `printf '{"id":1,"op":"update_for","scope":{"kind":"Admin","write":true},"row_id":1,"row":{"name":{"s":"ONLY_NAME"}}}\n{"id":2,"op":"row_for","scope":{"kind":"Admin"},"row_id":1}\n' | /tmp/opencode/belay-db --db /tmp/opencode/dbtest/t2.sqlite --seed 1`
    observed: after update, row 1 has only `name` plus the pinned `id`/`owner`/`school`; `tag` and `value` are gone.
  - This matches ScratchDB.Update (whole-row replace) and the RowStore doc comment, so it is by design, not a crack. However, a program that passes a partial Row (e.g. only the changed field) silently loses the other fields. The foreign also drops `id`/`owner`/`school` from the stored map and re-adds them from the SQL columns on read, which keeps identity pinned.
- severity: LOW (usability footgun, not a security crack)
- smallest repair: No code change needed for security. Document merge-vs-replace semantics in docs/GRAMMAR.md (and the RowStore seam doc) so callers know update_for is a full replacement and must round-trip all fields; optionally add a "patch" verb later.

### P6-B-006
- id: P6-B-006
- lane: B
- hypothesis: H-B6 — the SQLite file is the real trust boundary, and nothing says so
- verdict: CONFIRMED (doc gap)
- surface: `docs/GRAMMAR.md:3410-3436` (confinement/scope pushdown described); `cmd/belay-db/main.go` (no encryption/row-level security); `interp/dbpath.go` (path confinement only)
- claim attacked: the docs describe scope pushdown and file confinement but never state that the SQLite file itself is readable by any sqlite client and that scope enforcement is foreign-side only.
- evidence:
  - cmd: `sqlite3 /tmp/opencode/dbtest/t2.sqlite "SELECT id,owner,school FROM students;"`
    observed: `1|s1|sch1` … `10|s2|sch2` — all rows including owner/school readable by any process with filesystem read access, bypassing scope entirely.
  - grep of docs/ and interp/ for "trust boundary"/"second consumer"/"file access" (excluding vendor) returned only authcore/AUTH-AUDIT.md and the policy-resolver note; no data-plane equivalent exists.
- severity: MEDIUM (documentation/contract gap; the mechanism is by design, the missing statement is the crack)
- smallest repair: Add a "trusted consumer / the file is the trust boundary" section to docs/GRAMMAR.md (and an AUTH-AUDIT.md-style note for the data plane) stating that file read access = full data access, that scope lives in the foreign's WHERE clause, and that deployment must confine the file via filesystem permissions/Landlock. Optionally cross-reference belay-db's trusted-caller assumption.

## Escalation / incomplete

- The served-program path (testdata/identity/serve_db.belay, serve_project_db.belay with granted policy) was NOT driven this slot; only the foreign was driven directly over stdio. End-to-end scope-escalation through `belay serve` (a second consumer asserting Admin over HTTP) is UNDECIDED/incomplete and should be escalated as a follow-up question: does the serve binder re-apply scope, or does a crafted request parameter ever reach the foreign's scope? Also UNDECIDED: whether H-B4's poison row (empty `{}`) actually surfaces as E_FOREIGN through a real `belay run` (interpreter path), and whether H-B1's `now=0` expiry bypass is reachable through the interpreter's `scopeToWire` (which always sets Now=nowMillis) — i.e. is the scope bypass only reachable by a second consumer, or can a program influence `now`? These need a served-run probe.

## Defenses held (one line each)

- Out-of-scope/expired `row_for` returns missing-like (empty/false), no existence oracle (rowstore.go:42-44; foreign `scopeWhere` live=false path).
- Identity columns (`id`/`owner`/`school`) are pinned on update: scanRow overwrites them from SQL columns, and update_for drops them from the stored map (main.go:433-435, 471-473).
- SQL injection inexpressible: all values bind as parameters (main.go:371, 406, 487).
- Frame limit exists (8 MiB) and is enforced (main.go:173-174) — it kills the child rather than silently truncating.