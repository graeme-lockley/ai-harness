package requirements

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

const storyTemplate = `---
id: story
version: 1
fields:
  - { name: estimate, type: enum, values: [s, m, l], guidance: "Rough size." }
  - { name: design_doc, type: url }
  - { name: owner, type: string }
  - { name: labels, type: list }
  - { name: risky, type: bool }
  - { name: depends_on, type: list, guidance: "Cards this builds on." }
sections:
  - { heading: Scope, guidance: "What changes." }
  - { heading: Tasks, kind: checklist }
  - { heading: Notes }
---
`

func story(t *testing.T) template.Loaded {
	t.Helper()
	tp, errs := template.Parse("story", []byte(storyTemplate))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	return template.Loaded{Template: tp}
}

func column(gates ...board.Gate) board.Column {
	return board.Column{Gates: append([]board.Gate{{ID: "unit", Type: board.Command, Run: "go test"}}, gates...)}
}

func gate(id string, r board.Require) board.Gate {
	return board.Gate{ID: id, Type: board.Card, Require: &r}
}

func TestFor(t *testing.T) {
	col := column(gate("shape", board.Require{Fields: []string{"estimate", "nope"}, Sections: []string{"Scope"}, Checklists: []string{"Tasks"}}))
	r := For(col, "story", story(t), true)
	want := Requirements{Template: "story", Gates: []Gate{{
		ID: "shape",
		Fields: []Field{
			{Name: "estimate", Declared: true, Type: "enum", Values: []string{"s", "m", "l"}, Guidance: "Rough size."},
			{Name: "nope"},
		},
		Sections:   []RequiredSection{{Heading: "Scope", Declared: true, Guidance: "What changes."}},
		Checklists: []RequiredSection{{Heading: "Tasks", Declared: true, Checklist: true}},
	}}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("requirements =\n%+v\nwant\n%+v", r, want)
	}
	if g, ok := r.Gate("shape"); !ok || g.ID != "shape" {
		t.Errorf("gate shape = %+v %v", g, ok)
	}
	if _, ok := r.Gate("unit"); ok {
		t.Error("a command gate has no requirements")
	}

	b, _ := json.Marshal(For(column(), "story", story(t), true))
	if string(b) != `{"template":"story","gates":[]}` {
		t.Errorf("json = %s", b)
	}
	b, _ = json.Marshal(r)
	if !strings.Contains(string(b), `"checklists":[{"heading":"Tasks","declared":true,"checklist":true}]`) ||
		!strings.Contains(string(b), `{"name":"nope","declared":false}`) {
		t.Errorf("json = %s", b)
	}
}

func TestCheck_TemplateProblems(t *testing.T) {
	col := column(gate("shape", board.Require{Sections: []string{"Scope"}}))
	missing := For(col, "epic", template.Loaded{}, false)
	if got := missing.Check(missing.Gates[0], nil, "## Scope\nx\n", ""); !reflect.DeepEqual(got, []string{`template "epic" is not defined`}) {
		t.Errorf("missing template = %v", got)
	}
	broken := story(t)
	broken.Errors = []string{"bad"}
	r := For(col, "story", broken, true)
	if got := r.Check(r.Gates[0], nil, "## Scope\nx\n", ""); !reflect.DeepEqual(got, []string{`template "story" has errors`}) {
		t.Errorf("invalid template = %v", got)
	}
}

func TestCheck_Fields(t *testing.T) {
	r := For(column(gate("g", board.Require{Fields: []string{"estimate", "design_doc", "owner", "labels", "risky"}})), "story", story(t), true)
	g := r.Gates[0]
	ok := map[string]any{
		"estimate": "m", "design_doc": "https://example.com/doc", "owner": "graeme",
		"labels": []any{"a", "b"}, "risky": false,
	}
	if got := r.Check(g, ok, "", ""); got != nil {
		t.Errorf("valid fields: %v", got)
	}
	cases := []struct {
		name, key string
		value     any
		want      string
	}{
		{"missing", "owner", nil, `field "owner" is missing`},
		{"blank string", "owner", "  ", `field "owner" must be non-empty text, not "  "`},
		{"string not text", "owner", 3, `field "owner" must be non-empty text, not "3"`},
		{"url scheme", "design_doc", "ftp://x/y", `field "design_doc" must be an http or https URL, not "ftp://x/y"`},
		{"url relative", "design_doc", "/doc", `must be an http or https URL`},
		{"url unparsable", "design_doc", "http://[::1", `must be an http or https URL`},
		{"url not text", "design_doc", true, `must be an http or https URL, not "true"`},
		{"enum value", "estimate", "xl", `field "estimate" must be one of s, m, l, not "xl"`},
		{"enum not text", "estimate", 1, `must be one of s, m, l, not "1"`},
		{"list empty", "labels", []any{}, `field "labels" must be a non-empty list of text, not "[]"`},
		{"list not a list", "labels", "a", `must be a non-empty list of text`},
		{"list blank item", "labels", []any{"a", " "}, `must be a non-empty list of text`},
		{"list non-text item", "labels", []any{"a", 2}, `must be a non-empty list of text`},
		{"bool", "risky", "yes", `field "risky" must be true or false, not "yes"`},
		{"long value", "estimate", strings.Repeat("x", 50), `not "` + strings.Repeat("x", 40) + `…"`},
	}
	for _, tc := range cases {
		fields := map[string]any{}
		for k, v := range ok {
			fields[k] = v
		}
		fields[tc.key] = tc.value
		if got := r.Check(g, fields, "", ""); len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s: unmet = %v, want %q", tc.name, got, tc.want)
		}
	}
	undeclared := For(column(gate("g", board.Require{Fields: []string{"size"}})), "story", story(t), true)
	if got := undeclared.Check(undeclared.Gates[0], map[string]any{"size": "m"}, "", ""); !reflect.DeepEqual(got, []string{`field "size" is not declared by template "story"`}) {
		t.Errorf("undeclared field = %v", got)
	}
}

func TestCheck_Sections(t *testing.T) {
	r := For(column(gate("g", board.Require{Sections: []string{"Scope", "Notes", "Risks"}})), "story", story(t), true)
	g := r.Gates[0]
	body := "intro\n## Scope\n\n- …\nReal scope.\n### detail\n## Notes\n\n- ...\n...\n## Scope\nignored second\n"
	want := []string{`section "Notes" is empty`, `section "Risks" is not declared by template "story"`}
	if got := r.Check(g, nil, body, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("unmet = %v, want %v", got, want)
	}
	if got := r.Check(g, nil, "## Notes\nn\n", ""); !strings.Contains(strings.Join(got, "\n"), `section "Scope" is missing`) {
		t.Errorf("missing section = %v", got)
	}
	if got := r.Check(g, nil, "## Scope\n## Notes\nn\n", ""); got[0] != `section "Scope" is empty` {
		t.Errorf("a section with no lines = %v", got)
	}
}

func TestCheck_Checklists(t *testing.T) {
	r := For(column(gate("g", board.Require{Checklists: []string{"Tasks"}})), "story", story(t), true)
	g := r.Gates[0]
	cases := []struct {
		name, body string
		want       []string
	}{
		{"all ticked", "## Tasks\n- [x] one\n* [X] two\n  - [x] nested\n", nil},
		{"some open", "## Tasks\n- [x] one\n- [ ] two\n- [ ] three\nnot an item\n", []string{`checklist "Tasks": 2 of 3 boxes not ticked`}},
		{"only placeholders", "## Tasks\n\n- [ ] …\n", []string{`checklist "Tasks" has no items`}},
		{"missing", "## Scope\nx\n", []string{`checklist "Tasks" is missing`}},
	}
	for _, tc := range cases {
		if got := r.Check(g, nil, tc.body, ""); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: unmet = %v, want %v", tc.name, got, tc.want)
		}
	}
	notList := For(column(gate("g", board.Require{Checklists: []string{"Scope", "Later"}})), "story", story(t), true)
	want := []string{`section "Scope" is not a checklist in template "story"`, `checklist "Later" is not declared by template "story"`}
	if got := notList.Check(notList.Gates[0], nil, "## Scope\n- [x] a\n", ""); !reflect.DeepEqual(got, want) {
		t.Errorf("unmet = %v, want %v", got, want)
	}
}

func TestCheckAll(t *testing.T) {
	r := For(column(
		gate("shape", board.Require{Sections: []string{"Scope"}}),
		gate("done", board.Require{Checklists: []string{"Tasks"}}),
	), "story", story(t), true)
	got := r.CheckAll(nil, "## Tasks\n- [ ] open\n", "")
	want := []string{`shape: section "Scope" is missing`, `done: checklist "Tasks": 1 of 1 boxes not ticked`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unmet = %v, want %v", got, want)
	}
	if got := r.CheckAll(nil, "## Scope\nx\n## Tasks\n- [x] done\n", ""); got != nil {
		t.Errorf("all met = %v", got)
	}
}

func TestFor_Header(t *testing.T) {
	r := For(column(gate("shape", board.Require{Header: []string{"title"}})), "story", story(t), true)
	if got := r.Gates[0].Header; !reflect.DeepEqual(got, []string{"title"}) {
		t.Errorf("header = %v", got)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"header":["title"]`) {
		t.Errorf("json = %s", b)
	}
	plain := For(column(gate("shape", board.Require{Sections: []string{"Scope"}})), "story", story(t), true)
	if got := plain.Gates[0].Header; got != nil {
		t.Errorf("header = %v, want nil", got)
	}
	if b, _ := json.Marshal(plain); strings.Contains(string(b), `"header"`) {
		t.Errorf("json = %s", b)
	}
}

func TestCheck_Header(t *testing.T) {
	r := For(column(gate("shape", board.Require{Header: []string{"title"}})), "story", story(t), true)
	g := r.Gates[0]
	if got := r.Check(g, nil, "", "A title"); got != nil {
		t.Errorf("titled card = %v", got)
	}
	for _, title := range []string{"", "   "} {
		if got := r.Check(g, nil, "", title); !reflect.DeepEqual(got, []string{"title: missing"}) {
			t.Errorf("title %q = %v", title, got)
		}
	}
	plain := For(column(gate("shape", board.Require{Sections: []string{"Scope"}})), "story", story(t), true)
	if got := plain.Check(plain.Gates[0], nil, "## Scope\nx\n", ""); got != nil {
		t.Errorf("a gate without header ignores the title: %v", got)
	}
}

func TestCheckAll_Header(t *testing.T) {
	r := For(column(gate("shape", board.Require{Header: []string{"title"}})), "story", story(t), true)
	want := []string{"shape: title: missing"}
	if got := r.CheckAll(nil, "", "  "); !reflect.DeepEqual(got, want) {
		t.Errorf("unmet = %v, want %v", got, want)
	}
	if got := r.CheckAll(nil, "", "Title"); got != nil {
		t.Errorf("titled = %v", got)
	}
}

func TestFor_ClosedNames(t *testing.T) {
	r := For(column(gate("deps", board.Require{Closed: []string{"depends_on", "nope"}})), "story", story(t), true)
	want := []Field{
		{Name: "depends_on", Declared: true, Type: "list", Guidance: "Cards this builds on."},
		{Name: "nope"},
	}
	if got := r.Gates[0].Closed; !reflect.DeepEqual(got, want) {
		t.Errorf("closed = %+v, want %+v", got, want)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"closed":[{"name":"depends_on","declared":true,"type":"list","guidance":"Cards this builds on."},{"name":"nope","declared":false}]`) {
		t.Errorf("json = %s", b)
	}
}

func TestCheck_IgnoresClosedNames(t *testing.T) {
	r := For(column(gate("deps", board.Require{Closed: []string{"depends_on"}})), "story", story(t), true)
	g := r.Gates[0]
	// Whether the named card is closed is not card content: Check passes whatever the value.
	for _, fields := range []map[string]any{
		{"depends_on": []any{"afca27dd"}},
		{"depends_on": "not a list"},
		nil,
	} {
		if got := r.Check(g, fields, "", ""); got != nil {
			t.Errorf("fields %v: unmet = %v", fields, got)
		}
	}
}

func TestCheck_ClosedNameNotDeclared(t *testing.T) {
	r := For(column(gate("deps", board.Require{Closed: []string{"missing"}})), "story", story(t), true)
	if got := r.Gates[0].Closed; len(got) != 1 || got[0].Name != "missing" || got[0].Declared {
		t.Errorf("closed = %+v", got)
	}
	if got := r.Check(r.Gates[0], map[string]any{"missing": []any{"x"}}, "", ""); got != nil {
		t.Errorf("an undeclared closed name is still not evaluated: %v", got)
	}
}

func TestFor_ResolvedNames(t *testing.T) {
	r := For(column(gate("shape", board.Require{Resolved: []string{"depends_on", "nope"}})), "story", story(t), true)
	want := []Field{
		{Name: "depends_on", Declared: true, Type: "list", Guidance: "Cards this builds on."},
		{Name: "nope"},
	}
	if got := r.Gates[0].Resolved; !reflect.DeepEqual(got, want) {
		t.Errorf("resolved = %+v, want %+v", got, want)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"resolved":[{"name":"depends_on","declared":true,"type":"list","guidance":"Cards this builds on."},{"name":"nope","declared":false}]`) {
		t.Errorf("json = %s", b)
	}
}

func TestCheck_IgnoresResolvedValues(t *testing.T) {
	r := For(column(gate("shape", board.Require{Resolved: []string{"depends_on"}})), "story", story(t), true)
	g := r.Gates[0]
	for _, fields := range []map[string]any{
		{"depends_on": []any{"afca27dd"}},
		{"depends_on": []any{"zzzz"}},
		{"depends_on": "not a list"},
		nil,
	} {
		if got := r.Check(g, fields, "", ""); got != nil {
			t.Errorf("fields %v: unmet = %v", fields, got)
		}
	}
}

func TestCheck_ResolvedNameNotDeclared(t *testing.T) {
	r := For(column(gate("shape", board.Require{Resolved: []string{"missing"}})), "story", story(t), true)
	want := `field "missing" is not declared by template "story"`
	if got := r.Check(r.Gates[0], map[string]any{"missing": []any{"x"}}, "", ""); len(got) != 1 || got[0] != want {
		t.Errorf("unmet = %v, want %q", got, want)
	}
}

func TestSection(t *testing.T) {
	body := "intro\n## Solution\n\nDo it.\nLine two.\n\n## Task graph\n\n```mermaid\nA --> B\n```\n## Solution\nignored\n"
	if got := Section(body, "Solution"); got != "Do it.\nLine two." {
		t.Errorf("Solution = %q", got)
	}
	if got := Section(body, "Task graph"); got != "```mermaid\nA --> B\n```" {
		t.Errorf("Task graph = %q", got)
	}
	if got := Section(body, "Missing"); got != "" {
		t.Errorf("Missing = %q", got)
	}
}
