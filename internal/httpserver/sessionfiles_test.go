package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/httpserver"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
	"github.com/graeme-lockley/ai-harness/internal/sessionfiles"
)

type stubSessionFiles struct {
	tree    []sessionfiles.TreeEntry
	treeErr error

	file    sessionfiles.File
	readErr error

	opened  sessionfiles.Opened
	openErr error

	version  string
	writeErr error

	status    sessionfiles.Status
	statusErr error

	diff    sessionfiles.Diff
	diffErr error

	gotProject, gotBoard, gotPath, gotContent, gotBase string
	calls                                              int
	writeCalls                                         int
}

func (s *stubSessionFiles) Tree(_ context.Context, project, board, path string) ([]sessionfiles.TreeEntry, error) {
	s.calls++
	s.gotProject, s.gotBoard, s.gotPath = project, board, path
	return s.tree, s.treeErr
}

func (s *stubSessionFiles) Read(_ context.Context, project, board, path string) (sessionfiles.File, error) {
	s.calls++
	s.gotProject, s.gotBoard, s.gotPath = project, board, path
	return s.file, s.readErr
}

func (s *stubSessionFiles) Open(_ context.Context, project, board, path string) (sessionfiles.Opened, error) {
	s.calls++
	s.gotProject, s.gotBoard, s.gotPath = project, board, path
	return s.opened, s.openErr
}

func (s *stubSessionFiles) Write(_ context.Context, project, board, path, content, baseVersion string) (string, error) {
	s.calls++
	s.writeCalls++
	s.gotProject, s.gotBoard, s.gotPath, s.gotContent, s.gotBase = project, board, path, content, baseVersion
	return s.version, s.writeErr
}

func (s *stubSessionFiles) Status(_ context.Context, project, board string) (sessionfiles.Status, error) {
	s.calls++
	s.gotProject, s.gotBoard = project, board
	return s.status, s.statusErr
}

func (s *stubSessionFiles) Diff(_ context.Context, project, board, path string) (sessionfiles.Diff, error) {
	s.calls++
	s.gotProject, s.gotBoard, s.gotPath = project, board, path
	return s.diff, s.diffErr
}

type fakeSessionFile struct {
	data      []byte
	pos       int
	reads     int
	readErr   error
	readErrAt int
	seekErr   error
	closed    bool
}

func (f *fakeSessionFile) Read(p []byte) (int, error) {
	f.reads++
	if f.readErr != nil && f.reads == f.readErrAt {
		return 0, f.readErr
	}
	if f.pos >= len(f.data) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.pos:])
	f.pos += n
	return n, nil
}

func (f *fakeSessionFile) Seek(offset int64, _ int) (int64, error) {
	if f.seekErr != nil {
		return 0, f.seekErr
	}
	f.pos = int(offset)
	return offset, nil
}

func (f *fakeSessionFile) Close() error {
	f.closed = true
	return nil
}

func sessionServer(t *testing.T, stub httpserver.SessionFiles) *httpserver.Server {
	t.Helper()
	srv := httpserver.New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	if stub != nil {
		srv.SetSessionFiles(stub)
	}
	return srv
}

func putSession(t *testing.T, srv *httpserver.Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, path, strings.NewReader(body)))
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) api.Error {
	t.Helper()
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return e
}

func TestSessionEndpointsUnavailable(t *testing.T) {
	srv := sessionServer(t, nil)
	cases := []struct {
		method, path, body string
	}{
		{http.MethodGet, "/session/tree?project=p", ""},
		{http.MethodGet, "/session/file?project=p&path=a", ""},
		{http.MethodPut, "/session/file?project=p&path=a", `{"content":"","base_version":""}`},
		{http.MethodGet, "/session/status?project=p", ""},
		{http.MethodGet, "/session/diff?project=p", ""},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s: status = %d, want 503", tc.method, tc.path, rec.Code)
			continue
		}
		if e := decodeError(t, rec); e.Error.Code != "store_unavailable" {
			t.Errorf("%s %s: body = %s", tc.method, tc.path, rec.Body.String())
		}
	}
}

func TestSessionInvalidRequests(t *testing.T) {
	stub := &stubSessionFiles{}
	srv := sessionServer(t, stub)
	cases := []struct {
		method, path, body string
	}{
		// Missing or blank project on every file route.
		{http.MethodGet, "/session/tree", ""},
		{http.MethodGet, "/session/tree?project=&board=build", ""},
		{http.MethodGet, "/session/tree?project=%20&board=build", ""},
		{http.MethodGet, "/session/file?board=build&path=a", ""},
		{http.MethodPut, "/session/file?board=build&path=a", `{"content":"","base_version":""}`},
		{http.MethodGet, "/session/status?board=build", ""},
		{http.MethodGet, "/session/diff?board=build", ""},
		// Missing or blank board on every file route.
		{http.MethodGet, "/session/tree?project=p", ""},
		{http.MethodGet, "/session/tree?project=p&board=", ""},
		{http.MethodGet, "/session/tree?project=p&board=%20", ""},
		{http.MethodGet, "/session/file?project=p&path=a", ""},
		{http.MethodPut, "/session/file?project=p&path=a", `{"content":"","base_version":""}`},
		{http.MethodGet, "/session/status?project=p", ""},
		{http.MethodGet, "/session/diff?project=p", ""},
		// Missing path.
		{http.MethodGet, "/session/file?project=p&board=build", ""},
		{http.MethodPut, "/session/file?project=p&board=build", `{"content":"","base_version":""}`},
		// Malformed write body.
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{`},
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{}`},
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{"content":"x"}`},
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{"base_version":""}`},
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{"content":null,"base_version":""}`},
		{http.MethodPut, "/session/file?project=p&board=build&path=a", `{"content":1,"base_version":""}`},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s %s: status = %d, want 400 (%s)", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
			continue
		}
		if e := decodeError(t, rec); e.Error.Code != "invalid_request" {
			t.Errorf("%s %s: body = %s", tc.method, tc.path, rec.Body.String())
		}
	}
	if stub.calls != 0 || stub.writeCalls != 0 {
		t.Fatalf("service called %d times (%d writes) for invalid requests", stub.calls, stub.writeCalls)
	}
}

func TestSessionTree(t *testing.T) {
	stub := &stubSessionFiles{tree: []sessionfiles.TreeEntry{
		{Name: "dir", Path: "dir", Kind: "dir", Size: 0, Git: "", Ignored: false},
		{Name: "a.txt", Path: "dir/a.txt", Kind: "file", Size: 12, Git: "??", Ignored: true},
	}}
	srv := sessionServer(t, stub)
	rec := get(t, srv, "/session/tree?project=acme%2Ftools&board=build&path=dir%2Fsub")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if stub.gotProject != "acme/tools" || stub.gotBoard != "build" || stub.gotPath != "dir/sub" {
		t.Fatalf("args = %q, %q, %q", stub.gotProject, stub.gotBoard, stub.gotPath)
	}
	var out api.SessionTree
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 || out.Entries[0].Kind != api.SessionTreeEntryKindDir ||
		out.Entries[1].Path != "dir/a.txt" || out.Entries[1].Size != 12 ||
		out.Entries[1].Git != "??" || !out.Entries[1].Ignored {
		t.Fatalf("tree = %+v", out)
	}

	// Nil entries still marshal as [].
	stub.tree = nil
	rec = get(t, srv, "/session/tree?project=p&board=build")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if stub.gotPath != "" {
		t.Fatalf("root path = %q", stub.gotPath)
	}
	if !strings.Contains(rec.Body.String(), `"entries": []`) {
		t.Fatalf("empty tree body = %s", rec.Body.String())
	}
}

func TestSessionFileRead(t *testing.T) {
	stub := &stubSessionFiles{file: sessionfiles.File{
		Path: "dir/a.txt", Size: 5, Version: "abc123", Binary: false, Truncated: true, Content: "hello",
	}}
	srv := sessionServer(t, stub)
	rec := get(t, srv, "/session/file?project=p&board=build&path=dir%2Fa.txt")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.gotProject != "p" || stub.gotBoard != "build" || stub.gotPath != "dir/a.txt" {
		t.Fatalf("args = %q, %q, %q", stub.gotProject, stub.gotBoard, stub.gotPath)
	}
	var out api.SessionFile
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Path != "dir/a.txt" || out.Size != 5 || out.Version != "abc123" || out.Binary || !out.Truncated || out.Content != "hello" {
		t.Fatalf("file = %+v", out)
	}
}

func TestSessionFileWrite(t *testing.T) {
	stub := &stubSessionFiles{version: "newsha"}
	srv := sessionServer(t, stub)
	rec := putSession(t, srv, "/session/file?project=p&board=build&path=dir%2Fa.txt", `{"content":"hello","base_version":"oldsha"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.writeCalls != 1 || stub.gotProject != "p" || stub.gotBoard != "build" || stub.gotPath != "dir/a.txt" ||
		stub.gotContent != "hello" || stub.gotBase != "oldsha" {
		t.Fatalf("write args = %+v", stub)
	}
	var out api.SessionFileWriteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Version != "newsha" {
		t.Fatalf("result = %+v", out)
	}

	// Empty content and empty base version are valid explicitly-present strings.
	rec = putSession(t, srv, "/session/file?project=p&board=build&path=new.txt", `{"content":"","base_version":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty create status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.gotContent != "" || stub.gotBase != "" || stub.gotBoard != "build" || stub.gotPath != "new.txt" {
		t.Fatalf("empty write args = %+v", stub)
	}
}

func TestSessionStatus(t *testing.T) {
	stub := &stubSessionFiles{status: sessionfiles.Status{Entries: []sessionfiles.StatusEntry{
		{Path: "a.txt", Codes: " M"},
		{Path: "b.txt", Codes: "R ", RenamedFrom: "old.txt"},
	}}}
	srv := sessionServer(t, stub)
	rec := get(t, srv, "/session/status?project=acme%2Ftools&board=build")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.gotProject != "acme/tools" || stub.gotBoard != "build" {
		t.Fatalf("lookup = %q/%q", stub.gotProject, stub.gotBoard)
	}
	var out api.SessionStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 || out.Entries[0].Path != "a.txt" || out.Entries[0].Codes != " M" ||
		out.Entries[1].RenamedFrom != "old.txt" {
		t.Fatalf("status = %+v", out)
	}

	stub.status = sessionfiles.Status{}
	rec = get(t, srv, "/session/status?project=p&board=build")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"entries": []`) {
		t.Fatalf("empty status body = %s", rec.Body.String())
	}
}

func TestSessionDiff(t *testing.T) {
	stub := &stubSessionFiles{diff: sessionfiles.Diff{Content: "diff --git a/x b/x", Truncated: true}}
	srv := sessionServer(t, stub)

	rec := get(t, srv, "/session/diff?project=p&board=build")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.gotProject != "p" || stub.gotBoard != "build" || stub.gotPath != "" {
		t.Fatalf("args = %q, %q, %q", stub.gotProject, stub.gotBoard, stub.gotPath)
	}
	var out api.SessionDiff
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Content != "diff --git a/x b/x" || !out.Truncated {
		t.Fatalf("diff = %+v", out)
	}

	rec = get(t, srv, "/session/diff?project=p&board=build&path=dir%2Fx")
	if rec.Code != http.StatusOK {
		t.Fatalf("path diff status = %d", rec.Code)
	}
	if stub.gotBoard != "build" || stub.gotPath != "dir/x" {
		t.Fatalf("board/path = %q/%q", stub.gotBoard, stub.gotPath)
	}
}

func TestSessionErrorMapping(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		code    string
		version any
	}{
		{"unknown project", sessionfiles.ErrUnknownProject, 404, "unknown_project", nil},
		{"unknown board", sessionfiles.ErrUnknownBoard, 404, "unknown_board", nil},
		{"forbidden", sessionfiles.ErrForbidden, 403, "forbidden_path", nil},
		{"not found", sessionfiles.ErrNotFound, 404, "not_found", nil},
		{"stale", &sessionfiles.StaleError{Version: "cur"}, 409, "stale_file", "cur"},
		{"exists", sessionfiles.ErrExists, 409, "file_exists", nil},
		{"internal", errors.New("boom"), 500, "internal", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubSessionFiles{treeErr: tc.err}
			srv := sessionServer(t, stub)
			rec := get(t, srv, "/session/tree?project=p&board=build")
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			e := decodeError(t, rec)
			if e.Error.Code != tc.code {
				t.Fatalf("code = %q, want %q", e.Error.Code, tc.code)
			}
			if tc.version != nil && e.Error.Details["version"] != tc.version {
				t.Fatalf("details = %v, want version %v", e.Error.Details, tc.version)
			}
			if tc.version == nil && e.Error.Details != nil {
				t.Fatalf("unexpected details = %v", e.Error.Details)
			}
		})
	}

	// Every session handler routes its service error through sessionError.
	routes := []struct {
		name, method, path, body string
		set                      func(*stubSessionFiles, error)
	}{
		{"tree", http.MethodGet, "/session/tree?project=p&board=build", "", func(s *stubSessionFiles, err error) { s.treeErr = err }},
		{"read", http.MethodGet, "/session/file?project=p&board=build&path=a", "", func(s *stubSessionFiles, err error) { s.readErr = err }},
		{"open", http.MethodGet, "/session/file?project=p&board=build&path=a&raw=1", "", func(s *stubSessionFiles, err error) { s.openErr = err }},
		{"write", http.MethodPut, "/session/file?project=p&board=build&path=a", `{"content":"","base_version":""}`, func(s *stubSessionFiles, err error) { s.writeErr = err }},
		{"status", http.MethodGet, "/session/status?project=p&board=build", "", func(s *stubSessionFiles, err error) { s.statusErr = err }},
		{"diff", http.MethodGet, "/session/diff?project=p&board=build", "", func(s *stubSessionFiles, err error) { s.diffErr = err }},
	}
	for _, route := range routes {
		for _, errCase := range []struct {
			name   string
			err    error
			status int
			code   string
		}{
			{"forbidden", sessionfiles.ErrForbidden, http.StatusForbidden, "forbidden_path"},
			{"unknown board", sessionfiles.ErrUnknownBoard, http.StatusNotFound, "unknown_board"},
		} {
			t.Run(route.name+"/"+errCase.name, func(t *testing.T) {
				stub := &stubSessionFiles{}
				route.set(stub, errCase.err)
				srv := sessionServer(t, stub)
				rec := httptest.NewRecorder()
				srv.Handler().ServeHTTP(rec, httptest.NewRequest(route.method, route.path, strings.NewReader(route.body)))
				if rec.Code != errCase.status {
					t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
				}
				if e := decodeError(t, rec); e.Error.Code != errCase.code {
					t.Fatalf("body = %s", rec.Body.String())
				}
			})
		}
	}
}

func TestSessionRawStreaming(t *testing.T) {
	cases := []struct {
		name       string
		data       []byte
		wantType   string
		wantInline bool
	}{
		{"html", []byte("<html><body><script>alert(1)</script></body></html>"), "text/plain; charset=utf-8", false},
		{"svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`), "text/plain; charset=utf-8", false},
		{"svg bare", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), "text/plain; charset=utf-8", false},
		{"png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "image/png", true},
		{"pdf", []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"), "application/pdf", true},
		{"text", []byte("hello world"), "text/plain; charset=utf-8", false},
		{"empty", nil, "text/plain; charset=utf-8", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeSessionFile{data: tc.data}
			stub := &stubSessionFiles{opened: sessionfiles.Opened{File: f, Size: int64(len(tc.data))}}
			srv := sessionServer(t, stub)
			rec := get(t, srv, "/session/file?project=p&board=build&path=a&raw=1")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
			}
			if stub.gotPath != "a" {
				t.Fatalf("path = %q", stub.gotPath)
			}
			if got := rec.Header().Get("Content-Type"); got != tc.wantType {
				t.Fatalf("Content-Type = %q, want %q", got, tc.wantType)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("X-Content-Type-Options = %q", got)
			}
			if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(tc.data)) {
				t.Fatalf("Content-Length = %q", got)
			}
			if got := rec.Header().Get("Content-Disposition"); (got == "inline") != tc.wantInline {
				t.Fatalf("Content-Disposition = %q, wantInline=%v", got, tc.wantInline)
			}
			if !strings.EqualFold(rec.Body.String(), string(tc.data)) {
				t.Fatalf("body = %q, want %q", rec.Body.Bytes(), tc.data)
			}
			if !f.closed {
				t.Fatal("file not closed")
			}
		})
	}
}

func TestSessionRawErrors(t *testing.T) {
	t.Run("peek read error", func(t *testing.T) {
		f := &fakeSessionFile{data: []byte("hello"), readErr: errors.New("read boom"), readErrAt: 1}
		stub := &stubSessionFiles{opened: sessionfiles.Opened{File: f, Size: 5}}
		srv := sessionServer(t, stub)
		rec := get(t, srv, "/session/file?project=p&board=build&path=a&raw=1")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if e := decodeError(t, rec); e.Error.Code != "internal" || !strings.Contains(e.Error.Message, "read boom") {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if !f.closed {
			t.Fatal("file not closed")
		}
	})
	t.Run("seek error", func(t *testing.T) {
		f := &fakeSessionFile{data: []byte("hello"), seekErr: errors.New("seek boom")}
		stub := &stubSessionFiles{opened: sessionfiles.Opened{File: f, Size: 5}}
		srv := sessionServer(t, stub)
		rec := get(t, srv, "/session/file?project=p&board=build&path=a&raw=1")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if e := decodeError(t, rec); e.Error.Code != "internal" || !strings.Contains(e.Error.Message, "seek boom") {
			t.Fatalf("body = %s", rec.Body.String())
		}
		if !f.closed {
			t.Fatal("file not closed")
		}
	})
	t.Run("stream read error", func(t *testing.T) {
		data := make([]byte, 600)
		f := &fakeSessionFile{data: data, readErr: errors.New("stream boom"), readErrAt: 2}
		stub := &stubSessionFiles{opened: sessionfiles.Opened{File: f, Size: int64(len(data))}}
		srv := sessionServer(t, stub)
		rec := get(t, srv, "/session/file?project=p&board=build&path=a&raw=1")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if !f.closed {
			t.Fatal("file not closed")
		}
	})
}

func TestSessionEncodedTraversalForwarded(t *testing.T) {
	stub := &stubSessionFiles{readErr: sessionfiles.ErrForbidden}
	srv := sessionServer(t, stub)
	rec := get(t, srv, "/session/file?project=p&board=build&path=%2e%2e%2fsecret.txt")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if stub.gotPath != "../secret.txt" {
		t.Fatalf("forwarded path = %q, want ../secret.txt", stub.gotPath)
	}
}
