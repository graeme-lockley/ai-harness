package cards

import (
	"bytes"
	"context"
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
	"github.com/graeme-lockley/ai-harness/internal/cardfile"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

const (
	projectID = "6e492a7c-bb12-46a1-bf88-c96427f02a33"
	seedID    = "74b3edb2-0c70-4ef6-9dfa-c14573065038"
)

// defaultTitleContent is a minimal titled card file for tests that do not care about content.
const defaultTitleContent = "---\ntitle: Card\n---\n## Scope\n\n"

// withTitle adds a title to frontmatter that lacks one, so existing fixtures keep testing what
// they were written to test.
func withTitle(content string) string {
	if strings.HasPrefix(content, "---\n") {
		if idx := strings.Index(content[4:], "\n---"); idx >= 0 {
			front := content[4 : 4+idx]
			if !strings.Contains(front, "title:") {
				return "---\ntitle: Card\n" + content[4:]
			}
			return content
		}
	}
	return defaultTitleContent + content
}

const buildBoard = "id: build\nversion: 1\nentry: intake\ncolumns:\n  - id: intake\n    wip: unlimited\n    action: { type: human }\n"

const storyTemplate = "---\nid: story\nversion: 1\nfields:\n  - { name: estimate, type: enum, values: [s, m, l] }\nsections:\n  - { heading: Scope }\n---\n## Scope\n\n"

// stubDefs serves one project with the build board, or returns err.
type stubDefs struct {
	d            project.Definitions
	err          error
	lookups      int
	failLookupAt int
}

func (s *stubDefs) Definitions(_ context.Context, projectName, boardID string) (project.Definitions, error) {
	if s.err != nil {
		return project.Definitions{}, s.err
	}
	if boardID != s.d.Board.Ref.ID {
		return project.Definitions{}, fmt.Errorf("%w: %s", project.ErrUnknownBoard, boardID)
	}
	return s.d, nil
}

func (s *stubDefs) Lookup(_ context.Context, projectID, boardID string) (project.Definitions, error) {
	s.lookups++
	if s.failLookupAt > 0 && s.lookups >= s.failLookupAt {
		return project.Definitions{}, errors.New("lookup failed")
	}
	if s.err != nil || boardID != s.d.Board.Ref.ID {
		return project.Definitions{}, fmt.Errorf("%w: %s", project.ErrUnknownBoard, boardID)
	}
	return s.d, nil
}

type fixture struct {
	svc  *Service
	st   *store.Store
	defs *stubDefs
	logs *bytes.Buffer
	ids  []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "harness.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.DB().Exec(`INSERT INTO projects (id, name, url, position, state, created_at)
		VALUES (?, 'acme/tools', 'https://github.com/acme/tools', 0, 'serving', 't')`, projectID); err != nil {
		t.Fatal(err)
	}
	b, errs := board.ParseBoard("build", []byte(buildBoard))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	tp, terrs := template.Parse("story", []byte(storyTemplate))
	if len(terrs) != 0 {
		t.Fatal(terrs)
	}
	defs := &stubDefs{d: project.Definitions{
		Project:   project.Project{ID: projectID, Name: "acme/tools"},
		Board:     board.Loaded{Ref: board.BoardRef{ID: "build", Priority: 1}, Board: b},
		Templates: map[string]template.Loaded{"story": {Template: tp}},
	}}
	f := &fixture{st: st, defs: defs, logs: &bytes.Buffer{}}
	f.svc = New(st, defs, slog.New(slog.NewJSONHandler(f.logs, nil)))
	n := 0
	f.svc.newID = func() string {
		n++
		id := fmt.Sprintf("0000000%d-0000-4000-8000-000000000000", n)
		f.ids = append(f.ids, id)
		return id
	}
	f.svc.now = func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) }
	return f
}

func (f *fixture) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(f.logs.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("bad record %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

func (f *fixture) events(t *testing.T, id string) []string {
	t.Helper()
	rows, err := f.st.DB().Query(`SELECT kind, seq, detail FROM card_events WHERE card_id = ? ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, detail string
		var seq int64
		if err := rows.Scan(&kind, &seq, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s@%d %s", kind, seq, detail))
	}
	return out
}

func TestNew_DraftFromContent(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	content := "---\ntitle: Secret plan\n---\n\nOnly the supplied body.\n"
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	want := cardfile.Header{ID: f.ids[0], Title: "Secret plan", Board: "build", Template: "story", Priority: "normal", CreatedBy: "human", CreatedAt: "2026-12-20T09:00:00Z"}
	if c.Header != want || c.Body != "\nOnly the supplied body.\n" || c.Position != (Position{Column: Draft}) || c.Revision != 1 || c.ProjectName != "acme/tools" {
		t.Errorf("card = %+v", c)
	}
	if !strings.Contains(c.File, "id: "+f.ids[0]) || !strings.Contains(c.File, "title: Secret plan\n") ||
		!strings.HasSuffix(c.File, "---\n\nOnly the supplied body.\n") || strings.Contains(c.File, "## Scope") {
		t.Errorf("file = %q", c.File)
	}
	if got := f.events(t, c.ID); !reflect.DeepEqual(got, []string{`created@1 {"column":"draft"}`}) {
		t.Errorf("events = %v", got)
	}
	recs := f.records(t, "card created")
	if len(recs) != 1 || recs[0]["project"] != "acme/tools" || recs[0]["board"] != "build" || recs[0]["card"] != c.ID ||
		recs[0]["template"] != "story" || recs[0]["column"] != "draft" || recs[0]["level"] != "INFO" {
		t.Errorf("card created = %v", recs)
	}
	if strings.Contains(f.logs.String(), "Secret plan") || strings.Contains(f.logs.String(), "Only the supplied body") {
		t.Error("card content must not be logged")
	}
}

func TestNew_RefusesMissingTitle(t *testing.T) {
	ctx := context.Background()
	cases := []struct{ name, content string }{
		{"empty content", ""},
		{"no frontmatter", "body only\n"},
		{"absent title", "---\nestimate: m\n---\nbody\n"},
		{"empty title", "---\ntitle: \"\"\n---\nbody\n"},
		{"whitespace title", "---\ntitle: \"  \t\"\n---\nbody\n"},
		{"null title", "---\ntitle: null\n---\nbody\n"},
		{"tilde null title", "---\ntitle: ~\n---\nbody\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			seqBefore, err := f.svc.Seq(ctx)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: tc.content})
			if !errors.Is(err, ErrMissingTitle) || !strings.Contains(err.Error(), "title is required") {
				t.Fatalf("New = %v, want ErrMissingTitle", err)
			}
			if n := f.count(t, `SELECT COUNT(*) FROM cards`); n != 0 {
				t.Errorf("cards after refusal = %d", n)
			}
			if n := f.count(t, `SELECT COUNT(*) FROM card_events`); n != 0 {
				t.Errorf("events after refusal = %d", n)
			}
			if seqAfter, err := f.svc.Seq(ctx); err != nil || seqAfter != seqBefore {
				t.Errorf("seq after refusal = %d, %v; want %d", seqAfter, err, seqBefore)
			}
			if f.logs.Len() != 0 {
				t.Errorf("refusal logged: %s", f.logs.String())
			}
		})
	}
}

func TestNew_ContentKeptAsWritten(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	content := "---\nid: " + strings.ToUpper(seedID) + "\ntitle: Secret plan\nboard: other\npriority: high\nestimate: xl\nundeclared: [1, 2]\nfacts: { sha: abc }\n---\n\nNo sections at all.\n"
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "nosuch", Content: withTitle(content)})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != seedID || c.Title != "Secret plan" || c.Priority != "high" || c.Board != "build" || c.Template != "nosuch" {
		t.Errorf("header = %+v", c.Header)
	}
	if !reflect.DeepEqual(c.Fields, map[string]any{"estimate": "xl", "undeclared": []any{1, 2}}) {
		t.Errorf("fields = %#v", c.Fields)
	}
	if len(c.Facts) != 0 || c.Body != "\nNo sections at all.\n" {
		t.Errorf("facts %v body %q", c.Facts, c.Body)
	}
	if len(c.Notes) != 2 || !strings.Contains(c.Notes[0], "`board`") || !strings.Contains(c.Notes[1], "`facts`") {
		t.Errorf("notes = %q", c.Notes)
	}
	if strings.Contains(f.logs.String(), "Secret plan") {
		t.Error("title must not be logged")
	}

	got, err := f.svc.Get(ctx, seedID[:8])
	if err != nil {
		t.Fatal(err)
	}
	if got.Fields["undeclared"] == nil || got.Title != "Secret plan" || got.File == "" {
		t.Errorf("Get = %+v", got)
	}
}

func TestNew_IDs(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	content := "---\nid: " + seedID + "\n---\nbody\n"
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(content)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(content)}); !errors.Is(err, ErrCardExists) {
		t.Fatalf("repeat = %v, want ErrCardExists", err)
	}
	if got := f.events(t, seedID); len(got) != 1 {
		t.Errorf("events after refused repeat = %v", got)
	}

	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle("---\nid: card-7\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != f.ids[len(f.ids)-1] || len(c.Notes) != 1 || !strings.Contains(c.Notes[0], "`id` is set by the harness") {
		t.Errorf("non-GUID id: %s %q", c.ID, c.Notes)
	}
}

func TestNew_Submit(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if a.Position != (Position{Column: "intake", SubColumn: Ready}) {
		t.Errorf("position = %+v", a.Position)
	}
	if got := f.events(t, a.ID); len(got) != 2 || got[1] != `transition@1 {"from":"draft","sub_column":"ready","to":"intake"}` {
		t.Errorf("events = %v", got)
	}
	pos, err := f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	if seq, err := f.svc.Seq(ctx); err != nil || seq != 2 {
		t.Errorf("seq = %d %v", seq, err)
	}
	want := []Ref{{ID: a.ID, Title: "Card", Priority: "normal", Facts: map[string]any{}, Children: []Family{}}, {ID: b.ID, Title: "Card", Priority: "normal", Facts: map[string]any{}, Children: []Family{}}}
	if !reflect.DeepEqual(pos[Position{"intake", Ready}], want) {
		t.Errorf("positions = %v", pos)
	}
	if recs := f.records(t, "card submitted"); len(recs) != 2 || recs[0]["column"] != "intake" {
		t.Errorf("card submitted = %v", recs)
	}
}

func TestNew_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.svc.New(ctx, NewRequest{Board: "ideas", Template: "story", Content: withTitle(defaultTitleContent)}); !errors.Is(err, project.ErrUnknownBoard) {
		t.Errorf("unknown board: %v", err)
	}
	var se *cardfile.SyntaxError
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle("---\na: [\n---\n")}); !errors.As(err, &se) {
		t.Errorf("bad yaml: %v", err)
	}

	f.defs.d.Board.Errors = []string{"broken"}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)}); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("invalid board submit: %v", err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err != nil {
		t.Errorf("a draft on an invalid board is still created: %v", err)
	}
	f.defs.d.Board.Errors = nil

	if _, err := f.st.DB().Exec(`CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event insert failure: %v", err)
	}
	if _, err := f.st.DB().Exec(`DROP TRIGGER no_events; CREATE TRIGGER no_cards BEFORE INSERT ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("card insert failure: %v", err)
	}
}

func TestSubmit(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	got, err := f.svc.Submit(ctx, c.ID[:8])
	if err != nil {
		t.Fatal(err)
	}
	if got.Position != (Position{"intake", Ready}) {
		t.Errorf("position = %+v", got.Position)
	}
	if ev := f.events(t, c.ID); len(ev) != 2 || !strings.HasPrefix(ev[1], "transition@2 ") {
		t.Errorf("events = %v", ev)
	}
	if recs := f.records(t, "card submitted"); len(recs) != 1 || recs[0]["card"] != c.ID {
		t.Errorf("card submitted = %v", recs)
	}
	if _, err := f.svc.Submit(ctx, c.ID); !errors.Is(err, ErrNotDraft) {
		t.Errorf("second submit: %v", err)
	}
}

func TestSubmit_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.svc.Submit(ctx, "abc"); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("not found: %v", err)
	}
	c, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})

	f.defs.d.Board.Errors = []string{"broken"}
	if _, err := f.svc.Submit(ctx, c.ID); !errors.Is(err, ErrInvalidBoard) {
		t.Errorf("invalid board: %v", err)
	}
	f.defs.d.Board.Errors = nil

	f.defs.err = errors.New("gone")
	if _, err := f.svc.Submit(ctx, c.ID); !errors.Is(err, project.ErrUnknownBoard) {
		t.Errorf("board no longer served: %v", err)
	}
	f.defs.err = nil

	if _, err := f.st.DB().Exec(`CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event failure: %v", err)
	}
	if _, err := f.st.DB().Exec(`DROP TRIGGER no_events; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
	if _, err := f.st.DB().Exec(`DROP TRIGGER no_update`); err != nil {
		t.Fatal(err)
	}

	// The card leaves draft between the read and the write.
	if _, err := f.st.DB().Exec(`CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, c.ID); !errors.Is(err, ErrNotDraft) {
		t.Errorf("raced submit: %v", err)
	}
}

func TestNewAndEdit_KeepDeclaredTextFieldsAsWritten(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	tp, errs := template.Parse("story", []byte(`---
id: story
version: 1
fields:
  - { name: doc, type: url }
  - { name: code, type: string }
  - { name: kind, type: enum, values: [a, b] }
  - { name: depends_on, type: list }
  - { name: flag, type: bool }
sections:
  - { heading: Scope }
---
`))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	dep, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story",
		Content: withTitle("---\nid: 18360400-9e88-4000-8000-000000000000\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}

	content := "---\ndepends_on: [18360400]\ndoc: 12345e67\ncode: 00123456\nkind: 0x1f\nflag: 18360400\n---\nbody\n"
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(content)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"depends_on": []any{"18360400"},
		"doc":        "12345e67",
		"code":       "00123456",
		"kind":       "0x1f",
		"flag":       18360400,
	}
	if !reflect.DeepEqual(c.Fields, want) {
		t.Errorf("new fields = %#v", c.Fields)
	}
	if !strings.Contains(c.File, `"18360400"`) || !strings.Contains(c.File, `"00123456"`) {
		t.Errorf("file = %q", c.File)
	}
	if !reflect.DeepEqual(c.WaitingOn, []string{dep.ID}) || c.WaitingReason != "waiting on "+dep.ID {
		t.Errorf("waiting on = %v reason %q, want [%s]", c.WaitingOn, c.WaitingReason, dep.ID)
	}

	// The rendered file re-parses to the same text.
	parsed, _, err := cardfile.Parse([]byte(c.File))
	if err != nil {
		t.Fatal(err)
	}
	again := parsed.FieldsAs(tp.TextFields())
	for k, v := range want {
		if !reflect.DeepEqual(again[k], v) {
			t.Errorf("re-parsed %s = %#v, want %#v", k, again[k], v)
		}
	}
	edited, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "---\ndepends_on: [18360400]\ncode: 12345678901234567890\n---\nnew\n"})
	if err != nil {
		t.Fatal(err)
	}
	wantEdit := map[string]any{"depends_on": []any{"18360400"}, "code": "12345678901234567890"}
	if !reflect.DeepEqual(edited.Fields, wantEdit) {
		t.Errorf("edited fields = %#v", edited.Fields)
	}
	stored, err := f.svc.Get(ctx, c.ID)
	if err != nil || !reflect.DeepEqual(stored.Fields, wantEdit) {
		t.Errorf("stored fields = %#v, %v", stored.Fields, err)
	}
}

func TestEdit_LookupFailureFallsBackToPlainFields(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.defs.failLookupAt = 1
	got, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "---\nestimate: m\ndepends_on: [18360400]\n---\nbody\n"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Fields, map[string]any{"estimate": "m", "depends_on": []any{18360400}}) {
		t.Errorf("fields = %#v", got.Fields)
	}
}

func TestEdit(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle("---\ntitle: First\npriority: high\nzeta: 1\n---\nold\n")})
	got, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "---\nestimate: s\nboard: other\n---\nnew body\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "First" || got.Priority != "high" || got.Body != "new body\n" || got.Revision != 2 {
		t.Errorf("edited = %+v", got)
	}
	if !reflect.DeepEqual(got.Fields, map[string]any{"estimate": "s"}) || len(got.Notes) != 1 {
		t.Errorf("fields %v notes %q", got.Fields, got.Notes)
	}
	if ev := f.events(t, c.ID); len(ev) != 2 || ev[1] != `content@2 {"revision":2}` {
		t.Errorf("events = %v", ev)
	}
	if recs := f.records(t, "card edited"); len(recs) != 1 || recs[0]["revision"] != float64(2) {
		t.Errorf("card edited = %v", recs)
	}
	stored, _ := f.svc.Get(ctx, c.ID)
	if stored.Body != "new body\n" || stored.Revision != 2 || stored.Fields["estimate"] != "s" {
		t.Errorf("stored = %+v", stored)
	}

	if _, err := f.svc.Submit(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "in flow\n"}); err != nil || got.Body != "in flow\n" || got.Revision != 3 {
		t.Errorf("edit after submit: %+v %v", got, err)
	}
}

func TestEdit_Revision(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	notified := 0
	f.svc.SetNotifier(func(string) { notified++ })
	based := c.Revision
	got, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "first edit\n", Revision: &based})
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != "first edit\n" || got.Revision != based+1 || notified != 1 {
		t.Errorf("conditional edit = %+v, notified %d", got, notified)
	}
	stale := based
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "stale edit\n", Revision: &stale}); !errors.Is(err, ErrStaleRevision) ||
		!strings.Contains(err.Error(), "is at revision 2, not 1") {
		t.Errorf("stale edit: %v", err)
	}
	stored, err := f.svc.Get(ctx, c.ID)
	if err != nil || stored.Body != "first edit\n" || stored.Revision != based+1 {
		t.Errorf("stored = %+v, %v", stored, err)
	}
	if ev := f.events(t, c.ID); len(ev) != 2 || ev[1] != `content@2 {"revision":2}` {
		t.Errorf("events = %v", ev)
	}
	if recs := f.records(t, "card edited"); len(recs) != 1 || recs[0]["revision"] != float64(2) {
		t.Errorf("card edited = %v", recs)
	}
	if notified != 1 {
		t.Errorf("refusal notified: %d", notified)
	}
}

func TestEdit_RefusesMissingTitle(t *testing.T) {
	ctx := context.Background()
	cases := []struct{ name, content string }{
		{"empty title", "---\ntitle: \"\"\n---\nbody\n"},
		{"whitespace title", "---\ntitle: \"  \"\n---\nbody\n"},
		{"null title", "---\ntitle: null\n---\nbody\n"},
		{"tilde null title", "---\ntitle: ~\n---\nbody\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: "---\ntitle: Kept\n---\nold\n"})
			if err != nil {
				t.Fatal(err)
			}
			eventsBefore := f.events(t, c.ID)
			_, err = f.svc.Edit(ctx, c.ID, EditRequest{Content: tc.content})
			if !errors.Is(err, ErrMissingTitle) || !strings.Contains(err.Error(), "title is required") {
				t.Fatalf("Edit = %v, want ErrMissingTitle", err)
			}
			got, err := f.svc.Get(ctx, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Revision != c.Revision || got.Title != "Kept" || got.Body != "old\n" {
				t.Errorf("card changed after refusal: %+v", got)
			}
			if events := f.events(t, c.ID); !reflect.DeepEqual(events, eventsBefore) {
				t.Errorf("events changed: %v -> %v", eventsBefore, events)
			}
		})
	}

	t.Run("legacy titleless card is repaired only by adding a title", func(t *testing.T) {
		f := newFixture(t)
		f.exec(t, `INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at,
			fields, facts, body, column_id, rank, revision)
			VALUES (?, ?, 'build', 'story', '', 'normal', 'human', 't', '{}', '{}', ?, 'draft', 0, 1)`,
			seedID, projectID, "legacy body\n")
		seqBefore, err := f.svc.Seq(ctx)
		if err != nil {
			t.Fatal(err)
		}
		eventsBefore := f.events(t, seedID)
		_, err = f.svc.Edit(ctx, seedID, EditRequest{Content: "---\nestimate: m\n---\nstill titleless\n"})
		if !errors.Is(err, ErrMissingTitle) || !strings.Contains(err.Error(), "title is required") {
			t.Fatalf("Edit without title = %v, want ErrMissingTitle", err)
		}
		got, err := f.svc.Get(ctx, seedID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "" || got.Body != "legacy body\n" || got.Revision != 1 || len(got.Fields) != 0 {
			t.Errorf("legacy card changed after refusal: %+v", got)
		}
		if events := f.events(t, seedID); !reflect.DeepEqual(events, eventsBefore) {
			t.Errorf("events changed: %v -> %v", eventsBefore, events)
		}
		if seqAfter, err := f.svc.Seq(ctx); err != nil || seqAfter != seqBefore {
			t.Errorf("seq after refusal = %d, %v; want %d", seqAfter, err, seqBefore)
		}

		repaired, err := f.svc.Edit(ctx, seedID, EditRequest{Content: "---\ntitle: Repaired\n---\nrepaired body\n"})
		if err != nil {
			t.Fatalf("Edit adding title = %v", err)
		}
		if repaired.Title != "Repaired" || repaired.Body != "repaired body\n" || repaired.Revision != 2 {
			t.Errorf("repaired card = %+v", repaired)
		}
		if events := f.events(t, seedID); !reflect.DeepEqual(events, []string{`content@1 {"revision":2}`}) {
			t.Errorf("events after repair = %v", events)
		}
	})
}

func TestEdit_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	var se *cardfile.SyntaxError
	if _, err := f.svc.Edit(ctx, "abc", EditRequest{Content: "---\na: [\n---\n"}); !errors.As(err, &se) {
		t.Errorf("bad yaml: %v", err)
	}
	if _, err := f.svc.Edit(ctx, "abc", EditRequest{Content: "x"}); !errors.Is(err, ErrCardNotFound) {
		t.Errorf("not found: %v", err)
	}
	c, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if _, err := f.st.DB().Exec(`CREATE TRIGGER no_events BEFORE INSERT ON card_events BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("event failure: %v", err)
	}
	if _, err := f.st.DB().Exec(`DROP TRIGGER no_events; CREATE TRIGGER no_update BEFORE UPDATE ON cards BEGIN SELECT RAISE(ABORT, 'nope'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("update failure: %v", err)
	}
	if _, err := f.st.DB().Exec(`DROP TRIGGER no_update; CREATE TRIGGER race BEFORE UPDATE ON cards BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x"}); !errors.Is(err, ErrRunning) {
		t.Errorf("raced edit: %v", err)
	}

	// Conditional update reports no rows: the row's revision moved between read and write.
	if _, err := f.st.DB().Exec(`DROP TRIGGER race; CREATE TRIGGER moved BEFORE UPDATE ON cards BEGIN
		UPDATE cards SET revision = revision + 1 WHERE id = OLD.id; SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	based := c.Revision
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x", Revision: &based}); !errors.Is(err, ErrStaleRevision) ||
		!strings.Contains(err.Error(), "is at revision 2, not 1") {
		t.Errorf("raced revision: %v", err)
	}

	// Conditional update reports no rows because a run started between read and write.
	if _, err := f.st.DB().Exec(`DROP TRIGGER moved; CREATE TRIGGER started BEFORE UPDATE ON cards BEGIN
		UPDATE cards SET run_id = 'r1' WHERE id = OLD.id; SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB().Exec(`INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		VALUES ('r1', ?, ?, 'intake', 'action', 'action', 1, 't', '')`, c.ID, projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x", Revision: &based}); !errors.Is(err, ErrRunning) {
		t.Errorf("raced run: %v", err)
	}

	// The conditional path's backstop read fails.
	if _, err := f.st.DB().Exec(`DROP TRIGGER started; CREATE TRIGGER corrupt BEFORE UPDATE ON cards BEGIN
		UPDATE cards SET revision = 'x' WHERE id = OLD.id; SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Edit(ctx, c.ID, EditRequest{Content: "x", Revision: &based}); err == nil || !strings.Contains(err.Error(), "Scan") {
		t.Errorf("backstop read failure: %v", err)
	}
}

func TestGet(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})

	if c, err := f.svc.Get(ctx, " "+strings.ToUpper(a.ID[:9])+" "); err != nil || c.ID != a.ID {
		t.Errorf("prefix: %v %v", c.ID, err)
	}
	if _, err := f.svc.Get(ctx, "0000000"); !errors.Is(err, ErrAmbiguousCard) {
		t.Errorf("ambiguous: %v", err)
	}
	for _, ref := range []string{"", "ffff", "00%", "zz"} {
		if _, err := f.svc.Get(ctx, ref); !errors.Is(err, ErrCardNotFound) {
			t.Errorf("%q: %v", ref, err)
		}
	}

	f.defs.err = errors.New("gone")
	if c, err := f.svc.Get(ctx, a.ID); err != nil || !strings.Contains(c.File, "id: "+a.ID) {
		t.Errorf("Get with board no longer served: %v", err)
	}
}

func TestGet_CorruptRows(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	for _, tc := range []struct{ name, set, want string }{
		{"revision", `revision = 'x'`, "Scan"},
		{"fields", `fields = 'nope'`, "fields"},
		{"facts", `facts = 'nope'`, "facts"},
	} {
		if _, err := f.st.DB().Exec(`UPDATE cards SET revision = 1, fields = '{}', facts = '{}'`); err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.DB().Exec(`UPDATE cards SET ` + tc.set); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Get(ctx, c.ID); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestPositions_Errors(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.st.DB().Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB().Exec(`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, rank, revision)
		VALUES (NULL, ?, 'build', 'story', '', 'normal', 'human', 't', '{}', '', 'draft', 0, 1)`, projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil {
		t.Error("expected scan error for a NULL id")
	}
	f.exec(t, `UPDATE cards SET id = 'x', facts = 'not json'`)
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil || !strings.Contains(err.Error(), "card x facts") {
		t.Errorf("bad facts: %v", err)
	}
	f.exec(t, `UPDATE cards SET facts = '{}'`)
	f.exec(t, `INSERT INTO runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, log)
		VALUES ('r1', 'x', ?, 'intake', 'action', 'action', 'not a number', 't', 'l')`, projectID)
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil {
		t.Error("expected scan error for an unscannable joined run column")
	}
	f.st.Close()
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil {
		t.Error("expected error on closed store")
	}
	if _, err := f.svc.Get(ctx, "abc"); err == nil {
		t.Error("expected error on closed store")
	}
}

func TestPositions_DependsOnAndWaitingOn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true, Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ndepends_on: [\"" + a.ID[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	pos, err := f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	refs := pos[Position{"intake", Ready}]
	if len(refs) != 2 {
		t.Fatalf("refs = %+v", refs)
	}
	if len(refs[0].DependsOn) != 0 || len(refs[0].WaitingOn) != 0 || refs[0].WaitingReason != "" {
		t.Errorf("a = %+v", refs[0])
	}
	if len(refs[1].DependsOn) != 1 || refs[1].DependsOn[0] != a.ID[:8] {
		t.Errorf("b depends_on = %v", refs[1].DependsOn)
	}
	if len(refs[1].WaitingOn) != 1 || refs[1].WaitingOn[0] != a.ID {
		t.Errorf("b waiting_on = %v", refs[1].WaitingOn)
	}
	if refs[1].WaitingReason != "waiting on "+a.ID {
		t.Errorf("b waiting_reason = %q", refs[1].WaitingReason)
	}
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, a.ID)
	pos, err = f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	refs = pos[Position{"intake", Ready}]
	if len(refs) != 2 || len(refs[1].WaitingOn) != 1 || refs[1].WaitingReason != "failed dependency "+a.ID {
		t.Errorf("failed dependency = %+v", refs)
	}
	f.exec(t, `UPDATE cards SET failed = 0, column_id = 'closed', sub_column = NULL WHERE id = ?`, a.ID)
	pos, err = f.svc.Positions(ctx, projectID, "build")
	if err != nil {
		t.Fatal(err)
	}
	refs = pos[Position{"intake", Ready}]
	if len(refs) != 1 || refs[0].ID != b.ID || len(refs[0].WaitingOn) != 0 || refs[0].WaitingReason != "" {
		t.Errorf("after close = %+v", refs)
	}
}

func TestPositions_FieldsError(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, c.ID)
	if _, err := f.svc.Positions(ctx, projectID, "build"); err == nil || !strings.Contains(err.Error(), "card "+c.ID+" fields") {
		t.Errorf("bad fields: %v", err)
	}
}

func TestWaitingOn_ErrorPaths(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	// A row whose fields are not JSON cannot be resolved.
	f.exec(t, `UPDATE cards SET fields = 'nope' WHERE id = ?`, c.ID)
	if got, reason := f.svc.waitingOn(ctx, c); got != nil || reason != "" {
		t.Errorf("bad fields = %v %q, want nil empty", got, reason)
	}
	f.exec(t, `UPDATE cards SET fields = '{}' WHERE id = ?`, c.ID)

	// A row that cannot be scanned cannot be resolved.
	if _, err := f.st.DB().Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB().Exec(`INSERT INTO cards (id, project_id, board, template, title, priority, created_by, created_at, fields, body, column_id, rank, revision)
		VALUES (NULL, ?, 'build', 'story', '', 'normal', 'human', 't', '{}', '', 'draft', 0, 1)`, projectID); err != nil {
		t.Fatal(err)
	}
	if got, reason := f.svc.waitingOn(ctx, c); got != nil || reason != "" {
		t.Errorf("bad scan = %v %q, want nil empty", got, reason)
	}

	f.st.Close()
	if got, reason := f.svc.waitingOn(ctx, c); got != nil || reason != "" {
		t.Errorf("closed store = %v %q, want nil empty", got, reason)
	}
}

func TestGet_WaitingReason(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.submitted(t)
	b, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Submit: true,
		Content: withTitle("---\ndepends_on: [\"" + a[:8] + "\"]\n---\nbody\n")})
	if err != nil {
		t.Fatal(err)
	}
	failed := f.submitted(t)
	f.exec(t, `UPDATE cards SET failed = 1 WHERE id = ?`, failed)
	f.exec(t, `UPDATE cards SET fields = ? WHERE id = ?`,
		`{"depends_on":["`+b.ID[:8]+`","zzzz","`+failed[:8]+`"]}`, a)

	got, err := f.svc.Get(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`dependency cycle: %s → %s → %s; unknown dependency "zzzz"; failed dependency %s`, a, b.ID, a, failed)
	if got.WaitingReason != want || len(got.WaitingOn) != 3 || got.WaitingOn[0] != b.ID || got.WaitingOn[1] != "zzzz" || got.WaitingOn[2] != failed {
		t.Errorf("waiting reason = %q waiting_on = %v, want %q", got.WaitingReason, got.WaitingOn, want)
	}

	plain, err := f.svc.Get(ctx, failed)
	if err != nil {
		t.Fatal(err)
	}
	if plain.WaitingReason != "" {
		t.Errorf("no-dependency reason = %q, want empty", plain.WaitingReason)
	}
}

const storyViewsTemplate = `---
id: story
version: 1
sections:
  - { heading: Scope }
  - { heading: Tasks }
  - { heading: Risks }
views:
  - { id: plan, label: Plan, sections: [Scope, Tasks] }
  - { id: shape, label: Shape, sections: [Risks] }
---
## Scope
`

func TestCardCarriesTemplateViews(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	tp, errs := template.Parse("story", []byte(storyViewsTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates = map[string]template.Loaded{"story": {Template: tp}}
	want := []template.View{
		{ID: "plan", Label: "Plan", Sections: []string{"Scope", "Tasks"}},
		{ID: "shape", Label: "Shape", Sections: []string{"Risks"}},
	}
	check := func(verb string, c Card) {
		t.Helper()
		if !reflect.DeepEqual(c.TemplateViews, want) {
			t.Errorf("%s views = %+v, want %+v", verb, c.TemplateViews, want)
		}
	}
	created, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	check("new", created)
	got, err := f.svc.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("get", got)
	edited, err := f.svc.Edit(ctx, created.ID, EditRequest{Content: "---\n---\nbody\n"})
	if err != nil {
		t.Fatal(err)
	}
	check("edit", edited)
	submitted, err := f.svc.Submit(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("submit", submitted)
}

func TestCardWithoutValidTemplateHasNoViews(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	tp, errs := template.Parse("story", []byte(storyViewsTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.defs.d.Templates["story"] = template.Loaded{Template: tp}

	unknown, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "nosuch", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	if unknown.TemplateViews != nil {
		t.Errorf("unknown template views = %+v", unknown.TemplateViews)
	}
	if got, err := f.svc.Get(ctx, unknown.ID); err != nil || got.TemplateViews != nil {
		t.Errorf("unknown template get = %+v, %v", got.TemplateViews, err)
	}

	f.defs.d.Templates["broken"] = template.Loaded{Template: tp, Errors: []string{"bad"}}
	invalid, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "broken", Content: withTitle(defaultTitleContent)})
	if err != nil {
		t.Fatal(err)
	}
	if invalid.TemplateViews != nil {
		t.Errorf("invalid template views = %+v", invalid.TemplateViews)
	}

	valid, err := f.svc.New(ctx, NewRequest{Board: "build", Template: "story", Content: withTitle(defaultTitleContent)})
	if err != nil || len(valid.TemplateViews) != 2 {
		t.Fatalf("valid template = %+v, %v", valid.TemplateViews, err)
	}
	f.defs.err = errors.New("gone")
	unserved, err := f.svc.Get(ctx, valid.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unserved.TemplateViews != nil {
		t.Errorf("failed lookup views = %+v", unserved.TemplateViews)
	}
}
