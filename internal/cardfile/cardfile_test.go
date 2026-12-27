package cardfile

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSplitFront(t *testing.T) {
	cases := []struct{ name, data, front, body string }{
		{"none", "## Scope\n", "", "## Scope\n"},
		{"empty", "---\n---\nbody", "", "body"},
		{"normal", "---\na: 1\n---\n\nbody\n", "a: 1\n", "\nbody\n"},
		{"at end", "---\na: 1\n---", "a: 1\n", ""},
	}
	for _, tc := range cases {
		front, body, err := SplitFront([]byte(tc.data))
		if err != nil || string(front) != tc.front || body != tc.body {
			t.Errorf("%s: front %q body %q err %v", tc.name, front, body, err)
		}
	}
	var se *SyntaxError
	if _, _, err := SplitFront([]byte("---\na: 1\n")); !errors.As(err, &se) || !strings.Contains(err.Error(), "no closing ---") {
		t.Errorf("unclosed: %v", err)
	}
}

func TestParse(t *testing.T) {
	front, body, err := Parse([]byte("---\ntitle: Hi\nmeta: {1: a, b: [{2: c}]}\ndeep: {x: {3: y}}\nodd: [.nan, .inf, 1.5]\n---\nbody"))
	if err != nil {
		t.Fatal(err)
	}
	m := front.Fields()
	want := map[string]any{
		"title": "Hi",
		"odd":   []any{"NaN", "+Inf", 1.5},
		"meta":  map[string]any{"1": "a", "b": []any{map[string]any{"2": "c"}}},
		"deep":  map[string]any{"x": map[string]any{"3": "y"}},
	}
	if !reflect.DeepEqual(m, want) || body != "body" {
		t.Errorf("Parse = %#v %q", m, body)
	}

	if front, body, err := Parse([]byte("just body")); err != nil || len(front.Fields()) != 0 || body != "just body" {
		t.Errorf("no frontmatter: %v %q %v", front.Fields(), body, err)
	}
	if front, _, err := Parse([]byte("---\n~\n---\n")); err != nil || front.Fields() == nil || len(front.Fields()) != 0 {
		t.Errorf("null frontmatter: %v %v", front.Fields(), err)
	}
	var zero Front
	if zero.Fields() == nil || len(zero.Fields()) != 0 {
		t.Errorf("zero Front fields: %v", zero.Fields())
	}

	var se *SyntaxError
	for _, bad := range []string{"---\na: [1\n---\n", "---\n- a\n- b\n---\n", "---\nno close\n"} {
		if _, _, err := Parse([]byte(bad)); !errors.As(err, &se) {
			t.Errorf("%q: err = %v, want SyntaxError", bad, err)
		}
	}
	if _, _, err := Parse([]byte("---\na: [1\n---\n")); !strings.HasPrefix(err.Error(), "frontmatter is not valid YAML: ") {
		t.Errorf("message = %q", err)
	}
}

func TestParseRecoversUnquotedPRTitle(t *testing.T) {
	const body = "\n## Scope\nbody\n"
	cases := []struct{ name, value, want string }{
		{"scoped", "feat(ui): open cards as tabs", "feat(ui): open cards as tabs"},
		{"plain", "fix: stop force-push", "fix: stop force-push"},
		{"trailing space", "fix: stop force-push  \t", "fix: stop force-push"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("---\npr_title: " + tc.value + "\nmeta: {1: a}\n---\n" + body)
			orig := string(data)
			front, gotBody, err := Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			if front.Fields()["pr_title"] != tc.want {
				t.Errorf("Fields pr_title = %#v, want %q", front.Fields()["pr_title"], tc.want)
			}
			if front.FieldsAs(map[string]bool{"pr_title": true})["pr_title"] != tc.want {
				t.Errorf("FieldsAs pr_title = %#v, want %q", front.FieldsAs(map[string]bool{"pr_title": true})["pr_title"], tc.want)
			}
			if want := map[string]any{"1": "a"}; !reflect.DeepEqual(front.Fields()["meta"], want) {
				t.Errorf("normalize did not run: meta = %#v", front.Fields()["meta"])
			}
			if gotBody != body {
				t.Errorf("body = %q, want %q", gotBody, body)
			}
			if string(data) != orig {
				t.Errorf("input mutated: %q", data)
			}
		})
	}

	const quoted = "feat(ui): open cards as tabs"
	front, gotBody, err := Parse([]byte("---\npr_title: \"" + quoted + "\"\n---\nbody"))
	if err != nil {
		t.Fatal(err)
	}
	if front.Fields()["pr_title"] != quoted || front.FieldsAs(map[string]bool{"pr_title": true})["pr_title"] != quoted || gotBody != "body" {
		t.Errorf("quoted = %#v %#v body %q", front.Fields()["pr_title"], front.FieldsAs(map[string]bool{"pr_title": true})["pr_title"], gotBody)
	}
}

func TestParseStillRejectsOtherInvalidYAML(t *testing.T) {
	bad := map[string]string{
		"non-conventional pr_title":     "---\npr_title: two words: summary\n---\n",
		"same shape under another key":  "---\nother: feat(ui): x\n---\n",
		"conventional retry also fails": "---\npr_title: feat(ui): x\ntags: [1\n---\n",
		"quoted plus another error":     "---\npr_title: \"feat(ui): x\"\ntags: [1\n---\n",
		"mapping and sequence mix":      "---\na: 1\n- b\n---\n",
	}
	for name, data := range bad {
		t.Run(name, func(t *testing.T) {
			var se *SyntaxError
			if _, _, err := Parse([]byte(data)); !errors.As(err, &se) {
				t.Errorf("%q: err = %v, want SyntaxError", data, err)
			}
		})
	}
}

func TestFieldsAs(t *testing.T) {
	texts := []string{"18360400", "00123456", "12345e67", "12345678901234567890", "0x1f"}
	var b strings.Builder
	b.WriteString("---\nscalar: 18360400\nlist: [18360400, 00123456, 12345e67, 12345678901234567890, 0x1f]\n")
	b.WriteString("flag: true\nundeclared: 18360400\nblank:\nnulllist: [~, 18360400, {nested: 18360400}]\nnested: {a: 18360400}\n")
	b.WriteString("---\nbody\n")
	front, body, err := Parse([]byte(b.String()))
	if err != nil || body != "body\n" {
		t.Fatal(err)
	}
	got := front.FieldsAs(map[string]bool{"scalar": true, "list": true, "blank": true, "nulllist": true, "nested": true})
	want := map[string]any{
		"scalar":     "18360400",
		"list":       []any{"18360400", "00123456", "12345e67", "12345678901234567890", "0x1f"},
		"flag":       true,
		"undeclared": 18360400,
		"blank":      nil,
		"nulllist":   []any{nil, "18360400", map[string]any{"nested": 18360400}},
		"nested":     map[string]any{"a": 18360400},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FieldsAs = %#v", got)
	}

	// FieldsAs(nil) is today's decoded map.
	if plain := front.FieldsAs(nil); !reflect.DeepEqual(plain, front.Fields()) {
		t.Errorf("FieldsAs(nil) = %#v, Fields = %#v", plain, front.Fields())
	}

	// Each call re-reads the source, so calls with different text sets agree and repeat.
	two := map[string]bool{"scalar": true, "list": true}
	if a, b := front.FieldsAs(two), front.FieldsAs(two); !reflect.DeepEqual(a, b) || a["blank"] != nil || a["nested"].(map[string]any)["a"] != 18360400 {
		t.Errorf("repeated FieldsAs = %#v, %#v", a, b)
	}
	if again := front.Fields(); again["scalar"] != 18360400 {
		t.Errorf("Fields mutated by FieldsAs = %#v", again)
	}
	if onlyScalar := front.FieldsAs(map[string]bool{"scalar": true}); !reflect.DeepEqual(onlyScalar["list"], []any{18360400, int(42798), 12345e67, uint64(12345678901234567890), int(31)}) {
		t.Errorf("only scalar list = %#v", onlyScalar["list"])
	}

	// Every spelling survives Parse -> FieldsAs -> Render -> Parse -> FieldsAs.
	for i, spelling := range texts {
		c := Card{
			Header: Header{ID: "c1", Title: "T", Board: "b", Template: "story", Priority: PriorityNormal, CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z"},
			Fields: map[string]any{"one": spelling, "many": []any{spelling}},
		}
		rendered := Render(c, []string{"one", "many"})
		p, _, err := Parse(rendered)
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		f := p.FieldsAs(map[string]bool{"one": true, "many": true})
		if f["one"] != spelling || !reflect.DeepEqual(f["many"], []any{spelling}) {
			t.Errorf("%s round trip = %#v\n%s", spelling, f, rendered)
		}
	}

	// Empty, absent and comment-only frontmatter behave as before.
	for _, tc := range []struct{ data, body string }{
		{"body", "body"}, {"---\n---\nbody", "body"}, {"---\n# note\n---\nbody", "body"}, {"---\n~\n---\n", ""},
	} {
		p, body, err := Parse([]byte(tc.data))
		if err != nil {
			t.Fatal(err)
		}
		if f := p.FieldsAs(map[string]bool{"x": true}); f == nil || len(f) != 0 || body != tc.body {
			t.Errorf("%q: FieldsAs = %#v body %q", tc.data, f, body)
		}
	}
	if f := (Front{}).FieldsAs(map[string]bool{"x": true}); f == nil || len(f) != 0 {
		t.Errorf("zero Front FieldsAs = %#v", f)
	}
}

func TestReserved(t *testing.T) {
	for _, k := range []string{"id", "title", "created_at", "parent", "facts"} {
		if !Reserved(k) {
			t.Errorf("%s should be reserved", k)
		}
	}
	if Reserved("estimate") {
		t.Error("estimate is a field")
	}
}

func TestApply(t *testing.T) {
	base := Header{ID: "c1", Board: "build", Template: "story", Priority: PriorityNormal, CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z"}
	front := map[string]any{
		"id": "c1", "board": "other", "template": "story", "title": "Make it", "priority": "high",
		"facts": map[string]any{"sha": "x"}, "estimate": "m",
	}
	h, fields, notes := Apply(base, front)
	if h.Title != "Make it" || h.Priority != PriorityHigh || h.Board != "build" || h.ID != "c1" {
		t.Errorf("header = %+v", h)
	}
	if !reflect.DeepEqual(fields, map[string]any{"estimate": "m"}) {
		t.Errorf("fields = %v", fields)
	}
	want := []string{"`board` is set by the harness; kept \"build\"", "`facts` are recorded by the coordinator; ignored"}
	if !reflect.DeepEqual(notes, want) {
		t.Errorf("notes = %q", notes)
	}

	h, _, notes = Apply(base, map[string]any{"priority": "urgent"})
	if h.Priority != PriorityNormal || len(notes) != 1 || !strings.Contains(notes[0], `not "urgent"; kept "normal"`) {
		t.Errorf("bad priority: %+v %q", h, notes)
	}
}

func TestParentHeaderRoundTrip(t *testing.T) {
	base := Header{ID: "c1", Title: "T", Board: "build", Template: "story", Priority: PriorityNormal, CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z", ParentID: "0123abcd"}
	got := string(Render(Card{Header: base}, nil))
	wantPrefix := "created_at: \"2026-12-20T00:00:00Z\"\nparent: 0123abcd\n"
	if !strings.Contains(got, wantPrefix) {
		t.Errorf("Render missing parent after created_at:\n%s", got)
	}
	front, _, err := Parse([]byte(got))
	if err != nil || front.Fields()["parent"] != "0123abcd" {
		t.Fatalf("Parse parent = %#v, err = %v", front.Fields()["parent"], err)
	}
	if again := string(Render(Card{Header: base}, nil)); again != got {
		t.Errorf("parent round trip changed:\n%s\nwant:\n%s", again, got)
	}
	base.ParentID = ""
	if strings.Contains(string(Render(Card{Header: base}, nil)), "\nparent:") {
		t.Error("empty parent should not be rendered")
	}
}

func TestRenderOmitsEmptyParent(t *testing.T) {
	c := Card{Header: Header{ID: "c1", Title: "T", Board: "build", Template: "story", Priority: PriorityNormal, CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z"}}
	got := string(Render(c, nil))
	if strings.Contains(got, "parent:") {
		t.Errorf("Render included empty parent:\n%s", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "created_at:") && !strings.HasPrefix(got[strings.Index(got, line)+len(line):], "\n---") {
			t.Errorf("header continued after created_at unexpectedly:\n%s", got)
		}
	}
}

func TestApplyDiscardsParentWithNote(t *testing.T) {
	base := Header{ID: "c1", Title: "T", Board: "build", Template: "story", Priority: PriorityNormal, CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z", ParentID: "p1"}
	h, fields, notes := Apply(base, map[string]any{"parent": "p2", "estimate": "m"})
	if h.ParentID != "p1" {
		t.Errorf("parent = %q, want p1", h.ParentID)
	}
	if _, ok := fields["parent"]; ok {
		t.Errorf("parent leaked into fields: %v", fields)
	}
	want := []string{"`parent` is set by the harness; kept \"p1\""}
	if !reflect.DeepEqual(notes, want) {
		t.Errorf("notes = %q, want %q", notes, want)
	}
	h, _, notes = Apply(base, map[string]any{"parent": ""})
	if h.ParentID != "p1" || len(notes) != 1 || !strings.Contains(notes[0], `kept "p1"`) {
		t.Errorf("clearing parent: %+v %q", h, notes)
	}
	base.ParentID = ""
	h, _, notes = Apply(base, map[string]any{"parent": "p2"})
	if h.ParentID != "" || len(notes) != 1 || !strings.Contains(notes[0], `kept ""`) {
		t.Errorf("setting parent on a parentless card: %+v %q", h, notes)
	}
}

func TestRender(t *testing.T) {
	c := Card{
		Header: Header{ID: "c1", Title: "Make it", Board: "build", Template: "story", Priority: "normal", CreatedBy: "human", CreatedAt: "2026-12-20T00:00:00Z"},
		Fields: map[string]any{"zeta": true, "estimate": "m", "alpha": []any{"x"}},
		Facts:  map[string]any{"branch": "card-c1"},
		Body:   "\n## Scope\n",
	}
	got := string(Render(c, []string{"estimate", "missing", "estimate"}))
	want := `---
id: c1
title: Make it
board: build
template: story
priority: normal
created_by: human
created_at: "2026-12-20T00:00:00Z"
estimate: m
alpha:
  - x
zeta: true
facts:
  branch: card-c1
---

## Scope
`
	if got != want {
		t.Errorf("Render:\n%s\nwant:\n%s", got, want)
	}

	c.Facts = nil
	if strings.Contains(string(Render(c, nil)), "facts:") {
		t.Error("empty facts should not be rendered")
	}

	front, body, err := Parse(Render(c, nil))
	if err != nil || front.Fields()["title"] != "Make it" || body != c.Body {
		t.Errorf("round trip: %v %q %v", front.Fields(), body, err)
	}
}

func TestFrontTitle(t *testing.T) {
	cases := []struct {
		name, yaml, want string
	}{
		{"trimmed", "---\ntitle: \"  Make it  \"\n---\n", "Make it"},
		{"absent", "---\nid: x\n---\n", ""},
		{"null", "---\ntitle: null\n---\n", ""},
		{"whitespace", "---\ntitle: \"   \"\n---\n", ""},
		{"scalar", "---\ntitle: 123\n---\n", "123"},
	}
	for _, tc := range cases {
		front, _, err := Parse([]byte(tc.yaml))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := front.Title(); got != tc.want {
			t.Errorf("%s: Title() = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := (Front{}).Title(); got != "" {
		t.Errorf("zero Front Title() = %q", got)
	}
}

func TestApplyNullTitle(t *testing.T) {
	base := Header{Title: "Base title"}
	noTitle, _, notes := Apply(base, map[string]any{"estimate": "m"})
	if noTitle.Title != "Base title" || len(notes) != 0 {
		t.Errorf("absent title = %+v, notes %q", noTitle, notes)
	}
	kept, _, _ := Apply(base, map[string]any{"title": "Supplied"})
	if kept.Title != "Supplied" {
		t.Errorf("supplied title = %q", kept.Title)
	}
	cleared, _, _ := Apply(base, map[string]any{"title": nil})
	if cleared.Title != "" {
		t.Errorf("null title = %q, want empty", cleared.Title)
	}
}
