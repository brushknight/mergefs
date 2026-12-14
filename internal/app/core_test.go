package app_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/app"
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	"github.com/brushknight/mergefs/internal/ports/out"
)

func TestProtectNewFile(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "shoot/a.mov", "footage", 2*time.Minute)
	e.scan()
	if n := e.svc.Drain(e.ctx); n != 1 {
		t.Fatalf("%d jobs ran", n)
	}
	got, ok := e.read(domain.Slow, "shoot/a.mov")
	if !ok || got != "footage" {
		t.Fatalf("slow copy: %q %v", got, ok)
	}
	f := e.rec("shoot/a.mov")
	if f.State() != domain.StateReady || !eqHash(f.Blake3, "footage") || f.SlowVerifiedAt == 0 {
		t.Fatalf("record %+v", f)
	}
	fi, _ := os.Stat(filepath.Join(e.fast, "shoot/a.mov"))
	si, _ := os.Stat(filepath.Join(e.slow, "shoot/a.mov"))
	if !fi.ModTime().Equal(si.ModTime()) || fi.Mode() != si.Mode() {
		t.Errorf("mtime or mode not kept: %v %v / %v %v", fi.ModTime(), fi.Mode(), si.ModTime(), si.Mode())
	}
	e.scan()
	if n := e.svc.Drain(e.ctx); n != 0 {
		t.Errorf("a second scan queued %d jobs", n)
	}
}

func TestNewFileWaitsUntilSettled(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "a.mov", "x", 10*time.Second)
	e.scan()
	if n := e.svc.Drain(e.ctx); n != 0 {
		t.Fatalf("a file still changing was copied (%d jobs)", n)
	}
	if e.has(domain.Slow, "a.mov") {
		t.Fatal("slow copy of an unsettled file")
	}
	e.clock.Advance(time.Minute)
	e.scan()
	e.svc.Drain(e.ctx)
	if !e.has(domain.Slow, "a.mov") {
		t.Fatal("no slow copy once settled")
	}
}

func TestWatcherTouchProtectsOnceSettled(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "d/a.mov", "x", 0)
	e.svc.Touch("d/a.mov")
	e.svc.ScanTouched(e.ctx)
	if e.svc.Drain(e.ctx) != 0 {
		t.Fatal("looked at before the settle time")
	}
	e.clock.Advance(61 * time.Second)
	e.svc.ScanTouched(e.ctx)
	e.svc.Drain(e.ctx)
	if !e.has(domain.Slow, "d/a.mov") {
		t.Fatal("no slow copy after the watcher's change settled")
	}
}

func TestToSlowAndBack(t *testing.T) {
	e := newEnv(t)
	e.protected("p/clip.mov", "frames")
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"p"}, To: domain.Slow})
	if err != nil || len(res.Jobs) != 1 {
		t.Fatalf("move: %+v %v", res, err)
	}
	e.svc.Drain(e.ctx)
	if j := e.job(res.Jobs[0]); j.State != domain.JobDone {
		t.Fatalf("job %+v", j)
	}
	if e.has(domain.Fast, "p/clip.mov") {
		t.Fatal("fast copy still there")
	}
	if e.has(domain.Fast, "p") {
		t.Error("empty folder left on fast")
	}
	if f := e.rec("p/clip.mov"); f.State() != domain.StateStored {
		t.Fatalf("state %s", f.State())
	}

	res, err = e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"p/clip.mov"}, To: domain.Fast})
	if err != nil || len(res.Jobs) != 1 {
		t.Fatalf("move back: %+v %v", res, err)
	}
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Fast, "p/clip.mov"); got != "frames" {
		t.Fatalf("fast copy %q", got)
	}
	f := e.rec("p/clip.mov")
	if f.State() != domain.StateReady {
		t.Fatalf("state %s", f.State())
	}
	fi, _ := os.Stat(filepath.Join(e.fast, "p/clip.mov"))
	if fi.ModTime().UnixNano() != f.MtimeNs {
		t.Error("mtime not kept on the way back")
	}
}

func TestToSlowOfANewFileCopiesFirst(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "n.mov", "new", time.Hour)
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"n.mov"}, To: domain.Slow})
	if err != nil || len(res.Jobs) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "n.mov") || !e.has(domain.Slow, "n.mov") {
		t.Fatal("not moved")
	}
	if f := e.rec("n.mov"); !eqHash(f.Blake3, "new") {
		t.Fatal("hash")
	}
}

func TestToSlowRefusesRecentChangesUnlessForced(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "r.mov", "x", 2*time.Minute)
	e.scan()
	e.svc.Drain(e.ctx)
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"r.mov"}, To: domain.Slow})
	if err != nil || len(res.Jobs) != 0 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "changed recently") {
		t.Fatalf("%+v %v", res, err)
	}
	res, _ = e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"r.mov"}, To: domain.Slow, Force: true})
	if len(res.Jobs) != 1 {
		t.Fatalf("forced: %+v", res)
	}
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "r.mov") {
		t.Fatal("forced move did not drop the fast copy")
	}
}

func TestPinnedStaysOnFast(t *testing.T) {
	e := newEnv(t)
	e.protected("k/keep.mov", "k")
	if _, err := e.svc.SetPinned(e.ctx, "k/keep.mov", true); err != nil {
		t.Fatal(err)
	}
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"k"}, To: domain.Slow, Force: true})
	if len(res.Jobs) != 0 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Reason, "pinned") {
		t.Fatalf("%+v", res)
	}
	// the pin is a file on fast: it survives a lost index
	os.Remove(e.db)
	e.open()
	if err := e.svc.Recover(e.ctx); err != nil {
		t.Fatal(err)
	}
	if !e.rec("k/keep.mov").Pinned {
		t.Fatal("pin lost with the index")
	}
	// pinning a stored file brings it back
	e.protected("s.mov", "s")
	e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"s.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	res, err := e.svc.SetPinned(e.ctx, "s.mov", true)
	if err != nil || len(res.Jobs) != 1 {
		t.Fatalf("pin stored: %+v %v", res, err)
	}
	e.svc.Drain(e.ctx)
	if !e.has(domain.Fast, "s.mov") {
		t.Fatal("pinned stored file not brought to fast")
	}
}

func TestFastOnlyFolder(t *testing.T) {
	e := newEnv(t)
	if err := os.MkdirAll(filepath.Join(e.fast, "renders"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetFastOnly(e.ctx, "renders", true); err != nil {
		t.Fatal(err)
	}
	e.write(domain.Fast, "renders/cut/v1.mov", "v1", time.Hour)
	e.scan()
	if n := e.svc.Drain(e.ctx); n != 0 || e.has(domain.Slow, "renders/cut/v1.mov") {
		t.Fatal("a file in a fast-only folder was copied to slow")
	}
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"renders"}, To: domain.Slow, Force: true})
	if len(res.Jobs) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("%+v", res)
	}
	tr, err := e.svc.Tree(e.ctx, "")
	if err != nil || len(tr.Entries) != 1 || !tr.Entries[0].FastOnly {
		t.Fatalf("tree %+v %v", tr, err)
	}
	if err := e.svc.SetFastOnly(e.ctx, "renders", false); err != nil {
		t.Fatal(err)
	}
	e.scan()
	e.svc.Drain(e.ctx)
	if !e.has(domain.Slow, "renders/cut/v1.mov") {
		t.Fatal("not protected once the mark is cleared")
	}
}

// questions.md 8: a file edited after it got its slow copy is never dropped with only the old version on slow.
func TestEditAfterProtect(t *testing.T) {
	e := newEnv(t)
	e.protected("e.drp", "version 1")
	e.write(domain.Fast, "e.drp", "version 2, longer", 30*time.Minute)

	// no scan in between: the move itself sees the change
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"e.drp"}, To: domain.Slow})
	if len(res.Jobs) != 1 {
		t.Fatalf("%+v", res)
	}
	e.svc.Drain(e.ctx)
	j := e.job(res.Jobs[0])
	if j.State != domain.JobFailed || !strings.Contains(j.Error, "changed") {
		t.Fatalf("job %+v", j)
	}
	if got, _ := e.read(domain.Fast, "e.drp"); got != "version 2, longer" {
		t.Fatalf("fast copy %q", got)
	}
	if f := e.rec("e.drp"); f.State() != domain.StateChanged {
		t.Fatalf("state %s", f.State())
	}
	// the scan protects the new version, replacing the stale slow copy
	e.scan()
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "e.drp"); got != "version 2, longer" {
		t.Fatalf("slow copy %q", got)
	}
	res, _ = e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"e.drp"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "e.drp") {
		t.Fatal("not moved after the new version was protected")
	}
}

// changeOnHash edits the fast copy right after the service hashed it: a write landing between the verify and the
// unlink.
type changeOnHash struct {
	out.Branches
	e    *env
	path string
	done bool
}

func (c *changeOnHash) Hash(ctx context.Context, loc domain.Location, p string, nh func() hashT, pr func(int64)) ([]byte, domain.Stat, error) {
	h, st, err := c.Branches.Hash(ctx, loc, p, nh, pr)
	if loc == domain.Fast && p == c.path && !c.done {
		c.done = true
		c.e.write(domain.Fast, p, "late write", 20*time.Minute)
	}
	return h, st, err
}

func TestWriteDuringToSlowKeepsFastCopy(t *testing.T) {
	e := newEnv(t)
	e.protected("w.mov", "before")
	e.wrap = &changeOnHash{Branches: e.br, e: e, path: "w.mov"}
	e.open()
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"w.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	if j := e.job(res.Jobs[0]); j.State != domain.JobFailed {
		t.Fatalf("job %+v", j)
	}
	if got, _ := e.read(domain.Fast, "w.mov"); got != "late write" {
		t.Fatalf("fast copy %q", got)
	}
	if f := e.rec("w.mov"); !f.SlowStale {
		t.Fatal("slow copy not marked stale")
	}
}

func TestOpenFileDuringToSlow(t *testing.T) {
	e := newEnv(t)
	e.protected("o.mov", "open while moved")
	h, err := os.Open(filepath.Join(e.fast, "o.mov"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"o.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "o.mov") {
		t.Fatal("not moved")
	}
	b, err := io.ReadAll(h)
	if err != nil || string(b) != "open while moved" {
		t.Fatalf("the open handle stopped working: %q %v", b, err)
	}
	if got, _ := e.read(domain.Slow, "o.mov"); got != "open while moved" {
		t.Fatal("new opens do not get the slow copy")
	}
}

// corrupt flips the content of a file, keeping its size and mtime (bit rot).
func (e *env) corrupt(loc domain.Location, p string) {
	e.t.Helper()
	abs := filepath.Join(e.root(loc), p)
	fi, _ := os.Stat(abs)
	b, _ := os.ReadFile(abs)
	b[0] ^= 0xff
	os.WriteFile(abs, b, 0o640)
	os.Chtimes(abs, fi.ModTime(), fi.ModTime())
}

func TestHashMismatchKeepsBoth(t *testing.T) {
	e := newEnv(t)
	e.protected("m.mov", "good bytes")
	e.corrupt(domain.Slow, "m.mov")
	res, _ := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"m.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	j := e.job(res.Jobs[0])
	if j.State != domain.JobFailed || !strings.Contains(j.Error, "hash mismatch") {
		t.Fatalf("job %+v", j)
	}
	if got, _ := e.read(domain.Fast, "m.mov"); got != "good bytes" {
		t.Fatal("fast copy lost")
	}

	// a stored file whose slow copy rotted is not brought back as if it were fine
	e2 := newEnv(t)
	e2.protected("s.mov", "good bytes")
	e2.svc.Move(e2.ctx, app.MoveRequest{Paths: []string{"s.mov"}, To: domain.Slow})
	e2.svc.Drain(e2.ctx)
	e2.corrupt(domain.Slow, "s.mov")
	res, _ = e2.svc.Move(e2.ctx, app.MoveRequest{Paths: []string{"s.mov"}, To: domain.Fast})
	e2.svc.Drain(e2.ctx)
	j = e2.job(res.Jobs[0])
	if j.State != domain.JobFailed || !strings.Contains(j.Error, "expected hash") {
		t.Fatalf("job %+v", j)
	}
	if e2.has(domain.Fast, "s.mov") || e2.has(domain.Fast, "s.mov"+domain.PartSuffix) {
		t.Fatal("a copy that does not match was put on fast")
	}
	if !e2.has(domain.Slow, "s.mov") {
		t.Fatal("slow copy removed")
	}
}

func TestCrashMidCopy(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "c/big.mov", "the whole file", time.Hour)
	e.scan()
	// the service died while copying: a part on slow, the job still running
	e.write(domain.Slow, "c/big.mov"+domain.PartSuffix, "the wh", time.Hour)
	j, ok, _ := e.store.NextJob(e.ctx)
	if !ok {
		t.Fatal("no job queued")
	}
	j.State = domain.JobRunning
	e.store.SaveJob(e.ctx, j)

	e.open()
	if err := e.svc.Recover(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.has(domain.Slow, "c/big.mov"+domain.PartSuffix) {
		t.Fatal("leftover part not removed")
	}
	if got := e.job(j.ID); got.State != domain.JobQueued {
		t.Fatalf("job %+v", got)
	}
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "c/big.mov"); got != "the whole file" {
		t.Fatalf("slow copy %q", got)
	}
}

func TestCancelRunningCopy(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "big.bin", strings.Repeat("x", 4<<20), time.Hour)
	e.br.Limit = 1 << 20 // 1 MiB/s: about 8 s for the copy and its read back
	e.br.BufSize = 64 << 10
	e.scan()
	j, _, _ := e.store.NextJob(e.ctx)
	done := make(chan struct{})
	go func() { e.svc.Drain(e.ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for e.job(j.ID).State != domain.JobRunning || !e.has(domain.Slow, "big.bin"+domain.PartSuffix) {
		if time.Now().After(deadline) {
			t.Fatal("the copy did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := e.svc.CancelJob(e.ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	<-done
	if got := e.job(j.ID); got.State != domain.JobCancelled {
		t.Fatalf("job %+v", got)
	}
	if e.has(domain.Slow, "big.bin") || e.has(domain.Slow, "big.bin"+domain.PartSuffix) {
		t.Fatal("cancelled copy left something on slow")
	}
	if !e.has(domain.Fast, "big.bin") {
		t.Fatal("source touched")
	}
	if err := e.svc.CancelJob(e.ctx, j.ID); !errors.Is(err, in.ErrFinished) {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestCancelQueued(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "q.mov", "q", time.Hour)
	e.scan()
	j, _, _ := e.store.NextJob(e.ctx)
	if err := e.svc.CancelJob(e.ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	if e.svc.Drain(e.ctx) != 0 || e.has(domain.Slow, "q.mov") {
		t.Fatal("a cancelled job ran")
	}
}

// What mergerfs does on a rename through the merged folder: only the fast copy moves.
func TestRenameThroughMergedFolder(t *testing.T) {
	e := newEnv(t)
	e.protected("old/a.mov", "aaa")
	e.protected("old/b.mov", "bbb")
	if err := os.Rename(filepath.Join(e.fast, "old"), filepath.Join(e.fast, "new")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	e.svc.Drain(e.ctx) // the verify jobs
	for _, n := range []string{"a.mov", "b.mov"} {
		if !e.has(domain.Slow, "new/"+n) || e.has(domain.Slow, "old/"+n) {
			t.Fatalf("slow copy of %s not renamed", n)
		}
		if f := e.rec("new/" + n); f.State() != domain.StateReady {
			t.Fatalf("%s: %s", n, f.State())
		}
		e.noRec("old/" + n)
	}
	if e.has(domain.Slow, "old") {
		t.Error("old folder left on slow: it would show again in the merged folder")
	}
}

func TestDeleteThroughMergedFolderKeepsSlowCopy(t *testing.T) {
	e := newEnv(t)
	e.protected("d.mov", "keep me")
	os.Remove(filepath.Join(e.fast, "d.mov"))
	e.scan()
	if f := e.rec("d.mov"); f.State() != domain.StateStored {
		t.Fatalf("state %s", f.State())
	}
	if got, _ := e.read(domain.Slow, "d.mov"); got != "keep me" {
		t.Fatal("slow copy touched")
	}
}

func TestRebuildIndex(t *testing.T) {
	e := newEnv(t)
	e.protected("same.mov", "same")
	e.protected("diff.mov", "old")
	e.protected("stored.mov", "stored")
	e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"stored.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	e.write(domain.Fast, "diff.mov", "new and different", time.Hour)

	os.Remove(e.db)
	os.Remove(e.db + "-wal")
	os.Remove(e.db + "-shm")
	e.open()
	if err := e.svc.Recover(e.ctx); err != nil {
		t.Fatal(err)
	}
	if f := e.rec("stored.mov"); f.State() != domain.StateUnverified {
		t.Fatalf("stored before verify: %s", f.State())
	}
	e.svc.Drain(e.ctx)
	if f := e.rec("stored.mov"); f.State() != domain.StateStored || !eqHash(f.Blake3, "stored") {
		t.Fatalf("stored: %+v", f)
	}
	if f := e.rec("same.mov"); f.State() != domain.StateReady {
		t.Fatalf("same: %s", f.State())
	}
	if f := e.rec("diff.mov"); f.State() != domain.StateChanged {
		t.Fatalf("diff: %s", f.State())
	}
	e.scan()
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "diff.mov"); got != "new and different" {
		t.Fatalf("diff slow copy %q", got)
	}
}

func TestRoomCheckRefusesWholeMove(t *testing.T) {
	e := newEnv(t)
	e.protected("r1.mov", "1")
	e.protected("r2.mov", "2")
	e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{""}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	e.cfg.Margin = domain.Margin{Percent: 100}
	e.open()
	res, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{""}, To: domain.Fast})
	if !errors.Is(err, domain.ErrNoRoom) || len(res.Jobs) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if e.svc.Drain(e.ctx) != 0 {
		t.Fatal("something was queued")
	}
}

func TestRenameAndDeleteCalls(t *testing.T) {
	e := newEnv(t)
	e.protected("x/a.mov", "a")
	if err := e.svc.Rename(e.ctx, "x", "y/z"); err != nil {
		t.Fatal(err)
	}
	if !e.has(domain.Fast, "y/z/a.mov") || !e.has(domain.Slow, "y/z/a.mov") || e.has(domain.Slow, "x") {
		t.Fatal("not renamed on both branches")
	}
	if f := e.rec("y/z/a.mov"); f.State() != domain.StateReady {
		t.Fatal(f.State())
	}
	e.protected("taken.mov", "t")
	if err := e.svc.Rename(e.ctx, "y/z/a.mov", "taken.mov"); !errors.Is(err, in.ErrConflict) {
		t.Fatalf("rename over a file: %v", err)
	}
	if err := e.svc.Delete(e.ctx, "y", "x"); !errors.Is(err, in.ErrConfirm) {
		t.Fatalf("delete without confirm: %v", err)
	}
	if err := e.svc.Delete(e.ctx, "y", "y"); err != nil {
		t.Fatal(err)
	}
	if e.has(domain.Fast, "y") || e.has(domain.Slow, "y") {
		t.Fatal("not deleted from both")
	}
	e.noRec("y/z/a.mov")
	if err := e.svc.Delete(e.ctx, "", ""); err == nil {
		t.Fatal("deleted the root")
	}
	if _, err := e.svc.Tree(e.ctx, "../etc"); !errors.Is(err, in.ErrBadPath) {
		t.Fatalf("path outside: %v", err)
	}
}

func TestBusyPathRefusesRenameAndDelete(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "b.mov", "b", time.Hour)
	e.scan() // a protect is queued
	if err := e.svc.Delete(e.ctx, "b.mov", "b.mov"); !errors.Is(err, in.ErrBusy) {
		t.Fatalf("%v", err)
	}
	if err := e.svc.Rename(e.ctx, "b.mov", "c.mov"); !errors.Is(err, in.ErrBusy) {
		t.Fatalf("%v", err)
	}
}

func TestTreeAndCounts(t *testing.T) {
	e := newEnv(t)
	e.protected("f/1.mov", "1")
	e.protected("f/2.mov", "22")
	e.protected("f/sub/3.mov", "333")
	e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"f/2.mov"}, To: domain.Slow})
	e.svc.Drain(e.ctx)
	e.write(domain.Fast, "f/new.mov", "n", time.Second) // not indexed yet
	os.Symlink("1.mov", filepath.Join(e.fast, "f/link"))

	tr, err := e.svc.Tree(e.ctx, "")
	if err != nil || len(tr.Entries) != 1 {
		t.Fatalf("%+v %v", tr, err)
	}
	c := tr.Entries[0].Counts
	if c.Files != 3 || c.OnFast != 2 || c.OnSlow != 3 || c.Bytes != 6 {
		t.Fatalf("counts %+v", c)
	}
	tr, err = e.svc.Tree(e.ctx, "f")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, en := range tr.Entries {
		names = append(names, en.Name+":"+en.Kind+":"+string(en.State))
	}
	want := "sub:folder: 1.mov:file:ready 2.mov:file:stored link:symlink: new.mov:file:new"
	if strings.Join(names, " ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(names, " "), want)
	}
	for _, en := range tr.Entries {
		if en.Name == "new.mov" && !en.ChangedRecently {
			t.Error("new.mov not marked changed recently")
		}
	}
	if _, err := e.svc.Tree(e.ctx, "f/1.mov"); !errors.Is(err, in.ErrNotFolder) {
		t.Fatalf("tree of a file: %v", err)
	}
	if _, err := e.svc.Tree(e.ctx, "nope"); !errors.Is(err, in.ErrNotFound) {
		t.Fatalf("tree of nothing: %v", err)
	}
	fi, err := e.svc.File(e.ctx, "f/2.mov")
	if err != nil || fi.State != domain.StateStored || fi.Blake3 == "" {
		t.Fatalf("%+v %v", fi, err)
	}
}

// The independent check's repro: a ready file deleted through the merged folder, then an unrelated new file with
// the same size and mtime. Same size and mtime is not the same file: the deleted file's slow copy must survive.
func TestSameSizeAndMtimeIsNotARename(t *testing.T) {
	e := newEnv(t)
	e.protected("a.mov", "AAAA")
	os.Remove(filepath.Join(e.fast, "a.mov")) // delete through the merged folder: only the fast copy goes
	e.write(domain.Fast, "b.mov", "BBBB", time.Hour)
	fi, _ := os.Stat(filepath.Join(e.slow, "a.mov"))
	os.Chtimes(filepath.Join(e.fast, "b.mov"), fi.ModTime(), fi.ModTime()) // the same mtime, to the nanosecond

	e.scan()
	e.svc.Drain(e.ctx)
	e.scan()
	e.svc.Drain(e.ctx)
	if got, ok := e.read(domain.Slow, "a.mov"); !ok || got != "AAAA" {
		t.Fatalf("the slow copy of a.mov: %q %v", got, ok)
	}
	if got, _ := e.read(domain.Slow, "b.mov"); got != "BBBB" {
		t.Fatalf("slow b.mov %q", got)
	}
	if f := e.rec("a.mov"); f.State() != domain.StateStored || !eqHash(f.Blake3, "AAAA") {
		t.Fatalf("a.mov %+v", f)
	}
	if f := e.rec("b.mov"); f.State() != domain.StateReady || !eqHash(f.Blake3, "BBBB") {
		t.Fatalf("b.mov %+v", f)
	}
}

// A followed rename whose verify then finds different bytes (the new file changed between the match and the
// verify): the slow copy goes back to its old name, never marked stale, never overwritten.
func TestFollowedRenameThatFailsVerifyMovesBack(t *testing.T) {
	e := newEnv(t)
	e.protected("old.mov", "original")
	if err := os.Rename(filepath.Join(e.fast, "old.mov"), filepath.Join(e.fast, "new.mov")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	if !e.has(domain.Slow, "new.mov") {
		t.Fatal("the rename was not followed")
	}
	e.corrupt(domain.Fast, "new.mov") // same size and mtime, other bytes
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "old.mov"); got != "original" {
		t.Fatalf("slow old.mov %q", got)
	}
	if f := e.rec("old.mov"); f.State() != domain.StateStored || !eqHash(f.Blake3, "original") {
		t.Fatalf("old.mov %+v", f)
	}
	if f := e.rec("new.mov"); f.OnSlow || f.SlowStale {
		t.Fatalf("new.mov %+v", f)
	}
	e.scan()
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "old.mov"); got != "original" {
		t.Fatalf("slow old.mov after the protect %q", got)
	}
	if f := e.rec("new.mov"); f.State() != domain.StateReady {
		t.Fatalf("new.mov not protected: %s", f.State())
	}
}

func TestKeptNameWhenTheOldPathIsTaken(t *testing.T) {
	e := newEnv(t)
	e.protected("d/old.mov", "original")
	os.Rename(filepath.Join(e.fast, "d/old.mov"), filepath.Join(e.fast, "d/new.mov"))
	e.scan()
	e.corrupt(domain.Fast, "d/new.mov")
	e.write(domain.Fast, "d/old.mov", "someone else", time.Hour) // the old name is taken meanwhile
	e.svc.Drain(e.ctx)
	if got, _ := e.read(domain.Slow, "d/old (kept 1).mov"); got != "original" {
		t.Fatalf("kept copy %q", got)
	}
}

// Every handler in the bundle is set: an adapter never meets a nil use case.
func TestEveryUseCaseHasAHandler(t *testing.T) {
	e := newEnv(t)
	uc := e.svc.UseCases()
	for _, part := range []reflect.Value{reflect.ValueOf(uc.Commands), reflect.ValueOf(uc.Queries)} {
		for i := 0; i < part.NumField(); i++ {
			if part.Field(i).IsNil() {
				t.Errorf("%s has no handler", part.Type().Field(i).Name)
			}
		}
	}
}
