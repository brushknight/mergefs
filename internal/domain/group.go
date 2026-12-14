package domain

import "time"

// Group is one move someone asked for: every file it queued. It is what the activity line shows ("38 files to
// safe").
type Group struct {
	ID        int64
	To        Location
	Name      string // the one file or folder asked for; "" when several were
	Path      string // and its path
	Files     int
	Bytes     int64
	CreatedAt int64
}

// GroupStats is a group with where its jobs are.
type GroupStats struct {
	Group
	Queued, Running, Done, Failed, Cancelled int
	DoneBytes                                int64  // sizes of the files done
	FinishedAt                               int64  // the last job's end, once none is open
	Error                                    string // the first failure's reason, and its file
	ErrorPath                                string
}

// Open reports whether a job of the group is still to run or running.
func (g GroupStats) Open() bool { return g.Queued+g.Running > 0 }

// State is the group's as one: queued, running, done, failed, partial (some failed) or cancelled.
func (g GroupStats) State() string {
	switch {
	case g.Running > 0 || (g.Queued > 0 && g.Done+g.Failed+g.Cancelled > 0):
		return "running"
	case g.Queued > 0:
		return "queued"
	case g.Failed > 0 && g.Done+g.Cancelled == 0:
		return "failed"
	case g.Failed > 0:
		return "partial"
	case g.Cancelled > 0:
		return "cancelled"
	}
	return "done"
}

// Rate measures bytes a second over the last RateWindow, from samples of a running total.
type Rate struct {
	samples []rateSample
}

type rateSample struct {
	at   time.Time
	done int64
}

// RateWindow is how far back a speed looks: long enough to smooth a file change, short enough to follow a slower
// drive.
const RateWindow = 10 * time.Second

// Add records the running total at t.
func (r *Rate) Add(t time.Time, done int64) {
	r.samples = append(r.samples, rateSample{t, done})
	cut := 0
	for cut < len(r.samples)-1 && t.Sub(r.samples[cut].at) > RateWindow {
		cut++
	}
	r.samples = r.samples[cut:]
}

// PerSecond is the speed, once the samples span a second at least.
func (r *Rate) PerSecond() (float64, bool) {
	if len(r.samples) < 2 {
		return 0, false
	}
	first, last := r.samples[0], r.samples[len(r.samples)-1]
	dt := last.at.Sub(first.at).Seconds()
	if dt < 1 {
		return 0, false
	}
	return float64(last.done-first.done) / dt, true
}

// SecondsLeft is remaining bytes at a speed, rounded up; unknown without a speed.
func SecondsLeft(remaining int64, perSecond float64) (int64, bool) {
	if perSecond <= 0 {
		return 0, false
	}
	s := float64(remaining) / perSecond
	n := int64(s)
	if float64(n) < s {
		n++
	}
	return n, true
}
