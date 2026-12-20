// Package cardfile reads and writes the card file: YAML frontmatter, then a markdown body
// (Conceptual: Card). The frontmatter holds the fixed header, the template's fields, and the
// read-only facts. Content is never judged here; only frontmatter that cannot be read is an
// error.
package cardfile

import (
	"bytes"
	"fmt"
	"math"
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
	// KeyFacts holds the coordinator's facts; it is never taken from a write.
	KeyFacts = "facts"
)

// HeaderKeys lists every header key in display order.
var HeaderKeys = []string{KeyID, KeyTitle, KeyBoard, KeyTemplate, KeyPriority, KeyCreatedBy, KeyCreatedAt}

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

// Parse splits a card file into its frontmatter keys and body.
func Parse(data []byte) (map[string]any, string, error) {
	front, body, err := SplitFront(data)
	if err != nil {
		return nil, "", err
	}
	m := map[string]any{}
	if err := yaml.Unmarshal(front, &m); err != nil {
		return nil, "", &SyntaxError{Msg: err.Error()}
	}
	if m == nil {
		m = map[string]any{}
	}
	for k, v := range m {
		m[k] = normalize(v)
	}
	return m, body, nil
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
// notes. title and priority are taken when supplied; a priority other than high or normal keeps
// base's. Every other key is a field.
func Apply(base Header, front map[string]any) (Header, map[string]any, []string) {
	h := base
	fields := map[string]any{}
	var notes []string
	fixed := map[string]string{
		KeyID: base.ID, KeyBoard: base.Board, KeyTemplate: base.Template,
		KeyCreatedBy: base.CreatedBy, KeyCreatedAt: base.CreatedAt,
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
			h.Title = fmt.Sprint(v)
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
	}
	for _, k := range HeaderKeys {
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
