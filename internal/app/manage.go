package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// move queues moves of files, or of every file in folders. A move to fast that would not fit is refused whole,
// before anything is queued. A move to slow skips the files the rules keep on fast and says why.
func (s *Service) move(ctx context.Context, req moveReq) (in.MoveResult, error) {
	res := in.MoveResult{Jobs: []int64{}, Skipped: []in.Skipped{}}
	if !req.To.Valid() {
		return res, in.ErrBadMove
	}
	if len(req.Paths) == 0 {
		return res, fmt.Errorf("%w: paths is required", in.ErrBadPath)
	}
	var paths []string
	for _, p := range req.Paths {
		c, err := cleanPath(p)
		if err != nil {
			return res, err
		}
		paths = append(paths, c)
	}
	// a file the index does not know yet (just written): scan it first
	for _, p := range paths {
		if _, ok, err := s.store.File(ctx, p); err == nil && !ok && s.isFile(p) {
			if err := s.scanUnder(ctx, p); err != nil {
				return res, err
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	files := []domain.File{}
	seen := map[string]bool{}
	for _, p := range paths {
		under, err := s.store.FilesUnder(ctx, p)
		if err != nil {
			return res, err
		}
		if len(under) == 0 {
			res.Skipped = append(res.Skipped, in.Skipped{Path: p, Reason: in.ErrNotFound.Error()})
		}
		for _, f := range under {
			if !seen[f.Path] {
				seen[f.Path] = true
				files = append(files, f)
			}
		}
	}
	open, err := s.openJobs(ctx)
	if err != nil {
		return res, err
	}
	busy := func(p string) bool {
		j, ok := open[p]
		return ok && (j.Kind == domain.JobToFast || j.Kind == domain.JobToSlow)
	}

	var queue []domain.Job
	switch req.To {
	case domain.Fast:
		var need int64
		for _, f := range files {
			switch {
			case f.OnFast:
				res.Skipped = append(res.Skipped, in.Skipped{Path: f.Path, Reason: "already on fast"})
			case busy(f.Path):
				res.Skipped = append(res.Skipped, in.Skipped{Path: f.Path, Reason: "a move is already queued"})
			default:
				need += f.Size
				queue = append(queue, domain.Job{Kind: domain.JobToFast, Path: f.Path, Size: f.Size})
			}
		}
		// what queued moves to fast will take too
		for _, j := range open {
			if j.Kind == domain.JobToFast && j.State == domain.JobQueued {
				if f, ok, err := s.store.File(ctx, j.Path); err == nil && ok {
					need += f.Size
				}
			}
		}
		if len(queue) > 0 {
			sp, err := s.br.Space(domain.Fast)
			if err != nil {
				return res, err
			}
			if err := domain.CheckRoom(need, sp.Free, sp.Total, s.cfg.Margin); err != nil {
				return in.MoveResult{Jobs: []int64{}, Skipped: res.Skipped}, err
			}
		}
	case domain.Slow:
		now := s.clock.Now()
		pins := map[string]map[string]bool{}
		for _, f := range files {
			d := domain.Parent(f.Path)
			if pins[d] == nil {
				pins[d] = s.br.Pins(d)
			}
			f.Pinned = pins[d][domain.Base(f.Path)]
			if !f.OnFast {
				res.Skipped = append(res.Skipped, in.Skipped{Path: f.Path, Reason: "already on slow only"})
				continue
			}
			if busy(f.Path) {
				res.Skipped = append(res.Skipped, in.Skipped{Path: f.Path, Reason: "a move is already queued"})
				continue
			}
			if err := domain.CheckToSlow(f, s.br.FastOnly(f.Path), now, s.cfg.Recent, req.Force); err != nil {
				res.Skipped = append(res.Skipped, in.Skipped{Path: f.Path, Reason: err.Error()})
				continue
			}
			queue = append(queue, domain.Job{Kind: domain.JobToSlow, Path: f.Path, Force: req.Force, Size: f.Size})
		}
	}
	if len(queue) > 0 {
		g := domain.Group{To: req.To, Files: len(queue), CreatedAt: s.clock.Now().Unix()}
		if len(paths) == 1 {
			g.Name, g.Path = domain.Base(paths[0]), paths[0]
		}
		for _, j := range queue {
			g.Bytes += j.Size
		}
		if res.Group, err = s.store.AddGroup(ctx, g); err != nil {
			return res, err
		}
	}
	for _, j := range queue {
		j.Group = res.Group
		id, err := s.addJob(ctx, j)
		if err != nil {
			return res, err
		}
		res.Jobs = append(res.Jobs, id)
	}
	if len(queue) > 0 {
		s.poke()
	}
	return res, nil
}

// busyUnder refuses a change to path while a job on it, or inside it, is queued or running.
func (s *Service) busyUnder(ctx context.Context, p string) error {
	jobs, err := s.store.OpenJobs(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if domain.Under(j.Path, p) {
			return fmt.Errorf("%w: %s", in.ErrBusy, j.Path)
		}
	}
	return nil
}

func (s *Service) exists(loc domain.Location, p string) (out.Entry, bool, error) {
	e, err := s.br.Stat(loc, p)
	if errors.Is(err, fs.ErrNotExist) {
		return e, false, nil
	}
	return e, err == nil, err
}

// rename renames a file or folder on both branches and in the index. It never writes over anything.
func (s *Service) rename(ctx context.Context, from, to string) error {
	f, err := cleanPath(from)
	if err != nil {
		return err
	}
	t, err := cleanPath(to)
	if err != nil {
		return err
	}
	if f == "" || t == "" || domain.Under(t, f) {
		return fmt.Errorf("%w: cannot rename %q to %q", in.ErrBadPath, from, to)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.busyUnder(ctx, f); err != nil {
		return err
	}
	_, onF, err := s.exists(domain.Fast, f)
	if err != nil {
		return err
	}
	_, onS, err := s.exists(domain.Slow, f)
	if err != nil {
		return err
	}
	if !onF && !onS {
		return fmt.Errorf("%w: %s", in.ErrNotFound, f)
	}
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if _, there, err := s.exists(loc, t); err != nil {
			return err
		} else if there {
			return fmt.Errorf("%w: %s", in.ErrConflict, t)
		}
	}
	pinned := s.br.Pins(domain.Parent(f))[domain.Base(f)]
	if onF {
		if err := s.br.Rename(domain.Fast, f, t); err != nil {
			return err
		}
	}
	if onS {
		if err := s.br.Rename(domain.Slow, f, t); err != nil {
			if onF {
				if uerr := s.br.Rename(domain.Fast, t, f); uerr != nil {
					s.log.Error("undo rename on fast", "from", t, "to", f, "err", uerr)
				}
			}
			return err
		}
	}
	if pinned {
		_ = s.br.SetPinned(f, false)
		if err := s.br.SetPinned(t, true); err != nil {
			s.log.Error("keep the pin after a rename", "path", t, "err", err)
		}
	}
	if err := s.store.MovePath(ctx, f, t); err != nil {
		return err
	}
	s.ev.Publish(domain.Event{Type: "file", Path: f})
	s.ev.Publish(domain.Event{Type: "file", Path: t})
	return nil
}

// remove deletes a file or folder from both branches: the only call that ever removes a slow copy. confirm must
// repeat the path. A folder loses only the files the index lists (what the person was shown, files when given), and
// is refused, with nothing deleted, when either branch holds a file the index does not count yet.
func (s *Service) remove(ctx context.Context, path, confirm string, files *int) error {
	p, err := cleanPath(path)
	if err != nil {
		return err
	}
	if c, _ := domain.CleanPath(confirm); confirm == "" || c != p {
		return in.ErrConfirm
	}
	if p == "" {
		return fmt.Errorf("%w: cannot delete the root", in.ErrBadPath)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.busyUnder(ctx, p); err != nil {
		return err
	}
	eF, onF, err := s.exists(domain.Fast, p)
	if err != nil {
		return err
	}
	eS, onS, err := s.exists(domain.Slow, p)
	if err != nil {
		return err
	}
	if !onF && !onS {
		return fmt.Errorf("%w: %s", in.ErrNotFound, p)
	}
	folder := (onF && eF.Kind == out.KindDir) || (onS && eS.Kind == out.KindDir)
	if folder {
		if err := s.removeFolder(ctx, p, files, onF, onS); err != nil {
			return err
		}
	} else {
		if s.br.Pins(domain.Parent(p))[domain.Base(p)] {
			_ = s.br.SetPinned(p, false)
		}
		for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
			if (loc == domain.Fast && onF) || (loc == domain.Slow && onS) {
				if err := s.br.RemoveAll(loc, p); err != nil {
					return err
				}
			}
		}
	}
	for lp := range s.lost {
		if domain.Under(lp, p) {
			delete(s.lost, lp)
		}
	}
	s.log.Info("deleted from both branches", "path", p)
	if err := s.store.DeleteUnder(ctx, p); err != nil {
		return err
	}
	s.ev.Publish(domain.Event{Type: "file", Path: p})
	s.ev.Publish(domain.Event{Type: "drives"})
	return nil
}

// removeFolder checks a folder against the index, then removes the listed files from each branch it is on.
func (s *Service) removeFolder(ctx context.Context, p string, files *int, onF, onS bool) error {
	listed, err := s.store.FilesUnder(ctx, p)
	if err != nil {
		return err
	}
	if files != nil && *files != len(listed) {
		return fmt.Errorf("%w: %s holds %d files, not %d: look again", in.ErrNotAsShown, p, len(listed), *files)
	}
	known := map[domain.Location]map[string]bool{domain.Fast: {}, domain.Slow: {}}
	paths := make([]string, 0, len(listed))
	for _, f := range listed {
		paths = append(paths, f.Path)
		known[domain.Fast][f.Path] = f.OnFast
		known[domain.Slow][f.Path] = f.OnSlow
	}
	type part struct {
		loc  domain.Location
		path string
	}
	var parts []part
	uncounted := 0
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if (loc == domain.Fast && !onF) || (loc == domain.Slow && !onS) {
			continue
		}
		err := s.br.Walk(ctx, loc, p, func(fp string, _ out.Entry) error {
			if !known[loc][fp] {
				uncounted++
			}
			return nil
		}, func(pp string) { parts = append(parts, part{loc, pp}) })
		if err != nil {
			return err
		}
	}
	if uncounted > 0 {
		return fmt.Errorf("%w: %d files in %s are not counted yet (new, or just changed): nothing was deleted, look again in a minute",
			in.ErrNotAsShown, uncounted, p)
	}
	for _, pt := range parts { // leftovers of copies that no longer run (no job is open under p)
		_ = s.br.RemovePart(pt.loc, pt.path)
	}
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if (loc == domain.Fast && onF) || (loc == domain.Slow && onS) {
			if err := s.br.RemoveListed(loc, p, paths); err != nil {
				return err
			}
		}
	}
	return nil
}

// setPinned pins or unpins a file, or every file in a folder. A pinned file stays on fast; pinning a stored file
// also queues its move to fast.
func (s *Service) setPinned(ctx context.Context, path string, on bool) (in.MoveResult, error) {
	p, err := cleanPath(path)
	if err != nil {
		return in.MoveResult{}, err
	}
	s.mu.Lock()
	files, err := s.store.FilesUnder(ctx, p)
	if err == nil && len(files) == 0 {
		err = fmt.Errorf("%w: %s", in.ErrNotFound, p)
	}
	var stored []string
	for _, f := range files {
		if err != nil {
			break
		}
		if err = s.br.SetPinned(f.Path, on); err != nil {
			break
		}
		f.Pinned = on
		f.UpdatedAt = s.clock.Now().Unix()
		if err = s.store.PutFile(ctx, f); err != nil {
			break
		}
		if on && !f.OnFast {
			stored = append(stored, f.Path)
		}
		s.ev.Publish(domain.Event{Type: "file", Path: f.Path})
	}
	s.mu.Unlock()
	if err != nil || len(stored) == 0 {
		return in.MoveResult{Jobs: []int64{}, Skipped: []in.Skipped{}}, err
	}
	return s.move(ctx, moveReq{Paths: stored, To: domain.Fast})
}

// setFastOnly marks a folder fast only (nothing under it is protected or stored away), or clears the mark. The
// mark is a file in the folder on fast, so it survives a lost index.
func (s *Service) setFastOnly(ctx context.Context, dir string, on bool) error {
	d, err := cleanPath(dir)
	if err != nil {
		return err
	}
	ef, onF, err := s.exists(domain.Fast, d)
	if err != nil {
		return err
	}
	es, onS, err := s.exists(domain.Slow, d)
	if err != nil {
		return err
	}
	switch {
	case !onF && !onS:
		return fmt.Errorf("%w: %s", in.ErrNotFound, d)
	case (onF && ef.Kind != out.KindDir) || (!onF && es.Kind != out.KindDir):
		return fmt.Errorf("%w: %s", in.ErrNotFolder, d)
	}
	if err := s.br.SetFastOnly(d, on); err != nil {
		return err
	}
	s.ev.Publish(domain.Event{Type: "file", Path: d})
	if !on {
		go func() {
			if err := s.scanUnder(context.WithoutCancel(ctx), d); err != nil {
				s.log.Error("scan after fast only cleared", "path", d, "err", err)
			}
		}()
	}
	return nil
}
