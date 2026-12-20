package board

import (
	"reflect"
	"testing"
	"time"
)

func TestColumnSteps(t *testing.T) {
	human := &Action{Type: "human"}
	shape := &Require{Sections: []string{"Scope"}}
	cases := []struct {
		name  string
		col   Column
		steps []Step
	}{
		{"empty", Column{}, nil},
		{"human action", Column{Action: human}, []Step{{Name: ActionStep, Kind: Human, Timeout: DefaultTimeout}}},
		{"command action with timeout and gates", Column{
			Action: &Action{Type: "command", Run: "make", Timeout: "90s"},
			Gates:  []Gate{{ID: "unit", Type: "command", Run: "go test"}, {ID: "judge", Type: "llm"}, {ID: "sign", Type: "human"}},
		}, []Step{
			{Name: ActionStep, Kind: Command, Run: "make", Timeout: 90 * time.Second},
			{Name: "unit", Kind: Command, Run: "go test", Timeout: DefaultTimeout},
			{Name: "sign", Kind: Human, Timeout: DefaultTimeout},
		}},
		{"agent action is not a step", Column{Action: &Action{Type: "agent"}}, nil},
		{"card gate", Column{Action: human, Gates: []Gate{{ID: "shape", Type: "card", Require: shape}}}, []Step{
			{Name: ActionStep, Kind: Human, Timeout: DefaultTimeout},
			{Name: "shape", Kind: Card, Require: shape},
		}},
	}
	for _, tc := range cases {
		if got := tc.col.Steps(); !reflect.DeepEqual(got, tc.steps) {
			t.Errorf("%s: steps = %+v, want %+v", tc.name, got, tc.steps)
		}
	}
}

func TestColumnKinds(t *testing.T) {
	human, command, agent := &Action{Type: "human"}, &Action{Type: "command", Run: "x"}, &Action{Type: "agent"}
	cases := []struct {
		name                string
		col                 Column
		workable, workspace bool
	}{
		{"empty", Column{}, true, false},
		{"human", Column{Action: human, Publish: &Publish{Type: Keep}}, true, false},
		{"command action", Column{Action: command}, true, true},
		{"human with command gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: "command"}}}, true, true},
		{"command publish", Column{Action: human, Publish: &Publish{Type: "command", Run: "x"}}, true, true},
		{"agent action", Column{Action: agent}, false, false},
		{"llm gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: "llm"}}}, false, false},
		{"agent publish", Column{Publish: &Publish{Type: "agent"}}, false, false},
		{"land publish", Column{Publish: &Publish{Type: "land"}}, false, false},
		{"card gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: Card}}}, true, false},
	}
	for _, tc := range cases {
		if got := tc.col.Workable(); got != tc.workable {
			t.Errorf("%s: workable = %v", tc.name, got)
		}
		if got := tc.col.NeedsWorkspace(); got != tc.workspace {
			t.Errorf("%s: needs workspace = %v", tc.name, got)
		}
	}
}

func TestColumnCardGates(t *testing.T) {
	c := Column{Gates: []Gate{{ID: "a", Type: Card}, {ID: "u", Type: Command}, {ID: "b", Type: Card}}}
	if got := c.CardGates(); len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Errorf("card gates = %+v", got)
	}
	if (Column{}).CardGates() != nil {
		t.Error("a column without gates has no card gates")
	}
}

func TestColumnPublishAndAttempts(t *testing.T) {
	c := Column{Action: &Action{Type: "command", Attempts: 3}, Publish: &Publish{Type: "command", Run: "ship", Timeout: "1m"}}
	if s, ok := c.PublishCommand(); !ok || s != (Step{Name: "publish", Kind: Command, Run: "ship", Timeout: time.Minute}) {
		t.Errorf("publish = %+v %v", s, ok)
	}
	if _, ok := (Column{Publish: &Publish{Type: "keep"}}).PublishCommand(); ok {
		t.Error("keep is not a command publish")
	}
	if c.Attempts() != 3 || (Column{}).Attempts() != 1 || (Column{Action: &Action{Type: "human"}}).Attempts() != 1 {
		t.Error("attempts default to 1 and come from the action")
	}
}

func TestColumnOpen(t *testing.T) {
	cases := []struct {
		wip   *WIP
		total int
		open  bool
	}{
		{nil, 99, true},
		{&WIP{Unlimited: true}, 99, true},
		{&WIP{Limit: 2}, 1, true},
		{&WIP{Limit: 2}, 2, false},
	}
	for _, tc := range cases {
		if got := (Column{WIP: tc.wip}).Open(tc.total); got != tc.open {
			t.Errorf("wip %+v total %d: open = %v", tc.wip, tc.total, got)
		}
	}
}

func TestBoardNext(t *testing.T) {
	b := Board{Columns: []Column{
		{ID: "a"},
		{ID: "b", Next: []Next{{Column: "a", When: "facts.rework"}, {Column: "closed"}}},
		{ID: "c", Next: []Next{{Column: "a", When: "facts.rework"}}},
		{ID: "d"},
	}}
	for id, want := range map[string]string{"a": "b", "b": "closed", "c": "", "d": Closed, "x": ""} {
		if got := b.Next(id); got != want {
			t.Errorf("Next(%q) = %q, want %q", id, got, want)
		}
	}
	if _, i, ok := b.Column("c"); !ok || i != 2 {
		t.Errorf("Column(c) = %d %v", i, ok)
	}
}

func TestValidate_Steps(t *testing.T) {
	data := `id: build
version: 1
entry: a
columns:
  - id: a
    wip: 1
    action: { type: command, timeout: soon, attempts: -1 }
    gates:
      - { id: action, type: human }
      - { id: unit, type: command, run: "  ", timeout: 0s }
    publish: { type: command, timeout: 5m }
`
	_, errs := ParseBoard("build", []byte(data))
	want := []string{
		`column "a": action attempts must not be negative`,
		`column "a": action: a command needs run`,
		`column "a": action: timeout must be a positive duration such as 10m, not "soon"`,
		`column "a": gate id "action" is reserved for the column's action`,
		`column "a": gate "unit": a command needs run`,
		`column "a": gate "unit": timeout must be a positive duration such as 10m, not "0s"`,
		`column "a": publish: a command needs run`,
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors =\n%v\nwant\n%v", errs, want)
	}
}
