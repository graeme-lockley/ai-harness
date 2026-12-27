package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

type stubLister struct {
	ps  []project.Project
	err error
}

func (s stubLister) List(context.Context) ([]project.Project, error) { return s.ps, s.err }

func TestNew_Defaults(t *testing.T) {
	s := New("", -1, "", "")
	if s.Listen != DefaultListen {
		t.Errorf("Listen = %q, want %q", s.Listen, DefaultListen)
	}
	if s.AgentSlots != DefaultAgentSlots {
		t.Errorf("AgentSlots = %d, want %d", s.AgentSlots, DefaultAgentSlots)
	}
	if s.Version != DefaultVersion {
		t.Errorf("Version = %q, want %q", s.Version, DefaultVersion)
	}
}

func TestNew_Explicit(t *testing.T) {
	s := New("127.0.0.1:9", 3, "/logs", "/home/logs/server.log")
	if s.Listen != "127.0.0.1:9" || s.AgentSlots != 3 || s.LogRoot != "/logs" || s.ServerLog != "/home/logs/server.log" {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
}

func TestSetListen(t *testing.T) {
	s := New("127.0.0.1:1", 1, "", "")
	s.SetStore("/db", nil, stubLister{})
	s.SetListen("127.0.0.1:2")
	if h := s.Health(context.Background()); h.Listen != "127.0.0.1:2" {
		t.Errorf("listen = %q, want 127.0.0.1:2", h.Listen)
	}
}

func TestHealth_StoreOpenWithProjects(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })
	lookPath = func(file string) (string, error) {
		if file != "pi" {
			t.Fatalf("lookPath(%q)", file)
		}
		return "/bin/pi", nil
	}

	s := New("127.0.0.1:8741", 2, "/tmp/runs", "/tmp/logs/server.log")
	s.SetStore("/home/store/harness.db", nil, stubLister{ps: []project.Project{
		{ID: "u1", Name: "acme/tools", URL: "https://github.com/acme/tools", State: project.StateServing, Boards: []string{"build.board.yaml"}},
		{ID: "u2", Name: "other/tools", URL: "https://github.com/other/tools", State: project.StateError, Error: "pull failed", Boards: []string{}},
	}})
	h := s.Health(context.Background())

	if h.Status != api.HealthStatusOk {
		t.Errorf("status = %q", h.Status)
	}
	if h.Store.State != api.HealthStoreStateOpen || h.Store.Path != "/home/store/harness.db" || h.Store.Error != "" {
		t.Errorf("store = %+v", h.Store)
	}
	if len(h.Projects) != 2 || h.Projects[0].Name != "acme/tools" || h.Projects[1].Error != "pull failed" {
		t.Errorf("projects = %+v", h.Projects)
	}
	if h.Agents.Slots != 2 || h.Agents.Held != 0 || len(h.Agents.Running) != 0 {
		t.Errorf("agents = %+v", h.Agents)
	}
	if h.Logs.Root == nil || *h.Logs.Root != "/tmp/runs" {
		t.Errorf("logs.root = %v", h.Logs.Root)
	}
	if h.Logs.Server != "/tmp/logs/server.log" {
		t.Errorf("logs.server = %q", h.Logs.Server)
	}
	if !h.Pi.Available || h.Pi.Detail != "/bin/pi" {
		t.Errorf("pi = %+v", h.Pi)
	}
}

func TestHealth_StoreNotOpened(t *testing.T) {
	h := New("127.0.0.1:8741", 1, "", "").Health(context.Background())
	if h.Status != api.HealthStatusUnavailable || h.Store.State != api.HealthStoreStateUnavailable || h.Store.Error == "" {
		t.Fatalf("health = %+v", h)
	}
	if h.Projects == nil || len(h.Projects) != 0 {
		t.Fatalf("projects = %v, want empty", h.Projects)
	}
}

func TestHealth_StoreOpenFailed(t *testing.T) {
	s := New("127.0.0.1:8741", 1, "", "")
	s.SetStore("/db", errors.New("disk full"), nil)
	h := s.Health(context.Background())
	if h.Status != api.HealthStatusUnavailable || h.Store.Error != "disk full" || h.Store.Path != "/db" {
		t.Fatalf("health = %+v", h)
	}
}

func TestHealth_ListFails(t *testing.T) {
	s := New("127.0.0.1:8741", 1, "", "")
	s.SetStore("/db", nil, stubLister{err: errors.New("database is locked")})
	h := s.Health(context.Background())
	if h.Status != api.HealthStatusUnavailable || h.Store.Error != "database is locked" {
		t.Fatalf("health = %+v", h)
	}
}

func TestHealth_PiUnavailable(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })
	lookPath = func(string) (string, error) { return "", errors.New("missing") }

	h := New("127.0.0.1:8741", 1, "", "").Health(context.Background())
	if h.Pi.Available || h.Pi.Detail != "pi not found on PATH" {
		t.Fatalf("pi = %+v", h.Pi)
	}
	if h.Logs.Root != nil {
		t.Errorf("logs.root = %v, want nil", *h.Logs.Root)
	}
}

type stubAgents struct {
	agents api.HealthAgents
	err    error
}

func (s stubAgents) Agents(context.Context) (api.HealthAgents, error) { return s.agents, s.err }

func TestHealth_Agents(t *testing.T) {
	s := New("127.0.0.1:1", 3, "/runs", "")
	s.SetStore("/db", nil, stubLister{})
	pool := api.HealthAgents{Slots: 4, Held: 2, Running: []api.HealthAgentRun{
		{Slot: 0, CardId: "c0", Project: "acme/tools", PiStatus: "running", LogUrl: "/runs/c0/r1.log"},
		{Slot: 2, CardId: "c2", Project: "acme/web", PiStatus: "idle"},
	}}
	s.SetAgents(stubAgents{agents: pool})
	h := s.Health(context.Background())
	if !reflect.DeepEqual(h.Agents, pool) {
		t.Errorf("agents = %+v", h.Agents)
	}
	if links := []api.HealthLogLink{{Slot: 0, Path: "/runs/c0/r1.log"}}; !reflect.DeepEqual(h.Logs.Slots, links) {
		t.Errorf("log links = %+v", h.Logs.Slots)
	}

	s.SetAgents(stubAgents{err: errors.New("locked")})
	if h := s.Health(context.Background()); h.Status != api.HealthStatusUnavailable || h.Store.Error != "locked" {
		t.Errorf("agents failing = %+v", h)
	}
}

type stubSessions struct{ sessions []api.HealthSession }

func (s stubSessions) Health() []api.HealthSession { return s.sessions }

func TestHealth_Sessions(t *testing.T) {
	s := New("127.0.0.1:1", 1, "", "")
	s.SetStore("/db", nil, stubLister{})
	if h := s.Health(context.Background()); h.Sessions == nil || len(h.Sessions) != 0 {
		t.Errorf("no sessions = %v, want empty non-nil", h.Sessions)
	}
	live := []api.HealthSession{{
		Project: "acme/tools", Board: "build", Model: "reasoning", Busy: true,
		StartedAt:    time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
		LastActivity: time.Date(2026, 3, 4, 5, 7, 8, 0, time.UTC),
	}}
	s.SetSessions(stubSessions{sessions: live})
	if h := s.Health(context.Background()); !reflect.DeepEqual(h.Sessions, live) {
		t.Errorf("sessions = %+v, want %+v", h.Sessions, live)
	}
}

func TestHealth_ProjectMirror(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	s := New("127.0.0.1:8741", 1, "", "")
	s.SetStore("/db", nil, stubLister{ps: []project.Project{
		{ID: "u1", Name: "acme/unpulled", URL: "https://github.com/acme/unpulled", State: project.StateServing},
		{ID: "u2", Name: "acme/broken", URL: "https://github.com/acme/broken", State: project.StateServing,
			Mirror: project.MirrorStatus{At: at, Error: "git failed: offline"}},
		{ID: "u3", Name: "acme/healthy", URL: "https://github.com/acme/healthy", State: project.StateServing,
			Mirror: project.MirrorStatus{At: at}},
	}})
	h := s.Health(context.Background())
	if len(h.Projects) != 3 {
		t.Fatalf("projects = %+v", h.Projects)
	}
	if h.Projects[0].Mirror != nil {
		t.Errorf("unpulled mirror = %+v, want nil", h.Projects[0].Mirror)
	}
	broken := h.Projects[1].Mirror
	if broken == nil || broken.State != api.HealthProjectMirrorStateFailed || broken.Error != "git failed: offline" ||
		broken.At != at.Format(time.RFC3339) {
		t.Errorf("broken mirror = %+v", broken)
	}
	healthy := h.Projects[2].Mirror
	if healthy == nil || healthy.State != api.HealthProjectMirrorStateOk || healthy.Error != "" ||
		healthy.At != at.Format(time.RFC3339) {
		t.Errorf("healthy mirror = %+v", healthy)
	}
}

func TestHealth_Models(t *testing.T) {
	s := New("127.0.0.1:1", 1, "", "")
	s.SetStore("/db", nil, stubLister{})
	if h := s.Health(context.Background()); h.Models == nil || len(h.Models) != 0 {
		t.Errorf("unset models = %v, want empty non-nil slice", h.Models)
	}

	models := []string{"fast", "reasoning"}
	s.SetModels(models)
	if h := s.Health(context.Background()); !reflect.DeepEqual(h.Models, models) {
		t.Errorf("models = %v, want %v", h.Models, models)
	}

	// Mutating caller's slice does not mutate snapshot
	models[0] = "mutated"
	if h := s.Health(context.Background()); h.Models[0] != "fast" {
		t.Errorf("snapshot mutated from caller slice: %v", h.Models)
	}

	// SetModels(nil) resets to empty slice
	s.SetModels(nil)
	if h := s.Health(context.Background()); h.Models == nil || len(h.Models) != 0 {
		t.Errorf("nil models = %v, want empty non-nil slice", h.Models)
	}
}
