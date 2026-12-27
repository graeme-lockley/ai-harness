package main

import (
	"context"

	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// sessionReconciler is the part of session.Service that board lifecycle needs.
type sessionReconciler interface {
	Reconcile(ctx context.Context, projectID string, boardIDs []string)
}

// boardLifecycle keeps board freeze state and live sessions in step when boards load. Seed
// delegates to the board-state service; Sync reconciles sessions before delegating so removal
// stops live sessions even if state persistence fails.
type boardLifecycle struct {
	state    project.BoardLifecycle
	sessions sessionReconciler
}

func (l boardLifecycle) Seed(ctx context.Context, keys []boardstate.Key) error {
	return l.state.Seed(ctx, keys)
}

func (l boardLifecycle) Sync(ctx context.Context, projectID string, boardIDs []string) error {
	l.sessions.Reconcile(ctx, projectID, boardIDs)
	return l.state.Sync(ctx, projectID, boardIDs)
}
