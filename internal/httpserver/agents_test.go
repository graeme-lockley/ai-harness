package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/agents"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

// stubPool is an agent pool the test can change; Set records what it was asked.
type stubPool struct {
	mu     sync.Mutex
	agents api.HealthAgents
	err    error
	setErr error
	set    []int
}

func (p *stubPool) Agents(context.Context) (api.HealthAgents, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.agents, p.err
}

func (p *stubPool) Set(_ context.Context, n int) (api.AgentsSet, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.set = append(p.set, n)
	if p.setErr != nil {
		return api.AgentsSet{}, p.setErr
	}
	prev := p.agents.Slots
	p.agents.Slots = n
	return api.AgentsSet{Agents: p.agents, Previous: prev, Note: "flag"}, nil
}

func agentsServer(pool httpserver.AgentPool, cs httpserver.CardService) *httpserver.Server {
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, cs, logging.Discard())
	if pool != nil {
		srv.SetAgents(pool)
	}
	return srv
}

func errorCode(rec *httptest.ResponseRecorder) string {
	var e api.Error
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return fmt.Sprint(rec.Code, " ", e.Error.Code)
}

func TestGetAgents(t *testing.T) {
	pool := &stubPool{agents: api.HealthAgents{Slots: 2, Held: 1, Running: []api.HealthAgentRun{{Slot: 0, CardId: "c0", PiStatus: "idle"}}}}
	rec := do(t, agentsServer(pool, &stubCards{}), http.MethodGet, "/agents", "")
	var got api.HealthAgents
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || got.Slots != 2 || got.Held != 1 || got.Running[0].CardId != "c0" {
		t.Errorf("GET /agents = %d %s", rec.Code, rec.Body.String())
	}
	for name, srv := range map[string]*httpserver.Server{
		"no pool":    agentsServer(nil, &stubCards{}),
		"no store":   agentsServer(pool, nil),
		"read fails": agentsServer(&stubPool{err: errors.New("locked")}, &stubCards{}),
	} {
		if got := errorCode(do(t, srv, http.MethodGet, "/agents", "")); got != "503 store_unavailable" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestSetAgents(t *testing.T) {
	pool := &stubPool{agents: api.HealthAgents{Slots: 2, Running: []api.HealthAgentRun{}}}
	rec := do(t, agentsServer(pool, &stubCards{}), http.MethodPut, "/agents", `{"agents": 0}`)
	var got api.AgentsSet
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || got.Agents.Slots != 0 || got.Previous != 2 || got.Note != "flag" {
		t.Errorf("PUT /agents = %d %s", rec.Code, rec.Body.String())
	}
	for _, tc := range []struct {
		name string
		srv  *httpserver.Server
		body string
		want string
	}{
		{"no pool", agentsServer(nil, &stubCards{}), `{"agents": 1}`, "503 store_unavailable"},
		{"not JSON", agentsServer(pool, &stubCards{}), `three`, "400 invalid_request"},
		{"no agents", agentsServer(pool, &stubCards{}), `{}`, "400 invalid_request"},
		{"negative", agentsServer(&stubPool{setErr: fmt.Errorf("%w: -1", agents.ErrInvalid)}, &stubCards{}), `{"agents": -1}`, "400 invalid_request"},
		{"write fails", agentsServer(&stubPool{setErr: fmt.Errorf("%w: read-only", agents.ErrConfigWrite)}, &stubCards{}), `{"agents": 1}`, "500 config_write_failed"},
		{"read fails", agentsServer(&stubPool{setErr: errors.New("locked")}, &stubCards{}), `{"agents": 1}`, "503 store_unavailable"},
	} {
		if got := errorCode(do(t, tc.srv, http.MethodPut, "/agents", tc.body)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if fmt.Sprint(pool.set) != "[0]" {
		t.Errorf("a rejected request reached the pool: %v", pool.set)
	}
}

func TestAgentsStreamAcceptsUIOrigin(t *testing.T) {
	logs := &syncLogs{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	pool := &stubPool{agents: api.HealthAgents{Slots: 1, Running: []api.HealthAgentRun{}}}
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, &stubCards{}, log)
	srv.SetAgents(pool)
	hub := boardstream.New(log)
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	srv.SetGuard(httpserver.NewGuard(ts.Listener.Addr().String(), nil))
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/agents", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://127.0.0.1:8742"}},
	})
	if err != nil {
		t.Fatalf("UI origin was refused: %v", err)
	}
	defer c.CloseNow()
	_, data, err := c.Read(ctx)
	var m boardstream.AgentsMessage
	if err != nil || json.Unmarshal(data, &m) != nil || m.Type != boardstream.TypeAgents || m.Data.Slots != 1 {
		t.Fatalf("first %s: %v", data, err)
	}
}

func TestAgentsStream(t *testing.T) {
	logs := &syncLogs{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	pool := &stubPool{agents: api.HealthAgents{Slots: 1, Running: []api.HealthAgentRun{}}}
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, &stubCards{}, log)
	srv.SetAgents(pool)
	hub := boardstream.New(log)
	srv.SetHub(hub)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hub.Close()
		ts.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws/agents", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	read := func() boardstream.AgentsMessage {
		t.Helper()
		_, data, err := c.Read(ctx)
		var m boardstream.AgentsMessage
		if err != nil || json.Unmarshal(data, &m) != nil {
			t.Fatalf("read %s: %v", data, err)
		}
		return m
	}
	if m := read(); m.Type != boardstream.TypeAgents || m.Data.Slots != 1 {
		t.Errorf("first = %+v", m)
	}
	pool.Set(ctx, 3)
	hub.Changed()
	if m := read(); m.Data.Slots != 3 {
		t.Errorf("after resize = %+v", m)
	}

	for name, s := range map[string]*httpserver.Server{
		"no hub":  agentsServer(pool, &stubCards{}),
		"no pool": func() *httpserver.Server { s := agentsServer(nil, &stubCards{}); s.SetHub(hub); return s }(),
	} {
		if got := errorCode(get(t, s, "/ws/agents")); got != "503 store_unavailable" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if rec := get(t, srv, "/ws/agents"); rec.Code == http.StatusOK || rec.Code == http.StatusSwitchingProtocols {
		t.Errorf("a plain GET was upgraded: %d", rec.Code)
	}
}

func TestSessionSeatIndependentFromAgentsAndWIP(t *testing.T) {
	// The session seat is separate from the pipeline agent slot pool.
	// Starting Pi on a session does not increment held agent slots, occupy an agent slot, or change WIP.
	pool := &stubPool{agents: api.HealthAgents{
		Slots: 1,
		Held:  1,
		Running: []api.HealthAgentRun{
			{Slot: 0, CardId: "card-123", Project: "acme/tools", PiStatus: "running"},
		},
	}}
	srv := agentsServer(pool, &stubCards{})
	sessions := &stubSessions{}
	srv.SetSessions(sessions)

	// Verify GET /agents before session interaction: 1 slot, 1 held.
	rec := do(t, srv, http.MethodGet, "/agents", "")
	var before api.HealthAgents
	if err := json.Unmarshal(rec.Body.Bytes(), &before); rec.Code != http.StatusOK || err != nil || before.Held != 1 || before.Slots != 1 {
		t.Fatalf("GET /agents before = %d %s", rec.Code, rec.Body.String())
	}

	// Send a session message starting the session runner seat.
	msgRec := do(t, srv, http.MethodPost, "/session/messages?project=acme/tools&board=build", `{"text":"hello"}`)
	if msgRec.Code != http.StatusAccepted {
		t.Fatalf("POST /session/messages = %d %s", msgRec.Code, msgRec.Body.String())
	}
	if len(sessions.calls) != 1 || sessions.calls[0] != "send" || sessions.gotReq.Text != "hello" {
		t.Fatalf("sessions.calls = %v, gotReq = %+v", sessions.calls, sessions.gotReq)
	}

	// Verify GET /agents after session message: slot pool, held count, and running card are unaltered.
	recAfter := do(t, srv, http.MethodGet, "/agents", "")
	var after api.HealthAgents
	if err := json.Unmarshal(recAfter.Body.Bytes(), &after); recAfter.Code != http.StatusOK || err != nil {
		t.Fatalf("GET /agents after = %d %s", recAfter.Code, recAfter.Body.String())
	}
	if after.Slots != 1 || after.Held != 1 || len(after.Running) != 1 || after.Running[0].CardId != "card-123" {
		t.Errorf("GET /agents modified by session: %+v", after)
	}

	// Resizing the agent pool via PUT /agents alters pipeline agent capacity independently.
	putRec := do(t, srv, http.MethodPut, "/agents", `{"agents": 2}`)
	var setRes api.AgentsSet
	if err := json.Unmarshal(putRec.Body.Bytes(), &setRes); putRec.Code != http.StatusOK || err != nil || setRes.Agents.Slots != 2 {
		t.Fatalf("PUT /agents = %d %s", putRec.Code, putRec.Body.String())
	}

	// GET /agents confirms new slot capacity while held run continues unchanged.
	recFinal := do(t, srv, http.MethodGet, "/agents", "")
	var finalAgents api.HealthAgents
	if err := json.Unmarshal(recFinal.Body.Bytes(), &finalAgents); recFinal.Code != http.StatusOK || err != nil {
		t.Fatalf("GET /agents final = %d %s", recFinal.Code, recFinal.Body.String())
	}
	if finalAgents.Slots != 2 || finalAgents.Held != 1 || len(finalAgents.Running) != 1 || finalAgents.Running[0].CardId != "card-123" {
		t.Errorf("GET /agents after PUT unexpected: %+v", finalAgents)
	}
}
