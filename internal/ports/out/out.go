// Package out holds the ports the use cases call: the index, the branches, hashing, the clock and live events.
package out

import (
	"context"
	"errors"
	"hash"
	"io/fs"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
)

// FileStore is the index (files and jobs). Paths are in the index's form (domain.CleanPath).
type FileStore interface {
	File(ctx context.Context, path string) (domain.File, bool, error)
	PutFile(ctx context.Context, f domain.File) error
	DeleteFile(ctx context.Context, path string) error
	// FilesUnder lists dir and everything inside it ("" = all), ordered by path.
	FilesUnder(ctx context.Context, dir string) ([]domain.File, error)
	// FilesIn lists the files directly in dir.
	FilesIn(ctx context.Context, dir string) ([]domain.File, error)
	Counts(ctx context.Context, dir string) (domain.Counts, error)
	// MovePath renames a file or a folder's records (to must be free).
	MovePath(ctx context.Context, from, to string) error
	// DeleteUnder removes the records of path and everything under it.
	DeleteUnder(ctx context.Context, path string) error

	AddJob(ctx context.Context, j domain.Job) (int64, error)
	SaveJob(ctx context.Context, j domain.Job) error
	Job(ctx context.Context, id int64) (domain.Job, bool, error)
	Jobs(ctx context.Context, f JobFilter) ([]domain.Job, error)
	// NextJob is the queued job to run next: moves first, then the oldest.
	NextJob(ctx context.Context) (domain.Job, bool, error)
	// OpenJobs lists every queued or running job.
	OpenJobs(ctx context.Context) ([]domain.Job, error)
	// RequeueRunning puts jobs left running by a stopped service back in the queue.
	RequeueRunning(ctx context.Context) (int, error)
	// FinishJob saves the job and the file record in one transaction; f nil leaves the record alone.
	FinishJob(ctx context.Context, j domain.Job, f *domain.File) error
	// AddGroup saves a move's group; its jobs carry its id.
	AddGroup(ctx context.Context, g domain.Group) (int64, error)
	// Groups lists the newest groups first, with where their jobs are; GroupStats is one.
	Groups(ctx context.Context, limit int) ([]domain.GroupStats, error)
	GroupStats(ctx context.Context, id int64) (domain.GroupStats, bool, error)
	// PruneJobs removes finished jobs older than before, and groups left without jobs.
	PruneJobs(ctx context.Context, before time.Time) (int, error)
	Ping(ctx context.Context) error
}

// SettingsStore keeps the owner's settings (in the index's database).
type SettingsStore interface {
	Settings(ctx context.Context) (domain.Settings, error)
	SaveSettings(ctx context.Context, s domain.Settings) error
}

// Tokens is the one access token. Source is "env" (set by MERGEFS_TOKEN: only changed there) or "file" (kept in
// the data folder). Rotate makes a new token, keeps it, and the old one stops working at once.
type Tokens interface {
	Source() string
	Rotate() (string, error)
}

// JobFilter selects jobs. Zero values select everything; Limit 0 means a default.
type JobFilter struct {
	States []domain.JobState
	Under  string
	Group  int64
	Limit  int
}

// EntryKind is what a branch entry is.
type EntryKind string

const (
	KindFile    EntryKind = "file"
	KindDir     EntryKind = "folder"
	KindSymlink EntryKind = "symlink"
	KindOther   EntryKind = "other"
)

// Entry is one name in a branch folder.
type Entry struct {
	Name    string
	Kind    EntryKind
	Size    int64
	MtimeNs int64
}

// Stat is the entry's change stamp.
func (e Entry) Stat() domain.Stat { return domain.Stat{Size: e.Size, MtimeNs: e.MtimeNs} }

// Errors the branches return.
var (
	ErrExists         = fs.ErrExist
	ErrSourceChanged  = errors.New("the source changed while it was copied")
	ErrCopyMismatch   = errors.New("the written copy does not read back as the source")
	ErrExpectMismatch = errors.New("the source does not match the expected hash")
)

// CopyRequest copies one file between the branches.
type CopyRequest struct {
	From, To domain.Location
	Path     string
	NewHash  func() hash.Hash
	// Expect, when set, is the hash the source must have: a mismatch leaves the target untouched.
	Expect []byte
	// Replace lets the copy take the place of a file already at the target path. Without it that is ErrExists.
	Replace  bool
	Progress func(n int64) // bytes read so far in this call, called often
}

// CopyResult describes the copy that landed.
type CopyResult struct {
	Hash []byte      // of the source as read, equal to the target as read back from disk
	Stat domain.Stat // of the source when the copy started; the target carries the same mtime
}

// Branches is file access to the fast and slow branches. Paths are relative to the branch root.
type Branches interface {
	Stat(loc domain.Location, path string) (Entry, error) // fs.ErrNotExist when there is nothing
	List(loc domain.Location, dir string) ([]Entry, error)
	// Walk calls fn for every regular file and symlink under dir (never internal names) and for every leftover
	// .mergefs-part file when parts is set.
	Walk(ctx context.Context, loc domain.Location, dir string, fn func(path string, e Entry) error, parts func(path string)) error
	// Copy writes path from one branch to the other through name.mergefs-part: hash while reading, fsync, read the
	// part back from disk and compare, then rename into place and fsync the folder. Missing folders are made with
	// the source folders' mode and owner; the file keeps mode, owner and mtime.
	Copy(ctx context.Context, req CopyRequest) (CopyResult, error)
	Hash(ctx context.Context, loc domain.Location, path string, newHash func() hash.Hash, progress func(int64)) ([]byte, domain.Stat, error)
	// Remove removes one file, then the folders it leaves empty on loc that the other branch still has.
	Remove(loc domain.Location, path string) error
	RemoveAll(loc domain.Location, path string) error
	// RemoveListed removes the listed files under dir, the service's own files there and the folders left empty;
	// anything else stays. Folder delete uses it: only what the person was shown goes.
	RemoveListed(loc domain.Location, dir string, files []string) error
	// Rename moves a file or folder within one branch, never over anything, making missing folders.
	Rename(loc domain.Location, from, to string) error
	RemovePart(loc domain.Location, path string) error
	Space(loc domain.Location) (domain.Space, error)

	// FastOnly reports whether path is in a folder marked fast only (the folder itself or any above it).
	FastOnly(path string) bool
	SetFastOnly(dir string, on bool) error
	// Pins lists the names pinned in dir.
	Pins(dir string) map[string]bool
	SetPinned(path string, on bool) error
}

// Hasher makes the content hash (BLAKE3).
type Hasher interface{ New() hash.Hash }

// Clock is the time.
type Clock interface{ Now() time.Time }

// Events takes what the service tells listeners.
type Events interface{ Publish(e domain.Event) }

// Mount checks the merged folder.
type Mount interface {
	// Mounted reports whether the merged folder is mounted; configured is false when no folder is set to check.
	Mounted() (mounted, configured bool)
}
