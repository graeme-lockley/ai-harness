// Package boardstate owns the server-side freeze state of every served (project, board) pair.
package boardstate

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/graeme-lockley/ai-harness/internal/store"
)

// Key identifies one board of one project. Board ids repeat across projects, so the project
// id is part of the key.
type Key struct {
	ProjectID string
	Board     string
}

// Entry is one board's freeze state and the number of in-flight agent runs on it.
type Entry struct {
	Key      Key
	Frozen   bool
	InFlight int
}

// Service persists and reads board freeze state from the harness store.
type Service struct {
	st       *store.Store
	notifier func(projectID string)
}

// New builds a board-state service over the server's store.
func New(st *store.Store) *Service { return &Service{st: st} }

// SetNotifier sets the callback run once per project after Set commits. It is called after a
// successful freeze or resume mutation and never after a failed one.
func (s *Service) SetNotifier(notify func(projectID string)) { s.notifier = notify }

func (s *Service) seeded(ctx context.Context) (bool, error) {
	var n int
	if err := s.st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM board_state_seeded`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// Seed marks every board served at rollout as active once and writes the one-time marker.
func (s *Service) Seed(ctx context.Context, keys []Key) error {
	ok, err := s.seeded(ctx)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	_, err = s.st.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		for _, k := range keys {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO board_state (project_id, board, frozen) VALUES (?, ?, 0) ON CONFLICT (project_id, board) DO NOTHING`,
				k.ProjectID, k.Board); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO board_state_seeded (id) VALUES (1)`)
		return err
	})
	return err
}

// Sync drops vanished boards of a project and records missing loaded boards as frozen. It is
// a no-op until Seed has written the rollout marker.
func (s *Service) Sync(ctx context.Context, projectID string, boardIDs []string) error {
	ok, err := s.seeded(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	_, err = s.st.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		if len(boardIDs) == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM board_state WHERE project_id = ?`, projectID); err != nil {
				return err
			}
		} else {
			args := make([]any, 0, len(boardIDs)+1)
			args = append(args, projectID)
			marks := make([]string, len(boardIDs))
			for i, id := range boardIDs {
				args = append(args, id)
				marks[i] = "?"
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM board_state WHERE project_id = ? AND board NOT IN (`+strings.Join(marks, ",")+`)`, args...); err != nil {
				return err
			}
		}
		for _, id := range boardIDs {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO board_state (project_id, board, frozen) VALUES (?, ?, 1) ON CONFLICT (project_id, board) DO NOTHING`,
				projectID, id); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// States returns every stored board flag keyed by project id and board id.
func (s *Service) States(ctx context.Context) (map[Key]bool, error) {
	rows, err := s.st.DB().QueryContext(ctx, `SELECT project_id, board, frozen FROM board_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Key]bool{}
	for rows.Next() {
		var k Key
		var frozen int
		if err := rows.Scan(&k.ProjectID, &k.Board, &frozen); err != nil {
			return nil, err
		}
		out[k] = frozen != 0
	}
	return out, rows.Err()
}

// Frozen reads one board's flag through q, which may be the store's DB or an active
// transaction. A missing row is the safe frozen default.
func (s *Service) Frozen(ctx context.Context, q store.Queryer, projectID, boardID string) (bool, error) {
	var frozen int
	err := q.QueryRowContext(ctx,
		`SELECT frozen FROM board_state WHERE project_id = ? AND board = ?`,
		projectID, boardID).Scan(&frozen)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return frozen != 0, nil
}

// Set stores the flag for every key and reports each board's state and in-flight agent runs in
// input order, all in one store mutation.
func (s *Service) Set(ctx context.Context, keys []Key, frozen bool) ([]Entry, error) {
	entries := make([]Entry, len(keys))
	flag := 0
	if frozen {
		flag = 1
	}
	_, err := s.st.Mutate(ctx, func(tx *sql.Tx, _ int64) error {
		for i, k := range keys {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO board_state (project_id, board, frozen) VALUES (?, ?, ?) ON CONFLICT (project_id, board) DO UPDATE SET frozen = excluded.frozen`,
				k.ProjectID, k.Board, flag); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM cards WHERE project_id = ? AND board = ? AND run_id IS NOT NULL`,
				k.ProjectID, k.Board).Scan(&n); err != nil {
				return err
			}
			entries[i] = Entry{Key: k, Frozen: frozen, InFlight: n}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.notifier != nil {
		seen := make(map[string]bool, len(keys))
		for _, k := range keys {
			if seen[k.ProjectID] {
				continue
			}
			seen[k.ProjectID] = true
			s.notifier(k.ProjectID)
		}
	}
	return entries, nil
}
