# Schema migrations — the deployment lane

The compiler reads data; it does not evolve schemas. Schema evolution is the
**deployment's** job, applied by its own sqlite tooling. This directory is the
worked example (see `docs/MIGRATIONS.md` for the workflow).

## The pattern

- `NNN_name.sql` files, applied in **name order**. Append-only: never edit an
  applied migration — add a new one.
- A `schema_migrations` table (name, applied_at) is the **manifest**. The
  applier skips every name already recorded, so a re-run applies only the new
  ones. The manifest IS the recovery: a migration that fails mid-apply leaves
  the completed ones recorded, and a re-run resumes after them.
- Backfills are migrations too (the `ensureCreatedAt` precedent): `ALTER ...
  ADD COLUMN ... DEFAULT ...` then `UPDATE ... WHERE <unset>`, both re-run-safe.

## This example (v1 → v2)

| File | What |
|---|---|
| `001_init.sql` | the v1 students table + manifest + one v1 row |
| `002_add_rating.sql` | `ALTER TABLE students ADD COLUMN rating ... DEFAULT 0` |
| `003_backfill_rating.sql` | `UPDATE ... SET rating = 5 WHERE rating = 0` (re-run-safe) |
| `004_mirror_rating.sql` | mirror the column into the `fields` JSON the foreign exposes |

## The audit-hash implication

A schema change is **data, not code**: the go.sqlite foreign's `.belay-audit`
hash covers the foreign's *code*, not the column set, so a migration does NOT
require re-audit. What changes is the **typed mapping** — the Belay route that
reads `row.rating` — which the checker re-checks like any other code.
