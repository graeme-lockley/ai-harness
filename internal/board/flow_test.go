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
		{"agent action", Column{Action: &Action{Type: "agent", Prompt: "p.md"}}, []Step{
			{Name: ActionStep, Kind: Agent, Prompt: "p.md", Timeout: DefaultBudget},
		}},
		{"agent action with budget and ladder", Column{Action: &Action{Type: "agent", Prompt: "p.md", Budget: "45m",
			Escalation: []Escalation{{Attempts: 3, Model: "cheap"}, {Attempts: 2, Model: "strong"}}}}, []Step{
			{Name: ActionStep, Kind: Agent, Prompt: "p.md", Timeout: 45 * time.Minute},
		}},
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

func TestStep_WaitsOnDeps(t *testing.T) {
	cases := []struct {
		name string
		step Step
		want bool
	}{
		{"card gate requiring closed cards", Step{Name: "dependencies", Kind: Card, Require: &Require{Closed: []string{"depends_on"}}}, true},
		{"card gate requiring only sections", Step{Name: "shape", Kind: Card, Require: &Require{Sections: []string{"Scope"}}}, false},
		{"card gate with no require", Step{Name: "shape", Kind: Card}, false},
		{"human step", Step{Name: ActionStep, Kind: Human}, false},
		{"command step", Step{Name: "unit", Kind: Command}, false},
	}
	for _, tc := range cases {
		if got := tc.step.WaitsOnDeps(); got != tc.want {
			t.Errorf("%s: WaitsOnDeps = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStep_WaitsOnChildren(t *testing.T) {
	cases := []struct {
		name string
		step Step
		want bool
	}{
		{"card gate requiring children closed", Step{Name: "children-closed", Kind: Card, Require: &Require{ChildrenClosed: true}}, true},
		{"card gate with children closed false", Step{Name: "children-closed", Kind: Card, Require: &Require{ChildrenClosed: false}}, false},
		{"card gate requiring closed cards", Step{Name: "dependencies", Kind: Card, Require: &Require{Closed: []string{"depends_on"}}}, false},
		{"card gate with no require", Step{Name: "shape", Kind: Card}, false},
		{"human step", Step{Name: ActionStep, Kind: Human}, false},
		{"command step", Step{Name: "unit", Kind: Command}, false},
	}
	for _, tc := range cases {
		if got := tc.step.WaitsOnChildren(); got != tc.want {
			t.Errorf("%s: WaitsOnChildren = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestColumnKinds(t *testing.T) {
	human, command, agent := &Action{Type: "human"}, &Action{Type: "command", Run: "x"}, &Action{Type: "agent", Prompt: "p.md"}
	cases := []struct {
		name                      string
		col                       Column
		workable, workspace, slot bool
	}{
		{"empty", Column{}, true, false, false},
		{"human", Column{Action: human, Publish: &Publish{Type: Keep}}, true, false, false},
		{"command action", Column{Action: command}, true, true, false},
		{"human with command gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: "command"}}}, true, true, false},
		{"command publish", Column{Action: human, Publish: &Publish{Type: "command", Run: "x"}}, true, true, false},
		{"agent action", Column{Action: agent}, true, true, true},
		{"agent action with land publish", Column{Action: agent, Publish: &Publish{Type: "land"}}, true, true, true},
		{"unknown action", Column{Action: &Action{Type: "robot"}}, false, false, false},
		{"llm gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: "llm"}}}, false, false, false},
		{"agent publish", Column{Publish: &Publish{Type: "agent"}}, false, false, false},
		{"land publish", Column{Publish: &Publish{Type: "land"}}, true, true, false},
		{"card gate", Column{Action: human, Gates: []Gate{{ID: "g", Type: Card}}}, true, false, false},
	}
	for _, tc := range cases {
		if got := tc.col.Workable(); got != tc.workable {
			t.Errorf("%s: workable = %v", tc.name, got)
		}
		if got := tc.col.NeedsWorkspace(); got != tc.workspace {
			t.Errorf("%s: needs workspace = %v", tc.name, got)
		}
		if got := tc.col.NeedsSlot(); got != tc.slot {
			t.Errorf("%s: needs slot = %v", tc.name, got)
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
	if s, ok := c.PublishStep(); !ok || s != (Step{Name: "publish", Kind: Command, Run: "ship", Timeout: time.Minute}) {
		t.Errorf("publish = %+v %v", s, ok)
	}
	if _, ok := (Column{Publish: &Publish{Type: "keep"}}).PublishStep(); ok {
		t.Error("keep is not a publish step")
	}
	land := Column{Publish: &Publish{Type: "land", Timeout: "2m"}}
	if s, ok := land.PublishStep(); !ok || s != (Step{Name: "publish", Kind: Land, Timeout: 2 * time.Minute}) {
		t.Errorf("land publish = %+v %v", s, ok)
	}
	if _, ok := (Column{}).PublishStep(); ok {
		t.Error("no publish is not a publish step")
	}
	if c.Attempts() != 3 || (Column{}).Attempts() != 1 || (Column{Action: &Action{Type: "human"}}).Attempts() != 1 {
		t.Error("attempts default to 1 and come from the action")
	}
	ladder := Column{Action: &Action{Type: "agent", Attempts: 9, Escalation: []Escalation{{Attempts: 3, Model: "cheap"}, {Attempts: 2, Model: "strong"}}}}
	if ladder.Attempts() != 5 {
		t.Errorf("attempts are the sum of the rungs: %d", ladder.Attempts())
	}
	if (Column{Action: &Action{Type: "agent", Attempts: 2, Escalation: []Escalation{{Model: "cheap"}, {Model: "strong"}}}}).Attempts() != 2 {
		t.Error("a rung without attempts counts as 1, and the action's attempts are ignored")
	}
	if (Column{Action: &Action{Type: "agent", Attempts: 4}}).Attempts() != 4 {
		t.Error("an agent without a ladder takes the action's attempts")
	}
	if (Column{Action: &Action{Type: "command", Attempts: 2, Escalation: []Escalation{{Attempts: 5, Model: "cheap"}}}}).Attempts() != 2 {
		t.Error("only an agent action climbs a ladder")
	}
}

func TestColumnModel(t *testing.T) {
	ladder := Column{Action: &Action{Type: "agent", Escalation: []Escalation{{Attempts: 2, Model: "cheap"}, {Model: "strong"}, {Attempts: 1, Model: "reasoning"}}}}
	want := []string{"cheap", "cheap", "strong", "reasoning"}
	for i, w := range want {
		if m, ok := ladder.Model(i + 1); !ok || m != w {
			t.Errorf("attempt %d: model %q %v, want %q", i+1, m, ok, w)
		}
	}
	if m, ok := ladder.Model(5); ok || m != "" {
		t.Errorf("past the end: %q %v", m, ok)
	}
	if m, ok := (Column{Action: &Action{Type: "agent"}}).Model(7); !ok || m != "" {
		t.Errorf("no ladder: %q %v", m, ok)
	}
	if m, ok := (Column{}).Model(1); !ok || m != "" {
		t.Errorf("no action: %q %v", m, ok)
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

func TestValidate_Agent(t *testing.T) {
	data := `id: build
version: 1
entry: a
columns:
  - id: a
    wip: 1
    action:
      type: agent
      budget: forever
      escalation:
        - { attempts: -1, model: " " }
  - id: b
    wip: 1
    action: { type: agent, prompt: p.md, budget: 45m, escalation: [{ attempts: 3, model: cheap }] }
`
	_, errs := ParseBoard("build", []byte(data))
	want := []string{
		`column "a": action: an agent needs prompt`,
		`column "a": action: budget must be a positive duration such as 45m, not "forever"`,
		`column "a": action: escalation[0]: model is required`,
		`column "a": action: escalation[0]: attempts must not be negative`,
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors =\n%v\nwant\n%v", errs, want)
	}
}
