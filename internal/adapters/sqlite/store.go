// Package sqlite is the index adapter: files and jobs in SQLite (WAL, one writer), migrations embedded.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the driver: pure Go

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Store implements out.FileStore.
type Store struct{ db *sql.DB }

var _ out.FileStore = (*Store)(nil)

// Open opens (or makes) the database at path and brings its schema up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(ON)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; reads are short
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		base := strings.TrimPrefix(name, "migrations/")
		v, err := strconv.Atoi(strings.SplitN(base, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ?`, v).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, v, time.Now().Unix()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}

const fileCols = `path, size, mtime, blake3, on_fast, on_slow, slow_stale, slow_verified_at, pinned, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanFile(r scanner) (domain.File, error) {
	var f domain.File
	err := r.Scan(&f.Path, &f.Size, &f.MtimeNs, &f.Blake3, &f.OnFast, &f.OnSlow, &f.SlowStale, &f.SlowVerifiedAt, &f.Pinned, &f.UpdatedAt)
	if len(f.Blake3) == 0 {
		f.Blake3 = nil
	}
	return f, err
}

// File reads one record.
func (s *Store) File(ctx context.Context, path string) (domain.File, bool, error) {
	f, err := scanFile(s.db.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE path = ?`, path))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.File{}, false, nil
	}
	return f, err == nil, err
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func putFile(ctx context.Context, e execer, f domain.File) error {
	var b3 any
	if f.Blake3 != nil {
		b3 = f.Blake3
	}
	_, err := e.ExecContext(ctx, `INSERT INTO files (`+fileCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET size = excluded.size, mtime = excluded.mtime, blake3 = excluded.blake3,
		on_fast = excluded.on_fast, on_slow = excluded.on_slow, slow_stale = excluded.slow_stale,
		slow_verified_at = excluded.slow_verified_at, pinned = excluded.pinned, updated_at = excluded.updated_at`,
		f.Path, f.Size, f.MtimeNs, b3, f.OnFast, f.OnSlow, f.SlowStale, f.SlowVerifiedAt, f.Pinned, f.UpdatedAt)
	return err
}

// PutFile inserts or replaces a record.
func (s *Store) PutFile(ctx context.Context, f domain.File) error { return putFile(ctx, s.db, f) }

// DeleteFile removes one record.
func (s *Store) DeleteFile(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE path = ?`, path)
	return err
}

// under is the WHERE clause for dir and everything inside it, as a range over the primary key: '/' + 1 is '0'.
func under(dir string) (string, []any) {
	if dir == "" {
		return "1", nil
	}
	return `(path = ? OR (path >= ? AND path < ?))`, []any{dir, dir + "/", dir + "0"}
}

func (s *Store) files(ctx context.Context, q string, args ...any) ([]domain.File, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var fs []domain.File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		fs = append(fs, f)
	}
	return fs, rows.Err()
}

// FilesUnder lists dir and everything inside it.
func (s *Store) FilesUnder(ctx context.Context, dir string) ([]domain.File, error) {
	w, args := under(dir)
	return s.files(ctx, `SELECT `+fileCols+` FROM files WHERE `+w+` ORDER BY path`, args...)
}

// FilesIn lists the files directly in dir.
func (s *Store) FilesIn(ctx context.Context, dir string) ([]domain.File, error) {
	if dir == "" {
		return s.files(ctx, `SELECT `+fileCols+` FROM files WHERE instr(path, '/') = 0 ORDER BY path`)
	}
	return s.files(ctx, `SELECT `+fileCols+` FROM files WHERE path >= ? AND path < ? AND instr(substr(path, ?), '/') = 0 ORDER BY path`,
		dir+"/", dir+"0", len(dir)+2)
}

// Counts sums up the files under dir.
func (s *Store) Counts(ctx context.Context, dir string) (domain.Counts, error) {
	var c domain.Counts
	w, args := under(dir)
	err := s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(on_fast), 0),
		coalesce(sum(on_slow AND NOT slow_stale AND blake3 IS NOT NULL), 0), coalesce(sum(size), 0),
		coalesce(sum(CASE WHEN on_fast THEN size ELSE 0 END), 0),
		coalesce(sum(CASE WHEN on_slow AND NOT slow_stale AND blake3 IS NOT NULL THEN size ELSE 0 END), 0),
		coalesce(sum(pinned), 0)
		FROM files WHERE `+w, args...).Scan(&c.Files, &c.OnFast, &c.OnSlow, &c.Bytes, &c.FastBytes, &c.SlowBytes, &c.Pinned)
	return c, err
}

// MovePath renames the records of a file or a folder.
func (s *Store) MovePath(ctx context.Context, from, to string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE files SET path = ? WHERE path = ?`, to, from); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE files SET path = ? || substr(path, ?) WHERE path >= ? AND path < ?`,
		to, len(from)+1, from+"/", from+"0"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET path = ? || substr(path, ?) WHERE state NOT IN ('queued', 'running') AND (path = ? OR (path >= ? AND path < ?))`,
		to, len(from)+1, from, from+"/", from+"0"); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteUnder removes the records of path and everything under it.
func (s *Store) DeleteUnder(ctx context.Context, path string) error {
	w, args := under(path)
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE `+w, args...)
	return err
}

const jobCols = `id, kind, path, from_path, group_id, size, state, force, bytes_done, bytes_total, error, created_at, started_at, finished_at`

func scanJob(r scanner) (domain.Job, error) {
	var j domain.Job
	err := r.Scan(&j.ID, &j.Kind, &j.Path, &j.From, &j.Group, &j.Size, &j.State, &j.Force, &j.BytesDone, &j.BytesTotal, &j.Error, &j.CreatedAt, &j.StartedAt, &j.FinishedAt)
	return j, err
}

func (s *Store) jobs(ctx context.Context, q string, args ...any) ([]domain.Job, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	js := []domain.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		js = append(js, j)
	}
	return js, rows.Err()
}

// AddJob inserts a job and returns its id.
func (s *Store) AddJob(ctx context.Context, j domain.Job) (int64, error) {
	r, err := s.db.ExecContext(ctx, `INSERT INTO jobs (kind, path, from_path, group_id, size, state, priority, force, bytes_done, bytes_total, error, created_at, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.Kind, j.Path, j.From, j.Group, j.Size, j.State, j.Kind.Priority(), j.Force, j.BytesDone, j.BytesTotal, j.Error, j.CreatedAt, j.StartedAt, j.FinishedAt)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func saveJob(ctx context.Context, e execer, j domain.Job) error {
	_, err := e.ExecContext(ctx, `UPDATE jobs SET state = ?, bytes_done = ?, bytes_total = ?, error = ?, started_at = ?, finished_at = ? WHERE id = ?`,
		j.State, j.BytesDone, j.BytesTotal, j.Error, j.StartedAt, j.FinishedAt, j.ID)
	return err
}

// SaveJob saves a job's state and progress.
func (s *Store) SaveJob(ctx context.Context, j domain.Job) error { return saveJob(ctx, s.db, j) }

// Job reads one job.
func (s *Store) Job(ctx context.Context, id int64) (domain.Job, bool, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	return j, err == nil, err
}

// Jobs lists jobs, newest first.
func (s *Store) Jobs(ctx context.Context, f out.JobFilter) ([]domain.Job, error) {
	q := `SELECT ` + jobCols + ` FROM jobs WHERE 1`
	var args []any
	if len(f.States) > 0 {
		q += ` AND state IN (?` + strings.Repeat(`, ?`, len(f.States)-1) + `)`
		for _, st := range f.States {
			args = append(args, st)
		}
	}
	if f.Group != 0 {
		q += ` AND group_id = ?`
		args = append(args, f.Group)
	}
	if f.Under != "" {
		w, a := under(f.Under)
		q += ` AND ` + w
		args = append(args, a...)
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	return s.jobs(ctx, q, args...)
}

// NextJob is the queued job to run next.
func (s *Store) NextJob(ctx context.Context) (domain.Job, bool, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE state = 'queued' ORDER BY priority, id LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return j, false, nil
	}
	return j, err == nil, err
}

// OpenJobs lists every queued or running job.
func (s *Store) OpenJobs(ctx context.Context) ([]domain.Job, error) {
	return s.jobs(ctx, `SELECT `+jobCols+` FROM jobs WHERE state IN ('queued', 'running') ORDER BY priority, id`)
}

// RequeueRunning puts running jobs back in the queue.
func (s *Store) RequeueRunning(ctx context.Context) (int, error) {
	r, err := s.db.ExecContext(ctx, `UPDATE jobs SET state = 'queued', started_at = 0, bytes_done = 0, bytes_total = 0 WHERE state = 'running'`)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	return int(n), err
}

// FinishJob saves the job and the file record in one transaction.
func (s *Store) FinishJob(ctx context.Context, j domain.Job, f *domain.File) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if f != nil {
		if err := putFile(ctx, tx, *f); err != nil {
			return err
		}
	}
	if err := saveJob(ctx, tx, j); err != nil {
		return err
	}
	return tx.Commit()
}

// PruneJobs removes finished jobs that finished before the time given.
func (s *Store) PruneJobs(ctx context.Context, before time.Time) (int, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM jobs WHERE state IN ('done', 'failed', 'cancelled') AND finished_at < ?`, before.Unix())
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM groups WHERE created_at < ? AND NOT EXISTS (SELECT 1 FROM jobs WHERE group_id = groups.id)`, before.Unix())
	return int(n), err
}

// Settings reads the owner's settings; keys never saved are empty.
func (s *Store) Settings(ctx context.Context) (domain.Settings, error) {
	var st domain.Settings
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		switch k {
		case "smb_address":
			st.SMBAddress = v
		case "windows_address":
			st.WindowsAddress = v
		}
	}
	return st, rows.Err()
}

// SaveSettings writes every setting in one transaction.
func (s *Store) SaveSettings(ctx context.Context, st domain.Settings) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{"smb_address": st.SMBAddress, "windows_address": st.WindowsAddress} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AddGroup saves a move's group.
func (s *Store) AddGroup(ctx context.Context, g domain.Group) (int64, error) {
	r, err := s.db.ExecContext(ctx, `INSERT INTO groups (kind, name, path, files, bytes, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		g.To, g.Name, g.Path, g.Files, g.Bytes, g.CreatedAt)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

const groupStats = `SELECT g.id, g.kind, g.name, g.path, g.files, g.bytes, g.created_at,
	coalesce(sum(j.state = 'queued'), 0), coalesce(sum(j.state = 'running'), 0), coalesce(sum(j.state = 'done'), 0),
	coalesce(sum(j.state = 'failed'), 0), coalesce(sum(j.state = 'cancelled'), 0),
	coalesce(sum(CASE WHEN j.state = 'done' THEN j.size ELSE 0 END), 0), coalesce(max(j.finished_at), 0),
	coalesce((SELECT f.error FROM jobs f WHERE f.group_id = g.id AND f.state = 'failed' ORDER BY f.id LIMIT 1), ''),
	coalesce((SELECT f.path FROM jobs f WHERE f.group_id = g.id AND f.state = 'failed' ORDER BY f.id LIMIT 1), '')
	FROM groups g LEFT JOIN jobs j ON j.group_id = g.id`

func scanGroup(r scanner) (domain.GroupStats, error) {
	var g domain.GroupStats
	err := r.Scan(&g.ID, &g.To, &g.Name, &g.Path, &g.Files, &g.Bytes, &g.CreatedAt, &g.Queued, &g.Running, &g.Done, &g.Failed,
		&g.Cancelled, &g.DoneBytes, &g.FinishedAt, &g.Error, &g.ErrorPath)
	if g.Open() {
		g.FinishedAt = 0
	}
	return g, err
}

// Groups lists the newest groups first, with where their jobs are.
func (s *Store) Groups(ctx context.Context, limit int) ([]domain.GroupStats, error) {
	rows, err := s.db.QueryContext(ctx, groupStats+` GROUP BY g.id ORDER BY g.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	gs := []domain.GroupStats{}
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		gs = append(gs, g)
	}
	return gs, rows.Err()
}

// GroupStats is one group.
func (s *Store) GroupStats(ctx context.Context, id int64) (domain.GroupStats, bool, error) {
	g, err := scanGroup(s.db.QueryRowContext(ctx, groupStats+` WHERE g.id = ? GROUP BY g.id`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	return g, err == nil, err
}
