package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type stubLister struct{ ps []project.Project }

func (s stubLister) List(context.Context) ([]project.Project, error) { return s.ps, nil }

type stubRegistrar struct {
	p       project.Project
	created bool
	err     error
	got     string
}

func (s *stubRegistrar) Register(_ context.Context, url string) (project.Project, bool, error) {
	s.got = url
	return s.p, s.created, s.err
}

// newServer builds a server logging to logs, or discarding records when logs is nil.
func newServer(snap *runtime.Snapshot, reg httpserver.ProjectRegistrar, logs *bytes.Buffer) *httpserver.Server {
	if logs == nil {
		return httpserver.New(snap, reg, nil, logging.Discard())
	}
	return httpserver.New(snap, reg, nil, slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

func lastRecord(t *testing.T, logs *bytes.Buffer) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &rec); err != nil {
		t.Fatalf("bad record %q: %v", logs.String(), err)
	}
	return rec
}

func get(t *testing.T, srv *httpserver.Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func post(t *testing.T, srv *httpserver.Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return rec
}

func TestGetHealth_StoreOpen(t *testing.T) {
	snap := runtime.New("127.0.0.1:8741", 2, "/tmp/ai-harness-runs", "/tmp/ai-harness/logs/server.log")
	snap.SetStore("/tmp/harness.db", nil, stubLister{ps: []project.Project{
		{ID: "6e492a7c-bb12-46a1-bf88-c96427f02a33", Name: "acme/tools", URL: "https://github.com/acme/tools", State: project.StateServing, Boards: []string{}},
	}})
	var logs bytes.Buffer
	rec := get(t, newServer(snap, nil, &logs), "/health")

	if r := lastRecord(t, &logs); r["msg"] != "request" || r["level"] != "DEBUG" || r["method"] != "GET" ||
		r["path"] != "/health" || r["status"] != float64(200) || r["duration_ms"] == nil {
		t.Errorf("request record = %v", r)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var h api.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatalf("decode: %v\n%s", err, rec.Body.String())
	}
	if h.Status != api.HealthStatusOk || h.Listen != "127.0.0.1:8741" || h.Agents.Slots != 2 {
		t.Errorf("health = %+v", h)
	}
	if h.Agents.Running == nil || len(h.Agents.Running) != 0 {
		t.Errorf("agents.running = %v, want empty", h.Agents.Running)
	}
	if len(h.Projects) != 1 || h.Projects[0].Name != "acme/tools" {
		t.Errorf("projects = %+v", h.Projects)
	}
	if h.Logs.Server != "/tmp/ai-harness/logs/server.log" {
		t.Errorf("logs.server = %q", h.Logs.Server)
	}
}

func TestGetHealth_StoreUnavailableIs503(t *testing.T) {
	snap := runtime.New("127.0.0.1:8741", 1, "", "")
	snap.SetStore("/tmp/harness.db", errors.New("cannot open"), nil)
	rec := get(t, newServer(snap, nil, nil), "/health")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var h api.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if h.Status != api.HealthStatusUnavailable || h.Store.Error != "cannot open" {
		t.Errorf("health = %+v", h)
	}
}

func TestAddProject_CreatedAndExisting(t *testing.T) {
	snap := runtime.New("", 1, "", "")
	reg := &stubRegistrar{
		p:       project.Project{ID: "6e492a7c-bb12-46a1-bf88-c96427f02a33", Name: "acme/tools", URL: "https://github.com/acme/tools", State: project.StateServing, Boards: []string{"build.board.yaml"}},
		created: true,
	}
	var logs bytes.Buffer
	srv := newServer(snap, reg, &logs)

	rec := post(t, srv, "/projects", `{"url":"https://github.com/acme/tools.git"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if r := lastRecord(t, &logs); r["msg"] != "request" || r["level"] != "INFO" || r["method"] != "POST" ||
		r["path"] != "/projects" || r["status"] != float64(201) {
		t.Errorf("request record = %v", r)
	}
	if strings.Contains(logs.String(), "acme/tools.git") {
		t.Errorf("request body logged:\n%s", logs.String())
	}
	if reg.got != "https://github.com/acme/tools.git" {
		t.Errorf("registrar got %q", reg.got)
	}
	var p api.Project
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Id.String() != "6e492a7c-bb12-46a1-bf88-c96427f02a33" || p.Name != "acme/tools" || len(p.Boards) != 1 {
		t.Errorf("project = %+v", p)
	}

	reg.created = false
	if rec := post(t, srv, "/projects", `{"url":"https://github.com/acme/tools"}`); rec.Code != http.StatusOK {
		t.Fatalf("existing: status = %d", rec.Code)
	}
}

func TestAddProject_Errors(t *testing.T) {
	cases := []struct {
		name   string
		srv    *httpserver.Server
		body   string
		status int
		code   string
	}{
		{"store unavailable", newServer(runtime.New("", 1, "", ""), nil, nil), `{"url":"x"}`, 503, "store_unavailable"},
		{"bad json", newServer(runtime.New("", 1, "", ""), &stubRegistrar{}, nil), `{`, 400, "invalid_request"},
		{"invalid url", newServer(runtime.New("", 1, "", ""), &stubRegistrar{err: fmt.Errorf("%w: x", githubrepo.ErrInvalidURL)}, nil), `{"url":"x"}`, 400, "invalid_url"},
		{"not harness", newServer(runtime.New("", 1, "", ""), &stubRegistrar{err: fmt.Errorf("%w: x", project.ErrNotHarnessProject)}, nil), `{"url":"x"}`, 422, "not_a_harness_project"},
		{"invalid config", newServer(runtime.New("", 1, "", ""), &stubRegistrar{err: fmt.Errorf("%w: x", project.ErrInvalidConfig)}, nil), `{"url":"x"}`, 422, "invalid_harness_config"},
		{"git", newServer(runtime.New("", 1, "", ""), &stubRegistrar{err: fmt.Errorf("%w: x", project.ErrGit)}, nil), `{"url":"x"}`, 502, "git_failed"},
		{"other", newServer(runtime.New("", 1, "", ""), &stubRegistrar{err: errors.New("boom")}, nil), `{"url":"x"}`, 500, "internal"},
	}
	for _, tc := range cases {
		rec := post(t, tc.srv, "/projects", tc.body)
		if rec.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, rec.Code, tc.status)
			continue
		}
		var e api.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
			t.Errorf("%s: body = %s", tc.name, rec.Body.String())
		}
	}
}

type stubBoards struct {
	pbs []project.ProjectBoards
	err error
}

func (s stubBoards) Boards(context.Context) ([]project.ProjectBoards, error) { return s.pbs, s.err }

func getBoards(t *testing.T, boards httpserver.BoardLister) *httptest.ResponseRecorder {
	t.Helper()
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, boards, logging.Discard())
	return get(t, srv, "/boards")
}

func TestGetBoards(t *testing.T) {
	data := testgit.HarnessFiles[".ai-harness/boards/build.board.yaml"] +
		"  - id: implement\n    wip: 2\n    action: { type: agent }\n" +
		"    gates:\n      - { id: unit, type: command }\n    publish: { type: land }\n  - id: archive\n"
	valid, errs := board.ParseBoard("build", []byte(data))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "build", Priority: 2}, Board: valid},
			{Ref: board.BoardRef{ID: "ideas", Priority: 1}, Errors: []string{`entry "x" is not a column of this board`}},
		},
	}}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Id.String() != id || snap.Projects[0].Name != "acme/tools" {
		t.Fatalf("projects = %+v", snap.Projects)
	}
	b := snap.Projects[0].Boards
	if len(b) != 2 || b[0].State != api.BoardStateValid || b[0].Entry != "intake" || b[0].Priority != 2 || len(b[0].Columns) != 3 {
		t.Fatalf("boards = %+v", b)
	}
	intake, impl, archive := b[0].Columns[0], b[0].Columns[1], b[0].Columns[2]
	if intake.Wip != nil || intake.Action != api.ColumnActionHuman || len(intake.Ready) != 0 {
		t.Errorf("intake = %+v", intake)
	}
	if impl.Wip == nil || *impl.Wip != 2 || impl.Action != api.ColumnActionAgent || impl.Publish != api.ColumnPublishLand ||
		len(impl.Gates) != 1 || impl.Gates[0] != "unit" {
		t.Errorf("implement = %+v", impl)
	}
	if archive.Action != "" || archive.Publish != "" {
		t.Errorf("archive = %+v", archive)
	}
	if b[1].State != api.BoardStateInvalid || len(b[1].Errors) != 1 || len(b[1].Columns) != 0 || b[1].Entry != "" {
		t.Errorf("invalid board = %+v", b[1])
	}
	for _, want := range []string{`"closed": []`, `"stranded": []`, `"wip": null`, `"ready": []`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body missing %s", want)
		}
	}
}

func TestGetBoards_StoreUnavailable(t *testing.T) {
	for name, boards := range map[string]httpserver.BoardLister{
		"not open":    nil,
		"read failed": stubBoards{err: errors.New("database is locked")},
	} {
		rec := getBoards(t, boards)
		var e api.Error
		if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "store_unavailable" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestGetBoards_NoProjects(t *testing.T) {
	rec := getBoards(t, stubBoards{})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"projects": []`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}
