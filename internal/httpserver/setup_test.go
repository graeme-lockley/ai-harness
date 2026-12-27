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
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/onboarding"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

type fakeOnboarder struct {
	startReq onboarding.StartRequest
	startSes onboarding.Session
	startErr error

	getID  string
	getSes onboarding.Session
	getOK  bool

	cancelID  string
	cancelOK  bool
	cancelErr error

	applyID  string
	applyRes onboarding.ApplyResult
	applyErr error

	finishID      string
	finishProject project.Project
	finishErr     error

	shutdowns int
}

func (f *fakeOnboarder) Start(_ context.Context, req onboarding.StartRequest) (onboarding.Session, error) {
	f.startReq = req
	return f.startSes, f.startErr
}

func (f *fakeOnboarder) Get(id string) (onboarding.Session, bool) {
	f.getID = id
	return f.getSes, f.getOK
}

func (f *fakeOnboarder) Cancel(id string) (bool, error) {
	f.cancelID = id
	return f.cancelOK, f.cancelErr
}

func (f *fakeOnboarder) Apply(_ context.Context, id string) (onboarding.ApplyResult, error) {
	f.applyID = id
	return f.applyRes, f.applyErr
}

func (f *fakeOnboarder) Finish(_ context.Context, id string) (project.Project, error) {
	f.finishID = id
	return f.finishProject, f.finishErr
}

func (f *fakeOnboarder) Shutdown() { f.shutdowns++ }

func newSetupServer(o httpserver.Onboarder, logs *bytes.Buffer) *httpserver.Server {
	var srv *httpserver.Server
	if logs == nil {
		srv = httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	} else {
		srv = httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil,
			slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
	srv.SetOnboarder(o)
	return srv
}

func TestSetupStart(t *testing.T) {
	f := &fakeOnboarder{startSes: onboarding.Session{
		ID: "s1", Project: "acme/tools", URL: "https://github.com/acme/tools", State: onboarding.StateRunning,
	}}
	var logs bytes.Buffer
	srv := newSetupServer(f, &logs)
	rec := post(t, srv, "/projects/setup", `{"url":"https://github.com/acme/tools","preferences":{"board":"custom","integration":"main","commands":{"test":"go test ./...","build":"go build ./...","lint":"golangci-lint run","format":"gofmt -w ."}}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if f.startReq.URL != "https://github.com/acme/tools" || f.startReq.Preferences.Board != "custom" ||
		f.startReq.Preferences.Integration != "main" || f.startReq.Preferences.Commands.Test != "go test ./..." ||
		f.startReq.Preferences.Commands.Build != "go build ./..." || f.startReq.Preferences.Commands.Lint != "golangci-lint run" ||
		f.startReq.Preferences.Commands.Format != "gofmt -w ." {
		t.Errorf("request = %+v", f.startReq)
	}
	var got api.SetupSession
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Id != "s1" || got.Project != "acme/tools" || got.Url != "https://github.com/acme/tools" ||
		got.State != api.SetupSessionState("running") || got.Proposal != nil || got.Error != "" {
		t.Errorf("session = %+v", got)
	}
	if strings.Contains(logs.String(), "go test ./...") {
		t.Errorf("request body logged:\n%s", logs.String())
	}
}

func TestSetupStart_ReadyProposalMapping(t *testing.T) {
	f := &fakeOnboarder{startSes: onboarding.Session{
		ID: "s2", Project: "acme/tools", URL: "https://github.com/acme/tools", State: onboarding.StateReady,
		Proposal: &onboarding.Proposal{
			Board: "build", Integration: "branch",
			Commands: []onboarding.SetupCommand{{Name: "test", Command: "go test ./...", Evidence: "go.mod"}},
			Files:    []onboarding.SetupFile{{Path: ".ai-harness/README.md", Content: "# Readme\n"}},
			Notes:    []string{"note"},
		},
	}}
	rec := post(t, newSetupServer(f, nil), "/projects/setup", `{"url":"https://github.com/acme/tools"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got api.SetupSession
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Proposal == nil || got.Proposal.Board != "build" || got.Proposal.Integration != "branch" ||
		len(got.Proposal.Commands) != 1 || got.Proposal.Commands[0].Name != api.SetupCommandName("test") ||
		got.Proposal.Commands[0].Command != "go test ./..." || got.Proposal.Commands[0].Evidence != "go.mod" ||
		len(got.Proposal.Files) != 1 || got.Proposal.Files[0].Path != ".ai-harness/README.md" ||
		got.Proposal.Files[0].Content != "# Readme\n" || len(got.Proposal.Notes) != 1 || got.Proposal.Notes[0] != "note" {
		t.Errorf("proposal = %+v", got.Proposal)
	}
}

func TestSetupStart_Errors(t *testing.T) {
	const credentials = "https://bot:ghp_secret@github.com/acme/tools.git"
	cases := []struct {
		name   string
		srv    *httpserver.Server
		body   string
		status int
		code   string
	}{
		{"store unavailable", newSetupServer(nil, nil), `{"url":"https://github.com/acme/tools"}`, 503, "store_unavailable"},
		{"bad json", newSetupServer(&fakeOnboarder{}, nil), `{`, 400, "invalid_request"},
		{"unknown field", newSetupServer(&fakeOnboarder{}, nil), `{"url":"https://github.com/acme/tools","bogus":1}`, 400, "invalid_request"},
		{"trailing json", newSetupServer(&fakeOnboarder{}, nil), `{"url":"https://github.com/acme/tools"}{}`, 400, "invalid_request"},
		{"invalid request", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: board", onboarding.ErrInvalidRequest)}, nil), `{"url":"https://github.com/acme/tools"}`, 400, "invalid_request"},
		{"invalid url", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: bad", onboarding.ErrInvalidURL)}, nil), `{"url":"x"}`, 400, "invalid_url"},
		{"already registered", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: acme/tools", onboarding.ErrAlreadyRegistered)}, nil), `{"url":"https://github.com/acme/tools"}`, 409, "already_registered"},
		{"no main", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: acme/tools", onboarding.ErrNoMain)}, nil), `{"url":"https://github.com/acme/tools"}`, 409, "no_main"},
		{"in progress", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: acme/tools", onboarding.ErrSetupInProgress)}, nil), `{"url":"https://github.com/acme/tools"}`, 409, "setup_in_progress"},
		{"git failed", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: fatal: unable to access '%s'", onboarding.ErrGit, credentials)}, nil), `{"url":"https://github.com/acme/tools"}`, 502, "git_failed"},
		{"store error", newSetupServer(&fakeOnboarder{startErr: fmt.Errorf("%w: lookup", onboarding.ErrStoreUnavailable)}, nil), `{"url":"https://github.com/acme/tools"}`, 503, "store_unavailable"},
		{"internal", newSetupServer(&fakeOnboarder{startErr: errors.New("boom")}, nil), `{"url":"https://github.com/acme/tools"}`, 500, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := post(t, tc.srv, "/projects/setup", tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
				t.Fatalf("body = %s, want code %s", rec.Body.String(), tc.code)
			}
			if strings.Contains(rec.Body.String(), "ghp_secret") || strings.Contains(rec.Body.String(), "bot:") {
				t.Fatalf("credentials echoed: %s", rec.Body.String())
			}
		})
	}
}

func TestSetupStart_BoundsRequest(t *testing.T) {
	f := &fakeOnboarder{startSes: onboarding.Session{ID: "s1", State: onboarding.StateRunning}}
	rec := post(t, newSetupServer(f, nil), "/projects/setup",
		`{"url":"https://github.com/acme/tools","preferences":{"commands":{"test":"`+strings.Repeat("a", 64<<10)+`"}}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "invalid_request" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if f.startReq.URL != "" {
		t.Fatalf("onboarder called for oversize body: %+v", f.startReq)
	}
}

func TestSetupGet(t *testing.T) {
	f := &fakeOnboarder{getOK: true, getSes: onboarding.Session{
		ID: "s1", Project: "acme/tools", URL: "https://github.com/acme/tools", State: onboarding.StateFailed, Error: onboarding.ReasonCloneFailed,
	}}
	rec := get(t, newSetupServer(f, nil), "/projects/setup/s1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if f.getID != "s1" {
		t.Errorf("get id = %q", f.getID)
	}
	var got api.SetupSession
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Id != "s1" || got.State != api.SetupSessionState("failed") || got.Error != onboarding.ReasonCloneFailed || got.Proposal != nil {
		t.Errorf("session = %+v", got)
	}
	if gotState := get(t, newSetupServer(nil, nil), "/projects/setup/s1"); gotState.Code != http.StatusServiceUnavailable {
		t.Errorf("nil onboarder status = %d", gotState.Code)
	}
}

func TestSetupGet_Unknown(t *testing.T) {
	f := &fakeOnboarder{}
	rec := get(t, newSetupServer(f, nil), "/projects/setup/missing")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "unknown_setup" {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestSetupDelete(t *testing.T) {
	f := &fakeOnboarder{cancelOK: true}
	rec := httptest.NewRecorder()
	newSetupServer(f, nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/projects/setup/s1", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if f.cancelID != "s1" {
		t.Errorf("cancel id = %q", f.cancelID)
	}
	// Cancel error maps to 500 with redaction.
	const credentials = "https://bot:ghp_secret@github.com/acme/tools.git"
	fe := &fakeOnboarder{cancelErr: fmt.Errorf("boom %s", credentials)}
	rec = httptest.NewRecorder()
	newSetupServer(fe, nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/projects/setup/s1", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("error status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "ghp_secret") {
		t.Fatalf("credentials echoed: %s", rec.Body.String())
	}
	if got := httptest.NewRecorder(); func() int {
		newSetupServer(nil, nil).Handler().ServeHTTP(got, httptest.NewRequest(http.MethodDelete, "/projects/setup/s1", nil))
		return got.Code
	}() != http.StatusServiceUnavailable {
		t.Errorf("nil onboarder status = %d", got.Code)
	}
}

func TestSetupDelete_Unknown(t *testing.T) {
	f := &fakeOnboarder{}
	rec := httptest.NewRecorder()
	newSetupServer(f, nil).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/projects/setup/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "unknown_setup" {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestSetupRoutesRefuseBadOrigin(t *testing.T) {
	f := &fakeOnboarder{getOK: true, cancelOK: true}
	srv := newSetupServer(f, nil)
	srv.SetGuard(httpserver.NewGuard("127.0.0.1:8741", nil))
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/projects/setup/s1"},
		{http.MethodPost, "/projects/setup/s1/apply"},
		{http.MethodPost, "/projects/setup/s1/finish"},
		{http.MethodGet, "/projects/setup/s1"},
		{http.MethodDelete, "/projects/setup/s1"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"url":"https://github.com/acme/tools"}`))
		req.Host = "127.0.0.1:8741"
		req.Header.Set("Origin", "https://evil.example")
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s status = %d, want 403", tc.method, tc.path, rec.Code)
			continue
		}
		var e api.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "forbidden_origin" {
			t.Errorf("%s %s body = %s", tc.method, tc.path, rec.Body.String())
		}
	}
	if f.startReq.URL != "" || f.applyID != "" || f.finishID != "" || f.getID != "" || f.cancelID != "" {
		t.Errorf("refused request reached onboarder: %+v", f)
	}
}

func TestSetupRoutes_NoBodyLogging(t *testing.T) {
	const marker = "SECRET-MARKER-123"
	f := &fakeOnboarder{startSes: onboarding.Session{
		ID: "s1", Project: "acme/tools", URL: "https://github.com/acme/tools", State: onboarding.StateReady,
		Proposal: &onboarding.Proposal{Files: []onboarding.SetupFile{{Path: ".ai-harness/README.md", Content: marker}}, Notes: []string{}},
	}, getOK: true}
	f.getSes = f.startSes
	var logs bytes.Buffer
	srv := newSetupServer(f, &logs)
	rec := post(t, srv, "/projects/setup", `{"url":"https://github.com/acme/tools","preferences":{"commands":{"test":"`+marker+`"}}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := get(t, srv, "/projects/setup/s1"); rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
	if strings.Contains(logs.String(), marker) {
		t.Errorf("body content logged:\n%s", logs.String())
	}
}

func TestHTTPServerSetupApplyAndFinish(t *testing.T) {
	const credentials = "https://bot:ghp_secret@github.com/acme/tools.git"

	t.Run("apply returns and encodes result, repeat and path encoding", func(t *testing.T) {
		f := &fakeOnboarder{applyRes: onboarding.ApplyResult{
			Branch: "harness-setup-s1", Commit: "abc123",
			CompareURL: "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1",
		}}
		var logs bytes.Buffer
		rec := post(t, newSetupServer(f, &logs), "/projects/setup/s1/apply", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if f.applyID != "s1" {
			t.Errorf("apply id = %q", f.applyID)
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if len(raw) != 3 || raw["branch"] != "harness-setup-s1" || raw["commit"] != "abc123" ||
			raw["compare_url"] != "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1" {
			t.Errorf("raw body = %v", raw)
		}
		var got api.SetupApplyResult
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Branch != "harness-setup-s1" ||
			got.Commit != "abc123" || got.CompareUrl != "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1" {
			t.Errorf("body = %s err=%v", rec.Body.String(), err)
		}
		f.applyRes = onboarding.ApplyResult{Branch: "b2", Commit: "c2", CompareURL: "u2"}
		if rec := post(t, newSetupServer(f, nil), "/projects/setup/a%2Fb/apply", "SECRET-MARKER"); rec.Code != http.StatusOK {
			t.Fatalf("encoded id status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if f.applyID != "a/b" {
			t.Errorf("encoded apply id = %q, want a/b", f.applyID)
		}
		f.finishProject = project.Project{ID: "p1", Name: "acme/tools", URL: "https://github.com/acme/tools", State: "serving", Boards: []string{"build"}}
		if rec := post(t, newSetupServer(f, nil), "/projects/setup/a%2Fb/finish", ""); rec.Code != http.StatusOK {
			t.Fatalf("encoded finish status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if f.finishID != "a/b" {
			t.Errorf("encoded finish id = %q, want a/b", f.finishID)
		}
	})

	t.Run("get applied session includes branch commit compare_url", func(t *testing.T) {
		f := &fakeOnboarder{getOK: true, getSes: onboarding.Session{
			ID: "s1", Project: "acme/tools", URL: "https://github.com/acme/tools", State: onboarding.StateApplied,
			Branch: "harness-setup-s1", Commit: "abc123",
			CompareURL: "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1",
		}}
		rec := get(t, newSetupServer(f, nil), "/projects/setup/s1")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var got api.SetupSession
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if got.State != api.SetupSessionState("applied") || got.Branch != "harness-setup-s1" || got.Commit != "abc123" ||
			got.CompareUrl != "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1" || got.Proposal != nil || got.Error != "" {
			t.Errorf("session = %+v", got)
		}
	})

	t.Run("apply error mappings and redaction", func(t *testing.T) {
		cases := []struct {
			name   string
			srv    *httpserver.Server
			status int
			code   string
		}{
			{"store unavailable", newSetupServer(nil, nil), 503, "store_unavailable"},
			{"unknown", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: s1", onboarding.ErrUnknownSetup)}, nil), 404, "unknown_setup"},
			{"invalid state", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: running", onboarding.ErrInvalidState)}, nil), 409, "invalid_state"},
			{"main changed", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: main", onboarding.ErrMainChanged)}, nil), 409, "main_changed"},
			{"invalid proposal", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: bad", onboarding.ErrInvalidProposal)}, nil), 422, "invalid_proposal"},
			{"git failed", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: fatal %s", onboarding.ErrGit, credentials)}, nil), 502, "git_failed"},
			{"store error", newSetupServer(&fakeOnboarder{applyErr: fmt.Errorf("%w: lookup", onboarding.ErrStoreUnavailable)}, nil), 503, "store_unavailable"},
			{"internal", newSetupServer(&fakeOnboarder{applyErr: errors.New("boom " + credentials)}, nil), 500, "internal"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := post(t, tc.srv, "/projects/setup/s1/apply", "")
				if rec.Code != tc.status {
					t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body.String())
				}
				var e api.Error
				if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
					t.Fatalf("body = %s, want code %s", rec.Body.String(), tc.code)
				}
				if strings.Contains(rec.Body.String(), "ghp_secret") || strings.Contains(rec.Body.String(), "bot:") {
					t.Fatalf("credentials echoed: %s", rec.Body.String())
				}
			})
		}
	})

	t.Run("finish success returns project", func(t *testing.T) {
		const projectID = "11111111-1111-1111-1111-111111111111"
		f := &fakeOnboarder{finishProject: project.Project{
			ID: projectID, Name: "acme/tools", URL: "https://github.com/acme/tools", Position: 2, State: "serving",
			Boards: []string{"build", "ideation"},
		}}
		var logs bytes.Buffer
		rec := post(t, newSetupServer(f, &logs), "/projects/setup/s1/finish", "SECRET-MARKER")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if f.finishID != "s1" {
			t.Errorf("finish id = %q", f.finishID)
		}
		var got api.Project
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if got.Id.String() != "11111111-1111-1111-1111-111111111111" || got.Name != "acme/tools" || got.Url != "https://github.com/acme/tools" ||
			got.Position != 2 || got.State != api.ProjectState("serving") || len(got.Boards) != 2 ||
			got.Boards[0] != "build" || got.Boards[1] != "ideation" {
			t.Errorf("project = %+v", got)
		}
		if strings.Contains(logs.String(), "SECRET-MARKER") {
			t.Errorf("body logged: %s", logs.String())
		}
	})

	t.Run("finish error mappings and redaction", func(t *testing.T) {
		cases := []struct {
			name   string
			srv    *httpserver.Server
			status int
			code   string
		}{
			{"store unavailable", newSetupServer(nil, nil), 503, "store_unavailable"},
			{"unknown", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: s1", onboarding.ErrUnknownSetup)}, nil), 404, "unknown_setup"},
			{"invalid state", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: ready", onboarding.ErrInvalidState)}, nil), 409, "invalid_state"},
			{"not merged", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: main", onboarding.ErrNotMerged)}, nil), 409, "not_merged"},
			{"invalid url", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: bad %s", onboarding.ErrInvalidURL, credentials)}, nil), 400, "invalid_url"},
			{"not harness", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: acme/tools", project.ErrNotHarnessProject)}, nil), 422, "not_a_harness_project"},
			{"invalid harness", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: bad %s", onboarding.ErrInvalidHarnessConfig, credentials)}, nil), 422, "invalid_harness_config"},
			{"invalid config", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: bad", project.ErrInvalidConfig)}, nil), 422, "invalid_harness_config"},
			{"git failed", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: fatal %s", onboarding.ErrGit, credentials)}, nil), 502, "git_failed"},
			{"store error", newSetupServer(&fakeOnboarder{finishErr: fmt.Errorf("%w: lookup", onboarding.ErrStoreUnavailable)}, nil), 503, "store_unavailable"},
			{"internal", newSetupServer(&fakeOnboarder{finishErr: errors.New("boom " + credentials)}, nil), 500, "internal"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := post(t, tc.srv, "/projects/setup/s1/finish", "")
				if rec.Code != tc.status {
					t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body.String())
				}
				var e api.Error
				if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
					t.Fatalf("body = %s, want code %s", rec.Body.String(), tc.code)
				}
				if strings.Contains(rec.Body.String(), "ghp_secret") || strings.Contains(rec.Body.String(), "bot:") {
					t.Fatalf("credentials echoed: %s", rec.Body.String())
				}
			})
		}
	})
}
