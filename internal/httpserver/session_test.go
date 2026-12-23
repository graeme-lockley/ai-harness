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
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/session"
)

type stubSessions struct {
	status    api.ProjectSessionStatus
	statusErr error
	modelSt   api.ProjectSessionStatus
	modelErr  error
	err       error

	gotProject string
	gotReq     session.MessageRequest
	gotBranch  string
	gotModel   string
	calls      []string

	watchSnap    session.Snapshot
	watchCh      chan session.Update
	watchUnwatch func()
	watchErr     error
}

func (s *stubSessions) Status(_ context.Context, project string) (api.ProjectSessionStatus, error) {
	s.calls = append(s.calls, "status")
	s.gotProject = project
	return s.status, s.statusErr
}

func (s *stubSessions) Send(_ context.Context, project string, req session.MessageRequest) error {
	s.calls = append(s.calls, "send")
	s.gotProject = project
	s.gotReq = req
	return s.err
}

func (s *stubSessions) Abort(_ context.Context, project string) error {
	s.calls = append(s.calls, "abort")
	s.gotProject = project
	return s.err
}

func (s *stubSessions) New(_ context.Context, project string) error {
	s.calls = append(s.calls, "new")
	s.gotProject = project
	return s.err
}

func (s *stubSessions) Reset(_ context.Context, project, branch string) error {
	s.calls = append(s.calls, "reset")
	s.gotProject = project
	s.gotBranch = branch
	return s.err
}

func (s *stubSessions) SetModel(_ context.Context, project, model string) (api.ProjectSessionStatus, error) {
	s.calls = append(s.calls, "model")
	s.gotProject = project
	s.gotModel = model
	return s.modelSt, s.modelErr
}

func (s *stubSessions) Compact(_ context.Context, project string) error {
	s.calls = append(s.calls, "compact")
	s.gotProject = project
	return s.err
}

func (s *stubSessions) Watch(_ context.Context, project string) (session.Snapshot, <-chan session.Update, func(), error) {
	s.calls = append(s.calls, "watch")
	s.gotProject = project
	if s.watchErr != nil {
		return session.Snapshot{}, nil, nil, s.watchErr
	}
	unwatch := s.watchUnwatch
	if unwatch == nil {
		unwatch = func() {}
	}
	return s.watchSnap, s.watchCh, unwatch, nil
}

func sessionResourceServer(sessions httpserver.SessionService) *httpserver.Server {
	srv := newServer(runtime.New("", 1, "", ""), nil, nil)
	if sessions != nil {
		srv.SetSessions(sessions)
	}
	return srv
}

func doSession(t *testing.T, srv *httpserver.Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	srv.Handler().ServeHTTP(rec, r)
	return rec
}

func sessionErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

func TestSessionRoutes(t *testing.T) {
	type route struct{ method, path, body string }
	routes := []route{
		{http.MethodGet, "/session?project=acme/tools", ""},
		{http.MethodPost, "/session/messages?project=acme/tools", `{"text":"hi"}`},
		{http.MethodPost, "/session/abort?project=acme/tools", ""},
		{http.MethodPost, "/session/new?project=acme/tools", ""},
		{http.MethodPost, "/session/reset?project=acme/tools", ""},
		{http.MethodPut, "/session/model?project=acme/tools", `{"model":"fast"}`},
		{http.MethodPost, "/session/compact?project=acme/tools", ""},
	}
	t.Run("store unavailable", func(t *testing.T) {
		for _, rt := range routes {
			rec := doSession(t, sessionResourceServer(nil), rt.method, rt.path, rt.body)
			if rec.Code != http.StatusServiceUnavailable || sessionErrorCode(t, rec) != "store_unavailable" {
				t.Errorf("%s %s = %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
			}
		}
	})
	t.Run("missing project", func(t *testing.T) {
		for _, rt := range routes {
			sessions := &stubSessions{}
			rec := doSession(t, sessionResourceServer(sessions), rt.method, strings.Split(rt.path, "?")[0], rt.body)
			if rec.Code != http.StatusBadRequest || sessionErrorCode(t, rec) != "invalid_request" {
				t.Errorf("%s %s = %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
			}
			if len(sessions.calls) != 0 {
				t.Errorf("%s %s called service: %v", rt.method, rt.path, sessions.calls)
			}
		}
	})
	t.Run("request validation", func(t *testing.T) {
		cases := []route{
			{http.MethodPost, "/session/messages?project=acme/tools", `{`},
			{http.MethodPost, "/session/messages?project=acme/tools", `{"text":"hi","mode":"queue"}`},
			{http.MethodPost, "/session/messages?project=acme/tools", `{"text":"hi","context":{}}`},
			{http.MethodPost, "/session/reset?project=acme/tools", `{`},
			{http.MethodPut, "/session/model?project=acme/tools", `{`},
			{http.MethodPut, "/session/model?project=acme/tools", `{"model":"  "}`},
		}
		for _, rt := range cases {
			sessions := &stubSessions{}
			rec := doSession(t, sessionResourceServer(sessions), rt.method, rt.path, rt.body)
			if rec.Code != http.StatusBadRequest || sessionErrorCode(t, rec) != "invalid_request" {
				t.Errorf("%s %s %q = %d %s", rt.method, rt.path, rt.body, rec.Code, rec.Body.String())
			}
			if len(sessions.calls) != 0 {
				t.Errorf("%s %s %q called service: %v", rt.method, rt.path, rt.body, sessions.calls)
			}
		}
	})
	t.Run("success", func(t *testing.T) {
		wantStatus := api.ProjectSessionStatus{Project: "acme/tools", Live: true, Busy: false, Model: "fast", Files: []api.ProjectSessionFile{}}
		sessions := &stubSessions{
			status:  wantStatus,
			modelSt: api.ProjectSessionStatus{Project: "acme/tools", Model: "fast", Files: []api.ProjectSessionFile{}},
		}
		srv := sessionResourceServer(sessions)

		rec := doSession(t, srv, http.MethodGet, "/session?project=acme/tools", "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("GET session = %d %s", rec.Code, rec.Body.String())
		}
		var got api.ProjectSessionStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Project != "acme/tools" || !got.Live || got.Model != "fast" || sessions.gotProject != "acme/tools" {
			t.Errorf("GET session = %+v, project lookup %q", got, sessions.gotProject)
		}

		rec = doSession(t, srv, http.MethodPost, "/session/messages?project=acme/tools",
			`{"text":"hi","mode":"steer","context":{"card":"944b0556","file":"main.go"}}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST messages = %d %s", rec.Code, rec.Body.String())
		}
		if sessions.gotReq.Text != "hi" || sessions.gotReq.Mode != "steer" || sessions.gotReq.Context == nil ||
			sessions.gotReq.Context.Card != "944b0556" || sessions.gotReq.Context.File != "main.go" {
			t.Errorf("send request = %+v", sessions.gotReq)
		}

		for _, rt := range []route{
			{http.MethodPost, "/session/abort?project=acme/tools", ""},
			{http.MethodPost, "/session/new?project=acme/tools", ""},
			{http.MethodPost, "/session/compact?project=acme/tools", ""},
		} {
			if rec := doSession(t, srv, rt.method, rt.path, rt.body); rec.Code != http.StatusAccepted {
				t.Errorf("%s %s = %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
			}
		}

		if rec := doSession(t, srv, http.MethodPost, "/session/reset?project=acme/tools", `{"branch":"dev"}`); rec.Code != http.StatusAccepted || sessions.gotBranch != "dev" {
			t.Errorf("reset branch = %d %s branch %q", rec.Code, rec.Body.String(), sessions.gotBranch)
		}
		if rec := doSession(t, srv, http.MethodPost, "/session/reset?project=acme/tools", ""); rec.Code != http.StatusAccepted || sessions.gotBranch != "" {
			t.Errorf("reset default = %d %s branch %q", rec.Code, rec.Body.String(), sessions.gotBranch)
		}

		rec = doSession(t, srv, http.MethodPut, "/session/model?project=acme/tools", `{"model":"fast"}`)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("PUT model = %d %s", rec.Code, rec.Body.String())
		}
		var modelStatus api.ProjectSessionStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &modelStatus); err != nil {
			t.Fatal(err)
		}
		if modelStatus.Model != "fast" || sessions.gotModel != "fast" || sessions.gotProject != "acme/tools" {
			t.Errorf("PUT model = %+v, lookup %q/%q", modelStatus, sessions.gotProject, sessions.gotModel)
		}
	})
}

func TestSessionResourceErrorMapping(t *testing.T) {
	statusCases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"invalid request", fmt.Errorf("%w: bad", session.ErrInvalidRequest), http.StatusBadRequest, "invalid_request"},
		{"unknown model", fmt.Errorf("%w: fast", session.ErrUnknownModel), http.StatusBadRequest, "unknown_model"},
		{"unknown project", fmt.Errorf("%w: x", session.ErrUnknownProject), http.StatusNotFound, "unknown_project"},
		{"unknown branch", fmt.Errorf("%w: x", session.ErrUnknownBranch), http.StatusNotFound, "unknown_branch"},
		{"project removed", fmt.Errorf("%w: x", session.ErrProjectRemoved), http.StatusConflict, "project_removed"},
		{"internal", errors.New("boom"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range statusCases {
		t.Run(tc.name, func(t *testing.T) {
			sessions := &stubSessions{statusErr: tc.err}
			rec := doSession(t, sessionResourceServer(sessions), http.MethodGet, "/session?project=acme/tools", "")
			if rec.Code != tc.status || sessionErrorCode(t, rec) != tc.code {
				t.Errorf("status = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.status, tc.code)
			}
		})
	}
	t.Run("mutation errors", func(t *testing.T) {
		err := fmt.Errorf("%w: acme/tools", session.ErrProjectRemoved)
		routes := []struct{ method, path, body string }{
			{http.MethodPost, "/session/messages?project=acme/tools", `{"text":"hi"}`},
			{http.MethodPost, "/session/abort?project=acme/tools", ""},
			{http.MethodPost, "/session/new?project=acme/tools", ""},
			{http.MethodPost, "/session/reset?project=acme/tools", ""},
			{http.MethodPut, "/session/model?project=acme/tools", `{"model":"fast"}`},
			{http.MethodPost, "/session/compact?project=acme/tools", ""},
		}
		for _, rt := range routes {
			sessions := &stubSessions{err: err, modelErr: err}
			rec := doSession(t, sessionResourceServer(sessions), rt.method, rt.path, rt.body)
			if rec.Code != http.StatusConflict || sessionErrorCode(t, rec) != "project_removed" {
				t.Errorf("%s %s = %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
			}
		}
	})
}
