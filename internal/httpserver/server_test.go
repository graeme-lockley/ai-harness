package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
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
	snap := runtime.New("127.0.0.1:8741", 2, "/tmp/ai-harness-runs")
	snap.SetStore("/tmp/harness.db", nil, stubLister{ps: []project.Project{
		{ID: "u1", Name: "acme/tools", URL: "https://github.com/acme/tools", State: project.StateServing, Boards: []string{}},
	}})
	rec := get(t, httpserver.New(snap, nil), "/health")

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
	if h.Status != api.StatusOK || h.Listen != "127.0.0.1:8741" || h.Agents.Slots != 2 {
		t.Errorf("health = %+v", h)
	}
	if h.Agents.Running == nil || len(h.Agents.Running) != 0 {
		t.Errorf("agents.running = %v, want empty", h.Agents.Running)
	}
	if len(h.Projects) != 1 || h.Projects[0].Name != "acme/tools" {
		t.Errorf("projects = %+v", h.Projects)
	}
}

func TestGetHealth_StoreUnavailableIs503(t *testing.T) {
	snap := runtime.New("127.0.0.1:8741", 1, "")
	snap.SetStore("/tmp/harness.db", errors.New("cannot open"), nil)
	rec := get(t, httpserver.New(snap, nil), "/health")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var h api.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if h.Status != api.StatusUnavailable || h.Store.Error != "cannot open" {
		t.Errorf("health = %+v", h)
	}
}

func TestAddProject_CreatedAndExisting(t *testing.T) {
	snap := runtime.New("", 1, "")
	reg := &stubRegistrar{
		p:       project.Project{ID: "u1", Name: "acme/tools", URL: "https://github.com/acme/tools", State: project.StateServing, Boards: []string{"build.board.yaml"}},
		created: true,
	}
	srv := httpserver.New(snap, reg)

	rec := post(t, srv, "/projects", `{"url":"https://github.com/acme/tools.git"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if reg.got != "https://github.com/acme/tools.git" {
		t.Errorf("registrar got %q", reg.got)
	}
	var p api.Project
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.ID != "u1" || p.Name != "acme/tools" || len(p.Boards) != 1 {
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
		{"store unavailable", httpserver.New(runtime.New("", 1, ""), nil), `{"url":"x"}`, 503, "store_unavailable"},
		{"bad json", httpserver.New(runtime.New("", 1, ""), &stubRegistrar{}), `{`, 400, "invalid_request"},
		{"invalid url", httpserver.New(runtime.New("", 1, ""), &stubRegistrar{err: fmt.Errorf("%w: x", githubrepo.ErrInvalidURL)}), `{"url":"x"}`, 400, "invalid_url"},
		{"not harness", httpserver.New(runtime.New("", 1, ""), &stubRegistrar{err: fmt.Errorf("%w: x", project.ErrNotHarnessProject)}), `{"url":"x"}`, 422, "not_a_harness_project"},
		{"git", httpserver.New(runtime.New("", 1, ""), &stubRegistrar{err: fmt.Errorf("%w: x", project.ErrGit)}), `{"url":"x"}`, 502, "git_failed"},
		{"other", httpserver.New(runtime.New("", 1, ""), &stubRegistrar{err: errors.New("boom")}), `{"url":"x"}`, 500, "internal"},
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
