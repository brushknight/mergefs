package watch

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type rec struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (r *rec) Touch(p string) { r.mu.Lock(); r.paths[p] = true; r.mu.Unlock() }
func (r *rec) has(p string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paths[p]
}
func (r *rec) reset() { r.mu.Lock(); r.paths = map[string]bool{}; r.mu.Unlock() }

func waitFor(t *testing.T, r *rec, p string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !r.has(p) {
		if time.Now().After(deadline) {
			t.Fatalf("no change reported for %q (got %v)", p, r.paths)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A folder renamed (as mergerfs does on fast), then a file in it deleted: the change must come with the new name.
func TestRenamedFolderKeepsReporting(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "shoot/A"), 0o755)
	os.WriteFile(filepath.Join(root, "shoot/A/a.mov"), []byte("x"), 0o644)
	r := &rec{paths: map[string]bool{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Run(ctx, root, r, slog.New(slog.NewTextHandler(io.Discard, nil)))
	time.Sleep(200 * time.Millisecond)

	os.WriteFile(filepath.Join(root, "shoot/A/b.mov"), []byte("x"), 0o644)
	waitFor(t, r, "shoot/A/b.mov")

	if err := os.Rename(filepath.Join(root, "shoot"), filepath.Join(root, "renamed")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, r, "renamed")
	time.Sleep(1500 * time.Millisecond)
	r.reset()
	os.Remove(filepath.Join(root, "renamed/A/a.mov"))
	waitFor(t, r, "renamed/A/a.mov")
	if r.has("shoot/A/a.mov") {
		t.Error("reported under the old name")
	}
	os.MkdirAll(filepath.Join(root, "new/deep"), 0o755)
	time.Sleep(1500 * time.Millisecond)
	os.WriteFile(filepath.Join(root, "new/deep/c.mov"), []byte("x"), 0o644)
	waitFor(t, r, "new/deep/c.mov")
}
