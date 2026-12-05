-- 003_backfill_rating.sql — backfills are migrations too, and are re-run-safe:
-- the WHERE clause only touches the unset sentinel (0), so applying it twice is
-- a no-op. (0 is the sentinel for "unrated"; a real 0 rating would be
-- indistinguishable — the worked example uses 0 = unset by convention.)
UPDATE students SET rating = 5 WHERE rating = 0;
