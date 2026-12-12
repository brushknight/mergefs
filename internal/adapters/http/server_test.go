package http

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// fake records calls and answers what a test sets.
type fake struct {
	calls   []string
	err     error
	health  in.Health
	moveReq in.MoveRequest
}

func (f *fake) call(s string) error { f.calls = append(f.calls, s); return f.err }

func (f *fake) Drives(context.Context) ([]in.Drive, error) {
	return []in.Drive{{Name: "fast", Path: "/f", Total: 10, Used: 4, Free: 6}}, f.call("drives")
}
func (f *fake) Tree(_ context.Context, p string) (in.Tree, error) {
	return in.Tree{Path: p, Entries: []in.Entry{{Name: "a", Kind: "file"}}}, f.call("tree " + p)
}
func (f *fake) File(_ context.Context, p string) (in.FileInfo, error) {
	return in.FileInfo{Path: p, State: domain.StateReady}, f.call("file " + p)
}
func (f *fake) Move(_ context.Context, r in.MoveRequest) (in.MoveResult, error) {
	f.moveReq = r
	return in.MoveResult{Jobs: []int64{7}, Skipped: []in.Skipped{}}, f.call("move")
}
func (f *fake) Jobs(_ context.Context, st []domain.JobState, limit int) ([]domain.Job, error) {
	var s []string
	for _, x := range st {
		s = append(s, string(x))
	}
	return []domain.Job{{ID: 1, Kind: domain.JobToSlow, State: domain.JobQueued}}, f.call("jobs " + strings.Join(s, ","))
}
func (f *fake) Job(_ context.Context, id int64) (domain.Job, error) {
	return domain.Job{ID: id, State: domain.JobDone}, f.call("job")
}
func (f *fake) CancelJob(context.Context, int64) error { return f.call("cancel") }
func (f *fake) Rename(_ context.Context, a, b string) error {
	return f.call("rename " + a + " " + b)
}
func (f *fake) Delete(_ context.Context, p, c string) error { return f.call("delete " + p + " " + c) }
func (f *fake) SetPinned(_ context.Context, p string, on bool) (in.MoveResult, error) {
	return in.MoveResult{Jobs: []int64{}, Skipped: []in.Skipped{}}, f.call("pin " + p)
}
func (f *fake) SetFastOnly(_ context.Context, p string, on bool) error {
	return f.call("fastonly " + p)
}
func (f *fake) Scan(context.Context) error       { return f.call("scan") }
func (f *fake) Health(context.Context) in.Health { return f.health }

type feed struct{ ch chan domain.Event }

func (e feed) Subscribe() (<-chan domain.Event, func()) { return e.ch, func() {} }

const tok = "secret"

func setup() (*fake, feed, *httptest.Server) {
	f := &fake{health: in.Health{OK: true, DB: true, Media: "mounted"}}
	ev := feed{ch: make(chan domain.Event, 4)}
	mcp := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	s := New(f, ev, tok, slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]http.Handler{"/mcp": mcp})
	return f, ev, httptest.NewServer(s)
}

func do(t *testing.T, srv *httptest.Server, method, path, body string, auth bool) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if auth {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &m)
	return res.StatusCode, m
}

func TestTokenRequired(t *testing.T) {
	_, _, srv := setup()
	defer srv.Close()
	for _, p := range []string{"/api/v1/drives", "/api/v1/tree", "/api/v1/jobs", "/api/v1/events", "/mcp"} {
		if code, _ := do(t, srv, "GET", p, "", false); code != 401 {
			t.Errorf("%s without token: %d", p, code)
		}
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/drives", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 401 {
		t.Errorf("wrong token: %d", res.StatusCode)
	}
	if code, _ := do(t, srv, "GET", "/mcp", "", true); code != 299 {
		t.Errorf("mcp with token: %d", code)
	}
}

func TestHealthzNeedsNoToken(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	code, m := do(t, srv, "GET", "/healthz", "", false)
	if code != 200 || m["media"] != "mounted" {
		t.Fatalf("%d %v", code, m)
	}
	f.health = in.Health{DB: true, Media: "not mounted"}
	if code, _ := do(t, srv, "GET", "/healthz", "", false); code != 503 {
		t.Fatalf("not mounted: %d", code)
	}
}

func TestReadCalls(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	if code, m := do(t, srv, "GET", "/api/v1/drives", "", true); code != 200 || len(m["drives"].([]any)) != 1 {
		t.Fatalf("drives %d %v", code, m)
	}
	if code, m := do(t, srv, "GET", "/api/v1/tree?path=a%2Fb", "", true); code != 200 || m["path"] != "a/b" {
		t.Fatalf("tree %d %v", code, m)
	}
	if code, m := do(t, srv, "GET", "/api/v1/files?path=x", "", true); code != 200 || m["state"] != "ready" {
		t.Fatalf("file %d %v", code, m)
	}
	if code, m := do(t, srv, "GET", "/api/v1/jobs?state=queued,running", "", true); code != 200 || len(m["jobs"].([]any)) != 1 {
		t.Fatalf("jobs %d %v", code, m)
	}
	if code, m := do(t, srv, "GET", "/api/v1/jobs/5", "", true); code != 200 || m["id"].(float64) != 5 {
		t.Fatalf("job %d %v", code, m)
	}
	if code, _ := do(t, srv, "GET", "/api/v1/jobs/x", "", true); code != 400 {
		t.Fatalf("bad id %d", code)
	}
	want := "drives|tree a/b|file x|jobs queued,running|job"
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls %s", got)
	}
}

func TestWriteCalls(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	code, m := do(t, srv, "POST", "/api/v1/moves", `{"paths":["a"],"to":"slow","force":true}`, true)
	if code != 202 || len(m["jobs"].([]any)) != 1 || !f.moveReq.Force || f.moveReq.To != domain.Slow {
		t.Fatalf("move %d %v %+v", code, m, f.moveReq)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/moves", `{"paths":[],"to":"slow"}`, true); code != 400 {
		t.Fatalf("no paths %d", code)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/moves", `{"paths":["a"],"to":"slow","extra":1}`, true); code != 400 {
		t.Fatalf("unknown field %d", code)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/files/rename", `{"from":"a","to":"b"}`, true); code != 200 {
		t.Fatalf("rename %d", code)
	}
	if code, _ := do(t, srv, "DELETE", "/api/v1/files?path=a&confirm=a", "", true); code != 200 {
		t.Fatalf("delete %d", code)
	}
	if code, _ := do(t, srv, "DELETE", "/api/v1/files", "", true); code != 400 {
		t.Fatalf("delete without path %d", code)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/files/pin", `{"path":"a","pinned":true}`, true); code != 200 {
		t.Fatalf("pin %d", code)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/folders/fast-only", `{"path":"r","fast_only":true}`, true); code != 200 {
		t.Fatalf("fast only %d", code)
	}
	if code, _ := do(t, srv, "DELETE", "/api/v1/jobs/3", "", true); code != 202 {
		t.Fatalf("cancel %d", code)
	}
	if code, _ := do(t, srv, "POST", "/api/v1/scan", "", true); code != 202 {
		t.Fatalf("scan %d", code)
	}
	want := "move|rename a b|delete a a|pin a|fastonly r|cancel|scan"
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls %s", got)
	}
}

func TestErrorCodes(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	cases := map[error]int{
		in.ErrBadPath: 400, in.ErrConfirm: 400, in.ErrNotFolder: 400, in.ErrNotFound: 404,
		in.ErrBusy: 409, in.ErrConflict: 409, in.ErrFinished: 409, domain.ErrNoRoom: 409,
		errors.New("disk on fire"): 500,
	}
	for err, want := range cases {
		f.err = err
		code, m := do(t, srv, "GET", "/api/v1/tree?path=x", "", true)
		if code != want {
			t.Errorf("%v: %d, want %d", err, code, want)
		}
		if want == 500 && m["error"] != "internal error" {
			t.Errorf("500 leaks %v", m)
		}
	}
	if code, _ := do(t, srv, "GET", "/api/v1/nope", "", true); code != 404 {
		t.Errorf("unknown call %d", code)
	}
}

func TestEventsStream(t *testing.T) {
	_, ev, srv := setup()
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %s", ct)
	}
	ev.ch <- domain.Event{Type: "job", Job: &domain.Job{ID: 9, State: domain.JobRunning, BytesDone: 5, BytesTotal: 10}}
	r := bufio.NewReader(res.Body)
	var lines []string
	for len(lines) < 2 {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, ":") {
			lines = append(lines, l)
		}
	}
	if lines[0] != "event: job" || !strings.Contains(lines[1], `"bytes_done":5`) {
		t.Fatalf("%v", lines)
	}
}

func TestWebFallback(t *testing.T) {
	_, _, srv := setup()
	defer srv.Close()
	res, err := http.Get(srv.URL + "/some/route")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("%d", res.StatusCode)
	}
}
