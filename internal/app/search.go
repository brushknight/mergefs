package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// Search pages.
const (
	DefaultSearchLimit = 100
	MaxSearchLimit     = 1000
)

// search finds files and folders in the index. Plain text matches names: a file by its name, a folder by its own
// name (a folder is in the index through the files it holds). Text with a slash matches files' whole paths.
func (s *Service) search(ctx context.Context, q string, offset, limit int) (in.Search, error) {
	text, byPath, ok := domain.SearchText(q)
	if !ok {
		return in.Search{}, fmt.Errorf("%w: search for something", in.ErrBadQuery)
	}
	offset, limit, err := pageOf(offset, limit, DefaultSearchLimit, MaxSearchLimit)
	if err != nil {
		return in.Search{}, err
	}
	files, dirs, err := s.match(ctx, text, byPath)
	if err != nil {
		return in.Search{}, err
	}
	parents := map[string]bool{}
	for _, f := range files {
		parents[domain.Parent(f.Path)] = true
	}
	res := in.Search{Query: q, Total: len(dirs) + len(files), Files: len(files), InFolders: len(parents), Offset: offset,
		Limit: limit, Items: []in.SearchItem{}}
	for i := offset; i < res.Total && len(res.Items) < limit; i++ {
		if i < len(dirs) {
			d := dirs[i]
			c, err := s.store.Counts(ctx, d)
			if err != nil {
				return in.Search{}, err
			}
			res.Items = append(res.Items, in.SearchItem{Name: domain.Base(d), Path: d, Folder: domain.Parent(d), Kind: "folder",
				Size: c.Bytes, OnFast: c.OnFast > 0, OnSlow: c.OnSlow > 0, Counts: counts(c)})
			continue
		}
		f := files[i-len(dirs)]
		res.Items = append(res.Items, in.SearchItem{Name: domain.Base(f.Path), Path: f.Path, Folder: domain.Parent(f.Path),
			Kind: "file", Size: f.Size, OnFast: f.OnFast, OnSlow: f.OnSlow, State: f.State(), Pinned: f.Pinned})
	}
	return res, nil
}

// totals counts every indexed file, and the folders that hold them.
func (s *Service) totals(ctx context.Context) (in.Totals, error) {
	c, err := s.store.Counts(ctx, "")
	if err != nil {
		return in.Totals{}, err
	}
	all, err := s.store.FilesUnder(ctx, "")
	if err != nil {
		return in.Totals{}, err
	}
	dirs := map[string]bool{}
	for _, f := range all {
		for d := domain.Parent(f.Path); d != "" && !dirs[d]; d = domain.Parent(d) {
			dirs[d] = true
		}
	}
	return in.Totals{Counts: *counts(c), Folders: int64(len(dirs))}, nil
}

// match runs a search over every indexed file: the files it matches, and the folders (by their own name).
func (s *Service) match(ctx context.Context, text string, byPath bool) ([]domain.File, []string, error) {
	all, err := s.store.FilesUnder(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	var files []domain.File
	folders := map[string]bool{}
	for _, f := range all {
		if byPath {
			if strings.Contains(strings.ToLower(f.Path), text) {
				files = append(files, f)
			}
			continue
		}
		if domain.MatchName(text, domain.Base(f.Path)) {
			files = append(files, f)
		}
		for d := domain.Parent(f.Path); d != ""; d = domain.Parent(d) {
			if folders[d] {
				break // its parents were looked at already
			}
			if domain.MatchName(text, domain.Base(d)) {
				folders[d] = true
			}
		}
	}
	var dirs []string
	for d := range folders {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return files, dirs, nil
}

// moveMatching moves the files a search for query matches, or req.Paths when there is no query.
func (s *Service) moveMatching(ctx context.Context, req moveReq, query string) (in.MoveResult, error) {
	if query == "" {
		return s.move(ctx, req)
	}
	text, byPath, ok := domain.SearchText(query)
	if !ok {
		return in.MoveResult{}, fmt.Errorf("%w: search for something", in.ErrBadQuery)
	}
	files, _, err := s.match(ctx, text, byPath)
	if err != nil {
		return in.MoveResult{}, err
	}
	if len(files) == 0 {
		return in.MoveResult{Jobs: []int64{}, Skipped: []in.Skipped{}}, nil
	}
	req.Paths = make([]string, len(files))
	for i, f := range files {
		req.Paths[i] = f.Path
	}
	return s.move(ctx, req)
}
