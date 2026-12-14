-- The one file or folder a move was asked for, so a client can move it again.
ALTER TABLE groups ADD COLUMN path TEXT NOT NULL DEFAULT '';
