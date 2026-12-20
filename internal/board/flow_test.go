package board

import (
	"reflect"
	"testing"
)

func TestColumnStepsAndRunnable(t *testing.T) {
	human, agent := &Action{Type: "human"}, &Action{Type: "agent"}
	cases := []struct {
		name     string
		col      Column
		steps    []string
		runnable bool
	}{
		{"empty", Column{}, nil, true},
		{"human action", Column{Action: human}, []string{ActionStep}, true},
		{"human action and gates", Column{Action: human, Gates: []Gate{{ID: "review", Type: "human"}, {ID: "sign", Type: "human"}}},
			[]string{ActionStep, "review", "sign"}, true},
		{"keep publish", Column{Action: human, Publish: &Publish{Type: "keep"}}, []string{ActionStep}, true},
		{"agent action", Column{Action: agent}, nil, false},
		{"command gate", Column{Action: human, Gates: []Gate{{ID: "unit", Type: "command"}}}, []string{ActionStep}, false},
		{"land publish", Column{Publish: &Publish{Type: "land"}}, nil, false},
	}
	for _, tc := range cases {
		if got := tc.col.Steps(); !reflect.DeepEqual(got, tc.steps) {
			t.Errorf("%s: steps = %v, want %v", tc.name, got, tc.steps)
		}
		if got := tc.col.Runnable(); got != tc.runnable {
			t.Errorf("%s: runnable = %v", tc.name, got)
		}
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
