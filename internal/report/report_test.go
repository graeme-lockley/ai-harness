package report

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

const reportProjectID = "6e492a7c-bb12-46a1-bf88-c96427f02a33"

const reportBoard = `id: build
version: 1
entry: plan
columns:
  - id: plan
    wip: unlimited
    action: { type: human }
  - id: build
    wip: unlimited
    action: { type: human }
`

type stubDefinitions struct {
	d   project.Definitions
	err error
}

func (s *stubDefinitions) Definitions(context.Context, string, string) (project.Definitions, error) {
	if s.err != nil {
		return project.Definitions{}, s.err
	}
	return s.d, nil
}

type stubMirror struct {
	dir     string
	err     error
	project string
	calls   int
}

func (s *stubMirror) Refresh(_ context.Context, project string) (string, error) {
	s.calls++
	s.project = project
	if s.err != nil {
		return "", s.err
	}
	return s.dir, nil
}

type stubMarkerGit struct {
	commits []gitclient.PathCommit
	err     error
	dir     string
	from    time.Time
	to      time.Time
	paths   []string
	calls   int
}

func (s *stubMarkerGit) CommitsTouching(_ context.Context, dir string, from, to time.Time, paths ...string) ([]gitclient.PathCommit, error) {
	s.calls++
	s.dir = dir
	s.from, s.to = from, to
	s.paths = append([]string{}, paths...)
	if s.err != nil {
		return nil, s.err
	}
	return s.commits, nil
}

type reportFixture struct {
	st        *store.Store
	svc       *Service
	defs      *stubDefinitions
	mirror    *stubMirror
	markerGit *stubMarkerGit
	logs      *bytes.Buffer
}

func newReportFixture(t *testing.T) *reportFixture {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.DB().Exec(`INSERT INTO projects (id, name, url, position, state, created_at)
		VALUES (?, 'acme/tools', 'https://github.com/acme/tools', 0, 'serving', 't')`, reportProjectID); err != nil {
		t.Fatal(err)
	}
	b, errs := board.ParseBoard("build", []byte(reportBoard))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	defs := &stubDefinitions{d: project.Definitions{
		Project: project.Project{ID: reportProjectID, Name: "acme/tools"},
		Board:   board.Loaded{Ref: board.BoardRef{ID: "build", Priority: 1}, Board: b},
	}}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	mirror := &stubMirror{dir: "repos/acme/tools"}
	markerGit := &stubMarkerGit{}
	return &reportFixture{
		st: st, svc: New(st, defs, mirror, markerGit, log), defs: defs,
		mirror: mirror, markerGit: markerGit, logs: logs,
	}
}

// records returns the captured log records with message msg.
func (f *reportFixture) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(f.logs.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad log record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func (f *reportFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.st.DB().Exec(query, args...); err != nil {
		t.Fatalf("exec %s: %v", query, err)
	}
}

func (f *reportFixture) addCard(t *testing.T, id, created, fields, column string, sub any) {
	t.Helper()
	f.exec(t, `INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
		fields, body, column_id, sub_column, rank, revision)
		VALUES (?, ?, 'build', 'story', ?, 'normal', 'human', ?, ?, 'SECRET BODY', ?, ?, 1, 1)`,
		id, reportProjectID, "Title "+id, created, fields, column, sub)
}

func (f *reportFixture) addEvent(t *testing.T, cardID, kind, at, detail string) {
	t.Helper()
	f.exec(t, `INSERT INTO card_events (card_id, seq, kind, at, detail) VALUES (?, 1, ?, ?, ?)`,
		cardID, kind, at, detail)
}

func (f *reportFixture) addRun(t *testing.T, id, cardID, column, step, kind string, attempt int,
	started, ended, outcome, model, summary string) {
	t.Helper()
	var endedArg, outcomeArg any
	if ended != "" {
		endedArg = ended
	}
	if outcome != "" {
		outcomeArg = outcome
	}
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at,
		ended_at, outcome, exit_code, summary, log, transcript, model)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 7, ?, 'SECRET LOG', 'SECRET TRANSCRIPT', ?)`,
		id, cardID, reportProjectID, column, step, kind, attempt, started, endedArg, outcomeArg, summary, model)
}

func boolPtr(v bool) *bool { return &v }

func TestReport_CardSelection(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

	f.addCard(t, "closed-before", "2026-12-01T00:00:00Z", `{"kind":"gap"}`, "plan", "ready")
	f.addEvent(t, "closed-before", "transition", "2026-12-05T00:00:00Z", `{"to":"closed"}`)
	f.addCard(t, "closed-at-from", "2026-12-01T00:00:01Z", `{}`, "closed", nil)
	f.addEvent(t, "closed-at-from", "transition", "2026-12-10T00:00:00Z", `{"from":"plan","to":"closed"}`)
	f.addCard(t, "not-closed", "2026-12-01T00:00:02Z", `{}`, "build", "ready")
	f.addEvent(t, "not-closed", "transition", "2026-12-02T00:00:00Z", `{"to":"closed"}`)
	f.addEvent(t, "not-closed", "transition", "2026-12-05T00:00:00Z", `{"to":"build"}`)
	f.addCard(t, "open-at-from", "2026-12-01T00:00:03Z", `{}`, "plan", "doing")
	f.addCard(t, "created-at-from", "2026-12-10T00:00:00Z", `{}`, "plan", "ready")
	f.addCard(t, "event-at-to", "2026-12-11T00:00:00Z", `{}`, "plan", "ready")
	f.addEvent(t, "event-at-to", "transition", "2026-12-12T00:00:00Z", `{"to":"closed"}`)
	f.addCard(t, "after-to", "2026-12-13T00:00:00Z", `{}`, "plan", "ready")
	f.addCard(t, "event-in-window", "2026-12-15T00:00:00Z", `{}`, "plan", "ready")
	f.addEvent(t, "event-in-window", "transition", "2026-12-10T00:00:00Z", `{"from":"plan","to":"build"}`)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "2026-12-10T00:00:00Z" || got.To != "2026-12-12T00:00:00Z" {
		t.Errorf("window = %q..%q", got.From, got.To)
	}
	var ids []string
	for _, c := range got.Cards {
		ids = append(ids, c.ID)
		if c.Events == nil || c.Runs == nil {
			t.Errorf("%s: Events or Runs is nil", c.ID)
		}
	}
	want := []string{"closed-at-from", "not-closed", "open-at-from", "created-at-from", "event-in-window"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("cards = %v, want %v", ids, want)
	}
	if len(got.Cards[1].Events) != 0 || len(got.Cards[2].Events) != 0 || len(got.Cards[3].Events) != 0 {
		t.Errorf("cards open at from should keep empty events: %+v", got.Cards)
	}
	if len(got.Cards[0].Events) != 1 || got.Cards[0].Events[0].To != "closed" {
		t.Errorf("closed-at-from events = %+v", got.Cards[0].Events)
	}
	if len(got.Cards[4].Events) != 1 {
		t.Errorf("event-in-window events = %+v", got.Cards[4].Events)
	}
}

func TestReport_Events(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	f.addCard(t, "ev", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")

	f.addEvent(t, "ev", "content", "2026-12-10T00:30:00Z", `{}`)
	f.addEvent(t, "ev", "transition", "2026-12-10T01:00:00Z",
		`{"from":"plan","from_sub_column":"doing","to":"build","sub_column":null,"extra":"drop"}`)
	f.addEvent(t, "ev", "rework", "2026-12-10T02:00:00Z", `{"column":"build","to":"plan","count":3}`)
	f.addEvent(t, "ev", "failed", "2026-12-10T03:00:00Z", `{"column":"plan","attempts":2}`)
	f.addEvent(t, "ev", "restart", "2026-12-10T04:00:00Z",
		`{"column":"build","from_sub_column":"done","to":"publish"}`)
	f.addEvent(t, "ev", "answer", "2026-12-10T05:00:00Z",
		`{"column":"review","step":"judge","outcome":"pass","note":"secret"}`)
	f.addEvent(t, "ev", "answer", "2026-12-10T06:00:00Z", `{"column":"review","outcome":"fail"}`)
	f.addEvent(t, "ev", "answer", "2026-12-10T07:00:00Z", `{"column":"review","outcome":"maybe"}`)
	f.addEvent(t, "ev", "failed", "2026-12-10T08:00:00Z", `not-json`)
	f.addEvent(t, "ev", "answer", "2026-12-10T09:00:00Z", `{"column":null,"outcome":5}`)
	f.addEvent(t, "ev", "answer", "2026-12-09T23:00:00Z", `{"outcome":"pass"}`)
	f.addEvent(t, "ev", "transition", "2026-12-12T00:00:00Z", `{"to":"closed"}`)
	f.addEvent(t, "ev", "failed", "bad-time", `{"column":"plan"}`)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cards) != 1 {
		t.Fatalf("cards = %+v", got.Cards)
	}
	want := []Event{
		{Kind: "transition", At: "2026-12-10T01:00:00Z", From: "plan", FromSubColumn: "doing", To: "build"},
		{Kind: "rework", At: "2026-12-10T02:00:00Z", Column: "build", To: "plan"},
		{Kind: "failed", At: "2026-12-10T03:00:00Z", Column: "plan"},
		{Kind: "restart", At: "2026-12-10T04:00:00Z", Column: "build", FromSubColumn: "done", To: "publish"},
		{Kind: "answer", At: "2026-12-10T05:00:00Z", Column: "review", Pass: boolPtr(true), Note: "secret"},
		{Kind: "answer", At: "2026-12-10T06:00:00Z", Column: "review", Pass: boolPtr(false)},
		{Kind: "answer", At: "2026-12-10T07:00:00Z", Column: "review"},
		{Kind: "failed", At: "2026-12-10T08:00:00Z"},
		{Kind: "answer", At: "2026-12-10T09:00:00Z"},
	}
	if !reflect.DeepEqual(got.Cards[0].Events, want) {
		t.Errorf("events = %+v\nwant %+v", got.Cards[0].Events, want)
	}
}

func TestReport_Runs(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	f.addCard(t, "card", "2026-12-01T00:00:00Z", `{}`, "build", "doing")

	f.addRun(t, "r-in1", "card", "build", "action", "action", 1,
		"2026-12-10T00:00:00Z", "", "", "p/m", "")
	f.addRun(t, "r-interrupted", "card", "build", "action", "action", 1,
		"2026-12-10T01:00:00Z", "2026-12-10T01:01:00Z", "interrupted", "p/m",
		"server stopped before the run reported")
	f.addRun(t, "r-in2", "card", "build", "unit", "gate", 2,
		"2026-12-11T05:00:00Z", "2026-12-11T05:01:00Z", "ok", "p/m2", "gate passed")
	f.addRun(t, "r-before", "card", "build", "action", "action", 1,
		"2026-12-09T23:59:59Z", "2026-12-10T00:00:00Z", "ok", "p/m", "before")
	f.addRun(t, "r-at-to", "card", "build", "action", "action", 1,
		"2026-12-12T00:00:00Z", "2026-12-12T00:01:00Z", "ok", "p/m", "at to")
	f.addRun(t, "r-bad-start", "card", "build", "action", "action", 1,
		"not-a-time", "2026-12-11T00:01:00Z", "ok", "p/m", "bad start")
	f.addRun(t, "r-bad-end", "card", "build", "action", "action", 1,
		"2026-12-11T06:00:00Z", "not-a-time", "ok", "p/m", "bad end")

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cards) != 1 {
		t.Fatalf("cards = %+v", got.Cards)
	}
	text := fmt.Sprintf("%+v", got)
	for _, secret := range []string{"SECRET BODY", "SECRET LOG", "SECRET TRANSCRIPT"} {
		if strings.Contains(text, secret) {
			t.Errorf("report leaks %s: %s", secret, text)
		}
	}
	want := []Run{
		{Column: "build", Step: "action", Kind: "action", Attempt: 1, Outcome: "", Model: "p/m",
			StartedAt: "2026-12-10T00:00:00Z", EndedAt: ""},
		{Column: "build", Step: "action", Kind: "action", Attempt: 1, Outcome: "interrupted", Model: "p/m",
			StartedAt: "2026-12-10T01:00:00Z", EndedAt: "2026-12-10T01:01:00Z",
			Summary: "server stopped before the run reported"},
		{Column: "build", Step: "unit", Kind: "gate", Attempt: 2, Outcome: "ok", Model: "p/m2",
			StartedAt: "2026-12-11T05:00:00Z", EndedAt: "2026-12-11T05:01:00Z", Summary: "gate passed"},
	}
	if !reflect.DeepEqual(got.Cards[0].Runs, want) {
		t.Errorf("runs = %+v\nwant %+v", got.Cards[0].Runs, want)
	}
	if text := fmt.Sprintf("%+v", got.Cards[0].Runs); strings.Contains(text, "SECRET") {
		t.Errorf("runs carry private fields: %s", text)
	}
	if got.Cards[0].Events == nil || len(got.Cards[0].Events) != 0 {
		t.Errorf("events = %#v, want non-nil empty", got.Cards[0].Events)
	}
}

func TestReport_RedactsSummaryAndNote(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	f.addCard(t, "card", "2026-12-01T00:00:00Z", `{}`, "build", "doing")
	f.addRun(t, "r1", "card", "build", "action", "action", 1,
		"2026-12-10T00:00:00Z", "2026-12-10T00:01:00Z", "stuck", "p/m",
		"stuck at https://bob:s3cret@github.com/acme/tools\nssh user@host:22")
	f.addEvent(t, "card", "answer", "2026-12-10T02:00:00Z",
		`{"column":"review","outcome":"fail","note":"push https://tok:ghp_abc@github.com/acme/x\nask user@host:22"}`)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cards) != 1 || len(got.Cards[0].Runs) != 1 || len(got.Cards[0].Events) != 1 {
		t.Fatalf("report = %+v", got)
	}
	if want := "stuck at https://github.com/acme/tools\nssh host:22"; got.Cards[0].Runs[0].Summary != want {
		t.Errorf("summary = %q, want %q", got.Cards[0].Runs[0].Summary, want)
	}
	if want := "push https://github.com/acme/x\nask host:22"; got.Cards[0].Events[0].Note != want {
		t.Errorf("note = %q, want %q", got.Cards[0].Events[0].Note, want)
	}
	text := fmt.Sprintf("%+v", got)
	for _, credential := range []string{"s3cret", "bob", "ghp_abc", "tok", "user@host"} {
		if strings.Contains(text, credential) {
			t.Errorf("report leaks credential %q: %s", credential, text)
		}
	}
}

func TestReport_DraftCount(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

	f.addCard(t, "before", "2026-12-01T00:00:00Z", `{}`, "draft", nil)
	f.addCard(t, "inside", "2026-12-11T00:00:00Z", `{}`, "draft", nil)
	f.addCard(t, "at-to", "2026-12-12T00:00:00Z", `{}`, "draft", nil)
	f.addCard(t, "after", "2026-12-13T00:00:00Z", `{}`, "draft", nil)
	f.addCard(t, "submitted", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	f.addCard(t, "transitioned", "2026-12-01T00:00:00Z", `{}`, "draft", nil)
	f.addEvent(t, "transitioned", "transition", "2026-12-05T00:00:00Z", `{"to":"plan"}`)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if got.DraftCount != 2 {
		t.Errorf("draft_count = %d, want 2 (before and inside)", got.DraftCount)
	}
	for _, c := range got.Cards {
		if c.ID == "inside" {
			t.Error("a draft created inside the window with no events must not be added to cards")
		}
		if c.ID == "at-to" || c.ID == "after" {
			t.Errorf("a draft created at or after to must not be in cards: %s", c.ID)
		}
	}
}

func TestReport_FieldDecoding(t *testing.T) {
	f := newReportFixture(t)
	zone := time.FixedZone("UTC+2", 2*3600)
	from := time.Date(2026, 12, 10, 2, 0, 0, 0, zone)
	to := time.Date(2026, 12, 12, 2, 0, 0, 0, zone)

	f.addCard(t, "c1", "2026-12-01T00:00:00Z", `{"kind":"gap","estimate":"m","unknown":"x"}`, "removed", "done")
	f.addCard(t, "c2", "2026-12-01T00:00:01Z", `{"kind":7,"estimate":null}`, "build", "ready")
	f.addCard(t, "c3", "2026-12-01T00:00:02Z", `not-json`, "plan", "doing")
	f.addCard(t, "c4", "2026-12-01T00:00:03Z", `{}`, "draft", nil)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "2026-12-10T00:00:00Z" || got.To != "2026-12-12T00:00:00Z" {
		t.Errorf("window = %q..%q, want UTC", got.From, got.To)
	}
	if !reflect.DeepEqual(got.Columns, []string{"plan", "build"}) {
		t.Errorf("columns = %v", got.Columns)
	}
	if len(got.Cards) != 4 {
		t.Fatalf("cards = %+v", got.Cards)
	}
	if c := got.Cards[0]; c.Kind != "gap" || c.Estimate != "m" || c.Priority != "normal" ||
		c.Column != "removed" || c.OpeningColumn != "removed" || c.SubColumn != "done" || c.CreatedAt != "2026-12-01T00:00:00Z" ||
		c.Title != "Title c1" || c.Events == nil || c.Runs == nil {
		t.Errorf("c1 = %+v", c)
	}
	if c := got.Cards[1]; c.Kind != "" || c.Estimate != "" {
		t.Errorf("c2 kind/estimate = %q/%q, want empty", c.Kind, c.Estimate)
	}
	if c := got.Cards[2]; c.Kind != "" || c.Estimate != "" {
		t.Errorf("c3 kind/estimate = %q/%q, want empty", c.Kind, c.Estimate)
	}
	if c := got.Cards[3]; c.Kind != "" || c.Estimate != "" || c.SubColumn != "" {
		t.Errorf("c4 = %+v", c)
	}
	if got.DraftCount != 1 {
		t.Errorf("draft_count = %d, want 1", got.DraftCount)
	}

	empty := newReportFixture(t)
	if got, err := empty.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to}); err != nil {
		t.Fatal(err)
	} else if got.Cards == nil || len(got.Cards) != 0 || got.Columns == nil || len(got.Columns) != 2 ||
		got.Markers == nil || len(got.Markers) != 0 || got.MarkersError != "" || got.DraftCount != 0 {
		t.Errorf("empty board = %+v", got)
	}
}

func TestReport_InvalidRange(t *testing.T) {
	f := newReportFixture(t)
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for name, req := range map[string]Request{
		"equal":    {Project: "acme/tools", Board: "build", From: at, To: at},
		"inverted": {Project: "acme/tools", Board: "build", From: at.Add(time.Hour), To: at},
	} {
		if _, err := f.svc.Report(context.Background(), req); !errors.Is(err, ErrInvalidRange) {
			t.Errorf("%s: err = %v, want ErrInvalidRange", name, err)
		}
	}
}

func TestReport_UnknownProjectOrBoard(t *testing.T) {
	f := newReportFixture(t)
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		err  error
	}{
		{"unknown project", fmt.Errorf("%w: acme/nope is not registered", project.ErrUnknownProject)},
		{"unknown board", fmt.Errorf("%w: no served project has board %q", project.ErrUnknownBoard, "nope")},
		{"ambiguous board", fmt.Errorf("%w: board build is served by acme/a, acme/b", project.ErrAmbiguousBoard)},
		{"other", errors.New("boom")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f.defs.err = tc.err
			_, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: at, To: at.Add(time.Hour)})
			if err == nil || !errors.Is(err, tc.err) {
				t.Errorf("err = %v, want %v", err, tc.err)
			}
		})
	}
}

func TestReport_InvalidBoard(t *testing.T) {
	f := newReportFixture(t)
	f.defs.d.Board.Errors = []string{"broken"}
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	_, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: at, To: at.Add(time.Hour)})
	if !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("err = %v, want ErrInvalidBoard", err)
	}
}

func replaceQuery(t *testing.T, target *func(context.Context, *sql.DB, string, string) (*sql.Rows, error),
	replacement func(context.Context, *sql.DB, string, string) (*sql.Rows, error)) {
	t.Helper()
	old := *target
	*target = replacement
	t.Cleanup(func() { *target = old })
}

func TestReport_QueryErrors(t *testing.T) {
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	req := Request{Project: "acme/tools", Board: "build", From: at, To: at.Add(24 * time.Hour)}

	for _, tc := range []struct {
		name   string
		target *func(context.Context, *sql.DB, string, string) (*sql.Rows, error)
		err    string
	}{
		{"cards query", &queryCards, "cards query failed"},
		{"events query", &queryEvents, "events query failed"},
		{"runs query", &queryRuns, "runs query failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReportFixture(t)
			replaceQuery(t, tc.target, func(context.Context, *sql.DB, string, string) (*sql.Rows, error) {
				return nil, errors.New(tc.err)
			})
			if _, err := f.svc.Report(context.Background(), req); err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		target *func(context.Context, *sql.DB, string, string) (*sql.Rows, error)
		query  string
	}{
		{"cards scan", &queryCards, `SELECT NULL, NULL, NULL, NULL, NULL, NULL, NULL`},
		{"events scan", &queryEvents, `SELECT NULL, NULL, NULL, NULL`},
		{"runs scan", &queryRuns, `SELECT NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReportFixture(t)
			replaceQuery(t, tc.target, func(ctx context.Context, db *sql.DB, _, _ string) (*sql.Rows, error) {
				return db.QueryContext(ctx, tc.query)
			})
			if _, err := f.svc.Report(context.Background(), req); err == nil {
				t.Error("scan error must fail the report")
			}
		})
	}

	t.Run("malformed rows are skipped defensively", func(t *testing.T) {
		f := newReportFixture(t)
		f.addCard(t, "bad-created", "not-a-time", `{}`, "plan", "ready")
		f.addCard(t, "good", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
		f.addEvent(t, "good", "transition", "2026-12-10T05:00:00Z", `{"from":"plan","to":"build"}`)
		f.addEvent(t, "good", "failed", "not-a-time", `{}`)
		f.addRun(t, "bad-run", "good", "plan", "action", "action", 1, "not-a-time", "", "", "", "")

		got, err := f.svc.Report(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Cards) != 1 || got.Cards[0].ID != "good" {
			t.Fatalf("cards = %+v", got.Cards)
		}
		if len(got.Cards[0].Events) != 1 || got.Cards[0].Events[0].Kind != "transition" {
			t.Errorf("events = %+v", got.Cards[0].Events)
		}
		if len(got.Cards[0].Runs) != 0 {
			t.Errorf("runs = %+v", got.Cards[0].Runs)
		}
	})
}

func TestReport_OpeningColumnAtFrom(t *testing.T) {
	f := newReportFixture(t)
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

	// Stored current column is closed after a transition past to; opening is the source.
	f.addCard(t, "moved-after-to", "2026-12-01T00:00:00Z", `{}`, "closed", nil)
	f.addEvent(t, "moved-after-to", "transition", "2026-12-13T00:00:00Z", `{"from":"build","to":"closed"}`)
	// Transition exactly at from stays in events and its source is the opening column.
	f.addCard(t, "at-from", "2026-12-01T00:00:00Z", `{}`, "build", "doing")
	f.addEvent(t, "at-from", "transition", "2026-12-10T00:00:00Z", `{"from":"plan","to":"build"}`)
	// Rework reverses to its source column; later moves reverse further back.
	f.addCard(t, "reworked", "2026-12-01T00:00:00Z", `{}`, "closed", nil)
	f.addEvent(t, "reworked", "transition", "2026-12-11T00:00:00Z", `{"from":"review","to":"closed"}`)
	f.addEvent(t, "reworked", "rework", "2026-12-11T06:00:00Z", `{"column":"build","to":"plan"}`)
	f.addCard(t, "rework-only", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	f.addEvent(t, "rework-only", "rework", "2026-12-11T06:00:00Z", `{"column":"review","to":"plan"}`)
	// A transition without a source and non-moving events do not change the opening column.
	f.addCard(t, "no-events", "2026-12-01T00:00:00Z", `{}`, "plan", "ready")
	f.addCard(t, "ignored", "2026-12-01T00:00:00Z", `{}`, "build", "doing")
	f.addEvent(t, "ignored", "transition", "2026-12-11T00:00:00Z", `{"to":"build"}`)
	f.addEvent(t, "ignored", "failed", "2026-12-11T01:00:00Z", `{"column":"plan"}`)

	got, err := f.svc.Report(context.Background(), Request{Project: "acme/tools", Board: "build", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	openings := map[string]string{}
	for _, c := range got.Cards {
		openings[c.ID] = c.OpeningColumn
	}
	want := map[string]string{
		"moved-after-to": "build",
		"at-from":        "plan",
		"reworked":       "review",
		"rework-only":    "review",
		"no-events":      "plan",
		"ignored":        "build",
	}
	if !reflect.DeepEqual(openings, want) {
		t.Errorf("opening columns = %v, want %v", openings, want)
	}
	for _, c := range got.Cards {
		if c.ID == "at-from" && (len(c.Events) != 1 || c.Events[0].From != "plan") {
			t.Errorf("at-from events = %+v", c.Events)
		}
	}
}
