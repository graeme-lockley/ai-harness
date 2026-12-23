package httpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/execute"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

func TestReadTail_StatFails(t *testing.T) {
	old := statFile
	statFile = func(*os.File) (os.FileInfo, error) { return nil, errors.New("stale handle") }
	t.Cleanup(func() { statFile = old })
	path := filepath.Join(t.TempDir(), "r1.log")
	os.WriteFile(path, []byte("x"), 0o644)
	if err := readTail(path, 10, &api.RunLogRead{}); err == nil || err.Error() != "stale handle" {
		t.Errorf("err = %v", err)
	}
}

type seamLogs struct {
	run  cards.LogRun
	recs int
}

func (l *seamLogs) RunLog(context.Context, string, *int) (cards.LogRun, error) {
	return l.run, nil
}
func (l *seamLogs) RunLogByID(context.Context, string) (cards.LogRun, error) {
	return l.run, nil
}
func (l *seamLogs) RunEnded(context.Context, string) (string, bool, error) {
	return "ok", true, nil
}
func (l *seamLogs) RecordTranscript(context.Context, string, string) error {
	l.recs++
	return nil
}

func TestTranscriptPathSeamsFail(t *testing.T) {
	for name, override := range map[string]func(*testing.T){
		"create temp fails": func(t *testing.T) {
			old := createTempFile
			createTempFile = func(string, string) (*os.File, error) { return nil, errors.New("no temp") }
			t.Cleanup(func() { createTempFile = old })
		},
		"rename fails": func(t *testing.T) {
			old := renameFile
			renameFile = func(string, string) error { return errors.New("rename refused") }
			t.Cleanup(func() { renameFile = old })
		},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "r1.log")
		if err := os.WriteFile(path, []byte("plain\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(execute.EventsFile(path), []byte(`{"type":"agent_settled"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		logs := &seamLogs{run: cards.LogRun{Card: "c1", Run: "r1", Path: path,
			StartedAt: "2026-01-02T03:04:05Z", EndedAt: "2026-01-02T03:04:15Z"}}
		srv := New(runtime.New("", 1, "", ""), nil, nil, nil, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		srv.SetLogs(logs)
		t.Run(name, func(t *testing.T) {
			override(t)
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/logs?run=r1&format=transcript", nil))
			if rec.Code != http.StatusInternalServerError || logs.recs != 0 {
				t.Errorf("status = %d body %s records %d, want 500 and none", rec.Code, rec.Body.String(), logs.recs)
			}
		})
	}
}
