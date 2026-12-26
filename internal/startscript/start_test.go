// Package startscript holds the tests that pin the behaviour of scripts/start.sh. It has no
// non-test file, so it adds no statements to the coverage gate.
package startscript

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// serverStub records its argv and relevant env, then waits until STOP_SERVER exists and exits
// with SERVER_EXIT; a TERM/INT writes "server term" and exits 0.
const serverStub = `#!/usr/bin/env bash
printf 'server args=%s\n' "$*" >> "$CALLS"
printf 'server HARNESS_ADDR=%s PORT=%s\n' "${HARNESS_ADDR:-}" "${PORT:-}" >> "$CALLS"
printf '%s\n' "$$" > "$SERVER_PID_FILE"
trap 'printf "server term\n" >> "$CALLS"; exit 0' TERM INT
while [ ! -f "$STOP_SERVER" ]; do sleep 0.05; done
printf 'server stop\n' >> "$CALLS"
exit "${SERVER_EXIT:-0}"
`

// uiStub mirrors serverStub for the UI and writes its PID to UI_PID_FILE.
const uiStub = `#!/usr/bin/env bash
printf 'ui HARNESS_ADDR=%s PORT=%s\n' "${HARNESS_ADDR:-}" "${PORT:-}" >> "$CALLS"
printf '%s\n' "$$" > "$UI_PID_FILE"
trap 'printf "ui term\n" >> "$CALLS"; exit 0' TERM INT
while [ ! -f "$STOP_UI" ]; do sleep 0.05; done
printf 'ui stop\n' >> "$CALLS"
exit "${UI_EXIT:-0}"
`

type fixture struct {
	root    string
	bin     string
	calls   string
	script  string
	server  string
	ui      string
	stopSrv string
	stopUI  string
	srvPID  string
	uiPID   string
}

func newFixture(t *testing.T, withServer, withUI bool) fixture {
	t.Helper()
	tmp := t.TempDir()
	root := filepath.Join(tmp, "repo")
	f := fixture{
		root:    root,
		bin:     filepath.Join(tmp, "bin"),
		calls:   filepath.Join(tmp, "calls.log"),
		script:  filepath.Join(root, "scripts", "start.sh"),
		server:  filepath.Join(root, "bin", "harness-server"),
		ui:      filepath.Join(root, "bin", "harness-ui"),
		stopSrv: filepath.Join(tmp, "stop-server"),
		stopUI:  filepath.Join(tmp, "stop-ui"),
		srvPID:  filepath.Join(tmp, "server.pid"),
		uiPID:   filepath.Join(tmp, "ui.pid"),
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "scripts", "start.sh"))
	if err != nil {
		t.Fatalf("read start.sh: %v", err)
	}
	write(t, f.script, string(src), 0o755)
	write(t, f.calls, "", 0o644)
	if withServer {
		write(t, f.server, serverStub, 0o755)
	}
	if withUI {
		write(t, f.ui, uiStub, 0o755)
	}
	return f
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func (f fixture) env(extra ...string) []string {
	env := []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"CALLS=" + f.calls,
		"SERVER_PID_FILE=" + f.srvPID,
		"UI_PID_FILE=" + f.uiPID,
		"STOP_SERVER=" + f.stopSrv,
		"STOP_UI=" + f.stopUI,
	}
	return append(env, extra...)
}

func (f fixture) run(t *testing.T, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{f.script}, args...)...)
	cmd.Dir = f.root
	cmd.Env = f.env()
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run start script: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exit
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func TestStartScriptRequiresBinaries(t *testing.T) {
	t.Run("missing server", func(t *testing.T) {
		f := newFixture(t, false, true)
		_, stderr, exit := f.run(t)
		if exit != 1 || !strings.Contains(stderr, "missing "+f.server) || !strings.Contains(stderr, "scripts/build.sh") {
			t.Fatalf("exit = %d, stderr = %q", exit, stderr)
		}
	})
	t.Run("missing ui", func(t *testing.T) {
		f := newFixture(t, true, false)
		_, stderr, exit := f.run(t)
		if exit != 1 || !strings.Contains(stderr, "missing "+f.ui) || !strings.Contains(stderr, "scripts/build.sh") {
			t.Fatalf("exit = %d, stderr = %q", exit, stderr)
		}
	})
	t.Run("non-executable server", func(t *testing.T) {
		f := newFixture(t, true, true)
		if err := os.Chmod(f.server, 0o644); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		_, stderr, exit := f.run(t)
		if exit != 1 || !strings.Contains(stderr, "missing "+f.server) {
			t.Fatalf("exit = %d, stderr = %q", exit, stderr)
		}
	})
}

func TestStartScriptForwardsArgsAndStopsServerWhenUIDies(t *testing.T) {
	f := newFixture(t, true, true)
	// Use a tiny driver in the shell to stop the UI after both stubs have recorded startup.
	cmd := exec.Command("bash", "-c", `
"$0" -repos https://example.com/acme/app -agents 5 >"$1" 2>"$2" &
wrapper=$!
for i in $(seq 1 300); do
  [ -s "$CALLS" ] && grep -q '^ui ' "$CALLS" && break
  sleep 0.02
done
: > "$STOP_UI"
wait "$wrapper"
exit $?
`, f.script, filepath.Join(filepath.Dir(f.calls), "out"), filepath.Join(filepath.Dir(f.calls), "err"))
	cmd.Env = f.env("UI_EXIT=9", "PORT=9999")
	cmd.Dir = f.root
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run start script: %v", err)
	}
	if exitErr.ExitCode() != 9 {
		t.Fatalf("exit = %d, want 9", exitErr.ExitCode())
	}
	calls, err := os.ReadFile(f.calls)
	if err != nil {
		t.Fatalf("read calls: %v", err)
	}
	text := string(calls)
	for _, want := range []string{
		"server args=-repos https://example.com/acme/app -agents 5\n",
		"server HARNESS_ADDR=127.0.0.1:8741 PORT=9999\n",
		"ui HARNESS_ADDR=127.0.0.1:8741 PORT=9999\n",
		"ui stop\n",
		"server term\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("calls missing %q:\n%s", want, text)
		}
	}
}

func TestStartScriptStopsUIWhenServerDies(t *testing.T) {
	f := newFixture(t, true, true)
	cmd := exec.Command("bash", "-c", `
env -u HARNESS_ADDR -u PORT "$0" >"$1" 2>"$2" &
wrapper=$!
for i in $(seq 1 300); do
  [ -s "$CALLS" ] && grep -q '^ui ' "$CALLS" && break
  sleep 0.02
done
: > "$STOP_SERVER"
wait "$wrapper"
exit $?
`, f.script, filepath.Join(filepath.Dir(f.calls), "out"), filepath.Join(filepath.Dir(f.calls), "err"))
	cmd.Env = f.env("SERVER_EXIT=7")
	cmd.Dir = f.root
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run start script: %v", err)
	}
	if exitErr.ExitCode() != 7 {
		t.Fatalf("exit = %d, want 7", exitErr.ExitCode())
	}
	calls, err := os.ReadFile(f.calls)
	if err != nil {
		t.Fatalf("read calls: %v", err)
	}
	text := string(calls)
	for _, want := range []string{
		"server args=\n",
		"server HARNESS_ADDR=127.0.0.1:8741 PORT=\n",
		"ui HARNESS_ADDR=127.0.0.1:8741 PORT=\n",
		"server stop\n",
		"ui term\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("calls missing %q:\n%s", want, text)
		}
	}
}

func TestStartScriptSignalsBothChildren(t *testing.T) {
	f := newFixture(t, true, true)
	cmd := exec.Command("bash", f.script)
	cmd.Dir = f.root
	cmd.Env = f.env()
	if err := cmd.Start(); err != nil {
		t.Fatalf("start script: %v", err)
	}
	waitForFile(t, f.srvPID)
	waitForFile(t, f.uiPID)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal wrapper: %v", err)
	}
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("wait: %v", err)
	}
	if exitErr.ExitCode() != 143 {
		t.Fatalf("exit = %d, want 143", exitErr.ExitCode())
	}
	calls, err := os.ReadFile(f.calls)
	if err != nil {
		t.Fatalf("read calls: %v", err)
	}
	text := string(calls)
	for _, want := range []string{"server term\n", "ui term\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("calls missing %q:\n%s", want, text)
		}
	}
}
