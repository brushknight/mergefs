package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// The verifier's repro: a symlinked folder in a storage pointed outside it, and delete removed the file out there.
func TestDeleteNeverThroughALink(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	os.WriteFile(victim, []byte("not ours"), 0o644)
	if err := os.Symlink(outside, filepath.Join(e.fast, "link")); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(e.ctx, "link/victim.txt", "link/victim.txt"); !errors.Is(err, domain.ErrThroughLink) {
		t.Fatalf("delete through a link: %v", err)
	}
	// on the safe side too
	os.Symlink(outside, filepath.Join(e.slow, "slink"))
	if err := e.svc.Delete(e.ctx, "slink/victim.txt", "slink/victim.txt"); !errors.Is(err, domain.ErrThroughLink) {
		t.Fatalf("delete through a link on safe: %v", err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("the file outside both storages is gone")
	}
	// the link itself can go: the link, not what it points to
	if err := e.svc.Delete(e.ctx, "link", "link"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(e.fast, "link")); err == nil {
		t.Fatal("link still there")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("deleting the link removed what it points to")
	}
}

// The verifier's repro: the dialog counted the indexed files, the server removed the folder on disk, and a new file
// with no safe copy went with it. A folder delete removes only what was counted, and refuses when the folder holds
// more than that.
func TestFolderDeleteOnlyWhatWasCounted(t *testing.T) {
	e := newEnv(t)
	e.protected("shoot/a.mov", "aaaa")
	e.write(domain.Fast, "shoot/new.mov", "fresh", 0) // just written: no scan has counted it, no safe copy
	if tree, _ := e.svc.Tree(e.ctx, ""); tree.Entries[0].Counts.Files != 1 {
		t.Fatalf("the dialog would show %+v", tree.Entries[0].Counts)
	}
	err := e.svc.DeleteCounted(e.ctx, "shoot", "shoot", 1)
	if !errors.Is(err, in.ErrNotAsShown) {
		t.Fatalf("a folder with an uncounted file: %v", err)
	}
	if _, ok := e.read(domain.Fast, "shoot/new.mov"); !ok || !e.has(domain.Fast, "shoot/a.mov") || !e.has(domain.Slow, "shoot/a.mov") {
		t.Fatal("a refused delete removed something")
	}

	// counted now, but the person saw 1 file: refused until they look again
	e.touch(domain.Fast, "shoot/new.mov", time.Hour)
	e.scan()
	e.svc.Drain(e.ctx)
	if err := e.svc.DeleteCounted(e.ctx, "shoot", "shoot", 1); !errors.Is(err, in.ErrNotAsShown) {
		t.Fatalf("a stale count: %v", err)
	}
	if err := e.svc.DeleteCounted(e.ctx, "shoot", "shoot", 2); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []domain.Location{domain.Fast, domain.Slow} {
		if e.has(loc, "shoot") {
			t.Fatalf("shoot still on %s", loc)
		}
	}
}

// A file on safe that the index does not know (written there outside the service) also stops a folder delete.
func TestFolderDeleteRefusesUnknownSafeFile(t *testing.T) {
	e := newEnv(t)
	e.protected("d/a.mov", "aaaa")
	e.write(domain.Slow, "d/stray.mov", "s", time.Hour)
	if err := e.svc.Delete(e.ctx, "d", "d"); !errors.Is(err, in.ErrNotAsShown) {
		t.Fatalf("an unknown safe file: %v", err)
	}
	if !e.has(domain.Slow, "d/stray.mov") || !e.has(domain.Slow, "d/a.mov") {
		t.Fatal("a refused delete removed something")
	}
}
