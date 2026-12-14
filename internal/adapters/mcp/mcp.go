// Package mcp is the MCP adapter: ten tools over streamable HTTP at /mcp, behind the same token as the REST API
// (the HTTP adapter checks it). No delete and no settings over MCP.
package mcp

import (
	"context"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	canceljob "github.com/brushknight/mergefs/internal/ports/in/commands/cancel_job"
	movetofast "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	movetoslow "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	"github.com/brushknight/mergefs/internal/ports/in/queries/drives"
	fileinfo "github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
	"github.com/brushknight/mergefs/internal/ports/in/usecases"
)

const instructions = `mergefs keeps files on two drives behind one merged folder: fast (NVMe, working copies and new files) ` +
	`and slow (HDD, a verified copy of every file). A file keeps its path wherever it is. "Move to slow" never ` +
	`deletes the safe copy: it verifies the slow copy, then drops the fast one. Paths are relative to the merged ` +
	`folder, "" is the top. Moves run as jobs, one at a time: check them with the jobs tool.`

// PathIn names a file or folder.
type PathIn struct {
	Path string `json:"path,omitempty" jsonschema:"a path relative to the merged folder; empty for the top folder"`
}

// MoveIn names what to move.
type MoveIn struct {
	Paths []string `json:"paths" jsonschema:"files or folders (a folder moves every file inside)"`
}

// MoveSlowIn names what to move to slow.
type MoveSlowIn struct {
	Paths []string `json:"paths" jsonschema:"files or folders (a folder moves every file inside)"`
	Force bool     `json:"force,omitempty" jsonschema:"also move files changed in the last minutes (by default they are skipped, as someone may be working on them)"`
}

// JobsIn filters jobs.
type JobsIn struct {
	State string `json:"state,omitempty" jsonschema:"comma-separated states to list: queued, running, done, failed, cancelled; empty for all"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many, newest first (default 50)"`
}

// CancelIn names a job or a move.
type CancelIn struct {
	ID    int64 `json:"id,omitempty" jsonschema:"one job's id"`
	Group int64 `json:"group,omitempty" jsonschema:"or a move's id (from move_to_fast, move_to_slow or activity): cancels every file of it still waiting or moving"`
}

// SearchIn is a search.
type SearchIn struct {
	Q      string `json:"q" jsonschema:"text in a file or folder name, case blind; with a slash in it, text in a file's whole path"`
	Offset int    `json:"offset,omitempty" jsonschema:"skip this many matches (pages)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many matches (default 100)"`
}

// ActivityIn picks how many moves.
type ActivityIn struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many moves, newest first (default 10)"`
}

// DrivesOut is both branches' capacity.
type DrivesOut struct {
	Drives []in.Drive `json:"drives"`
}

// Job is a job as the tools show it.
type Job struct {
	ID         int64           `json:"id"`
	Kind       domain.JobKind  `json:"kind"`
	Path       string          `json:"path"`
	State      domain.JobState `json:"state"`
	Group      int64           `json:"group,omitempty"`
	BytesDone  int64           `json:"bytes_done"`
	BytesTotal int64           `json:"bytes_total"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  int64           `json:"created_at"`
	FinishedAt int64           `json:"finished_at,omitempty"`
}

// JobsOut lists jobs.
type JobsOut struct {
	Jobs []Job `json:"jobs"`
}

// CancelOut confirms a cancel.
type CancelOut struct {
	Cancelled      int64 `json:"cancelled,omitempty"`
	CancelledGroup int64 `json:"cancelled_group,omitempty"`
}

func toJob(j domain.Job) Job {
	return Job{ID: j.ID, Kind: j.Kind, Path: j.Path, State: j.State, Group: j.Group, BytesDone: j.BytesDone, BytesTotal: j.BytesTotal,
		Error: j.Error, CreatedAt: j.CreatedAt, FinishedAt: j.FinishedAt}
}

// NewServer returns the MCP server with its ten tools.
func NewServer(uc usecases.UseCases, version string) *sdk.Server {
	s := sdk.NewServer(&sdk.Implementation{Name: "mergefs", Version: version}, &sdk.ServerOptions{Instructions: instructions})
	ro := &sdk.ToolAnnotations{ReadOnlyHint: true}

	sdk.AddTool(s, &sdk.Tool{Name: "drives", Description: "Fast and slow drives: path, total, used and free bytes.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, DrivesOut, error) {
			ds, err := uc.Drives.Handle(ctx, drives.Query{})
			return nil, DrivesOut{Drives: ds}, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "list", Description: "One folder's children: name, size, where the copies are (on_fast, on_slow, state), counts for folders, the open job if a file is moving.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, a PathIn) (*sdk.CallToolResult, in.Tree, error) {
			t, err := uc.Tree.Handle(ctx, tree.Query{Path: a.Path})
			return nil, t, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "file_info", Description: "One file: size, BLAKE3 of the slow copy, where it is, state, when the slow copy was last verified, pinned, fast only.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, a PathIn) (*sdk.CallToolResult, in.FileInfo, error) {
			f, err := uc.FileInfo.Handle(ctx, fileinfo.Query{Path: a.Path})
			return nil, f, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "move_to_fast", Description: "Copy stored files back to fast (queued jobs). Refused whole when fast would be left with too little free space.",
		Annotations: &sdk.ToolAnnotations{IdempotentHint: true}},
		func(ctx context.Context, _ *sdk.CallToolRequest, a MoveIn) (*sdk.CallToolResult, in.MoveResult, error) {
			r, err := uc.MoveToFast.Handle(ctx, movetofast.Command{Paths: a.Paths})
			return nil, r, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "move_to_slow", Description: "Drop the fast copies of files (queued jobs): each gets a verified slow copy first. Pinned files, fast-only folders and (unless force) files changed recently are skipped with the reason.",
		Annotations: &sdk.ToolAnnotations{IdempotentHint: true}},
		func(ctx context.Context, _ *sdk.CallToolRequest, a MoveSlowIn) (*sdk.CallToolResult, in.MoveResult, error) {
			r, err := uc.MoveToSlow.Handle(ctx, movetoslow.Command{Paths: a.Paths, Force: a.Force})
			return nil, r, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "jobs", Description: "Jobs, newest first: moves, protects (making slow copies) and verifies, with bytes done of total and the reason a job failed.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, a JobsIn) (*sdk.CallToolResult, JobsOut, error) {
			var states []domain.JobState
			for _, st := range strings.Split(a.State, ",") {
				if st = strings.TrimSpace(st); st != "" {
					states = append(states, domain.JobState(st))
				}
			}
			limit := a.Limit
			if limit <= 0 {
				limit = 50
			}
			js, err := uc.Jobs.Handle(ctx, jobs.Query{States: states, Limit: limit})
			out := JobsOut{Jobs: []Job{}}
			for _, j := range js {
				out.Jobs = append(out.Jobs, toJob(j))
			}
			return nil, out, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "cancel_job", Description: "Cancel a queued or running job, or (group) every file of a move still waiting or moving. The source copy is never touched; a half-written copy is removed."},
		func(ctx context.Context, _ *sdk.CallToolRequest, a CancelIn) (*sdk.CallToolResult, CancelOut, error) {
			err := uc.CancelJob.Handle(ctx, canceljob.Command{ID: a.ID, Group: a.Group})
			if a.Group > 0 {
				return nil, CancelOut{CancelledGroup: a.Group}, err
			}
			return nil, CancelOut{Cancelled: a.ID}, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "search", Description: "Find files and folders anywhere in the merged folder by name (or files by path, with a slash in the text): where each is, folders first, in pages with a total.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, a SearchIn) (*sdk.CallToolResult, in.Search, error) {
			r, err := uc.Search.Handle(ctx, search.Query{Text: a.Q, Offset: a.Offset, Limit: a.Limit})
			return nil, r, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "totals", Description: "How many files and folders the merged folder holds, their bytes, and how many are on fast and in safe storage.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, in.Totals, error) {
			t, err := uc.Totals.Handle(ctx, totals.Query{})
			return nil, t, err
		})
	sdk.AddTool(s, &sdk.Tool{Name: "activity", Description: "Moves people asked for, newest first, each as one line: files, state, bytes done, the file moving now, speed (bytes a second) and seconds left; plus how many background copies are open.", Annotations: ro},
		func(ctx context.Context, _ *sdk.CallToolRequest, a ActivityIn) (*sdk.CallToolResult, in.Activity, error) {
			r, err := uc.Activity.Handle(ctx, activity.Query{Limit: a.Limit})
			return nil, r, err
		})
	return s
}

// Handler serves the MCP server over streamable HTTP. Stateless: every request stands alone, so a restart of the
// service never strands a client's session.
func Handler(uc usecases.UseCases, version string) http.Handler {
	s := NewServer(uc, version)
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, &sdk.StreamableHTTPOptions{Stateless: true})
}
