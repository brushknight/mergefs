package mcp_test

import (
	"context"
	"encoding/json"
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
)

type fake struct {
	in.Storage // methods not used here panic
	moves      []in.MoveRequest
	states     []domain.JobState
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
func (f *fake) Move(_ context.Context, r in.MoveRequest) (in.MoveResult, error) {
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
	h := httpa.New(f, events.New(), "tok", slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]http.Handler{"/mcp": mcp.Handler(f, "test")})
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

func TestSevenToolsNoDelete(t *testing.T) {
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
	if got := strings.Join(names, " "); got != "cancel_job drives file_info jobs list move_to_fast move_to_slow" {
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
}
