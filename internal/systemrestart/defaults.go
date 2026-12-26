package systemrestart

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

var createTemp = os.CreateTemp

func fmtErrorf(wrap error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", wrap, fmt.Sprintf(format, args...))
}

func defaultNow() time.Time { return time.Now() }

func defaultSleep(d time.Duration) { time.Sleep(d) }

func defaultAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func defaultSignal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

func defaultPortFree(addr string) bool {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

func defaultDial(network, address string) (net.Conn, error) {
	return net.DialTimeout(network, address, dialTimeout)
}

func defaultRunCommand(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func openLogAppend(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
}

func defaultStartCmd(cmd *exec.Cmd) error {
	return cmd.Start()
}

func defaultRelease(p *os.Process) {
	_ = p.Release()
}

func defaultStart(cmd *exec.Cmd) (StartedProcess, error) {
	if err := cmd.Start(); err != nil {
		return StartedProcess{}, err
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	return StartedProcess{PID: cmd.Process.Pid, Exited: exited}, nil
}
