// Package template parses and validates card templates: `.ai-harness/templates/<id>.md`
// (Conceptual: Templates). The frontmatter declares fields and sections; the body is guidance
// and the starting body of a new card. Unknown keys are errors.
package template

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/graeme-lockley/ai-harness/internal/cardfile"
)

// Template is one template file.
type Template struct {
	ID       string    `yaml:"id"`
	Version  int       `yaml:"version"`
	Fields   []Field   `yaml:"fields"`
	Sections []Section `yaml:"sections"`
	Views    []View    `yaml:"views"`
	Body     string    `yaml:"-"`
}

// Field is an authored frontmatter key the template declares.
type Field struct {
	Name     string   `yaml:"name"`
	Type     string   `yaml:"type"`
	Values   []string `yaml:"values"`
	Guidance string   `yaml:"guidance"`
}

// Section is a `##` part of the body the template names.
type Section struct {
	Heading  string `yaml:"heading"`
	Kind     string `yaml:"kind"`
	Guidance string `yaml:"guidance"`
}

// View is one ordered card view: a label and the declared sections it groups.
type View struct {
	ID       string   `yaml:"id"`
	Label    string   `yaml:"label"`
	Sections []string `yaml:"sections"`
}

// KindChecklist marks a section made of `- [ ]` items.
const KindChecklist = "checklist"

var fieldTypes = map[string]bool{"string": true, "url": true, "enum": true, "list": true, "bool": true}

// FieldOrder returns the declared field names in order.
func (t Template) FieldOrder() []string {
	names := make([]string, 0, len(t.Fields))
	for _, f := range t.Fields {
		names = append(names, f.Name)
	}
	return names
}

// TextFields names every declared field whose value stays the text it was written as: string,
// url, enum and list. bool and unknown types are omitted, so a zero Template names none.
func (t Template) TextFields() map[string]bool {
	text := map[string]bool{}
	for _, f := range t.Fields {
		switch f.Type {
		case "string", "url", "enum", "list":
			text[f.Name] = true
		}
	}
	return text
}

// Loaded is one template file and the problems found with it.
type Loaded struct {
	Template Template
	Errors   []string
}

// Valid reports whether the template has no problems.
func (l Loaded) Valid() bool { return len(l.Errors) == 0 }

// Views returns the template's ordered views when it is valid, as a deep copy. It returns nil
// for an invalid or unknown template, or one that declares no views.
func (l Loaded) Views() []View {
	if !l.Valid() || len(l.Template.Views) == 0 {
		return nil
	}
	out := make([]View, len(l.Template.Views))
	for i, v := range l.Template.Views {
		out[i] = v
		if v.Sections != nil {
			out[i].Sections = append([]string(nil), v.Sections...)
		}
	}
	return out
}

// LoadDir reads every `.ai-harness/templates/*.md` under repoDir, keyed by file id. A missing
// directory means no templates.
func LoadDir(repoDir string) map[string]Loaded {
	paths, _ := filepath.Glob(filepath.Join(repoDir, ".ai-harness", "templates", "*.md"))
	out := map[string]Loaded{}
	for _, p := range paths {
		id := strings.TrimSuffix(filepath.Base(p), ".md")
		data, err := os.ReadFile(p)
		if err != nil {
			out[id] = Loaded{Template: Template{ID: id}, Errors: []string{"read templates/" + id + ".md: " + rootCause(err)}}
			continue
		}
		t, errs := Parse(id, data)
		out[id] = Loaded{Template: t, Errors: errs}
	}
	return out
}

func rootCause(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// Parse decodes and validates one template whose file name is `<wantID>.md`.
func Parse(wantID string, data []byte) (Template, []string) {
	front, body, err := cardfile.SplitFront(data)
	if err != nil {
		return Template{ID: wantID}, []string{err.Error()}
	}
	if len(bytes.TrimSpace(front)) == 0 {
		return Template{ID: wantID, Body: body}, []string{"frontmatter is required"}
	}
	var t Template
	dec := yaml.NewDecoder(bytes.NewReader(front))
	dec.KnownFields(true)
	if err := dec.Decode(&t); err != nil {
		return Template{ID: wantID, Body: body}, []string{err.Error()}
	}
	t.Body = body
	return t, validate(t, wantID)
}

func validate(t Template, wantID string) []string {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	if t.ID != wantID {
		add("id %q does not match the file name %s.md", t.ID, wantID)
	}
	if t.Version != 1 {
		add("version must be 1, not %d", t.Version)
	}
	names := map[string]bool{}
	for i, f := range t.Fields {
		label := fmt.Sprintf("field %q", f.Name)
		switch {
		case f.Name == "":
			label = fmt.Sprintf("fields[%d]", i)
			add("%s: name is required", label)
		case cardfile.Reserved(f.Name):
			add("%s: %s is a header key or facts, not a field", label, f.Name)
		case names[f.Name]:
			add("%s: duplicate field name", label)
		}
		names[f.Name] = true
		switch {
		case !fieldTypes[f.Type]:
			add("%s: type must be string, url, enum, list or bool, not %q", label, f.Type)
		case f.Type == "enum" && len(f.Values) == 0:
			add("%s: an enum needs values", label)
		case f.Type != "enum" && len(f.Values) > 0:
			add("%s: values are only for an enum", label)
		}
	}
	headings := map[string]bool{}
	for i, s := range t.Sections {
		label := fmt.Sprintf("section %q", s.Heading)
		switch {
		case s.Heading == "":
			label = fmt.Sprintf("sections[%d]", i)
			add("%s: heading is required", label)
		case headings[s.Heading]:
			add("%s: duplicate heading", label)
		}
		headings[s.Heading] = true
		if s.Kind != "" && s.Kind != KindChecklist {
			add("%s: kind must be checklist or absent, not %q", label, s.Kind)
		}
	}
	if len(t.Views) > 0 {
		seenIDs := map[string]bool{}
		counts := map[string]int{}
		for i, v := range t.Views {
			label := fmt.Sprintf("view %q", v.ID)
			switch {
			case strings.TrimSpace(v.ID) == "":
				label = fmt.Sprintf("views[%d]", i)
				add("%s: id is required", label)
			case seenIDs[v.ID]:
				add("%s: duplicate view id", label)
			default:
				seenIDs[v.ID] = true
			}
			if strings.TrimSpace(v.Label) == "" {
				add("%s: label is required", label)
			}
			if len(v.Sections) == 0 {
				add("%s: at least one section is required", label)
			}
			for _, name := range v.Sections {
				if headings[name] {
					counts[name]++
				} else {
					add("%s: section %q is not declared by the template", label, name)
				}
			}
		}
		for _, s := range t.Sections {
			switch counts[s.Heading] {
			case 0:
				add("section %q is not in any view", s.Heading)
			case 1:
			default:
				add("section %q appears in more than one view", s.Heading)
			}
		}
	}
	return errs
}
