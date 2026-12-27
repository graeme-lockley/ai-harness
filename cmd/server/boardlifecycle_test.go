package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/graeme-lockley/ai-harness/internal/boardstate"
)

type recordingBoardState struct {
	order    *[]string
	seeds    [][]boardstate.Key
	syncs    []boardstateSync
	seedErr  error
	syncErr  error
	seedCall int
	syncCall int
}

type boardstateSync struct {
	projectID string
	boardIDs  []string
}

func (s *recordingBoardState) Seed(_ context.Context, keys []boardstate.Key) error {
	s.seedCall++
	if s.order != nil {
		*s.order = append(*s.order, "state.seed")
	}
	s.seeds = append(s.seeds, append([]boardstate.Key(nil), keys...))
	return s.seedErr
}

func (s *recordingBoardState) Sync(_ context.Context, projectID string, boardIDs []string) error {
	s.syncCall++
	if s.order != nil {
		*s.order = append(*s.order, "state.sync")
	}
	s.syncs = append(s.syncs, boardstateSync{projectID: projectID, boardIDs: append([]string(nil), boardIDs...)})
	return s.syncErr
}

type recordingReconciler struct {
	order *[]string
	calls []boardstateSync
}

func (r *recordingReconciler) Reconcile(_ context.Context, projectID string, boardIDs []string) {
	if r.order != nil {
		*r.order = append(*r.order, "session.reconcile")
	}
	r.calls = append(r.calls, boardstateSync{projectID: projectID, boardIDs: append([]string(nil), boardIDs...)})
}

func TestBoardLifecycle_SeedDelegates(t *testing.T) {
	state := &recordingBoardState{}
	sessions := &recordingReconciler{}
	lc := boardLifecycle{state: state, sessions: sessions}
	keys := []boardstate.Key{{ProjectID: "p1", Board: "build"}, {ProjectID: "p2", Board: "plan"}}
	if err := lc.Seed(context.Background(), keys); err != nil {
		t.Fatal(err)
	}
	if state.seedCall != 1 || len(state.seeds) != 1 || !reflect.DeepEqual(state.seeds[0], keys) {
		t.Fatalf("state seed calls=%d seeds=%+v, want %+v", state.seedCall, state.seeds, keys)
	}
	if state.syncCall != 0 || len(sessions.calls) != 0 {
		t.Fatalf("Seed delegated sync=%d reconcile=%d", state.syncCall, len(sessions.calls))
	}
	seedErr := errors.New("seed boom")
	state.seedErr = seedErr
	if err := lc.Seed(context.Background(), keys); !errors.Is(err, seedErr) {
		t.Fatalf("Seed error = %v, want %v", err, seedErr)
	}
}

func TestBoardLifecycle_ReconcilesSessionsThenDelegates(t *testing.T) {
	var order []string
	state := &recordingBoardState{order: &order}
	sessions := &recordingReconciler{order: &order}
	lc := boardLifecycle{state: state, sessions: sessions}
	boards := []string{"build", "plan"}
	if err := lc.Sync(context.Background(), "p1", boards); err != nil {
		t.Fatal(err)
	}
	if want := []string{"session.reconcile", "state.sync"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	want := []boardstateSync{{projectID: "p1", boardIDs: boards}}
	if !reflect.DeepEqual(sessions.calls, want) || !reflect.DeepEqual(state.syncs, want) {
		t.Fatalf("calls: session=%+v state=%+v, want %+v", sessions.calls, state.syncs, want)
	}
}

func TestBoardLifecycle_PropagatesStateError(t *testing.T) {
	var order []string
	state := &recordingBoardState{order: &order, syncErr: errors.New("state boom")}
	sessions := &recordingReconciler{order: &order}
	lc := boardLifecycle{state: state, sessions: sessions}
	err := lc.Sync(context.Background(), "p1", []string{"build"})
	if !errors.Is(err, state.syncErr) {
		t.Fatalf("Sync error = %v, want %v", err, state.syncErr)
	}
	if want := []string{"session.reconcile", "state.sync"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}
