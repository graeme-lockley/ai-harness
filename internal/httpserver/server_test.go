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
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/template"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

type stubLister struct{ ps []project.Project }

func (s stubLister) List(context.Context) ([]project.Project, error) { return s.ps, nil }

type stubRegistrar struct {
	p          project.Project
	created    bool
	err        error
	got        string
	refreshGot string
	refreshErr error
}

func (s *stubRegistrar) Register(_ context.Context, url string) (project.Project, bool, error) {
	s.got = url
	return s.p, s.created, s.err
}

func (s *stubRegistrar) Refresh(_ context.Context, projectName string) (string, error) {
	s.refreshGot = projectName
	return "/repos/" + projectName, s.refreshErr
}

// newServer builds a server logging to logs, or discarding records when logs is nil.
func newServer(snap *runtime.Snapshot, reg httpserver.ProjectRegistrar, logs *bytes.Buffer) *httpserver.Server {
	if logs == nil {
		return httpserver.New(snap, reg, nil, nil, logging.Discard())
	}
	return httpserver.New(snap, reg, nil, nil, slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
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

type stubInspector struct {
	out project.ProjectInspect
	err error
	got string
}

func (s *stubInspector) Inspect(_ context.Context, rawURL string) (project.ProjectInspect, error) {
	s.got = rawURL
	return s.out, s.err
}

func newInspectServer(insp httpserver.ProjectInspector, logs *bytes.Buffer) *httpserver.Server {
	srv := newServer(runtime.New("", 1, "", ""), nil, logs)
	srv.SetProjectInspector(insp)
	return srv
}

func inspectRecord(t *testing.T, logs *bytes.Buffer, msg string) map[string]any {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			return rec
		}
	}
	t.Fatalf("no %q record in:\n%s", msg, logs.String())
	return nil
}

func TestInspectProject(t *testing.T) {
	cases := []struct {
		name       string
		out        project.ProjectInspect
		wantReg    bool
		wantMain   bool
		wantHarn   string
		wantErrors int
		wantProj   bool
		wantBoards []string
	}{
		{
			name: "addable valid",
			out: project.ProjectInspect{URL: "https://github.com/acme/tools", Name: "acme/tools", Main: true,
				Harness: "valid", Errors: []string{}},
			wantMain: true, wantHarn: "valid",
		},
		{
			name: "registered invalid harness",
			out: project.ProjectInspect{URL: "https://github.com/acme/tools", Name: "acme/tools", Registered: true,
				Main: true, Harness: "invalid", Errors: []string{"harness.yaml: bad"},
				Project: &project.Project{ID: "6e492a7c-bb12-46a1-bf88-c96427f02a33", Name: "acme/tools",
					URL: "https://github.com/acme/tools", Position: 2, State: project.StateError, Boards: []string{"build"}}},
			wantReg: true, wantMain: true, wantHarn: "invalid", wantErrors: 1, wantProj: true, wantBoards: []string{"build"},
		},
		{
			name: "registered empty boards",
			out: project.ProjectInspect{URL: "https://github.com/acme/tools", Name: "acme/tools", Registered: true,
				Harness: "missing", Errors: []string{},
				Project: &project.Project{ID: "6e492a7c-bb12-46a1-bf88-c96427f02a33", Name: "acme/tools",
					URL: "https://github.com/acme/tools", State: project.StateServing}},
			wantReg: true, wantHarn: "missing", wantProj: true, wantBoards: []string{},
		},
		{
			name: "missing harness no main",
			out: project.ProjectInspect{URL: "https://github.com/acme/tools", Name: "acme/tools",
				Harness: "missing", Errors: nil},
			wantHarn: "missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			insp := &stubInspector{out: tc.out}
			var logs bytes.Buffer
			srv := newInspectServer(insp, &logs)
			rec := post(t, srv, "/projects/inspect", `{"url":"  https://github.com/acme/tools.git/  "}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
			}
			if insp.got != "https://github.com/acme/tools.git/" {
				t.Errorf("inspected %q, want trimmed URL", insp.got)
			}
			var raw map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			errs, ok := raw["errors"].([]any)
			if !ok || len(errs) != tc.wantErrors {
				t.Errorf("errors = %#v, want non-null %d items", raw["errors"], tc.wantErrors)
			}
			if _, present := raw["project"]; present != tc.wantProj {
				t.Errorf("project present = %v, want %v: %s", present, tc.wantProj, rec.Body.String())
			}
			var got api.ProjectInspect
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Url != tc.out.URL || got.Name != tc.out.Name || got.Registered != tc.wantReg ||
				got.Main != tc.wantMain || string(got.Harness) != tc.wantHarn {
				t.Errorf("response = %+v", got)
			}
			if tc.wantProj {
				if got.Project == nil || got.Project.Id.String() != tc.out.Project.ID ||
					!reflect.DeepEqual(got.Project.Boards, tc.wantBoards) {
					t.Errorf("project = %+v, want boards %v", got.Project, tc.wantBoards)
				}
				if tc.out.Project.Position == 2 && (got.Project.Position != 2 || got.Project.State != api.ProjectStateError) {
					t.Errorf("project position/state = %+v", got.Project)
				}
			}
			if r := inspectRecord(t, &logs, "project inspected"); r["level"] != "INFO" || r["project"] != "acme/tools" ||
				r["registered"] != tc.wantReg || r["main"] != tc.wantMain || r["harness"] != tc.wantHarn {
				t.Errorf("inspect record = %v", r)
			}
			if strings.Contains(logs.String(), "acme/tools.git") {
				t.Errorf("raw request URL logged:\n%s", logs.String())
			}
		})
	}
}

func TestInspectProject_Errors(t *testing.T) {
	const credentials = "https://bot:ghp_secret@github.com/acme/tools.git"
	inspErr := func(err error) *stubInspector { return &stubInspector{err: err} }
	cases := []struct {
		name      string
		insp      httpserver.ProjectInspector
		body      string
		status    int
		code      string
		message   string
		warnField string
	}{
		{"bad json", &stubInspector{}, `{`, 400, "invalid_request", `body must be JSON {"url": "..."}`, ""},
		{"unknown shape", &stubInspector{}, `[]`, 400, "invalid_request", `body must be JSON {"url": "..."}`, ""},
		{"blank url", &stubInspector{}, `{"url":"   "}`, 400, "invalid_request", "url is required", ""},
		{"store unavailable", nil, `{"url":"https://github.com/acme/tools"}`, 503, "store_unavailable", "the store is not open", ""},
		{"invalid url", inspErr(fmt.Errorf("%w: bad %s", githubrepo.ErrInvalidURL, credentials)),
			`{"url":"https://bot:ghp_secret@github.com/acme/tools"}`, 400, "invalid_url", "github.com/acme/tools", "url"},
		{"git failed", inspErr(fmt.Errorf("%w: acme/tools: fatal: '%s'", project.ErrGit, credentials)),
			`{"url":"https://github.com/acme/tools"}`, 502, "git_failed", "github.com/acme/tools.git", "project"},
		{"internal", inspErr(errors.New("boom " + credentials)),
			`{"url":"https://github.com/acme/tools"}`, 500, "internal", "github.com/acme/tools.git", "project"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			srv := newInspectServer(tc.insp, &logs)
			rec := post(t, srv, "/projects/inspect", tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tc.status, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code ||
				!strings.Contains(e.Error.Message, tc.message) {
				t.Errorf("body = %s, want code %s message %q", rec.Body.String(), tc.code, tc.message)
			}
			if strings.Contains(rec.Body.String(), "ghp_secret") || strings.Contains(rec.Body.String(), "bot:") {
				t.Errorf("credentials echoed: %s", rec.Body.String())
			}
			if strings.Contains(logs.String(), "ghp_secret") || strings.Contains(logs.String(), "bot:") {
				t.Errorf("credentials logged:\n%s", logs.String())
			}
			if tc.warnField != "" {
				r := inspectRecord(t, &logs, "project inspection failed")
				if r["level"] != "WARN" || r[tc.warnField] == "" || r["err"] == nil {
					t.Errorf("failure record = %v", r)
				}
				if tc.warnField == "project" && r["project"] != "acme/tools" {
					t.Errorf("project field = %v", r["project"])
				}
				if tc.warnField == "url" && r["url"] != "https://github.com/acme/tools" {
					t.Errorf("url field = %v", r["url"])
				}
			}
		})
	}
}

func TestRefreshProject(t *testing.T) {
	reg := &stubRegistrar{}
	var logs bytes.Buffer
	srv := newServer(runtime.New("", 1, "", ""), reg, &logs)
	rec := post(t, srv, "/projects/refresh?project=%20acme%2Ftools%20", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if reg.refreshGot != "acme/tools" {
		t.Errorf("refresh got %q, want %q", reg.refreshGot, "acme/tools")
	}
	if r := lastRecord(t, &logs); r["msg"] != "request" || r["level"] != "INFO" || r["method"] != "POST" ||
		r["path"] != "/projects/refresh" || r["status"] != float64(204) {
		t.Errorf("request record = %v", r)
	}
}

func TestRefreshProject_Errors(t *testing.T) {
	const credentials = "https://bot:ghp_secret@github.com/acme/tools.git"
	cases := []struct {
		name   string
		srv    *httpserver.Server
		query  string
		status int
		code   string
		body   string
	}{
		{"store unavailable", newServer(runtime.New("", 1, "", ""), nil, nil), "?project=acme%2Ftools", 503, "store_unavailable", ""},
		{"missing project", newServer(runtime.New("", 1, "", ""), &stubRegistrar{}, nil), "", 400, "invalid_request", ""},
		{"blank project", newServer(runtime.New("", 1, "", ""), &stubRegistrar{}, nil), "?project=%20", 400, "invalid_request", ""},
		{"unknown project", newServer(runtime.New("", 1, "", ""), &stubRegistrar{refreshErr: fmt.Errorf("%w: acme/tools is not registered", project.ErrUnknownProject)}, nil), "?project=acme%2Ftools", 404, "unknown_project", ""},
		{"git failed", newServer(runtime.New("", 1, "", ""), &stubRegistrar{refreshErr: fmt.Errorf("%w: acme/tools: fatal: unable to access '%s'", project.ErrGit, credentials)}, nil), "?project=acme%2Ftools", 502, "git_failed", "github.com/acme/tools.git"},
		{"store error", newServer(runtime.New("", 1, "", ""), &stubRegistrar{refreshErr: errors.New("boom")}, nil), "?project=acme%2Ftools", 503, "store_unavailable", "boom"},
	}
	for _, tc := range cases {
		rec := post(t, tc.srv, "/projects/refresh"+tc.query, "")
		if rec.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.name, rec.Code, tc.status)
			continue
		}
		var e api.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
			t.Errorf("%s: body = %s", tc.name, rec.Body.String())
			continue
		}
		if strings.Contains(rec.Body.String(), "ghp_secret") || strings.Contains(rec.Body.String(), "bot:") {
			t.Errorf("%s: credentials echoed: %s", tc.name, rec.Body.String())
		}
		if tc.body != "" && (!strings.Contains(e.Error.Message, tc.body) || !strings.Contains(rec.Body.String(), tc.body)) {
			t.Errorf("%s: body = %s, want %q", tc.name, rec.Body.String(), tc.body)
		}
	}
}

type stubBoards struct {
	pbs []project.ProjectBoards
	err error
}

func (s stubBoards) Boards(context.Context) ([]project.ProjectBoards, error) { return s.pbs, s.err }

func getBoards(t *testing.T, boards httpserver.BoardLister, cs httpserver.CardService) *httptest.ResponseRecorder {
	t.Helper()
	return getBoardsAt(t, "/boards", boards, cs)
}

func getBoardsAt(t *testing.T, path string, boards httpserver.BoardLister, cs httpserver.CardService) *httptest.ResponseRecorder {
	t.Helper()
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, boards, cs, logging.Discard())
	return get(t, srv, path)
}

func TestGetBoards(t *testing.T) {
	data := testgit.HarnessFiles[".ai-harness/boards/build.board.yaml"] + `
  - id: implement
    description: "Build the card."
    wip: 2
    action:
      type: agent
      description: "The build agent works the card."
      prompt: p.md
      budget: 30m
      attempts: 2
      escalation:
        - { attempts: 1, model: fast, description: "Fast first." }
        - { model: reasoning }
    gates:
      - { id: shape, type: card, description: "The card is complete.", require: { fields: [estimate], closed: [depends_on] } }
      - { id: unit, type: command, description: "Tests pass.", run: go test, timeout: 10m }
      - { id: fidelity, type: llm, description: "Review fidelity.", model: strong, prompt: v.md }
    publish: { type: land, description: "Land: fast-forward main.", timeout: 10m }
    rework: { column: intake }
    next:
      - { column: archive, when: "{{facts.ok}}" }
      - { column: closed }
  - id: archive
`
	valid, errs := board.ParseBoard("build", []byte(data))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	cs := &stubCards{positions: map[string]cards.Positions{
		"build": {
			{Column: "intake", SubColumn: "ready"}: {{ID: "c1", Title: "One", Priority: "high", Attempts: 1, Awaiting: "action",
				Running: "unit", Facts: map[string]any{"pr": "7"},
				LastRun: &cards.RefRun{ID: "r1", Column: "intake", Step: "action", Kind: "action", Attempt: 2,
					StartedAt: "2026-12-20T09:00:00Z", EndedAt: "2026-12-20T09:05:00Z", Outcome: "ok", Model: "litellm/auto"}}, {ID: "c2"}},
			{Column: "implement", SubColumn: "doing"}: {{ID: "c3", Failed: true}, {ID: "c4"}},
			{Column: cards.Draft}:                     {{ID: "d1"}},
			{Column: cards.Closed}:                    {{ID: "x1"}},
			{Column: cards.Stranded}:                  {{ID: "s1"}},
		},
		"ideas": {{Column: cards.Draft}: {{ID: "d2"}}},
	}, seq: 42}
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards: []board.Loaded{
			{Ref: board.BoardRef{ID: "build", Priority: 2}, Board: valid},
			{Ref: board.BoardRef{ID: "ideas", Priority: 1}, Errors: []string{`entry "x" is not a column of this board`}},
		},
	}}}, cs)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Seq != 42 || len(snap.Projects) != 1 || snap.Projects[0].Id.String() != id || snap.Projects[0].Name != "acme/tools" {
		t.Fatalf("projects = %+v", snap.Projects)
	}
	b := snap.Projects[0].Boards
	if len(b) != 2 || b[0].State != api.BoardStateValid || b[0].Entry != "intake" || b[0].Priority != 2 || len(b[0].Columns) != 3 {
		t.Fatalf("boards = %+v", b)
	}
	intake, impl, archive := b[0].Columns[0], b[0].Columns[1], b[0].Columns[2]
	if intake.Wip != nil || intake.Action != api.ColumnActionHuman || len(intake.Ready) != 2 || intake.Ready[1].Id != "c2" {
		t.Errorf("intake = %+v", intake)
	}
	if intake.Rework != "" || impl.Rework != "intake" || archive.Rework != "" {
		t.Errorf("rework: intake %q implement %q archive %q", intake.Rework, impl.Rework, archive.Rework)
	}
	if len(impl.Doing) != 2 || impl.Doing[0].Id != "c3" || !impl.Doing[0].Failed || intake.Ready[0].Failed || len(impl.Ready) != 0 {
		t.Errorf("implement cards = %+v", impl)
	}
	want := api.CardRef{Id: "c1", Title: "One", Priority: api.CardRefPriorityHigh, Attempts: 1, Awaiting: "action", Running: "unit",
		Facts: map[string]any{"pr": "7"}, DependsOn: []string{}, WaitingOn: []string{}, Children: []api.CardSummary{},
		LastRun: &api.CardRefRun{Id: "r1", Column: "intake", Step: "action", Kind: api.CardRefRunKindAction, Attempt: 2,
			StartedAt: "2026-12-20T09:00:00Z", EndedAt: "2026-12-20T09:05:00Z", Outcome: "ok", Model: "litellm/auto"}}
	if !reflect.DeepEqual(intake.Ready[0], want) || intake.Ready[1].Facts == nil {
		t.Errorf("card refs = %+v", intake.Ready)
	}
	if intake.Ready[1].LastRun != nil {
		t.Errorf("a never-run ref carries last_run: %+v", intake.Ready[1].LastRun)
	}
	var raw struct {
		Projects []struct {
			Boards []struct {
				Columns []struct {
					Ready []map[string]any `json:"ready"`
				} `json:"columns"`
			} `json:"boards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	ready := raw.Projects[0].Boards[0].Columns[0].Ready
	run, ok := ready[0]["last_run"].(map[string]any)
	if !ok {
		t.Fatalf("c1 has no last_run: %v", ready[0])
	}
	for _, key := range []string{"summary", "log", "exit_code"} {
		if _, ok := run[key]; ok {
			t.Errorf("last_run leaks %q: %v", key, run)
		}
	}
	if _, ok := ready[1]["last_run"]; ok {
		t.Errorf("a never-run ref serialised last_run: %v", ready[1])
	}
	if intake.Full || !impl.Full || archive.Full {
		t.Errorf("full: intake %v implement %v archive %v", intake.Full, impl.Full, archive.Full)
	}
	if len(b[0].Draft) != 1 || b[0].Draft[0].Id != "d1" || len(b[0].Closed) != 1 ||
		len(b[0].Stranded) != 1 || b[0].Stranded[0].Id != "s1" {
		t.Errorf("holding columns = %+v %+v %+v", b[0].Draft, b[0].Closed, b[0].Stranded)
	}
	if len(b[1].Draft) != 1 || b[1].Draft[0].Id != "d2" {
		t.Errorf("invalid board keeps its drafts visible: %+v", b[1].Draft)
	}
	if impl.Wip == nil || *impl.Wip != 2 || impl.Action != api.ColumnActionAgent || impl.Publish != api.ColumnPublishLand ||
		!reflect.DeepEqual(impl.Gates, []string{"shape", "unit", "fidelity"}) {
		t.Errorf("implement = %+v", impl)
	}
	if archive.Action != "" || archive.Publish != "" {
		t.Errorf("archive = %+v", archive)
	}
	if intake.Definition.Description != "" || intake.Definition.Action == nil ||
		intake.Definition.Action.Type != api.ColumnDefinitionActionTypeHuman ||
		len(intake.Definition.Gates) != 0 || len(intake.Definition.Next) != 0 ||
		intake.Definition.Publish != nil || intake.Definition.Rework != nil {
		t.Errorf("intake definition = %+v", intake.Definition)
	}
	wantImpl := api.ColumnDefinition{
		Description: "Build the card.",
		Action: &api.ColumnDefinitionAction{
			Description: "The build agent works the card.",
			Type:        api.ColumnDefinitionActionTypeAgent,
			Prompt:      "p.md",
			Budget:      "30m",
			Attempts:    2,
			Escalation: []api.ColumnDefinitionEscalation{
				{Attempts: 1, Model: "fast", Description: "Fast first."},
				{Model: "reasoning"},
			},
		},
		Gates: []api.ColumnDefinitionGate{
			{Id: "shape", Type: api.ColumnDefinitionGateTypeCard, Description: "The card is complete.",
				Require: &api.ColumnDefinitionRequire{
					Header: []string{}, Fields: []string{"estimate"}, Sections: []string{}, Checklists: []string{},
					Closed: []string{"depends_on"}, Resolved: []string{},
				}},
			{Id: "unit", Type: api.ColumnDefinitionGateTypeCommand, Description: "Tests pass.", Run: "go test", Timeout: "10m"},
			{Id: "fidelity", Type: api.ColumnDefinitionGateTypeLlm, Description: "Review fidelity.", Model: "strong", Prompt: "v.md"},
		},
		Publish: &api.ColumnDefinitionPublish{
			Description: "Land: fast-forward main.", Type: api.ColumnDefinitionPublishTypeLand, Timeout: "10m",
		},
		Rework: &api.ColumnDefinitionRework{Column: "intake", Limit: 1},
		Next: []api.ColumnDefinitionNext{
			{Column: "archive", When: "{{facts.ok}}"},
			{Column: "closed"},
		},
	}
	if !reflect.DeepEqual(impl.Definition, wantImpl) {
		t.Errorf("implement definition = %+v\nwant %+v", impl.Definition, wantImpl)
	}
	if !reflect.DeepEqual(archive.Definition, api.ColumnDefinition{
		Gates: []api.ColumnDefinitionGate{}, Next: []api.ColumnDefinitionNext{},
	}) {
		t.Errorf("archive definition = %+v", archive.Definition)
	}
	if b[1].State != api.BoardStateInvalid || len(b[1].Errors) != 1 || len(b[1].Columns) != 0 || b[1].Entry != "" {
		t.Errorf("invalid board = %+v", b[1])
	}
	for _, want := range []string{`"wip": null`, `"ready": []`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body missing %s", want)
		}
	}
}

func TestBoardSnapshot_ServesChildrenClosed(t *testing.T) {
	const src = `id: b
version: 1
entry: waiting
columns:
  - id: waiting
    gates:
      - { id: children-closed, type: card, require: { children_closed: true } }
      - { id: shape, type: card, require: { sections: [Scope] } }
`
	b, errs := board.ParseBoard("b", []byte(src))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "b", Priority: 1}, Board: b}},
	}}}, &stubCards{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	gates := snap.Projects[0].Boards[0].Columns[0].Definition.Gates
	if len(gates) != 2 || gates[0].Require == nil || gates[1].Require == nil {
		t.Fatalf("gates = %+v", gates)
	}
	if !gates[0].Require.ChildrenClosed {
		t.Errorf("children-closed require = %+v, want ChildrenClosed true", gates[0].Require)
	}
	if gates[1].Require.ChildrenClosed {
		t.Errorf("shape require = %+v, want ChildrenClosed false", gates[1].Require)
	}
	var raw struct {
		Projects []struct {
			Boards []struct {
				Columns []struct {
					Definition struct {
						Gates []struct {
							Id      string         `json:"id"`
							Require map[string]any `json:"require"`
						} `json:"gates"`
					} `json:"definition"`
				} `json:"columns"`
			} `json:"boards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	rawGates := raw.Projects[0].Boards[0].Columns[0].Definition.Gates
	if rawGates[0].Require["children_closed"] != true {
		t.Errorf("children-closed raw require = %v", rawGates[0].Require)
	}
	if _, ok := rawGates[1].Require["children_closed"]; ok {
		t.Errorf("false children_closed serialized: %v", rawGates[1].Require)
	}
}

func TestColumnRequireHeader(t *testing.T) {
	const src = `id: b
version: 1
entry: shape
columns:
  - id: shape
    gates:
      - { id: titled, type: card, require: { header: [title] } }
      - { id: plain, type: card, require: { sections: [Scope] } }
`
	b, errs := board.ParseBoard("b", []byte(src))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "b", Priority: 1}, Board: b}},
	}}}, &stubCards{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	gates := snap.Projects[0].Boards[0].Columns[0].Definition.Gates
	if len(gates) != 2 || gates[0].Require == nil || gates[1].Require == nil {
		t.Fatalf("gates = %+v", gates)
	}
	if !reflect.DeepEqual(gates[0].Require.Header, []string{"title"}) {
		t.Errorf("titled require header = %v", gates[0].Require.Header)
	}
	if gates[1].Require.Header == nil || len(gates[1].Require.Header) != 0 {
		t.Errorf("plain require header = %#v, want non-nil empty", gates[1].Require.Header)
	}
	var raw struct {
		Projects []struct {
			Boards []struct {
				Columns []struct {
					Definition struct {
						Gates []struct {
							Require map[string]any `json:"require"`
						} `json:"gates"`
					} `json:"definition"`
				} `json:"columns"`
			} `json:"boards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	rawGates := raw.Projects[0].Boards[0].Columns[0].Definition.Gates
	if list, ok := rawGates[0].Require["header"].([]any); !ok || len(list) != 1 || list[0] != "title" {
		t.Errorf("titled raw header = %v", rawGates[0].Require["header"])
	}
	if list, ok := rawGates[1].Require["header"].([]any); !ok || len(list) != 0 {
		t.Errorf("plain raw header = %v", rawGates[1].Require["header"])
	}
}

func TestBoardSnapshot_ColumnDefinitionOmissions(t *testing.T) {
	const src = `id: b
version: 1
entry: bare
columns:
  - id: bare
  - id: cmd
    wip: 1
    action: { type: command, run: make, timeout: 5m, attempts: 3 }
    gates:
      - { id: sign, type: human, prompt: "ok?" }
      - { id: all, type: card, require: { fields: [estimate], sections: [Scope], checklists: [Tasks], closed: [depends_on], resolved: [other_card] } }
    publish: { type: command, run: ship.sh, prompt: p.md, timeout: 2m }
`
	b, errs := board.ParseBoard("b", []byte(src))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "b", Priority: 1}, Board: b}},
	}}}, &stubCards{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	cols := snap.Projects[0].Boards[0].Columns
	if len(cols) != 2 {
		t.Fatalf("columns = %+v", cols)
	}
	bare, cmd := cols[0].Definition, cols[1].Definition
	if !reflect.DeepEqual(bare, api.ColumnDefinition{
		Gates: []api.ColumnDefinitionGate{}, Next: []api.ColumnDefinitionNext{},
	}) {
		t.Errorf("bare definition = %+v", bare)
	}
	wantCmd := api.ColumnDefinition{
		Action: &api.ColumnDefinitionAction{
			Type: api.ColumnDefinitionActionTypeCommand, Run: "make", Timeout: "5m", Attempts: 3,
		},
		Gates: []api.ColumnDefinitionGate{
			{Id: "sign", Type: api.ColumnDefinitionGateTypeHuman, Prompt: "ok?"},
			{Id: "all", Type: api.ColumnDefinitionGateTypeCard, Require: &api.ColumnDefinitionRequire{
				Header: []string{}, Fields: []string{"estimate"}, Sections: []string{"Scope"}, Checklists: []string{"Tasks"},
				Closed: []string{"depends_on"}, Resolved: []string{"other_card"},
			}},
		},
		Publish: &api.ColumnDefinitionPublish{
			Type: api.ColumnDefinitionPublishTypeCommand, Run: "ship.sh", Prompt: "p.md", Timeout: "2m",
		},
		Next: []api.ColumnDefinitionNext{},
	}
	if !reflect.DeepEqual(cmd, wantCmd) {
		t.Errorf("cmd definition = %+v\nwant %+v", cmd, wantCmd)
	}
	var raw struct {
		Projects []struct {
			Boards []struct {
				Columns []struct {
					Id         string         `json:"id"`
					Definition map[string]any `json:"definition"`
				} `json:"columns"`
			} `json:"boards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	rawCols := raw.Projects[0].Boards[0].Columns
	bareRaw := rawCols[0].Definition
	if len(bareRaw) != 2 {
		t.Errorf("bare raw definition keys = %v", bareRaw)
	}
	for _, key := range []string{"description", "action", "publish", "rework"} {
		if _, ok := bareRaw[key]; ok {
			t.Errorf("bare definition has %q: %v", key, bareRaw)
		}
	}
	if gates, ok := bareRaw["gates"].([]any); !ok || len(gates) != 0 {
		t.Errorf("bare gates = %v", bareRaw["gates"])
	}
	if next, ok := bareRaw["next"].([]any); !ok || len(next) != 0 {
		t.Errorf("bare next = %v", bareRaw["next"])
	}
	compact := func(v any) string {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(buf.String())
	}
	if got := compact(bareRaw); got != `{"gates":[],"next":[]}` {
		t.Errorf("bare raw definition = %s", got)
	}
	if _, ok := bareRaw["description"]; ok {
		t.Errorf("bare definition has description: %v", bareRaw)
	}
	cmdRaw := rawCols[1].Definition
	if _, ok := cmdRaw["description"]; ok {
		t.Errorf("cmd definition has description: %v", cmdRaw)
	}
	if _, ok := cmdRaw["rework"]; ok {
		t.Errorf("cmd definition has rework: %v", cmdRaw)
	}
	actionRaw := cmdRaw["action"].(map[string]any)
	for _, key := range []string{"description", "prompt", "budget", "escalation"} {
		if _, ok := actionRaw[key]; ok {
			t.Errorf("command action has %q: %v", key, actionRaw)
		}
	}
	gatesRaw := cmdRaw["gates"].([]any)
	signRaw := gatesRaw[0].(map[string]any)
	for _, key := range []string{"description", "run", "timeout", "model", "require"} {
		if _, ok := signRaw[key]; ok {
			t.Errorf("human gate has %q: %v", key, signRaw)
		}
	}
	allRaw := gatesRaw[1].(map[string]any)
	requireRaw := allRaw["require"].(map[string]any)
	if len(requireRaw) != 6 {
		t.Errorf("require keys = %v", requireRaw)
	}
	if list, ok := requireRaw["header"].([]any); !ok || len(list) != 0 {
		t.Errorf("require header = %v", requireRaw["header"])
	}
	for _, key := range []string{"fields", "sections", "checklists", "closed", "resolved"} {
		if list, ok := requireRaw[key].([]any); !ok || len(list) != 1 {
			t.Errorf("require %s = %v", key, requireRaw[key])
		}
	}
	publishRaw := cmdRaw["publish"].(map[string]any)
	if _, ok := publishRaw["description"]; ok {
		t.Errorf("command publish has description: %v", publishRaw)
	}
}

func TestBoards_DependsOnAndWaitingOn(t *testing.T) {
	b, errs := board.ParseBoard("b", []byte("id: b\nversion: 1\nentry: a\ncolumns:\n  - id: a\n"))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	cs := &stubCards{positions: map[string]cards.Positions{
		"b": {
			{Column: "a", SubColumn: "doing"}: {{ID: "c1", DependsOn: []string{"dep1", "dep2"}, WaitingOn: []string{"dep2"}, WaitingReason: "failed dependency dep2"}},
			{Column: "a", SubColumn: "ready"}: {{ID: "c2"}},
		},
	}}
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "b", Priority: 1}, Board: b}},
	}}}, cs)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	ref := snap.Projects[0].Boards[0].Columns[0].Doing[0]
	if len(ref.DependsOn) != 2 || ref.DependsOn[1] != "dep2" || len(ref.WaitingOn) != 1 || ref.WaitingOn[0] != "dep2" ||
		ref.WaitingReason != "failed dependency dep2" {
		t.Errorf("card ref = %+v", ref)
	}
	plain := snap.Projects[0].Boards[0].Columns[0].Ready[0]
	if plain.Id != "c2" || plain.WaitingReason != "" {
		t.Errorf("plain card ref = %+v", plain)
	}
	if !strings.Contains(rec.Body.String(), `"depends_on": [`) || !strings.Contains(rec.Body.String(), `"waiting_on": [`) ||
		!strings.Contains(rec.Body.String(), `"waiting_reason": "failed dependency dep2"`) ||
		!strings.Contains(rec.Body.String(), `"waiting_reason": ""`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestBoards_ServesColumnWaitDefinition(t *testing.T) {
	b, errs := board.ParseBoard("b", []byte(`id: b
version: 1
entry: plan
columns:
  - id: plan
    wait: { published: [depends_on, relates_to] }
  - id: plain
`))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	const id = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	cs := &stubCards{positions: map[string]cards.Positions{
		"b": {{Column: "plan", SubColumn: "ready"}: {
			{ID: "held", WaitingToStart: true},
			{ID: "free", WaitingToStart: false},
		}},
	}}
	rec := getBoards(t, stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: id, Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "b", Priority: 1}, Board: b}},
	}}}, cs)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var snap api.BoardsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	plan, plain := snap.Projects[0].Boards[0].Columns[0], snap.Projects[0].Boards[0].Columns[1]
	wantWait := &api.ColumnDefinitionWait{Published: []string{"depends_on", "relates_to"}}
	if !reflect.DeepEqual(plan.Definition.Wait, wantWait) {
		t.Errorf("plan definition wait = %+v, want %+v", plan.Definition.Wait, wantWait)
	}
	if plain.Definition.Wait != nil {
		t.Errorf("plain definition wait = %+v, want nil", plain.Definition.Wait)
	}
	if !plan.Ready[0].WaitingToStart || plan.Ready[1].WaitingToStart {
		t.Errorf("ready waiting_to_start = %v %v", plan.Ready[0].WaitingToStart, plan.Ready[1].WaitingToStart)
	}
	var raw struct {
		Projects []struct {
			Boards []struct {
				Columns []struct {
					Id         string           `json:"id"`
					Definition map[string]any   `json:"definition"`
					Ready      []map[string]any `json:"ready"`
				} `json:"columns"`
			} `json:"boards"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	cols := raw.Projects[0].Boards[0].Columns
	wait, ok := cols[0].Definition["wait"].(map[string]any)
	if !ok {
		t.Fatalf("plan definition has no wait: %v", cols[0].Definition)
	}
	if pub, ok := wait["published"].([]any); !ok || len(pub) != 2 || pub[0] != "depends_on" || pub[1] != "relates_to" {
		t.Errorf("wait.published = %v", wait["published"])
	}
	if _, ok := cols[1].Definition["wait"]; ok {
		t.Errorf("plain definition serialised wait: %v", cols[1].Definition)
	}
	if got, ok := cols[0].Ready[0]["waiting_to_start"]; !ok || got != true {
		t.Errorf("held waiting_to_start = %v (present %v)", got, ok)
	}
	if got, ok := cols[0].Ready[1]["waiting_to_start"]; !ok || got != false {
		t.Errorf("free waiting_to_start = %v (present %v)", got, ok)
	}
}

func TestGetBoards_Filters(t *testing.T) {
	loaded := func(ids ...string) []board.Loaded {
		var out []board.Loaded
		for _, id := range ids {
			out = append(out, board.Loaded{Ref: board.BoardRef{ID: id}, Errors: []string{"x"}})
		}
		return out
	}
	boards := stubBoards{pbs: []project.ProjectBoards{
		{Project: project.Project{ID: "p1", Name: "acme/tools"}, Boards: loaded("build", "ideas")},
		{Project: project.Project{ID: "p2", Name: "acme/web"}, Boards: loaded("build")},
	}}
	cases := []struct {
		query string
		want  string
	}{
		{"", "acme/tools:build,ideas acme/web:build"},
		{"?project=acme/web", "acme/web:build"},
		{"?board=build", "acme/tools:build acme/web:build"},
		{"?project=acme/tools&board=ideas", "acme/tools:ideas"},
		{"?project=acme/nope", "404 unknown_project"},
		{"?board=nope", "404 unknown_board"},
		{"?project=acme/web&board=ideas", "404 unknown_board"},
	}
	for _, tc := range cases {
		rec := getBoardsAt(t, "/boards"+tc.query, boards, &stubCards{})
		var got string
		if rec.Code != http.StatusOK {
			var e api.Error
			_ = json.Unmarshal(rec.Body.Bytes(), &e)
			got = fmt.Sprint(rec.Code, " ", e.Error.Code)
		} else {
			var snap api.BoardsSnapshot
			_ = json.Unmarshal(rec.Body.Bytes(), &snap)
			var parts []string
			for _, p := range snap.Projects {
				var ids []string
				for _, b := range p.Boards {
					ids = append(ids, b.Id)
				}
				parts = append(parts, p.Name+":"+strings.Join(ids, ","))
			}
			got = strings.Join(parts, " ")
		}
		if got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.query, got, tc.want)
		}
	}
}

func TestGetBoards_StoreUnavailable(t *testing.T) {
	for name, boards := range map[string]httpserver.BoardLister{
		"not open":    nil,
		"read failed": stubBoards{err: errors.New("database is locked")},
	} {
		rec := getBoards(t, boards, &stubCards{})
		var e api.Error
		if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "store_unavailable" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	one := stubBoards{pbs: []project.ProjectBoards{{
		Project: project.Project{ID: "p1", Name: "acme/tools"},
		Boards:  []board.Loaded{{Ref: board.BoardRef{ID: "build"}}},
	}}}
	for name, cs := range map[string]httpserver.CardService{
		"no card service":  nil,
		"positions failed": &stubCards{err: errors.New("database is locked")},
		"seq failed":       &stubCards{seqErr: errors.New("database is locked")},
	} {
		if rec := getBoards(t, one, cs); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// stubCards records the request it was given and returns card or err.
type stubCards struct {
	card      cards.Card
	err       error
	positions map[string]cards.Positions
	seq       int64
	seqErr    error
	got       []string
	req       cards.NewRequest
	edit      cards.EditRequest
	runs      []cards.RunItem
}

func (s *stubCards) New(_ context.Context, req cards.NewRequest) (cards.Card, error) {
	s.req = req
	return s.card, s.err
}

func (s *stubCards) Get(_ context.Context, ref string) (cards.Card, error) {
	s.got = append(s.got, "get "+ref)
	return s.card, s.err
}

func (s *stubCards) Edit(_ context.Context, ref string, req cards.EditRequest) (cards.Card, error) {
	s.got = append(s.got, "edit "+ref+" "+req.Content)
	s.edit = req
	return s.card, s.err
}

func (s *stubCards) Submit(_ context.Context, ref string) (cards.Card, error) {
	s.got = append(s.got, "submit "+ref)
	return s.card, s.err
}

func (s *stubCards) Delete(_ context.Context, ref string) error {
	s.got = append(s.got, "delete "+ref)
	return s.err
}

func (s *stubCards) Answer(_ context.Context, ref string, req cards.AnswerRequest) (cards.Card, error) {
	s.got = append(s.got, fmt.Sprintf("answer %s %v %s %v", ref, req.Pass, req.Note, req.Facts))
	return s.card, s.err
}

func (s *stubCards) Reorder(_ context.Context, ref, dir string) (cards.Card, error) {
	s.got = append(s.got, "reorder "+ref+" "+dir)
	return s.card, s.err
}

func (s *stubCards) Move(_ context.Context, ref, column string) (cards.Card, error) {
	s.got = append(s.got, "move "+ref+" "+column)
	return s.card, s.err
}

func (s *stubCards) Restart(_ context.Context, ref string, req cards.RestartRequest) (cards.Card, error) {
	s.got = append(s.got, fmt.Sprintf("restart %s %v %v", ref, req.ToAction, req.Facts))
	return s.card, s.err
}

func (s *stubCards) SetParent(_ context.Context, ref, parent string) (cards.Card, error) {
	s.got = append(s.got, "parent "+ref+" "+parent)
	return s.card, s.err
}

func (s *stubCards) Runs(_ context.Context, ref string) ([]cards.RunItem, error) {
	s.got = append(s.got, "runs "+ref)
	return s.runs, s.err
}

func (s *stubCards) Positions(_ context.Context, _, boardID string) (cards.Positions, error) {
	return s.positions[boardID], s.err
}

func (s *stubCards) Seq(context.Context) (int64, error) { return s.seq, s.seqErr }

func cardServer(cs httpserver.CardService) *httpserver.Server {
	return httpserver.New(runtime.New("", 1, "", ""), nil, nil, cs, logging.Discard())
}

func do(t *testing.T, srv *httpserver.Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func guardedServer(logs *bytes.Buffer) *httpserver.Server {
	srv := newServer(runtime.New("", 1, "", ""), nil, logs)
	srv.SetGuard(httpserver.NewGuard("127.0.0.1:8741", nil))
	return srv
}

func TestHandlerRefusesBadHost(t *testing.T) {
	hits := 0
	srv := guardedServer(nil)
	srv.SetRunner(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/runner", nil)
	req.Host = "evil.example"
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "forbidden_origin" {
		t.Errorf("body = %s (err %v), want forbidden_origin", rec.Body.String(), err)
	}
	if hits != 0 {
		t.Errorf("mux handler ran %d times, want 0", hits)
	}
}

func TestHandlerRefusesBadHostOnUpgrade(t *testing.T) {
	srv := guardedServer(nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ws/board?project=acme/tools&board=build&since=0", nil)
	req.Host = "evil.example"
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "forbidden_origin" {
		t.Errorf("body = %s (err %v), want forbidden_origin", rec.Body.String(), err)
	}
}

func TestHandlerLogsRefusalWarn(t *testing.T) {
	cases := []struct {
		name, host, origin, reason string
	}{
		{"bad host", "evil.example", "http://evil.example", "bad_host"},
		{"bad origin", "127.0.0.1:8741", "https://evil.example", "bad_origin"},
	}
	for _, tc := range cases {
		var logs bytes.Buffer
		srv := guardedServer(&logs)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Host = tc.host
		req.Header.Set("Origin", tc.origin)
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want 403", tc.name, rec.Code)
		}
		r := lastRecord(t, &logs)
		if r["level"] != "WARN" || r["msg"] != "request refused" || r["method"] != "GET" ||
			r["path"] != "/health" || r["reason"] != tc.reason || r["status"] != float64(403) {
			t.Errorf("%s: record = %v", tc.name, r)
		}
		if _, ok := r["host"]; ok {
			t.Errorf("%s: record carries a host field: %v", tc.name, r)
		}
		if _, ok := r["origin"]; ok {
			t.Errorf("%s: record carries an origin field: %v", tc.name, r)
		}
		if strings.Contains(logs.String(), "evil.example") {
			t.Errorf("%s: log carries the Host/Origin value: %s", tc.name, logs.String())
		}
	}
}

func TestRunnerRouteStillServed(t *testing.T) {
	srv := guardedServer(nil)
	srv.SetRunner(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	for _, origin := range []string{"", "http://127.0.0.1:8742"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/runner", nil)
		req.Host = "127.0.0.1:8741"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusTeapot {
			t.Errorf("origin %q: /runner = %d, want 418", origin, rec.Code)
		}
	}
}

var sampleCard = cards.Card{
	Card: cardfile.Card{
		Header: cardfile.Header{ID: "74b3edb2-0c70-4ef6-9dfa-c14573065038", Title: "Card new", Board: "build", Template: "story",
			Priority: "normal", CreatedBy: "human", CreatedAt: "2026-12-20T09:00:00Z"},
		Fields: map[string]any{"estimate": "m"},
		Facts:  map[string]any{"branch": "card-74b3"},
		Body:   "## Scope\n",
	},
	ProjectID: "6e492a7c-bb12-46a1-bf88-c96427f02a33", ProjectName: "acme/tools",
	Position: cards.Position{Column: "intake", SubColumn: "ready"}, Revision: 1, File: "---\n...", Notes: []string{"kept"},
}

func TestNewCard(t *testing.T) {
	cs := &stubCards{card: sampleCard}
	rec := do(t, cardServer(cs), "POST", "/cards", `{"project":"acme/tools","board":"build","template":"story","content":"x","submit":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if cs.req != (cards.NewRequest{Project: "acme/tools", Board: "build", Template: "story", Content: "x", Submit: true}) {
		t.Errorf("request = %+v", cs.req)
	}
	var c api.Card
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if c.Id != sampleCard.ID || c.Project.Name != "acme/tools" || c.Project.Id.String() != sampleCard.ProjectID ||
		c.Priority != api.CardPriorityNormal || c.Fields["estimate"] != "m" || c.Facts["branch"] != "card-74b3" ||
		c.Position.Column != "intake" || c.Position.SubColumn == nil || *c.Position.SubColumn != api.CardPositionSubColumnReady ||
		c.Revision != 1 || len(c.Notes) != 1 || c.File != "---\n..." || c.Body != "## Scope\n" || c.Title != "Card new" {
		t.Errorf("card = %+v", c)
	}
}

func TestCardMissingTitleRefused(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/cards", `{"project":"acme/tools","board":"build","template":"story","content":""}`},
		{"PUT", "/cards/74b3/content", `{"content":"body only"}`},
	} {
		srv := cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", cards.ErrMissingTitle)})
		rec := do(t, srv, tc.method, tc.path, tc.body)
		var e api.Error
		if rec.Code != http.StatusUnprocessableEntity || json.Unmarshal(rec.Body.Bytes(), &e) != nil ||
			e.Error.Code != "missing_title" || !strings.Contains(e.Error.Message, "missing title") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestNewCard_BadRequest(t *testing.T) {
	for _, body := range []string{`nope`, `{"board":"build"}`, `{"template":"story"}`} {
		if rec := do(t, cardServer(&stubCards{}), "POST", "/cards", body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestEditCard_Revision(t *testing.T) {
	cs := &stubCards{card: sampleCard}
	srv := cardServer(cs)
	rec := do(t, srv, "PUT", "/cards/74b3/content", `{"content":"new","revision":7}`)
	if rec.Code != http.StatusOK || cs.edit.Content != "new" || cs.edit.Revision == nil || *cs.edit.Revision != 7 {
		t.Errorf("with revision: %d request %+v %s", rec.Code, cs.edit, rec.Body.String())
	}
	rec = do(t, srv, "PUT", "/cards/74b3/content", `{"content":"new"}`)
	if rec.Code != http.StatusOK || cs.edit.Content != "new" || cs.edit.Revision != nil {
		t.Errorf("without revision: %d request %+v %s", rec.Code, cs.edit, rec.Body.String())
	}
	rec = do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", cards.ErrStaleRevision)}), "PUT", "/cards/74b3/content", `{"content":"new","revision":1}`)
	var e api.Error
	if rec.Code != http.StatusConflict || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "stale_revision" {
		t.Errorf("stale: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCardRoutes(t *testing.T) {
	draft := sampleCard
	draft.Position = cards.Position{Column: cards.Draft}
	draft.Fields, draft.Facts, draft.Notes = nil, nil, nil
	cs := &stubCards{card: draft}
	srv := cardServer(cs)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/cards/74b3", ""},
		{"PUT", "/cards/74b3/content", `{"content":"new"}`},
		{"POST", "/cards/74b3/submit", ""},
		{"POST", "/cards/74b3/answer", `{"outcome":"pass","note":"ok","facts":{"pr":"42"}}`},
		{"POST", "/cards/74b3/answer", `{"outcome":"fail","note":"no"}`},
		{"POST", "/cards/74b3/reorder", `{"to":"top"}`},
		{"POST", "/cards/74b3/restart", ""},
	} {
		rec := do(t, srv, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		for _, want := range []string{`"sub_column": null`, `"fields": {}`, `"facts": {}`, `"notes": []`, `"template_views": []`} {
			if !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%s %s: body missing %s", tc.method, tc.path, want)
			}
		}
	}
	want := []string{"get 74b3", "edit 74b3 new", "submit 74b3", "answer 74b3 true ok map[pr:42]", "answer 74b3 false no map[]", "reorder 74b3 top", "restart 74b3 false map[]"}
	if strings.Join(cs.got, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %q", cs.got)
	}
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", "/cards/74b3/content", "nope"},
		{"POST", "/cards/74b3/answer", "nope"},
		{"POST", "/cards/74b3/answer", `{"outcome":"maybe","note":"x"}`},
		{"POST", "/cards/74b3/answer", `{"outcome":"pass","note":"  "}`},
		{"POST", "/cards/74b3/reorder", "nope"},
		{"POST", "/cards/74b3/reorder", `{"to":"sideways"}`},
	} {
		if rec := do(t, srv, tc.method, tc.path, tc.body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
			t.Errorf("%s %s %s: %d", tc.method, tc.path, tc.body, rec.Code)
		}
	}
	for _, dir := range []string{"up", "down"} {
		if rec := do(t, srv, "POST", "/cards/74b3/reorder", `{"to":"`+dir+`"}`); rec.Code != http.StatusOK {
			t.Errorf("reorder %s: %d", dir, rec.Code)
		}
	}
}

func TestRestartCard(t *testing.T) {
	cs := &stubCards{card: sampleCard}
	srv := cardServer(cs)
	for _, tc := range []struct{ body, want string }{
		{`{"to":"action","facts":{"branch":"x"}}`, "restart 74b3 true map[branch:x]"},
		{`{"to":"publish"}`, "restart 74b3 false map[]"},
		{`{}`, "restart 74b3 false map[]"},
		{``, "restart 74b3 false map[]"},
	} {
		cs.got = nil
		rec := do(t, srv, "POST", "/cards/74b3/restart", tc.body)
		if rec.Code != http.StatusOK || len(cs.got) != 1 || cs.got[0] != tc.want {
			t.Errorf("%q: %d calls %q", tc.body, rec.Code, cs.got)
		}
	}
	for _, body := range []string{`nope`, `{"to":"sideways"}`} {
		if rec := do(t, srv, "POST", "/cards/74b3/restart", body); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
			t.Errorf("%q: %d %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestRestartCard_FrozenBoard409(t *testing.T) {
	cs := &stubCards{err: fmt.Errorf("%w: card 74b3 in board build", cards.ErrFrozen)}
	rec := do(t, cardServer(cs), "POST", "/cards/74b3/restart", `{"to":"action"}`)
	var e api.Error
	if rec.Code != http.StatusConflict || json.Unmarshal(rec.Body.Bytes(), &e) != nil ||
		e.Error.Code != "board_frozen" || !strings.Contains(e.Error.Message, "board frozen — resume the board first") {
		t.Errorf("frozen restart = %d %s", rec.Code, rec.Body.String())
	}
	if len(cs.got) != 1 || cs.got[0] != "restart 74b3 true map[]" {
		t.Errorf("calls = %q, want the restart attempt", cs.got)
	}
}

func TestMoveCard(t *testing.T) {
	cs := &stubCards{card: sampleCard}
	rec := do(t, cardServer(cs), "POST", "/cards/74b3/move", `{"column":"intake"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(cs.got) != 1 || cs.got[0] != "move 74b3 intake" {
		t.Errorf("calls = %q", cs.got)
	}
	var c api.Card
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || c.Id != sampleCard.ID ||
		c.Position.Column != "intake" || c.Position.SubColumn == nil || *c.Position.SubColumn != api.CardPositionSubColumnReady {
		t.Errorf("card = %+v %v", c, err)
	}
}

func TestMoveCard_Errors(t *testing.T) {
	srv := cardServer(&stubCards{})
	for _, body := range []string{``, `nope`, `{}`, `{"column":""}`, `{"column":"   "}`} {
		rec := do(t, srv, "POST", "/cards/74b3/move", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
			t.Errorf("%q: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{cards.ErrCardNotFound, http.StatusNotFound, "card_not_found"},
		{cards.ErrUnknownColumn, http.StatusNotFound, "unknown_column"},
		{cards.ErrNotStranded, http.StatusConflict, "not_stranded"},
		{cards.ErrColumnFull, http.StatusConflict, "column_full"},
		{cards.ErrWrongPosition, http.StatusConflict, "wrong_position"},
		{cards.ErrInvalidBoard, http.StatusConflict, "invalid_board"},
		{cards.ErrAmbiguousCard, http.StatusConflict, "ambiguous_card"},
	} {
		rec := do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", tc.err)}), "POST", "/cards/74b3/move", `{"column":"intake"}`)
		var e api.Error
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != tc.code {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, cardServer(nil), "POST", "/cards/74b3/move", `{"column":"intake"}`)
	var e api.Error
	if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != "store_unavailable" {
		t.Errorf("store unavailable: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCardPayloadTemplateViews(t *testing.T) {
	withViews := sampleCard
	withViews.TemplateViews = []template.View{
		{ID: "plan", Label: "Plan", Sections: []string{"Scope", "Tasks"}},
		{ID: "shape", Label: "Shape"},
	}
	srv := cardServer(&stubCards{card: withViews})
	want := []api.TemplateView{
		{Id: "plan", Label: "Plan", Sections: []string{"Scope", "Tasks"}},
		{Id: "shape", Label: "Shape", Sections: []string{}},
	}
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/cards/74b3", ""},
		{"PUT", "/cards/74b3/content", `{"content":"new"}`},
	} {
		rec := do(t, srv, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		var c api.Card
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.TemplateViews, want) {
			t.Errorf("%s %s template_views = %+v, want %+v", tc.method, tc.path, c.TemplateViews, want)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `"template_views": [`) || !strings.Contains(body, `"sections": []`) || strings.Contains(body, `"template_views": null`) {
			t.Errorf("%s %s body = %s", tc.method, tc.path, body)
		}
	}
}

func TestCardAwaiting(t *testing.T) {
	doing := sampleCard
	doing.Position, doing.Awaiting = cards.Position{Column: "intake", SubColumn: "doing"}, "review"
	rec := do(t, cardServer(&stubCards{card: doing}), "GET", "/cards/74b3", "")
	var c api.Card
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || c.Awaiting != "review" {
		t.Errorf("awaiting = %q %v", c.Awaiting, err)
	}
}

func TestCardWaitingOn(t *testing.T) {
	waiting := sampleCard
	waiting.WaitingOn = []string{"dep1", "dep2"}
	waiting.WaitingReason = `dependency cycle: 74b3 → dep2 → 74b3; waiting on dep2`
	rec := do(t, cardServer(&stubCards{card: waiting}), "GET", "/cards/74b3", "")
	var c api.Card
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || len(c.WaitingOn) != 2 || c.WaitingOn[1] != "dep2" ||
		c.WaitingReason != waiting.WaitingReason {
		t.Errorf("waiting_on = %v reason %q %v", c.WaitingOn, c.WaitingReason, err)
	}
	if !strings.Contains(rec.Body.String(), `"waiting_reason": "dependency cycle`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	rec = do(t, cardServer(&stubCards{card: sampleCard}), "GET", "/cards/74b3", "")
	c = api.Card{}
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || c.WaitingOn == nil || len(c.WaitingOn) != 0 || c.WaitingReason != "" {
		t.Errorf("empty waiting_on = %v reason %q %v", c.WaitingOn, c.WaitingReason, err)
	}
	if !strings.Contains(rec.Body.String(), `"waiting_reason": ""`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestCardWaitingToStart(t *testing.T) {
	for _, held := range []bool{false, true} {
		card := sampleCard
		card.WaitingToStart = held
		rec := do(t, cardServer(&stubCards{card: card}), "GET", "/cards/74b3", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("held=%v status = %d: %s", held, rec.Code, rec.Body.String())
		}
		var c api.Card
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if c.WaitingToStart != held {
			t.Errorf("held=%v waiting_to_start = %v", held, c.WaitingToStart)
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if got, ok := raw["waiting_to_start"]; !ok || got != held {
			t.Errorf("held=%v raw waiting_to_start = %v (present %v)", held, got, ok)
		}
	}
}

func TestCardRuns(t *testing.T) {
	failed := sampleCard
	failed.Position, failed.Failed, failed.Attempts, failed.Running = cards.Position{Column: "check", SubColumn: "doing"}, true, 2, ""
	code := 1
	failed.LastRun = &cards.Run{ID: "r1", Column: "check", Step: "unit", Kind: "gate", Attempt: 2, StartedAt: "s", EndedAt: "e",
		Outcome: "stuck", ExitCode: &code, Summary: "3 tests failed", Log: "/runs/r1.log", Model: "litellm/smart"}
	rec := do(t, cardServer(&stubCards{card: failed}), "GET", "/cards/74b3", "")
	var c api.Card
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || !c.Failed || c.Attempts != 2 || c.LastRun == nil {
		t.Fatalf("card = %+v %v", c, err)
	}
	want := api.CardRun{Id: "r1", Column: "check", Step: "unit", Kind: api.CardRunKindGate, Attempt: 2, StartedAt: "s", EndedAt: "e",
		Outcome: "stuck", ExitCode: &code, Summary: "3 tests failed", Log: "/runs/r1.log", Model: "litellm/smart"}
	if !reflect.DeepEqual(*c.LastRun, want) {
		t.Errorf("last run = %+v", *c.LastRun)
	}
	rec = do(t, cardServer(&stubCards{card: sampleCard}), "GET", "/cards/74b3", "")
	if strings.Contains(rec.Body.String(), "last_run") || !strings.Contains(rec.Body.String(), `"running": ""`) {
		t.Errorf("a card without runs: %s", rec.Body.String())
	}
}

func TestGetCardRuns(t *testing.T) {
	code := 0
	cs := &stubCards{runs: []cards.RunItem{
		{ID: "r2", Column: "check", Step: "action", Kind: "action", Attempt: 2, StartedAt: "2026-12-20T09:00:00Z", Model: "p/m"},
		{ID: "r1", Column: "check", Step: "unit", Kind: "gate", Attempt: 1, StartedAt: "s", EndedAt: "e",
			Outcome: "stuck", ExitCode: &code, HasLog: true},
	}}
	rec := do(t, cardServer(cs), "GET", "/cards/74b3/runs", "")
	var got api.CardRuns
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("GET /cards/74b3/runs = %d %s", rec.Code, rec.Body.String())
	}
	want := api.CardRuns{Runs: []api.CardRunItem{
		{Id: "r2", Column: "check", Step: "action", Kind: api.CardRunItemKindAction, Attempt: 2,
			StartedAt: "2026-12-20T09:00:00Z", Model: "p/m"},
		{Id: "r1", Column: "check", Step: "unit", Kind: api.CardRunItemKindGate, Attempt: 1,
			StartedAt: "s", EndedAt: "e", Outcome: "stuck", ExitCode: &code, HasLog: true},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("runs = %+v, want %+v", got, want)
	}
	if strings.Contains(rec.Body.String(), "summary") || strings.Contains(rec.Body.String(), `"log"`) {
		t.Errorf("the list leaks summary or a log path: %s", rec.Body.String())
	}
	if len(cs.got) != 1 || cs.got[0] != "runs 74b3" {
		t.Errorf("calls = %q", cs.got)
	}
	rec = do(t, cardServer(&stubCards{}), "GET", "/cards/74b3/runs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"runs": []`) {
		t.Errorf("a card with no runs = %d %s, want an empty array", rec.Code, rec.Body.String())
	}
}

func TestGetCardRuns_Errors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{cards.ErrCardNotFound, "404 card_not_found"},
		{cards.ErrAmbiguousCard, "409 ambiguous_card"},
		{errors.New("disk full"), "500 internal"},
	} {
		rec := do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", tc.err)}), "GET", "/cards/a/runs", "")
		if got := errorCode(rec); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestDeleteCard(t *testing.T) {
	cs := &stubCards{}
	rec := do(t, cardServer(cs), "DELETE", "/cards/74b3", "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("status = %d body = %q, want 204 with an empty body", rec.Code, rec.Body.String())
	}
	if len(cs.got) != 1 || cs.got[0] != "delete 74b3" {
		t.Errorf("calls = %q", cs.got)
	}
}

func TestDeleteCard_Errors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{cards.ErrRunning, http.StatusConflict, "running"},
		{cards.ErrLanded, http.StatusConflict, "landed"},
		{cards.ErrDependedOn, http.StatusConflict, "depended_on"},
		{cards.ErrCardNotFound, http.StatusNotFound, "card_not_found"},
		{cards.ErrAmbiguousCard, http.StatusConflict, "ambiguous_card"},
		{errors.New("disk full"), http.StatusInternalServerError, "internal"},
	} {
		rec := do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", tc.err)}), "DELETE", "/cards/a", "")
		var e api.Error
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != tc.code {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body.String())
		}
	}
}

func TestCardRoutes_StoreUnavailable(t *testing.T) {
	srv := cardServer(nil)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/cards"}, {"GET", "/cards/a"}, {"DELETE", "/cards/a"}, {"PUT", "/cards/a/content"}, {"POST", "/cards/a/submit"},
		{"GET", "/cards/a/runs"}, {"POST", "/cards/a/answer"}, {"POST", "/cards/a/reorder"}, {"POST", "/cards/a/move"}, {"POST", "/cards/a/restart"},
	} {
		if rec := do(t, srv, tc.method, tc.path, "{}"); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "store_unavailable") {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestCardErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{&cardfile.SyntaxError{Msg: "bad"}, http.StatusUnprocessableEntity, "invalid_frontmatter"},
		{cards.ErrMissingTitle, http.StatusUnprocessableEntity, "missing_title"},
		{project.ErrUnknownProject, http.StatusNotFound, "unknown_project"},
		{project.ErrUnknownBoard, http.StatusNotFound, "unknown_board"},
		{cards.ErrCardNotFound, http.StatusNotFound, "card_not_found"},
		{cards.ErrUnknownColumn, http.StatusNotFound, "unknown_column"},
		{project.ErrAmbiguousBoard, http.StatusConflict, "ambiguous_board"},
		{cards.ErrAmbiguousCard, http.StatusConflict, "ambiguous_card"},
		{cards.ErrCardExists, http.StatusConflict, "card_exists"},
		{cards.ErrNotDraft, http.StatusConflict, "not_draft"},
		{cards.ErrDependedOn, http.StatusConflict, "depended_on"},
		{cards.ErrRunning, http.StatusConflict, "running"},
		{cards.ErrLanded, http.StatusConflict, "landed"},
		{cards.ErrStaleRevision, http.StatusConflict, "stale_revision"},
		{cards.ErrInvalidBoard, http.StatusConflict, "invalid_board"},
		{cards.ErrColumnFull, http.StatusConflict, "column_full"},
		{cards.ErrNotAwaitingAnswer, http.StatusConflict, "not_awaiting_answer"},
		{cards.ErrNotFailed, http.StatusConflict, "not_failed"},
		{cards.ErrNotStranded, http.StatusConflict, "not_stranded"},
		{cards.ErrFrozen, http.StatusConflict, "board_frozen"},
		{cards.ErrWrongPosition, http.StatusConflict, "wrong_position"},
		{errors.New("disk full"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range cases {
		rec := do(t, cardServer(&stubCards{err: fmt.Errorf("wrapped: %w", tc.err)}), "GET", "/cards/a", "")
		var e api.Error
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error.Code != tc.code {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body.String())
		}
	}
}

func TestGetBoards_NoProjects(t *testing.T) {
	rec := getBoards(t, stubBoards{}, &stubCards{})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"projects": []`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}
