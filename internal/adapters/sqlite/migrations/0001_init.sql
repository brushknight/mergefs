-- The index: one row per file of the merged folder. The files on disk are the truth; this can be rebuilt by a scan
-- (the slow copies are then hashed again).
CREATE TABLE files (
    path             TEXT PRIMARY KEY,           -- relative to the branch root
    size             INTEGER NOT NULL,
    mtime            INTEGER NOT NULL,           -- nanoseconds
    blake3           BLOB,                       -- of the slow copy, once written and read back (or verified)
    on_fast          INTEGER NOT NULL DEFAULT 0,
    on_slow          INTEGER NOT NULL DEFAULT 0,
    slow_stale       INTEGER NOT NULL DEFAULT 0, -- the fast copy changed after the slow copy was made
    slow_verified_at INTEGER NOT NULL DEFAULT 0,
    pinned           INTEGER NOT NULL DEFAULT 0, -- a copy of the pins file on fast
    updated_at       INTEGER NOT NULL
);

CREATE TABLE jobs (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL,                   -- protect | verify | to_fast | to_slow
    path        TEXT NOT NULL,
    state       TEXT NOT NULL,                   -- queued | running | done | failed | cancelled
    priority    INTEGER NOT NULL,
    force       INTEGER NOT NULL DEFAULT 0,
    bytes_done  INTEGER NOT NULL DEFAULT 0,
    bytes_total INTEGER NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    started_at  INTEGER NOT NULL DEFAULT 0,
    finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX jobs_queue ON jobs (state, priority, id);
CREATE INDEX jobs_path ON jobs (path);
