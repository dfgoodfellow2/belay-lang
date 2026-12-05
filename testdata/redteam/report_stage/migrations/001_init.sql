-- 001_init.sql — the v1 R2-era students table.
-- Append-only: an applied migration is never edited. To change it, add a new
-- numbered migration.
CREATE TABLE IF NOT EXISTS schema_migrations (
  name       TEXT PRIMARY KEY,
  applied_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS students (
  id     INTEGER PRIMARY KEY,
  owner  TEXT NOT NULL,
  school TEXT NOT NULL,
  fields TEXT NOT NULL DEFAULT '{}'
);

-- One v1 row (no rating yet).
INSERT OR IGNORE INTO students (id, owner, school, fields)
VALUES (1, 's1', 'sch1', '{"name":{"s":"Ada"},"value":{"i":10}}');
