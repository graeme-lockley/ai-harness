package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/logging"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/report"
	"github.com/graeme-lockley/ai-harness/internal/runtime"
)

type stubReporter struct {
	got   report.Request
	rep   report.Report
	err   error
	calls int
}

func (s *stubReporter) Report(_ context.Context, req report.Request) (report.Report, error) {
	s.calls++
	s.got = req
	return s.rep, s.err
}

func reportTestServer(r Reporter) *Server {
	srv := New(runtime.New("", 1, "", ""), nil, nil, nil, logging.Discard())
	if r != nil {
		srv.SetReport(r)
	}
	return srv
}

func getReportPath(t *testing.T, srv *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestReportHandler_Unwired(t *testing.T) {
	rec := getReportPath(t, reportTestServer(nil), "/report?project=acme/tools&board=build")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var e api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "store_unavailable" {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestReportHandler_BadRequests(t *testing.T) {
	cases := map[string]string{
		"missing both":    "/report",
		"missing project": "/report?board=build",
		"missing board":   "/report?project=acme/tools",
		"blank project":   "/report?project=%20&board=build",
		"blank board":     "/report?project=acme/tools&board=%20",
		"bad from":        "/report?project=acme/tools&board=build&from=nope",
		"bad to":          "/report?project=acme/tools&board=build&to=nope",
		"equal":           "/report?project=acme/tools&board=build&from=2026-12-10T00:00:00Z&to=2026-12-10T00:00:00Z",
		"after":           "/report?project=acme/tools&board=build&from=2026-12-11T00:00:00Z&to=2026-12-10T00:00:00Z",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			stub := &stubReporter{}
			rec := getReportPath(t, reportTestServer(stub), path)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != "invalid_request" {
				t.Errorf("body = %s", rec.Body.String())
			}
			if stub.calls != 0 {
				t.Errorf("reporter called %d times", stub.calls)
			}
		})
	}
}

func TestReportHandler_DefaultsAndWindow(t *testing.T) {
	fixed := time.Date(2026, 12, 25, 10, 0, 0, 0, time.FixedZone("UTC+2", 2*3600))
	old := now
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = old })

	cases := []struct {
		name     string
		query    string
		wantFrom time.Time
		wantTo   time.Time
	}{
		{
			name:     "both default",
			query:    "/report?project=acme/tools&board=build",
			wantFrom: fixed.UTC().AddDate(0, 0, -30),
			wantTo:   fixed.UTC(),
		},
		{
			name:     "to only defaults from before it",
			query:    "/report?project=acme/tools&board=build&to=2026-12-01T00:00:00Z",
			wantFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "both explicit with offsets",
			query:    "/report?project=acme/tools&board=build&from=2026-12-02T02:00:00%2B02:00&to=2026-12-03T02:00:00%2B02:00",
			wantFrom: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
			wantTo:   time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubReporter{}
			rec := getReportPath(t, reportTestServer(stub), tc.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
			}
			if stub.got.Project != "acme/tools" || stub.got.Board != "build" {
				t.Errorf("request = %+v", stub.got)
			}
			if !stub.got.From.Equal(tc.wantFrom) || !stub.got.To.Equal(tc.wantTo) {
				t.Errorf("window = %v..%v, want %v..%v", stub.got.From, stub.got.To, tc.wantFrom, tc.wantTo)
			}
		})
	}
}

func TestReportHandler_WireMapping(t *testing.T) {
	passTrue, passFalse := true, false
	stub := &stubReporter{rep: report.Report{
		From:    "2026-12-01T00:00:00Z",
		To:      "2026-12-25T00:00:00Z",
		Columns: []string{"plan", "build"},
		Markers: []report.Marker{{
			SHA: "abc123", At: time.Date(2026, 12, 2, 4, 4, 5, 0, time.FixedZone("plus1", 3600)),
			Subject: "Touch agents", Paths: []string{".ai-harness", "AGENTS.md"},
		}},
		MarkersError: "mirror offline",
		DraftCount:   3,
		Cards: []report.Card{
			{
				ID: "c1", Title: "Title", Kind: "gap", Estimate: "m", Priority: "high",
				Column: "build", OpeningColumn: "plan", SubColumn: "doing", CreatedAt: "2026-12-02T00:00:00Z",
				Events: []report.Event{
					{Kind: "transition", At: "2026-12-03T00:00:00Z", From: "plan",
						FromSubColumn: "ready", To: "build", SubColumn: "doing"},
					{Kind: "answer", At: "2026-12-04T00:00:00Z", Column: "build", Pass: &passTrue, Note: "looks good"},
					{Kind: "answer", At: "2026-12-05T00:00:00Z", Column: "build", Pass: &passFalse},
					{Kind: "failed", At: "2026-12-06T00:00:00Z", Column: "plan"},
				},
				Runs: []report.Run{
					{
						Column: "build", Step: "action", Kind: "action", Attempt: 1,
						Outcome: "ok", Model: "p/m", StartedAt: "2026-12-03T01:00:00Z",
						EndedAt: "2026-12-03T01:01:00Z", Summary: "gate passed",
					},
					{
						Column: "build", Step: "action", Kind: "action", Attempt: 2,
						Outcome: "interrupted", Model: "p/m", StartedAt: "2026-12-04T01:00:00Z",
						EndedAt: "2026-12-04T01:01:00Z", Summary: "server stopped before the run reported",
					},
				},
			},
			{ID: "c2", Title: "Other", Priority: "normal", Column: "closed", CreatedAt: "2026-12-01T00:00:00Z"},
		},
	}}
	rec := getReportPath(t, reportTestServer(stub),
		"/report?project=acme/tools&board=build&from=2026-12-01T00:00:00Z&to=2026-12-25T00:00:00Z")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var got api.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.From != stub.rep.From || got.To != stub.rep.To || !reflect.DeepEqual(got.Columns, []string{"plan", "build"}) ||
		got.DraftCount != 3 {
		t.Errorf("report header = %+v", got)
	}
	if len(got.Markers) != 1 || got.Markers[0].Sha != "abc123" ||
		!got.Markers[0].At.Equal(time.Date(2026, 12, 2, 3, 4, 5, 0, time.UTC)) ||
		got.Markers[0].At.Location() != time.UTC || got.Markers[0].Subject != "Touch agents" ||
		!reflect.DeepEqual(got.Markers[0].Paths, []api.ReportMarkerPaths{".ai-harness", "AGENTS.md"}) {
		t.Errorf("markers = %+v", got.Markers)
	}
	if got.MarkersError != "mirror offline" {
		t.Errorf("markers_error = %q", got.MarkersError)
	}
	if len(got.Cards) != 2 {
		t.Fatalf("cards = %+v", got.Cards)
	}
	c1 := got.Cards[0]
	if c1.Id != "c1" || c1.Title != "Title" || c1.Kind != "gap" || c1.Estimate != "m" ||
		c1.Priority != "high" || c1.Column != "build" || c1.OpeningColumn != "plan" || c1.SubColumn == nil || *c1.SubColumn != "doing" ||
		c1.CreatedAt != "2026-12-02T00:00:00Z" {
		t.Errorf("c1 = %+v", c1)
	}
	if len(c1.Events) != 4 {
		t.Fatalf("c1 events = %+v", c1.Events)
	}
	if e := c1.Events[0]; e.Kind != api.ReportEventKindTransition || e.At != "2026-12-03T00:00:00Z" ||
		e.From != "plan" || e.FromSubColumn != "ready" || e.To != "build" || e.SubColumn != "doing" ||
		e.Column != "" || e.Pass != nil || e.Note != "" {
		t.Errorf("transition event = %+v", e)
	}
	if e := c1.Events[1]; e.Pass == nil || !*e.Pass || e.Column != "build" || e.Note != "looks good" {
		t.Errorf("pass event = %+v", e)
	}
	if e := c1.Events[2]; e.Pass == nil || *e.Pass || e.Note != "" {
		t.Errorf("fail event = %+v", e)
	}
	if e := c1.Events[3]; e.Kind != api.ReportEventKindFailed || e.Pass != nil || e.Column != "plan" || e.Note != "" {
		t.Errorf("failed event = %+v", e)
	}
	if len(c1.Runs) != 2 {
		t.Fatalf("c1 runs = %+v", c1.Runs)
	}
	wantRun := api.ReportRun{
		Column: "build", Step: "action", Kind: "action", Attempt: 1, Outcome: "ok",
		Model: "p/m", StartedAt: "2026-12-03T01:00:00Z", EndedAt: "2026-12-03T01:01:00Z",
		Summary: "gate passed",
	}
	if c1.Runs[0] != wantRun {
		t.Errorf("run = %+v, want %+v", c1.Runs[0], wantRun)
	}
	wantInterrupted := api.ReportRun{
		Column: "build", Step: "action", Kind: "action", Attempt: 2, Outcome: "interrupted",
		Model: "p/m", StartedAt: "2026-12-04T01:00:00Z", EndedAt: "2026-12-04T01:01:00Z",
		Summary: "server stopped before the run reported",
	}
	if c1.Runs[1] != wantInterrupted {
		t.Errorf("interrupted run = %+v, want %+v", c1.Runs[1], wantInterrupted)
	}
	c2 := got.Cards[1]
	if c2.SubColumn != nil || c2.Events == nil || len(c2.Events) != 0 || c2.Runs == nil || len(c2.Runs) != 0 {
		t.Errorf("c2 = %+v", c2)
	}
	body := rec.Body.String()
	for _, want := range []string{`"sub_column": null`, `"pass": true`, `"pass": false`, `"events": []`, `"runs": []`,
		`"opening_column": "plan"`, `"markers_error": "mirror offline"`, `"sha": "abc123"`,
		`"draft_count": 3`, `"note": "looks good"`, `"summary": "gate passed"`,
		`"summary": "server stopped before the run reported"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"pass": null`) {
		t.Errorf("body carries an absent pass field: %s", body)
	}
	if n := strings.Count(body, `"note":`); n != 1 {
		t.Errorf("body has %d note fields, want 1 (empty notes omitted): %s", n, body)
	}
	spec, err := os.ReadFile(filepath.Join("..", "..", "docs", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)ReportCard:.*?required: \[[^\]]*opening_column`).Match(spec) {
		t.Errorf("OpenAPI ReportCard does not require opening_column")
	}
	if !regexp.MustCompile(`(?s)Report:.*?required: \[[^\]]*draft_count`).Match(spec) {
		t.Errorf("OpenAPI Report does not require draft_count")
	}
	if !regexp.MustCompile(`(?s)ReportRun:.*?required: \[[^\]]*summary`).Match(spec) {
		t.Errorf("OpenAPI ReportRun does not require summary")
	}
	if !regexp.MustCompile(`(?s)ReportEvent:.*?note:`).Match(spec) {
		t.Errorf("OpenAPI ReportEvent does not declare note")
	}
	normalized := strings.Join(strings.Fields(string(spec)), " ")
	for _, phrase := range []string{
		"run summaries and answer notes are returned redacted",
		"card bodies, logs, transcripts and exit codes are never returned",
	} {
		if !strings.Contains(normalized, phrase) {
			t.Errorf("OpenAPI report description missing %q", phrase)
		}
	}
	if strings.Contains(normalized, "card bodies, run summaries") || strings.Contains(normalized, "without summary") {
		t.Errorf("OpenAPI carries a stale never-summaries claim")
	}
	for _, key := range []string{"body", "log", "transcript", "exit_code", "has_log"} {
		if strings.Contains(body, fmt.Sprintf("%q:", key)) {
			t.Errorf("body carries forbidden key %q: %s", key, body)
		}
	}
}

func TestReportMarkers_EmptyIsJSONArray(t *testing.T) {
	stub := &stubReporter{rep: report.Report{
		From: "2026-12-01T00:00:00Z", To: "2026-12-25T00:00:00Z",
		Columns: []string{}, Cards: []report.Card{},
	}}
	rec := getReportPath(t, reportTestServer(stub),
		"/report?project=acme/tools&board=build&from=2026-12-01T00:00:00Z&to=2026-12-25T00:00:00Z")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"markers": []`) {
		t.Errorf("body missing empty markers array: %s", body)
	}
	if strings.Contains(body, "markers_error") {
		t.Errorf("body carries markers_error on success: %s", body)
	}
}

func TestToReport_EmptySlicesAndPassPointer(t *testing.T) {
	empty := toReport(report.Report{})
	if empty.Columns == nil || len(empty.Columns) != 0 || empty.Cards == nil || len(empty.Cards) != 0 ||
		empty.Markers == nil || len(empty.Markers) != 0 || empty.MarkersError != "" || empty.DraftCount != 0 {
		t.Errorf("empty report = %+v", empty)
	}
	pass := false
	rep := report.Report{DraftCount: 2, Cards: []report.Card{{
		ID: "c1", SubColumn: "", Events: []report.Event{{Kind: "answer", Pass: &pass}},
	}}}
	got := toReport(rep)
	if got.DraftCount != 2 || got.Cards[0].OpeningColumn != "" || got.Cards[0].SubColumn != nil || got.Cards[0].Runs == nil || len(got.Cards[0].Runs) != 0 {
		t.Errorf("card = %+v", got.Cards[0])
	}
	if got.Cards[0].Events[0].Pass != &pass {
		t.Errorf("pass pointer not passed through: %p vs %p", got.Cards[0].Events[0].Pass, &pass)
	}
	if got.Cards[0].Events[0].Note != "" {
		t.Errorf("empty note = %q", got.Cards[0].Events[0].Note)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"note":`) {
		t.Errorf("empty note must be omitted on the wire: %s", raw)
	}
}

func TestReportHandler_ErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"invalid range", report.ErrInvalidRange, 400, "invalid_request"},
		{"unknown project", fmt.Errorf("%w: x", project.ErrUnknownProject), 404, "unknown_project"},
		{"unknown board", fmt.Errorf("%w: x", project.ErrUnknownBoard), 404, "unknown_board"},
		{"ambiguous board", fmt.Errorf("%w: x", project.ErrAmbiguousBoard), 409, "ambiguous_board"},
		{"invalid board", fmt.Errorf("%w: x", report.ErrInvalidBoard), 409, "invalid_board"},
		{"internal", errors.New("boom"), 500, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubReporter{err: tc.err}
			rec := getReportPath(t, reportTestServer(stub),
				"/report?project=acme/tools&board=build&from=2026-12-01T00:00:00Z&to=2026-12-25T00:00:00Z")
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tc.status, rec.Body.String())
			}
			var e api.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Code != tc.code {
				t.Errorf("body = %s", rec.Body.String())
			}
		})
	}
}
