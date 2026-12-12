package fs

import (
	"context"
	"errors"
	"hash"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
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
