package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// Activity pages.
const (
	DefaultActivityLimit = 10
	MaxActivityLimit     = 100
)

// runningBytes is how much of the running job's file is done, if it belongs to group: its size times the job's
// share done (a move to slow reads both copies, so bytes read run ahead of the file's size).
func (s *Service) runningBytes(group int64) (int64, string) {
	r := s.running.Load()
	if r == nil || r.group != group || group == 0 {
		return 0, ""
	}
	done, total := r.prog.done.Load(), r.prog.total.Load()
	if total <= 0 {
		return 0, r.path
	}
	return int64(float64(r.size) * min(1, float64(done)/float64(total))), r.path
}

// sample records an open group's bytes done for its speed; a finished group's meter goes.
func (s *Service) sample(g domain.GroupStats, done int64) (speed float64, ok bool) {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	if !g.Open() {
		delete(s.rates, g.ID)
		return 0, false
	}
	r := s.rates[g.ID]
	if r == nil {
		r = &domain.Rate{}
		s.rates[g.ID] = r
	}
	r.Add(s.clock.Now(), done)
	return r.PerSecond()
}

// sampleRunning feeds the running move's speed meter every second, so a speed is ready when someone asks.
func (s *Service) sampleRunning(ctx context.Context) {
	r := s.running.Load()
	if r == nil || r.group == 0 {
		return
	}
	g, ok, err := s.store.GroupStats(ctx, r.group)
	if err != nil || !ok {
		return
	}
	run, _ := s.runningBytes(g.ID)
	s.sample(g, g.DoneBytes+run)
}

// activity lists the moves, newest first, each as one line.
func (s *Service) activity(ctx context.Context, limit int) (in.Activity, error) {
	_, limit, err := pageOf(0, limit, DefaultActivityLimit, MaxActivityLimit)
	if err != nil {
		return in.Activity{}, err
	}
	groups, err := s.store.Groups(ctx, limit)
	if err != nil {
		return in.Activity{}, err
	}
	act := in.Activity{Moves: []in.Move{}}
	for _, g := range groups {
		run, current := s.runningBytes(g.ID)
		m := in.Move{
			ID: g.ID, To: g.To, Name: g.Name, Path: g.Path, Files: g.Files, Bytes: g.Bytes, State: g.State(),
			Done: g.Done, Failed: g.Failed, Cancelled: g.Cancelled, Waiting: g.Queued,
			BytesDone: g.DoneBytes + run, Current: current, Error: g.Error, FailedPath: g.ErrorPath,
			CreatedAt: g.CreatedAt, FinishedAt: g.FinishedAt,
		}
		switch {
		case g.Bytes > 0:
			m.Percent = float64(m.BytesDone) * 100 / float64(g.Bytes)
		case g.Files > 0:
			m.Percent = float64(g.Done+g.Failed+g.Cancelled) * 100 / float64(g.Files)
		}
		if speed, ok := s.sample(g, m.BytesDone); ok {
			m.Speed = int64(speed)
			if left, ok := domain.SecondsLeft(g.Bytes-m.BytesDone, speed); ok {
				m.SecondsLeft = &left
			}
		}
		act.Moves = append(act.Moves, m)
	}
	open, err := s.store.OpenJobs(ctx)
	if err != nil {
		return in.Activity{}, err
	}
	for _, j := range open {
		if j.Group != 0 {
			continue
		}
		if j.State == domain.JobRunning {
			act.Background.Running++
		} else {
			act.Background.Queued++
		}
	}
	return act, nil
}

// cancelGroup cancels every open job of a move: the running one stops (its part file goes), the waiting ones never
// start. Files already moved stay where they are.
func (s *Service) cancelGroup(ctx context.Context, id int64) error {
	g, ok, err := s.store.GroupStats(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: move %d", in.ErrNotFound, id)
	}
	if !g.Open() {
		return in.ErrFinished
	}
	jobs, err := s.store.Jobs(ctx, out.JobFilter{Group: id, States: []domain.JobState{domain.JobQueued, domain.JobRunning}, Limit: 1000000})
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := s.cancelJob(ctx, j.ID); err != nil && !errors.Is(err, in.ErrFinished) {
			return err
		}
	}
	return nil
}
