package systemrestart

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

type fakeClock struct {
	now    time.Time
	sleeps int
}

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) Sleep(d time.Duration) {
	c.now = c.now.Add(d)
	c.sleeps++
}

type stubAddr string

func (a stubAddr) Network() string { return "tcp" }
func (a stubAddr) String() string  { return string(a) }

type stubConn struct {
	closed bool
}

func (c *stubConn) Read([]byte) (int, error)         { return 0, errors.New("stub read") }
func (c *stubConn) Write(b []byte) (int, error)      { return len(b), nil }
func (c *stubConn) Close() error                     { c.closed = true; return nil }
func (c *stubConn) LocalAddr() net.Addr              { return stubAddr("local") }
func (c *stubConn) RemoteAddr() net.Addr             { return stubAddr("remote") }
func (c *stubConn) SetDeadline(time.Time) error      { return nil }
func (c *stubConn) SetReadDeadline(time.Time) error  { return nil }
func (c *stubConn) SetWriteDeadline(time.Time) error { return nil }

type signalCall struct {
	pid int
	sig syscall.Signal
}

type commandCall struct {
	dir  string
	name string
	args []string
}

type updaterRig struct {
	t      *testing.T
	spec   Spec
	clock  *fakeClock
	deps   UpdaterDeps
	logF   *os.File
	nextID int

	signals       []signalCall
	alive         map[int]bool
	portFreeCalls []string
	dialCalls     []string
	commands      []commandCall
	starts        []*exec.Cmd
	exits         map[int]chan struct{}

	startFn      func(*exec.Cmd) (StartedProcess, error)
	dialFn       func(string, string) (net.Conn, error)
	portFreeFn   func(string) bool
	runCommandFn func(string, string, ...string) (string, error)
	openLogFn    func(string) (*os.File, error)
}

func newUpdaterRig(t *testing.T) *updaterRig {
	t.Helper()
	root, exe := sourceFixture(t)
	mustMkdir(t, filepath.Join(root, "logs"))
	r := &updaterRig{
		t:     t,
		clock: &fakeClock{now: fixedNow},
		alive: map[int]bool{111: true, 222: true},
		exits: map[int]chan struct{}{},
		spec: Spec{
			Root:       root,
			ServerExe:  exe,
			ServerArgs: []string{"--listen", "127.0.0.1:8741", "--secret-arg", "do-not-log"},
			ServerPID:  111,
			Listen:     "127.0.0.1:8741",
			UIPID:      222,
			UIPort:     8742,
			UIAddr:     "127.0.0.1:8741",
			LogPath:    filepath.Join(root, "logs", "restart.log"),
			Env:        []string{"PATH=/usr/bin", "PORT=9999", "HARNESS_ADDR=old", "KEEP=yes"},
		},
		nextID: 1000,
	}
	r.deps = UpdaterDeps{
		Signal: func(pid int, sig syscall.Signal) error {
			r.signals = append(r.signals, signalCall{pid: pid, sig: sig})
			if r.alive[pid] {
				r.alive[pid] = false
			}
			return nil
		},
		Alive: func(pid int) bool { return r.alive[pid] },
		PortFree: func(addr string) bool {
			r.portFreeCalls = append(r.portFreeCalls, addr)
			if r.portFreeFn != nil {
				return r.portFreeFn(addr)
			}
			return true
		},
		Dial: func(network, addr string) (net.Conn, error) {
			r.dialCalls = append(r.dialCalls, addr)
			if r.dialFn != nil {
				return r.dialFn(network, addr)
			}
			return &stubConn{}, nil
		},
		RunCommand: func(dir, name string, args ...string) (string, error) {
			r.commands = append(r.commands, commandCall{dir: dir, name: name, args: append([]string(nil), args...)})
			if r.runCommandFn != nil {
				return r.runCommandFn(dir, name, args...)
			}
			return "", nil
		},
		Start: func(cmd *exec.Cmd) (StartedProcess, error) {
			r.starts = append(r.starts, cmd)
			if r.startFn != nil {
				return r.startFn(cmd)
			}
			return r.startFresh(), nil
		},
		OpenLog: func(path string) (*os.File, error) {
			if r.openLogFn != nil {
				return r.openLogFn(path)
			}
			f, err := openLogAppend(path)
			if err == nil {
				r.logF = f
			}
			return f, err
		},
		Now:   r.clock.Now,
		Sleep: r.clock.Sleep,
	}
	return r
}

func (r *updaterRig) startFresh() StartedProcess {
	r.nextID++
	pid := r.nextID
	r.alive[pid] = true
	exited := make(chan struct{})
	r.exits[pid] = exited
	return StartedProcess{PID: pid, Exited: exited}
}

func (r *updaterRig) readLog() string {
	r.t.Helper()
	data, err := os.ReadFile(r.spec.LogPath)
	if err != nil {
		r.t.Fatalf("ReadFile log: %v", err)
	}
	return string(data)
}

func TestUpdater_StopsExactServerAndUIPIDsAndWaitsForPortsFree(t *testing.T) {
	r := newUpdaterRig(t)
	checks := 0
	r.portFreeFn = func(string) bool {
		checks++
		return checks > 1
	}
	if code := Run(r.spec, r.deps); code != 0 {
		t.Fatalf("Run code = %d, want 0\n%s", code, r.readLog())
	}
	var terrs []int
	for _, s := range r.signals {
		if s.sig != syscall.SIGTERM {
			t.Fatalf("unexpected signal %v for pid %d", s.sig, s.pid)
		}
		terrs = append(terrs, s.pid)
	}
	if !reflect.DeepEqual(terrs, []int{222, 111}) {
		t.Fatalf("TERM pids = %v, want [222 111]", terrs)
	}
	if r.clock.sleeps == 0 {
		t.Fatal("port wait did not sleep while ports were busy")
	}
	wantAddrs := map[string]bool{"127.0.0.1:8742": false, "127.0.0.1:8741": false}
	for _, addr := range r.portFreeCalls {
		if _, ok := wantAddrs[addr]; ok {
			wantAddrs[addr] = true
		}
	}
	for addr, seen := range wantAddrs {
		if !seen {
			t.Fatalf("PortFree did not check %s: %v", addr, r.portFreeCalls)
		}
	}
	if len(r.commands) != 2 || len(r.starts) != 2 {
		t.Fatalf("commands=%d starts=%d, want 2/2", len(r.commands), len(r.starts))
	}
}

func TestUpdater_StopFailureDoesNotPullOrStart(t *testing.T) {
	r := newUpdaterRig(t)
	r.deps.Signal = func(pid int, sig syscall.Signal) error {
		r.signals = append(r.signals, signalCall{pid: pid, sig: sig})
		return nil
	}
	if code := Run(r.spec, r.deps); code != 1 {
		t.Fatalf("Run code = %d, want 1", code)
	}
	if len(r.commands) != 0 || len(r.starts) != 0 {
		t.Fatalf("commands=%d starts=%d, want 0/0", len(r.commands), len(r.starts))
	}
	if !strings.Contains(r.readLog(), "stop failed") {
		t.Fatalf("log missing stop failure:\n%s", r.readLog())
	}
	var kills int
	for _, s := range r.signals {
		if s.sig == syscall.SIGKILL {
			kills++
		}
	}
	if kills != 2 {
		t.Fatalf("SIGKILL count = %d, want 2", kills)
	}
}

func TestUpdater_SignalErrorBranches(t *testing.T) {
	t.Run("TERM error", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.deps.Signal = func(pid int, sig syscall.Signal) error { return errors.New("term boom") }
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if len(r.commands) != 0 {
			t.Fatalf("commands = %d, want 0", len(r.commands))
		}
	})
	t.Run("TERM ESRCH tolerated", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.alive[111] = false
		r.alive[222] = false
		r.deps.Signal = func(pid int, sig syscall.Signal) error { return syscall.ESRCH }
		if code := Run(r.spec, r.deps); code != 0 {
			t.Fatalf("code = %d, want 0\n%s", code, r.readLog())
		}
	})
	t.Run("KILL succeeds after grace", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.deps.Signal = func(pid int, sig syscall.Signal) error {
			r.signals = append(r.signals, signalCall{pid: pid, sig: sig})
			if sig == syscall.SIGKILL {
				r.alive[pid] = false
			}
			return nil
		}
		if code := Run(r.spec, r.deps); code != 0 {
			t.Fatalf("code = %d, want 0\n%s", code, r.readLog())
		}
		var kills int
		for _, s := range r.signals {
			if s.sig == syscall.SIGKILL {
				kills++
			}
		}
		if kills != 2 {
			t.Fatalf("SIGKILL count = %d, want 2", kills)
		}
	})
	t.Run("KILL error", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.deps.Signal = func(pid int, sig syscall.Signal) error {
			if sig == syscall.SIGKILL {
				return errors.New("kill boom")
			}
			return nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if len(r.commands) != 0 {
			t.Fatalf("commands = %d, want 0", len(r.commands))
		}
	})
	t.Run("KILL ESRCH tolerated and dead pid skipped", func(t *testing.T) {
		r := newUpdaterRig(t)
		// UI stays alive through KILL; server pid is already dead and skipped.
		r.alive[111] = true
		r.deps.Signal = func(pid int, sig syscall.Signal) error {
			r.signals = append(r.signals, signalCall{pid: pid, sig: sig})
			if pid == 222 && sig == syscall.SIGKILL {
				return syscall.ESRCH
			}
			if pid == 222 && sig == syscall.SIGTERM {
				return nil
			}
			return nil
		}
		r.deps.Alive = func(pid int) bool { return pid == 222 }
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if len(r.commands) != 0 {
			t.Fatalf("commands = %d, want 0", len(r.commands))
		}
	})
}

func TestUpdater_PortWaitFailureDoesNotPullOrStart(t *testing.T) {
	r := newUpdaterRig(t)
	r.portFreeFn = func(string) bool { return false }
	if code := Run(r.spec, r.deps); code != 1 {
		t.Fatalf("Run code = %d, want 1", code)
	}
	if len(r.commands) != 0 || len(r.starts) != 0 {
		t.Fatalf("commands=%d starts=%d, want 0/0", len(r.commands), len(r.starts))
	}
	if !strings.Contains(r.readLog(), "port wait failed") {
		t.Fatalf("log missing port wait failure:\n%s", r.readLog())
	}
}

func TestUpdater_PullFailureDoesNotBuildOrStart(t *testing.T) {
	r := newUpdaterRig(t)
	r.runCommandFn = func(dir, name string, args ...string) (string, error) {
		return "fatal: https://user:secret@github.com/org/repo.git", errors.New("exit 1 https://user:secret@github.com/org/repo.git")
	}
	if code := Run(r.spec, r.deps); code != 1 {
		t.Fatalf("Run code = %d, want 1", code)
	}
	if len(r.commands) != 1 || r.commands[0].name != "git" {
		t.Fatalf("commands = %+v, want only git", r.commands)
	}
	if len(r.starts) != 0 {
		t.Fatalf("starts = %d, want 0", len(r.starts))
	}
	log := r.readLog()
	if !strings.Contains(log, "git pull failed") {
		t.Fatalf("log missing pull failure:\n%s", log)
	}
	if strings.Contains(log, "secret@") || strings.Contains(log, "user:") {
		t.Fatalf("log leaked credentials:\n%s", log)
	}
}

func TestUpdater_BuildFailureDoesNotStart(t *testing.T) {
	r := newUpdaterRig(t)
	r.runCommandFn = func(dir, name string, args ...string) (string, error) {
		if name == "git" {
			return "pulled\n", nil
		}
		return "", errors.New("build boom")
	}
	if code := Run(r.spec, r.deps); code != 1 {
		t.Fatalf("Run code = %d, want 1", code)
	}
	if len(r.commands) != 2 {
		t.Fatalf("commands = %d, want 2", len(r.commands))
	}
	wantBuild := filepath.Join(r.spec.Root, "scripts", "build.sh")
	if r.commands[1].name != wantBuild || r.commands[1].dir != r.spec.Root {
		t.Fatalf("build command = %+v, want %q in %q", r.commands[1], wantBuild, r.spec.Root)
	}
	if len(r.starts) != 0 {
		t.Fatalf("starts = %d, want 0", len(r.starts))
	}
	if !strings.Contains(r.readLog(), "build failed") {
		t.Fatalf("log missing build failure:\n%s", r.readLog())
	}
}

func TestUpdater_ServerStartFailureStopsFreshServerAndNeverStartsUI(t *testing.T) {
	t.Run("start error", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.startFn = func(*exec.Cmd) (StartedProcess, error) {
			return StartedProcess{}, errors.New("server spawn boom")
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 1 {
			t.Fatalf("starts = %d, want 1 (server only)", len(r.starts))
		}
		if !strings.Contains(r.readLog(), "server start failed") {
			t.Fatalf("log missing server failure:\n%s", r.readLog())
		}
	})
	t.Run("listen timeout stops fresh server", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.dialFn = func(string, string) (net.Conn, error) {
			return nil, errors.New("not listening")
		}
		r.startFn = func(cmd *exec.Cmd) (StartedProcess, error) {
			proc := r.startFresh()
			return proc, nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 1 {
			t.Fatalf("starts = %d, want 1 (server only)", len(r.starts))
		}
		found := false
		for _, s := range r.signals {
			if s.pid == 1001 && s.sig == syscall.SIGTERM {
				found = true
			}
		}
		if !found {
			t.Fatalf("fresh server 1001 was not stopped: %+v", r.signals)
		}
		if !strings.Contains(r.readLog(), "timed out waiting for") {
			t.Fatalf("log missing listen timeout:\n%s", r.readLog())
		}
	})
	t.Run("real dial timeout sees a free port as not listening", func(t *testing.T) {
		probe, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		addr := probe.Addr().String()
		if err := probe.Close(); err != nil {
			t.Fatalf("probe.Close: %v", err)
		}
		r := newUpdaterRig(t)
		r.spec.Listen = addr
		r.deps.Dial = DefaultUpdaterDeps().Dial
		r.startFn = func(cmd *exec.Cmd) (StartedProcess, error) {
			return r.startFresh(), nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 1 {
			t.Fatalf("starts = %d, want 1 (server only, never UI)", len(r.starts))
		}
		if len(r.starts) == 2 && r.starts[1].Path == filepath.Join(r.spec.Root, "bin", "harness-ui") {
			t.Fatalf("UI started after failed fresh server: %+v", r.starts)
		}
		found := false
		for _, s := range r.signals {
			if s.pid == 1001 && s.sig == syscall.SIGTERM {
				found = true
			}
		}
		if !found {
			t.Fatalf("fresh server 1001 was not stopped: %+v", r.signals)
		}
		if !strings.Contains(r.readLog(), "timed out waiting for "+addr) {
			t.Fatalf("log missing real dial timeout:\n%s", r.readLog())
		}
	})
	t.Run("early exit stops fresh server", func(t *testing.T) {
		r := newUpdaterRig(t)
		exited := make(chan struct{})
		close(exited)
		r.startFn = func(cmd *exec.Cmd) (StartedProcess, error) {
			r.alive[1001] = true
			return StartedProcess{PID: 1001, Exited: exited}, nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 1 {
			t.Fatalf("starts = %d, want 1 (server only)", len(r.starts))
		}
		if !strings.Contains(r.readLog(), "exited before") {
			t.Fatalf("log missing early exit:\n%s", r.readLog())
		}
	})
}

func TestUpdater_UIStartFailureStopsFreshUIAndServer(t *testing.T) {
	uiExe := func(r *updaterRig) string { return filepath.Join(r.spec.Root, "bin", "harness-ui") }
	t.Run("UI start error stops fresh server", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.startFn = func(cmd *exec.Cmd) (StartedProcess, error) {
			if cmd.Path == uiExe(r) {
				return StartedProcess{}, errors.New("ui spawn boom")
			}
			return r.startFresh(), nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 2 {
			t.Fatalf("starts = %d, want 2", len(r.starts))
		}
		found := false
		for _, s := range r.signals {
			if s.pid == 1001 && s.sig == syscall.SIGTERM {
				found = true
			}
		}
		if !found {
			t.Fatalf("fresh server 1001 was not stopped: %+v", r.signals)
		}
		if !strings.Contains(r.readLog(), "ui start failed") {
			t.Fatalf("log missing ui failure:\n%s", r.readLog())
		}
	})
	t.Run("UI listen timeout stops fresh UI and server", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.dialFn = func(network, addr string) (net.Conn, error) {
			if addr == uiAddr(r.spec.UIPort) {
				return nil, errors.New("ui not listening")
			}
			return &stubConn{}, nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.starts) != 2 {
			t.Fatalf("starts = %d, want 2", len(r.starts))
		}
		stopped := map[int]bool{}
		for _, s := range r.signals {
			if s.sig == syscall.SIGTERM && (s.pid == 1001 || s.pid == 1002) {
				stopped[s.pid] = true
			}
		}
		if !stopped[1001] || !stopped[1002] {
			t.Fatalf("fresh pids not both stopped: %+v", r.signals)
		}
		if !strings.Contains(r.readLog(), "ui start failed") {
			t.Fatalf("log missing ui failure:\n%s", r.readLog())
		}
	})
	t.Run("cleanup failure is logged", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.dialFn = func(network, addr string) (net.Conn, error) {
			if addr == uiAddr(r.spec.UIPort) {
				return nil, errors.New("ui not listening")
			}
			return &stubConn{}, nil
		}
		r.deps.Signal = func(pid int, sig syscall.Signal) error {
			r.signals = append(r.signals, signalCall{pid: pid, sig: sig})
			if pid == 111 || pid == 222 {
				r.alive[pid] = false
			}
			return nil
		}
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if !strings.Contains(r.readLog(), "cleanup failed") {
			t.Fatalf("log missing cleanup failure:\n%s", r.readLog())
		}
	})
}

func TestUpdater_StartsServerWithOriginalArgsAndUIWithSavedEnv(t *testing.T) {
	r := newUpdaterRig(t)
	if code := Run(r.spec, r.deps); code != 0 {
		t.Fatalf("Run code = %d, want 0\n%s", code, r.readLog())
	}
	if len(r.starts) != 2 {
		t.Fatalf("starts = %d, want 2", len(r.starts))
	}
	srv := r.starts[0]
	if srv.Path != r.spec.ServerExe {
		t.Fatalf("server exe = %q, want %q", srv.Path, r.spec.ServerExe)
	}
	wantArgs := append([]string{r.spec.ServerExe}, r.spec.ServerArgs...)
	if !reflect.DeepEqual(srv.Args, wantArgs) {
		t.Fatalf("server args = %#v, want %#v", srv.Args, wantArgs)
	}
	if srv.Dir != r.spec.Root {
		t.Fatalf("server dir = %q, want %q", srv.Dir, r.spec.Root)
	}
	if !reflect.DeepEqual(srv.Env, r.spec.Env) {
		t.Fatalf("server env = %#v, want %#v", srv.Env, r.spec.Env)
	}
	ui := r.starts[1]
	wantUI := filepath.Join(r.spec.Root, "bin", "harness-ui")
	if ui.Path != wantUI || !reflect.DeepEqual(ui.Args, []string{wantUI}) {
		t.Fatalf("ui cmd = %q %#v", ui.Path, ui.Args)
	}
	if ui.Dir != r.spec.Root {
		t.Fatalf("ui dir = %q, want %q", ui.Dir, r.spec.Root)
	}
	env := envMap(ui.Env)
	if env["PORT"] != "8742" || env["HARNESS_ADDR"] != "127.0.0.1:8741" {
		t.Fatalf("ui env PORT/HARNESS_ADDR = %q/%q", env["PORT"], env["HARNESS_ADDR"])
	}
	if env["PATH"] != "/usr/bin" || env["KEEP"] != "yes" {
		t.Fatalf("ui env lost saved vars: %v", env)
	}
	if len(env) != 4 {
		t.Fatalf("ui env has duplicate/extra vars: %#v", ui.Env)
	}
	if len(r.commands) != 2 {
		t.Fatalf("commands = %d, want 2", len(r.commands))
	}
	if r.commands[0].dir != r.spec.Root || r.commands[0].name != "git" || !reflect.DeepEqual(r.commands[0].args, []string{"pull", "--ff-only"}) {
		t.Fatalf("pull command = %+v", r.commands[0])
	}
	wantBuild := filepath.Join(r.spec.Root, "scripts", "build.sh")
	if r.commands[1].dir != r.spec.Root || r.commands[1].name != wantBuild || len(r.commands[1].args) != 0 {
		t.Fatalf("build command = %+v", r.commands[1])
	}
	wantDials := []string{r.spec.Listen, uiAddr(r.spec.UIPort)}
	if !reflect.DeepEqual(r.dialCalls, wantDials) {
		t.Fatalf("dial calls = %v, want %v", r.dialCalls, wantDials)
	}
	if !strings.Contains(r.readLog(), "restart complete") {
		t.Fatalf("log missing completion:\n%s", r.readLog())
	}
}

func TestWaitListen_RealDialRequiresAcceptingListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := ln.Addr().String()
	clock := &fakeClock{now: fixedNow}
	d := DefaultUpdaterDeps()
	d.Now = clock.Now
	d.Sleep = clock.Sleep
	proc := StartedProcess{PID: 123, Exited: make(chan struct{})}
	if err := waitListen(addr, proc, fixedNow.Add(time.Second), d); err != nil {
		t.Fatalf("waitListen with live listener: %v", err)
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("listener Close: %v", err)
	}
	if err := waitListen(addr, proc, fixedNow.Add(time.Second), d); err == nil {
		t.Fatal("waitListen succeeded after the listener closed")
	}
}

func envMap(env []string) map[string]string {
	out := map[string]string{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		out[k] = v
	}
	return out
}

func TestUpdater_StartsServerAndUIDetached(t *testing.T) {
	r := newUpdaterRig(t)
	if code := Run(r.spec, r.deps); code != 0 {
		t.Fatalf("Run code = %d, want 0\n%s", code, r.readLog())
	}
	if r.logF == nil {
		t.Fatal("OpenLog did not capture a file")
	}
	for i, cmd := range r.starts {
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
			t.Fatalf("start %d is not detached: %+v", i, cmd.SysProcAttr)
		}
		if cmd.Stdin != nil {
			t.Fatalf("start %d has a stdin", i)
		}
		if cmd.Stdout != r.logF || cmd.Stderr != r.logF {
			t.Fatalf("start %d stdio is not the restart log", i)
		}
		if cmd.Dir != r.spec.Root {
			t.Fatalf("start %d dir = %q, want %q", i, cmd.Dir, r.spec.Root)
		}
		if len(cmd.Env) == 0 {
			t.Fatalf("start %d has no env", i)
		}
	}
}

func TestUpdater_LogsTimestampedStepsAndRedactsCredentials(t *testing.T) {
	t.Run("success log", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.runCommandFn = func(dir, name string, args ...string) (string, error) {
			if name == "git" {
				return "From https://alice:topsecret@github.com/org/repo.git\n\n  abc\n", nil
			}
			return "built https://token@github.com/org/repo\n", nil
		}
		if code := Run(r.spec, r.deps); code != 0 {
			t.Fatalf("Run code = %d, want 0", code)
		}
		log := r.readLog()
		stamp := "[2026-01-02T03:04:05Z]"
		for _, want := range []string{
			stamp + " restart attempt in " + r.spec.Root,
			stamp + " stopping ui pid 222 and server pid 111",
			stamp + " waiting for ports free",
			stamp + " running git pull --ff-only",
			stamp + " running " + filepath.Join(r.spec.Root, "scripts", "build.sh"),
			stamp + " starting " + r.spec.ServerExe,
			stamp + " starting " + filepath.Join(r.spec.Root, "bin", "harness-ui"),
			stamp + " restart complete",
			"https://github.com/org/repo.git",
			"built https://github.com/org/repo",
		} {
			if !strings.Contains(log, want) {
				t.Fatalf("log missing %q:\n%s", want, log)
			}
		}
		for _, leak := range []string{"topsecret", "alice", "token", "--secret-arg", "do-not-log", "PORT=9999"} {
			if strings.Contains(log, leak) {
				t.Fatalf("log leaked %q:\n%s", leak, log)
			}
		}
	})
	t.Run("open log failure", func(t *testing.T) {
		r := newUpdaterRig(t)
		r.openLogFn = func(string) (*os.File, error) { return nil, errors.New("open boom") }
		if code := Run(r.spec, r.deps); code != 1 {
			t.Fatalf("Run code = %d, want 1", code)
		}
		if len(r.commands) != 0 || len(r.starts) != 0 {
			t.Fatalf("commands=%d starts=%d, want 0/0", len(r.commands), len(r.starts))
		}
	})
}
