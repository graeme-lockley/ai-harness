package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	// ErrSlotFree: no card holds the agent slot.
	ErrSlotFree = errors.New("slot free")
	// ErrNoRunLog: the card has no run with a log.
	ErrNoRunLog = errors.New("no run log")
	// ErrRunNotFound: no run has that id.
	ErrRunNotFound = errors.New("run not found")
)

// LogRun is the run whose log a reader gets: the card's current run, or its latest when none
// is in flight.
type LogRun struct {
	Card string
	Run  string
	Step string
	// Path is the log file; Transcript is the agent run's transcript path, empty when the run
	// has none (a command, gate or land run).
	Path       string
	Transcript string
	// StartedAt and EndedAt are RFC3339Nano strings; EndedAt is empty while the run is in flight.
	StartedAt string
	EndedAt   string
	Running   bool
}

// RunLog finds the run log of the card holding agent slot *slot or, when slot is nil, of the
// card ref (an id or a unique prefix of one).
func (s *Service) RunLog(ctx context.Context, ref string, slot *int) (LogRun, error) {
	var card string
	if slot != nil {
		err := s.store.DB().QueryRowContext(ctx, `SELECT id FROM cards WHERE slot = ?`, *slot).Scan(&card)
		if errors.Is(err, sql.ErrNoRows) {
			return LogRun{}, fmt.Errorf("%w: no card holds agent slot %d", ErrSlotFree, *slot)
		}
		if err != nil {
			return LogRun{}, err
		}
	} else {
		c, err := s.Get(ctx, ref)
		if err != nil {
			return LogRun{}, err
		}
		card = c.ID
	}
	r := LogRun{Card: card}
	err := s.store.DB().QueryRowContext(ctx,
		`SELECT id, step, log, transcript, started_at, COALESCE(ended_at, ''), ended_at IS NULL
		 FROM runs WHERE card_id = ? AND log != ''
		 ORDER BY started_at DESC, rowid DESC LIMIT 1`, card).
		Scan(&r.Run, &r.Step, &r.Path, &r.Transcript, &r.StartedAt, &r.EndedAt, &r.Running)
	if errors.Is(err, sql.ErrNoRows) {
		return LogRun{}, fmt.Errorf("%w: card %s has no run with a log", ErrNoRunLog, card)
	}
	return r, err
}

// RunLogByID finds the log of the run with id. A run with no log (a card gate's check) has
// none; an unknown id is ErrRunNotFound before the log is checked.
func (s *Service) RunLogByID(ctx context.Context, id string) (LogRun, error) {
	var r LogRun
	err := s.store.DB().QueryRowContext(ctx,
		`SELECT card_id, id, step, log, transcript, started_at, COALESCE(ended_at, ''), ended_at IS NULL
		 FROM runs WHERE id = ?`, id).
		Scan(&r.Card, &r.Run, &r.Step, &r.Path, &r.Transcript, &r.StartedAt, &r.EndedAt, &r.Running)
	if errors.Is(err, sql.ErrNoRows) {
		return LogRun{}, fmt.Errorf("%w: run %s", ErrRunNotFound, id)
	}
	if err != nil {
		return LogRun{}, err
	}
	if r.Path == "" {
		return LogRun{}, fmt.Errorf("%w: run %s has no log", ErrNoRunLog, id)
	}
	return r, nil
}

// RunEnded is how run id ended: its outcome, and whether it has ended at all.
func (s *Service) RunEnded(ctx context.Context, id string) (outcome string, ended bool, err error) {
	err = s.store.DB().QueryRowContext(ctx,
		`SELECT COALESCE(outcome, ''), ended_at IS NOT NULL FROM runs WHERE id = ?`, id).Scan(&outcome, &ended)
	return outcome, ended, err
}

// RecordTranscript records path as the run's transcript, returning ErrRunNotFound when no run
// has that id.
func (s *Service) RecordTranscript(ctx context.Context, id, path string) error {
	res, err := s.store.DB().ExecContext(ctx, `UPDATE runs SET transcript = ? WHERE id = ?`, path, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: run %s", ErrRunNotFound, id)
	}
	return nil
}
