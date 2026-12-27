// Package requirements checks a card against what its column's `card` gates demand (Conceptual:
// Working with requirements). The coordinator runs the check in-process; `harness card check`
// runs the same check in a workspace from `$HARNESS_REQUIREMENTS` and `$HARNESS_CARD` alone, so
// nothing here needs the server or the board.
package requirements

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/template"
)

// Requirements is what a column's `card` gates demand, with the card template's declaration of
// every name. It is the JSON written to `$HARNESS_REQUIREMENTS`.
type Requirements struct {
	Template string `json:"template"`
	// Problem says why the template cannot be checked against: it is not defined or has errors.
	Problem string `json:"template_problem,omitempty"`
	Gates   []Gate `json:"gates"`
	// Unmet is what the column's last failed `card` gate reported, for the retry.
	Unmet []string `json:"unmet,omitempty"`
}

// Gate is one `card` gate's requirements.
type Gate struct {
	ID         string            `json:"id"`
	Fields     []Field           `json:"fields"`
	Sections   []RequiredSection `json:"sections"`
	Checklists []RequiredSection `json:"checklists"`
	// Header names the card header keys that must not be blank.
	Header []string `json:"header,omitempty"`
	// Closed names the list fields whose cards must be closed; Check does not evaluate them
	// because another card's state is not card content.
	Closed []Field `json:"closed,omitempty"`
	// Resolved names the list fields whose entries must resolve to exactly one existing card;
	// Check cannot resolve them without the board, so it only reports an undeclared name.
	Resolved []Field `json:"resolved,omitempty"`
}

// Field is a required field and its template declaration.
type Field struct {
	Name     string   `json:"name"`
	Declared bool     `json:"declared"`
	Type     string   `json:"type,omitempty"`
	Values   []string `json:"values,omitempty"`
	Guidance string   `json:"guidance,omitempty"`
}

// RequiredSection is a required section or checklist and its template declaration.
type RequiredSection struct {
	Heading   string `json:"heading"`
	Declared  bool   `json:"declared"`
	Checklist bool   `json:"checklist,omitempty"`
	Guidance  string `json:"guidance,omitempty"`
}

// For builds the requirements of col's `card` gates for a card whose template is id; found
// says whether the project has that template.
func For(col board.Column, id string, tmpl template.Loaded, found bool) Requirements {
	r := Requirements{Template: id, Gates: []Gate{}}
	switch {
	case !found:
		r.Problem = fmt.Sprintf("template %q is not defined", id)
	case !tmpl.Valid():
		r.Problem = fmt.Sprintf("template %q has errors", id)
	}
	for _, g := range col.CardGates() {
		gate := Gate{ID: g.ID, Fields: []Field{}, Sections: []RequiredSection{}, Checklists: []RequiredSection{}}
		for _, name := range g.Require.Fields {
			gate.Fields = append(gate.Fields, field(tmpl.Template, name))
		}
		for _, heading := range g.Require.Sections {
			gate.Sections = append(gate.Sections, section(tmpl.Template, heading))
		}
		for _, heading := range g.Require.Checklists {
			gate.Checklists = append(gate.Checklists, section(tmpl.Template, heading))
		}
		if len(g.Require.Header) > 0 {
			gate.Header = append([]string(nil), g.Require.Header...)
		}
		for _, name := range g.Require.Closed {
			gate.Closed = append(gate.Closed, field(tmpl.Template, name))
		}
		for _, name := range g.Require.Resolved {
			gate.Resolved = append(gate.Resolved, field(tmpl.Template, name))
		}
		r.Gates = append(r.Gates, gate)
	}
	return r
}

func field(t template.Template, name string) Field {
	for _, f := range t.Fields {
		if f.Name == name {
			return Field{Name: name, Declared: true, Type: f.Type, Values: f.Values, Guidance: f.Guidance}
		}
	}
	return Field{Name: name}
}

func section(t template.Template, heading string) RequiredSection {
	for _, s := range t.Sections {
		if s.Heading == heading {
			return RequiredSection{Heading: heading, Declared: true, Checklist: s.Kind == template.KindChecklist, Guidance: s.Guidance}
		}
	}
	return RequiredSection{Heading: heading}
}

// Gate finds the gate with id.
func (r Requirements) Gate(id string) (Gate, bool) {
	for _, g := range r.Gates {
		if g.ID == id {
			return g, true
		}
	}
	return Gate{}, false
}

// Check lists every requirement of g that a card with these fields, body and title does not meet.
func (r Requirements) Check(g Gate, fields map[string]any, body, title string) []string {
	if r.Problem != "" {
		return []string{r.Problem}
	}
	var unmet []string
	if slices.Contains(g.Header, "title") && strings.TrimSpace(title) == "" {
		unmet = append(unmet, "title: missing")
	}
	for _, f := range g.Fields {
		if u := r.checkField(f, fields[f.Name]); u != "" {
			unmet = append(unmet, u)
		}
	}
	parts := sections(body)
	for _, s := range g.Sections {
		lines, ok := parts[s.Heading]
		switch {
		case !s.Declared:
			unmet = append(unmet, fmt.Sprintf("section %q is not declared by template %q", s.Heading, r.Template))
		case !ok:
			unmet = append(unmet, fmt.Sprintf("section %q is missing", s.Heading))
		case !slices.ContainsFunc(lines, func(l string) bool { return !placeholder(l) }):
			unmet = append(unmet, fmt.Sprintf("section %q is empty", s.Heading))
		}
	}
	for _, s := range g.Checklists {
		lines, ok := parts[s.Heading]
		switch {
		case !s.Declared:
			unmet = append(unmet, fmt.Sprintf("checklist %q is not declared by template %q", s.Heading, r.Template))
		case !s.Checklist:
			unmet = append(unmet, fmt.Sprintf("section %q is not a checklist in template %q", s.Heading, r.Template))
		case !ok:
			unmet = append(unmet, fmt.Sprintf("checklist %q is missing", s.Heading))
		default:
			if u := checklist(s.Heading, lines); u != "" {
				unmet = append(unmet, u)
			}
		}
	}
	for _, f := range g.Resolved {
		if !f.Declared {
			unmet = append(unmet, fmt.Sprintf("field %q is not declared by template %q", f.Name, r.Template))
		}
	}
	return unmet
}

// CheckAll checks every gate, writing each unmet requirement as `<gate>: <requirement>`.
func (r Requirements) CheckAll(fields map[string]any, body, title string) []string {
	var unmet []string
	for _, g := range r.Gates {
		for _, u := range r.Check(g, fields, body, title) {
			unmet = append(unmet, g.ID+": "+u)
		}
	}
	return unmet
}

func (r Requirements) checkField(f Field, v any) string {
	if !f.Declared {
		return fmt.Sprintf("field %q is not declared by template %q", f.Name, r.Template)
	}
	if v == nil {
		return fmt.Sprintf("field %q is missing", f.Name)
	}
	s, isString := v.(string)
	switch f.Type {
	case "string":
		if !isString || strings.TrimSpace(s) == "" {
			return fmt.Sprintf("field %q must be non-empty text, not %s", f.Name, describe(v))
		}
	case "url":
		if u, err := url.Parse(s); !isString || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Sprintf("field %q must be an http or https URL, not %s", f.Name, describe(v))
		}
	case "enum":
		if !isString || !slices.Contains(f.Values, s) {
			return fmt.Sprintf("field %q must be one of %s, not %s", f.Name, strings.Join(f.Values, ", "), describe(v))
		}
	case "list":
		items, ok := v.([]any)
		if !ok || len(items) == 0 || slices.ContainsFunc(items, func(i any) bool { t, ok := i.(string); return !ok || strings.TrimSpace(t) == "" }) {
			return fmt.Sprintf("field %q must be a non-empty list of text, not %s", f.Name, describe(v))
		}
	case "bool":
		if _, ok := v.(bool); !ok {
			return fmt.Sprintf("field %q must be true or false, not %s", f.Name, describe(v))
		}
	}
	return ""
}

// describe writes a found value briefly.
func describe(v any) string {
	s := fmt.Sprintf("%v", v)
	if len([]rune(s)) > 40 {
		s = string([]rune(s)[:40]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

// Section returns the trimmed body of the first `## heading` section of body, or "" when body
// has no such section.
func Section(body, heading string) string {
	lines, ok := sections(body)[heading]
	if !ok {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// sections splits a body into its `## ` sections, keyed by exact heading text. The first
// section with a heading wins; lines before the first heading belong to none.
func sections(body string) map[string][]string {
	out := map[string][]string{}
	current, in := "", false
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") {
			current = strings.TrimSpace(line[3:])
			_, seen := out[current]
			in = !seen
			if in {
				out[current] = []string{}
			}
			continue
		}
		if in {
			out[current] = append(out[current], line)
		}
	}
	return out
}

var (
	marker = regexp.MustCompile(`^(?:[-*+]\s+)?(?:\[[ xX]\]\s*)?`)
	item   = regexp.MustCompile(`^\s*[-*+]\s+\[([ xX])\]`)
)

// placeholder reports whether a line says nothing: blank, or only `…`/`...` after an optional
// list or checkbox marker, as a template's skeleton leaves it.
func placeholder(line string) bool {
	rest := strings.TrimSpace(marker.ReplaceAllString(strings.TrimSpace(line), ""))
	return rest == "" || rest == "…" || rest == "..."
}

// checklist says what is unmet in a checklist section: no items, or boxes not ticked.
func checklist(heading string, lines []string) string {
	total, open := 0, 0
	for _, l := range lines {
		m := item.FindStringSubmatch(l)
		if m == nil || placeholder(l) {
			continue
		}
		total++
		if m[1] == " " {
			open++
		}
	}
	switch {
	case total == 0:
		return fmt.Sprintf("checklist %q has no items", heading)
	case open > 0:
		return fmt.Sprintf("checklist %q: %d of %d boxes not ticked", heading, open, total)
	}
	return ""
}
