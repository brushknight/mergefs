// Package watch reports changes on the fast branch (fsnotify, one watch per folder) to the service. The service's
// regular full scan catches anything missed (too many folders for the inotify limit, events dropped).
package watch

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/fsnotify/fsnotify"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// Run watches root until ctx ends, calling ch.Touch with the changed path relative to root.
func Run(ctx context.Context, root string, ch in.Changes, log *slog.Logger) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer w.Close()
	warned := false
	dirs := map[string]bool{} // the folders watched, by path
	add := func(dir string) {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			if err := w.Add(p); err != nil {
				if !warned {
					warned = true
					log.Warn("cannot watch every folder on fast (raise fs.inotify.max_user_watches on the host); the full scan still finds changes", "err", err)
				}
				return filepath.SkipAll
			}
			dirs[p] = true
			return nil
		})
	}
	// drop forgets the watches of a folder that was renamed or removed, and of the folders in it. inotify keeps a
	// watch on the folder itself, not its name: kept, it would report changes under the old name.
	drop := func(dir string) {
		for p := range dirs {
			if p == dir || strings.HasPrefix(p, dir+string(filepath.Separator)) {
				_ = w.Remove(p)
				delete(dirs, p)
			}
		}
	}
	add(root)
	for {
		select {
		case <-ctx.Done():
			return nil
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				log.Warn("watch events dropped; the next full scan catches up")
				ch.Touch("")
			}
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			name := filepath.Base(ev.Name)
			if domain.Internal(name) {
				continue
			}
			rel, err := filepath.Rel(root, ev.Name)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			rel = filepath.ToSlash(rel)
			if rel == "." {
				rel = ""
			}
			if ev.Has(fsnotify.Rename) || ev.Has(fsnotify.Remove) {
				if dirs[ev.Name] && ev.Name != root {
					drop(ev.Name)
				}
			}
			if ev.Has(fsnotify.Create) {
				add(ev.Name) // a new folder (or one moved in): watch it and everything in it
			}
			ch.Touch(rel) // for a rename this is the old name; the new one comes as a create
		}
	}
}
