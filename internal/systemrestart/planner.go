// Package systemrestart accepts the guarded restart request and runs the detached
// updater that stops the old processes, pulls, rebuilds and starts the new ones.
package systemrestart

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

var (
	// ErrUnavailable means the restart preconditions are not met and the request
	// can be retried once the user fixes the environment.
	ErrUnavailable = errors.New("restart unavailable")
	// ErrInProgress means another restart is already being planned.
	ErrInProgress = errors.New("restart in progress")
	// ErrFailed means the restart was accepted but could not be started.
	ErrFailed = errors.New("restart failed")
)

// Handshake is the identity the UI sends with a restart request.
type Handshake struct {
	UIPID  int
	UIPort int
	UIAddr string
}

// PlanInput carries the server's own identity and the detached child environment.
type PlanInput struct {
	Executable string
	Args       []string
	ServerPID  int
	Listen     string
	Handshake  Handshake
	LogPath    string
	Env        []string
}

// PlanDeps are the host seams used while planning a restart.
type PlanDeps struct {
	Stat  func(string) (os.FileInfo, error)
	Alive func(int) bool
	Now   func() time.Time
}

// Spec is the JSON document handed to the hidden updater mode.
type Spec struct {
	Root       string    `json:"root"`
	ServerExe  string    `json:"server_exe"`
	ServerArgs []string  `json:"server_args"`
	ServerPID  int       `json:"server_pid"`
	Listen     string    `json:"listen"`
	UIPID      int       `json:"ui_pid"`
	UIPort     int       `json:"ui_port"`
	UIAddr     string    `json:"ui_addr"`
	LogPath    string    `json:"log_path"`
	Env        []string  `json:"env"`
	CreatedAt  time.Time `json:"created_at"`
}

// Plan validates the handshake and source checkout, then builds the updater spec.
func Plan(in PlanInput, deps PlanDeps) (Spec, error) {
	if in.ServerPID <= 0 {
		return Spec{}, unavailable("server pid must be positive")
	}
	if err := validateHandshake(in.Handshake, in.ServerPID, deps.Alive); err != nil {
		return Spec{}, err
	}
	if err := validateListen(in.Listen); err != nil {
		return Spec{}, err
	}
	root, err := sourceRoot(in.Executable, deps.Stat)
	if err != nil {
		return Spec{}, err
	}
	if err := checkSourceFiles(root, deps.Stat); err != nil {
		return Spec{}, err
	}
	env := append([]string(nil), in.Env...)
	args := append([]string(nil), in.Args...)
	return Spec{
		Root:       root,
		ServerExe:  filepath.Clean(in.Executable),
		ServerArgs: args,
		ServerPID:  in.ServerPID,
		Listen:     in.Listen,
		UIPID:      in.Handshake.UIPID,
		UIPort:     in.Handshake.UIPort,
		UIAddr:     in.Handshake.UIAddr,
		LogPath:    in.LogPath,
		Env:        env,
		CreatedAt:  deps.Now(),
	}, nil
}

func validateHandshake(h Handshake, serverPID int, alive func(int) bool) error {
	if h.UIPID <= 0 {
		return unavailable("ui pid must be positive")
	}
	if h.UIPID == serverPID {
		return unavailable("ui pid must differ from server pid")
	}
	if h.UIPort < 1 || h.UIPort > 65535 {
		return unavailable("ui port must be 1..65535")
	}
	if !loopbackHostPort(h.UIAddr) {
		return unavailable("ui addr must be loopback host:port")
	}
	if !alive(h.UIPID) {
		return unavailable("ui process %d is not running", h.UIPID)
	}
	return nil
}

func validateListen(listen string) error {
	_, port, err := splitHostPort(listen)
	if err != nil {
		return unavailable("listen must be host:port")
	}
	if port == 0 {
		return unavailable("listen port must not be ephemeral")
	}
	return nil
}

func loopbackHostPort(addr string) bool {
	host, port, err := splitHostPort(addr)
	if err != nil || port == 0 {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func splitHostPort(addr string) (string, int, error) {
	host, raw, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 0 || port > 65535 {
		return "", 0, fmt.Errorf("bad port %q", raw)
	}
	return host, port, nil
}

func sourceRoot(exe string, stat func(string) (os.FileInfo, error)) (string, error) {
	clean := filepath.Clean(exe)
	binDir := filepath.Dir(clean)
	if filepath.Base(clean) != "harness-server" || filepath.Base(binDir) != "bin" {
		return "", unavailable("executable %q is not <root>/bin/harness-server", exe)
	}
	root := filepath.Dir(binDir)
	if _, err := stat(filepath.Join(root, ".git")); err != nil {
		return "", unavailable("source checkout is missing: %v", err)
	}
	return root, nil
}

func checkSourceFiles(root string, stat func(string) (os.FileInfo, error)) error {
	for _, rel := range []string{filepath.Join("scripts", "build.sh"), filepath.Join("bin", "harness-ui")} {
		path := filepath.Join(root, rel)
		info, err := stat(path)
		if err != nil {
			return unavailable("source checkout is missing %s: %v", path, err)
		}
		if info.IsDir() {
			return unavailable("source checkout has a directory at %s", path)
		}
	}
	return nil
}

func unavailable(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnavailable, fmt.Sprintf(format, args...))
}
