-- 004_mirror_rating.sql — the typed-mapping bridge. The go.sqlite foreign
-- exposes a row's `fields` JSON, not physical columns; this mirrors the new
-- `rating` column INTO the JSON so the Belay mapping can read `row.rating`.
-- Re-run-safe: json_set is idempotent for this key.
UPDATE students SET fields = json_set(fields, '$.rating', json_object('i', rating));
