package app

import (
	"context"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	canceljob "github.com/brushknight/mergefs/internal/ports/in/commands/cancel_job"
	remove "github.com/brushknight/mergefs/internal/ports/in/commands/delete"
	fastonly "github.com/brushknight/mergefs/internal/ports/in/commands/fast_only"
	movetofast "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	movetoslow "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
	"github.com/brushknight/mergefs/internal/ports/in/commands/pin"
	"github.com/brushknight/mergefs/internal/ports/in/commands/rename"
	settingsupdate "github.com/brushknight/mergefs/internal/ports/in/commands/settings_update"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	fileinfo "github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/job"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/settings"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
)

// Drain runs queued jobs one by one until none is left (tests).
func (s *Service) Drain(ctx context.Context) int {
	n := 0
	for {
		j, ok, err := s.store.NextJob(ctx)
		if err != nil || !ok {
			return n
		}
		s.runOne(ctx, j)
		n++
	}
}

// ScanAll runs a full scan now (tests).
func (s *Service) ScanAll(ctx context.Context) error { return s.fullScan(ctx, false) }

// ScanTouched looks at the watcher's changes now (tests).
func (s *Service) ScanTouched(ctx context.Context) { s.processTouched(ctx) }

// The tests call the use cases through their handlers, under short names.

// MoveRequest is either move command.
type MoveRequest = moveReq

func (s *Service) Move(ctx context.Context, r MoveRequest) (in.MoveResult, error) {
	uc := s.UseCases()
	if r.To == domain.Fast {
		return uc.MoveToFast.Handle(ctx, movetofast.Command{Paths: r.Paths})
	}
	if r.To == domain.Slow {
		return uc.MoveToSlow.Handle(ctx, movetoslow.Command{Paths: r.Paths, Force: r.Force})
	}
	return s.move(ctx, r) // a bad location: the rule's error
}

func (s *Service) Tree(ctx context.Context, p string) (in.Tree, error) {
	return s.UseCases().Tree.Handle(ctx, tree.Query{Path: p})
}

func (s *Service) TreePage(ctx context.Context, p string, offset, limit int) (in.Tree, error) {
	return s.UseCases().Tree.Handle(ctx, tree.Query{Path: p, Offset: offset, Limit: limit})
}

func (s *Service) Search(ctx context.Context, q string, offset, limit int) (in.Search, error) {
	return s.UseCases().Search.Handle(ctx, search.Query{Text: q, Offset: offset, Limit: limit})
}

func (s *Service) Totals(ctx context.Context) (in.Totals, error) {
	return s.UseCases().Totals.Handle(ctx, totals.Query{})
}

func (s *Service) Settings(ctx context.Context) (in.Settings, error) {
	return s.UseCases().Settings.Handle(ctx, settings.Query{})
}

func (s *Service) UpdateSettings(ctx context.Context, smb, windows *string, rotate bool) (in.SettingsUpdated, error) {
	return s.UseCases().SettingsUpdate.Handle(ctx, settingsupdate.Command{SMBAddress: smb, WindowsAddress: windows, RotateToken: rotate})
}

func (s *Service) Activity(ctx context.Context, limit int) (in.Activity, error) {
	return s.UseCases().Activity.Handle(ctx, activity.Query{Limit: limit})
}

func (s *Service) CancelGroup(ctx context.Context, id int64) error {
	return s.UseCases().CancelJob.Handle(ctx, canceljob.Command{Group: id})
}

func (s *Service) File(ctx context.Context, p string) (in.FileInfo, error) {
	return s.UseCases().FileInfo.Handle(ctx, fileinfo.Query{Path: p})
}

func (s *Service) Delete(ctx context.Context, p, confirm string) error {
	return s.UseCases().Delete.Handle(ctx, remove.Command{Path: p, Confirm: confirm})
}

func (s *Service) Rename(ctx context.Context, from, to string) error {
	return s.UseCases().Rename.Handle(ctx, rename.Command{From: from, To: to})
}

func (s *Service) SetPinned(ctx context.Context, p string, on bool) (in.MoveResult, error) {
	return s.UseCases().Pin.Handle(ctx, pin.Command{Path: p, Pinned: on})
}

func (s *Service) SetFastOnly(ctx context.Context, p string, on bool) error {
	return s.UseCases().FastOnly.Handle(ctx, fastonly.Command{Path: p, FastOnly: on})
}

func (s *Service) CancelJob(ctx context.Context, id int64) error {
	return s.UseCases().CancelJob.Handle(ctx, canceljob.Command{ID: id})
}

func (s *Service) Job(ctx context.Context, id int64) (domain.Job, error) {
	return s.UseCases().Job.Handle(ctx, job.Query{ID: id})
}

func (s *Service) Jobs(ctx context.Context, states []domain.JobState, limit int) ([]domain.Job, error) {
	return s.UseCases().Jobs.Handle(ctx, jobs.Query{States: states, Limit: limit})
}

// DeleteCounted deletes with the file count the person was shown.
func (s *Service) DeleteCounted(ctx context.Context, p, confirm string, files int) error {
	return s.UseCases().Delete.Handle(ctx, remove.Command{Path: p, Confirm: confirm, Files: &files})
}
