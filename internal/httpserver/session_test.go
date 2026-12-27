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
	gotBoard   string
	gotReq     session.MessageRequest
	gotBranch  string
	gotModel   string
	calls      []string

	watchSnap    session.Snapshot
	watchCh      chan session.Update
	watchUnwatch func()
	watchErr     error
}

func (s *stubSessions) Status(_ context.Context, project, board string) (api.ProjectSessionStatus, error) {
	s.calls = append(s.calls, "status")
	s.gotProject = project
	s.gotBoard = board
	return s.status, s.statusErr
}

func (s *stubSessions) Send(_ context.Context, project, board string, req session.MessageRequest) error {
	s.calls = append(s.calls, "send")
	s.gotProject = project
	s.gotBoard = board
	s.gotReq = req
	return s.err
}

func (s *stubSessions) Abort(_ context.Context, project, board string) error {
	s.calls = append(s.calls, "abort")
	s.gotProject = project
	s.gotBoard = board
	return s.err
}

func (s *stubSessions) New(_ context.Context, project, board string) error {
	s.calls = append(s.calls, "new")
	s.gotProject = project
	s.gotBoard = board
	return s.err
}

func (s *stubSessions) Reset(_ context.Context, project, board, branch string) error {
	s.calls = append(s.calls, "reset")
	s.gotProject = project
	s.gotBoard = board
	s.gotBranch = branch
	return s.err
}

func (s *stubSessions) SetModel(_ context.Context, project, board, model string) (api.ProjectSessionStatus, error) {
	s.calls = append(s.calls, "model")
	s.gotProject = project
	s.gotBoard = board
	s.gotModel = model
	return s.modelSt, s.modelErr
}

func (s *stubSessions) Compact(_ context.Context, project, board string) error {
	s.calls = append(s.calls, "compact")
	s.gotProject = project
	s.gotBoard = board
	return s.err
}

func (s *stubSessions) Watch(_ context.Context, project, board string) (session.Snapshot, <-chan session.Update, func(), error) {
	s.calls = append(s.calls, "watch")
	s.gotProject = project
	s.gotBoard = board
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
		{http.MethodGet, "/session?project=acme/tools&board=build", ""},
		{http.MethodPost, "/session/messages?project=acme/tools&board=build", `{"text":"hi"}`},
		{http.MethodPost, "/session/abort?project=acme/tools&board=build", ""},
		{http.MethodPost, "/session/new?project=acme/tools&board=build", ""},
		{http.MethodPost, "/session/reset?project=acme/tools&board=build", ""},
		{http.MethodPut, "/session/model?project=acme/tools&board=build", `{"model":"fast"}`},
		{http.MethodPost, "/session/compact?project=acme/tools&board=build", ""},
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
		for _, raw := range []string{"", "project=&", "project=%20&"} {
			for _, rt := range routes {
				sessions := &stubSessions{}
				path := strings.Split(rt.path, "?")[0] + "?" + raw + "board=build"
				rec := doSession(t, sessionResourceServer(sessions), rt.method, path, rt.body)
				if rec.Code != http.StatusBadRequest || sessionErrorCode(t, rec) != "invalid_request" || !strings.Contains(rec.Body.String(), "project") {
					t.Errorf("%s %s = %d %s", rt.method, path, rec.Code, rec.Body.String())
				}
				if len(sessions.calls) != 0 {
					t.Errorf("%s %s called service: %v", rt.method, path, sessions.calls)
				}
			}
		}
	})
	t.Run("missing board", func(t *testing.T) {
		for _, raw := range []string{"", "&board=", "&board=%20"} {
			for _, rt := range routes {
				sessions := &stubSessions{}
				path := strings.Split(rt.path, "?")[0] + "?project=acme/tools" + raw
				rec := doSession(t, sessionResourceServer(sessions), rt.method, path, rt.body)
				if rec.Code != http.StatusBadRequest || sessionErrorCode(t, rec) != "invalid_request" || !strings.Contains(rec.Body.String(), "board") {
					t.Errorf("%s %s = %d %s", rt.method, path, rec.Code, rec.Body.String())
				}
				if len(sessions.calls) != 0 {
					t.Errorf("%s %s called service: %v", rt.method, path, sessions.calls)
				}
			}
		}
	})
	t.Run("request validation", func(t *testing.T) {
		cases := []route{
			{http.MethodPost, "/session/messages?project=acme/tools&board=build", `{`},
			{http.MethodPost, "/session/messages?project=acme/tools&board=build", `{"text":"hi","mode":"queue"}`},
			{http.MethodPost, "/session/messages?project=acme/tools&board=build", `{"text":"hi","context":{}}`},
			{http.MethodPost, "/session/reset?project=acme/tools&board=build", `{`},
			{http.MethodPut, "/session/model?project=acme/tools&board=build", `{`},
			{http.MethodPut, "/session/model?project=acme/tools&board=build", `{"model":"  "}`},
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
		wantStatus := api.ProjectSessionStatus{Project: "acme/tools", Board: "build", Live: true, Busy: false, Model: "fast", Files: []api.ProjectSessionFile{}}
		sessions := &stubSessions{
			status:  wantStatus,
			modelSt: api.ProjectSessionStatus{Project: "acme/tools", Board: "build", Model: "fast", Files: []api.ProjectSessionFile{}},
		}
		srv := sessionResourceServer(sessions)

		rec := doSession(t, srv, http.MethodGet, "/session?project=acme/tools&board=build", "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("GET session = %d %s", rec.Code, rec.Body.String())
		}
		var got api.ProjectSessionStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Project != "acme/tools" || got.Board != "build" || !got.Live || got.Model != "fast" || sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
			t.Errorf("GET session = %+v, lookup %q/%q", got, sessions.gotProject, sessions.gotBoard)
		}

		rec = doSession(t, srv, http.MethodPost, "/session/messages?project=acme/tools&board=build",
			`{"text":"hi","mode":"steer","context":{"card":"944b0556","file":"main.go"}}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST messages = %d %s", rec.Code, rec.Body.String())
		}
		if sessions.gotReq.Text != "hi" || sessions.gotReq.Mode != "steer" || sessions.gotReq.Context == nil ||
			sessions.gotReq.Context.Card != "944b0556" || sessions.gotReq.Context.File != "main.go" ||
			sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
			t.Errorf("send request = %+v, lookup %q/%q", sessions.gotReq, sessions.gotProject, sessions.gotBoard)
		}

		for _, rt := range []route{
			{http.MethodPost, "/session/abort?project=acme/tools&board=build", ""},
			{http.MethodPost, "/session/new?project=acme/tools&board=build", ""},
			{http.MethodPost, "/session/compact?project=acme/tools&board=build", ""},
		} {
			if rec := doSession(t, srv, rt.method, rt.path, rt.body); rec.Code != http.StatusAccepted {
				t.Errorf("%s %s = %d %s", rt.method, rt.path, rec.Code, rec.Body.String())
			}
			if sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
				t.Errorf("%s %s lookup = %q/%q", rt.method, rt.path, sessions.gotProject, sessions.gotBoard)
			}
		}

		if rec := doSession(t, srv, http.MethodPost, "/session/reset?project=acme/tools&board=build", `{"branch":"dev"}`); rec.Code != http.StatusAccepted || sessions.gotBranch != "dev" || sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
			t.Errorf("reset branch = %d %s branch %q lookup %q/%q", rec.Code, rec.Body.String(), sessions.gotBranch, sessions.gotProject, sessions.gotBoard)
		}
		if rec := doSession(t, srv, http.MethodPost, "/session/reset?project=acme/tools&board=build", ""); rec.Code != http.StatusAccepted || sessions.gotBranch != "" || sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
			t.Errorf("reset default = %d %s branch %q lookup %q/%q", rec.Code, rec.Body.String(), sessions.gotBranch, sessions.gotProject, sessions.gotBoard)
		}

		rec = doSession(t, srv, http.MethodPut, "/session/model?project=acme/tools&board=build", `{"model":"fast"}`)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("PUT model = %d %s", rec.Code, rec.Body.String())
		}
		var modelStatus api.ProjectSessionStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &modelStatus); err != nil {
			t.Fatal(err)
		}
		if modelStatus.Model != "fast" || modelStatus.Board != "build" || sessions.gotModel != "fast" || sessions.gotProject != "acme/tools" || sessions.gotBoard != "build" {
			t.Errorf("PUT model = %+v, lookup %q/%q", modelStatus, sessions.gotProject, sessions.gotModel)
		}
	})
}

func TestSessionRoutes_RequiresBoard(t *testing.T) {
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/session", ""},
		{http.MethodPost, "/session/messages", `{"text":"hi"}`},
		{http.MethodPost, "/session/abort", ""},
		{http.MethodPost, "/session/new", ""},
		{http.MethodPost, "/session/reset", ""},
		{http.MethodPut, "/session/model", `{"model":"fast"}`},
		{http.MethodPost, "/session/compact", ""},
	}
	for _, missing := range []string{"", "&board=", "&board=%20"} {
		for _, rt := range routes {
			sessions := &stubSessions{}
			path := rt.path + "?project=acme/tools" + missing
			rec := doSession(t, sessionResourceServer(sessions), rt.method, path, rt.body)
			if rec.Code != http.StatusBadRequest || sessionErrorCode(t, rec) != "invalid_request" {
				t.Errorf("%s %s = %d %s", rt.method, path, rec.Code, rec.Body.String())
			}
			if len(sessions.calls) != 0 {
				t.Errorf("%s %s called service: %v", rt.method, path, sessions.calls)
			}
		}
	}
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
		{"unknown board", fmt.Errorf("%w: build", session.ErrUnknownBoard), http.StatusNotFound, "unknown_board"},
		{"unknown branch", fmt.Errorf("%w: x", session.ErrUnknownBranch), http.StatusNotFound, "unknown_branch"},
		{"project removed", fmt.Errorf("%w: x", session.ErrProjectRemoved), http.StatusConflict, "project_removed"},
		{"internal", errors.New("boom"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range statusCases {
		t.Run(tc.name, func(t *testing.T) {
			sessions := &stubSessions{statusErr: tc.err}
			rec := doSession(t, sessionResourceServer(sessions), http.MethodGet, "/session?project=acme/tools&board=build", "")
			if rec.Code != tc.status || sessionErrorCode(t, rec) != tc.code {
				t.Errorf("status = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.status, tc.code)
			}
		})
	}
	t.Run("mutation errors", func(t *testing.T) {
		cases := []struct {
			name   string
			err    error
			status int
			code   string
		}{
			{"project removed", fmt.Errorf("%w: acme/tools", session.ErrProjectRemoved), http.StatusConflict, "project_removed"},
			{"unknown board", fmt.Errorf("%w: build", session.ErrUnknownBoard), http.StatusNotFound, "unknown_board"},
		}
		routes := []struct{ method, path, body string }{
			{http.MethodPost, "/session/messages?project=acme/tools&board=build", `{"text":"hi"}`},
			{http.MethodPost, "/session/abort?project=acme/tools&board=build", ""},
			{http.MethodPost, "/session/new?project=acme/tools&board=build", ""},
			{http.MethodPost, "/session/reset?project=acme/tools&board=build", ""},
			{http.MethodPut, "/session/model?project=acme/tools&board=build", `{"model":"fast"}`},
			{http.MethodPost, "/session/compact?project=acme/tools&board=build", ""},
		}
		for _, tc := range cases {
			for _, rt := range routes {
				sessions := &stubSessions{err: tc.err, modelErr: tc.err}
				rec := doSession(t, sessionResourceServer(sessions), rt.method, rt.path, rt.body)
				if rec.Code != tc.status || sessionErrorCode(t, rec) != tc.code {
					t.Errorf("%s %s %s = %d %s, want %d %s", tc.name, rt.method, rt.path, rec.Code, rec.Body.String(), tc.status, tc.code)
				}
			}
		}
	})
}
