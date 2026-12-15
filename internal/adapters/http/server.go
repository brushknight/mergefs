// Package http is the REST adapter: the API under /api/v1, server-sent events, /healthz, the token check, and the
// web app (embedded from dist/).
package http

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	canceljob "github.com/brushknight/mergefs/internal/ports/in/commands/cancel_job"
	remove "github.com/brushknight/mergefs/internal/ports/in/commands/delete"
	fastonly "github.com/brushknight/mergefs/internal/ports/in/commands/fast_only"
	movetofast "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	movetoslow "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
	"github.com/brushknight/mergefs/internal/ports/in/commands/pin"
	"github.com/brushknight/mergefs/internal/ports/in/commands/rename"
	scancmd "github.com/brushknight/mergefs/internal/ports/in/commands/scan"
	settingsupdate "github.com/brushknight/mergefs/internal/ports/in/commands/settings_update"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	"github.com/brushknight/mergefs/internal/ports/in/queries/drives"
	fileinfo "github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/health"
	"github.com/brushknight/mergefs/internal/ports/in/queries/job"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/settings"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
	"github.com/brushknight/mergefs/internal/ports/in/usecases"
)

//go:embed all:dist
var dist embed.FS

// Tokens checks the bearer token. It is asked on every request, so a rotated token works at once and the old one
// stops at once.
type Tokens interface {
	Valid(token string) bool
}

// Server serves the API and the web app.
type Server struct {
	uc     usecases.UseCases
	events in.Events
	tokens Tokens
	log    *slog.Logger
	mux    *http.ServeMux
}

// New builds the handler. extra mounts more handlers behind the token (the MCP endpoint at /mcp).
func New(uc usecases.UseCases, events in.Events, tokens Tokens, log *slog.Logger, extra map[string]http.Handler) *Server {
	s := &Server{uc: uc, events: events, tokens: tokens, log: log, mux: http.NewServeMux()}
	auth := s.auth
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.Handle("GET /api/v1/drives", auth(s.drives))
	s.mux.Handle("GET /api/v1/tree", auth(s.tree))
	s.mux.Handle("GET /api/v1/files", auth(s.file))
	s.mux.Handle("GET /api/v1/search", auth(s.search))
	s.mux.Handle("GET /api/v1/totals", auth(s.totals))
	s.mux.Handle("DELETE /api/v1/files", auth(s.deleteFile))
	s.mux.Handle("POST /api/v1/files/rename", auth(s.rename))
	s.mux.Handle("POST /api/v1/files/pin", auth(s.pin))
	s.mux.Handle("POST /api/v1/folders/fast-only", auth(s.fastOnly))
	s.mux.Handle("POST /api/v1/moves", auth(s.move))
	s.mux.Handle("GET /api/v1/jobs", auth(s.jobs))
	s.mux.Handle("GET /api/v1/jobs/{id}", auth(s.job))
	s.mux.Handle("DELETE /api/v1/jobs/{id}", auth(s.cancelJob))
	s.mux.Handle("GET /api/v1/activity", auth(s.activity))
	s.mux.Handle("DELETE /api/v1/activity/{id}", auth(s.cancelGroup))
	s.mux.Handle("GET /api/v1/events", auth(s.stream))
	s.mux.Handle("POST /api/v1/scan", auth(s.scan))
	s.mux.Handle("GET /api/v1/settings", auth(s.getSettings))
	s.mux.Handle("PUT /api/v1/settings", auth(s.putSettings))
	s.mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "no such call")
	}))
	for pattern, h := range extra {
		s.mux.Handle(pattern, s.authHandler(h))
	}
	s.mux.Handle("/", s.web())
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) authHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !s.tokens.Valid(got) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="mergefs"`)
			writeErr(w, http.StatusUnauthorized, "missing or wrong token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(h http.HandlerFunc) http.Handler { return s.authHandler(h) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// fail answers an error from the use cases: the rules' errors with their text, anything else as 500 (logged, its
// text never sent).
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	code := 0
	switch {
	case errors.Is(err, in.ErrBadPath), errors.Is(err, in.ErrBadMove), errors.Is(err, in.ErrConfirm), errors.Is(err, in.ErrBadQuery),
		errors.Is(err, in.ErrNotFolder), errors.Is(err, in.ErrNotFile), errors.Is(err, domain.ErrBadSetting),
		errors.Is(err, domain.ErrThroughLink):
		code = http.StatusBadRequest
	case errors.Is(err, in.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, in.ErrBusy), errors.Is(err, in.ErrConflict), errors.Is(err, in.ErrFinished),
		errors.Is(err, domain.ErrNoRoom), errors.Is(err, in.ErrTokenFromEnv), errors.Is(err, in.ErrNotAsShown):
		code = http.StatusConflict
	}
	if code == 0 {
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeErr(w, code, err.Error())
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	h, _ := s.uc.Health.Handle(r.Context(), health.Query{})
	code := http.StatusOK
	if !h.OK {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, h)
}

func (s *Server) drives(w http.ResponseWriter, r *http.Request) {
	ds, err := s.uc.Drives.Handle(r.Context(), drives.Query{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drives": ds})
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	offset, limit, ok := page(w, r)
	if !ok {
		return
	}
	t, err := s.uc.Tree.Handle(r.Context(), tree.Query{Path: r.URL.Query().Get("path"), Offset: offset, Limit: limit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// page reads offset and limit (both optional, 0 or more).
func page(w http.ResponseWriter, r *http.Request) (offset, limit int, ok bool) {
	for _, p := range []struct {
		name string
		v    *int
	}{{"offset", &offset}, {"limit", &limit}} {
		if v := r.URL.Query().Get(p.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				writeErr(w, http.StatusBadRequest, p.name+" must be a number, 0 or more")
				return 0, 0, false
			}
			*p.v = n
		}
	}
	return offset, limit, true
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	offset, limit, ok := page(w, r)
	if !ok {
		return
	}
	res, err := s.uc.Search.Handle(r.Context(), search.Query{Text: r.URL.Query().Get("q"), Offset: offset, Limit: limit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) totals(w http.ResponseWriter, r *http.Request) {
	t, err := s.uc.Totals.Handle(r.Context(), totals.Query{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	f, err := s.uc.FileInfo.Handle(r.Context(), fileinfo.Query{Path: r.URL.Query().Get("path")})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !q.Has("path") {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	c := remove.Command{Path: q.Get("path"), Confirm: q.Get("confirm")}
	if q.Has("files") { // a folder: how many files the person was shown
		n, err := strconv.Atoi(q.Get("files"))
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "files must be a count")
			return
		}
		c.Files = &n
	}
	if err := s.uc.Delete.Handle(r.Context(), c); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": q.Get("path")})
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	var body rename.Command
	if !decode(w, r, &body) {
		return
	}
	if err := s.uc.Rename.Handle(r.Context(), body); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) pin(w http.ResponseWriter, r *http.Request) {
	var body pin.Command
	if !decode(w, r, &body) {
		return
	}
	res, err := s.uc.Pin.Handle(r.Context(), body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) fastOnly(w http.ResponseWriter, r *http.Request) {
	var body fastonly.Command
	if !decode(w, r, &body) {
		return
	}
	if err := s.uc.FastOnly.Handle(r.Context(), body); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	// one call for both commands: "to" picks one
	var req struct {
		Paths []string        `json:"paths"`
		Query string          `json:"query"` // instead of paths: the files a search for it matches
		To    domain.Location `json:"to"`
		Force bool            `json:"force,omitempty"`
	}
	if !decode(w, r, &req) {
		return
	}
	if (len(req.Paths) == 0) == (req.Query == "") {
		writeErr(w, http.StatusBadRequest, "give paths or a query")
		return
	}
	var res in.MoveResult
	var err error
	switch req.To {
	case domain.Fast:
		res, err = s.uc.MoveToFast.Handle(r.Context(), movetofast.Command{Paths: req.Paths, Query: req.Query})
	case domain.Slow:
		res, err = s.uc.MoveToSlow.Handle(r.Context(), movetoslow.Command{Paths: req.Paths, Query: req.Query, Force: req.Force})
	default:
		err = in.ErrBadMove
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

// Job is a job on the wire.
type Job struct {
	ID         int64           `json:"id"`
	Kind       domain.JobKind  `json:"kind"`
	Path       string          `json:"path"`
	State      domain.JobState `json:"state"`
	Group      int64           `json:"group,omitempty"`
	Force      bool            `json:"force,omitempty"`
	BytesDone  int64           `json:"bytes_done"`
	BytesTotal int64           `json:"bytes_total"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  int64           `json:"created_at"`
	StartedAt  int64           `json:"started_at,omitempty"`
	FinishedAt int64           `json:"finished_at,omitempty"`
}

func toJob(j domain.Job) Job {
	return Job{ID: j.ID, Kind: j.Kind, Path: j.Path, State: j.State, Group: j.Group, Force: j.Force, BytesDone: j.BytesDone,
		BytesTotal: j.BytesTotal, Error: j.Error, CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt}
}

func (s *Server) jobs(w http.ResponseWriter, r *http.Request) {
	var states []domain.JobState
	if st := r.URL.Query().Get("state"); st != "" {
		for _, v := range strings.Split(st, ",") {
			states = append(states, domain.JobState(strings.TrimSpace(v)))
		}
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	js, err := s.uc.Jobs.Handle(r.Context(), jobs.Query{States: states, Limit: limit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]Job, 0, len(js))
	for _, j := range js {
		out = append(out, toJob(j))
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": out})
}

func jobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad job id")
		return 0, false
	}
	return id, true
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	j, err := s.uc.Job.Handle(r.Context(), job.Query{ID: id})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toJob(j))
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	if err := s.uc.CancelJob.Handle(r.Context(), canceljob.Command{ID: id}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"cancelled": id})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.uc.Settings.Handle(r.Context(), settings.Query{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// putSettings saves addresses and, with rotate_token, answers the new token once. The old one stops working
// with this answer.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var c settingsupdate.Command
	if !decode(w, r, &c) {
		return
	}
	res, err := s.uc.SettingsUpdate.Handle(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	_, limit, ok := page(w, r)
	if !ok {
		return
	}
	a, err := s.uc.Activity.Handle(r.Context(), activity.Query{Limit: limit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// cancelGroup cancels every open job of one move.
func (s *Server) cancelGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	if err := s.uc.CancelJob.Handle(r.Context(), canceljob.Command{Group: id}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"cancelled_group": id})
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	if err := s.uc.Scan.Handle(r.Context(), scancmd.Command{}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"scan": "started"})
}

// stream sends the service's events as server-sent events: "job" (state and progress), "file" (a path changed),
// "drives" (space changed), "scan" (a full scan finished). A comment every 20 s keeps proxies from closing it.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	ch, stop := s.events.Subscribe()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(": connected\n\n"))
	fl.Flush()
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			fl.Flush()
		case e := <-ch:
			data := map[string]any{}
			if e.Path != "" || e.Type == "file" {
				data["path"] = e.Path
			}
			if e.Job != nil {
				data["job"] = toJob(*e.Job)
			}
			b, _ := json.Marshal(data)
			if _, err := w.Write([]byte("event: " + e.Type + "\ndata: " + string(b) + "\n\n")); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// web serves the embedded app: files as they are, anything else gets index.html (the app routes itself).
func (s *Server) web() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := sub.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("mergefs: the web app is not built into this binary (make web). The API is at /api/v1.\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
