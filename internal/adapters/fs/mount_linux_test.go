//go:build linux

package fs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMountedFromMountInfo(t *testing.T) {
	d := t.TempDir()
	mnt := filepath.Join(d, "my media")
	os.Mkdir(mnt, 0o755)
	info := filepath.Join(d, "mountinfo")
	os.WriteFile(info, []byte("36 35 0:32 / "+filepath.Join(d, `my\040media`)+" ro,relatime shared:1 - fuse.mergerfs mergefs rw\n"), 0o644)
	if m, c := (Mount{Path: mnt, MountInfo: info}).Mounted(); !m || !c {
		t.Fatalf("mounted %v configured %v", m, c)
	}
	if m, c := (Mount{Path: filepath.Join(d, "other"), MountInfo: info}).Mounted(); m || !c {
		t.Fatal("other folder")
	}
	if _, c := (Mount{}).Mounted(); c {
		t.Fatal("not configured")
	}
}
