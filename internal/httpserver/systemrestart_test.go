package httpserver_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/systemrestart"
)

type stubRestart struct {
	logPath string
	err     error
	calls   int
	got     systemrestart.Handshake
}

func (s *stubRestart) Accept(h systemrestart.Handshake) (string, error) {
	s.calls++
	s.got = h
	return s.logPath, s.err
}

func restartServer(t *testing.T, svc httpserver.SystemRestart, logs *bytes.Buffer) *httpserver.Server {
	t.Helper()
	srv := newServer(runtime.New("127.0.0.1:8741", 1, "", ""), nil, logs)
	if svc != nil {
		srv.SetSystemRestart(svc)
	}
	return srv
}

func postRestart(t *testing.T, srv *httpserver.Server, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8741/system/restart", strings.NewReader(`{"command":"do-not-log"}`))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func validRestartHeaders() map[string]string {
	return map[string]string{
		"X-Harness-UI-PID":  fmt.Sprint(os.Getpid()),
		"X-Harness-UI-Port": "8742",
		"X-Harness-UI-Addr": "127.0.0.1:8741",
	}
}

func TestSystemRestart_AcceptedSignalsShutdown(t *testing.T) {
	logs := &bytes.Buffer{}
	svc := &stubRestart{logPath: "/tmp/home/logs/restart.log"}
	srv := restartServer(t, svc, logs)
	rec := postRestart(t, srv, validRestartHeaders())
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body api.SystemRestart
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v\n%s", err, rec.Body.String())
	}
	if body.Status != api.SystemRestartStatusRestarting || body.Log != "/tmp/home/logs/restart.log" {
		t.Fatalf("body = %+v", body)
	}
	if svc.calls != 1 || svc.got.UIPID != os.Getpid() || svc.got.UIPort != 8742 || svc.got.UIAddr != "127.0.0.1:8741" {
		t.Fatalf("service calls=%d handshake=%+v", svc.calls, svc.got)
	}
	select {
	case <-srv.RestartRequested():
	default:
		t.Fatal("RestartRequested was not closed after the 202 response")
	}
	if !strings.Contains(logs.String(), `"msg":"restart requested"`) {
		t.Fatalf("missing restart requested log:\n%s", logs.String())
	}
}

func TestSystemRestart_MissingOrMalformedHandshake(t *testing.T) {
	base := validRestartHeaders()
	tests := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{"missing pid", func(h map[string]string) { delete(h, "X-Harness-UI-PID") }},
		{"missing port", func(h map[string]string) { delete(h, "X-Harness-UI-Port") }},
		{"missing addr", func(h map[string]string) { delete(h, "X-Harness-UI-Addr") }},
		{"pid whitespace", func(h map[string]string) { h["X-Harness-UI-PID"] = " 123" }},
		{"pid trailing whitespace", func(h map[string]string) { h["X-Harness-UI-PID"] = "123 " }},
		{"pid non numeric", func(h map[string]string) { h["X-Harness-UI-PID"] = "abc" }},
		{"pid signed", func(h map[string]string) { h["X-Harness-UI-PID"] = "+123" }},
		{"pid zero", func(h map[string]string) { h["X-Harness-UI-PID"] = "0" }},
		{"pid negative", func(h map[string]string) { h["X-Harness-UI-PID"] = "-1" }},
		{"pid overflow", func(h map[string]string) { h["X-Harness-UI-PID"] = "999999999999999999999" }},
		{"pid dead", func(h map[string]string) { h["X-Harness-UI-PID"] = "1073741824" }},
		{"port whitespace", func(h map[string]string) { h["X-Harness-UI-Port"] = " 8742 " }},
		{"port non numeric", func(h map[string]string) { h["X-Harness-UI-Port"] = "port" }},
		{"port zero", func(h map[string]string) { h["X-Harness-UI-Port"] = "0" }},
		{"port too high", func(h map[string]string) { h["X-Harness-UI-Port"] = "65536" }},
		{"port negative", func(h map[string]string) { h["X-Harness-UI-Port"] = "-1" }},
		{"addr whitespace", func(h map[string]string) { h["X-Harness-UI-Addr"] = " 127.0.0.1:8741" }},
		{"addr malformed", func(h map[string]string) { h["X-Harness-UI-Addr"] = "127.0.0.1" }},
		{"addr bad port", func(h map[string]string) { h["X-Harness-UI-Addr"] = "127.0.0.1:nope" }},
		{"addr zero port", func(h map[string]string) { h["X-Harness-UI-Addr"] = "127.0.0.1:0" }},
		{"addr non loopback", func(h map[string]string) { h["X-Harness-UI-Addr"] = "10.0.0.1:8741" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{}
			for k, v := range base {
				headers[k] = v
			}
			tc.mutate(headers)
			logs := &bytes.Buffer{}
			svc := &stubRestart{logPath: "/tmp/restart.log"}
			srv := restartServer(t, svc, logs)
			rec := postRestart(t, srv, headers)
			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "restart_unavailable" {
				t.Fatalf("body = %s", rec.Body.String())
			}
			if svc.calls != 0 {
				t.Fatalf("service called %d times for bad handshake", svc.calls)
			}
			if strings.Contains(logs.String(), `"msg":"restart requested"`) {
				t.Fatalf("malformed handshake logged restart requested:\n%s", logs.String())
			}
			if !strings.Contains(logs.String(), `"reason":"bad_handshake"`) {
				t.Fatalf("missing bad_handshake refusal:\n%s", logs.String())
			}
			select {
			case <-srv.RestartRequested():
				t.Fatal("RestartRequested closed for malformed handshake")
			default:
			}
		})
	}
}

func TestSystemRestart_LoopbackAddrForms(t *testing.T) {
	for _, addr := range []string{"localhost:8741", "[::1]:8741"} {
		svc := &stubRestart{logPath: "/tmp/restart.log"}
		srv := restartServer(t, svc, nil)
		headers := validRestartHeaders()
		headers["X-Harness-UI-Addr"] = addr
		if rec := postRestart(t, srv, headers); rec.Code != http.StatusAccepted {
			t.Fatalf("addr %q: status = %d, body %s", addr, rec.Code, rec.Body.String())
		}
	}
}

func TestSystemRestart_InProgressReturns409(t *testing.T) {
	svc := &stubRestart{err: fmt.Errorf("%w: already running", systemrestart.ErrInProgress)}
	srv := restartServer(t, svc, nil)
	rec := postRestart(t, srv, validRestartHeaders())
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "restart_in_progress" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	select {
	case <-srv.RestartRequested():
		t.Fatal("RestartRequested closed on refused request")
	default:
	}
}

func TestSystemRestart_UnavailableReturns409(t *testing.T) {
	svc := &stubRestart{err: fmt.Errorf("%w: source checkout missing", systemrestart.ErrUnavailable)}
	srv := restartServer(t, svc, nil)
	rec := postRestart(t, srv, validRestartHeaders())
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "restart_unavailable" {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestSystemRestart_SpawnFailureReturns500(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("%w: spawn failed", systemrestart.ErrFailed),
		errors.New("other failure"),
	} {
		svc := &stubRestart{err: err}
		srv := restartServer(t, svc, nil)
		rec := postRestart(t, srv, validRestartHeaders())
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("err %v: status = %d, body %s", err, rec.Code, rec.Body.String())
		}
		var e api.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "restart_failed" {
			t.Fatalf("body = %s", rec.Body.String())
		}
	}
}

func TestSystemRestart_NotConfiguredReturns409(t *testing.T) {
	logs := &bytes.Buffer{}
	srv := newServer(runtime.New("127.0.0.1:8741", 1, "", ""), nil, logs)
	rec := postRestart(t, srv, validRestartHeaders())
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "restart_unavailable" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"restart refused"`) || !strings.Contains(logs.String(), `"reason":"unavailable"`) {
		t.Fatalf("missing refusal log:\n%s", logs.String())
	}
	select {
	case <-srv.RestartRequested():
		t.Fatal("RestartRequested closed when not configured")
	default:
	}
}

func TestSystemRestart_RefusedByGuardBeforeService(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*http.Request)
	}{
		{"bad host", func(r *http.Request) { r.Host = "evil.example:8741" }},
		{"bad origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := &bytes.Buffer{}
			svc := &stubRestart{logPath: "/tmp/restart.log"}
			srv := restartServer(t, svc, logs)
			srv.SetGuard(httpserver.NewGuard("127.0.0.1:8741", nil))
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8741/system/restart", nil)
			for k, v := range validRestartHeaders() {
				req.Header.Set(k, v)
			}
			tc.mutate(req)
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "forbidden_origin" {
				t.Fatalf("body = %s", rec.Body.String())
			}
			if svc.calls != 0 {
				t.Fatalf("service called %d times through guard refusal", svc.calls)
			}
			if strings.Contains(logs.String(), `"msg":"restart requested"`) || strings.Contains(logs.String(), `"msg":"restart refused"`) {
				t.Fatalf("guard refusal reached restart handler logging:\n%s", logs.String())
			}
		})
	}
}

func TestSystemRestart_LogsRequestedAcceptedAndRefused(t *testing.T) {
	t.Run("accepted", func(t *testing.T) {
		logs := &bytes.Buffer{}
		svc := &stubRestart{logPath: "/tmp/restart.log"}
		srv := restartServer(t, svc, logs)
		if rec := postRestart(t, srv, validRestartHeaders()); rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		raw := logs.String()
		if strings.Contains(raw, "do-not-log") {
			t.Fatalf("request body logged:\n%s", raw)
		}
		recs := jsonRecordsFrom(t, raw)
		requested := byMsg(recs, "restart requested")
		if len(requested) != 1 || requested[0]["level"] != "INFO" ||
			requested[0]["ui_pid"] != float64(os.Getpid()) ||
			requested[0]["ui_port"] != float64(8742) ||
			requested[0]["ui_addr"] != "127.0.0.1:8741" {
			t.Fatalf("restart requested = %v", requested)
		}
		if len(byMsg(recs, "restart refused")) != 0 {
			t.Fatalf("unexpected refusal:\n%s", raw)
		}
	})
	t.Run("refused", func(t *testing.T) {
		logs := &bytes.Buffer{}
		svc := &stubRestart{err: fmt.Errorf("%w: busy", systemrestart.ErrInProgress)}
		srv := restartServer(t, svc, logs)
		if rec := postRestart(t, srv, validRestartHeaders()); rec.Code != http.StatusConflict {
			t.Fatalf("status = %d", rec.Code)
		}
		raw := logs.String()
		if strings.Contains(raw, "do-not-log") {
			t.Fatalf("request body logged:\n%s", raw)
		}
		recs := jsonRecordsFrom(t, raw)
		requested := byMsg(recs, "restart requested")
		if len(requested) != 1 || requested[0]["level"] != "INFO" ||
			requested[0]["ui_pid"] != float64(os.Getpid()) ||
			requested[0]["ui_port"] != float64(8742) ||
			requested[0]["ui_addr"] != "127.0.0.1:8741" {
			t.Fatalf("restart requested = %v", requested)
		}
		refused := byMsg(recs, "restart refused")
		if len(refused) != 1 || refused[0]["level"] != "WARN" ||
			refused[0]["reason"] != "in_progress" || refused[0]["err"] == nil ||
			refused[0]["ui_pid"] != float64(os.Getpid()) ||
			refused[0]["ui_port"] != float64(8742) ||
			refused[0]["ui_addr"] != "127.0.0.1:8741" {
			t.Fatalf("restart refused = %v", refused)
		}
	})
}

func jsonRecordsFrom(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func byMsg(recs []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, rec := range recs {
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}
