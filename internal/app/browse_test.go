package app_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/app"
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	movetofast "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	movetoslow "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
)

// A long folder comes in pages: folders first, then files, by name; total counts every child.
func TestTreePages(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 25; i++ {
		e.write(domain.Fast, fmt.Sprintf("big/c%03d.mov", i), "x", time.Hour)
	}
	e.write(domain.Fast, "big/sub/a.mov", "x", time.Hour)
	e.scan()

	p1, err := e.svc.TreePage(e.ctx, "big", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if p1.Total != 26 || p1.Offset != 0 || p1.Limit != 10 || len(p1.Entries) != 10 {
		t.Fatalf("page 1: total %d offset %d limit %d entries %d", p1.Total, p1.Offset, p1.Limit, len(p1.Entries))
	}
	if p1.Entries[0].Name != "sub" || p1.Entries[1].Name != "c000.mov" {
		t.Fatalf("order: %s, %s", p1.Entries[0].Name, p1.Entries[1].Name)
	}
	last, err := e.svc.TreePage(e.ctx, "big", 20, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Entries) != 6 || last.Entries[5].Name != "c024.mov" {
		t.Fatalf("last page: %d entries", len(last.Entries))
	}
	past, _ := e.svc.TreePage(e.ctx, "big", 100, 10)
	if len(past.Entries) != 0 || past.Total != 26 {
		t.Fatalf("past the end: %+v", past)
	}
	// no limit: the default page
	all, _ := e.svc.TreePage(e.ctx, "big", 0, 0)
	if all.Limit != app.DefaultTreeLimit || len(all.Entries) != 26 {
		t.Fatalf("default: limit %d, %d entries", all.Limit, len(all.Entries))
	}
	if _, err := e.svc.TreePage(e.ctx, "big", -1, 10); err == nil {
		t.Fatal("a negative offset is refused")
	}
}

// Search matches names (files and folders), case blind; with a slash in it, whole paths. Paged, with a total.
func TestSearch(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "2026-12-04_shoot/A/C0001.MP4", "a", time.Hour)
	e.write(domain.Fast, "2026-12-04_shoot/A/C0002.MP4", "b", time.Hour)
	e.write(domain.Fast, "2026-11-20_travel/c0003.mp4", "c", time.Hour)
	e.write(domain.Fast, "2026-11-20_travel/notes.txt", "d", time.Hour)
	e.write(domain.Fast, "renders/shoot-cut.mov", "e", time.Hour)
	e.scan()

	r, err := e.svc.Search(e.ctx, "c000", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Total != 3 || len(r.Items) != 3 || r.Files != 3 || r.InFolders != 2 {
		t.Fatalf("c000: %+v", r)
	}
	if r.Items[0].Path != "2026-11-20_travel/c0003.mp4" || r.Items[0].Folder != "2026-11-20_travel" || r.Items[0].Kind != "file" {
		t.Fatalf("first item %+v", r.Items[0])
	}
	// folders first, and a folder is found by its own name
	r, _ = e.svc.Search(e.ctx, "SHOOT", 0, 0)
	if r.Total != 2 || r.Items[0].Kind != "folder" || r.Items[0].Path != "2026-12-04_shoot" || r.Items[1].Path != "renders/shoot-cut.mov" {
		t.Fatalf("shoot: %+v", r.Items)
	}
	if r.Items[0].Counts == nil || r.Items[0].Counts.Files != 2 {
		t.Fatalf("folder counts %+v", r.Items[0].Counts)
	}
	// a slash: whole paths
	r, _ = e.svc.Search(e.ctx, "shoot/a/", 0, 0)
	if r.Total != 2 || r.Items[0].Name != "C0001.MP4" {
		t.Fatalf("path search: %+v", r.Items)
	}
	// pages
	r, _ = e.svc.Search(e.ctx, "c000", 1, 1)
	if r.Total != 3 || len(r.Items) != 1 || r.Items[0].Path != "2026-12-04_shoot/A/C0001.MP4" {
		t.Fatalf("page: %+v", r)
	}
	// LIKE's own characters match only themselves
	r, _ = e.svc.Search(e.ctx, "%", 0, 0)
	if r.Total != 0 {
		t.Fatalf("%%: %+v", r.Items)
	}
	r, _ = e.svc.Search(e.ctx, "_", 0, 0)
	if r.Total != 2 { // only the two dated folders have an underscore in their names
		t.Fatalf("_: %+v", r.Items)
	}
	if _, err := e.svc.Search(e.ctx, "  ", 0, 0); err == nil {
		t.Fatal("an empty search is refused")
	}
	// a file only in safe storage is found too, with where it is
	e.protected("old/clip.mov", "zz")
	if _, err := e.svc.Move(e.ctx, app.MoveRequest{Paths: []string{"old/clip.mov"}, To: domain.Slow, Force: true}); err != nil {
		t.Fatal(err)
	}
	e.svc.Drain(e.ctx)
	r, _ = e.svc.Search(e.ctx, "clip.mov", 0, 0)
	if r.Total != 1 || r.Items[0].OnFast || !r.Items[0].OnSlow || r.Items[0].State != domain.StateStored {
		t.Fatalf("stored: %+v", r.Items)
	}
}

// Totals: every indexed file and the folders that hold them.
func TestTotals(t *testing.T) {
	e := newEnv(t)
	e.write(domain.Fast, "a/b/c/one.mov", "1", time.Hour)
	e.write(domain.Fast, "a/b/two.mov", "22", time.Hour)
	e.write(domain.Fast, "x/three.mov", "333", time.Hour)
	e.write(domain.Fast, "top.mov", "4444", time.Hour)
	e.scan()
	tot, err := e.svc.Totals(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tot.Files != 4 || tot.Folders != 4 || tot.Bytes != 10 || tot.OnFast != 4 {
		t.Fatalf("%+v", tot)
	}
}

// "All to safe" on a search sends the search, not every path: the server moves the files the search matches.
func TestMoveBySearch(t *testing.T) {
	e := newEnv(t)
	e.protected("a/C0001.mov", "1")
	e.protected("b/C0002.mov", "22")
	e.protected("c/other.mov", "333")
	uc := e.svc.UseCases()
	if _, err := uc.MoveToSlow.Handle(e.ctx, movetoslow.Command{Paths: []string{"a"}, Query: "c00"}); !errors.Is(err, in.ErrBadPath) {
		t.Fatalf("paths and query both: %v", err)
	}
	if _, err := uc.MoveToSlow.Handle(e.ctx, movetoslow.Command{}); !errors.Is(err, in.ErrBadPath) {
		t.Fatalf("neither: %v", err)
	}
	res, err := uc.MoveToSlow.Handle(e.ctx, movetoslow.Command{Query: "C00", Force: true})
	if err != nil || len(res.Jobs) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	e.svc.Drain(e.ctx)
	if e.has(domain.Fast, "a/C0001.mov") || e.has(domain.Fast, "b/C0002.mov") || !e.has(domain.Fast, "c/other.mov") {
		t.Fatal("moved the wrong files")
	}
	res, err = uc.MoveToFast.Handle(e.ctx, movetofast.Command{Query: "b/"})
	if err != nil || len(res.Jobs) != 1 {
		t.Fatalf("by path %v %+v", err, res)
	}
	e.svc.Drain(e.ctx)
	if !e.has(domain.Fast, "b/C0002.mov") || e.has(domain.Fast, "a/C0001.mov") {
		t.Fatal("by path moved the wrong files")
	}
	if res, err := uc.MoveToFast.Handle(e.ctx, movetofast.Command{Query: "nothing-like-this"}); err != nil || len(res.Jobs) != 0 {
		t.Fatalf("no match %v %+v", err, res)
	}
}
