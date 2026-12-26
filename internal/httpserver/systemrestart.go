package httpserver

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/systemrestart"
)

// SystemRestart accepts a validated restart request. Nil when the server was not
// started with restart support.
type SystemRestart interface {
	Accept(systemrestart.Handshake) (string, error)
}

var systemRestartAlive = processAlive

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// SetSystemRestart installs the restart service used by POST /system/restart.
func (s *Server) SetSystemRestart(r SystemRestart) { s.systemRestart = r }

// RestartRequested returns a channel closed once after a restart is accepted and
// its 202 response has been written.
func (s *Server) RestartRequested() <-chan struct{} { return s.restartRequested }

func (s *Server) handleSystemRestart(w http.ResponseWriter, r *http.Request) {
	h, err := parseRestartHandshake(r)
	if err != nil {
		s.log.WarnContext(r.Context(), "restart refused", "reason", "bad_handshake", "err", err.Error())
		writeError(w, http.StatusConflict, "restart_unavailable", err.Error())
		return
	}
	s.log.InfoContext(r.Context(), "restart requested",
		"ui_pid", h.UIPID, "ui_port", h.UIPort, "ui_addr", h.UIAddr)
	if s.systemRestart == nil {
		err := errors.New("restart support is not configured")
		s.logRestartRefused(r, h, "unavailable", err)
		writeError(w, http.StatusConflict, "restart_unavailable", err.Error())
		return
	}
	logPath, err := s.systemRestart.Accept(h)
	if err != nil {
		reason, status, code := "failed", http.StatusInternalServerError, "restart_failed"
		switch {
		case errors.Is(err, systemrestart.ErrInProgress):
			reason, status, code = "in_progress", http.StatusConflict, "restart_in_progress"
		case errors.Is(err, systemrestart.ErrUnavailable):
			reason, status, code = "unavailable", http.StatusConflict, "restart_unavailable"
		}
		s.logRestartRefused(r, h, reason, err)
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, api.SystemRestart{
		Status: api.SystemRestartStatusRestarting,
		Log:    logPath,
	})
	s.restartOnce.Do(func() { close(s.restartRequested) })
}

func (s *Server) logRestartRefused(r *http.Request, h systemrestart.Handshake, reason string, err error) {
	s.log.WarnContext(r.Context(), "restart refused",
		"ui_pid", h.UIPID, "ui_port", h.UIPort, "ui_addr", h.UIAddr,
		"reason", reason, "err", err.Error())
}

func parseRestartHandshake(r *http.Request) (systemrestart.Handshake, error) {
	pidRaw := r.Header.Get("X-Harness-UI-PID")
	portRaw := r.Header.Get("X-Harness-UI-Port")
	addr := r.Header.Get("X-Harness-UI-Addr")
	pid, ok := parseDigits(pidRaw, 1, int(^uint(0)>>1))
	if !ok {
		return systemrestart.Handshake{}, fmt.Errorf("x-harness-ui-pid must be a positive integer")
	}
	port, ok := parseDigits(portRaw, 1, 65535)
	if !ok {
		return systemrestart.Handshake{}, fmt.Errorf("x-harness-ui-port must be 1..65535")
	}
	if !loopbackAddr(addr) {
		return systemrestart.Handshake{}, fmt.Errorf("x-harness-ui-addr must be a loopback host:port")
	}
	if !systemRestartAlive(pid) {
		return systemrestart.Handshake{}, fmt.Errorf("x-harness-ui-pid %d is not running", pid)
	}
	return systemrestart.Handshake{UIPID: pid, UIPort: port, UIAddr: addr}, nil
}

func parseDigits(raw string, min, max int) (int, bool) {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

func loopbackAddr(addr string) bool {
	if addr == "" || addr != strings.TrimSpace(addr) {
		return false
	}
	host, rawPort, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if _, ok := parseDigits(rawPort, 1, 65535); !ok {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
