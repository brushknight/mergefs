package app_test

import (
	"bytes"
	"context"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/zeebo/blake3"

	fsa "github.com/brushknight/mergefs/internal/adapters/fs"
	b3 "github.com/brushknight/mergefs/internal/adapters/hash"
	"github.com/brushknight/mergefs/internal/adapters/sqlite"
	"github.com/brushknight/mergefs/internal/app"
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/out"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type noEvents struct{}

func (noEvents) Publish(domain.Event) {}

// tokens stands in for the token adapter: each rotation hands out the next name.
type tokens struct {
	source string
	n      int
}

func (k *tokens) Source() string { return k.source }
func (k *tokens) Rotate() (string, error) {
	k.n++
	return fmt.Sprintf("new-token-%d", k.n), nil
}

type noMount struct{}

func (noMount) Mounted() (bool, bool) { return false, false }

type env struct {
	t          *testing.T
	ctx        context.Context
	fast, slow string
	db         string
	clock      *clock
	br         *fsa.Branches
	wrap       out.Branches // what the service uses: br, or a test's wrapper around it
	store      *sqlite.Store
	svc        *app.Service
	cfg        app.Config
	tokens     *tokens
	slowShown  string // the safe folder's path as settings show it
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	e := &env{
		t: t, ctx: context.Background(),
		fast: filepath.Join(dir, "fast"), slow: filepath.Join(dir, "slow"), db: filepath.Join(dir, "index.db"),
		clock:     &clock{now: time.Now().Truncate(time.Second)},
		cfg:       app.Config{Margin: domain.Margin{Bytes: 1}, MediaPath: "/srv/media", FastPath: "/srv/fast", SlowPath: "/srv/safe"},
		tokens:    &tokens{source: "file"},
		slowShown: "/srv/safe",
	}
	for _, d := range []string{e.fast, e.slow} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.br = fsa.New(e.fast, e.slow)
	e.wrap = e.br
	e.open()
	return e
}

// open (re)starts the service on the same folders and database, like a restart after a crash.
func (e *env) open() {
	e.t.Helper()
	if e.store != nil {
		e.store.Close()
	}
	st, err := sqlite.Open(e.ctx, e.db)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { st.Close() })
	e.store = st
	e.svc = app.New(e.cfg, app.Ports{Store: st, Branches: e.wrap, Hasher: b3.BLAKE3{}, Clock: e.clock, Events: noEvents{}, Mount: noMount{},
		Settings: st, Tokens: e.tokens},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func (e *env) root(loc domain.Location) string {
	if loc == domain.Fast {
		return e.fast
	}
	return e.slow
}

// write puts a file on a branch, last modified age ago.
func (e *env) write(loc domain.Location, p, content string, age time.Duration) {
	e.t.Helper()
	abs := filepath.Join(e.root(loc), p)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o640); err != nil {
		e.t.Fatal(err)
	}
	e.touch(loc, p, age)
}

func (e *env) touch(loc domain.Location, p string, age time.Duration) {
	e.t.Helper()
	mt := e.clock.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(e.root(loc), p), mt, mt); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(loc domain.Location, p string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(e.root(loc), p))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (e *env) has(loc domain.Location, p string) bool {
	_, err := os.Lstat(filepath.Join(e.root(loc), p))
	return err == nil
}

func (e *env) rec(p string) domain.File {
	e.t.Helper()
	f, ok, err := e.store.File(e.ctx, p)
	if err != nil || !ok {
		e.t.Fatalf("no record for %s: %v", p, err)
	}
	return f
}

func (e *env) noRec(p string) {
	e.t.Helper()
	if _, ok, _ := e.store.File(e.ctx, p); ok {
		e.t.Fatalf("a record for %s", p)
	}
}

func (e *env) scan() {
	e.t.Helper()
	if err := e.svc.ScanAll(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) job(id int64) domain.Job {
	e.t.Helper()
	j, err := e.svc.Job(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return j
}

// lastJob is the newest job on path.
func (e *env) lastJob(p string) domain.Job {
	e.t.Helper()
	js, err := e.svc.Jobs(e.ctx, nil, 1000)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, j := range js {
		if j.Path == p {
			return j
		}
	}
	e.t.Fatalf("no job on %s", p)
	return domain.Job{}
}

func sum(s string) []byte {
	h := blake3.New()
	h.Write([]byte(s))
	return h.Sum(nil)
}

func eqHash(a []byte, s string) bool { return bytes.Equal(a, sum(s)) }

// protected writes a file on fast and gives it its slow copy.
func (e *env) protected(p, content string) {
	e.t.Helper()
	e.write(domain.Fast, p, content, time.Hour)
	e.scan()
	e.svc.Drain(e.ctx)
	if f := e.rec(p); f.State() != domain.StateReady {
		e.t.Fatalf("%s: %s after protect (%s)", p, f.State(), e.lastJob(p).Error)
	}
}

type hashT = hash.Hash
