package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

func (s *Server) handleBoards(w http.ResponseWriter, r *http.Request) {
	if s.boards == nil || s.cards == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	q := r.URL.Query()
	snap, err := s.snapshot(r.Context(), q.Get("project"), q.Get("board"))
	if err != nil {
		writeBoardsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// writeBoardsError maps a snapshot failure: a filter that names nothing served, or the store.
func writeBoardsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, project.ErrUnknownProject):
		writeError(w, http.StatusNotFound, "unknown_project", err.Error())
	case errors.Is(err, project.ErrUnknownBoard):
		writeError(w, http.StatusNotFound, "unknown_board", err.Error())
	default:
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", err.Error())
	}
}

// snapshot is every served board, narrowed to the project named `owner/repo` and the board id
// when they are not empty. seq is read first, so a change made while the snapshot is built is
// always after it.
func (s *Server) snapshot(ctx context.Context, projectName, boardID string) (api.BoardsSnapshot, error) {
	seq, err := s.cards.Seq(ctx)
	if err != nil {
		return api.BoardsSnapshot{}, err
	}
	pbs, err := s.boards.Boards(ctx)
	if err != nil {
		return api.BoardsSnapshot{}, err
	}
	states := map[boardstate.Key]bool{}
	if s.freezer != nil {
		states, err = s.freezer.States(ctx)
		if err != nil {
			return api.BoardsSnapshot{}, err
		}
	}
	out := api.BoardsSnapshot{Seq: seq, Projects: []api.ProjectBoards{}}
	projectFound, boardFound := false, false
	for _, pb := range pbs {
		if projectName != "" && pb.Project.Name != projectName {
			continue
		}
		projectFound = true
		p := api.ProjectBoards{Id: api.ID(pb.Project.ID), Name: pb.Project.Name, Boards: []api.Board{}}
		for _, l := range pb.Boards {
			if boardID != "" && l.Ref.ID != boardID {
				continue
			}
			boardFound = true
			pos, err := s.cards.Positions(ctx, pb.Project.ID, l.Ref.ID)
			if err != nil {
				return api.BoardsSnapshot{}, err
			}
			frozen := true
			if stored, ok := states[boardstate.Key{ProjectID: pb.Project.ID, Board: l.Ref.ID}]; ok {
				frozen = stored
			}
			p.Boards = append(p.Boards, toBoard(l, pos, frozen))
		}
		out.Projects = append(out.Projects, p)
	}
	switch {
	case projectName != "" && !projectFound:
		return api.BoardsSnapshot{}, fmt.Errorf("%w: %s is not served", project.ErrUnknownProject, projectName)
	case boardID != "" && !boardFound:
		return api.BoardsSnapshot{}, fmt.Errorf("%w: no served board %q", project.ErrUnknownBoard, boardID)
	}
	return out, nil
}

func refs(in []cards.Ref) []api.CardRef {
	out := []api.CardRef{}
	for _, r := range in {
		facts := r.Facts
		if facts == nil {
			facts = map[string]any{}
		}
		dependsOn := r.DependsOn
		if dependsOn == nil {
			dependsOn = []string{}
		}
		waitingOn := r.WaitingOn
		if waitingOn == nil {
			waitingOn = []string{}
		}
		ref := api.CardRef{
			Id: r.ID, Title: r.Title, Priority: api.CardRefPriority(r.Priority), Attempts: r.Attempts,
			Failed: r.Failed, Awaiting: r.Awaiting, Running: r.Running, Facts: facts,
			DependsOn: dependsOn, WaitingOn: waitingOn, WaitingReason: r.WaitingReason,
			WaitingToStart: r.WaitingToStart, Children: []api.CardSummary{},
		}
		if r.Parent != nil {
			p := toCardSummary(*r.Parent)
			ref.Parent = &p
		}
		for _, child := range r.Children {
			ref.Children = append(ref.Children, toCardSummary(child))
		}
		if r.LastRun != nil {
			ref.LastRun = &api.CardRefRun{
				Id: r.LastRun.ID, Column: r.LastRun.Column, Step: r.LastRun.Step,
				Kind: api.CardRefRunKind(r.LastRun.Kind), Attempt: r.LastRun.Attempt,
				StartedAt: r.LastRun.StartedAt, EndedAt: r.LastRun.EndedAt,
				Outcome: r.LastRun.Outcome, Model: r.LastRun.Model,
			}
		}
		out = append(out, ref)
	}
	return out
}

// toBoard maps a loaded board and its cards. Cards are listed in holding columns even when the
// board is invalid, so they stay visible.
func toBoard(l board.Loaded, pos cards.Positions, frozen bool) api.Board {
	b := api.Board{
		Id: l.Ref.ID, Priority: l.Ref.Priority, State: api.BoardStateValid, Errors: []string{}, Frozen: frozen,
		Columns:  []api.Column{},
		Draft:    refs(pos[cards.Position{Column: cards.Draft}]),
		Closed:   refs(pos[cards.Position{Column: cards.Closed}]),
		Stranded: refs(pos[cards.Position{Column: cards.Stranded}]),
	}
	if !l.Valid() {
		b.State = api.BoardStateInvalid
		b.Errors = l.Errors
		return b
	}
	b.Entry = l.Board.Entry
	for _, c := range l.Board.Columns {
		b.Columns = append(b.Columns, toColumn(c, pos))
	}
	return b
}

func toColumn(c board.Column, pos cards.Positions) api.Column {
	at := func(sub string) []api.CardRef { return refs(pos[cards.Position{Column: c.ID, SubColumn: sub}]) }
	col := api.Column{
		Id: c.ID, Gates: []string{},
		Ready: at(cards.Ready), Doing: at(cards.Doing), Done: at(cards.Done), Published: at(cards.Published),
		Definition: toColumnDefinition(c),
	}
	col.Full = !c.Open(len(col.Ready) + len(col.Doing) + len(col.Done) + len(col.Published))
	if c.WIP != nil && !c.WIP.Unlimited {
		limit := c.WIP.Limit
		col.Wip = &limit
	}
	if c.Action != nil {
		col.Action = api.ColumnAction(c.Action.Type)
	}
	for _, g := range c.Gates {
		col.Gates = append(col.Gates, g.ID)
	}
	if c.Publish != nil {
		col.Publish = api.ColumnPublish(c.Publish.Type)
	}
	if to, _, ok := c.ReworkTarget(); ok {
		col.Rework = to
	}
	return col
}
