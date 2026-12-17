package httpserver_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

func TestGetHealth_IdleSnapshot(t *testing.T) {
	snap := runtime.New("127.0.0.1:8741", 2, "/tmp/ai-harness-runs")
	srv := httpserver.New(snap)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var h api.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatalf("decode: %v\nbody: %s", err, rec.Body.String())
	}

	if h.Status != "ok" {
		t.Errorf("status = %q, want ok", h.Status)
	}
	if h.Listen != "127.0.0.1:8741" {
		t.Errorf("listen = %q, want 127.0.0.1:8741", h.Listen)
	}
	if h.Agents.Slots != 2 {
		t.Errorf("agents.slots = %d, want 2", h.Agents.Slots)
	}
	if h.Agents.Held != 0 {
		t.Errorf("agents.held = %d, want 0", h.Agents.Held)
	}
	if h.Agents.Running == nil {
		t.Fatal("agents.running is nil, want empty slice")
	}
	if len(h.Agents.Running) != 0 {
		t.Errorf("agents.running len = %d, want 0", len(h.Agents.Running))
	}
	if h.Logs.Root == nil || *h.Logs.Root != "/tmp/ai-harness-runs" {
		t.Errorf("logs.root = %v, want /tmp/ai-harness-runs", h.Logs.Root)
	}
}

func TestGetHealth_NullLogRoot(t *testing.T) {
	snap := runtime.New("127.0.0.1:9000", 1, "")
	srv := httpserver.New(snap)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var h api.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if h.Logs.Root != nil {
		t.Errorf("logs.root = %v, want null", *h.Logs.Root)
	}
}

func TestGetHealth_EncodeError(t *testing.T) {
	snap := runtime.New("127.0.0.1:8741", 1, "")
	srv := httpserver.New(snap)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := &failResponseWriter{header: make(http.Header)}
	srv.Handler().ServeHTTP(w, req)

	if w.status != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.status)
	}
	if !contains(string(w.body), "encode_failed") {
		t.Fatalf("body = %q", w.body)
	}
}

type failResponseWriter struct {
	header http.Header
	status int
	body   []byte
}

func (f *failResponseWriter) Header() http.Header { return f.header }
func (f *failResponseWriter) Write(b []byte) (int, error) {
	if f.status == 0 {
		f.status = http.StatusOK
	}
	// First Write is from json.Encoder — fail it so handleHealth hits the error path.
	if f.status == http.StatusOK && len(f.body) == 0 {
		return 0, errors.New("write failed")
	}
	f.body = append(f.body, b...)
	return len(b), nil
}
func (f *failResponseWriter) WriteHeader(status int) { f.status = status }

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || stringIndex(s, sub) >= 0)
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
