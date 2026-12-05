-- 002_add_rating.sql — the ALTER precedent (ensureCreatedAt): add a column with
-- a default so existing rows are valid immediately. SQLite has no
-- `ADD COLUMN IF NOT EXISTS`; the manifest (schema_migrations) is the re-run
-- guard: an applied migration is skipped, so the duplicate-column error can
-- never fire on a re-run.
ALTER TABLE students ADD COLUMN rating INTEGER NOT NULL DEFAULT 0;
