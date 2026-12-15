package domain

import (
	"bytes"
	"errors"
	"fmt"
	"time"
)

// Refusals. Each is a rule, not a failure: the file is left as it was.
var (
	ErrPinned          = errors.New("pinned: kept on fast")
	ErrFastOnly        = errors.New("in a fast-only folder")
	ErrChangedRecently = errors.New("changed recently")
	ErrNotOnFast       = errors.New("not on fast")
	ErrNotOnSlow       = errors.New("not on slow")
	ErrNoSafeCopy      = errors.New("no current verified slow copy")
	ErrFastChanged     = errors.New("the fast copy changed")
	ErrHashMismatch    = errors.New("hash mismatch")
	ErrNoRoom          = errors.New("not enough free space on fast")
	ErrSlowExists      = errors.New("a different file is already at this path on slow")
	// ErrThroughLink: a folder on the way to the path is a symlink; following it could leave the storage.
	ErrThroughLink = errors.New("the path goes through a symlinked folder")
)

// CheckToSlow is the check made when a move to slow is asked for. force lets a file that changed recently through;
// nothing lets a pinned file or a file in a fast-only folder through.
func CheckToSlow(f File, fastOnly bool, now time.Time, recent time.Duration, force bool) error {
	switch {
	case !f.OnFast:
		return ErrNotOnFast
	case f.Pinned:
		return ErrPinned
	case fastOnly:
		return ErrFastOnly
	case !force && ChangedRecently(f.MtimeNs, now, recent):
		return ErrChangedRecently
	}
	return nil
}

// ChangedRecently reports whether a file modified at mtimeNs counts as being worked on.
func ChangedRecently(mtimeNs int64, now time.Time, recent time.Duration) bool {
	return now.Sub(time.Unix(0, mtimeNs)) < recent
}

// Settled reports whether a new or changed file has stopped changing long enough to be copied.
func Settled(mtimeNs int64, now time.Time, settle time.Duration) bool {
	return now.Sub(time.Unix(0, mtimeNs)) >= settle
}

// NeedsProtect reports whether the file needs a (new) slow copy now.
func NeedsProtect(f File, fastOnly bool, now time.Time, settle time.Duration) bool {
	if !f.OnFast || fastOnly {
		return false
	}
	if f.OnSlow && !f.SlowStale {
		return false
	}
	return Settled(f.MtimeNs, now, settle)
}

// CanReplaceSlow reports whether a protect may write over what is at the file's path on slow: only a slow copy the
// index knows is an older version of this file. Anything else on slow is never overwritten.
func CanReplaceSlow(f File, slowExists bool) bool {
	return !slowExists || (f.OnSlow && f.SlowStale)
}

// CanDropFast is the last check before the fast copy is removed, made right before the unlink: the slow copy is
// current and verified, the fast copy is still the one the record describes, and both read back as the recorded
// hash.
func CanDropFast(f File, fast Stat, fastHash, slowHash []byte) error {
	switch {
	case !f.OnFast:
		return ErrNotOnFast
	case !f.Safe():
		return ErrNoSafeCopy
	case !f.Matches(fast):
		return ErrFastChanged
	case !bytes.Equal(slowHash, f.Blake3):
		return fmt.Errorf("%w: the slow copy differs from its recorded hash", ErrHashMismatch)
	case !bytes.Equal(fastHash, f.Blake3):
		return fmt.Errorf("%w: the fast copy differs from the slow copy", ErrHashMismatch)
	}
	return nil
}

// Margin is the free space a move to fast must leave on fast, so the editor never runs into a full drive: the
// smaller of a share of the drive and a fixed size.
type Margin struct {
	Percent float64 // of the drive's total size, 0 to 100
	Bytes   int64
}

// For is the margin on a drive of total bytes.
func (m Margin) For(total int64) int64 {
	pct := int64(float64(total) * m.Percent / 100)
	if m.Percent <= 0 {
		return m.Bytes
	}
	if m.Bytes > 0 && m.Bytes < pct {
		return m.Bytes
	}
	return pct
}

// CheckRoom refuses a move of need bytes to fast that would leave less than the margin free.
func CheckRoom(need, free, total int64, m Margin) error {
	if free-need < m.For(total) {
		return fmt.Errorf("%w: needs %s, %s free, keeps %s free", ErrNoRoom, gb(need), gb(free), gb(m.For(total)))
	}
	return nil
}

func gb(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }
