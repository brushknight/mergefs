package domain

// JobKind is what a job does.
type JobKind string

const (
	JobProtect JobKind = "protect" // make or refresh the slow copy of a file on fast
	JobVerify  JobKind = "verify"  // hash a slow copy the index has no hash for (a rebuilt index)
	JobToFast  JobKind = "to_fast" // copy a stored file back to fast
	JobToSlow  JobKind = "to_slow" // make sure the slow copy is current and verified, then drop the fast copy
)

// Valid reports whether k is a known kind.
func (k JobKind) Valid() bool {
	return k == JobProtect || k == JobVerify || k == JobToFast || k == JobToSlow
}

// Priority orders the queue: moves people asked for run before background protect and verify jobs.
func (k JobKind) Priority() int {
	if k == JobToFast || k == JobToSlow {
		return 0
	}
	return 1
}

// JobState is where a job is.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobDone      JobState = "done"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
)

// Open reports whether the job is still to run or running.
func (s JobState) Open() bool { return s == JobQueued || s == JobRunning }

// Job is one file's move, protect or verify.
type Job struct {
	ID         int64
	Kind       JobKind
	Path       string
	State      JobState
	Force      bool   // to_slow: also when the file changed recently
	From       string // verify after a rename through the merged folder: where the slow copy was; a mismatch moves it back
	Group      int64  // the move it belongs to; 0 for background jobs
	Size       int64  // the file's size when queued (a group's progress)
	BytesDone  int64
	BytesTotal int64
	Error      string // why it failed, or a note on a job that finished without doing anything
	CreatedAt  int64  // unix seconds
	StartedAt  int64
	FinishedAt int64
}
