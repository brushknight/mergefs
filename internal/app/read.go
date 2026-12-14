package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	"github.com/brushknight/mergefs/internal/ports/out"
)

func cleanPath(p string) (string, error) {
	c, ok := domain.CleanPath(p)
	if !ok {
		return "", fmt.Errorf("%w: %q", in.ErrBadPath, p)
	}
	return c, nil
}

// drives reports both branches' capacity.
func (s *Service) drives(context.Context) ([]in.Drive, error) {
	var ds []in.Drive
	for _, d := range []struct {
		loc  domain.Location
		path string
	}{{domain.Fast, s.cfg.FastPath}, {domain.Slow, s.cfg.SlowPath}} {
		sp, err := s.br.Space(d.loc)
		if err != nil {
			return nil, err
		}
		ds = append(ds, in.Drive{Name: string(d.loc), Path: d.path, Total: sp.Total, Used: sp.Used, Free: sp.Free})
	}
	return ds, nil
}

// openJobs indexes the open jobs by path, with the running job's live progress.
func (s *Service) openJobs(ctx context.Context) (map[string]domain.Job, error) {
	jobs, err := s.store.OpenJobs(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]domain.Job, len(jobs))
	for _, j := range s.withProgress(jobs) {
		if cur, ok := m[j.Path]; !ok || j.State == domain.JobRunning || (cur.State != domain.JobRunning && j.Kind.Priority() < cur.Kind.Priority()) {
			m[j.Path] = j
		}
	}
	return m, nil
}

func (s *Service) withProgress(jobs []domain.Job) []domain.Job {
	r := s.running.Load()
	if r == nil {
		return jobs
	}
	for i := range jobs {
		if jobs[i].ID == r.id && jobs[i].State == domain.JobRunning {
			jobs[i].BytesDone, jobs[i].BytesTotal = r.prog.done.Load(), r.prog.total.Load()
		}
	}
	return jobs
}

func brief(j domain.Job) *in.JobBrief {
	return &in.JobBrief{ID: j.ID, Kind: j.Kind, State: j.State, BytesDone: j.BytesDone, BytesTotal: j.BytesTotal}
}

// DefaultTreeLimit is a tree page when the query sets no limit; MaxTreeLimit caps a page.
const (
	DefaultTreeLimit = 500
	MaxTreeLimit     = 5000
)

func pageOf(offset, limit, def, max int) (int, int, error) {
	if offset < 0 || limit < 0 {
		return 0, 0, fmt.Errorf("%w: offset and limit are 0 or more", in.ErrBadQuery)
	}
	if limit == 0 {
		limit = def
	}
	return offset, min(limit, max), nil
}

func counts(c domain.Counts) *in.Counts {
	return &in.Counts{Files: c.Files, OnFast: c.OnFast, OnSlow: c.OnSlow, Bytes: c.Bytes, FastBytes: c.FastBytes,
		SlowBytes: c.SlowBytes, Pinned: c.Pinned}
}

// tree lists one page of a folder's children from both branches, joined with the index. Names are sorted first
// (folders, then files); only the page's entries are worked out.
func (s *Service) tree(ctx context.Context, path string, offset, limit int) (in.Tree, error) {
	dir, err := cleanPath(path)
	if err != nil {
		return in.Tree{}, err
	}
	offset, limit, err = pageOf(offset, limit, DefaultTreeLimit, MaxTreeLimit)
	if err != nil {
		return in.Tree{}, err
	}
	fastList, ferr := s.list(domain.Fast, dir)
	slowList, serr := s.list(domain.Slow, dir)
	if ferr != nil && serr != nil {
		if s.isFile(dir) {
			return in.Tree{}, fmt.Errorf("%w: %s", in.ErrNotFolder, dir)
		}
		if errors.Is(ferr, fs.ErrNotExist) && errors.Is(serr, fs.ErrNotExist) {
			return in.Tree{}, fmt.Errorf("%w: %s", in.ErrNotFound, dir)
		}
		return in.Tree{}, errors.Join(ferr, serr)
	}
	type child struct {
		name     string
		e        out.Entry
		onF, onS bool
	}
	var kids []child
	for n, fe := range fastList {
		_, onS := slowList[n]
		kids = append(kids, child{n, fe, true, onS})
	}
	for n, se := range slowList {
		if _, onF := fastList[n]; !onF {
			kids = append(kids, child{n, se, false, true})
		}
	}
	sort.Slice(kids, func(i, k int) bool {
		a, b := kids[i], kids[k]
		if (a.e.Kind == out.KindDir) != (b.e.Kind == out.KindDir) {
			return a.e.Kind == out.KindDir
		}
		return a.name < b.name
	})
	t := in.Tree{Path: dir, FastOnly: s.br.FastOnly(dir), Total: len(kids), Offset: offset, Limit: limit, Entries: []in.Entry{}}
	if offset >= len(kids) {
		return t, nil
	}
	kids = kids[offset:min(len(kids), offset+limit)]

	recs, err := s.store.FilesIn(ctx, dir)
	if err != nil {
		return in.Tree{}, err
	}
	byName := map[string]domain.File{}
	for _, r := range recs {
		byName[domain.Base(r.Path)] = r
	}
	open, err := s.openJobs(ctx)
	if err != nil {
		return in.Tree{}, err
	}
	pins := s.br.Pins(dir)
	now := s.clock.Now()
	for _, k := range kids {
		n, e, onF, onS := k.name, k.e, k.onF, k.onS
		p := domain.Join(dir, n)
		en := in.Entry{Name: n, Path: p, Kind: string(e.Kind), OnFast: onF, OnSlow: onS}
		switch e.Kind {
		case out.KindDir:
			c, err := s.store.Counts(ctx, p)
			if err != nil {
				return in.Tree{}, err
			}
			en.Counts = counts(c)
			en.Size = c.Bytes
			en.FastOnly = t.FastOnly || s.br.FastOnly(p)
			for jp := range open {
				if domain.Under(jp, p) {
					en.Jobs++
				}
			}
		case out.KindFile:
			f, ok := byName[n]
			if !ok { // not indexed yet: what the disk says
				f = domain.File{Path: p, OnFast: onF, OnSlow: onS, Size: e.Size, MtimeNs: e.MtimeNs}
			}
			en.Size, en.OnFast, en.OnSlow = f.Size, f.OnFast, f.OnSlow
			en.State = f.State()
			en.Pinned = pins[n]
			en.FastOnly = t.FastOnly
			en.ChangedRecently = f.OnFast && domain.ChangedRecently(f.MtimeNs, now, s.cfg.Recent)
			if j, ok := open[p]; ok {
				en.Job = brief(j)
			}
		default:
			en.Size = e.Size
		}
		t.Entries = append(t.Entries, en)
	}
	return t, nil
}

func (s *Service) list(loc domain.Location, dir string) (map[string]out.Entry, error) {
	es, err := s.br.List(loc, dir)
	if err != nil {
		return nil, err
	}
	m := make(map[string]out.Entry, len(es))
	for _, e := range es {
		if !domain.Internal(e.Name) {
			m[e.Name] = e
		}
	}
	return m, nil
}

func (s *Service) isFile(p string) bool {
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if e, err := s.br.Stat(loc, p); err == nil && e.Kind != out.KindDir {
			return true
		}
	}
	return false
}

// file describes one file.
func (s *Service) file(ctx context.Context, path string) (in.FileInfo, error) {
	p, err := cleanPath(path)
	if err != nil {
		return in.FileInfo{}, err
	}
	f, ok, err := s.store.File(ctx, p)
	if err != nil {
		return in.FileInfo{}, err
	}
	if !ok {
		fe, ferr := s.br.Stat(domain.Fast, p)
		se, serr := s.br.Stat(domain.Slow, p)
		switch {
		case ferr != nil && serr != nil:
			return in.FileInfo{}, fmt.Errorf("%w: %s", in.ErrNotFound, p)
		case (ferr == nil && fe.Kind != out.KindFile) || (ferr != nil && se.Kind != out.KindFile):
			return in.FileInfo{}, fmt.Errorf("%w: %s", in.ErrNotFile, p)
		}
		f = domain.File{Path: p, OnFast: ferr == nil, OnSlow: serr == nil}
		if ferr == nil {
			f.Size, f.MtimeNs = fe.Size, fe.MtimeNs
		} else {
			f.Size, f.MtimeNs = se.Size, se.MtimeNs
		}
	}
	fi := in.FileInfo{
		Path: p, Size: f.Size, MtimeNs: f.MtimeNs, OnFast: f.OnFast, OnSlow: f.OnSlow, State: f.State(),
		SlowStale: f.SlowStale, SlowVerifiedAt: f.SlowVerifiedAt,
		Pinned:          s.br.Pins(domain.Parent(p))[domain.Base(p)],
		FastOnly:        s.br.FastOnly(p),
		ChangedRecently: f.OnFast && domain.ChangedRecently(f.MtimeNs, s.clock.Now(), s.cfg.Recent),
	}
	if f.Blake3 != nil {
		fi.Blake3 = hex.EncodeToString(f.Blake3)
	}
	open, err := s.openJobs(ctx)
	if err != nil {
		return in.FileInfo{}, err
	}
	if j, ok := open[p]; ok {
		fi.Job = brief(j)
	}
	return fi, nil
}

// jobs lists jobs, newest first.
func (s *Service) jobs(ctx context.Context, states []domain.JobState, limit int) ([]domain.Job, error) {
	jobs, err := s.store.Jobs(ctx, out.JobFilter{States: states, Limit: limit})
	if err != nil {
		return nil, err
	}
	return s.withProgress(jobs), nil
}

// job returns one job.
func (s *Service) job(ctx context.Context, id int64) (domain.Job, error) {
	j, ok, err := s.store.Job(ctx, id)
	if err != nil {
		return j, err
	}
	if !ok {
		return j, fmt.Errorf("%w: job %d", in.ErrNotFound, id)
	}
	return s.withProgress([]domain.Job{j})[0], nil
}

// cancelJob cancels a queued or running job. A running copy stops and its part file goes; the source is never
// touched.
func (s *Service) cancelJob(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok, err := s.store.Job(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: job %d", in.ErrNotFound, id)
	}
	switch {
	case !j.State.Open():
		return in.ErrFinished
	case s.running.Load() != nil && s.running.Load().id == id:
		s.running.Load().cancel()
		return nil
	}
	j.State, j.Error, j.FinishedAt = domain.JobCancelled, "cancelled", s.clock.Now().Unix()
	if err := s.store.SaveJob(ctx, j); err != nil {
		return err
	}
	s.ev.Publish(domain.Event{Type: "job", Job: &j})
	return nil
}

// health checks the index and the merged folder.
func (s *Service) health(ctx context.Context) in.Health {
	h := in.Health{DB: s.store.Ping(ctx) == nil, Media: "not checked", Version: s.cfg.Version}
	mounted, configured := s.mount.Mounted()
	switch {
	case configured && mounted:
		h.Media = "mounted"
	case configured:
		h.Media = "not mounted"
	}
	h.OK = h.DB && h.Media != "not mounted"
	return h
}
