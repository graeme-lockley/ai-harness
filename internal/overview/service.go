package overview

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

// ProjectBoards lists the served projects and their loaded boards.
type ProjectBoards interface {
	Boards(context.Context) ([]project.ProjectBoards, error)
}

// FreezeStates reads every board's persisted freeze flag.
type FreezeStates interface {
	States(context.Context) (map[boardstate.Key]bool, error)
}

// Agents reports the agent slot pool capacity and held slots.
type Agents interface {
	Agents(context.Context) (api.HealthAgents, error)
}

// Backoffs reports active model-gateway backoff deadlines keyed by project id.
type Backoffs interface {
	ModelBackoffs() map[string]time.Time
}

// Service builds estate-wide overview snapshots from the store and server services.
type Service struct {
	st       *store.Store
	projects ProjectBoards
	freezes  FreezeStates
	agents   Agents
	backoffs Backoffs
	log      *slog.Logger

	// Test seams.
	seq func(context.Context) (int64, error)
	now func() time.Time
}

// New builds an overview service over the store and the server's project, freeze,
// seat and backoff sources. freezes and backoffs may be nil.
func New(st *store.Store, projects ProjectBoards, freezes FreezeStates, agents Agents, backoffs Backoffs, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Service{
		st:       st,
		projects: projects,
		freezes:  freezes,
		agents:   agents,
		backoffs: backoffs,
		log:      log,
		seq:      st.Seq,
		now:      time.Now,
	}
}

// Snapshot reads the store sequence first, then builds the full overview payload.
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	seq, err := s.seq(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	projects, err := s.projects.Boards(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	out := Snapshot{Seq: seq, Thresholds: DefaultThresholds(), Projects: make([]Project, 0, len(projects)), Attention: []AttentionItem{}, Health: []HealthItem{}}
	for _, p := range projects {
		d, err := s.loadProjectData(ctx, p.Project.ID, p.Project.Name)
		if err != nil {
			return Snapshot{}, err
		}
		row := Project{ID: p.Project.ID, Name: p.Project.Name, URL: p.Project.URL, Boards: []Board{}}
		for _, loaded := range p.Boards {
			if !loaded.Valid() {
				continue
			}
			row.Boards = append(row.Boards, s.boardRow(d, loaded.Board, p.Project.Name))
		}
		out.Projects = append(out.Projects, row)
	}
	return out, nil
}

// boardRow builds one board's columns, in-flow cards and seams.
func (s *Service) boardRow(d *projectData, b board.Board, projectName string) Board {
	row := Board{
		ID:      b.ID,
		Name:    b.ID,
		Project: projectName,
		Columns: make([]Column, 0, len(b.Columns)),
		Cards:   []Card{},
		Seams:   []Seam{},
	}
	counts := map[string]map[string]int{}
	for _, c := range d.cards {
		if c.Board != b.ID {
			continue
		}
		if counts[c.Column] == nil {
			counts[c.Column] = map[string]int{}
		}
		counts[c.Column][c.SubColumn]++
	}
	for _, col := range b.Columns {
		cc := Column{ID: col.ID, Name: col.ID}
		if col.WIP != nil && !col.WIP.Unlimited {
			wip := col.WIP.Limit
			cc.WIP = &wip
		}
		n := counts[col.ID]
		cc.Ready, cc.Doing, cc.Done, cc.Published = n["ready"], n["doing"], n["done"], n["published"]
		total := cc.Ready + cc.Doing + cc.Done + cc.Published
		cc.Full = !col.Open(total)
		row.Columns = append(row.Columns, cc)
	}
	for _, c := range orderedCards(d, b) {
		v, _, _ := verbFor(b, d, c)
		card := Card{
			ID:           c.ID,
			Title:        c.Title,
			Kind:         c.Kind,
			Column:       c.Column,
			SubColumn:    c.SubColumn,
			Step:         v.Step,
			Verb:         v.Verb,
			Attempts:     c.Attempts,
			Failed:       c.Failed,
			WaitingOn:    cardRefs(d, c.ID),
			ChildrenOpen: d.children[c.ID],
			LastRun:      nil,
		}
		row.Cards = append(row.Cards, card)
		row.Seams = append(row.Seams, cardSeams(d, c)...)
	}
	return row
}

// orderedCards returns the board's in-flow cards in declared column, sub-column and rank order.
func orderedCards(d *projectData, b board.Board) []storedCard {
	colOrder := map[string]int{}
	for i, c := range b.Columns {
		colOrder[c.ID] = i
	}
	subOrder := map[string]int{"ready": 0, "doing": 1, "done": 2, "published": 3}
	var out []storedCard
	for _, c := range d.cards {
		if c.Board != b.ID {
			continue
		}
		if _, ok := inFlow(b, c); !ok {
			continue
		}
		out = append(out, c)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			a, z := out[i], out[j]
			less := false
			switch {
			case colOrder[a.Column] != colOrder[z.Column]:
				less = colOrder[a.Column] > colOrder[z.Column]
			case subOrder[a.SubColumn] != subOrder[z.SubColumn]:
				less = subOrder[a.SubColumn] > subOrder[z.SubColumn]
			case a.Rank != z.Rank:
				less = a.Rank > z.Rank
			default:
				less = a.ID > z.ID
			}
			if less {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
