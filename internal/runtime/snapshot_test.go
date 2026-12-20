package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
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

type stubSlots struct {
	held []cards.HeldSlot
	err  error
}

func (s stubSlots) Slots(context.Context) ([]cards.HeldSlot, error) { return s.held, s.err }

func TestHealth_Slots(t *testing.T) {
	s := New("127.0.0.1:1", 3, "/runs", "")
	s.SetStore("/db", nil, stubLister{})
	status := map[string]string{"c0": "running", "c1": "stopped"}
	s.SetSlots(stubSlots{held: []cards.HeldSlot{
		{Slot: 0, Card: "c0", Project: "acme/tools", Running: true, Log: "/runs/c0/r1.log"},
		{Slot: 1, Card: "c1", Project: "acme/tools", Running: false, Log: "/runs/c1/r2.log"},
		{Slot: 2, Card: "c2", Project: "acme/web", Running: true},
	}}, func(card string) string { return status[card] })
	h := s.Health(context.Background())
	want := []api.HealthAgentRun{
		{Slot: 0, CardId: "c0", Project: "acme/tools", PiStatus: "running", LogUrl: "/runs/c0/r1.log"},
		{Slot: 1, CardId: "c1", Project: "acme/tools", PiStatus: Idle, LogUrl: "/runs/c1/r2.log"},
		{Slot: 2, CardId: "c2", Project: "acme/web", PiStatus: Idle},
	}
	if h.Agents.Held != 3 || h.Agents.Slots != 3 || !reflect.DeepEqual(h.Agents.Running, want) {
		t.Errorf("agents = %+v", h.Agents)
	}
	links := []api.HealthLogLink{{Slot: 0, Path: "/runs/c0/r1.log"}, {Slot: 1, Path: "/runs/c1/r2.log"}}
	if !reflect.DeepEqual(h.Logs.Slots, links) {
		t.Errorf("log links = %+v", h.Logs.Slots)
	}

	s.SetSlots(stubSlots{err: errors.New("locked")}, nil)
	if h := s.Health(context.Background()); h.Status != api.HealthStatusUnavailable || h.Store.Error != "locked" {
		t.Errorf("slots failing = %+v", h)
	}
}
