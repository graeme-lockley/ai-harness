// Package cardfile reads and writes the card file: YAML frontmatter, then a markdown body
// (Conceptual: Card). The frontmatter holds the fixed header, the template's fields, and the
// read-only facts. Content is never judged here; only frontmatter that cannot be read is an
// error.
package cardfile

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Header keys, in the order a card file shows them.
const (
	KeyID        = "id"
	KeyTitle     = "title"
	KeyBoard     = "board"
	KeyTemplate  = "template"
	KeyPriority  = "priority"
	KeyCreatedBy = "created_by"
	KeyCreatedAt = "created_at"
	// KeyParent is the structural parent link; the store owns it and only the parent operation
	// changes it.
	KeyParent = "parent"
	// KeyFacts holds the coordinator's facts; it is never taken from a write.
	KeyFacts = "facts"
)

// HeaderKeys lists every header key in display order.
var HeaderKeys = []string{KeyID, KeyTitle, KeyBoard, KeyTemplate, KeyPriority, KeyCreatedBy, KeyCreatedAt, KeyParent}

// Reserved reports whether key belongs to the header or the facts, so a template may not
// declare it as a field.
func Reserved(key string) bool {
	if key == KeyFacts {
		return true
	}
	for _, k := range HeaderKeys {
		if k == key {
			return true
		}
	}
	return false
}

// Card priorities.
const (
	PriorityHigh   = "high"
	PriorityNormal = "normal"
)

// SyntaxError is frontmatter that cannot be read, so header, fields and body cannot be told
// apart.
type SyntaxError struct{ Msg string }

func (e *SyntaxError) Error() string { return "frontmatter is not valid YAML: " + e.Msg }

// Header is the fixed part of every card.
type Header struct {
	ID        string
	Title     string
	Board     string
	Template  string
	Priority  string
	CreatedBy string
	CreatedAt string
	ParentID  string
}

// Card is a whole card: header, fields, facts and body.
type Card struct {
	Header
	Fields map[string]any
	Facts  map[string]any
	Body   string
}

const delim = "---\n"

// SplitFront separates leading frontmatter from the body. A file that does not start with
// `---` has no frontmatter and is all body.
func SplitFront(data []byte) (front []byte, body string, err error) {
	if !bytes.HasPrefix(data, []byte(delim)) {
		return nil, string(data), nil
	}
	rest := data[len(delim):]
	switch {
	case bytes.HasPrefix(rest, []byte(delim)):
		return nil, string(rest[len(delim):]), nil
	case bytes.Contains(rest, []byte("\n"+delim)):
		i := bytes.Index(rest, []byte("\n"+delim))
		return rest[:i+1], string(rest[i+1+len(delim):]), nil
	case bytes.HasSuffix(rest, []byte("\n---")):
		return rest[:len(rest)-len("---")], "", nil
	}
	return nil, "", &SyntaxError{Msg: "frontmatter has no closing ---"}
}

// Front is a card file's frontmatter as decoded YAML, together with the source bytes a caller
// that knows the template's field types can re-read as text.
//
// The zero Front behaves like an empty frontmatter.
type Front struct {
	m     map[string]any
	front []byte
}

// Parse splits a card file into its frontmatter and body. The frontmatter is decoded eagerly so
// invalid YAML is a *SyntaxError here, whatever the template later declares. Use Fields for the
// decoded map, or FieldsAs to keep declared text fields as their YAML source text.
func Parse(data []byte) (Front, string, error) {
	front, body, err := SplitFront(data)
	if err != nil {
		return Front{}, "", err
	}
	m := map[string]any{}
	if err := yaml.Unmarshal(front, &m); err != nil {
		fixed, ok := recoverPRTitle(front)
		if !ok {
			return Front{}, "", &SyntaxError{Msg: err.Error()}
		}
		m = map[string]any{}
		if retryErr := yaml.Unmarshal(fixed, &m); retryErr != nil {
			return Front{}, "", &SyntaxError{Msg: err.Error()}
		}
		front = fixed
	}
	if m == nil {
		m = map[string]any{}
	}
	for k, v := range m {
		m[k] = normalize(v)
	}
	return Front{m: m, front: front}, body, nil
}

var (
	prTitleLine       = regexp.MustCompile(`(?m)^pr_title:[ \t]+([^\r\n]+)$`)
	conventionalTitle = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*(\([^()\s]+\))?: \S.*$`)
)

// recoverPRTitle quotes one accidental-YAML shape: a top-level unquoted pr_title whose value
// is a Conventional Commits title. Every other byte is copied unchanged.
func recoverPRTitle(front []byte) ([]byte, bool) {
	loc := prTitleLine.FindSubmatchIndex(front)
	if loc == nil {
		return nil, false
	}
	value := strings.TrimRight(string(front[loc[2]:loc[3]]), " \t")
	if !conventionalTitle.MatchString(value) {
		return nil, false
	}
	fixed := make([]byte, 0, len(front)+len(value)+2)
	fixed = append(fixed, front[:loc[2]]...)
	fixed = append(fixed, strconv.Quote(value)...)
	fixed = append(fixed, front[loc[3]:]...)
	return fixed, true
}

// Fields returns the decoded frontmatter map. Values keep the types YAML inferred for them.
func (f Front) Fields() map[string]any {
	if f.m == nil {
		return map[string]any{}
	}
	return f.m
}

// Title returns the trimmed string form of the header title, or "" when it is absent or null.
// This matches Apply's stored title for scalar values such as numbers.
func (f Front) Title() string {
	v := f.Fields()[KeyTitle]
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// FieldsAs returns the frontmatter map with every key named in text kept as its YAML source text:
// a non-null scalar value, and every non-null scalar element of a sequence, is read as a string
// whatever YAML would have inferred. Nested mappings and sequences, explicit nulls and keys not
// named in text keep the decoded value. Each call re-reads the frontmatter bytes, so Front is
// never mutated and repeated calls agree.
func (f Front) FieldsAs(text map[string]bool) map[string]any {
	var doc yaml.Node
	// Parse already accepted these bytes, so re-reading them cannot fail.
	_ = yaml.Unmarshal(f.front, &doc)
	if len(doc.Content) > 0 && doc.Content[0].Kind == yaml.MappingNode {
		root := doc.Content[0]
		for i := 0; i+1 < len(root.Content); i += 2 {
			if !text[root.Content[i].Value] {
				continue
			}
			retagText(root.Content[i+1])
		}
	}
	m := map[string]any{}
	// Re-tagging a scalar as text only gives its string form, so decoding cannot fail.
	_ = doc.Decode(&m)
	if m == nil {
		m = map[string]any{}
	}
	for k, v := range m {
		m[k] = normalize(v)
	}
	return m
}

// retagText marks a field's value as text: a non-null scalar itself, or each non-null scalar
// element of a sequence. Nested values and explicit nulls are left as they are.
func retagText(v *yaml.Node) {
	switch v.Kind {
	case yaml.ScalarNode:
		if v.Tag != "!!null" {
			v.Tag = "!!str"
		}
	case yaml.SequenceNode:
		for _, e := range v.Content {
			if e.Kind == yaml.ScalarNode && e.Tag != "!!null" {
				e.Tag = "!!str"
			}
		}
	}
}

// normalize turns YAML maps with non-string keys into string-keyed maps, and NaN or infinite
// numbers into strings, so every value can be stored as JSON.
func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			t[k] = normalize(e)
		}
		return t
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[fmt.Sprint(k)] = normalize(e)
		}
		return out
	case []any:
		for i, e := range t {
			t[i] = normalize(e)
		}
		return t
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return strconv.FormatFloat(t, 'g', -1, 64)
		}
	}
	return v
}

// Apply lays supplied frontmatter over base. The fixed keys (id, board, template, created_by,
// created_at) and facts always keep base's values; a supplied value that differs is reported in
// notes. title is taken when supplied, and a null title clears it; priority is taken when
// supplied, but one other than high or normal keeps base's. Every other key is a field.
func Apply(base Header, front map[string]any) (Header, map[string]any, []string) {
	h := base
	fields := map[string]any{}
	var notes []string
	fixed := map[string]string{
		KeyID: base.ID, KeyBoard: base.Board, KeyTemplate: base.Template,
		KeyCreatedBy: base.CreatedBy, KeyCreatedAt: base.CreatedAt, KeyParent: base.ParentID,
	}
	keys := make([]string, 0, len(front))
	for k := range front {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := front[k]
		if kept, ok := fixed[k]; ok {
			if fmt.Sprint(v) != kept {
				notes = append(notes, fmt.Sprintf("`%s` is set by the harness; kept %q", k, kept))
			}
			continue
		}
		switch k {
		case KeyFacts:
			notes = append(notes, "`facts` are recorded by the coordinator; ignored")
		case KeyTitle:
			if v == nil {
				h.Title = ""
			} else {
				h.Title = fmt.Sprint(v)
			}
		case KeyPriority:
			if p := fmt.Sprint(v); p == PriorityHigh || p == PriorityNormal {
				h.Priority = p
			} else {
				notes = append(notes, fmt.Sprintf("`priority` must be high or normal, not %q; kept %q", p, base.Priority))
			}
		default:
			fields[k] = v
		}
	}
	return h, fields, notes
}

// Render writes the card file. Fields named in fieldOrder come first, in that order, then the
// rest sorted by name. Facts are shown only when there are some.
func Render(c Card, fieldOrder []string) []byte {
	doc := &yaml.Node{Kind: yaml.MappingNode}
	add := func(k string, v any) {
		var vn yaml.Node
		// Values come from parsed YAML or stored JSON, so they always encode.
		_ = vn.Encode(v)
		doc.Content = append(doc.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &vn)
	}
	header := map[string]string{
		KeyID: c.ID, KeyTitle: c.Title, KeyBoard: c.Board, KeyTemplate: c.Template,
		KeyPriority: c.Priority, KeyCreatedBy: c.CreatedBy, KeyCreatedAt: c.CreatedAt,
		KeyParent: c.ParentID,
	}
	for _, k := range HeaderKeys {
		if k == KeyParent && header[k] == "" {
			continue
		}
		add(k, header[k])
	}
	done := map[string]bool{}
	for _, k := range fieldOrder {
		if v, ok := c.Fields[k]; ok && !done[k] {
			add(k, v)
			done[k] = true
		}
	}
	var rest []string
	for k := range c.Fields {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		add(k, c.Fields[k])
	}
	if len(c.Facts) > 0 {
		add(KeyFacts, c.Facts)
	}
	var buf strings.Builder
	buf.WriteString(delim)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(doc)
	_ = enc.Close()
	buf.WriteString(delim)
	buf.WriteString(c.Body)
	return []byte(buf.String())
}
