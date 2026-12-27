package template

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const story = `---
id: story
version: 1
fields:
  - { name: estimate, type: enum, values: [s, m, l], guidance: "Rough size." }
  - { name: design_doc, type: url }
sections:
  - { heading: Scope, guidance: "What changes." }
  - { heading: Tasks, kind: checklist }
---
## Scope

## Tasks
- [ ] …
`

func TestParse_Valid(t *testing.T) {
	tp, errs := Parse("story", []byte(story))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if tp.ID != "story" || len(tp.Sections) != 2 || tp.Sections[1].Kind != KindChecklist || tp.Fields[0].Guidance != "Rough size." {
		t.Errorf("template = %+v", tp)
	}
	if !reflect.DeepEqual(tp.FieldOrder(), []string{"estimate", "design_doc"}) {
		t.Errorf("FieldOrder = %v", tp.FieldOrder())
	}
	if !strings.HasPrefix(tp.Body, "## Scope") {
		t.Errorf("body = %q", tp.Body)
	}
}

func TestParseRejectsReservedParentField(t *testing.T) {
	_, errs := Parse("story", []byte("---\nid: story\nversion: 1\nfields:\n  - { name: parent, type: string }\n---\n"))
	if len(errs) != 1 || !strings.Contains(errs[0], "parent is a header key or facts, not a field") {
		t.Errorf("errors = %v; want reserved parent refusal", errs)
	}
}

func TestParse_ThisRepo(t *testing.T) {
	data, err := os.ReadFile("../../.ai-harness/templates/story.md")
	if err != nil {
		t.Fatal(err)
	}
	tp, errs := Parse("story", data)
	if len(errs) != 0 {
		t.Fatalf("this repo's story template: %v", errs)
	}
	var dependsOn bool
	for _, f := range tp.Fields {
		if f.Name == "depends_on" {
			dependsOn = f.Type == "list" && strings.Contains(f.Guidance, "unique prefixes") && strings.Contains(f.Guidance, "leave empty")
		}
	}
	if !dependsOn {
		t.Error("this repo's story template must declare depends_on as an optional list")
	}
	text := tp.TextFields()
	wantText := map[string]bool{"kind": true, "estimate": true, "pr_title": true, "depends_on": true}
	if !reflect.DeepEqual(text, wantText) {
		t.Errorf("TextFields = %v, want %v", text, wantText)
	}
}

func TestParse_ThisRepoIdea(t *testing.T) {
	data, err := os.ReadFile("../../.ai-harness/templates/idea.md")
	if err != nil {
		t.Fatal(err)
	}
	tp, errs := Parse("idea", data)
	if len(errs) != 0 {
		t.Fatalf("this repo's idea template: %v", errs)
	}
	var questions bool
	for _, s := range tp.Sections {
		if s.Heading == "Questions" && s.Kind == KindChecklist {
			questions = true
		}
	}
	if !questions {
		t.Error("idea template Questions must be a checklist")
	}
}

func TestParse_ThisRepoStoryViews(t *testing.T) {
	data, err := os.ReadFile("../../.ai-harness/templates/story.md")
	if err != nil {
		t.Fatal(err)
	}
	tp, errs := Parse("story", data)
	if len(errs) != 0 {
		t.Fatalf("this repo's story template: %v", errs)
	}
	want := []View{
		{ID: "brief", Label: "Brief", Sections: []string{"Scope", "Context", "Solution", "Approach"}},
		{ID: "plan", Label: "Plan", Sections: []string{"Task graph", "Tasks", "Acceptance criteria", "Risks"}},
		{ID: "review", Label: "Review", Sections: []string{"Work log", "Review", "Quality"}},
	}
	if got := (Loaded{Template: tp}).Views(); !reflect.DeepEqual(got, want) {
		t.Errorf("story views = %+v, want %+v", got, want)
	}
}

func TestParse_ThisRepoIdeaViews(t *testing.T) {
	data, err := os.ReadFile("../../.ai-harness/templates/idea.md")
	if err != nil {
		t.Fatal(err)
	}
	tp, errs := Parse("idea", data)
	if len(errs) != 0 {
		t.Fatalf("this repo's idea template: %v", errs)
	}
	want := []View{
		{ID: "shape", Label: "Shape", Sections: []string{"Intent", "Scope", "Questions"}},
		{ID: "refine", Label: "Refine", Sections: []string{"Decisions", "Documents", "Children"}},
	}
	if got := (Loaded{Template: tp}).Views(); !reflect.DeepEqual(got, want) {
		t.Errorf("idea views = %+v, want %+v", got, want)
	}
}

func TestTextFields(t *testing.T) {
	tp, errs := Parse("story", []byte(`---
id: story
version: 1
fields:
  - { name: doc, type: url }
  - { name: flag, type: bool }
  - { name: words, type: string }
  - { name: kind, type: enum, values: [a, b] }
  - { name: deps, type: list }
---
`))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	want := map[string]bool{"doc": true, "words": true, "kind": true, "deps": true}
	if got := tp.TextFields(); !reflect.DeepEqual(got, want) {
		t.Errorf("TextFields = %v, want %v", got, want)
	}
	if got := (Template{}).TextFields(); got == nil || len(got) != 0 {
		t.Errorf("zero Template TextFields = %v", got)
	}
	if got := (Template{Fields: []Field{{Name: "odd", Type: "unknown"}}}).TextFields(); len(got) != 0 {
		t.Errorf("unknown type TextFields = %v", got)
	}
}

func TestParse_Invalid(t *testing.T) {
	cases := []struct{ name, data, want string }{
		{"unclosed", "---\nid: story\n", "no closing ---"},
		{"no frontmatter", "## Scope\n", "frontmatter is required"},
		{"unknown key", "---\nid: story\nversion: 1\nshape: round\n---\n", "field shape not found"},
		{"id", "---\nid: epic\nversion: 1\n---\n", `id "epic" does not match the file name story.md`},
		{"version", "---\nid: story\nversion: 2\n---\n", "version must be 1, not 2"},
		{"field name", "---\nid: story\nversion: 1\nfields:\n  - { type: string }\n---\n", "fields[0]: name is required"},
		{"reserved", "---\nid: story\nversion: 1\nfields:\n  - { name: facts, type: string }\n---\n", `field "facts": facts is a header key or facts, not a field`},
		{"header key", "---\nid: story\nversion: 1\nfields:\n  - { name: title, type: string }\n---\n", `field "title": title is a header key`},
		{"duplicate field", "---\nid: story\nversion: 1\nfields:\n  - { name: a, type: string }\n  - { name: a, type: bool }\n---\n", `field "a": duplicate field name`},
		{"field type", "---\nid: story\nversion: 1\nfields:\n  - { name: a, type: date }\n---\n", `type must be string, url, enum, list or bool, not "date"`},
		{"enum values", "---\nid: story\nversion: 1\nfields:\n  - { name: a, type: enum }\n---\n", "an enum needs values"},
		{"values not enum", "---\nid: story\nversion: 1\nfields:\n  - { name: a, type: list, values: [x] }\n---\n", "values are only for an enum"},
		{"heading", "---\nid: story\nversion: 1\nsections:\n  - { kind: checklist }\n---\n", "sections[0]: heading is required"},
		{"duplicate heading", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\n  - { heading: Scope }\n---\n", `section "Scope": duplicate heading`},
		{"kind", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope, kind: table }\n---\n", `kind must be checklist or absent, not "table"`},
	}
	for _, tc := range cases {
		_, errs := Parse("story", []byte(tc.data))
		if !strings.Contains(strings.Join(errs, "; "), tc.want) {
			t.Errorf("%s: errors %v, want %q", tc.name, errs, tc.want)
		}
	}
}

func TestLoadDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".ai-harness", "templates")
	if err := os.MkdirAll(filepath.Join(dir, "broken.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "story.md"), []byte(story), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadDir(root)
	if !got["story"].Valid() || got["story"].Template.ID != "story" {
		t.Errorf("story = %+v", got["story"])
	}
	if b := got["broken"]; b.Valid() || !strings.Contains(b.Errors[0], "read templates/broken.md: is a directory") {
		t.Errorf("broken = %+v", b)
	}
	if len(LoadDir(t.TempDir())) != 0 {
		t.Error("missing directory should mean no templates")
	}
}

func TestRootCause(t *testing.T) {
	if got := rootCause(os.ErrClosed); got != os.ErrClosed.Error() {
		t.Errorf("rootCause = %q", got)
	}
}

func TestParse_Views(t *testing.T) {
	data := `---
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
`
	tp, errs := Parse("story", []byte(data))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	want := []View{
		{ID: "plan", Label: "Plan", Sections: []string{"Scope", "Tasks"}},
		{ID: "shape", Label: "Shape", Sections: []string{"Risks"}},
	}
	if !reflect.DeepEqual(tp.Views, want) {
		t.Errorf("views = %+v, want %+v", tp.Views, want)
	}
	loaded := Loaded{Template: tp}
	if !reflect.DeepEqual(loaded.Views(), want) {
		t.Errorf("Loaded.Views = %+v, want %+v", loaded.Views(), want)
	}
}

func TestParse_ViewsOptional(t *testing.T) {
	for _, data := range []string{
		"---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\n---\n",
		"---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews: []\n---\n",
	} {
		tp, errs := Parse("story", []byte(data))
		if len(errs) != 0 {
			t.Fatalf("errors: %v", errs)
		}
		if len(tp.Views) != 0 || (Loaded{Template: tp}).Views() != nil {
			t.Errorf("views = %+v, Loaded.Views = %+v", tp.Views, (Loaded{Template: tp}).Views())
		}
	}
}

func TestParse_ViewsValidation(t *testing.T) {
	cases := []struct{ name, data, want string }{
		{"unknown view key", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [Scope], tab: x }\n---\n", "field tab not found"},
		{"missing id", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { label: Plan, sections: [Scope] }\n---\n", "views[0]: id is required"},
		{"blank id", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: \"  \", label: Plan, sections: [Scope] }\n---\n", "views[0]: id is required"},
		{"duplicate id", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [Scope] }\n  - { id: plan, label: Again, sections: [Scope] }\n---\n", `view "plan": duplicate view id`},
		{"missing label", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, sections: [Scope] }\n---\n", `view "plan": label is required`},
		{"blank label", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: \" \\t \", sections: [Scope] }\n---\n", `view "plan": label is required`},
		{"empty sections", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [] }\n---\n", `view "plan": at least one section is required`},
		{"undeclared section", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [Scope, Missing] }\n---\n", `view "plan": section "Missing" is not declared by the template`},
		{"missing section", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\n  - { heading: Risks }\nviews:\n  - { id: plan, label: Plan, sections: [Scope] }\n---\n", `section "Risks" is not in any view`},
		{"section in two views", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [Scope] }\n  - { id: shape, label: Shape, sections: [Scope] }\n---\n", `section "Scope" appears in more than one view`},
		{"repeated section in one view", "---\nid: story\nversion: 1\nsections:\n  - { heading: Scope }\nviews:\n  - { id: plan, label: Plan, sections: [Scope, Scope] }\n---\n", `section "Scope" appears in more than one view`},
	}
	for _, tc := range cases {
		_, errs := Parse("story", []byte(tc.data))
		if !strings.Contains(strings.Join(errs, "; "), tc.want) {
			t.Errorf("%s: errors %v, want %q", tc.name, errs, tc.want)
		}
	}
}

func TestParse_ViewsValidationOrder(t *testing.T) {
	data := `---
id: story
version: 1
sections:
  - { heading: Scope }
  - { heading: Tasks }
  - { heading: Risks }
views:
  - { id: "", label: "", sections: [] }
  - { id: plan, label: Plan, sections: [Scope, Nope] }
  - { id: plan, label: Again, sections: [Tasks, Risks, Tasks] }
---
`
	_, errs := Parse("story", []byte(data))
	want := []string{
		"views[0]: id is required",
		"views[0]: label is required",
		"views[0]: at least one section is required",
		`view "plan": section "Nope" is not declared by the template`,
		`view "plan": duplicate view id`,
		`section "Tasks" appears in more than one view`,
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors = %v, want %v", errs, want)
	}
}

func TestLoadedViews(t *testing.T) {
	views := []View{
		{ID: "plan", Label: "Plan", Sections: []string{"Scope", "Tasks"}},
		{ID: "shape", Label: "Shape", Sections: nil},
	}
	loaded := Loaded{Template: Template{Views: views}}
	got := loaded.Views()
	if !reflect.DeepEqual(got, views) {
		t.Fatalf("Views = %+v", got)
	}
	got[0].ID = "changed"
	got[0].Sections[0] = "changed"
	if views[0].ID != "plan" || views[0].Sections[0] != "Scope" {
		t.Errorf("Views did not deep copy: original = %+v", views)
	}
	if got[1].Sections != nil {
		t.Errorf("nil sections became %#v", got[1].Sections)
	}
	if v := (Loaded{}).Views(); v != nil {
		t.Errorf("zero Loaded Views = %+v", v)
	}
	if v := (Loaded{Template: Template{Views: views}, Errors: []string{"bad"}}).Views(); v != nil {
		t.Errorf("invalid Loaded Views = %+v", v)
	}
	if v := (Loaded{Template: Template{}}).Views(); v != nil {
		t.Errorf("viewless Loaded Views = %+v", v)
	}
}
