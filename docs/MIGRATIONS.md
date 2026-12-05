# Schema migrations — the deployment lane

The compiler **reads data; it does not evolve schemas.** Schema evolution is the
deployment's job, applied by its own sqlite tooling. The kernel and the
`go.sqlite` foreign are unchanged: they speak the same rows before and after a
migration. This is the honest-dialect seam applied to time — the database is a
deployment artifact, and so is its evolution.

The worked example lives at
[`testdata/redteam/report_stage/migrations/`](../testdata/redteam/report_stage/migrations)
(`001_init.sql` … `004_mirror_rating.sql`, a README, and the typed mapping),
verified by `cmd/belay/migrations_test.go`.

## The pattern

- **An ordered `migrations/` directory**: `001_name.sql`, `002_name.sql`, …,
  applied in **name order**.
- **A manifest**: a `schema_migrations` table (`name`, `applied_at`) the
  deployment tooling maintains. The applier skips every name already recorded,
  so a re-run applies only the new migrations.
- **Applied by the deployment, never by the compiler.** `belay check`/`run`/
  `build` never run a migration. A migration runner is a small deployment tool
  beside the service.

## The rules

1. **Append-only.** Never edit an applied migration: the manifest has recorded
   it, other environments have run it, and its meaning is now history. Need a
   new column? Add a new migration.
2. **Backfills are migrations too.** The `ensureCreatedAt` precedent: `ALTER
   TABLE … ADD COLUMN … DEFAULT …` (existing rows are valid immediately), then
   `UPDATE … WHERE <unset sentinel>` to fill history. Both are migrations.
3. **Every migration is re-run-safe or explicitly guarded.** SQLite has no
   `ADD COLUMN IF NOT EXISTS`, so the **manifest is the guard** for `ALTER`:
   an applied migration is skipped and the duplicate-column error can never
   fire. `UPDATE … WHERE <sentinel>` is naturally re-run-safe. (`CREATE TABLE
   IF NOT EXISTS` is safe by construction.)
4. **The manifest IS the recovery.** A migration that fails mid-apply leaves the
   completed ones recorded; a re-run resumes after them. The DB is always in a
   *named* state, never a half-applied mystery.

## The audit-hash implication

**Schema changes are data, not code.** The `go.sqlite` foreign's `.belay-audit`
hash covers the foreign's **code** and the declaration text, not the database's
column set. A migration does **not** change that hash and does **not** require a
re-audit — the audit answers "is the code the code you reviewed?", not "is the
schema the schema you shipped?".

What **does** change is the **typed mapping**: a new column becomes a new field
in the Belay route that reads the row, and that route is Belay code the checker
re-checks like any other. In the worked example, `004_mirror_rating.sql` mirrors
the new `rating` column into the row's `fields` JSON (the shape the generic
foreign exposes), and `student_rating.belay` gains `rating: row.rating`. The
foreign is untouched; the mapping is reviewed as code.

## The worked example (v1 → v2)

| File | What |
|---|---|
| `001_init.sql` | the v1 `students` table + `schema_migrations` + one v1 row |
| `002_add_rating.sql` | `ALTER TABLE students ADD COLUMN rating INTEGER NOT NULL DEFAULT 0` |
| `003_backfill_rating.sql` | `UPDATE students SET rating = 5 WHERE rating = 0` (re-run-safe) |
| `004_mirror_rating.sql` | `json_set(fields, '$.rating', json_object('i', rating))` — the mapping bridge |
| `student_rating.belay` | the typed mapping gaining `rating`, read through the unchanged route |

`TestMigrationsWorkedExample` applies the four in order, proves a re-run applies
nothing, checks the backfilled/mirrored row, and reads it through the same
`go.sqlite` foreign and scoped route — the doors stay green with no kernel
change and no foreign re-hash.
