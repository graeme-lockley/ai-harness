package systemrestart

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	if DefaultUpdaterDeps().Signal == nil {
		t.Fatal("DefaultUpdaterDeps returned nil Signal")
	}
	if defaultNow().IsZero() {
		t.Fatal("defaultNow returned zero time")
	}
	defaultSleep(0)

	self := os.Getpid()
	if !defaultAlive(self) {
		t.Fatalf("defaultAlive(%d) = false, want true", self)
	}
	const impossiblePID = 1 << 30
	if defaultAlive(impossiblePID) {
		t.Fatalf("defaultAlive(%d) = true, want false", impossiblePID)
	}
	if err := defaultSignal(self, syscall.Signal(0)); err != nil {
		t.Fatalf("defaultSignal signal 0: %v", err)
	}
	if err := defaultSignal(impossiblePID, syscall.Signal(0)); err == nil {
		t.Fatal("defaultSignal to impossible pid succeeded")
	}

	ln, err := defaultListen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("defaultListen: %v", err)
	}
	addr := ln.Addr().String()
	if defaultPortFree(addr) {
		t.Fatalf("defaultPortFree(%q) = true while listener is open", addr)
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("listener Close: %v", err)
	}
	if !defaultPortFree(addr) {
		t.Fatalf("defaultPortFree(%q) = false after close", addr)
	}

	out, err := defaultRunCommand(t.TempDir(), "sh", "-c", "printf hi")
	if err != nil || out != "hi" {
		t.Fatalf("defaultRunCommand = %q, %v; want hi, nil", out, err)
	}
	if _, err := defaultRunCommand(t.TempDir(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("defaultRunCommand succeeded for missing command")
	}

	f, err := openLogAppend(filepath.Join(t.TempDir(), "restart.log"))
	if err != nil {
		t.Fatalf("openLogAppend: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("log Close: %v", err)
	}
	if _, err := openLogAppend(filepath.Join(t.TempDir(), "missing", "restart.log")); err == nil {
		t.Fatal("openLogAppend succeeded in a missing directory")
	}

	good := exec.Command("true")
	if err := defaultStartCmd(good); err != nil {
		t.Fatalf("defaultStartCmd: %v", err)
	}
	if err := good.Wait(); err != nil {
		t.Fatalf("good Wait: %v", err)
	}
	if err := defaultStartCmd(exec.Command(filepath.Join(t.TempDir(), "missing"))); err == nil {
		t.Fatal("defaultStartCmd succeeded for missing executable")
	}

	proc, err := defaultStart(exec.Command("true"))
	if err != nil {
		t.Fatalf("defaultStart: %v", err)
	}
	select {
	case <-proc.Exited:
	case <-time.After(5 * time.Second):
		t.Fatal("defaultStart child did not exit")
	}
	if _, err := defaultStart(exec.Command(filepath.Join(t.TempDir(), "missing"))); err == nil {
		t.Fatal("defaultStart succeeded for missing executable")
	}
	defaultRelease(&os.Process{})

	sl := &stubListener{}
	if _, err := sl.Accept(); err == nil {
		t.Fatal("stubListener.Accept succeeded")
	}
	if sl.Addr().Network() != "tcp" || sl.Addr().String() != "stub" {
		t.Fatalf("stubListener.Addr = %+v", sl.Addr())
	}
	if err := sl.Close(); err != nil || !sl.closed {
		t.Fatalf("stubListener.Close = %v closed=%v", err, sl.closed)
	}

	var _ net.Listener = sl
}
