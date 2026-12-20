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
	m, body, err := Parse([]byte("---\ntitle: Hi\nmeta: {1: a, b: [{2: c}]}\ndeep: {x: {3: y}}\nodd: [.nan, .inf, 1.5]\n---\nbody"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"title": "Hi",
		"odd":   []any{"NaN", "+Inf", 1.5},
		"meta":  map[string]any{"1": "a", "b": []any{map[string]any{"2": "c"}}},
		"deep":  map[string]any{"x": map[string]any{"3": "y"}},
	}
	if !reflect.DeepEqual(m, want) || body != "body" {
		t.Errorf("Parse = %#v %q", m, body)
	}

	if m, body, err := Parse([]byte("just body")); err != nil || len(m) != 0 || body != "just body" {
		t.Errorf("no frontmatter: %v %q %v", m, body, err)
	}
	if m, _, err := Parse([]byte("---\n~\n---\n")); err != nil || m == nil || len(m) != 0 {
		t.Errorf("null frontmatter: %v %v", m, err)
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

func TestReserved(t *testing.T) {
	for _, k := range []string{"id", "title", "created_at", "facts"} {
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

	m, body, err := Parse(Render(c, nil))
	if err != nil || m["title"] != "Make it" || body != c.Body {
		t.Errorf("round trip: %v %q %v", m, body, err)
	}
}
