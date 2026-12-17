package main

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestRun_FlagParseError(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"-not-a-flag"}, &stderr, nilListen, nilServe)
	if code != 2 {
		t.Fatalf("code = %d stderr=%q", code, stderr.String())
	}
}

func TestRun_NegativeAgents(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"-agents", "-1"}, &stderr, nilListen, nilServe)
	if code != 2 || !strings.Contains(stderr.String(), "--agents must be >= 0") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_ListenError(t *testing.T) {
	var stderr bytes.Buffer
	listen := func(network, address string) (net.Listener, error) {
		return nil, errors.New("bind failed")
	}
	code := run([]string{"-listen", "127.0.0.1:0", "-agents", "2", "-log-root", "/tmp/x"}, &stderr, listen, nilServe)
	if code != 1 || !strings.Contains(stderr.String(), "listen") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_ServeError(t *testing.T) {
	var stderr bytes.Buffer
	ln := &stubListener{addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8741}}
	listen := func(string, string) (net.Listener, error) { return ln, nil }
	serve := func(net.Listener, http.Handler) error { return errors.New("serve boom") }
	code := run([]string{"-listen", "127.0.0.1:8741"}, &stderr, listen, serve)
	if code != 1 || !strings.Contains(stderr.String(), "serve:") {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
}

func TestRun_ServeOK(t *testing.T) {
	var stderr bytes.Buffer
	ln := &stubListener{addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9000}}
	listen := func(string, string) (net.Listener, error) { return ln, nil }
	serve := func(l net.Listener, h http.Handler) error {
		if l != ln || h == nil {
			t.Fatal("unexpected serve args")
		}
		return nil
	}
	code := run([]string{"-listen", "127.0.0.1:9000", "-agents", "0", "-log-root", ""}, &stderr, listen, serve)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "listening") {
		t.Fatalf("stderr=%q", stderr.String())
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

func nilListen(string, string) (net.Listener, error) {
	panic("listen should not be called")
}

func nilServe(net.Listener, http.Handler) error {
	panic("serve should not be called")
}

type stubListener struct {
	addr net.Addr
}

func (s *stubListener) Accept() (net.Conn, error) { return nil, errors.New("closed") }
func (s *stubListener) Close() error              { return nil }
func (s *stubListener) Addr() net.Addr            { return s.addr }
