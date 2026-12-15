package fs

import (
	"context"
	"errors"
	"hash"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zeebo/blake3"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

func branches(t *testing.T) (*Branches, string, string) {
	d := t.TempDir()
	f, s := filepath.Join(d, "fast"), filepath.Join(d, "slow")
	os.MkdirAll(f, 0o755)
	os.MkdirAll(s, 0o755)
	return New(f, s), f, s
}

func TestCopyRefusesToReplace(t *testing.T) {
	b, f, s := branches(t)
	os.MkdirAll(filepath.Join(f, "d"), 0o750)
	os.WriteFile(filepath.Join(f, "d/a"), []byte("new"), 0o644)
	os.MkdirAll(filepath.Join(s, "d"), 0o755)
	os.WriteFile(filepath.Join(s, "d/a"), []byte("old"), 0o644)
	_, err := b.Copy(context.Background(), out.CopyRequest{From: domain.Fast, To: domain.Slow, Path: "d/a", NewHash: blake3hash})
	if !errors.Is(err, iofs.ErrExist) {
		t.Fatalf("%v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(s, "d/a")); string(got) != "old" {
		t.Fatal("replaced")
	}
	if _, err := os.Stat(filepath.Join(s, "d/a"+domain.PartSuffix)); err == nil {
		t.Fatal("part left")
	}
}

func blake3hash() hash.Hash { return blake3.New() }

func TestCopyMakesFoldersLikeTheSource(t *testing.T) {
	b, f, s := branches(t)
	os.MkdirAll(filepath.Join(f, "p/q"), 0o750)
	os.Chmod(filepath.Join(f, "p"), 0o750|os.ModeSetgid)
	os.WriteFile(filepath.Join(f, "p/q/a"), []byte("x"), 0o600)
	res, err := b.Copy(context.Background(), out.CopyRequest{From: domain.Fast, To: domain.Slow, Path: "p/q/a", NewHash: blake3hash})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hash) != 32 {
		t.Fatal("hash")
	}
	fi, _ := os.Stat(filepath.Join(s, "p"))
	if fi.Mode().Perm() != 0o750 || (runtime.GOOS == "linux" && fi.Mode()&os.ModeSetgid == 0) { // macOS ignores setgid on folders
		src, _ := os.Stat(filepath.Join(f, "p"))
		t.Errorf("folder mode %v, source %v", fi.Mode(), src.Mode())
	}
	ai, _ := os.Stat(filepath.Join(s, "p/q/a"))
	if ai.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", ai.Mode())
	}
}

func TestCopyExpectMismatchLeavesNothing(t *testing.T) {
	b, _, s := branches(t)
	os.WriteFile(filepath.Join(s, "a"), []byte("x"), 0o644)
	_, err := b.Copy(context.Background(), out.CopyRequest{From: domain.Slow, To: domain.Fast, Path: "a", NewHash: blake3hash, Expect: []byte("nope")})
	if !errors.Is(err, out.ErrExpectMismatch) {
		t.Fatalf("%v", err)
	}
	entries, _ := os.ReadDir(b.roots[domain.Fast])
	if len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
}

func TestWalkSkipsInternalNames(t *testing.T) {
	b, f, _ := branches(t)
	for _, n := range []string{"a", "d/b", "d/" + domain.PinsFile, domain.FastOnlyMarker, "c" + domain.PartSuffix, ".DS_Store"} {
		os.MkdirAll(filepath.Dir(filepath.Join(f, n)), 0o755)
		os.WriteFile(filepath.Join(f, n), nil, 0o644)
	}
	var seen, parts []string
	err := b.Walk(context.Background(), domain.Fast, "", func(p string, e out.Entry) error {
		seen = append(seen, p)
		return nil
	}, func(p string) { parts = append(parts, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "a" || seen[1] != "d/b" || len(parts) != 1 {
		t.Fatalf("seen %v parts %v", seen, parts)
	}
}

func TestPinsAndFastOnly(t *testing.T) {
	b, _, _ := branches(t)
	if err := b.SetPinned("x/y/a b.mov", true); err != nil {
		t.Fatal(err)
	}
	b.SetPinned("x/y/c.mov", true)
	if p := b.Pins("x/y"); !p["a b.mov"] || !p["c.mov"] {
		t.Fatalf("%v", p)
	}
	b.SetPinned("x/y/c.mov", false)
	b.SetPinned("x/y/a b.mov", false)
	if p := b.Pins("x/y"); len(p) != 0 {
		t.Fatalf("%v", p)
	}
	b.SetFastOnly("x", true)
	if !b.FastOnly("x/y/z.mov") || b.FastOnly("other") {
		t.Fatal("fast only")
	}
	b.SetFastOnly("x", false)
	if b.FastOnly("x/y") {
		t.Fatal("not cleared")
	}
}

// A symlinked folder inside a storage must never lead an operation out of it (the verifier's repro: delete
// link/victim.txt removed a file outside both storages).
func TestNeverThroughALink(t *testing.T) {
	b, f, s := branches(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	os.WriteFile(victim, []byte("not ours"), 0o644)
	os.MkdirAll(filepath.Join(outside, "sub"), 0o755)
	if err := os.Symlink(outside, filepath.Join(f, "link")); err != nil {
		t.Fatal(err)
	}
	os.Symlink(outside, filepath.Join(s, "link"))
	through := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrThroughLink) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err := b.Stat(domain.Fast, "link/victim.txt")
	through("stat", err)
	_, err = b.List(domain.Fast, "link")
	through("list", err)
	through("remove", b.Remove(domain.Fast, "link/victim.txt"))
	through("remove all", b.RemoveAll(domain.Fast, "link/victim.txt"))
	through("remove all sub", b.RemoveAll(domain.Slow, "link/sub"))
	through("rename from", b.Rename(domain.Fast, "link/victim.txt", "x.txt"))
	os.WriteFile(filepath.Join(f, "mine.txt"), []byte("mine"), 0o644)
	through("rename to", b.Rename(domain.Fast, "mine.txt", "link/mine.txt"))
	_, _, err = b.Hash(context.Background(), domain.Fast, "link/victim.txt", blake3hash, nil)
	through("hash", err)
	_, err = b.Copy(context.Background(), out.CopyRequest{From: domain.Fast, To: domain.Slow, Path: "link/victim.txt", NewHash: blake3hash})
	through("copy from", err)
	os.MkdirAll(filepath.Join(f, "a"), 0o755)
	os.WriteFile(filepath.Join(f, "a/x.txt"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(s, "a"))
	_, err = b.Copy(context.Background(), out.CopyRequest{From: domain.Fast, To: domain.Slow, Path: "a/x.txt", NewHash: blake3hash})
	through("copy into", err)
	through("fast only", b.SetFastOnly("link", true))
	through("pin", b.SetPinned("link/victim.txt", true))
	through("remove listed", b.RemoveListed(domain.Fast, "link", []string{"link/victim.txt"}))
	if b.FastOnly("link/victim.txt") || b.Pins("link") != nil {
		t.Fatal("read through the link")
	}
	if _, err := os.Stat(filepath.Join(outside, "a")); err == nil {
		t.Fatal("wrote through the link")
	}

	// a symlinked file is read as itself, never as what it points to
	os.Symlink(victim, filepath.Join(f, "file-link"))
	if _, _, err := b.Hash(context.Background(), domain.Fast, "file-link", blake3hash, nil); err == nil {
		t.Fatal("hashed what the link points to")
	}
	if _, err := b.Copy(context.Background(), out.CopyRequest{From: domain.Fast, To: domain.Slow, Path: "file-link", NewHash: blake3hash}); err == nil {
		t.Fatal("copied what the link points to")
	}

	// deleting the link itself removes the link, never what it points to
	if err := b.RemoveAll(domain.Fast, "link"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f, "link")); err == nil {
		t.Fatal("link still there")
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "not ours" {
		t.Fatalf("outside file touched: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(outside, "sub")); err != nil {
		t.Fatal("outside folder touched")
	}
}

// RemoveListed removes the listed files, the service's own files and the folders left empty: nothing else.
func TestRemoveListed(t *testing.T) {
	b, f, _ := branches(t)
	for _, p := range []string{"d/a.mov", "d/sub/b.mov", "d/new.mov", "d/sub/deeper/c.mov", "dd/a.mov"} {
		os.MkdirAll(filepath.Dir(filepath.Join(f, p)), 0o755)
		os.WriteFile(filepath.Join(f, p), []byte(p), 0o644)
	}
	os.MkdirAll(filepath.Join(f, "d/empty/inner"), 0o755)
	if err := b.SetPinned("d/a.mov", true); err != nil {
		t.Fatal(err)
	}
	if err := b.SetFastOnly("d/sub", true); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveListed(domain.Fast, "d", []string{"d/a.mov", "d/sub/b.mov", "d/sub/deeper/c.mov"}); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveListed(domain.Fast, "d", []string{"dd/a.mov"}); err == nil {
		t.Fatal("a file outside the folder was accepted")
	}
	left := []string{}
	filepath.WalkDir(f, func(p string, de iofs.DirEntry, err error) error {
		if rel, _ := filepath.Rel(f, p); rel != "." {
			left = append(left, filepath.ToSlash(rel))
		}
		return nil
	})
	want := "d d/new.mov dd dd/a.mov"
	if got := strings.Join(left, " "); got != want {
		t.Fatalf("left %q, want %q", got, want)
	}
	// with nothing unlisted, the folder goes too
	if err := b.RemoveListed(domain.Fast, "d", []string{"d/new.mov"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f, "d")); err == nil {
		t.Fatal("d still there")
	}
}
