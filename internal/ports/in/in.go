// Package in holds what the adapters (REST, MCP, the watcher) call: the service's use cases and their shapes.
package in

import (
	"context"
	"errors"

	"github.com/brushknight/mergefs/internal/domain"
)

// Errors the use cases return to callers.
var (
	ErrBadPath   = errors.New("bad path")
	ErrNotFound  = errors.New("not found")
	ErrBusy      = errors.New("a job is running on this path: cancel it first")
	ErrConfirm   = errors.New("confirm must repeat the path")
	ErrConflict  = errors.New("the target path is taken")
	ErrBadMove   = errors.New("to must be fast or slow")
	ErrNotFolder = errors.New("not a folder")
	ErrNotFile   = errors.New("not a file")
	ErrFinished  = errors.New("the job has finished")
)

// Drive is one branch's capacity.
type Drive struct {
	Name  string `json:"name"` // fast or slow
	Path  string `json:"path"`
	Total int64  `json:"total"`
	Used  int64  `json:"used"`
	Free  int64  `json:"free"`
}

// JobBrief is a job as a tree entry shows it.
type JobBrief struct {
	ID         int64           `json:"id"`
	Kind       domain.JobKind  `json:"kind"`
	State      domain.JobState `json:"state"`
	BytesDone  int64           `json:"bytes_done"`
	BytesTotal int64           `json:"bytes_total"`
}

// Entry is one child in a folder listing.
type Entry struct {
	Name            string       `json:"name"`
	Path            string       `json:"path"`
	Kind            string       `json:"kind"` // file, folder, symlink, other
	Size            int64        `json:"size"`
	OnFast          bool         `json:"on_fast"`
	OnSlow          bool         `json:"on_slow"`
	State           domain.State `json:"state,omitempty"`
	Pinned          bool         `json:"pinned,omitempty"`
	FastOnly        bool         `json:"fast_only,omitempty"`
	ChangedRecently bool         `json:"changed_recently,omitempty"`
	Counts          *Counts      `json:"counts,omitempty"` // folders
	Jobs            int          `json:"jobs,omitempty"`   // folders: open jobs inside
	Job             *JobBrief    `json:"job,omitempty"`    // files: the open job
}

// Counts sums up a folder's files for its pills ("fast 3/12").
type Counts struct {
	Files     int64 `json:"files"`
	OnFast    int64 `json:"on_fast"`
	OnSlow    int64 `json:"on_slow"` // with a current, verified slow copy
	Bytes     int64 `json:"bytes"`
	FastBytes int64 `json:"fast_bytes"`
	Pinned    int64 `json:"pinned"`
}

// Tree is one folder's children.
type Tree struct {
	Path     string  `json:"path"`
	FastOnly bool    `json:"fast_only"`
	Entries  []Entry `json:"entries"`
}

// FileInfo is one file in detail.
type FileInfo struct {
	Path            string       `json:"path"`
	Size            int64        `json:"size"`
	MtimeNs         int64        `json:"mtime_ns"`
	Blake3          string       `json:"blake3,omitempty"` // hex, of the slow copy
	OnFast          bool         `json:"on_fast"`
	OnSlow          bool         `json:"on_slow"`
	State           domain.State `json:"state"`
	SlowStale       bool         `json:"slow_stale"`
	SlowVerifiedAt  int64        `json:"slow_verified_at,omitempty"`
	Pinned          bool         `json:"pinned"`
	FastOnly        bool         `json:"fast_only"`
	ChangedRecently bool         `json:"changed_recently"`
	Job             *JobBrief    `json:"job,omitempty"`
}

// MoveRequest asks for files or folders (all files inside) to go to a branch.
type MoveRequest struct {
	Paths []string        `json:"paths"`
	To    domain.Location `json:"to"`
	Force bool            `json:"force,omitempty"` // to slow: also files changed recently
}

// Skipped is a file a move left alone, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// MoveResult lists the jobs queued and the files left alone.
type MoveResult struct {
	Jobs    []int64   `json:"jobs"`
	Skipped []Skipped `json:"skipped"`
}

// Health is the service's own check.
type Health struct {
	OK      bool   `json:"ok"`
	DB      bool   `json:"db"`
	Media   string `json:"media"` // mounted, not mounted, not checked
	Version string `json:"version"`
}

// Storage is every use case. The REST and MCP adapters depend on it, never on the implementation.
type Storage interface {
	Drives(ctx context.Context) ([]Drive, error)
	Tree(ctx context.Context, path string) (Tree, error)
	File(ctx context.Context, path string) (FileInfo, error)
	Move(ctx context.Context, req MoveRequest) (MoveResult, error)
	Jobs(ctx context.Context, states []domain.JobState, limit int) ([]domain.Job, error)
	Job(ctx context.Context, id int64) (domain.Job, error)
	CancelJob(ctx context.Context, id int64) error
	Rename(ctx context.Context, from, to string) error
	Delete(ctx context.Context, path, confirm string) error
	SetPinned(ctx context.Context, path string, on bool) (MoveResult, error)
	SetFastOnly(ctx context.Context, dir string, on bool) error
	Scan(ctx context.Context) error
	Health(ctx context.Context) Health
}

// Changes is what the watcher calls when something under path changed on fast.
type Changes interface {
	Touch(path string)
}

// Events is the live feed the server-sent events stream reads.
type Events interface {
	Subscribe() (<-chan domain.Event, func())
}
