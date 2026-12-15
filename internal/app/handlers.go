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
	"github.com/brushknight/mergefs/internal/ports/in/commands/scan"
	settingsupdate "github.com/brushknight/mergefs/internal/ports/in/commands/settings_update"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	"github.com/brushknight/mergefs/internal/ports/in/queries/drives"
	fileinfo "github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/health"
	"github.com/brushknight/mergefs/internal/ports/in/queries/job"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/settings"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
	"github.com/brushknight/mergefs/internal/ports/in/usecases"
)

// UseCases returns one handler per use case, all on this service.
func (s *Service) UseCases() usecases.UseCases {
	return usecases.UseCases{
		Commands: usecases.Commands{
			MoveToFast: MoveToFast{s}, MoveToSlow: MoveToSlow{s}, Pin: Pin{s}, FastOnly: FastOnly{s},
			Delete: Delete{s}, Rename: Rename{s}, CancelJob: CancelJob{s}, Scan: Scan{s},
			SettingsUpdate: SettingsUpdate{s},
		},
		Queries: usecases.Queries{
			Drives: Drives{s}, Tree: Tree{s}, FileInfo: FileInfo{s}, Jobs: Jobs{s}, Job: Job{s}, Health: Health{s},
			Search: Search{s}, Totals: Totals{s}, Settings: Settings{s}, Activity: Activity{s},
		},
	}
}

// moveReq is what both move commands (and pin) share.
type moveReq struct {
	Paths []string
	To    domain.Location
	Force bool
}

// Commands.

// MoveToFast handles commands/move_to_fast.
type MoveToFast struct{ s *Service }

func (h MoveToFast) Handle(ctx context.Context, c movetofast.Command) (in.MoveResult, error) {
	if err := c.Validate(); err != nil {
		return in.MoveResult{}, err
	}
	return h.s.moveMatching(ctx, moveReq{Paths: c.Paths, To: domain.Fast}, c.Query)
}

// MoveToSlow handles commands/move_to_slow.
type MoveToSlow struct{ s *Service }

func (h MoveToSlow) Handle(ctx context.Context, c movetoslow.Command) (in.MoveResult, error) {
	if err := c.Validate(); err != nil {
		return in.MoveResult{}, err
	}
	return h.s.moveMatching(ctx, moveReq{Paths: c.Paths, To: domain.Slow, Force: c.Force}, c.Query)
}

// Pin handles commands/pin.
type Pin struct{ s *Service }

func (h Pin) Handle(ctx context.Context, c pin.Command) (in.MoveResult, error) {
	return h.s.setPinned(ctx, c.Path, c.Pinned)
}

// FastOnly handles commands/fast_only.
type FastOnly struct{ s *Service }

func (h FastOnly) Handle(ctx context.Context, c fastonly.Command) error {
	return h.s.setFastOnly(ctx, c.Path, c.FastOnly)
}

// Delete handles commands/delete.
type Delete struct{ s *Service }

func (h Delete) Handle(ctx context.Context, c remove.Command) error {
	if err := c.Validate(); err != nil {
		return err
	}
	return h.s.remove(ctx, c.Path, c.Confirm, c.Files)
}

// Rename handles commands/rename.
type Rename struct{ s *Service }

func (h Rename) Handle(ctx context.Context, c rename.Command) error {
	return h.s.rename(ctx, c.From, c.To)
}

// CancelJob handles commands/cancel_job.
type CancelJob struct{ s *Service }

func (h CancelJob) Handle(ctx context.Context, c canceljob.Command) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Group > 0 {
		return h.s.cancelGroup(ctx, c.Group)
	}
	return h.s.cancelJob(ctx, c.ID)
}

// Scan handles commands/scan.
type Scan struct{ s *Service }

func (h Scan) Handle(ctx context.Context, _ scan.Command) error { return h.s.requestScan(ctx) }

// SettingsUpdate handles commands/settings_update.
type SettingsUpdate struct{ s *Service }

func (h SettingsUpdate) Handle(ctx context.Context, c settingsupdate.Command) (in.SettingsUpdated, error) {
	return h.s.updateSettings(ctx, c)
}

// Queries.

// Activity handles queries/activity.
type Activity struct{ s *Service }

func (h Activity) Handle(ctx context.Context, q activity.Query) (in.Activity, error) {
	return h.s.activity(ctx, q.Limit)
}

// Settings handles queries/settings.
type Settings struct{ s *Service }

func (h Settings) Handle(ctx context.Context, _ settings.Query) (in.Settings, error) {
	return h.s.settings(ctx)
}

// Drives handles queries/drives.
type Drives struct{ s *Service }

func (h Drives) Handle(ctx context.Context, _ drives.Query) ([]in.Drive, error) {
	return h.s.drives(ctx)
}

// Tree handles queries/tree.
type Tree struct{ s *Service }

func (h Tree) Handle(ctx context.Context, q tree.Query) (in.Tree, error) {
	return h.s.tree(ctx, q.Path, q.Offset, q.Limit)
}

// Search handles queries/search.
type Search struct{ s *Service }

func (h Search) Handle(ctx context.Context, q search.Query) (in.Search, error) {
	return h.s.search(ctx, q.Text, q.Offset, q.Limit)
}

// Totals handles queries/totals.
type Totals struct{ s *Service }

func (h Totals) Handle(ctx context.Context, _ totals.Query) (in.Totals, error) {
	return h.s.totals(ctx)
}

// FileInfo handles queries/file_info.
type FileInfo struct{ s *Service }

func (h FileInfo) Handle(ctx context.Context, q fileinfo.Query) (in.FileInfo, error) {
	return h.s.file(ctx, q.Path)
}

// Jobs handles queries/jobs.
type Jobs struct{ s *Service }

func (h Jobs) Handle(ctx context.Context, q jobs.Query) ([]domain.Job, error) {
	return h.s.jobs(ctx, q.States, q.Limit)
}

// Job handles queries/job.
type Job struct{ s *Service }

func (h Job) Handle(ctx context.Context, q job.Query) (domain.Job, error) { return h.s.job(ctx, q.ID) }

// Health handles queries/health.
type Health struct{ s *Service }

func (h Health) Handle(ctx context.Context, _ health.Query) (in.Health, error) {
	return h.s.health(ctx), nil
}
