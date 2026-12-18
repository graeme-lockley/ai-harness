package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/syshome"
	"github.com/graeme-lockley/ai-harness/internal/testgit"
)

// syncBuffer lets the test read stderr while run writes it from another goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// testDeps uses a real loopback listener and maps GitHub repos to local bare repos.
func testDeps(remotes map[string]string) (deps, chan string) {
	addrs := make(chan string, 1)
	d := deps{
		listen: func(network, address string) (net.Listener, error) {
			ln, err := net.Listen(network, "127.0.0.1:0")
			if err == nil {
				addrs <- ln.Addr().String()
			}
			return ln, err
		},
		getenv:      func(string) string { return "" },
		resolveHome: syshome.Resolve,
		openStore:   store.Open,
		git:         gitclient.Exec{},
		remoteFor: func(r githubrepo.Repo) string {
			if p, ok := remotes[r.Name()]; ok {
				return p
			}
			return "/no/such/remote"
		},
	}
	return d, addrs
}

type running struct {
	addr   string
	cancel context.CancelFunc
	done   chan int
	stderr *syncBuffer
}

func start(t *testing.T, args []string, d deps, addrs chan string) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{cancel: cancel, done: make(chan int, 1), stderr: &syncBuffer{}}
	go func() { r.done <- run(ctx, args, r.stderr, d) }()
	select {
	case r.addr = <-addrs:
	case code := <-r.done:
		cancel()
		t.Fatalf("run exited early with %d: %s", code, r.stderr.String())
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatal("server did not start")
	}
	return r
}

func (r *running) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	select {
	case code := <-r.done:
		if code != 0 {
			t.Fatalf("exit code = %d: %s", code, r.stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func health(t *testing.T, addr string) (int, api.Health) {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var h api.Health
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, h
}

func TestRun_ReposRegisteredAndServed(t *testing.T) {
	home := t.TempDir()
	remotes := map[string]string{
		"acme/tools":  testgit.Bare(t, "main", testgit.HarnessFiles),
		"other/tools": testgit.Bare(t, "main", testgit.HarnessFiles),
	}
	d, addrs := testDeps(remotes)
	r := start(t, []string{
		"-home", home, "-agents", "2",
		"-repos", "https://github.com/other/tools, https://github.com/acme/tools",
	}, d, addrs)

	code, h := health(t, r.addr)
	if code != http.StatusOK || h.Status != api.StatusOK {
		t.Fatalf("health %d %+v", code, h)
	}
	if h.Store.Path != filepath.Join(home, "store", "harness.db") {
		t.Errorf("store path = %q", h.Store.Path)
	}
	if h.Logs.Root == nil || *h.Logs.Root != filepath.Join(home, "runs") {
		t.Errorf("logs root = %v", h.Logs.Root)
	}
	var got []string
	for _, p := range h.Projects {
		got = append(got, p.Name)
	}
	if !reflect.DeepEqual(got, []string{"other/tools", "acme/tools"}) {
		t.Fatalf("projects = %v", got)
	}

	resp, err := http.Post("http://"+r.addr+"/projects", "application/json",
		strings.NewReader(`{"url":"https://github.com/acme/tools.git"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /projects existing = %d", resp.StatusCode)
	}
	r.stop(t)

	// Restart without --repos: projects are still registered with the same ids.
	d2, addrs2 := testDeps(remotes)
	r2 := start(t, []string{"-home", home}, d2, addrs2)
	_, h2 := health(t, r2.addr)
	if len(h2.Projects) != 2 || h2.Projects[0].ID != h.Projects[0].ID {
		t.Fatalf("after restart projects = %+v", h2.Projects)
	}
	r2.stop(t)
}

func TestRun_StoreUnavailableStillServesHealth(t *testing.T) {
	d, addrs := testDeps(nil)
	d.openStore = func(context.Context, string) (*store.Store, error) { return nil, errors.New("disk on fire") }
	r := start(t, []string{"-home", t.TempDir()}, d, addrs)

	code, h := health(t, r.addr)
	if code != http.StatusServiceUnavailable || h.Store.Error != "disk on fire" {
		t.Fatalf("health %d %+v", code, h)
	}
	resp, err := http.Post("http://"+r.addr+"/projects", "application/json", strings.NewReader(`{"url":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("POST /projects = %d, want 503", resp.StatusCode)
	}
	r.stop(t)
	if !strings.Contains(r.stderr.String(), "store unavailable") {
		t.Errorf("stderr = %q", r.stderr.String())
	}
}

func TestRun_Errors(t *testing.T) {
	ctx := context.Background()
	d, _ := testDeps(nil)

	cases := []struct {
		name string
		args []string
		d    func() deps
		code int
		msg  string
	}{
		{"bad flag", []string{"-not-a-flag"}, nil, 2, ""},
		{"negative agents", []string{"-agents", "-1"}, nil, 2, "--agents must be >= 0"},
		{"home unresolved", nil, func() deps {
			dd := d
			dd.resolveHome = func(string, func(string) string) (string, error) { return "", errors.New("no home") }
			return dd
		}, 1, "no home"},
		{"layout fails", []string{"-home", filepath.Join(fileIn(t), "sub")}, nil, 1, "create"},
		{"bad repos", []string{"-home", t.TempDir(), "-repos", "git@github.com:acme/tools.git"}, nil, 1, "--repos"},
		{"listen fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.listen = func(string, string) (net.Listener, error) { return nil, errors.New("bind failed") }
			return dd
		}, 1, "listen"},
		{"serve fails", []string{"-home", t.TempDir()}, func() deps {
			dd := d
			dd.listen = func(string, string) (net.Listener, error) { return brokenListener{}, nil }
			return dd
		}, 1, "serve:"},
	}
	for _, tc := range cases {
		dd := d
		if tc.d != nil {
			dd = tc.d()
		}
		var stderr bytes.Buffer
		code := run(ctx, tc.args, &stderr, dd)
		if code != tc.code || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q", tc.name, code, stderr.String())
		}
	}
}

func TestSplitRepos(t *testing.T) {
	if got := splitRepos(""); got != nil {
		t.Errorf("empty = %v", got)
	}
	if got := splitRepos(" a , ,b "); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestDefaultDeps(t *testing.T) {
	d := defaultDeps()
	if d.listen == nil || d.getenv == nil || d.resolveHome == nil || d.openStore == nil || d.git == nil || d.remoteFor != nil {
		t.Fatalf("deps = %+v", d)
	}
}

func TestMain_CoversEntrypoint(t *testing.T) {
	oldExit := osExit
	oldArgs := os.Args
	t.Cleanup(func() {
		osExit = oldExit
		os.Args = oldArgs
	})
	var code int
	osExit = func(c int) { code = c }
	os.Args = []string{"server", "-agents", "-1"}
	main()
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}

// fileIn returns the path of a regular file, so creating directories beneath it fails.
func fileIn(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

type brokenListener struct{}

func (brokenListener) Accept() (net.Conn, error) { return nil, errors.New("accept broken") }
func (brokenListener) Close() error              { return nil }
func (brokenListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
}
