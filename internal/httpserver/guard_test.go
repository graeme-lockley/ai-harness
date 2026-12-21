package httpserver_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/httpserver"
)

func guardRequest(host, origin string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/health", nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	return r
}

func TestGuardAllowsLoopbackHosts(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	for _, host := range []string{"127.0.0.1:8741", "localhost:8741", "[::1]:8741", "LOCALHOST:8741"} {
		if ok, reason := g.Allow(guardRequest(host, "")); !ok || reason != "" {
			t.Errorf("Host %q: ok=%v reason=%q, want allowed", host, ok, reason)
		}
	}
	// A listener on port 80 also allows the port-less form.
	g80 := httpserver.NewGuard("127.0.0.1:80", nil)
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]", "LOCALHOST"} {
		if ok, reason := g80.Allow(guardRequest(host, "")); !ok || reason != "" {
			t.Errorf("Host %q on :80: ok=%v reason=%q, want allowed", host, ok, reason)
		}
	}
}

func TestGuardRefusesForeignHost(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	for _, host := range []string{"evil.example", "evil.example:8741", "", "localhost:", "127.0.0.1:9999"} {
		ok, reason := g.Allow(guardRequest(host, "http://127.0.0.1:8741"))
		if ok || reason != "bad_host" {
			t.Errorf("Host %q: ok=%v reason=%q, want bad_host", host, ok, reason)
		}
	}
}

func TestGuardRefusesForeignOrigin(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	for _, origin := range []string{"https://evil.example", "http://127.0.0.1:9999", "http://localhost:8741.evil.example"} {
		ok, reason := g.Allow(guardRequest("127.0.0.1:8741", origin))
		if ok || reason != "bad_origin" {
			t.Errorf("Origin %q: ok=%v reason=%q, want bad_origin", origin, ok, reason)
		}
	}
}

func TestGuardAllowsUIOrigin(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	for _, origin := range []string{
		"http://127.0.0.1:8742", "http://localhost:8742", "http://[::1]:8742",
		"http://127.0.0.1:8741", "ws://127.0.0.1:8741", "http://LOCALHOST:8742",
	} {
		if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", origin)); !ok || reason != "" {
			t.Errorf("Origin %q: ok=%v reason=%q, want allowed", origin, ok, reason)
		}
	}
}

func TestGuardAllowsExtraOrigins(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", []string{"http://127.0.0.1:9000", "https://ui.example", "not an origin", "ftp://ui.example"})
	if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", "http://127.0.0.1:9000")); !ok || reason != "" {
		t.Errorf("extra UI origin: ok=%v reason=%q", ok, reason)
	}
	// https with no port defaults to 443 and normalizes to an explicit port.
	if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", "https://ui.example")); !ok || reason != "" {
		t.Errorf("extra https origin: ok=%v reason=%q", ok, reason)
	}
	// When extras are given, the 8742 defaults are not added.
	if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", "http://127.0.0.1:8742")); ok || reason != "bad_origin" {
		t.Errorf("default UI origin with extras set: ok=%v reason=%q, want bad_origin", ok, reason)
	}
	for _, origin := range []string{"not an origin", "ftp://ui.example"} {
		if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", origin)); ok || reason != "bad_origin" {
			t.Errorf("Origin %q: ok=%v reason=%q, want bad_origin", origin, ok, reason)
		}
	}
}

func TestGuardAllowsMissingOrigin(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", "")); !ok || reason != "" {
		t.Errorf("missing Origin: ok=%v reason=%q, want allowed", ok, reason)
	}
}

func TestGuardZeroValueAllowsAll(t *testing.T) {
	var g httpserver.Guard
	if ok, reason := g.Allow(guardRequest("evil.example", "https://evil.example")); !ok || reason != "" {
		t.Errorf("zero guard: ok=%v reason=%q, want allowed", ok, reason)
	}
	if got := g.OriginPatterns(); got != nil {
		t.Errorf("zero guard OriginPatterns = %v, want nil", got)
	}
}

func TestGuardRefusesMalformedOrigin(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	for _, origin := range []string{"http://[::1", "http://", "http:///path", "://", "http://:80"} {
		ok, reason := g.Allow(guardRequest("127.0.0.1:8741", origin))
		if ok || reason != "bad_origin" {
			t.Errorf("Origin %q: ok=%v reason=%q, want bad_origin", origin, ok, reason)
		}
	}
}

func TestGuardRefusesHostWithoutPort(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	if ok, reason := g.Allow(guardRequest("localhost", "")); ok || reason != "bad_host" {
		t.Errorf("port-less Host on :8741: ok=%v reason=%q, want bad_host", ok, reason)
	}
}

func TestNewGuardBadListen(t *testing.T) {
	for _, listen := range []string{"127.0.0.1", "127.0.0.1:", ""} {
		g := httpserver.NewGuard(listen, nil)
		if ok, reason := g.Allow(guardRequest("127.0.0.1:8741", "")); ok || reason != "bad_host" {
			t.Errorf("listen %q: ok=%v reason=%q, want bad_host", listen, ok, reason)
		}
	}
}

func TestGuardOriginPatterns(t *testing.T) {
	g := httpserver.NewGuard("127.0.0.1:8741", nil)
	want := []string{
		"http://127.0.0.1:8741", "http://127.0.0.1:8742", "http://[::1]:8741", "http://[::1]:8742",
		"http://localhost:8741", "http://localhost:8742", "ws://127.0.0.1:8741", "ws://[::1]:8741", "ws://localhost:8741",
	}
	if got := g.OriginPatterns(); !reflect.DeepEqual(got, want) {
		t.Errorf("OriginPatterns = %v, want %v", got, want)
	}
	for _, p := range g.OriginPatterns() {
		if len(p) == 0 || p == "*" || p[len(p)-1] == '*' {
			t.Errorf("OriginPatterns emitted a wildcard: %q", p)
		}
	}
}
