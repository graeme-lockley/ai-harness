package report

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
)

func TestReportMarkers_MapsAreasAndKeepsCards(t *testing.T) {
	f := newReportFixture(t)
	f.addCard(t, "c1", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	at1 := from.Add(time.Hour)
	at2 := from.Add(2 * time.Hour)
	f.markerGit.commits = []gitclient.PathCommit{
		{SHA: "bbbb", At: at1, Subject: "board and agents", Paths: []string{
			"AGENTS.md", ".pi/skills", ".pi/skills/demo/SKILL.md",
			".ai-harness", ".ai-harness/board.yaml", "sub/AGENTS.md", "docs/x",
		}},
		{SHA: "aaaa", At: at2, Subject: "skills only", Paths: []string{".pi/skills/demo/SKILL.md", "docs/y"}},
	}

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	want := []Marker{
		{SHA: "bbbb", At: at1, Subject: "board and agents", Paths: []string{".ai-harness", ".pi/skills", "AGENTS.md"}},
		{SHA: "aaaa", At: at2, Subject: "skills only", Paths: []string{".pi/skills"}},
	}
	if !reflect.DeepEqual(got.Markers, want) {
		t.Errorf("markers = %+v, want %+v", got.Markers, want)
	}
	if got.MarkersError != "" {
		t.Errorf("markers_error = %q, want empty", got.MarkersError)
	}
	if len(got.Cards) != 1 || got.Cards[0].ID != "c1" {
		t.Errorf("cards = %+v, want c1", got.Cards)
	}
	if f.mirror.calls != 1 || f.mirror.project != "acme/tools" {
		t.Errorf("mirror = %+v, want one refresh of acme/tools", f.mirror)
	}
	if f.markerGit.calls != 1 || f.markerGit.dir != "repos/acme/tools" ||
		!f.markerGit.from.Equal(from) || !f.markerGit.to.Equal(to) {
		t.Errorf("marker git = %+v", f.markerGit)
	}
	wantPaths := []string{":(top).ai-harness", ":(top).pi/skills", ":(top)AGENTS.md"}
	if !reflect.DeepEqual(f.markerGit.paths, wantPaths) {
		t.Errorf("pathspecs = %v, want %v", f.markerGit.paths, wantPaths)
	}
}

func TestReportMarkers_DropsOtherPaths(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	f.markerGit.commits = []gitclient.PathCommit{
		{SHA: "drop", At: from, Subject: "docs", Paths: []string{"docs/x", "sub/AGENTS.md"}},
		{SHA: "keep", At: from.Add(time.Hour), Subject: "agents", Paths: []string{"AGENTS.md"}},
	}

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	want := []Marker{{SHA: "keep", At: from.Add(time.Hour), Subject: "agents", Paths: []string{"AGENTS.md"}}}
	if !reflect.DeepEqual(got.Markers, want) {
		t.Errorf("markers = %+v, want %+v", got.Markers, want)
	}
	if got.Markers == nil || got.MarkersError != "" {
		t.Errorf("report = %+v, want non-nil markers and no error", got)
	}
}

func TestReportMarkers_PullFailureReturnsCardsAndRedactedError(t *testing.T) {
	f := newReportFixture(t)
	f.addCard(t, "c1", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	f.mirror.err = errors.New("pull failed: https://x-token:ghp_secret@github.com/acme/tools: offline")

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatalf("Report() = %v, want degraded success", err)
	}
	if len(got.Cards) != 1 || got.Cards[0].ID != "c1" {
		t.Errorf("cards = %+v, want c1 still served", got.Cards)
	}
	if got.Markers == nil || len(got.Markers) != 0 {
		t.Errorf("markers = %#v, want non-nil empty", got.Markers)
	}
	wantErr := "pull failed: https://github.com/acme/tools: offline"
	if got.MarkersError != wantErr {
		t.Errorf("markers_error = %q, want %q", got.MarkersError, wantErr)
	}
	if f.markerGit.calls != 0 {
		t.Errorf("marker git calls = %d, want 0 after refresh failure", f.markerGit.calls)
	}
	assertMarkerWarn(t, f, wantErr)
}

func TestReportMarkers_GitFailureReturnsCardsAndRedactedError(t *testing.T) {
	f := newReportFixture(t)
	f.addCard(t, "c1", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	f.markerGit.err = errors.New("git log failed: https://x-token:ghp_secret@github.com/acme/tools: offline")

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatalf("Report() = %v, want degraded success", err)
	}
	if len(got.Cards) != 1 || got.Cards[0].ID != "c1" {
		t.Errorf("cards = %+v, want c1 still served", got.Cards)
	}
	if got.Markers == nil || len(got.Markers) != 0 {
		t.Errorf("markers = %#v, want non-nil empty", got.Markers)
	}
	wantErr := "git log failed: https://github.com/acme/tools: offline"
	if got.MarkersError != wantErr {
		t.Errorf("markers_error = %q, want %q", got.MarkersError, wantErr)
	}
	if f.markerGit.calls != 1 {
		t.Errorf("marker git calls = %d, want 1", f.markerGit.calls)
	}
	assertMarkerWarn(t, f, wantErr)
}

func assertMarkerWarn(t *testing.T, f *reportFixture, wantErr string) {
	t.Helper()
	if strings.Contains(f.logs.String(), "ghp_secret") || strings.Contains(f.logs.String(), "x-token") {
		t.Errorf("logs leak credentials: %s", f.logs.String())
	}
	recs := f.records(t, "report markers unavailable")
	if len(recs) != 1 {
		t.Fatalf("WARN records = %d, want 1: %s", len(recs), f.logs.String())
	}
	rec := recs[0]
	if rec["level"] != "WARN" || rec["project"] != "acme/tools" || rec["err"] != wantErr {
		t.Errorf("WARN record = %v, want level WARN, project acme/tools, err %q", rec, wantErr)
	}
}
