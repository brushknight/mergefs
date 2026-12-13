package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"sort"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// Touch records that something under path changed on fast. It is looked at once it has been quiet for Settle.
func (s *Service) Touch(path string) {
	p, ok := domain.CleanPath(path)
	if !ok {
		return
	}
	s.touchMu.Lock()
	s.touched[p] = s.clock.Now()
	s.touchMu.Unlock()
}

func (s *Service) processTouched(ctx context.Context) {
	now := s.clock.Now()
	var due []string
	s.touchMu.Lock()
	for p, at := range s.touched {
		if now.Sub(at) >= s.cfg.Settle {
			due = append(due, p)
			delete(s.touched, p)
		}
	}
	s.touchMu.Unlock()
	sort.Strings(due)
	for i, p := range due {
		if i > 0 && domain.Under(p, due[i-1]) {
			due[i] = due[i-1] // inside one already scanned
			continue
		}
		if err := s.scanUnder(ctx, p); err != nil && ctx.Err() == nil {
			s.log.Error("scan changed path", "path", p, "err", err)
		}
	}
}

// fullScan reconciles the whole index with both branches. removeParts deletes leftover .mergefs-part files: only
// at start, before any job runs.
func (s *Service) fullScan(ctx context.Context, removeParts bool) error {
	return s.scan(ctx, "", removeParts)
}

// scanUnder reconciles path (a file or a folder) and everything under it.
func (s *Service) scanUnder(ctx context.Context, path string) error {
	return s.scan(ctx, path, false)
}

func (s *Service) scan(ctx context.Context, dir string, removeParts bool) error {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	start := s.clock.Now()

	var parts func(loc domain.Location) func(string)
	removed := 0
	if removeParts {
		parts = func(loc domain.Location) func(string) {
			return func(p string) {
				if err := s.br.RemovePart(loc, p); err != nil {
					s.log.Error("remove leftover part", "branch", loc, "path", p, "err", err)
				} else {
					removed++
				}
			}
		}
	} else {
		parts = func(domain.Location) func(string) { return nil }
	}
	fast, err := s.walk(ctx, domain.Fast, dir, parts(domain.Fast))
	if err != nil {
		return err
	}
	slow, err := s.walk(ctx, domain.Slow, dir, parts(domain.Slow))
	if err != nil {
		return err
	}
	recs, err := s.store.FilesUnder(ctx, dir)
	if err != nil {
		return err
	}
	byPath := make(map[string]domain.File, len(recs))
	for _, r := range recs {
		byPath[r.Path] = r
	}
	paths := make([]string, 0, len(fast)+len(slow))
	seen := map[string]bool{}
	for _, m := range []map[string]out.Entry{fast, slow} {
		for p := range m {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	for p := range byPath {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	open, err := s.openPaths(ctx)
	if err != nil {
		return err
	}
	pins := map[string]map[string]bool{}
	fastOnly := map[string]bool{}
	marks := func(p string) (pinned, fo bool) {
		d := domain.Parent(p)
		ps, ok := pins[d]
		if !ok {
			ps = s.br.Pins(d)
			pins[d] = ps
			fastOnly[d] = s.br.FastOnly(d)
		}
		return ps[domain.Base(p)], fastOnly[d]
	}

	// 1: records follow the disk; 2: new names matched to vanished fast copies (renames through the merged
	// folder); 3: work is queued.
	var newcomers []string
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		fe, hasF := fast[p]
		se, hasS := slow[p]
		rec, hasR := byPath[p]
		pinned, _ := marks(p)
		isNew, err := s.reconcile(ctx, p, entryPtr(fe, hasF), entryPtr(se, hasS), recPtr(rec, hasR), pinned)
		if err != nil {
			return err
		}
		if isNew {
			newcomers = append(newcomers, p)
		}
	}
	renamed := s.matchRenames(ctx, newcomers, open)
	queued := 0
	for _, p := range paths {
		if renamed[p] || open[p] {
			continue
		}
		_, fo := marks(p)
		ok, err := s.queueWork(ctx, p, fo)
		if err != nil {
			return err
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.poke()
	}
	if dir == "" {
		s.log.Info("scan", "files", len(paths), "queued", queued, "parts_removed", removed, "took", s.clock.Now().Sub(start).Round(time.Millisecond))
		s.ev.Publish(domain.Event{Type: "scan"})
	}
	return nil
}

func entryPtr(e out.Entry, ok bool) *out.Entry {
	if !ok {
		return nil
	}
	return &e
}

func recPtr(f domain.File, ok bool) *domain.File {
	if !ok {
		return nil
	}
	return &f
}

func (s *Service) walk(ctx context.Context, loc domain.Location, dir string, parts func(string)) (map[string]out.Entry, error) {
	m := map[string]out.Entry{}
	err := s.br.Walk(ctx, loc, dir, func(p string, e out.Entry) error {
		if e.Kind == out.KindFile {
			m[p] = e
		}
		return nil
	}, parts)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	return m, err
}

func (s *Service) openPaths(ctx context.Context) (map[string]bool, error) {
	jobs, err := s.store.OpenJobs(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(jobs))
	for _, j := range jobs {
		m[j.Path] = true
	}
	return m, nil
}

// reconcile brings one record in line with what the branches hold. isNew reports a file that just showed up on
// fast alone with no record: a candidate for a rename through the merged folder.
func (s *Service) reconcile(ctx context.Context, p string, fe, se *out.Entry, rec *domain.File, pinned bool) (isNew bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runningPath() == p {
		return false, nil // the job owns the record
	}
	// The record may have changed since the scan read it (a job finished in between): read it again.
	cur, ok, err := s.store.File(ctx, p)
	if err != nil {
		return false, err
	}
	rec = recPtr(cur, ok)
	now := s.clock.Now()

	if fe == nil && se == nil {
		if rec != nil {
			if rec.OnFast && rec.OnSlow {
				s.lost[p] = lostCopy{rec: *rec, at: now}
			}
			s.log.Info("file gone from both branches", "path", p)
			s.ev.Publish(domain.Event{Type: "file", Path: p})
			return false, s.store.DeleteFile(ctx, p)
		}
		return false, nil
	}

	f := domain.File{Path: p}
	if rec != nil {
		f = *rec
	}
	switch {
	case fe != nil && !f.OnFast:
		// A fast copy showed up without a job: a new file, or one written over a stored file's path.
		known := rec != nil && f.OnSlow && f.Matches(fe.Stat())
		f.OnFast = true
		f.Size, f.MtimeNs = fe.Size, fe.MtimeNs
		if rec != nil && f.OnSlow && !known {
			f.SlowStale = true
		}
		isNew = rec == nil && se == nil
	case fe != nil && !f.Matches(fe.Stat()):
		f.Size, f.MtimeNs = fe.Size, fe.MtimeNs
		if f.OnSlow {
			f.SlowStale = true
		}
	case fe == nil && f.OnFast:
		f.OnFast = false
		if f.OnSlow && se != nil {
			s.lost[p] = lostCopy{rec: f, at: now}
			f.Size, f.MtimeNs = se.Size, se.MtimeNs
			if f.SlowStale {
				// the last edits went with the fast copy; what is left is the older slow copy
				s.log.Warn("fast copy removed while its slow copy was older", "path", p)
			}
			f.SlowStale = false
		}
	}
	switch {
	case se != nil && !f.OnSlow:
		f.OnSlow = true
		f.Blake3 = nil // a slow file the index did not know: verify it
		f.SlowStale = false
		if fe == nil {
			f.Size, f.MtimeNs = se.Size, se.MtimeNs
		}
	case se != nil && !f.OnFast && !f.Matches(se.Stat()):
		f.Size, f.MtimeNs = se.Size, se.MtimeNs
		f.Blake3 = nil // the slow copy changed outside the service: verify it
	case se == nil && f.OnSlow:
		s.log.Warn("slow copy gone", "path", p)
		f.OnSlow, f.Blake3, f.SlowStale, f.SlowVerifiedAt = false, nil, false, 0
	}
	f.Pinned = pinned
	if rec != nil && sameRecord(*rec, f) {
		return isNew, nil
	}
	f.UpdatedAt = now.Unix()
	s.ev.Publish(domain.Event{Type: "file", Path: p})
	return isNew, s.store.PutFile(ctx, f)
}

func sameRecord(a, b domain.File) bool {
	return a.Size == b.Size && a.MtimeNs == b.MtimeNs && string(a.Blake3) == string(b.Blake3) &&
		a.OnFast == b.OnFast && a.OnSlow == b.OnSlow && a.SlowStale == b.SlowStale && a.Pinned == b.Pinned &&
		a.SlowVerifiedAt == b.SlowVerifiedAt
}

// matchRenames handles renames done through the merged folder. mergerfs renames only the fast copy, so the old
// name shows again from slow. A new fast-only file with the size and mtime (to the nanosecond) of a fast copy that
// vanished within RenameWindow, and the same name when several match (a folder rename), is a candidate. It is
// taken as that file renamed only if its fast copy hashes to the recorded hash of the vanished file's slow copy:
// then the slow copy is renamed to match, and a verify job reads both again. A candidate that hashes differently
// is a different file: the slow copy stays where it is, untouched.
func (s *Service) matchRenames(ctx context.Context, newcomers []string, open map[string]bool) map[string]bool {
	renamed := map[string]bool{}
	cands := s.renameCandidates(ctx, newcomers, open)
	for _, c := range cands {
		if ctx.Err() != nil {
			break
		}
		// hashed without the lock: fast is the NVMe, but a big file still takes a moment
		h, st, err := s.br.Hash(ctx, domain.Fast, c.to, s.hash.New, nil)
		if err != nil || st.Size != c.size || st.MtimeNs != c.mtime {
			continue
		}
		if !bytes.Equal(h, c.want) {
			s.log.Info("same size and mtime as a vanished file, but different bytes: not a rename", "path", c.to, "vanished", c.from)
			continue
		}
		s.mu.Lock()
		ok := s.followRename(ctx, c)
		s.mu.Unlock()
		if ok {
			renamed[c.to] = true
		}
	}
	if len(renamed) > 0 {
		s.poke()
	}
	return renamed
}

type renameCand struct {
	from, to    string
	size, mtime int64
	want        []byte // the vanished file's slow copy's hash
}

// renameCandidates pairs new fast-only files with vanished fast copies by size, mtime and name. Each vanished copy
// is offered to one new file at most.
func (s *Service) renameCandidates(ctx context.Context, newcomers []string, open map[string]bool) []renameCand {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	for p, l := range s.lost {
		if now.Sub(l.at) > s.cfg.RenameWindow {
			delete(s.lost, p)
		}
	}
	if len(newcomers) == 0 || len(s.lost) == 0 {
		return nil
	}
	type key struct{ size, mtime int64 }
	byStat := map[key][]string{}
	for p, l := range s.lost {
		if l.rec.Safe() && !open[p] {
			k := key{l.rec.Size, l.rec.MtimeNs}
			byStat[k] = append(byStat[k], p)
		}
	}
	var out []renameCand
	for _, np := range newcomers {
		nf, ok, err := s.store.File(ctx, np)
		if err != nil || !ok || !nf.OnFast || nf.OnSlow {
			continue
		}
		k := key{nf.Size, nf.MtimeNs}
		cands := byStat[k]
		if len(cands) > 1 { // a folder renamed: the names inside stay
			var same []string
			for _, c := range cands {
				if domain.Base(c) == domain.Base(np) {
					same = append(same, c)
				}
			}
			cands = same
		}
		if len(cands) != 1 {
			continue // none, or not sure which
		}
		old := cands[0]
		for i, c := range byStat[k] {
			if c == old {
				byStat[k] = append(byStat[k][:i:i], byStat[k][i+1:]...)
				break
			}
		}
		out = append(out, renameCand{from: old, to: np, size: nf.Size, mtime: nf.MtimeNs, want: s.lost[old].rec.Blake3})
	}
	return out
}

// followRename renames the slow copy after a rename through the merged folder, once the hashes matched. The caller
// holds s.mu; everything is checked again, since the lock was let go for the hash.
func (s *Service) followRename(ctx context.Context, c renameCand) bool {
	l, ok := s.lost[c.from]
	if !ok || !bytes.Equal(l.rec.Blake3, c.want) {
		return false
	}
	nf, ok, err := s.store.File(ctx, c.to)
	if err != nil || !ok || !nf.OnFast || nf.OnSlow || nf.Size != c.size || nf.MtimeNs != c.mtime {
		return false
	}
	if _, err := s.br.Stat(domain.Fast, c.from); err == nil {
		return false // the old name has a fast copy again
	}
	if err := s.br.Rename(domain.Slow, c.from, c.to); err != nil {
		s.log.Warn("rename of the slow copy after a rename through the merged folder", "from", c.from, "to", c.to, "err", err)
		return false
	}
	now := s.clock.Now()
	f := l.rec
	f.Path, f.OnFast, f.OnSlow, f.Pinned, f.UpdatedAt = c.to, true, true, nf.Pinned, now.Unix()
	f.Size, f.MtimeNs = nf.Size, nf.MtimeNs
	if err := s.store.DeleteFile(ctx, c.from); err != nil {
		s.log.Error("index after rename", "path", c.from, "err", err)
	}
	if err := s.store.PutFile(ctx, f); err != nil {
		s.log.Error("index after rename", "path", c.to, "err", err)
	}
	if _, err := s.addJob(ctx, domain.Job{Kind: domain.JobVerify, Path: c.to, From: c.from}); err != nil {
		s.log.Error("queue verify after rename", "path", c.to, "err", err)
	}
	delete(s.lost, c.from)
	s.log.Info("renamed through the merged folder: slow copy renamed too", "from", c.from, "to", c.to)
	s.ev.Publish(domain.Event{Type: "file", Path: c.from})
	s.ev.Publish(domain.Event{Type: "file", Path: c.to})
	return true
}

// queueWork queues a protect for a settled file without a current slow copy, or a verify for a slow copy the index
// has no hash for.
func (s *Service) queueWork(ctx context.Context, p string, fastOnly bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok, err := s.store.File(ctx, p)
	if err != nil || !ok {
		return false, err
	}
	var kind domain.JobKind
	switch {
	case domain.NeedsProtect(f, fastOnly, s.clock.Now(), s.cfg.Settle):
		kind = domain.JobProtect
	case f.OnSlow && f.Blake3 == nil:
		kind = domain.JobVerify
	default:
		return false, nil
	}
	_, err = s.addJob(ctx, domain.Job{Kind: kind, Path: p})
	return err == nil, err
}

// addJob queues a job. The caller holds s.mu or knows no job can race it.
func (s *Service) addJob(ctx context.Context, j domain.Job) (int64, error) {
	j.State = domain.JobQueued
	j.CreatedAt = s.clock.Now().Unix()
	id, err := s.store.AddJob(ctx, j)
	if err != nil {
		return 0, err
	}
	j.ID = id
	s.ev.Publish(domain.Event{Type: "job", Job: &j})
	return id, nil
}
