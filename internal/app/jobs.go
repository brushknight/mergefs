package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// errNoop finishes a job as done without doing anything; its text is the note.
type errNoop string

func (e errNoop) Error() string { return string(e) }

// runJobs runs queued jobs one at a time: every job reads or writes the slow branch (one HDD), so one at a time
// keeps the disk from seeking between files.
func (s *Service) runJobs(ctx context.Context) {
	idle := time.NewTicker(5 * time.Second)
	defer idle.Stop()
	for ctx.Err() == nil {
		j, ok, err := s.store.NextJob(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Error("next job", "err", err)
			}
		}
		if !ok || err != nil {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			case <-idle.C:
			}
			continue
		}
		s.runOne(ctx, j)
	}
}

func (s *Service) runOne(ctx context.Context, j domain.Job) {
	jctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var last time.Time
	var lastMu sync.Mutex
	prog := &progress{}
	prog.onChange = func() {
		lastMu.Lock()
		defer lastMu.Unlock()
		if now := time.Now(); now.Sub(last) >= 250*time.Millisecond {
			last = now
			jj := j
			jj.BytesDone, jj.BytesTotal = prog.done.Load(), prog.total.Load()
			s.ev.Publish(domain.Event{Type: "job", Job: &jj})
		}
	}
	s.mu.Lock()
	s.running.Store(&runningJob{id: j.ID, path: j.Path, group: j.Group, size: j.Size, cancel: cancel, prog: prog})
	j.State, j.StartedAt = domain.JobRunning, s.clock.Now().Unix()
	err := s.store.SaveJob(ctx, j)
	s.mu.Unlock()
	if err != nil {
		s.log.Error("start job", "job", j.ID, "err", err)
	}
	s.ev.Publish(domain.Event{Type: "job", Job: &j})

	var rec *domain.File
	switch j.Kind {
	case domain.JobProtect:
		rec, err = s.doProtect(jctx, j, prog)
	case domain.JobVerify:
		rec, err = s.doVerify(jctx, j, prog)
	case domain.JobToFast:
		rec, err = s.doToFast(jctx, j, prog)
	case domain.JobToSlow:
		rec, err = s.doToSlow(jctx, j, prog)
	default:
		err = fmt.Errorf("unknown job kind %q", j.Kind)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.running.Store(nil)
	j.BytesDone, j.BytesTotal = prog.done.Load(), prog.total.Load()
	j.FinishedAt = s.clock.Now().Unix()
	var noop errNoop
	switch {
	case err == nil:
		j.State = domain.JobDone
	case errors.As(err, &noop):
		j.State, j.Error, rec = domain.JobDone, noop.Error(), nil
	case ctx.Err() != nil:
		// the service is stopping: run it again next start
		j.State, j.StartedAt, j.FinishedAt, j.BytesDone, j.BytesTotal, rec = domain.JobQueued, 0, 0, 0, 0, nil
	case jctx.Err() != nil:
		j.State, j.Error, rec = domain.JobCancelled, "cancelled", nil
	default:
		j.State, j.Error, rec = domain.JobFailed, err.Error(), nil
		s.log.Warn("job failed", "job", j.ID, "kind", j.Kind, "path", j.Path, "err", err)
	}
	if rec != nil {
		rec.UpdatedAt = s.clock.Now().Unix()
	}
	if ferr := s.store.FinishJob(context.WithoutCancel(ctx), j, rec); ferr != nil {
		s.log.Error("finish job", "job", j.ID, "err", ferr)
	}
	s.ev.Publish(domain.Event{Type: "job", Job: &j})
	if rec != nil {
		s.ev.Publish(domain.Event{Type: "file", Path: j.Path})
	}
	if j.State == domain.JobDone {
		s.ev.Publish(domain.Event{Type: "drives"})
	}
}

// record reads the file's record, scanning the path first when the index does not know it yet.
func (s *Service) record(ctx context.Context, p string) (domain.File, error) {
	f, ok, err := s.store.File(ctx, p)
	if err != nil {
		return f, err
	}
	if !ok {
		return f, fmt.Errorf("%w: %s", in.ErrNotFound, p)
	}
	return f, nil
}

// copyToSlow makes the slow copy of a file on fast: through a part file, verified by reading it back, and in place
// of an older slow copy only when the index marks it stale. It returns the new record; the caller saves it.
func (s *Service) copyToSlow(ctx context.Context, f domain.File, prog *progress) (domain.File, error) {
	fe, err := s.br.Stat(domain.Fast, f.Path)
	if err != nil {
		return f, fmt.Errorf("%w: %v", domain.ErrNotOnFast, err)
	}
	_, serr := s.br.Stat(domain.Slow, f.Path)
	slowExists := serr == nil
	if !domain.CanReplaceSlow(f, slowExists) {
		return f, domain.ErrSlowExists
	}
	prog.plan(2 * fe.Size) // read, then read back
	res, err := s.br.Copy(ctx, outCopy(domain.Fast, domain.Slow, f.Path, s, slowExists, nil, prog))
	if err != nil {
		return f, err
	}
	f.OnSlow, f.SlowStale, f.Blake3 = true, false, res.Hash
	f.Size, f.MtimeNs = res.Stat.Size, res.Stat.MtimeNs
	f.SlowVerifiedAt = s.clock.Now().Unix()
	return f, nil
}

// afterCopy checks, under s.mu, that the fast copy is still the one that was copied. If it changed meanwhile the
// new slow copy is already older: it is marked stale and protected again later.
func (s *Service) afterCopy(f domain.File) domain.File {
	if fe, err := s.br.Stat(domain.Fast, f.Path); err == nil && !f.Matches(fe.Stat()) {
		f.Size, f.MtimeNs, f.SlowStale = fe.Size, fe.MtimeNs, true
	}
	return f
}

func (s *Service) doProtect(ctx context.Context, j domain.Job, prog *progress) (*domain.File, error) {
	f, err := s.record(ctx, j.Path)
	if err != nil {
		return nil, err
	}
	switch {
	case !f.OnFast:
		return nil, errNoop("not on fast")
	case s.br.FastOnly(f.Path):
		return nil, errNoop("fast only")
	case f.Safe():
		return nil, errNoop("already has a current slow copy")
	}
	fe, err := s.br.Stat(domain.Fast, f.Path)
	if err != nil {
		return nil, errNoop("gone from fast")
	}
	if !domain.Settled(fe.MtimeNs, s.clock.Now(), s.cfg.Settle) {
		return nil, errNoop("still changing: a later scan queues it again")
	}
	nf, err := s.copyToSlow(ctx, f, prog)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	nf = s.afterCopy(nf)
	s.mu.Unlock()
	return &nf, nil
}

func (s *Service) doVerify(ctx context.Context, j domain.Job, prog *progress) (*domain.File, error) {
	f, err := s.record(ctx, j.Path)
	if err != nil {
		return nil, err
	}
	if !f.OnSlow {
		return nil, errNoop("not on slow")
	}
	se, err := s.br.Stat(domain.Slow, f.Path)
	if err != nil {
		return nil, errNoop("gone from slow")
	}
	prog.plan(se.Size)
	var fastHash []byte
	var fastStat domain.Stat
	var fastErr error
	var wg sync.WaitGroup
	if f.OnFast {
		if fe, err := s.br.Stat(domain.Fast, f.Path); err == nil {
			prog.plan(fe.Size)
			wg.Add(1)
			go func() {
				defer wg.Done()
				fastHash, fastStat, fastErr = s.br.Hash(ctx, domain.Fast, f.Path, s.hash.New, prog.stream())
			}()
		}
	}
	slowHash, slowStat, err := s.br.Hash(ctx, domain.Slow, f.Path, s.hash.New, prog.stream())
	wg.Wait()
	if err != nil {
		return nil, err
	}
	f.Blake3, f.SlowVerifiedAt = slowHash, s.clock.Now().Unix()
	if f.OnFast {
		if fastErr != nil {
			return nil, fastErr
		}
		if j.From != "" && !bytes.Equal(fastHash, slowHash) {
			// The slow copy was renamed here to follow a rename, but it is not this file: it goes back, never stale.
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.undoRename(ctx, j, f, slowStat, fastStat)
		}
		f.SlowStale = string(fastHash) != string(slowHash)
		f.Size, f.MtimeNs = fastStat.Size, fastStat.MtimeNs
	} else {
		f.Size, f.MtimeNs = slowStat.Size, slowStat.MtimeNs
	}
	s.mu.Lock()
	if f.OnFast {
		f = s.afterCopy(f)
	}
	s.mu.Unlock()
	return &f, nil
}

// undoRename moves a slow copy back to where it was before a rename was followed, after the verify found it is not
// the file now at its new path. If the old path is taken meanwhile, it goes next to it under a free "(kept n)" name,
// so it stays visible in the merged folder. The caller holds s.mu. It returns the new path's record: fast only.
func (s *Service) undoRename(ctx context.Context, j domain.Job, f domain.File, slowStat, fastStat domain.Stat) (*domain.File, error) {
	target := ""
	for i := 0; i < 100 && target == ""; i++ {
		cand := keptName(j.From, i)
		_, onF, err := s.exists(domain.Fast, cand)
		if err != nil {
			return nil, err
		}
		_, onS, err := s.exists(domain.Slow, cand)
		if err != nil {
			return nil, err
		}
		if !onF && !onS {
			target = cand
		}
	}
	if target == "" {
		return nil, fmt.Errorf("the slow copy at %s belongs at %s, which is taken: left where it is", f.Path, j.From)
	}
	if err := s.br.Rename(domain.Slow, f.Path, target); err != nil {
		return nil, fmt.Errorf("moving the slow copy back to %s: %w", target, err)
	}
	now := s.clock.Now().Unix()
	back := domain.File{Path: target, Size: slowStat.Size, MtimeNs: slowStat.MtimeNs, Blake3: f.Blake3, OnSlow: true,
		SlowVerifiedAt: now, UpdatedAt: now}
	if err := s.store.PutFile(ctx, back); err != nil {
		return nil, err
	}
	s.log.Warn("a followed rename did not match by hash: slow copy moved back", "path", f.Path, "back_to", target)
	s.ev.Publish(domain.Event{Type: "file", Path: target})
	f.OnSlow, f.Blake3, f.SlowStale, f.SlowVerifiedAt = false, nil, false, 0
	f.Size, f.MtimeNs = fastStat.Size, fastStat.MtimeNs
	return &f, nil
}

// keptName is p for n = 0, else p with " (kept n)" before its extension.
func keptName(p string, n int) string {
	if n == 0 {
		return p
	}
	dir, base := domain.Parent(p), domain.Base(p)
	ext := path.Ext(base)
	if ext == base {
		ext = ""
	}
	return domain.Join(dir, fmt.Sprintf("%s (kept %d)%s", strings.TrimSuffix(base, ext), n, ext))
}

func (s *Service) doToFast(ctx context.Context, j domain.Job, prog *progress) (*domain.File, error) {
	f, err := s.record(ctx, j.Path)
	if err != nil {
		return nil, err
	}
	if f.OnFast {
		return nil, errNoop("already on fast")
	}
	if !f.OnSlow {
		return nil, domain.ErrNotOnSlow
	}
	sp, err := s.br.Space(domain.Fast)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckRoom(f.Size, sp.Free, sp.Total, s.cfg.Margin); err != nil {
		return nil, err
	}
	prog.plan(2 * f.Size)
	res, err := s.br.Copy(ctx, outCopy(domain.Slow, domain.Fast, f.Path, s, false, f.Blake3, prog))
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("%w: a file the index does not know is on fast at this path", in.ErrConflict)
		}
		return nil, err
	}
	if f.Blake3 == nil {
		f.Blake3 = res.Hash
	}
	f.OnFast, f.SlowStale, f.SlowVerifiedAt = true, false, s.clock.Now().Unix()
	f.Size, f.MtimeNs = res.Stat.Size, res.Stat.MtimeNs
	return &f, nil
}

func (s *Service) doToSlow(ctx context.Context, j domain.Job, prog *progress) (*domain.File, error) {
	f, err := s.record(ctx, j.Path)
	if err != nil {
		return nil, err
	}
	if !f.OnFast {
		return nil, errNoop("already on slow only")
	}
	f.Pinned = s.br.Pins(domain.Parent(f.Path))[domain.Base(f.Path)]
	fastOnly := s.br.FastOnly(f.Path)
	if err := domain.CheckToSlow(f, fastOnly, s.clock.Now(), s.cfg.Recent, j.Force); err != nil {
		return nil, err
	}

	var fastHash, slowHash []byte
	if !f.Safe() {
		// no current slow copy: make it first; the copy was read back, so both hashes are known
		nf, err := s.copyToSlow(ctx, f, prog)
		if err != nil {
			return nil, err
		}
		f, fastHash, slowHash = nf, nf.Blake3, nf.Blake3
	} else {
		// an existing slow copy: read both copies again, at once (two drives)
		prog.plan(2 * f.Size)
		var wg sync.WaitGroup
		var ferr error
		wg.Add(1)
		go func() {
			defer wg.Done()
			fastHash, _, ferr = s.br.Hash(ctx, domain.Fast, f.Path, s.hash.New, prog.stream())
		}()
		var serr error
		slowHash, _, serr = s.br.Hash(ctx, domain.Slow, f.Path, s.hash.New, prog.stream())
		wg.Wait()
		if err := errors.Join(ferr, serr); err != nil {
			return nil, err
		}
		f.SlowVerifiedAt = s.clock.Now().Unix()
	}

	// The last check and the unlink, with the index locked so no scan sees half of it.
	s.mu.Lock()
	defer s.mu.Unlock()
	fe, err := s.br.Stat(domain.Fast, f.Path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrFastChanged, err)
	}
	if !j.Force && domain.ChangedRecently(fe.MtimeNs, s.clock.Now(), s.cfg.Recent) {
		return nil, domain.ErrChangedRecently
	}
	if err := domain.CanDropFast(f, fe.Stat(), fastHash, slowHash); err != nil {
		if errors.Is(err, domain.ErrFastChanged) {
			// keep what is known: the slow copy is now older than the fast one
			nf := s.afterCopy(f)
			if ferr := s.store.PutFile(context.WithoutCancel(ctx), nf); ferr != nil {
				s.log.Error("index", "path", f.Path, "err", ferr)
			}
		}
		return nil, err
	}
	if err := s.br.Remove(domain.Fast, f.Path); err != nil {
		return nil, err
	}
	f.OnFast = false
	return &f, nil
}
