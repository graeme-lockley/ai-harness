// Package board parses and validates a project's definitions: `.ai-harness/harness.yaml` and
// `.ai-harness/boards/<id>.board.yaml` (Conceptual: Board definition, Project config).
// Unknown keys are errors, so a typo cannot silently change a board.
package board

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// ProjectConfig is `.ai-harness/harness.yaml`.
type ProjectConfig struct {
	Integration string     `yaml:"integration"`
	Boards      []BoardRef `yaml:"boards"`
}

// BoardRef lists one board the project serves. A higher priority is served first.
type BoardRef struct {
	ID       string `yaml:"id"`
	Priority int    `yaml:"priority"`
}

// Board is one `<id>.board.yaml`.
type Board struct {
	ID      string   `yaml:"id"`
	Version int      `yaml:"version"`
	Entry   string   `yaml:"entry"`
	Columns []Column `yaml:"columns"`
}

// Column is one position on a board.
type Column struct {
	ID          string   `yaml:"id"`
	Description string   `yaml:"description"`
	WIP         *WIP     `yaml:"wip"`
	Action      *Action  `yaml:"action"`
	Gates       []Gate   `yaml:"gates"`
	Publish     *Publish `yaml:"publish"`
	Next        []Next   `yaml:"next"`
	// Rework declares where an exhausted failure goes instead of failing in place.
	Rework *Rework `yaml:"rework"`
	// Wait names the card list fields whose dependencies must be published before a ready card
	// starts in this column (parsed from `wait.published`).
	Wait []string `yaml:"-"`
}

// Rework is a column's bounded way back to a column that can fix the failure.
type Rework struct {
	Column       string `yaml:"column"`
	Limit        int    `yaml:"limit"`
	limitSet     bool
	invalidLimit string
}

// UnmarshalYAML records whether limit was given so validation can reject an explicit limit: 0
// while keeping the default of 1, and reports unknown keys that KnownFields cannot see once a
// custom unmarshaler owns the mapping.
func (r *Rework) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: rework must be a mapping", node.Line)
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, val := node.Content[i], node.Content[i+1]
		switch key.Value {
		case "column":
			if err := val.Decode(&r.Column); err != nil {
				return err
			}
		case "limit":
			r.limitSet = true
			if err := val.Decode(&r.Limit); err != nil {
				r.invalidLimit = val.Value
				r.Limit = 0
			}
		default:
			return fmt.Errorf("line %d: field %s not found in type board.Rework", key.Line, key.Value)
		}
	}
	return nil
}

// WIP is a column's limit: a positive integer, or `unlimited`.
type WIP struct {
	Limit     int
	Unlimited bool
	invalid   string
}

// UnmarshalYAML records the raw value; validation reports anything that is not a positive
// integer or `unlimited`, so every problem in a board is reported together.
func (w *WIP) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Value == "unlimited" {
		w.Unlimited = true
		return nil
	}
	if node.Decode(&w.Limit) != nil || w.Limit < 1 {
		w.invalid = node.Value
	}
	return nil
}

// Action is the work performed at a column.
type Action struct {
	Type        string       `yaml:"type"`
	Description string       `yaml:"description"`
	Prompt      string       `yaml:"prompt"`
	Run         string       `yaml:"run"`
	Budget      string       `yaml:"budget"`
	Timeout     string       `yaml:"timeout"`
	Attempts    int          `yaml:"attempts"`
	Escalation  []Escalation `yaml:"escalation"`
}

// Escalation is one rung of an agent action's model ladder.
type Escalation struct {
	Attempts    int    `yaml:"attempts"`
	Model       string `yaml:"model"`
	Description string `yaml:"description"`
}

// Gate is an executable acceptance criterion.
type Gate struct {
	ID          string `yaml:"id"`
	Type        string `yaml:"type"`
	Description string `yaml:"description"`
	Run         string `yaml:"run"`
	Timeout     string `yaml:"timeout"`
	Model       string `yaml:"model"`
	Prompt      string `yaml:"prompt"`
	// Require is what a `card` gate demands of the card.
	Require *Require `yaml:"require"`
}

// Require names the template fields, sections and checklist sections a `card` gate checks,
// the header keys it requires, the list fields whose named cards must be closed, the list
// fields whose entries must resolve to exactly one existing card, and whether every child of
// the card must be closed.
type Require struct {
	Fields         []string `yaml:"fields" json:"fields"`
	Sections       []string `yaml:"sections" json:"sections"`
	Checklists     []string `yaml:"checklists" json:"checklists"`
	Header         []string `yaml:"header" json:"header"`
	Closed         []string `yaml:"closed" json:"closed"`
	Resolved       []string `yaml:"resolved" json:"resolved"`
	ChildrenClosed bool     `yaml:"children_closed" json:"children_closed"`
}

// Publish turns done into published.
type Publish struct {
	Type        string `yaml:"type"`
	Description string `yaml:"description"`
	Run         string `yaml:"run"`
	Timeout     string `yaml:"timeout"`
	Prompt      string `yaml:"prompt"`
}

// Next is one successor row; When is a predicate, not yet interpreted.
type Next struct {
	Column string `yaml:"column"`
	When   string `yaml:"when"`
}

// Closed and Stranded are the holding columns every board has; boards may not declare them.
const (
	Closed   = "closed"
	Stranded = "stranded"
)

var (
	actionTypes  = set("human", "agent", "command")
	gateTypes    = set("command", "human", "llm", "card")
	publishTypes = set("keep", "land", "command", "agent", "human")
	integrations = set("branch", "main")
)

func set(vs ...string) map[string]bool {
	m := map[string]bool{}
	for _, v := range vs {
		m[v] = true
	}
	return m
}

// Loaded is one listed board and the problems found with it. Board is partial when invalid.
type Loaded struct {
	Ref    BoardRef
	Board  Board
	Errors []string
}

// Valid reports whether the board has no problems.
func (l Loaded) Valid() bool { return len(l.Errors) == 0 }

// LoadProject reads harness.yaml and every board it lists from repoDir, ordered by priority
// (highest first, then declaration order). A bad board is reported in its Loaded; the error is
// only for a missing or invalid harness.yaml.
func LoadProject(repoDir string) (ProjectConfig, []Loaded, error) {
	dir := filepath.Join(repoDir, ".ai-harness")
	data, err := os.ReadFile(filepath.Join(dir, "harness.yaml"))
	if err != nil {
		return ProjectConfig{}, nil, fmt.Errorf("read harness.yaml: %w", err)
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return ProjectConfig{}, nil, err
	}
	refs := append([]BoardRef(nil), cfg.Boards...)
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Priority > refs[j].Priority })

	loaded := make([]Loaded, 0, len(refs))
	for _, ref := range refs {
		name := ref.ID + ".board.yaml"
		data, err := os.ReadFile(filepath.Join(dir, "boards", name))
		if err != nil {
			loaded = append(loaded, Loaded{Ref: ref, Board: Board{ID: ref.ID}, Errors: []string{"read boards/" + name + ": " + rootCause(err)}})
			continue
		}
		b, errs := ParseBoard(ref.ID, data)
		if cfg.Integration != "branch" {
			for _, c := range b.Columns {
				if c.Publish != nil && c.Publish.Type == Land {
					errs = append(errs, fmt.Sprintf("columns.%s.publish: land needs integration: branch", c.ID))
				}
			}
		}
		loaded = append(loaded, Loaded{Ref: ref, Board: b, Errors: errs})
	}
	return cfg, loaded, nil
}

func rootCause(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// ParseConfig decodes and validates harness.yaml.
func ParseConfig(data []byte) (ProjectConfig, error) {
	var cfg ProjectConfig
	if err := decode(data, &cfg); err != nil {
		return ProjectConfig{}, fmt.Errorf("harness.yaml: %w", err)
	}
	var errs []string
	if !integrations[cfg.Integration] {
		errs = append(errs, fmt.Sprintf("integration must be branch or main, not %q", cfg.Integration))
	}
	if len(cfg.Boards) == 0 {
		errs = append(errs, "boards must list at least one board")
	}
	seen := map[string]bool{}
	for i, ref := range cfg.Boards {
		switch {
		case ref.ID == "":
			errs = append(errs, fmt.Sprintf("boards[%d]: id is required", i))
		case seen[ref.ID]:
			errs = append(errs, fmt.Sprintf("boards[%d]: duplicate board id %q", i, ref.ID))
		}
		seen[ref.ID] = true
	}
	if len(errs) > 0 {
		return ProjectConfig{}, fmt.Errorf("harness.yaml: %s", strings.Join(errs, "; "))
	}
	return cfg, nil
}

// columnWait is the `wait` mapping in a board file.
type columnWait struct {
	Published []string `yaml:"published"`
}

// columnWire carries a column's inline fields plus its wait mapping, which Column exposes as
// the parsed Wait list.
type columnWire struct {
	Column `yaml:",inline"`
	Wait   *columnWait `yaml:"wait"`
}

// boardWire is the board file shape before the wait mapping is flattened onto each column.
type boardWire struct {
	ID      string       `yaml:"id"`
	Version int          `yaml:"version"`
	Entry   string       `yaml:"entry"`
	Columns []columnWire `yaml:"columns"`
}

// ParseBoard decodes and validates one board whose file name is `<wantID>.board.yaml`.
func ParseBoard(wantID string, data []byte) (Board, []string) {
	var wire boardWire
	if err := decode(data, &wire); err != nil {
		return Board{ID: wantID}, []string{err.Error()}
	}
	b := Board{ID: wire.ID, Version: wire.Version, Entry: wire.Entry, Columns: make([]Column, len(wire.Columns))}
	for i, cw := range wire.Columns {
		b.Columns[i] = cw.Column
		if cw.Wait != nil {
			b.Columns[i].Wait = append([]string{}, cw.Wait.Published...)
		}
	}
	return b, validate(b, wantID)
}

func decode(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("file is empty")
		}
		return err
	}
	return nil
}

func validate(b Board, wantID string) []string {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	if b.ID != wantID {
		add("id %q does not match the file name %s.board.yaml", b.ID, wantID)
	}
	if b.Version != 1 {
		add("version must be 1, not %d", b.Version)
	}
	if len(b.Columns) == 0 {
		add("at least one column is required")
	}

	ids := map[string]bool{}
	for i, c := range b.Columns {
		label := fmt.Sprintf("column %q", c.ID)
		switch {
		case c.ID == "":
			label = fmt.Sprintf("columns[%d]", i)
			add("%s: id is required", label)
		case c.ID == Closed || c.ID == Stranded:
			add("%s: %s is a reserved holding column", label, c.ID)
		case ids[c.ID]:
			add("%s: duplicate column id", label)
		}
		ids[c.ID] = true

		switch {
		case c.WIP == nil && c.Action != nil:
			add("%s: wip is required when the column has an action", label)
		case c.WIP != nil && c.WIP.invalid != "":
			add("%s: wip must be a positive integer or unlimited, not %q", label, c.WIP.invalid)
		}
		if c.Action != nil {
			if !actionTypes[c.Action.Type] {
				add("%s: action type must be human, agent or command, not %q", label, c.Action.Type)
			}
			if c.Action.Attempts < 0 {
				add("%s: action attempts must not be negative", label)
			}
			step(add, label+": action", c.Action.Type, c.Action.Run, c.Action.Timeout)
			agent(add, label+": action", *c.Action)
		}
		gates := map[string]bool{}
		for j, g := range c.Gates {
			switch {
			case g.ID == "":
				add("%s: gates[%d]: id is required", label, j)
			case g.ID == ActionStep:
				add("%s: gate id %q is reserved for the column's action", label, g.ID)
			case gates[g.ID]:
				add("%s: duplicate gate id %q", label, g.ID)
			}
			gates[g.ID] = true
			if !gateTypes[g.Type] {
				add("%s: gate %q type must be command, human, llm or card, not %q", label, g.ID, g.Type)
			}
			step(add, fmt.Sprintf("%s: gate %q", label, g.ID), g.Type, g.Run, g.Timeout)
			require(add, fmt.Sprintf("%s: gate %q", label, g.ID), g)
		}
		if c.Publish != nil {
			if !publishTypes[c.Publish.Type] {
				add("%s: publish type must be keep, land, command, agent or human, not %q", label, c.Publish.Type)
			}
			step(add, label+": publish", c.Publish.Type, c.Publish.Run, c.Publish.Timeout)
		}
		if c.Wait != nil {
			if len(c.Wait) == 0 {
				add("%s: wait.published must list at least one field", label)
			}
			seen := map[string]bool{}
			for _, n := range c.Wait {
				switch {
				case strings.TrimSpace(n) == "":
					add("%s: wait.published: a name is empty", label)
				case seen[n]:
					add("%s: wait.published: %q is listed twice", label, n)
				}
				seen[n] = true
			}
		}
	}

	if !ids[b.Entry] || b.Entry == Closed || b.Entry == Stranded {
		add("entry %q is not a column of this board", b.Entry)
	}
	for _, c := range b.Columns {
		for _, n := range c.Next {
			if n.Column != Closed && !ids[n.Column] {
				add("column %q: next column %q does not exist", c.ID, n.Column)
			}
		}
		if r := c.Rework; r != nil {
			switch {
			case r.Column == c.ID:
				add("column %q: rework column must not be itself", c.ID)
			case r.Column == Closed || r.Column == Stranded:
				add("column %q: rework column %q is a holding column", c.ID, r.Column)
			case !ids[r.Column]:
				add("column %q: rework column %q does not exist", c.ID, r.Column)
			}
			switch {
			case r.invalidLimit != "":
				add("column %q: rework limit must be a positive integer, not %q", c.ID, r.invalidLimit)
			case r.limitSet && r.Limit < 1:
				add("column %q: rework limit must be at least 1, not %d", c.ID, r.Limit)
			}
		}
	}
	return errs
}

// require checks a gate's `require`: a `card` gate needs at least one requirement, no list
// repeats a name, and no other gate has one.
func require(add func(string, ...any), label string, g Gate) {
	switch {
	case g.Type != Card && g.Require != nil:
		add("%s: require is only for a card gate", label)
		return
	case g.Type != Card:
		return
	case g.Require == nil || (len(g.Require.Fields)+len(g.Require.Sections)+len(g.Require.Checklists)+len(g.Require.Header)+len(g.Require.Closed)+len(g.Require.Resolved) == 0 && !g.Require.ChildrenClosed):
		add("%s: a card gate needs require with at least one field, section, checklist, header, closed, resolved or children_closed requirement", label)
		return
	}
	lists := []struct {
		kind  string
		names []string
	}{{"fields", g.Require.Fields}, {"sections", g.Require.Sections}, {"checklists", g.Require.Checklists}, {"header", g.Require.Header}, {"closed", g.Require.Closed}, {"resolved", g.Require.Resolved}}
	for _, l := range lists {
		seen := map[string]bool{}
		for _, n := range l.names {
			switch {
			case strings.TrimSpace(n) == "":
				add("%s: require %s: a name is empty", label, l.kind)
			case seen[n]:
				add("%s: require %s: %q is listed twice", label, l.kind, n)
			}
			seen[n] = true
		}
	}
	for _, n := range g.Require.Header {
		if strings.TrimSpace(n) != "" && n != "title" {
			add(`%s: require header: only "title" can be required`, label)
		}
	}
}

// agent checks what an agent action needs: a prompt, a budget that is a positive Go duration
// when given, and a model on every escalation rung.
func agent(add func(string, ...any), label string, a Action) {
	if a.Type != Agent {
		return
	}
	if strings.TrimSpace(a.Prompt) == "" {
		add("%s: an agent needs prompt", label)
	}
	if a.Budget != "" {
		if d, err := time.ParseDuration(a.Budget); err != nil || d <= 0 {
			add("%s: budget must be a positive duration such as 45m, not %q", label, a.Budget)
		}
	}
	for i, e := range a.Escalation {
		if strings.TrimSpace(e.Model) == "" {
			add("%s: escalation[%d]: model is required", label, i)
		}
		if e.Attempts < 0 {
			add("%s: escalation[%d]: attempts must not be negative", label, i)
		}
	}
}

// step checks what a command step needs: a command to run and, when given, a timeout that is
// a positive Go duration such as `90s` or `10m`.
func step(add func(string, ...any), label, typ, run, timeout string) {
	if typ == "command" && strings.TrimSpace(run) == "" {
		add("%s: a command needs run", label)
	}
	if timeout != "" {
		if d, err := time.ParseDuration(timeout); err != nil || d <= 0 {
			add("%s: timeout must be a positive duration such as 10m, not %q", label, timeout)
		}
	}
}
