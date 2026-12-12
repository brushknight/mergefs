// Command mergefs is the service: REST API, MCP, the web app and the jobs that keep a verified slow copy of every
// file. This file only reads the settings and wires the adapters to the use cases.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/brushknight/mergefs/internal/adapters/clock"
	"github.com/brushknight/mergefs/internal/adapters/events"
	fsa "github.com/brushknight/mergefs/internal/adapters/fs"
	"github.com/brushknight/mergefs/internal/adapters/hash"
	"github.com/brushknight/mergefs/internal/adapters/http"
	"github.com/brushknight/mergefs/internal/adapters/sqlite"
	"github.com/brushknight/mergefs/internal/adapters/watch"
	"github.com/brushknight/mergefs/internal/app"
	"github.com/brushknight/mergefs/internal/domain"
)

var version = "dev"

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	v := env(key, "")
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func envFloat(key string, def float64) (float64, error) {
	v := env(key, "")
	if v == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%s: not a number >= 0: %q", key, v)
	}
	return f, nil
}

// token is MERGEFS_TOKEN, else the one kept in the data folder, else a new one written there and printed once.
func token(dataDir string, log *slog.Logger) (string, error) {
	if t := strings.TrimSpace(os.Getenv("MERGEFS_TOKEN")); t != "" {
		return t, nil
	}
	p := filepath.Join(dataDir, "token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b)), nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	t := hex.EncodeToString(buf)
	if err := os.WriteFile(p, []byte(t+"\n"), 0o600); err != nil {
		return "", err
	}
	log.Info("no MERGEFS_TOKEN set: made one and kept it in " + p + " (shown only this once)")
	fmt.Fprintf(os.Stderr, "\n    mergefs token: %s\n\n", t)
	return t, nil
}

// handlers mounts more handlers behind the token; MCP adds itself here.
var handlers = map[string]func(svc *app.Service) nethttp.Handler{}

func healthcheck() error {
	addr := env("MERGEFS_ADDR", ":8080")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := nethttp.Client{Timeout: 4 * time.Second}
	res, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != nethttp.StatusOK {
		return fmt.Errorf("healthz: %s", res.Status)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mergefs:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version":
			fmt.Println(version)
			return nil
		case "healthcheck": // for the image's HEALTHCHECK: distroless has no shell or curl
			return healthcheck()
		}
	}
	level := slog.LevelInfo
	if env("MERGEFS_LOG", "info") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	fast := env("MERGEFS_FAST", "/branches/fast")
	slow := env("MERGEFS_SLOW", "/branches/slow")
	data := env("MERGEFS_DATA", "/data")
	for _, d := range []string{fast, slow} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			return fmt.Errorf("branch folder %s: not a folder (%v)", d, err)
		}
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	cfg := app.Config{FastPath: fast, SlowPath: slow, Version: version}
	var err error
	if cfg.Settle, err = envDuration("MERGEFS_SETTLE", 60*time.Second); err != nil {
		return err
	}
	if cfg.Recent, err = envDuration("MERGEFS_RECENT", 10*time.Minute); err != nil {
		return err
	}
	if cfg.ScanEvery, err = envDuration("MERGEFS_SCAN_EVERY", 10*time.Minute); err != nil {
		return err
	}
	pct, err := envFloat("MERGEFS_FAST_MARGIN_PERCENT", 5)
	if err != nil {
		return err
	}
	gb, err := envFloat("MERGEFS_FAST_MARGIN_GB", 50)
	if err != nil {
		return err
	}
	cfg.Margin = domain.Margin{Percent: pct, Bytes: int64(gb * (1 << 30))}
	limit, err := envFloat("MERGEFS_COPY_LIMIT_MBPS", 0)
	if err != nil {
		return err
	}

	tok, err := token(data, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := sqlite.Open(ctx, filepath.Join(data, "mergefs.db"))
	if err != nil {
		return fmt.Errorf("index: %w", err)
	}
	defer store.Close()
	branches := fsa.New(fast, slow)
	branches.Limit = int64(limit * 1e6)
	broker := events.New()
	svc := app.New(cfg, app.Ports{
		Store: store, Branches: branches, Hasher: hash.BLAKE3{}, Clock: clock.System{}, Events: broker,
		Mount: fsa.Mount{Path: env("MERGEFS_MEDIA", "")},
	}, log)

	extra := map[string]nethttp.Handler{}
	for pattern, h := range handlers {
		extra[pattern] = h(svc)
	}
	srv := &nethttp.Server{
		Addr:              env("MERGEFS_ADDR", ":8080"),
		Handler:           http.New(svc, broker, tok, log, extra),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errs := make(chan error, 2)
	go func() {
		log.Info("listening", "addr", srv.Addr, "version", version, "fast", fast, "slow", slow)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			errs <- err
		}
	}()
	go func() {
		if err := watch.Run(ctx, fast, svc, log); err != nil {
			log.Warn("watcher stopped; the full scan still finds changes", "err", err)
		}
	}()
	done := make(chan struct{})
	go func() {
		if err := svc.Run(ctx); err != nil {
			errs <- err
		}
		close(done)
	}()

	select {
	case <-ctx.Done():
	case err := <-errs:
		stop()
		log.Error("stopping", "err", err)
	}
	log.Info("stopping")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	select {
	case <-done:
	case <-sctx.Done():
	}
	return nil
}
