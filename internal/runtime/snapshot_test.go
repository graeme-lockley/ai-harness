package runtime

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestNew_Defaults(t *testing.T) {
	s := New("", -1, "")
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
	s := New("127.0.0.1:9", 3, "/logs")
	if s.Listen != "127.0.0.1:9" || s.AgentSlots != 3 || s.LogRoot != "/logs" {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
}

func TestSetListen(t *testing.T) {
	s := New("127.0.0.1:1", 1, "")
	s.SetListen("127.0.0.1:2")
	h := s.Health()
	if h.Listen != "127.0.0.1:2" {
		t.Errorf("listen = %q, want 127.0.0.1:2", h.Listen)
	}
}

func TestHealth_WithLogRootAndPiAvailable(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })
	lookPath = func(file string) (string, error) {
		if file != "pi" {
			t.Fatalf("lookPath(%q)", file)
		}
		return "/bin/pi", nil
	}

	s := New("127.0.0.1:8741", 2, "/tmp/runs")
	h := s.Health()
	if h.Status != "ok" {
		t.Errorf("status = %q", h.Status)
	}
	if h.Agents.Slots != 2 || h.Agents.Held != 0 || len(h.Agents.Running) != 0 {
		t.Errorf("agents = %+v", h.Agents)
	}
	if h.Logs.Root == nil || *h.Logs.Root != "/tmp/runs" {
		t.Errorf("logs.root = %v", h.Logs.Root)
	}
	if !h.Pi.Available || h.Pi.Detail != "/bin/pi" {
		t.Errorf("pi = %+v", h.Pi)
	}
}

func TestHealth_PiUnavailable(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })
	lookPath = func(string) (string, error) { return "", errors.New("missing") }

	h := New("127.0.0.1:8741", 1, "").Health()
	if h.Pi.Available {
		t.Fatal("expected pi unavailable")
	}
	if h.Pi.Detail != "pi not found on PATH" {
		t.Errorf("detail = %q", h.Pi.Detail)
	}
	if h.Logs.Root != nil {
		t.Errorf("logs.root = %v, want nil", *h.Logs.Root)
	}
}

func TestDefaultLogRoot(t *testing.T) {
	orig := userHomeDir
	t.Cleanup(func() { userHomeDir = orig })

	userHomeDir = func() (string, error) { return "/home/op", nil }
	got := DefaultLogRoot()
	want := filepath.Join("/home/op", ".ai-harness", "runs")
	if got != want {
		t.Errorf("DefaultLogRoot() = %q, want %q", got, want)
	}

	userHomeDir = func() (string, error) { return "", errors.New("no home") }
	if DefaultLogRoot() != "" {
		t.Error("expected empty when home errors")
	}

	userHomeDir = func() (string, error) { return "", nil }
	if DefaultLogRoot() != "" {
		t.Error("expected empty when home empty")
	}
}
