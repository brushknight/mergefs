// Package fs is the branches adapter: file access to the fast and slow branches on local disks.
package fs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// Branches implements out.Branches over two folders.
type Branches struct {
	roots map[domain.Location]string
	// Limit caps the copier's reads in bytes per second (0: no cap).
	Limit int64
	// BufSize is the copy buffer (4 MiB).
	BufSize int
}

var _ out.Branches = (*Branches)(nil)

// New returns the branches at fast and slow.
func New(fast, slow string) *Branches {
	return &Branches{roots: map[domain.Location]string{domain.Fast: fast, domain.Slow: slow}, BufSize: 4 << 20}
}

func (b *Branches) abs(loc domain.Location, p string) string {
	if p == "" {
		return b.roots[loc]
	}
	return filepath.Join(b.roots[loc], filepath.FromSlash(p))
}

func other(loc domain.Location) domain.Location {
	if loc == domain.Fast {
		return domain.Slow
	}
	return domain.Fast
}

func entryOf(name string, fi iofs.FileInfo) out.Entry {
	e := out.Entry{Name: name, Size: fi.Size(), MtimeNs: fi.ModTime().UnixNano()}
	switch m := fi.Mode(); {
	case m.IsRegular():
		e.Kind = out.KindFile
	case m.IsDir():
		e.Kind, e.Size = out.KindDir, 0
	case m&iofs.ModeSymlink != 0:
		e.Kind = out.KindSymlink
	default:
		e.Kind = out.KindOther
	}
	return e
}

// Stat describes path without following a symlink.
func (b *Branches) Stat(loc domain.Location, p string) (out.Entry, error) {
	fi, err := os.Lstat(b.abs(loc, p))
	if err != nil {
		return out.Entry{}, err
	}
	return entryOf(domain.Base(p), fi), nil
}

// List lists a folder (internal names included; the caller filters).
func (b *Branches) List(loc domain.Location, dir string) ([]out.Entry, error) {
	des, err := os.ReadDir(b.abs(loc, dir))
	if err != nil {
		return nil, err
	}
	es := make([]out.Entry, 0, len(des))
	for _, de := range des {
		fi, err := de.Info()
		if err != nil {
			continue // gone meanwhile
		}
		es = append(es, entryOf(de.Name(), fi))
	}
	return es, nil
}

// Walk visits every regular file and symlink under dir (or dir itself when it is a file).
func (b *Branches) Walk(ctx context.Context, loc domain.Location, dir string, fn func(string, out.Entry) error, parts func(string)) error {
	root := b.roots[loc]
	return filepath.WalkDir(b.abs(loc, dir), func(abs string, de iofs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, iofs.ErrNotExist) && abs != b.abs(loc, dir) {
				return nil // gone meanwhile
			}
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if de.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, abs)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		name := de.Name()
		if strings.HasSuffix(name, domain.PartSuffix) {
			if parts != nil {
				parts(rel)
			}
			return nil
		}
		if domain.Internal(name) {
			return nil
		}
		fi, ierr := de.Info()
		if ierr != nil {
			return nil
		}
		return fn(rel, entryOf(name, fi))
	})
}

// RemovePart removes a leftover part file, and only a part file.
func (b *Branches) RemovePart(loc domain.Location, p string) error {
	if !strings.HasSuffix(p, domain.PartSuffix) {
		return fmt.Errorf("not a part file: %s", p)
	}
	return os.Remove(b.abs(loc, p))
}

// Space is statfs of the branch root.
func (b *Branches) Space(loc domain.Location) (domain.Space, error) {
	return statfs(b.roots[loc])
}

// mkdirLike makes the folders of dir that are missing on loc, each with the mode, owner and mtime of the same
// folder on the other branch when it has it.
func (b *Branches) mkdirLike(loc domain.Location, dir string) error {
	if dir == "" {
		return nil
	}
	if fi, err := os.Stat(b.abs(loc, dir)); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("%s is not a folder on %s", dir, loc)
		}
		return nil
	}
	if err := b.mkdirLike(loc, domain.Parent(dir)); err != nil {
		return err
	}
	dst := b.abs(loc, dir)
	mode := os.FileMode(0o755)
	src, serr := os.Stat(b.abs(other(loc), dir))
	if serr == nil {
		mode = src.Mode().Perm() | (src.Mode() & (os.ModeSetgid | os.ModeSetuid | os.ModeSticky))
	}
	if err := os.Mkdir(dst, mode); err != nil && !errors.Is(err, iofs.ErrExist) {
		return err
	}
	if serr == nil {
		_ = os.Chmod(dst, mode) // umask
		chownLike(dst, src)
		_ = os.Chtimes(dst, src.ModTime(), src.ModTime())
	}
	return nil
}

func chownLike(p string, src iofs.FileInfo) {
	if st, ok := src.Sys().(*syscall.Stat_t); ok {
		_ = os.Lchown(p, int(st.Uid), int(st.Gid)) // EPERM when not root: the service's own owner then
	}
}

// limiter caps the bytes read per second.
type limiter struct {
	rate  int64
	start time.Time
	n     int64
}

func (l *limiter) wait(ctx context.Context, n int) error {
	if l.rate <= 0 {
		return nil
	}
	if l.start.IsZero() {
		l.start = time.Now()
	}
	l.n += int64(n)
	ahead := time.Duration(float64(l.n)/float64(l.rate)*float64(time.Second)) - time.Since(l.start)
	if ahead <= 0 {
		return nil
	}
	t := time.NewTimer(ahead)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// readAll reads r to the end through w, hashing it, honouring ctx and the limit, reporting bytes read.
func (b *Branches) pump(ctx context.Context, r io.Reader, w io.Writer, h hash.Hash, progress func(int64)) (int64, error) {
	buf := make([]byte, b.BufSize)
	lim := &limiter{rate: b.Limit}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, rerr := r.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if w != nil {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return total, werr
				}
			}
			total += int64(n)
			if progress != nil {
				progress(total)
			}
			if err := lim.wait(ctx, n); err != nil {
				return total, err
			}
		}
		if rerr == io.EOF {
			return total, nil
		}
		if rerr != nil {
			return total, rerr
		}
	}
}

func statOf(fi iofs.FileInfo) domain.Stat {
	return domain.Stat{Size: fi.Size(), MtimeNs: fi.ModTime().UnixNano()}
}

// Hash reads a file whole and returns its hash and the stat it had. A file that changes while it is read is an
// error (out.ErrSourceChanged).
func (b *Branches) Hash(ctx context.Context, loc domain.Location, p string, newHash func() hash.Hash, progress func(int64)) ([]byte, domain.Stat, error) {
	done := lowPriority()
	defer done()
	f, err := os.Open(b.abs(loc, p))
	if err != nil {
		return nil, domain.Stat{}, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return nil, domain.Stat{}, err
	}
	if !before.Mode().IsRegular() {
		return nil, domain.Stat{}, fmt.Errorf("not a regular file: %s", p)
	}
	h := newHash()
	if _, err := b.pump(ctx, f, nil, h, progress); err != nil {
		return nil, domain.Stat{}, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, domain.Stat{}, err
	}
	if statOf(after) != statOf(before) {
		return nil, domain.Stat{}, out.ErrSourceChanged
	}
	dropCache(f)
	return h.Sum(nil), statOf(before), nil
}

// Copy copies one file between the branches. See out.Branches.
func (b *Branches) Copy(ctx context.Context, req out.CopyRequest) (res out.CopyResult, err error) {
	done := lowPriority()
	defer done()
	srcPath, dstPath := b.abs(req.From, req.Path), b.abs(req.To, req.Path)
	src, err := os.Open(srcPath)
	if err != nil {
		return res, err
	}
	defer src.Close()
	before, err := src.Stat()
	if err != nil {
		return res, err
	}
	if !before.Mode().IsRegular() {
		return res, fmt.Errorf("not a regular file: %s", req.Path)
	}
	if !req.Replace {
		if _, err := os.Lstat(dstPath); err == nil {
			return res, fmt.Errorf("%w: %s on %s", out.ErrExists, req.Path, req.To)
		}
	}
	if err := b.mkdirLike(req.To, domain.Parent(req.Path)); err != nil {
		return res, err
	}
	part := dstPath + domain.PartSuffix
	dst, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return res, err
	}
	keep := false
	defer func() {
		if !keep {
			dst.Close()
			os.Remove(part)
		}
	}()

	var read int64
	prog := func(n int64) {
		read = n
		if req.Progress != nil {
			req.Progress(n)
		}
	}
	h := req.NewHash()
	if _, err := b.pump(ctx, src, dst, h, prog); err != nil {
		return res, err
	}
	sum := h.Sum(nil)
	after, err := src.Stat()
	if err != nil {
		return res, err
	}
	if statOf(after) != statOf(before) {
		return res, out.ErrSourceChanged
	}
	if req.Expect != nil && !bytes.Equal(sum, req.Expect) {
		return res, fmt.Errorf("%w: %s on %s", out.ErrExpectMismatch, req.Path, req.From)
	}
	if err := dst.Chmod(before.Mode().Perm()); err != nil {
		return res, err
	}
	if st, ok := before.Sys().(*syscall.Stat_t); ok {
		_ = dst.Chown(int(st.Uid), int(st.Gid))
	}
	if err := dst.Sync(); err != nil {
		return res, err
	}
	if err := dst.Close(); err != nil {
		return res, err
	}
	if err := os.Chtimes(part, before.ModTime(), before.ModTime()); err != nil {
		return res, err
	}

	// Read the copy back from the disk (its pages dropped from the cache first) and compare.
	back, err := os.Open(part)
	if err != nil {
		return res, err
	}
	dropCache(back)
	h2 := req.NewHash()
	_, err = b.pump(ctx, back, nil, h2, func(n int64) {
		if req.Progress != nil {
			req.Progress(read + n)
		}
	})
	back.Close()
	if err != nil {
		return res, err
	}
	if !bytes.Equal(sum, h2.Sum(nil)) {
		return res, fmt.Errorf("%w: %s on %s", out.ErrCopyMismatch, req.Path, req.To)
	}
	if req.Replace {
		err = os.Rename(part, dstPath)
	} else {
		err = renameNoReplace(part, dstPath)
	}
	if err != nil {
		if errors.Is(err, iofs.ErrExist) {
			return res, fmt.Errorf("%w: %s on %s", out.ErrExists, req.Path, req.To)
		}
		return res, err
	}
	keep = true
	if err := syncDir(filepath.Dir(dstPath)); err != nil {
		return res, err
	}
	dropCache(src)
	return out.CopyResult{Hash: sum, Stat: statOf(before)}, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Remove removes one file, then the folders it leaves empty on loc while the other branch still has them (so the
// merged folder looks the same).
func (b *Branches) Remove(loc domain.Location, p string) error {
	if err := os.Remove(b.abs(loc, p)); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(b.abs(loc, p))); err != nil {
		return err
	}
	for d := domain.Parent(p); d != ""; d = domain.Parent(d) {
		if _, err := os.Stat(b.abs(other(loc), d)); err != nil {
			return nil
		}
		if os.Remove(b.abs(loc, d)) != nil { // not empty (or a marker inside): stop
			return nil
		}
	}
	return nil
}

// RemoveAll removes a file or a folder and everything in it.
func (b *Branches) RemoveAll(loc domain.Location, p string) error {
	if p == "" {
		return fmt.Errorf("refusing to remove a branch root")
	}
	return os.RemoveAll(b.abs(loc, p))
}

// Rename renames within one branch, never over anything, making missing folders. Folders the rename leaves empty
// and that the other branch does not have go too (the merged folder then no longer shows the old name).
func (b *Branches) Rename(loc domain.Location, from, to string) error {
	if err := b.mkdirLike(loc, domain.Parent(to)); err != nil {
		return err
	}
	if err := renameNoReplace(b.abs(loc, from), b.abs(loc, to)); err != nil {
		return err
	}
	_ = syncDir(filepath.Dir(b.abs(loc, to)))
	_ = syncDir(filepath.Dir(b.abs(loc, from)))
	for d := domain.Parent(from); d != ""; d = domain.Parent(d) {
		if _, err := os.Stat(b.abs(other(loc), d)); err == nil {
			return nil
		}
		if os.Remove(b.abs(loc, d)) != nil {
			return nil
		}
	}
	return nil
}

// FastOnly reports whether path or a folder above it carries the fast-only marker on fast.
func (b *Branches) FastOnly(p string) bool {
	for d := p; ; d = domain.Parent(d) {
		if _, err := os.Stat(filepath.Join(b.abs(domain.Fast, d), domain.FastOnlyMarker)); err == nil {
			return true
		}
		if d == "" {
			return false
		}
	}
}

// SetFastOnly writes or removes the marker in dir on fast (making dir on fast when needed).
func (b *Branches) SetFastOnly(dir string, on bool) error {
	m := filepath.Join(b.abs(domain.Fast, dir), domain.FastOnlyMarker)
	if !on {
		if err := os.Remove(m); err != nil && !errors.Is(err, iofs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := b.mkdirLike(domain.Fast, dir); err != nil {
		return err
	}
	return os.WriteFile(m, []byte("Nothing in this folder is copied to slow or moved there. Remove this file to undo.\n"), 0o644)
}

// Pins reads dir's pins file on fast.
func (b *Branches) Pins(dir string) map[string]bool {
	f, err := os.Open(filepath.Join(b.abs(domain.Fast, dir), domain.PinsFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	m := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if n := sc.Text(); n != "" {
			m[n] = true
		}
	}
	return m
}

// SetPinned adds or removes a file's name in its folder's pins file (written whole, then renamed into place).
func (b *Branches) SetPinned(p string, on bool) error {
	dir, name := domain.Parent(p), domain.Base(p)
	pins := b.Pins(dir)
	if pins == nil {
		pins = map[string]bool{}
	}
	if pins[name] == on {
		return nil
	}
	if on {
		pins[name] = true
	} else {
		delete(pins, name)
	}
	file := filepath.Join(b.abs(domain.Fast, dir), domain.PinsFile)
	if len(pins) == 0 {
		return os.Remove(file)
	}
	if err := b.mkdirLike(domain.Fast, dir); err != nil {
		return err
	}
	names := make([]string, 0, len(pins))
	for n := range pins {
		names = append(names, n)
	}
	sort.Strings(names)
	tmp := file + domain.PartSuffix
	if err := os.WriteFile(tmp, []byte(strings.Join(names, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
