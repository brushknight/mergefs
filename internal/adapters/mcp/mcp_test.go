package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/brushknight/mergefs/internal/adapters/events"
	httpa "github.com/brushknight/mergefs/internal/adapters/http"
	"github.com/brushknight/mergefs/internal/adapters/mcp"
	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	canceljob "github.com/brushknight/mergefs/internal/ports/in/commands/cancel_job"
	movetofast "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	movetoslow "github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	"github.com/brushknight/mergefs/internal/ports/in/queries/drives"
	fileinfo "github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/health"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
	"github.com/brushknight/mergefs/internal/ports/in/usecases"
)

type moveRequest struct {
	Paths []string
	To    domain.Location
	Force bool
}

type fake struct {
	moves          []moveRequest
	states         []domain.JobState
	cancelledGroup int64
	search         string
}

// uc puts the fake behind the handler bundle; handlers the tools never call stay nil.
func (f *fake) uc() usecases.UseCases {
	return usecases.UseCases{
		Commands: usecases.Commands{
			MoveToFast: movetofast.HandlerFunc(func(ctx context.Context, c movetofast.Command) (in.MoveResult, error) {
				return f.Move(ctx, moveRequest{Paths: c.Paths, To: domain.Fast})
			}),
			MoveToSlow: movetoslow.HandlerFunc(func(ctx context.Context, c movetoslow.Command) (in.MoveResult, error) {
				return f.Move(ctx, moveRequest{Paths: c.Paths, To: domain.Slow, Force: c.Force})
			}),
			CancelJob: canceljob.HandlerFunc(func(ctx context.Context, c canceljob.Command) error {
				if c.Group > 0 {
					f.cancelledGroup = c.Group
					return nil
				}
				return f.CancelJob(ctx, c.ID)
			}),
		},
		Queries: usecases.Queries{
			Drives:   drives.HandlerFunc(func(ctx context.Context, _ drives.Query) ([]in.Drive, error) { return f.Drives(ctx) }),
			Tree:     tree.HandlerFunc(func(ctx context.Context, q tree.Query) (in.Tree, error) { return f.Tree(ctx, q.Path) }),
			FileInfo: fileinfo.HandlerFunc(func(ctx context.Context, q fileinfo.Query) (in.FileInfo, error) { return f.File(ctx, q.Path) }),
			Jobs: jobs.HandlerFunc(func(ctx context.Context, q jobs.Query) ([]domain.Job, error) {
				return f.Jobs(ctx, q.States, q.Limit)
			}),
			Search: search.HandlerFunc(func(_ context.Context, q search.Query) (in.Search, error) {
				f.search = fmt.Sprintf("%s %d", q.Text, q.Limit)
				return in.Search{Query: q.Text, Total: 1, Items: []in.SearchItem{{Name: "C0001.MP4", Path: "s/C0001.MP4", Kind: "file"}}}, nil
			}),
			Totals: totals.HandlerFunc(func(context.Context, totals.Query) (in.Totals, error) {
				return in.Totals{Counts: in.Counts{Files: 5}, Folders: 2}, nil
			}),
			Activity: activity.HandlerFunc(func(context.Context, activity.Query) (in.Activity, error) {
				return in.Activity{Moves: []in.Move{{ID: 1, To: domain.Slow, Files: 3, State: "running"}}}, nil
			}),
			Health: health.HandlerFunc(func(context.Context, health.Query) (in.Health, error) { return in.Health{OK: true}, nil }),
		},
	}
}

func (f *fake) Drives(context.Context) ([]in.Drive, error) {
	return []in.Drive{{Name: "fast", Total: 100, Used: 40, Free: 60}, {Name: "slow", Total: 1000}}, nil
}
func (f *fake) Tree(_ context.Context, p string) (in.Tree, error) {
	return in.Tree{Path: p, Entries: []in.Entry{{Name: "a.mov", Path: "a.mov", Kind: "file", OnFast: true}}}, nil
}
func (f *fake) File(_ context.Context, p string) (in.FileInfo, error) {
	if p == "missing" {
		return in.FileInfo{}, in.ErrNotFound
	}
	return in.FileInfo{Path: p, State: domain.StateReady, Blake3: "ab"}, nil
}
func (f *fake) Move(_ context.Context, r moveRequest) (in.MoveResult, error) {
	f.moves = append(f.moves, r)
	return in.MoveResult{Jobs: []int64{1}, Skipped: []in.Skipped{}}, nil
}
func (f *fake) Jobs(_ context.Context, st []domain.JobState, _ int) ([]domain.Job, error) {
	f.states = st
	return []domain.Job{{ID: 1, Kind: domain.JobToSlow, Path: "a.mov", State: domain.JobRunning, BytesDone: 5, BytesTotal: 10}}, nil
}
func (f *fake) CancelJob(_ context.Context, id int64) error {
	if id == 99 {
		return in.ErrFinished
	}
	return nil
}

type staticToken string

func (s staticToken) Valid(t string) bool { return t == string(s) }

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, url, tok string) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer{tok}}}, nil)
}

func setup(t *testing.T) (*fake, *httptest.Server) {
	f := &fake{}
	h := httpa.New(f.uc(), events.New(), staticToken("tok"), slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]http.Handler{"/mcp": mcp.Handler(f.uc(), "test")})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return f, srv
}

func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		return map[string]any{"text": res.Content[0].(*sdk.TextContent).Text}, true
	}
	b, _ := json.Marshal(res.StructuredContent)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m, false
}

func TestToolsNeedTheToken(t *testing.T) {
	_, srv := setup(t)
	if _, err := connect(t, srv.URL+"/mcp", "wrong"); err == nil {
		t.Fatal("connected with a wrong token")
	}
}

func TestTenToolsNoDelete(t *testing.T) {
	_, srv := setup(t)
	s, err := connect(t, srv.URL+"/mcp", "tok")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	sort.Strings(names)
	if got := strings.Join(names, " "); got != "activity cancel_job drives file_info jobs list move_to_fast move_to_slow search totals" {
		t.Fatalf("tools: %s", got)
	}
}

func TestToolCalls(t *testing.T) {
	f, srv := setup(t)
	s, err := connect(t, srv.URL+"/mcp", "tok")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if m, _ := call(t, s, "drives", nil); len(m["drives"].([]any)) != 2 {
		t.Fatalf("drives %v", m)
	}
	if m, _ := call(t, s, "list", map[string]any{"path": "shoot"}); m["path"] != "shoot" {
		t.Fatalf("list %v", m)
	}
	if m, _ := call(t, s, "file_info", map[string]any{"path": "a.mov"}); m["state"] != "ready" {
		t.Fatalf("file_info %v", m)
	}
	if m, isErr := call(t, s, "file_info", map[string]any{"path": "missing"}); !isErr || !strings.Contains(m["text"].(string), "not found") {
		t.Fatalf("missing file: %v", m)
	}
	call(t, s, "move_to_fast", map[string]any{"paths": []string{"a"}})
	call(t, s, "move_to_slow", map[string]any{"paths": []string{"b"}, "force": true})
	if len(f.moves) != 2 || f.moves[0].To != domain.Fast || f.moves[1].To != domain.Slow || !f.moves[1].Force {
		t.Fatalf("moves %+v", f.moves)
	}
	m, _ := call(t, s, "jobs", map[string]any{"state": "queued, running"})
	if len(m["jobs"].([]any)) != 1 || len(f.states) != 2 {
		t.Fatalf("jobs %v %v", m, f.states)
	}
	if m, isErr := call(t, s, "cancel_job", map[string]any{"id": 3}); isErr || m["cancelled"].(float64) != 3 {
		t.Fatalf("cancel %v", m)
	}
	if _, isErr := call(t, s, "cancel_job", map[string]any{"id": 99}); !isErr {
		t.Fatal("cancel of a finished job is not an error")
	}
	if m, isErr := call(t, s, "cancel_job", map[string]any{"group": 4}); isErr || m["cancelled_group"].(float64) != 4 || f.cancelledGroup != 4 {
		t.Fatalf("cancel a move %v", m)
	}
	if m, _ := call(t, s, "search", map[string]any{"q": "C00", "limit": 5}); m["total"].(float64) != 1 || f.search != "C00 5" {
		t.Fatalf("search %v %s", m, f.search)
	}
	if m, _ := call(t, s, "totals", nil); m["folders"].(float64) != 2 {
		t.Fatalf("totals %v", m)
	}
	if m, _ := call(t, s, "activity", nil); len(m["moves"].([]any)) != 1 {
		t.Fatalf("activity %v", m)
	}
}
