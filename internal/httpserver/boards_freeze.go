package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

// BoardFreezer reads and sets server-owned board freeze state. Nil when the store is
// unavailable.
type BoardFreezer interface {
	States(ctx context.Context) (map[boardstate.Key]bool, error)
	Set(ctx context.Context, keys []boardstate.Key, frozen bool) ([]boardstate.Entry, error)
}

// SetBoardFreezer serves board freeze state and the freeze/resume endpoints through f; nil
// means the store is unavailable and boards default to frozen.
func (s *Server) SetBoardFreezer(f BoardFreezer) { s.freezer = f }

const maxFreezeBody = 64 << 10

type freezeRequest struct {
	Project *string `json:"project"`
	Board   *string `json:"board"`
}

func decodeFreezeRequest(w http.ResponseWriter, r *http.Request) (freezeRequest, error) {
	var req freezeRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxFreezeBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if errors.Is(err, io.EOF) {
			return freezeRequest{}, nil
		}
		return freezeRequest{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return freezeRequest{}, errors.New("trailing JSON value")
	}
	return req, nil
}

func (s *Server) handleFreezeBoards(w http.ResponseWriter, r *http.Request) {
	s.handleSetBoardFreeze(w, r, true)
}

func (s *Server) handleResumeBoards(w http.ResponseWriter, r *http.Request) {
	s.handleSetBoardFreeze(w, r, false)
}

type freezeTarget struct {
	key     boardstate.Key
	project string
}

func freezeTargets(ctx context.Context, lister BoardLister, projectName, boardID string, all bool) ([]freezeTarget, error) {
	pbs, err := lister.Boards(ctx)
	if err != nil {
		return nil, err
	}
	out := []freezeTarget{}
	if all {
		for _, pb := range pbs {
			for _, l := range pb.Boards {
				out = append(out, freezeTarget{
					key:     boardstate.Key{ProjectID: pb.Project.ID, Board: l.Ref.ID},
					project: pb.Project.Name,
				})
			}
		}
		return out, nil
	}
	projectFound := false
	for _, pb := range pbs {
		if pb.Project.Name != projectName {
			continue
		}
		projectFound = true
		for _, l := range pb.Boards {
			if l.Ref.ID == boardID {
				return []freezeTarget{{
					key:     boardstate.Key{ProjectID: pb.Project.ID, Board: l.Ref.ID},
					project: pb.Project.Name,
				}}, nil
			}
		}
	}
	if !projectFound {
		return nil, fmt.Errorf("%w: %s is not served", project.ErrUnknownProject, projectName)
	}
	return nil, fmt.Errorf("%w: no served board %q", project.ErrUnknownBoard, boardID)
}

func (s *Server) handleSetBoardFreeze(w http.ResponseWriter, r *http.Request, frozen bool) {
	if s.boards == nil || s.freezer == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "the store is not open")
		return
	}
	req, err := decodeFreezeRequest(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {\"project\": \"...\", \"board\": \"...\"}")
		return
	}
	all := req.Project == nil && req.Board == nil
	var projectName, boardID string
	if !all {
		if req.Project == nil || req.Board == nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "project and board must be given together, or neither")
			return
		}
		projectName = strings.TrimSpace(*req.Project)
		boardID = strings.TrimSpace(*req.Board)
		if projectName == "" || boardID == "" {
			writeError(w, http.StatusBadRequest, "invalid_request", "project and board must not be blank")
			return
		}
	}
	targets, err := freezeTargets(r.Context(), s.boards, projectName, boardID, all)
	if err != nil {
		writeBoardsError(w, err)
		return
	}
	keys := make([]boardstate.Key, len(targets))
	names := make(map[boardstate.Key]string, len(targets))
	for i, t := range targets {
		keys[i] = t.key
		names[t.key] = t.project
	}
	entries, err := s.freezer.Set(r.Context(), keys, frozen)
	if err != nil {
		writeBoardsError(w, err)
		return
	}
	res := api.BoardFreezeResponse{Boards: make([]api.BoardFreezeState, 0, len(entries))}
	msg := "board resumed"
	if frozen {
		msg = "board frozen"
	}
	for _, e := range entries {
		name := names[e.Key]
		res.Boards = append(res.Boards, api.BoardFreezeState{
			Project: name, Board: e.Key.Board, Frozen: e.Frozen, InFlight: e.InFlight,
		})
		s.log.InfoContext(r.Context(), msg, "project", name, "board", e.Key.Board, "all", all, "in_flight", e.InFlight)
	}
	if all && len(entries) == 0 {
		s.log.InfoContext(r.Context(), msg, "project", "", "board", "", "all", true, "in_flight", 0)
	}
	writeJSON(w, http.StatusOK, res)
}
