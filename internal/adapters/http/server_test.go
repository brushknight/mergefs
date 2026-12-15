package http

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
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

// fake records calls and answers what a test sets.
type fake struct {
	calls   []string
	err     error
	health  in.Health
	moveReq moveRequest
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

type moveRequest struct {
	Paths []string
	Query string
	To    domain.Location
	Force bool
}

func (f *fake) Move(_ context.Context, r moveRequest) (in.MoveResult, error) {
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

// uc puts the fake behind the handler bundle, as app does with the service.
func (f *fake) uc() usecases.UseCases {
	return usecases.UseCases{
		Commands: usecases.Commands{
			MoveToFast: movetofast.HandlerFunc(func(ctx context.Context, c movetofast.Command) (in.MoveResult, error) {
				return f.Move(ctx, moveRequest{Paths: c.Paths, Query: c.Query, To: domain.Fast})
			}),
			MoveToSlow: movetoslow.HandlerFunc(func(ctx context.Context, c movetoslow.Command) (in.MoveResult, error) {
				return f.Move(ctx, moveRequest{Paths: c.Paths, Query: c.Query, To: domain.Slow, Force: c.Force})
			}),
			Pin: pin.HandlerFunc(func(ctx context.Context, c pin.Command) (in.MoveResult, error) {
				return f.SetPinned(ctx, c.Path, c.Pinned)
			}),
			FastOnly: fastonly.HandlerFunc(func(ctx context.Context, c fastonly.Command) error {
				return f.SetFastOnly(ctx, c.Path, c.FastOnly)
			}),
			Delete: remove.HandlerFunc(func(ctx context.Context, c remove.Command) error {
				if c.Files != nil {
					return f.call(fmt.Sprintf("delete %s %s files=%d", c.Path, c.Confirm, *c.Files))
				}
				return f.Delete(ctx, c.Path, c.Confirm)
			}),
			Rename: rename.HandlerFunc(func(ctx context.Context, c rename.Command) error {
				return f.Rename(ctx, c.From, c.To)
			}),
			CancelJob: canceljob.HandlerFunc(func(ctx context.Context, c canceljob.Command) error {
				if c.Group > 0 {
					return f.call(fmt.Sprintf("cancel group %d", c.Group))
				}
				return f.CancelJob(ctx, c.ID)
			}),
			SettingsUpdate: settingsupdate.HandlerFunc(func(_ context.Context, c settingsupdate.Command) (in.SettingsUpdated, error) {
				if err := f.call("settings"); err != nil {
					return in.SettingsUpdated{}, err
				}
				res := in.SettingsUpdated{}
				if c.SMBAddress != nil {
					res.Settings.MergedFolder.SMBAddress = *c.SMBAddress
				}
				if c.RotateToken {
					res.Token = "rotated"
					keys.set("rotated")
				}
				return res, nil
			}),
			Scan: scancmd.HandlerFunc(func(ctx context.Context, _ scancmd.Command) error { return f.Scan(ctx) }),
		},
		Queries: usecases.Queries{
			Drives: drives.HandlerFunc(func(ctx context.Context, _ drives.Query) ([]in.Drive, error) { return f.Drives(ctx) }),
			Tree: tree.HandlerFunc(func(ctx context.Context, q tree.Query) (in.Tree, error) {
				if q.Offset != 0 || q.Limit != 0 {
					return in.Tree{Path: q.Path, Offset: q.Offset, Limit: q.Limit}, f.call(fmt.Sprintf("tree %s %d %d", q.Path, q.Offset, q.Limit))
				}
				return f.Tree(ctx, q.Path)
			}),
			Settings: settings.HandlerFunc(func(context.Context, settings.Query) (in.Settings, error) {
				return in.Settings{TokenSource: "file", Storages: []in.StoragePath{{Name: "fast", Path: "/srv/fast"}}}, f.call("get settings")
			}),
			Activity: activity.HandlerFunc(func(_ context.Context, q activity.Query) (in.Activity, error) {
				left := int64(42)
				return in.Activity{Moves: []in.Move{{ID: 3, To: domain.Slow, Files: 38, State: "running", SecondsLeft: &left}}},
					f.call(fmt.Sprintf("activity %d", q.Limit))
			}),
			Search: search.HandlerFunc(func(_ context.Context, q search.Query) (in.Search, error) {
				return in.Search{Query: q.Text, Total: 1, Items: []in.SearchItem{}}, f.call(fmt.Sprintf("search %s %d %d", q.Text, q.Offset, q.Limit))
			}),
			Totals: totals.HandlerFunc(func(context.Context, totals.Query) (in.Totals, error) {
				return in.Totals{Counts: in.Counts{Files: 9}, Folders: 3}, f.call("totals")
			}),
			FileInfo: fileinfo.HandlerFunc(func(ctx context.Context, q fileinfo.Query) (in.FileInfo, error) { return f.File(ctx, q.Path) }),
			Jobs: jobs.HandlerFunc(func(ctx context.Context, q jobs.Query) ([]domain.Job, error) {
				return f.Jobs(ctx, q.States, q.Limit)
			}),
			Job:    job.HandlerFunc(func(ctx context.Context, q job.Query) (domain.Job, error) { return f.Job(ctx, q.ID) }),
			Health: health.HandlerFunc(func(ctx context.Context, _ health.Query) (in.Health, error) { return f.Health(ctx), nil }),
		},
	}
}

// tokens is a token the tests can rotate.
type tokens struct {
	mu  sync.Mutex
	cur string
}

func (k *tokens) Valid(t string) bool { k.mu.Lock(); defer k.mu.Unlock(); return t != "" && t == k.cur }
func (k *tokens) set(t string)        { k.mu.Lock(); k.cur = t; k.mu.Unlock() }

var keys = &tokens{cur: tok}

type feed struct{ ch chan domain.Event }

func (e feed) Subscribe() (<-chan domain.Event, func()) { return e.ch, func() {} }

const tok = "secret"

func setup() (*fake, feed, *httptest.Server) {
	f := &fake{health: in.Health{OK: true, DB: true, Media: "mounted"}}
	ev := feed{ch: make(chan domain.Event, 4)}
	mcp := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	keys.set(tok)
	s := New(f.uc(), ev, keys, slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]http.Handler{"/mcp": mcp})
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

func TestBrowseCalls(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	if code, m := do(t, srv, "GET", "/api/v1/tree?path=big&offset=500&limit=100", "", true); code != 200 || m["offset"].(float64) != 500 {
		t.Fatalf("tree page %d %v", code, m)
	}
	if code, _ := do(t, srv, "GET", "/api/v1/tree?path=big&offset=x", "", true); code != 400 {
		t.Fatalf("bad offset %d", code)
	}
	if code, m := do(t, srv, "GET", "/api/v1/search?q=C00&offset=10&limit=5", "", true); code != 200 || m["total"].(float64) != 1 {
		t.Fatalf("search %d %v", code, m)
	}
	if code, m := do(t, srv, "GET", "/api/v1/totals", "", true); code != 200 || m["folders"].(float64) != 3 || m["files"].(float64) != 9 {
		t.Fatalf("totals %d %v", code, m)
	}
	f.err = in.ErrBadQuery
	if code, _ := do(t, srv, "GET", "/api/v1/search?q=", "", true); code != 400 {
		t.Fatalf("bad query %d", code)
	}
	want := "tree big 500 100|search C00 10 5|totals|search  0 0"
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls %s", got)
	}
}

func TestSettingsCalls(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	if code, m := do(t, srv, "GET", "/api/v1/settings", "", true); code != 200 || m["token_source"] != "file" {
		t.Fatalf("get %d %v", code, m)
	}
	if code, m := do(t, srv, "PUT", "/api/v1/settings", `{"smb_address":"smb://nas/media"}`, true); code != 200 || m["token"] != nil {
		t.Fatalf("put %d %v", code, m)
	}
	if code, _ := do(t, srv, "PUT", "/api/v1/settings", `{"smb":"x"}`, true); code != 400 {
		t.Fatalf("unknown field %d", code)
	}
	f.err = domain.ErrBadSetting
	if code, _ := do(t, srv, "PUT", "/api/v1/settings", `{"smb_address":"x"}`, true); code != 400 {
		t.Fatalf("bad setting %d", code)
	}
	f.err = in.ErrTokenFromEnv
	if code, _ := do(t, srv, "PUT", "/api/v1/settings", `{"rotate_token":true}`, true); code != 409 {
		t.Fatalf("env token %d", code)
	}
	f.err = nil
	code, m := do(t, srv, "PUT", "/api/v1/settings", `{"rotate_token":true}`, true)
	if code != 200 || m["token"] != "rotated" {
		t.Fatalf("rotate %d %v", code, m)
	}
	// the old token stops at once; the new one works
	if code, _ := do(t, srv, "GET", "/api/v1/settings", "", true); code != 401 {
		t.Fatalf("old token %d", code)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer rotated")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("new token %v %v", err, res.StatusCode)
	}
	res.Body.Close()
}

func TestActivityCalls(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	code, m := do(t, srv, "GET", "/api/v1/activity?limit=5", "", true)
	moves, _ := m["moves"].([]any)
	if code != 200 || len(moves) != 1 || moves[0].(map[string]any)["seconds_left"].(float64) != 42 {
		t.Fatalf("activity %d %v", code, m)
	}
	if code, m := do(t, srv, "DELETE", "/api/v1/activity/3", "", true); code != 202 || m["cancelled_group"].(float64) != 3 {
		t.Fatalf("cancel %d %v", code, m)
	}
	if code, _ := do(t, srv, "DELETE", "/api/v1/activity/x", "", true); code != 400 {
		t.Fatalf("bad id %d", code)
	}
	if code, _ := do(t, srv, "GET", "/api/v1/activity?limit=-1", "", true); code != 400 {
		t.Fatalf("bad limit %d", code)
	}
	if got := strings.Join(f.calls, "|"); got != "activity 5|cancel group 3" {
		t.Fatalf("calls %s", got)
	}
}

// A folder delete carries the count the person was shown; a changed folder is 409, a path through a link 400.
func TestDeleteCounted(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	if code, _ := do(t, srv, "DELETE", "/api/v1/files?path=d&confirm=d&files=3", "", true); code != 200 {
		t.Fatalf("delete %d", code)
	}
	if got := f.calls[len(f.calls)-1]; got != "delete d d files=3" {
		t.Fatalf("call %q", got)
	}
	for _, bad := range []string{"x", "-1"} {
		if code, _ := do(t, srv, "DELETE", "/api/v1/files?path=d&confirm=d&files="+bad, "", true); code != 400 {
			t.Fatalf("files=%s: %d", bad, code)
		}
	}
	f.err = fmt.Errorf("%w: d holds 4 files, not 3", in.ErrNotAsShown)
	if code, m := do(t, srv, "DELETE", "/api/v1/files?path=d&confirm=d&files=3", "", true); code != 409 || !strings.Contains(m["error"].(string), "not 3") {
		t.Fatalf("changed folder %d %v", code, m)
	}
	f.err = fmt.Errorf("%w: link/x", domain.ErrThroughLink)
	if code, _ := do(t, srv, "DELETE", "/api/v1/files?path=link/x&confirm=link/x", "", true); code != 400 {
		t.Fatalf("through a link %d", code)
	}
}

// "All to safe" on search sends the search; paths or a query, never both, never neither.
func TestMoveByQuery(t *testing.T) {
	f, _, srv := setup()
	defer srv.Close()
	if code, _ := do(t, srv, "POST", "/api/v1/moves", `{"query":"c00","to":"slow","force":true}`, true); code != 202 {
		t.Fatalf("query %d", code)
	}
	if f.moveReq.Query != "c00" || len(f.moveReq.Paths) != 0 || f.moveReq.To != domain.Slow || !f.moveReq.Force {
		t.Fatalf("%+v", f.moveReq)
	}
	for _, body := range []string{`{"query":"c00","paths":["a"],"to":"fast"}`, `{"to":"fast"}`, `{"query":"","to":"fast"}`} {
		if code, _ := do(t, srv, "POST", "/api/v1/moves", body, true); code != 400 {
			t.Fatalf("%s: %d", body, code)
		}
	}
}
