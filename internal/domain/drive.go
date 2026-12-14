package domain

// Space is a branch's capacity in bytes.
type Space struct {
	Total int64
	Used  int64
	Free  int64 // available to the service (statfs's Bavail)
}

// Counts sums up the files under a folder, for its pills ("fast 3/12").
type Counts struct {
	Files     int64
	OnFast    int64
	OnSlow    int64 // with a current slow copy (safe)
	Bytes     int64
	FastBytes int64
	SlowBytes int64 // with a current slow copy
	Pinned    int64
}

// Event is what the service tells listeners (the UI's live updates).
type Event struct {
	Type string // "job", "file", "drives", "scan"
	Job  *Job
	Path string
}
