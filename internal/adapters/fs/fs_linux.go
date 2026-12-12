//go:build linux

package fs

import (
	"os"
	"runtime"

	"golang.org/x/sys/unix"

	"github.com/brushknight/mergefs/internal/domain"
)

// renameNoReplace renames without ever replacing the target (renameat2 RENAME_NOREPLACE): EEXIST when taken.
func renameNoReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if err == unix.EINVAL || err == unix.ENOSYS {
		// a filesystem without RENAME_NOREPLACE: link + unlink is just as safe (fails when taken)
		if err := os.Link(from, to); err != nil {
			return err
		}
		return os.Remove(from)
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

// dropCache asks the kernel to forget the file's cached pages, so a read back comes from the disk and a big copy
// does not push the editor's files out of the cache.
func dropCache(f *os.File) {
	_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
}

const (
	ioprioWhoProcess = 1
	ioprioClassIdle  = 3
	ioprioClassShift = 13
)

// lowPriority gives the calling thread the idle IO class (it only gets the disk when nobody else wants it), and
// returns the function that gives it back.
func lowPriority() func() {
	runtime.LockOSThread()
	tid := unix.Gettid()
	old, _, e := unix.Syscall(unix.SYS_IOPRIO_GET, ioprioWhoProcess, uintptr(tid), 0)
	if e != 0 {
		runtime.UnlockOSThread()
		return func() {}
	}
	_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, uintptr(tid), ioprioClassIdle<<ioprioClassShift)
	return func() {
		_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, uintptr(tid), old)
		runtime.UnlockOSThread()
	}
}

func statfs(p string) (domain.Space, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(p, &st); err != nil {
		return domain.Space{}, err
	}
	bs := int64(st.Bsize)
	total := int64(st.Blocks) * bs
	return domain.Space{Total: total, Used: total - int64(st.Bfree)*bs, Free: int64(st.Bavail) * bs}, nil
}
