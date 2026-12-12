//go:build darwin

package fs

import (
	"os"

	"golang.org/x/sys/unix"

	"github.com/brushknight/mergefs/internal/domain"
)

// renameNoReplace renames without replacing the target (renamex_np RENAME_EXCL). macOS is for development only:
// the service runs on Linux.
func renameNoReplace(from, to string) error {
	if err := unix.RenamexNp(from, to, unix.RENAME_EXCL); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

func dropCache(*os.File) {}

func lowPriority() func() { return func() {} }

func statfs(p string) (domain.Space, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(p, &st); err != nil {
		return domain.Space{}, err
	}
	bs := int64(st.Bsize)
	total := int64(st.Blocks) * bs
	return domain.Space{Total: total, Used: total - int64(st.Bfree)*bs, Free: int64(st.Bavail) * bs}, nil
}
