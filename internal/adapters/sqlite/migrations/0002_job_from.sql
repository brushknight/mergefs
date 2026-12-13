-- A verify after a rename through the merged folder remembers where the slow copy was, so a mismatch moves it back
-- (also after a restart) instead of marking it stale.
ALTER TABLE jobs ADD COLUMN from_path TEXT NOT NULL DEFAULT '';
