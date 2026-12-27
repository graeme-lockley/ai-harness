package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/sessionfiles"
)

// SessionFiles is the session workspace file surface: list, read, raw-open, write, status and
// diff. Nil until SetSessionFiles is called.
type SessionFiles interface {
	Tree(ctx context.Context, project, board, path string) ([]sessionfiles.TreeEntry, error)
	Read(ctx context.Context, project, board, path string) (sessionfiles.File, error)
	Open(ctx context.Context, project, board, path string) (sessionfiles.Opened, error)
	Write(ctx context.Context, project, board, path, content, baseVersion string) (string, error)
	Status(ctx context.Context, project, board string) (sessionfiles.Status, error)
	Diff(ctx context.Context, project, board, path string) (sessionfiles.Diff, error)
}

// SetSessionFiles serves the five /session/* paths through f; until it is called they are
// unavailable.
func (s *Server) SetSessionFiles(f SessionFiles) { s.sessionFiles = f }

func (s *Server) sessionReady(w http.ResponseWriter) bool {
	if s.sessionFiles == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return false
	}
	return true
}

// sessionTarget parses project, board and path. project and board are always required; path
// is required when pathRequired is set. On failure it writes invalid_request and returns ok
// false.
func sessionTarget(w http.ResponseWriter, r *http.Request, pathRequired bool) (project, board, path string, ok bool) {
	project, board, ok = sessionScope(w, r)
	if !ok {
		return "", "", "", false
	}
	path = r.URL.Query().Get("path")
	if pathRequired && path == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "path is required")
		return "", "", "", false
	}
	return project, board, path, true
}

func (s *Server) handleSessionTree(w http.ResponseWriter, r *http.Request) {
	if !s.sessionReady(w) {
		return
	}
	project, board, path, ok := sessionTarget(w, r, false)
	if !ok {
		return
	}
	entries, err := s.sessionFiles.Tree(r.Context(), project, board, path)
	if sessionError(w, err) {
		return
	}
	out := api.SessionTree{Entries: make([]api.SessionTreeEntry, 0, len(entries))}
	for _, e := range entries {
		out.Entries = append(out.Entries, api.SessionTreeEntry{
			Name: e.Name, Path: e.Path, Kind: api.SessionTreeEntryKind(e.Kind),
			Size: e.Size, Git: e.Git, Ignored: e.Ignored,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSessionFile(w http.ResponseWriter, r *http.Request) {
	if !s.sessionReady(w) {
		return
	}
	project, board, path, ok := sessionTarget(w, r, true)
	if !ok {
		return
	}
	if r.URL.Query().Get("raw") == "1" {
		s.handleSessionRaw(w, r, project, board, path)
		return
	}
	f, err := s.sessionFiles.Read(r.Context(), project, board, path)
	if sessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, api.SessionFile{
		Path: f.Path, Size: f.Size, Version: f.Version,
		Binary: f.Binary, Truncated: f.Truncated, Content: f.Content,
	})
}

func (s *Server) handleSessionFileWrite(w http.ResponseWriter, r *http.Request) {
	if !s.sessionReady(w) {
		return
	}
	project, board, path, ok := sessionTarget(w, r, true)
	if !ok {
		return
	}
	var req struct {
		Content     *string `json:"content"`
		BaseVersion *string `json:"base_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Content == nil || req.BaseVersion == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON with content and base_version")
		return
	}
	version, err := s.sessionFiles.Write(r.Context(), project, board, path, *req.Content, *req.BaseVersion)
	if sessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, api.SessionFileWriteResult{Version: version})
}

func (s *Server) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	if !s.sessionReady(w) {
		return
	}
	project, board, _, ok := sessionTarget(w, r, false)
	if !ok {
		return
	}
	st, err := s.sessionFiles.Status(r.Context(), project, board)
	if sessionError(w, err) {
		return
	}
	out := api.SessionStatus{Entries: make([]api.SessionStatusEntry, 0, len(st.Entries))}
	for _, e := range st.Entries {
		out.Entries = append(out.Entries, api.SessionStatusEntry{
			Path: e.Path, Codes: e.Codes, RenamedFrom: e.RenamedFrom,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSessionDiff(w http.ResponseWriter, r *http.Request) {
	if !s.sessionReady(w) {
		return
	}
	project, board, path, ok := sessionTarget(w, r, false)
	if !ok {
		return
	}
	diff, err := s.sessionFiles.Diff(r.Context(), project, board, path)
	if sessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, api.SessionDiff{Content: diff.Content, Truncated: diff.Truncated})
}

// handleSessionRaw streams a file: peek up to 512 bytes, sniff, rewind and copy the bytes with
// nosniff. HTML and SVG are forced to text/plain; images and PDFs get Content-Disposition: inline.
func (s *Server) handleSessionRaw(w http.ResponseWriter, r *http.Request, project, board, path string) {
	opened, err := s.sessionFiles.Open(r.Context(), project, board, path)
	if sessionError(w, err) {
		return
	}
	defer func() { _ = opened.File.Close() }()
	head := make([]byte, 512)
	n, err := io.ReadFull(opened.File, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	head = head[:n]
	if _, err := opened.File.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	ct := sessionRawContentType(head)
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.FormatInt(opened.Size, 10))
	if strings.HasPrefix(ct, "image/") || ct == "application/pdf" {
		h.Set("Content-Disposition", "inline")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, opened.File)
}

// sessionRawContentType sniffs the stream, forcing HTML and SVG to text/plain so they are never
// rendered as active content from the workspace.
func sessionRawContentType(head []byte) string {
	ct := http.DetectContentType(head)
	lower := bytes.ToLower(head)
	markup := strings.HasPrefix(ct, "text/xml") || strings.HasPrefix(ct, "application/xml") ||
		strings.HasPrefix(ct, "text/plain")
	if strings.HasPrefix(ct, "text/html") || ct == "image/svg+xml" ||
		(markup && bytes.Contains(lower, []byte("<svg"))) {
		return "text/plain; charset=utf-8"
	}
	return ct
}

// sessionError writes the error response for a session file verb and reports whether err was
// one. A stale write carries the current file version in error.details.version.
func sessionError(w http.ResponseWriter, err error) bool {
	var stale *sessionfiles.StaleError
	switch {
	case errors.Is(err, sessionfiles.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, sessionfiles.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	case errors.Is(err, sessionfiles.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden_path", err.Error())
	case errors.Is(err, sessionfiles.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.As(err, &stale):
		writeJSON(w, http.StatusConflict, api.Error{Error: api.ErrorBody{
			Code: "stale_file", Message: err.Error(), Details: map[string]any{"version": stale.Version},
		}})
	case errors.Is(err, sessionfiles.ErrExists):
		writeError(w, http.StatusConflict, "file_exists", err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	default:
		return false
	}
	return true
}
