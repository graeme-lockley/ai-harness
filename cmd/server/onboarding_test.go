package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/onboarding"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/runner"
)

type fakeOnboardingManager struct {
	started  int
	shutdown int
}

func (f *fakeOnboardingManager) Start(context.Context, onboarding.StartRequest) (onboarding.Session, error) {
	f.started++
	return onboarding.Session{}, errors.New("not used")
}

func (f *fakeOnboardingManager) Apply(context.Context, string) (onboarding.ApplyResult, error) {
	return onboarding.ApplyResult{}, errors.New("not used")
}

func (f *fakeOnboardingManager) Finish(context.Context, string) (project.Project, error) {
	return project.Project{}, errors.New("not used")
}

func (f *fakeOnboardingManager) Get(string) (onboarding.Session, bool) {
	return onboarding.Session{}, false
}

func (f *fakeOnboardingManager) Cancel(string) (bool, error) { return false, nil }

func (f *fakeOnboardingManager) Shutdown() { f.shutdown++ }

func TestServerWiresOnboardingAndShutsItDown(t *testing.T) {
	home := t.TempDir()
	d, addrs := testDeps(map[string]string{})
	fake := &fakeOnboardingManager{}
	var got onboarding.Config
	var gotLog *slog.Logger
	d.newOnboarding = func(cfg onboarding.Config) httpserver.Onboarder {
		got = cfg
		gotLog = cfg.Log
		return fake
	}
	r := start(t, []string{"-home", home, "-log-format", "json"}, d, addrs)

	resp, err := http.Get("http://" + r.addr + "/projects/setup/unknown")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /projects/setup/unknown = %d, want 404 from wired onboarder", resp.StatusCode)
	}
	if fake.shutdown != 0 {
		t.Fatalf("shutdown called before stop: %d", fake.shutdown)
	}
	r.stop(t)
	if fake.shutdown != 1 {
		t.Fatalf("shutdown calls = %d, want 1", fake.shutdown)
	}
	if got.Git == nil || got.Projects == nil || got.Register == nil || got.Transient == nil || got.Models == nil || got.RemoteFor == nil || gotLog == nil {
		t.Fatalf("onboarding config missing seams: %+v", got)
	}
	g, ok := got.Git.(gitclient.Exec)
	if !ok || g.Log != gotLog {
		t.Fatalf("Git = %#v, want gitclient.Exec with server logger", got.Git)
	}
	if _, ok := got.Transient.(*runner.Hub); !ok {
		t.Fatalf("Transient = %T, want *runner.Hub", got.Transient)
	}
	if got.WorkspacesDir != filepath.Join(home, "workspaces") || got.RunsDir != filepath.Join(home, "runs") {
		t.Fatalf("dirs = %q, %q", got.WorkspacesDir, got.RunsDir)
	}
}

func TestRun_ShutsDownOnboardingOnEarlyExit(t *testing.T) {
	home := t.TempDir()
	d, _ := testDeps(map[string]string{})
	fake := &fakeOnboardingManager{}
	called := false
	d.newOnboarding = func(onboarding.Config) httpserver.Onboarder {
		called = true
		return fake
	}
	d.listen = func(string, string) (net.Listener, error) { return nil, errors.New("listen failed") }
	var stderr syncBuffer
	if code := run(context.Background(), []string{"-home", home}, &stderr, d); code != 1 {
		t.Fatalf("exit code = %d, want 1: %s", code, stderr.String())
	}
	if !called || fake.shutdown != 1 {
		t.Fatalf("newOnboarding called=%v shutdown=%d, want true, 1", called, fake.shutdown)
	}
	if !strings.Contains(stderr.String(), "listen failed") {
		t.Fatalf("stderr missing listen failure: %s", stderr.String())
	}
}

func TestRun_DefaultOnboardingSeamOnEarlyExit(t *testing.T) {
	home := t.TempDir()
	d, _ := testDeps(map[string]string{})
	d.newOnboarding = nil
	d.listen = func(string, string) (net.Listener, error) { return nil, errors.New("listen failed") }
	var stderr syncBuffer
	if code := run(context.Background(), []string{"-home", home}, &stderr, d); code != 1 {
		t.Fatalf("exit code = %d, want 1: %s", code, stderr.String())
	}
}
