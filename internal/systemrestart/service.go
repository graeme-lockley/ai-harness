package systemrestart

import (
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"sync"
)

// Config is the server-side restart configuration captured before the endpoint serves.
type Config struct {
	Executable string
	Args       []string
	ServerPID  int
	Listen     string
	LogPath    string
	LogsDir    string
	Env        []string
}

// Service serialises restart requests and starts the detached updater.
type Service struct {
	cfg  Config
	log  *slog.Logger
	deps serviceDeps

	mu         sync.Mutex
	inProgress bool
}

type serviceDeps struct {
	plan      PlanDeps
	openLog   func(string) (*os.File, error)
	writeSpec func(string, Spec) (string, error)
	start     func(*exec.Cmd) error
	release   func(*os.Process)
}

func defaultServiceDeps() serviceDeps {
	return serviceDeps{
		plan: PlanDeps{
			Stat:  os.Stat,
			Alive: defaultAlive,
			Now:   defaultNow,
		},
		openLog:   openLogAppend,
		writeSpec: writeSpecFile,
		start:     defaultStartCmd,
		release:   defaultRelease,
	}
}

// NewService builds a restart service with the host defaults.
func NewService(cfg Config, log *slog.Logger) *Service {
	return &Service{cfg: cfg, log: log, deps: defaultServiceDeps()}
}

// Accept plans a restart, writes its spec, opens the restart log and spawns the
// detached updater. It returns the log path for the 202 response.
func (s *Service) Accept(h Handshake) (string, error) {
	s.mu.Lock()
	if s.inProgress {
		s.mu.Unlock()
		s.refused(h, "in_progress", ErrInProgress)
		return "", ErrInProgress
	}
	s.inProgress = true
	s.mu.Unlock()

	if err := s.accept(h); err != nil {
		s.clear()
		return "", err
	}
	return s.cfg.LogPath, nil
}

func (s *Service) accept(h Handshake) error {
	spec, err := Plan(PlanInput{
		Executable: s.cfg.Executable,
		Args:       s.cfg.Args,
		ServerPID:  s.cfg.ServerPID,
		Listen:     s.cfg.Listen,
		Handshake:  h,
		LogPath:    s.cfg.LogPath,
		Env:        s.cfg.Env,
	}, s.deps.plan)
	if err != nil {
		s.refused(h, "unavailable", err)
		return err
	}
	logFile, err := s.deps.openLog(s.cfg.LogPath)
	if err != nil {
		s.refused(h, "open_log", err)
		return failed("open restart log: %v", err)
	}
	specPath, err := s.deps.writeSpec(s.cfg.LogsDir, spec)
	if err != nil {
		_ = logFile.Close()
		s.refused(h, "write_spec", err)
		return failed("write restart spec: %v", err)
	}
	cmd := exec.Command(os.Args[0], "__restart-updater", specPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := s.deps.start(cmd); err != nil {
		_ = logFile.Close()
		_ = os.Remove(specPath)
		s.refused(h, "spawn", err)
		return failed("start updater: %v", err)
	}
	s.deps.release(cmd.Process)
	_ = logFile.Close()
	s.log.Info("restart accepted",
		"root", spec.Root,
		"server_pid", spec.ServerPID,
		"ui_pid", spec.UIPID,
		"ui_port", spec.UIPort,
		"ui_addr", spec.UIAddr,
		"log", spec.LogPath,
	)
	return nil
}

func (s *Service) clear() {
	s.mu.Lock()
	s.inProgress = false
	s.mu.Unlock()
}

func (s *Service) refused(h Handshake, reason string, err error) {
	s.log.Warn("restart refused",
		"ui_pid", h.UIPID,
		"ui_port", h.UIPort,
		"ui_addr", h.UIAddr,
		"reason", reason,
		"err", err.Error(),
	)
}

func failed(format string, args ...any) error {
	return fmtErrorf(ErrFailed, format, args...)
}

// writeSpecFile writes the spec as 0600 JSON in the logs directory and returns its path.
func writeSpecFile(dir string, spec Spec) (string, error) {
	f, err := createTemp(dir, "restart-*.json")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := json.NewEncoder(f).Encode(spec); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	_ = f.Close()
	return path, nil
}
