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
)

// LogRun is the run whose log a reader gets: the card's current run, or its latest when none
// is in flight.
type LogRun struct {
	Card string
	Run  string
	Step string
	// Path is the log file.
	Path    string
	Running bool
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
		`SELECT id, step, log, ended_at IS NULL FROM runs WHERE card_id = ? AND log != ''
		 ORDER BY started_at DESC, rowid DESC LIMIT 1`, card).Scan(&r.Run, &r.Step, &r.Path, &r.Running)
	if errors.Is(err, sql.ErrNoRows) {
		return LogRun{}, fmt.Errorf("%w: card %s has no run with a log", ErrNoRunLog, card)
	}
	return r, err
}

// RunEnded is how run id ended: its outcome, and whether it has ended at all.
func (s *Service) RunEnded(ctx context.Context, id string) (outcome string, ended bool, err error) {
	err = s.store.DB().QueryRowContext(ctx,
		`SELECT COALESCE(outcome, ''), ended_at IS NOT NULL FROM runs WHERE id = ?`, id).Scan(&outcome, &ended)
	return outcome, ended, err
}
