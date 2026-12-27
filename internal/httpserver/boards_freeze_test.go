package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

type stubFreezer struct {
	states    map[boardstate.Key]bool
	statesErr error
	inflight  map[boardstate.Key]int
	setErr    error
	gotKeys   []boardstate.Key
	gotFrozen bool
}

func (f *stubFreezer) States(context.Context) (map[boardstate.Key]bool, error) {
	return f.states, f.statesErr
}

func (f *stubFreezer) Set(_ context.Context, keys []boardstate.Key, frozen bool) ([]boardstate.Entry, error) {
	f.gotKeys = append([]boardstate.Key(nil), keys...)
	f.gotFrozen = frozen
	if f.setErr != nil {
		return nil, f.setErr
	}
	out := make([]boardstate.Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, boardstate.Entry{Key: k, Frozen: frozen, InFlight: f.inflight[k]})
	}
	return out, nil
}

func freezeBoardList() []project.ProjectBoards {
	return []project.ProjectBoards{
		{
			Project: project.Project{ID: "p1", Name: "acme/tools"},
			Boards: []board.Loaded{
				{Ref: board.BoardRef{ID: "build", Priority: 2}, Errors: []string{"not checked"}},
				{Ref: board.BoardRef{ID: "plan", Priority: 1}, Errors: []string{"not checked"}},
			},
		},
		{
			Project: project.Project{ID: "p2", Name: "other/tools"},
			Boards: []board.Loaded{
				{Ref: board.BoardRef{ID: "build", Priority: 1}, Errors: []string{"not checked"}},
			},
		},
	}
}

func newFreezeServer(boards httpserver.BoardLister, freezer httpserver.BoardFreezer, logs *bytes.Buffer) *httpserver.Server {
	log := logging.Discard()
	if logs != nil {
		log = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, boards, &stubCards{}, log)
	srv.SetBoardFreezer(freezer)
	return srv
}

func parseLogRecords(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad log record %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func recordsFor(t *testing.T, logs *bytes.Buffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, rec := range parseLogRecords(t, logs) {
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func TestGetBoards_BoardFrozenState(t *testing.T) {
	pbs := freezeBoardList()
	t.Run("stored true and false and missing default", func(t *testing.T) {
		states := map[boardstate.Key]bool{
			{ProjectID: "p1", Board: "build"}: false,
			{ProjectID: "p1", Board: "plan"}:  true,
		}
		srv := newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{states: states}, nil)
		rec := get(t, srv, "/boards")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var snap api.BoardsSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, p := range snap.Projects {
			for _, b := range p.Boards {
				got[p.Name+"/"+b.Id] = b.Frozen
			}
		}
		want := map[string]bool{
			"acme/tools/build":  false,
			"acme/tools/plan":   true,
			"other/tools/build": true,
		}
		if len(got) != len(want) {
			t.Fatalf("frozen states = %v, want %v", got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s frozen = %v, want %v", k, got[k], v)
			}
		}
	})
	t.Run("nil freezer defaults frozen", func(t *testing.T) {
		srv := newFreezeServer(stubBoards{pbs: pbs}, nil, nil)
		rec := get(t, srv, "/boards")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var snap api.BoardsSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		for _, p := range snap.Projects {
			for _, b := range p.Boards {
				if !b.Frozen {
					t.Errorf("%s/%s frozen = false, want default true", p.Name, b.Id)
				}
			}
		}
	})
	t.Run("states error maps 503", func(t *testing.T) {
		srv := newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{statesErr: errors.New("states failed")}, nil)
		rec := get(t, srv, "/boards")
		var e api.Error
		if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &e) != nil ||
			e.Error.Code != "store_unavailable" {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestBoardStream_CarriesFrozen(t *testing.T) {
	t.Run("nil freezer defaults frozen", func(t *testing.T) {
		e := newStreamEnv(t)
		c := e.dial(t, 0)
		m := readMessage(t, c)
		if !m.Data.Board.Frozen {
			t.Fatalf("stream board frozen = false, want default true: %+v", m)
		}
	})
	t.Run("stored active state reaches stream", func(t *testing.T) {
		e := newStreamEnv(t)
		e.srv.SetBoardFreezer(&stubFreezer{states: map[boardstate.Key]bool{
			{ProjectID: streamProject, Board: "build"}: false,
		}})
		c := e.dial(t, 0)
		m := readMessage(t, c)
		if m.Data.Board.Frozen {
			t.Fatalf("stream board frozen = true, want stored false: %+v", m)
		}
	})
}

func TestFreezeResumeBoards(t *testing.T) {
	pbs := freezeBoardList()

	t.Run("freeze one board", func(t *testing.T) {
		f := &stubFreezer{inflight: map[boardstate.Key]int{
			{ProjectID: "p1", Board: "build"}: 2,
		}}
		var logs bytes.Buffer
		srv := newFreezeServer(stubBoards{pbs: pbs}, f, &logs)
		rec := post(t, srv, "/boards/freeze", `{"project":" acme/tools ","board":" build "}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var got api.BoardFreezeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := []api.BoardFreezeState{{Project: "acme/tools", Board: "build", Frozen: true, InFlight: 2}}
		if len(got.Boards) != 1 || got.Boards[0] != want[0] {
			t.Fatalf("response = %+v, want %+v", got.Boards, want)
		}
		if len(f.gotKeys) != 1 || f.gotKeys[0] != (boardstate.Key{ProjectID: "p1", Board: "build"}) || !f.gotFrozen {
			t.Fatalf("Set keys = %v frozen = %v", f.gotKeys, f.gotFrozen)
		}
		recs := recordsFor(t, &logs, "board frozen")
		if len(recs) != 1 {
			t.Fatalf("frozen logs = %v", recs)
		}
		r := recs[0]
		if r["level"] != "INFO" || r["project"] != "acme/tools" || r["board"] != "build" ||
			r["all"] != false || r["in_flight"] != float64(2) {
			t.Errorf("log = %v", r)
		}
		if strings.Contains(logs.String(), "card body") || strings.Contains(logs.String(), "ghp_secret") {
			t.Errorf("sensitive content logged: %s", logs.String())
		}
	})

	t.Run("resume one board", func(t *testing.T) {
		f := &stubFreezer{inflight: map[boardstate.Key]int{
			{ProjectID: "p2", Board: "build"}: 1,
		}}
		var logs bytes.Buffer
		srv := newFreezeServer(stubBoards{pbs: pbs}, f, &logs)
		rec := post(t, srv, "/boards/resume", `{"project":"other/tools","board":"build"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var got api.BoardFreezeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Boards) != 1 || got.Boards[0] != (api.BoardFreezeState{Project: "other/tools", Board: "build", Frozen: false, InFlight: 1}) {
			t.Fatalf("response = %+v", got.Boards)
		}
		if len(f.gotKeys) != 1 || f.gotKeys[0] != (boardstate.Key{ProjectID: "p2", Board: "build"}) || f.gotFrozen {
			t.Fatalf("Set keys = %v frozen = %v", f.gotKeys, f.gotFrozen)
		}
		recs := recordsFor(t, &logs, "board resumed")
		if len(recs) != 1 {
			t.Fatalf("resumed logs = %v", recs)
		}
		r := recs[0]
		if r["level"] != "INFO" || r["project"] != "other/tools" || r["board"] != "build" ||
			r["all"] != false || r["in_flight"] != float64(1) {
			t.Errorf("log = %v", r)
		}
	})

	t.Run("freeze all with empty body", func(t *testing.T) {
		f := &stubFreezer{inflight: map[boardstate.Key]int{
			{ProjectID: "p1", Board: "build"}: 2,
			{ProjectID: "p2", Board: "build"}: 1,
		}}
		var logs bytes.Buffer
		srv := newFreezeServer(stubBoards{pbs: pbs}, f, &logs)
		rec := post(t, srv, "/boards/freeze", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var got api.BoardFreezeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		wantBoards := []api.BoardFreezeState{
			{Project: "acme/tools", Board: "build", Frozen: true, InFlight: 2},
			{Project: "acme/tools", Board: "plan", Frozen: true, InFlight: 0},
			{Project: "other/tools", Board: "build", Frozen: true, InFlight: 1},
		}
		wantKeys := []boardstate.Key{
			{ProjectID: "p1", Board: "build"},
			{ProjectID: "p1", Board: "plan"},
			{ProjectID: "p2", Board: "build"},
		}
		if len(got.Boards) != len(wantBoards) {
			t.Fatalf("response = %+v", got.Boards)
		}
		for i := range wantBoards {
			if got.Boards[i] != wantBoards[i] {
				t.Errorf("board[%d] = %+v, want %+v", i, got.Boards[i], wantBoards[i])
			}
		}
		if len(f.gotKeys) != len(wantKeys) {
			t.Fatalf("keys = %v", f.gotKeys)
		}
		for i := range wantKeys {
			if f.gotKeys[i] != wantKeys[i] {
				t.Errorf("key[%d] = %+v, want %+v", i, f.gotKeys[i], wantKeys[i])
			}
		}
		if !f.gotFrozen {
			t.Error("Set frozen = false, want true")
		}
		recs := recordsFor(t, &logs, "board frozen")
		if len(recs) != len(wantBoards) {
			t.Fatalf("frozen logs = %v", recs)
		}
		for i, r := range recs {
			if r["level"] != "INFO" || r["project"] != wantBoards[i].Project || r["board"] != wantBoards[i].Board ||
				r["all"] != true || r["in_flight"] != float64(wantBoards[i].InFlight) {
				t.Errorf("log[%d] = %v", i, r)
			}
		}
	})

	t.Run("resume all with object body", func(t *testing.T) {
		f := &stubFreezer{}
		var logs bytes.Buffer
		srv := newFreezeServer(stubBoards{pbs: pbs}, f, &logs)
		rec := post(t, srv, "/boards/resume", `{}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var got api.BoardFreezeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Boards) != 3 {
			t.Fatalf("response = %+v", got.Boards)
		}
		for _, b := range got.Boards {
			if b.Frozen {
				t.Errorf("resumed board frozen = true: %+v", b)
			}
		}
		if f.gotFrozen {
			t.Error("Set frozen = true, want false")
		}
		recs := recordsFor(t, &logs, "board resumed")
		if len(recs) != 3 {
			t.Fatalf("resumed logs = %v", recs)
		}
		for _, r := range recs {
			if r["level"] != "INFO" || r["all"] != true || r["in_flight"] != float64(0) {
				t.Errorf("log = %v", r)
			}
		}
	})

	t.Run("all on empty served set", func(t *testing.T) {
		f := &stubFreezer{}
		var logs bytes.Buffer
		srv := newFreezeServer(stubBoards{}, f, &logs)
		rec := post(t, srv, "/boards/freeze", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var got api.BoardFreezeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Boards == nil || len(got.Boards) != 0 {
			t.Fatalf("boards = %#v, want empty array", got.Boards)
		}
		if len(f.gotKeys) != 0 {
			t.Fatalf("keys = %v, want empty", f.gotKeys)
		}
		recs := recordsFor(t, &logs, "board frozen")
		if len(recs) != 1 {
			t.Fatalf("frozen logs = %v", recs)
		}
		r := recs[0]
		if r["level"] != "INFO" || r["project"] != "" || r["board"] != "" ||
			r["all"] != true || r["in_flight"] != float64(0) {
			t.Errorf("log = %v", r)
		}
	})
}

func TestFreezeResumeBoards_Errors(t *testing.T) {
	pbs := freezeBoardList()
	oversize := `{"project":"acme/tools","board":"` + strings.Repeat("a", (64<<10)+10) + `"}`
	cases := []struct {
		name   string
		srv    func(logs *bytes.Buffer) *httpserver.Server
		path   string
		body   string
		status int
		code   string
	}{
		{
			name:   "nil boards",
			srv:    func(logs *bytes.Buffer) *httpserver.Server { return newFreezeServer(nil, &stubFreezer{}, logs) },
			path:   "/boards/freeze",
			body:   `{}`,
			status: http.StatusServiceUnavailable,
			code:   "store_unavailable",
		},
		{
			name:   "nil freezer",
			srv:    func(logs *bytes.Buffer) *httpserver.Server { return newFreezeServer(stubBoards{pbs: pbs}, nil, logs) },
			path:   "/boards/resume",
			body:   `{}`,
			status: http.StatusServiceUnavailable,
			code:   "store_unavailable",
		},
		{
			name: "malformed json",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "unknown field",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"acme/tools","board":"build","note":"ghp_secret"}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "wrong type",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":7,"board":"build"}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "trailing json",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"acme/tools","board":"build"}{}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "blank project",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"  ","board":"build"}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "blank board",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/resume",
			body:   `{"project":"acme/tools","board":""}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "partial project",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"acme/tools"}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "partial board",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/resume",
			body:   `{"board":"build"}`,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "oversize body",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   oversize,
			status: http.StatusBadRequest,
			code:   "invalid_request",
		},
		{
			name: "unknown project",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"nope/x","board":"build"}`,
			status: http.StatusNotFound,
			code:   "unknown_project",
		},
		{
			name: "unknown board",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{"project":"acme/tools","board":"archive"}`,
			status: http.StatusNotFound,
			code:   "unknown_board",
		},
		{
			name: "wrong project board",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{}, logs)
			},
			path:   "/boards/resume",
			body:   `{"project":"other/tools","board":"plan"}`,
			status: http.StatusNotFound,
			code:   "unknown_board",
		},
		{
			name: "boards store error",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{err: errors.New("list failed")}, &stubFreezer{}, logs)
			},
			path:   "/boards/freeze",
			body:   `{}`,
			status: http.StatusServiceUnavailable,
			code:   "store_unavailable",
		},
		{
			name: "set store error",
			srv: func(logs *bytes.Buffer) *httpserver.Server {
				return newFreezeServer(stubBoards{pbs: pbs}, &stubFreezer{setErr: errors.New("write failed")}, logs)
			},
			path:   "/boards/resume",
			body:   `{"project":"acme/tools","board":"build"}`,
			status: http.StatusServiceUnavailable,
			code:   "store_unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			rec := post(t, tc.srv(&logs), tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
				t.Fatalf("body = %s, want code %q", rec.Body.String(), tc.code)
			}
			if rec.Body.Len() > 0 && strings.Contains(rec.Body.String(), "ghp_secret") {
				t.Errorf("response echoed request body: %s", rec.Body.String())
			}
			if strings.Contains(logs.String(), "ghp_secret") || strings.Contains(logs.String(), `"note"`) {
				t.Errorf("request body logged: %s", logs.String())
			}
		})
	}
}
