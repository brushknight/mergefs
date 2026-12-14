package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestPathRanges(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	for _, p := range []string{"a", "a b", "a/x", "a/y/z", "a0", "a-1", "ab", "b/a"} {
		if err := s.PutFile(ctx, domain.File{Path: p, Size: 1, OnFast: true}); err != nil {
			t.Fatal(err)
		}
	}
	paths := func(fs []domain.File) (ps []string) {
		for _, f := range fs {
			ps = append(ps, f.Path)
		}
		return
	}
	under, _ := s.FilesUnder(ctx, "a")
	if got := paths(under); len(got) != 3 || got[0] != "a" || got[1] != "a/x" || got[2] != "a/y/z" {
		t.Fatalf("under a: %v", got)
	}
	inA, _ := s.FilesIn(ctx, "a")
	if got := paths(inA); len(got) != 1 || got[0] != "a/x" {
		t.Fatalf("in a: %v", got)
	}
	top, _ := s.FilesIn(ctx, "")
	if len(top) != 5 {
		t.Fatalf("top: %v", paths(top))
	}
	c, _ := s.Counts(ctx, "a")
	if c.Files != 3 || c.OnFast != 3 {
		t.Fatalf("counts %+v", c)
	}
	if err := s.MovePath(ctx, "a", "q/r"); err != nil {
		t.Fatal(err)
	}
	moved, _ := s.FilesUnder(ctx, "q")
	if got := paths(moved); len(got) != 3 || got[2] != "q/r/y/z" {
		t.Fatalf("moved %v", got)
	}
	if _, ok, _ := s.File(ctx, "a0"); !ok {
		t.Fatal("a sibling moved too")
	}
	s.DeleteUnder(ctx, "q")
	if left, _ := s.FilesUnder(ctx, ""); len(left) != 5 {
		t.Fatalf("delete under: %v", paths(left))
	}
}

func TestJobQueue(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now().Unix()
	p, _ := s.AddJob(ctx, domain.Job{Kind: domain.JobProtect, Path: "p", State: domain.JobQueued, CreatedAt: now})
	m, _ := s.AddJob(ctx, domain.Job{Kind: domain.JobToSlow, Path: "m", State: domain.JobQueued, CreatedAt: now})
	j, ok, _ := s.NextJob(ctx)
	if !ok || j.ID != m {
		t.Fatalf("moves first: got %d, want %d", j.ID, m)
	}
	j.State = domain.JobRunning
	s.SaveJob(ctx, j)
	if n, _ := s.RequeueRunning(ctx); n != 1 {
		t.Fatal("requeue")
	}
	j.State, j.FinishedAt = domain.JobDone, now-100
	f := domain.File{Path: "m", OnSlow: true, Blake3: []byte{1}}
	if err := s.FinishJob(ctx, j, &f); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.File(ctx, "m"); string(got.Blake3) != "\x01" {
		t.Fatal("file not saved with the job")
	}
	open, _ := s.OpenJobs(ctx)
	if len(open) != 1 || open[0].ID != p {
		t.Fatalf("open %+v", open)
	}
	if n, _ := s.PruneJobs(ctx, time.Unix(now, 0)); n != 1 {
		t.Fatal("prune")
	}
	all, _ := s.Jobs(ctx, out.JobFilter{States: []domain.JobState{domain.JobQueued}})
	if len(all) != 1 {
		t.Fatalf("filter %+v", all)
	}
}

func TestReopenKeepsSchema(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "i.db")
	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	s.PutFile(ctx, domain.File{Path: "x"})
	s.Close()
	s, err = Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, ok, _ := s.File(ctx, "x"); !ok {
		t.Fatal("lost on reopen")
	}
}

// SlowBytes counts only safe copies that are current and checked.
func TestCountsSlowBytes(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	for _, f := range []domain.File{
		{Path: "d/safe", Size: 10, OnSlow: true, Blake3: []byte{1}},
		{Path: "d/stale", Size: 20, OnFast: true, OnSlow: true, SlowStale: true, Blake3: []byte{1}},
		{Path: "d/unchecked", Size: 40, OnFast: true, OnSlow: true},
		{Path: "d/new", Size: 80, OnFast: true},
	} {
		if err := s.PutFile(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.Counts(ctx, "d")
	if err != nil {
		t.Fatal(err)
	}
	if c.SlowBytes != 10 || c.OnSlow != 1 || c.FastBytes != 140 || c.Bytes != 150 {
		t.Fatalf("%+v", c)
	}
}
