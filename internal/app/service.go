// Package app holds the use cases. It sees the outside world only through the ports.
package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	"github.com/brushknight/mergefs/internal/ports/out"
)

// Config tunes the service. Zero values take the defaults.
type Config struct {
	Settle       time.Duration // a new or changed file is copied once it has not changed for this long (60 s)
	Recent       time.Duration // "to slow" refuses files changed this recently unless forced (10 min)
	ScanEvery    time.Duration // full scan of both branches (10 min)
	RenameWindow time.Duration // a fast copy that vanished is matched to a new name for this long (10 min)
	KeepJobs     time.Duration // finished jobs are kept this long (7 days)
	Margin       domain.Margin // free space a move to fast leaves (the binary's default: 5 % or 50 GB, the smaller)
	FastPath     string        // the storage folders and the merged folder as the server names them (shown only)
	SlowPath     string
	MediaPath    string
	Version      string
}

func (c *Config) defaults() {
	if c.Settle <= 0 {
		c.Settle = 60 * time.Second
	}
	if c.Recent <= 0 {
		c.Recent = 10 * time.Minute
	}
	if c.ScanEvery <= 0 {
		c.ScanEvery = 10 * time.Minute
	}
	if c.RenameWindow <= 0 {
		c.RenameWindow = 10 * time.Minute
	}
	if c.KeepJobs <= 0 {
		c.KeepJobs = 7 * 24 * time.Hour
	}
}

// Ports are what the service runs on.
type Ports struct {
	Store    out.FileStore
	Branches out.Branches
	Hasher   out.Hasher
	Clock    out.Clock
	Events   out.Events
	Mount    out.Mount
	Settings out.SettingsStore
	Tokens   out.Tokens
}

// Service holds what every use case shares: the ports, the index lock, the running job and the queue. Its
// handlers (UseCases) are the use cases; it also implements in.Changes for the watcher.
type Service struct {
	cfg    Config
	store  out.FileStore
	br     out.Branches
	hash   out.Hasher
	clock  out.Clock
	ev     out.Events
	mount  out.Mount
	saved  out.SettingsStore
	tokens out.Tokens
	log    *slog.Logger

	settingsMu sync.Mutex // one settings change at a time

	wake   chan struct{} // the runner: a job was queued
	scanCh chan struct{} // the scan loop: scan now

	// mu guards every read-modify-write of the index and the running job, so a scan never writes a record a job is
	// changing. It is never held during a copy or a hash.
	mu      sync.Mutex
	running atomic.Pointer[runningJob] // written under mu, read anywhere
	lost    map[string]lostCopy        // fast copies that vanished, for rename matching

	scanMu sync.Mutex // one scan at a time

	rateMu sync.Mutex
	rates  map[int64]*domain.Rate // the open moves' speed

	touchMu sync.Mutex
	touched map[string]time.Time // paths the watcher reported, with the last report
}

type runningJob struct {
	id     int64
	path   string
	group  int64
	size   int64
	cancel context.CancelFunc
	prog   *progress
}

type lostCopy struct {
	rec domain.File
	at  time.Time
}

var _ in.Changes = (*Service)(nil)

// New builds the service. Run starts it.
func New(cfg Config, p Ports, log *slog.Logger) *Service {
	cfg.defaults()
	return &Service{
		cfg: cfg, store: p.Store, br: p.Branches, hash: p.Hasher, clock: p.Clock, ev: p.Events, mount: p.Mount, saved: p.Settings, tokens: p.Tokens,
		log:     log,
		wake:    make(chan struct{}, 1),
		scanCh:  make(chan struct{}, 1),
		lost:    map[string]lostCopy{},
		touched: map[string]time.Time{},
		rates:   map[int64]*domain.Rate{},
	}
}

// Run starts the service and blocks until ctx ends: jobs left running go back in the queue, leftover parts are
// removed and both branches scanned, then jobs run, the watcher's changes are picked up and a full scan runs every
// ScanEvery.
func (s *Service) Run(ctx context.Context) error {
	if err := s.Recover(ctx); err != nil {
		return err
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); s.runJobs(ctx) }()

	scan := time.NewTicker(s.cfg.ScanEvery)
	defer scan.Stop()
	tick := time.NewTicker(touchTick(s.cfg.Settle))
	defer tick.Stop()
	drives := time.NewTicker(30 * time.Second)
	defer drives.Stop()
	speed := time.NewTicker(time.Second)
	defer speed.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return nil
		case <-scan.C:
			s.scanLogged(ctx)
		case <-s.scanCh:
			s.scanLogged(ctx)
		case <-tick.C:
			s.processTouched(ctx)
		case <-speed.C:
			s.sampleRunning(ctx)
		case <-drives.C:
			s.ev.Publish(domain.Event{Type: "drives"})
		}
	}
}

// Recover is what a start does before jobs run: jobs left running by a stopped service go back in the queue, and a
// full scan removes leftover .mergefs-part files and brings the index in line with the branches.
func (s *Service) Recover(ctx context.Context) error {
	if n, err := s.store.RequeueRunning(ctx); err != nil {
		return err
	} else if n > 0 {
		s.log.Info("jobs left running go back in the queue", "jobs", n)
	}
	if err := s.fullScan(ctx, true); err != nil && ctx.Err() == nil {
		s.log.Error("first scan", "err", err)
	}
	return nil
}

func touchTick(settle time.Duration) time.Duration {
	if t := settle / 6; t > 0 && t < 5*time.Second {
		return t
	}
	return 5 * time.Second
}

func (s *Service) scanLogged(ctx context.Context) {
	if err := s.fullScan(ctx, false); err != nil && ctx.Err() == nil {
		s.log.Error("scan", "err", err)
	}
	if _, err := s.store.PruneJobs(ctx, s.clock.Now().Add(-s.cfg.KeepJobs)); err != nil {
		s.log.Error("prune jobs", "err", err)
	}
}

// scan asks for a full scan now; it runs in the background.
func (s *Service) requestScan(context.Context) error {
	select {
	case s.scanCh <- struct{}{}:
	default:
	}
	return nil
}

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) runningPath() string {
	if r := s.running.Load(); r != nil {
		return r.path
	}
	return ""
}

// progress counts a running job's bytes. Several reads can feed it at once (to slow hashes both copies together).
type progress struct {
	done, total atomic.Int64
	onChange    func()
}

func (p *progress) plan(n int64) { p.total.Add(n); p.onChange() }

// stream returns the callback for one read: it gets that read's bytes so far.
func (p *progress) stream() func(int64) {
	var last int64
	return func(n int64) {
		p.done.Add(n - last)
		last = n
		p.onChange()
	}
}
