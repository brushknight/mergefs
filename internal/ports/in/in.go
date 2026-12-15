// Package in holds what the adapters (REST, MCP, the watcher) call: the service's use cases and their shapes.
package in

import (
	"errors"

	"github.com/brushknight/mergefs/internal/domain"
)

// Errors the use cases return to callers.
var (
	ErrBadPath  = errors.New("bad path")
	ErrNotFound = errors.New("not found")
	ErrBusy     = errors.New("a job is running on this path: cancel it first")
	ErrConfirm  = errors.New("confirm must repeat the path")
	ErrConflict = errors.New("the target path is taken")
	// ErrNotAsShown: a folder holds other files than the person was shown; nothing was deleted.
	ErrNotAsShown = errors.New("the folder changed since it was shown")
	ErrBadMove    = errors.New("to must be fast or slow")
	ErrNotFolder  = errors.New("not a folder")
	ErrNotFile    = errors.New("not a file")
	ErrFinished   = errors.New("the job has finished")
	ErrBadQuery   = errors.New("bad query")

	ErrTokenFromEnv = errors.New("the token is set by MERGEFS_TOKEN on the server: change it there")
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
	SlowBytes int64 `json:"slow_bytes"` // with a current, verified slow copy
	Pinned    int64 `json:"pinned"`
}

// Tree is one page of a folder's children: folders first, then files, by name.
type Tree struct {
	Path     string  `json:"path"`
	FastOnly bool    `json:"fast_only"`
	Total    int     `json:"total"`  // every child
	Offset   int     `json:"offset"` // of the first entry here
	Limit    int     `json:"limit"`
	Entries  []Entry `json:"entries"`
}

// SearchItem is one match: a file, or a folder found by its own name.
type SearchItem struct {
	Name   string       `json:"name"`
	Path   string       `json:"path"`
	Folder string       `json:"folder"` // the parent's path, "" for the top
	Kind   string       `json:"kind"`   // file or folder
	Size   int64        `json:"size"`
	OnFast bool         `json:"on_fast"`
	OnSlow bool         `json:"on_slow"`
	State  domain.State `json:"state,omitempty"` // files
	Pinned bool         `json:"pinned,omitempty"`
	Counts *Counts      `json:"counts,omitempty"` // folders
}

// Search is one page of matches: folders first, then files, by path.
type Search struct {
	Query     string       `json:"query"`
	Total     int          `json:"total"`      // matches: folders and files
	Files     int          `json:"files"`      // of them files
	InFolders int          `json:"in_folders"` // the folders those files are in
	Offset    int          `json:"offset"`
	Limit     int          `json:"limit"`
	Items     []SearchItem `json:"items"`
}

// Totals sums up the whole merged folder.
type Totals struct {
	Counts
	Folders int64 `json:"folders"` // folders that hold files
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

// Skipped is a file a move left alone, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// MoveResult lists the jobs queued and the files left alone. Group is the move's activity line (0: nothing
// queued).
type MoveResult struct {
	Group   int64     `json:"group,omitempty"`
	Jobs    []int64   `json:"jobs"`
	Skipped []Skipped `json:"skipped"`
}

// Settings is what the settings screen shows.
type Settings struct {
	MergedFolder     MergedFolder  `json:"merged_folder"`
	Storages         []StoragePath `json:"storages"`     // fast, then slow: read only, set on the server
	TokenSource      string        `json:"token_source"` // env (MERGEFS_TOKEN) or file (can be rotated here)
	ScanEverySeconds int64         `json:"scan_every_seconds"`
}

// MergedFolder is where clients find the merged folder.
type MergedFolder struct {
	ServerPath     string `json:"server_path"`
	Mounted        string `json:"mounted"` // mounted, not mounted, not checked
	SMBAddress     string `json:"smb_address"`
	WindowsAddress string `json:"windows_address"`
	WindowsFromSMB bool   `json:"windows_from_smb"` // worked out from the SMB address, not saved
}

// StoragePath is one storage's folder on the server.
type StoragePath struct {
	Name string `json:"name"` // fast or slow
	Path string `json:"path"`
}

// SettingsUpdated is the settings after a change, and the new token when it was rotated (shown once).
type SettingsUpdated struct {
	Settings Settings `json:"settings"`
	Token    string   `json:"token,omitempty"`
}

// Activity is the moves people asked for, newest first, and the background work.
type Activity struct {
	Moves      []Move     `json:"moves"`
	Background Background `json:"background"`
}

// Move is one move as one line: "38 files to safe".
type Move struct {
	ID          int64           `json:"id"`
	To          domain.Location `json:"to"`
	Name        string          `json:"name,omitempty"` // the one file or folder asked for
	Path        string          `json:"path,omitempty"` // and where it is
	Files       int             `json:"files"`
	Bytes       int64           `json:"bytes"`
	State       string          `json:"state"` // queued, running, done, failed, partial, cancelled
	Done        int             `json:"done"`
	Failed      int             `json:"failed"`
	Cancelled   int             `json:"cancelled"`
	Waiting     int             `json:"waiting"` // queued, not running yet
	BytesDone   int64           `json:"bytes_done"`
	Percent     float64         `json:"percent"`
	Current     string          `json:"current,omitempty"`      // the file moving now
	Speed       int64           `json:"speed,omitempty"`        // bytes a second, over the last seconds
	SecondsLeft *int64          `json:"seconds_left,omitempty"` // once a speed is known
	Error       string          `json:"error,omitempty"`        // the first failure
	FailedPath  string          `json:"failed_path,omitempty"`
	CreatedAt   int64           `json:"created_at"`
	FinishedAt  int64           `json:"finished_at,omitempty"`
}

// Background is the work nobody asked for: safe copies of new files, checks.
type Background struct {
	Queued  int `json:"queued"`
	Running int `json:"running"`
}

// Health is the service's own check.
type Health struct {
	OK      bool   `json:"ok"`
	DB      bool   `json:"db"`
	Media   string `json:"media"` // mounted, not mounted, not checked
	Version string `json:"version"`
}

// Changes is what the watcher calls when something under path changed on fast.
type Changes interface {
	Touch(path string)
}

// Events is the live feed the server-sent events stream reads.
type Events interface {
	Subscribe() (<-chan domain.Event, func())
}
