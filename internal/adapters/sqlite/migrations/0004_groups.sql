-- A move someone asked for is one group: the activity line ("38 files to safe") follows it as one.
CREATE TABLE groups (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL,              -- fast | slow: where the files go
    name       TEXT NOT NULL DEFAULT '',   -- the one file or folder asked for
    files      INTEGER NOT NULL,
    bytes      INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);
ALTER TABLE jobs ADD COLUMN group_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN size INTEGER NOT NULL DEFAULT 0;
CREATE INDEX jobs_group ON jobs (group_id) WHERE group_id > 0;
