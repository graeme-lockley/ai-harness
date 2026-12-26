package systemrestart

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func serviceFixture(t *testing.T) (Config, string) {
	t.Helper()
	root, exe := sourceFixture(t)
	logsDir := filepath.Join(root, "logs")
	mustMkdir(t, logsDir)
	cfg := Config{
		Executable: exe,
		Args:       []string{"--listen", "127.0.0.1:8741", "--secret-arg", "do-not-log"},
		ServerPID:  111,
		Listen:     "127.0.0.1:8741",
		LogPath:    filepath.Join(logsDir, "restart.log"),
		LogsDir:    logsDir,
		Env:        []string{"PATH=/usr/bin", "GITHUB_TOKEN=ghp_secret"},
	}
	return cfg, root
}

func validHandshake() Handshake {
	return Handshake{UIPID: 222, UIPort: 8742, UIAddr: "127.0.0.1:8741"}
}

func newTestService(t *testing.T, cfg Config, log *slog.Logger) *Service {
	t.Helper()
	svc := NewService(cfg, log)
	svc.deps.plan = healthyPlanDeps(true)
	return svc
}

func TestService_AcceptSpawnsDetachedUpdaterAndReturnsLogPath(t *testing.T) {
	cfg, _ := serviceFixture(t)
	svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	var started *exec.Cmd
	released := false
	svc.deps.start = func(cmd *exec.Cmd) error {
		started = cmd
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	svc.deps.release = func(p *os.Process) {
		released = true
		if p.Pid != 4242 {
			t.Fatalf("released pid = %d, want 4242", p.Pid)
		}
	}
	logPath, err := svc.Accept(validHandshake())
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if logPath != cfg.LogPath {
		t.Fatalf("logPath = %q, want %q", logPath, cfg.LogPath)
	}
	if started == nil {
		t.Fatal("start was not called")
	}
	if started.Path != os.Args[0] || len(started.Args) != 3 || started.Args[1] != "__restart-updater" {
		t.Fatalf("updater cmd = %q %#v", started.Path, started.Args)
	}
	if started.Stdout == nil || started.Stderr == nil {
		t.Fatal("updater stdio is not wired to the restart log")
	}
	if !released {
		t.Fatal("updater process handle was not released")
	}
	specPath := started.Args[2]
	spec, err := LoadSpec(specPath)
	if err != nil {
		t.Fatalf("LoadSpec: %v", err)
	}
	if spec.ServerPID != 111 || spec.UIPID != 222 || spec.UIPort != 8742 || spec.UIAddr != "127.0.0.1:8741" {
		t.Fatalf("spec = %+v", spec)
	}
}

func TestService_AcceptWrites0600SpecAndUpdaterRemovesIt(t *testing.T) {
	cfg, _ := serviceFixture(t)
	svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	var specPath string
	svc.deps.start = func(cmd *exec.Cmd) error {
		specPath = cmd.Args[2]
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	svc.deps.release = func(*os.Process) {}
	if _, err := svc.Accept(validHandshake()); err != nil {
		t.Fatalf("Accept: %v", err)
	}
	info, err := os.Stat(specPath)
	if err != nil {
		t.Fatalf("Stat spec: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("spec mode = %v, want 0600", info.Mode().Perm())
	}
	spec, err := LoadSpec(specPath)
	if err != nil {
		t.Fatalf("LoadSpec: %v", err)
	}
	if spec.Root == "" || len(spec.ServerArgs) != 4 || spec.LogPath != cfg.LogPath {
		t.Fatalf("spec = %+v", spec)
	}
	if _, err := os.Stat(specPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spec still exists after LoadSpec: %v", err)
	}
}

func TestService_AcceptRejectsSecondRequestWhileInProgress(t *testing.T) {
	cfg, _ := serviceFixture(t)
	svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	started := make(chan struct{})
	release := make(chan struct{})
	svc.deps.start = func(cmd *exec.Cmd) error {
		close(started)
		<-release
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	svc.deps.release = func(*os.Process) {}
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.Accept(validHandshake())
		errCh <- err
	}()
	<-started
	if _, err := svc.Accept(validHandshake()); !errors.Is(err, ErrInProgress) {
		t.Fatalf("second Accept err = %v, want ErrInProgress", err)
	}
	close(release)
	if err := <-errCh; err != nil {
		t.Fatalf("first Accept: %v", err)
	}
}

func TestService_AcceptRejectsUnavailableWithoutSpawning(t *testing.T) {
	cfg, _ := serviceFixture(t)
	svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	startCalls := 0
	openCalls := 0
	svc.deps.openLog = func(path string) (*os.File, error) {
		openCalls++
		return openLogAppend(path)
	}
	svc.deps.start = func(cmd *exec.Cmd) error {
		startCalls++
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	svc.deps.release = func(*os.Process) {}
	bad := validHandshake()
	bad.UIPID = 0
	if _, err := svc.Accept(bad); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Accept bad err = %v, want ErrUnavailable", err)
	}
	if startCalls != 0 || openCalls != 0 {
		t.Fatalf("bad request spawned=%d opened=%d, want 0/0", startCalls, openCalls)
	}
	if _, err := svc.Accept(validHandshake()); err != nil {
		t.Fatalf("Accept after refusal: %v", err)
	}
	if startCalls != 1 || openCalls != 1 {
		t.Fatalf("follow-up spawned=%d opened=%d, want 1/1", startCalls, openCalls)
	}
}

func TestService_AcceptSpawnFailureClearsStateAndSpec(t *testing.T) {
	cfg, _ := serviceFixture(t)
	svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	var specPath string
	svc.deps.start = func(cmd *exec.Cmd) error {
		specPath = cmd.Args[2]
		return errors.New("spawn boom")
	}
	svc.deps.release = func(*os.Process) {}
	if _, err := svc.Accept(validHandshake()); !errors.Is(err, ErrFailed) {
		t.Fatalf("Accept err = %v, want ErrFailed", err)
	}
	if _, err := os.Stat(specPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spec was not removed after spawn failure: %v", err)
	}
	svc.deps.start = func(cmd *exec.Cmd) error {
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	if _, err := svc.Accept(validHandshake()); err != nil {
		t.Fatalf("Accept after spawn failure: %v", err)
	}
}

func TestService_AcceptFailurePathsClearState(t *testing.T) {
	t.Run("open log failure", func(t *testing.T) {
		cfg, _ := serviceFixture(t)
		svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
		svc.deps.openLog = func(string) (*os.File, error) { return nil, errors.New("open boom") }
		startCalls := 0
		svc.deps.start = func(cmd *exec.Cmd) error {
			startCalls++
			cmd.Process = &os.Process{Pid: 4242}
			return nil
		}
		svc.deps.release = func(*os.Process) {}
		if _, err := svc.Accept(validHandshake()); !errors.Is(err, ErrFailed) {
			t.Fatalf("Accept err = %v, want ErrFailed", err)
		}
		if startCalls != 0 {
			t.Fatalf("startCalls = %d, want 0", startCalls)
		}
		svc.deps.openLog = openLogAppend
		if _, err := svc.Accept(validHandshake()); err != nil {
			t.Fatalf("Accept after open failure: %v", err)
		}
	})
	t.Run("write spec failure", func(t *testing.T) {
		cfg, _ := serviceFixture(t)
		svc := newTestService(t, cfg, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
		svc.deps.writeSpec = func(string, Spec) (string, error) { return "", errors.New("write boom") }
		startCalls := 0
		svc.deps.start = func(cmd *exec.Cmd) error {
			startCalls++
			cmd.Process = &os.Process{Pid: 4242}
			return nil
		}
		svc.deps.release = func(*os.Process) {}
		if _, err := svc.Accept(validHandshake()); !errors.Is(err, ErrFailed) {
			t.Fatalf("Accept err = %v, want ErrFailed", err)
		}
		if startCalls != 0 {
			t.Fatalf("startCalls = %d, want 0", startCalls)
		}
		svc.deps.writeSpec = writeSpecFile
		if _, err := svc.Accept(validHandshake()); err != nil {
			t.Fatalf("Accept after write failure: %v", err)
		}
	})
}

func TestService_LogsAcceptedAndRefusedWithSafeFields(t *testing.T) {
	cfg, _ := serviceFixture(t)
	var buf bytes.Buffer
	svc := newTestService(t, cfg, slog.New(slog.NewJSONHandler(&buf, nil)))
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	svc.deps.start = func(cmd *exec.Cmd) error {
		once.Do(func() { close(started) })
		<-release
		cmd.Process = &os.Process{Pid: 4242}
		return nil
	}
	svc.deps.release = func(*os.Process) {}
	bad := validHandshake()
	bad.UIPID = 0
	if _, err := svc.Accept(bad); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("bad Accept err = %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.Accept(validHandshake())
		errCh <- err
	}()
	<-started
	if _, err := svc.Accept(validHandshake()); !errors.Is(err, ErrInProgress) {
		t.Fatalf("in-progress Accept err = %v", err)
	}
	close(release)
	if err := <-errCh; err != nil {
		t.Fatalf("accepted Accept: %v", err)
	}

	raw := buf.String()
	for _, secret := range []string{"ghp_secret", "do-not-log", "--secret-arg"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("log leaked %q: %s", secret, raw)
		}
	}
	var records []map[string]any
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("bad log record %q: %v", sc.Text(), err)
		}
		records = append(records, rec)
	}
	var accepted, refusedUnavailable, refusedInProgress bool
	for _, rec := range records {
		msg, _ := rec["msg"].(string)
		reason, _ := rec["reason"].(string)
		switch msg {
		case "restart accepted":
			accepted = true
			if rec["root"] != filepath.Dir(filepath.Dir(cfg.Executable)) {
				t.Fatalf("accepted root = %v, want %q", rec["root"], filepath.Dir(filepath.Dir(cfg.Executable)))
			}
			for _, field := range []string{"root", "server_pid", "ui_pid", "ui_port", "ui_addr", "log"} {
				if _, ok := rec[field]; !ok {
					t.Fatalf("accepted log missing %q: %v", field, rec)
				}
			}
			for _, field := range []string{"env", "args", "argv"} {
				if _, ok := rec[field]; ok {
					t.Fatalf("accepted log has unsafe %q: %v", field, rec)
				}
			}
		case "restart refused":
			for _, field := range []string{"ui_pid", "ui_port", "ui_addr", "reason", "err"} {
				if _, ok := rec[field]; !ok {
					t.Fatalf("refused log missing %q: %v", field, rec)
				}
			}
			if reason == "unavailable" {
				refusedUnavailable = true
			}
			if reason == "in_progress" {
				refusedInProgress = true
			}
		}
	}
	if !accepted || !refusedUnavailable || !refusedInProgress {
		t.Fatalf("records missing: accepted=%v unavailable=%v in_progress=%v\n%s", accepted, refusedUnavailable, refusedInProgress, raw)
	}
}

func TestWriteSpecFileErrors(t *testing.T) {
	if _, err := writeSpecFile(filepath.Join(t.TempDir(), "missing", "dir"), Spec{}); err == nil {
		t.Fatal("writeSpecFile succeeded in a missing directory")
	}
	readOnly, err := os.CreateTemp(t.TempDir(), "ro-*")
	if err != nil {
		t.Fatal(err)
	}
	roPath := readOnly.Name()
	if err := readOnly.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := os.Open(roPath)
	if err != nil {
		t.Fatal(err)
	}
	oldCreateTemp := createTemp
	createTemp = func(string, string) (*os.File, error) { return ro, nil }
	t.Cleanup(func() { createTemp = oldCreateTemp })
	if _, err := writeSpecFile(t.TempDir(), Spec{}); err == nil {
		t.Fatal("writeSpecFile succeeded writing to a read-only file")
	}
}

func TestLoadSpecErrors(t *testing.T) {
	if _, err := LoadSpec(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("LoadSpec succeeded for a missing file")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	mustWrite(t, bad, "not json")
	if _, err := LoadSpec(bad); err == nil {
		t.Fatal("LoadSpec succeeded for malformed JSON")
	}
	if _, err := os.Stat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("malformed spec was not removed: %v", err)
	}
}
