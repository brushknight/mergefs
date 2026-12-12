// Package domain holds the rules of fast and slow storage. It imports nothing outside the standard library.
package domain

// Location is one of the two branches.
type Location string

const (
	Fast Location = "fast" // NVMe: working copies and new files
	Slow Location = "slow" // HDD: a verified copy of every file
)

// Valid reports whether l names a branch.
func (l Location) Valid() bool { return l == Fast || l == Slow }

// File is one file of the merged folder as the index knows it. The files on disk are the truth; this is an index of
// them plus the hash of the slow copy.
type File struct {
	Path    string // relative to the branch root, slash separated, never "" or starting with "/"
	Size    int64  // of the copy the record describes: the fast copy when there is one, else the slow copy
	MtimeNs int64  // the same copy's modification time

	// Blake3 is the hash of the slow copy, set when that copy was written and read back, or hashed by a verify.
	// Nil while the slow copy was never hashed (a rebuilt index).
	Blake3 []byte

	OnFast bool
	OnSlow bool

	// SlowStale: the fast copy changed after the slow copy was made, so the slow copy is an older version. It is
	// replaced by the next protect, and the fast copy is never dropped while it is set.
	SlowStale bool

	SlowVerifiedAt int64 // unix seconds of the last full read of the slow copy that matched Blake3; 0 never
	Pinned         bool  // keep on fast ("Keep ready"): never moved to slow
	UpdatedAt      int64 // unix seconds
}

// Stat is what a branch says about one file: enough to tell whether it changed.
type Stat struct {
	Size    int64
	MtimeNs int64
}

// Matches reports whether s is the copy the record describes.
func (f File) Matches(s Stat) bool { return f.Size == s.Size && f.MtimeNs == s.MtimeNs }

// State is how a file shows in the UI.
type State string

const (
	StateNew        State = "new"        // on fast only, no slow copy yet
	StateReady      State = "ready"      // on both, the slow copy current and verified
	StateChanged    State = "changed"    // on both, but the fast copy changed since: the slow copy is older
	StateUnverified State = "unverified" // a slow copy that was never hashed (the index was rebuilt)
	StateStored     State = "stored"     // on slow only
	StateMissing    State = "missing"    // on neither (a record about to go)
)

// State derives the file's state from its flags.
func (f File) State() State {
	switch {
	case f.OnFast && !f.OnSlow:
		return StateNew
	case f.OnSlow && f.Blake3 == nil:
		return StateUnverified
	case f.OnFast && f.OnSlow && f.SlowStale:
		return StateChanged
	case f.OnFast && f.OnSlow:
		return StateReady
	case f.OnSlow:
		return StateStored
	default:
		return StateMissing
	}
}

// Safe reports whether the file has a current, verified slow copy.
func (f File) Safe() bool { return f.OnSlow && !f.SlowStale && f.Blake3 != nil }
