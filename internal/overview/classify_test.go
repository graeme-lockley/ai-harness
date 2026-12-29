package overview_test

import (
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/overview"
)

func TestThresholds_Default(t *testing.T) {
	got := overview.DefaultThresholds()
	if got.MovedSeconds != 600 || got.StalledSeconds != 900 || got.SilentSeconds != 3600 {
		t.Fatalf("thresholds = %+v", got)
	}
	if overview.Moved != 10*time.Minute || overview.Stalled != 15*time.Minute || overview.Silent != time.Hour {
		t.Fatalf("constants = %v %v %v", overview.Moved, overview.Stalled, overview.Silent)
	}
}

func TestClassifyBoard_States(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name string
		in   overview.BoardInput
		want string
	}{
		{"frozen wins over everything", overview.BoardInput{Frozen: true, NeedsYou: true, HasRunning: true, HasActivity: true, LastActivity: now}, overview.StateFrozen},
		{"needs_you wins over working", overview.BoardInput{NeedsYou: true, HasRunning: true, HasActivity: true, LastActivity: now}, overview.StateNeedsYou},
		{"running is working", overview.BoardInput{HasRunning: true, HasActivity: true, LastActivity: now.Add(-overview.Silent)}, overview.StateWorking},
		{"recent activity younger than moved", overview.BoardInput{HasActivity: true, LastActivity: now.Add(-overview.Moved + time.Second)}, overview.StateWorking},
		{"no activity stays working", overview.BoardInput{}, overview.StateWorking},
		{"old activity without doing is silent", overview.BoardInput{HasActivity: true, LastActivity: now.Add(-overview.Silent)}, overview.StateSilent},
		{"old activity with doing is stalled", overview.BoardInput{HasActivity: true, Doing: true, LastActivity: now.Add(-overview.Silent)}, overview.StateStalled},
		{"ten minute boundary with doing is working", overview.BoardInput{HasActivity: true, Doing: true, LastActivity: now.Add(-overview.Moved)}, overview.StateWorking},
		{"fifteen minute boundary without doing is stalled", overview.BoardInput{HasActivity: true, LastActivity: now.Add(-overview.Stalled)}, overview.StateStalled},
		{"silent boundary without doing is silent", overview.BoardInput{HasActivity: true, LastActivity: now.Add(-overview.Silent)}, overview.StateSilent},
		{"remaining gap is working", overview.BoardInput{HasActivity: true, LastActivity: now.Add(-overview.Moved)}, overview.StateWorking},
	}
	for _, tc := range cases {
		tc.in.Now = now
		t.Run(tc.name, func(t *testing.T) {
			if got := overview.ClassifyBoard(tc.in); got != tc.want {
				t.Errorf("ClassifyBoard = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClassifyVerb_Precedence(t *testing.T) {
	human := board.Column{ID: "intake", Action: &board.Action{Type: board.Human}}
	workable := board.Column{ID: "build", Action: &board.Action{Type: board.Command}}
	delivering := board.Column{ID: "ship", Action: &board.Action{Type: board.Command}, Gates: []board.Gate{{ID: "kids", Type: board.Card, Require: &board.Require{ChildrenClosed: true}}}}
	notWorkable := board.Column{ID: "odd", Action: &board.Action{Type: "bogus"}}
	cases := []struct {
		name string
		in   overview.VerbInput
		want overview.CardVerb
	}{
		{"failed wins over running", overview.VerbInput{Column: human, SubColumn: "doing", Step: 0, Failed: true, Running: true, RunStep: "action", Waiting: true, ChildrenOpen: 2}, overview.CardVerb{Verb: overview.VerbFailed, Step: "0"}},
		{"running wins over awaiting human", overview.VerbInput{Column: human, SubColumn: "doing", Step: 0, Running: true, RunStep: "action", Waiting: true}, overview.CardVerb{Verb: overview.VerbRunning, Step: "action"}},
		{"running falls back to index", overview.VerbInput{Column: workable, Running: true, Step: 2}, overview.CardVerb{Verb: overview.VerbRunning, Step: "2"}},
		{"awaiting human", overview.VerbInput{Column: human, SubColumn: "doing", Step: 0, Waiting: true}, overview.CardVerb{Verb: overview.VerbAwaitingHuman, Step: "action"}},
		{"awaiting human gate", overview.VerbInput{Column: board.Column{Action: &board.Action{Type: board.Command}, Gates: []board.Gate{{ID: "review", Type: board.Human}}}, SubColumn: "doing", Step: 1}, overview.CardVerb{Verb: overview.VerbAwaitingHuman, Step: "review"}},
		{"human step only in doing", overview.VerbInput{Column: human, SubColumn: "ready", Step: 0, Waiting: true}, overview.CardVerb{Verb: overview.VerbWaitingOnDependency, Step: "0"}},
		{"non-workable column skips human", overview.VerbInput{Column: notWorkable, SubColumn: "doing", Step: 0}, overview.CardVerb{Verb: overview.VerbWaitingForSeat, Step: "0"}},
		{"missing step skips human", overview.VerbInput{Column: human, SubColumn: "doing", Step: 3}, overview.CardVerb{Verb: overview.VerbWaitingForSeat, Step: "3"}},
		{"negative step skips human", overview.VerbInput{Column: human, SubColumn: "doing", Step: -1}, overview.CardVerb{Verb: overview.VerbWaitingForSeat, Step: "-1"}},
		{"delivering wins over waiting", overview.VerbInput{Column: delivering, Step: 1, ChildrenOpen: 1, Waiting: true}, overview.CardVerb{Verb: overview.VerbDelivering, Step: "1"}},
		{"delivering needs open children", overview.VerbInput{Column: delivering, Step: 1, Waiting: true}, overview.CardVerb{Verb: overview.VerbWaitingOnDependency, Step: "1"}},
		{"waiting on dependency", overview.VerbInput{Column: workable, Step: 1, Waiting: true, ChildrenOpen: 2}, overview.CardVerb{Verb: overview.VerbWaitingOnDependency, Step: "1"}},
		{"fallback waits for seat", overview.VerbInput{Column: workable, Step: 1, ChildrenOpen: 2}, overview.CardVerb{Verb: overview.VerbWaitingForSeat, Step: "1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := overview.ClassifyVerb(tc.in); got != tc.want {
				t.Errorf("ClassifyVerb = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestClassifyColumn_Precedence(t *testing.T) {
	workable := board.Column{ID: "build", Action: &board.Action{Type: board.Agent}}
	notWorkable := board.Column{ID: "odd", Action: &board.Action{Type: "bogus"}}
	card := func(verb, sub string) overview.Card {
		return overview.Card{Verb: verb, SubColumn: sub}
	}
	cases := []struct {
		name  string
		col   board.Column
		cards []overview.Card
		want  string
	}{
		{"empty is idle", workable, nil, overview.ColumnStateIdle},
		{"failed beats all", workable, []overview.Card{
			card(overview.VerbRunning, "doing"),
			card(overview.VerbWaitingOnDependency, "ready"),
			card(overview.VerbAwaitingHuman, "doing"),
			card(overview.VerbFailed, "doing"),
		}, overview.ColumnStateBlocked},
		{"human beats waiting and running", workable, []overview.Card{
			card(overview.VerbRunning, "doing"),
			card(overview.VerbDelivering, "doing"),
			card(overview.VerbAwaitingHuman, "doing"),
		}, overview.ColumnStateHuman},
		{"waiting on dependency beats running", workable, []overview.Card{
			card(overview.VerbRunning, "doing"),
			card(overview.VerbWaitingOnDependency, "ready"),
		}, overview.ColumnStateWaiting},
		{"delivering is waiting", workable, []overview.Card{
			card(overview.VerbRunning, "doing"),
			card(overview.VerbDelivering, "doing"),
		}, overview.ColumnStateWaiting},
		{"doing waiting_for_seat in workable column is waiting", workable, []overview.Card{
			card(overview.VerbWaitingForSeat, "doing"),
		}, overview.ColumnStateWaiting},
		{"doing waiting_for_seat in non-workable column is idle", notWorkable, []overview.Card{
			card(overview.VerbWaitingForSeat, "doing"),
		}, overview.ColumnStateIdle},
		{"ready waiting_for_seat is idle", workable, []overview.Card{
			card(overview.VerbWaitingForSeat, "ready"),
		}, overview.ColumnStateIdle},
		{"done waiting_for_seat is idle", workable, []overview.Card{
			card(overview.VerbWaitingForSeat, "done"),
		}, overview.ColumnStateIdle},
		{"published waiting_for_seat is idle", workable, []overview.Card{
			card(overview.VerbWaitingForSeat, "published"),
		}, overview.ColumnStateIdle},
		{"running is ok in any sub-column", workable, []overview.Card{
			card(overview.VerbRunning, "ready"),
		}, overview.ColumnStateOK},
		{"ok beats idle", workable, []overview.Card{
			card(overview.VerbWaitingForSeat, "ready"),
			card(overview.VerbRunning, "doing"),
		}, overview.ColumnStateOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := overview.ClassifyColumn(tc.col, tc.cards); got != tc.want {
				t.Errorf("ClassifyColumn = %q, want %q", got, tc.want)
			}
		})
	}
}
