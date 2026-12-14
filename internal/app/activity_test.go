package app_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/app"
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// A folder goes from both storages, with everything in it, only when asked with its path repeated, and never
// while a job inside it is open.
func TestDeleteFolderFromBoth(t *testing.T) {
	e := newEnv(t)
	e.protected("d/a.mov", "aaaa")
	e.protected("d/sub/b.mov", "bb")
	e.protected("keep/c.mov", "cc")
	if _, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"d/sub/b.mov"}, To: domain.Slow, Force: true}); err != nil {
		t.Fatal(err)
	}
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "d/sub/b.mov") || !e.has(domain.Slow, "d/sub/b.mov") {
		t.Fatal("b.mov should be stored")
	}
	// a job inside: refused
	e.write(domain.Fast, "d/new.mov", "n", time.Hour)
	e.scan()
	if err := e.svc.Delete(e.ctx, "d", "d"); !errors.Is(err, in.ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	e.svc.Drain(e.ctx)
	for _, confirm := range []string{"", "D", "d/sub", "keep"} {
		if err := e.svc.Delete(e.ctx, "d", confirm); !errors.Is(err, in.ErrConfirm) {
			t.Fatalf("confirm %q: %v", confirm, err)
		}
	}
	if err := e.svc.Delete(e.ctx, "", ""); err == nil {
		t.Fatal("the top folder is never deleted")
	}
	if err := e.svc.Delete(e.ctx, "d", "d/"); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if e.has(loc, "d") {
			t.Fatalf("d still on %s", loc)
		}
	}
	tot, _ := e.svc.Totals(e.ctx)
	if tot.Files != 1 || !e.has(domain.Slow, "keep/c.mov") {
		t.Fatalf("only keep/c.mov is left: %+v", tot)
	}
	if err := e.svc.Delete(e.ctx, "d", "d"); !errors.Is(err, in.ErrNotFound) {
		t.Fatalf("again: %v", err)
	}
}

// One move of many files is one activity line: how many files, bytes, progress, the state of the whole.
func TestActivityGroupsAMove(t *testing.T) {
	e := newEnv(t)
	e.protected("shoot/a.mov", "aaaa")
	e.protected("shoot/b.mov", "bbbbbb")
	e.protected("shoot/c.mov", "cc")
	e.protected("other.mov", "o")
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"shoot"}, To: domain.Slow, Force: true})
	if err != nil || res.Group == 0 || len(res.Jobs) != 3 {
		t.Fatalf("move %v %+v", err, res)
	}
	act, err := e.svc.Activity(e.ctx, 0)
	if err != nil || len(act.Moves) != 1 {
		t.Fatalf("activity %v %+v", err, act)
	}
	m := act.Moves[0]
	if m.ID != res.Group || m.To != domain.Slow || m.Name != "shoot" || m.Path != "shoot" || m.Files != 3 || m.Bytes != 12 || m.State != "queued" ||
		m.Waiting != 3 || m.BytesDone != 0 || m.SecondsLeft != nil {
		t.Fatalf("queued %+v", m)
	}
	e.svc.Drain(e.ctx)
	act, _ = e.svc.Activity(e.ctx, 0)
	m = act.Moves[0]
	if m.State != "done" || m.Done != 3 || m.Waiting != 0 || m.BytesDone != 12 || m.Percent != 100 || m.FinishedAt == 0 {
		t.Fatalf("done %+v", m)
	}
	// a second move is newer, so first; a one-file move is named by its file
	res2, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"shoot/a.mov", "other.mov"}, To: domain.Fast})
	act, _ = e.svc.Activity(e.ctx, 0)
	if len(act.Moves) != 2 || act.Moves[0].ID != res2.Group || act.Moves[0].Name != "" || act.Moves[0].Path != "" || act.Moves[0].Files != 1 || act.Moves[0].To != domain.Fast {
		t.Fatalf("second %+v", act.Moves)
	}
	if act, _ = e.svc.Activity(e.ctx, 1); len(act.Moves) != 1 {
		t.Fatal("limit")
	}
}

// Cancelling a move cancels every file still waiting; nothing moved is touched.
func TestCancelAGroup(t *testing.T) {
	e := newEnv(t)
	e.protected("s/a.mov", "a")
	e.protected("s/b.mov", "b")
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"s"}, To: domain.Slow, Force: true})
	if err := e.svc.CancelGroup(e.ctx, res.Group); err != nil {
		t.Fatal(err)
	}
	if n := e.svc.Drain(e.ctx); n != 0 {
		t.Fatalf("%d jobs ran", n)
	}
	act, _ := e.svc.Activity(e.ctx, 0)
	if m := act.Moves[0]; m.State != "cancelled" || m.Cancelled != 2 {
		t.Fatalf("%+v", m)
	}
	if !e.has(domain.Fast, "s/a.mov") || !e.has(domain.Fast, "s/b.mov") {
		t.Fatal("cancelled files stay on fast")
	}
	if err := e.svc.CancelGroup(e.ctx, res.Group); !errors.Is(err, in.ErrFinished) {
		t.Fatalf("again: %v", err)
	}
	if err := e.svc.CancelGroup(e.ctx, 999); !errors.Is(err, in.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

// A move where one file fails says which, and why; the rest still moves.
func TestActivityPartlyFailed(t *testing.T) {
	e := newEnv(t)
	e.protected("s/good.mov", "good")
	e.protected("s/bad.mov", "bad!")
	if _, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"s"}, To: domain.Slow, Force: true}); err != nil {
		t.Fatal(err)
	}
	e.svc.Drain(e.ctx)
	e.corrupt(domain.Slow, "s/bad.mov")
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"s"}, To: domain.Fast})
	e.svc.Drain(e.ctx)
	act, _ := e.svc.Activity(e.ctx, 0)
	m := act.Moves[0]
	if m.ID != res.Group || m.State != "partial" || m.Done != 1 || m.Failed != 1 || m.FailedPath != "s/bad.mov" || m.Error == "" {
		t.Fatalf("%+v", m)
	}
}

// While a move runs, its line shows the file moving, the bytes done, the speed and the time left.
func TestActivityWhileRunning(t *testing.T) {
	e := newEnv(t)
	big := strings.Repeat("x", 3<<20)
	e.protected("r/big.mov", big)
	e.protected("r/small.mov", "s")
	if _, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"r"}, To: domain.Slow, Force: true}); err != nil {
		t.Fatal(err)
	}
	e.svc.Drain(e.ctx)
	e.br.Limit = 1 << 20 // 1 MB/s: the copy back takes a few seconds
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"r"}, To: domain.Fast})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { e.svc.Drain(e.ctx); close(done) }()
	var seen in.Move
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond)
		e.clock.Advance(time.Second)
		act, err := e.svc.Activity(e.ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		m := act.Moves[0]
		if m.ID == res.Group && m.State == "running" && m.Current == "r/big.mov" && m.BytesDone > 0 && m.SecondsLeft != nil {
			seen = m
			break
		}
	}
	// cancelling mid-copy stops it; the safe copy stays, no half file is left on fast
	if err := e.svc.CancelGroup(e.ctx, res.Group); err != nil {
		t.Fatal(err)
	}
	<-done
	if !e.has(domain.Slow, "r/big.mov") || e.has(domain.Fast, "r/big.mov") || e.has(domain.Fast, "r/big.mov"+domain.PartSuffix) {
		t.Fatal("after the cancel: the safe copy only")
	}
	if seen.ID == 0 {
		t.Fatal("never saw the move running with a speed")
	}
	if seen.Speed <= 0 || seen.BytesDone >= seen.Bytes || seen.Percent <= 0 || seen.Percent >= 100 || *seen.SecondsLeft <= 0 {
		t.Fatalf("%+v", seen)
	}
}
