package systemrestart

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
)

const (
	stopGrace       = 3 * time.Second
	portFreeTimeout = 10 * time.Second
	startTimeout    = 10 * time.Second
	dialTimeout     = time.Second
	pollInterval    = 100 * time.Millisecond
)

// StartedProcess is the handle the updater keeps for a freshly started child.
type StartedProcess struct {
	PID    int
	Exited <-chan struct{}
}

// UpdaterDeps are the host seams used by the detached updater.
type UpdaterDeps struct {
	Signal     func(int, syscall.Signal) error
	Alive      func(int) bool
	PortFree   func(string) bool
	Dial       func(string, string) (net.Conn, error)
	RunCommand func(dir string, name string, args ...string) (string, error)
	Start      func(*exec.Cmd) (StartedProcess, error)
	OpenLog    func(string) (*os.File, error)
	Now        func() time.Time
	Sleep      func(time.Duration)
}

// DefaultUpdaterDeps returns the real host implementations used by cmd/server.
func DefaultUpdaterDeps() UpdaterDeps {
	return UpdaterDeps{
		Signal:     defaultSignal,
		Alive:      defaultAlive,
		PortFree:   defaultPortFree,
		Dial:       defaultDial,
		RunCommand: defaultRunCommand,
		Start:      defaultStart,
		OpenLog:    openLogAppend,
		Now:        defaultNow,
		Sleep:      defaultSleep,
	}
}

// LoadSpec reads the updater spec and removes the handoff file.
func LoadSpec(path string) (Spec, error) {
	data, err := os.ReadFile(path)
	_ = os.Remove(path)
	if err != nil {
		return Spec{}, err
	}
	var spec Spec
	if err := json.Unmarshal(data, &spec); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

// Run is the body of the hidden updater mode. It returns the process exit code.
func Run(spec Spec, d UpdaterDeps) int {
	logFile, err := d.OpenLog(spec.LogPath)
	if err != nil {
		return 1
	}
	defer func() { _ = logFile.Close() }()
	lw := &lineWriter{w: logFile, now: d.Now}
	lw.line("restart attempt in " + spec.Root)
	lw.line(fmt.Sprintf("stopping ui pid %d and server pid %d", spec.UIPID, spec.ServerPID))
	if err := stopPIDs([]int{spec.UIPID, spec.ServerPID}, d, lw); err != nil {
		lw.line("stop failed: " + err.Error())
		return 1
	}
	lw.line("waiting for ports free")
	if err := waitPortsFree([]string{uiAddr(spec.UIPort), spec.Listen}, d.Now().Add(portFreeTimeout), d); err != nil {
		lw.line("port wait failed: " + err.Error())
		return 1
	}
	lw.line("running git pull --ff-only")
	out, err := d.RunCommand(spec.Root, "git", "pull", "--ff-only")
	lw.output(out)
	if err != nil {
		lw.line("git pull failed: " + err.Error())
		return 1
	}
	build := filepath.Join(spec.Root, "scripts", "build.sh")
	lw.line("running " + build)
	out, err = d.RunCommand(spec.Root, build)
	lw.output(out)
	if err != nil {
		lw.line("build failed: " + err.Error())
		return 1
	}
	lw.line("starting " + spec.ServerExe)
	srv, err := startDetached(spec.ServerExe, spec.ServerArgs, spec.Root, spec.Env, logFile, d)
	if err != nil {
		lw.line("server start failed: " + err.Error())
		return 1
	}
	if err := waitListen(spec.Listen, srv, d.Now().Add(startTimeout), d); err != nil {
		lw.line("server start failed: " + err.Error())
		stopFresh([]StartedProcess{srv}, d, lw)
		return 1
	}
	uiExe := filepath.Join(spec.Root, "bin", "harness-ui")
	lw.line("starting " + uiExe)
	uiEnv := withEnv(spec.Env, "PORT="+strconv.Itoa(spec.UIPort), "HARNESS_ADDR="+spec.UIAddr)
	ui, err := startDetached(uiExe, nil, spec.Root, uiEnv, logFile, d)
	if err != nil {
		lw.line("ui start failed: " + err.Error())
		stopFresh([]StartedProcess{srv}, d, lw)
		return 1
	}
	if err := waitListen(uiAddr(spec.UIPort), ui, d.Now().Add(startTimeout), d); err != nil {
		lw.line("ui start failed: " + err.Error())
		stopFresh([]StartedProcess{ui, srv}, d, lw)
		return 1
	}
	lw.line("restart complete")
	return 0
}

type lineWriter struct {
	w   io.Writer
	now func() time.Time
}

func (l *lineWriter) line(msg string) {
	fmt.Fprintf(l.w, "[%s] %s\n", l.now().UTC().Format(time.RFC3339), githubrepo.RedactText(msg))
}

func (l *lineWriter) output(out string) {
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		l.line("  " + line)
	}
}

func stopPIDs(pids []int, d UpdaterDeps, lw *lineWriter) error {
	for _, pid := range pids {
		if err := d.Signal(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("signal %d: %w", pid, err)
		}
	}
	if waitAllDead(pids, d.Now().Add(stopGrace), d) {
		return nil
	}
	for _, pid := range pids {
		if !d.Alive(pid) {
			continue
		}
		if err := d.Signal(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("kill %d: %w", pid, err)
		}
	}
	if waitAllDead(pids, d.Now().Add(stopGrace), d) {
		return nil
	}
	return fmt.Errorf("processes did not exit")
}

func waitAllDead(pids []int, deadline time.Time, d UpdaterDeps) bool {
	for {
		allDead := true
		for _, pid := range pids {
			if d.Alive(pid) {
				allDead = false
				break
			}
		}
		if allDead {
			return true
		}
		if !d.Now().Before(deadline) {
			return false
		}
		d.Sleep(pollInterval)
	}
}

func waitPortsFree(addrs []string, deadline time.Time, d UpdaterDeps) error {
	for {
		allFree := true
		for _, addr := range addrs {
			if !d.PortFree(addr) {
				allFree = false
				break
			}
		}
		if allFree {
			return nil
		}
		if !d.Now().Before(deadline) {
			return fmt.Errorf("ports not free: %s", strings.Join(addrs, ", "))
		}
		d.Sleep(pollInterval)
	}
}

func startDetached(exe string, args []string, root string, env []string, logFile *os.File, d UpdaterDeps) (StartedProcess, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = root
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return d.Start(cmd)
}

func waitListen(addr string, proc StartedProcess, deadline time.Time, d UpdaterDeps) error {
	for {
		select {
		case <-proc.Exited:
			return fmt.Errorf("process %d exited before %s accepted", proc.PID, addr)
		default:
		}
		conn, err := d.Dial("tcp", addr)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		if !d.Now().Before(deadline) {
			return fmt.Errorf("timed out waiting for %s: %w", addr, err)
		}
		d.Sleep(pollInterval)
	}
}

func stopFresh(procs []StartedProcess, d UpdaterDeps, lw *lineWriter) {
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	if err := stopPIDs(pids, d, lw); err != nil {
		lw.line("cleanup failed: " + err.Error())
	}
}

func withEnv(env []string, overrides ...string) []string {
	keys := make(map[string]bool, len(overrides))
	for _, o := range overrides {
		name, _, _ := strings.Cut(o, "=")
		keys[name] = true
	}
	out := make([]string, 0, len(env)+len(overrides))
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		if !keys[name] {
			out = append(out, e)
		}
	}
	return append(out, overrides...)
}

func uiAddr(port int) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}
