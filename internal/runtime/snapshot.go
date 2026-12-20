// Package runtime holds the process-local server snapshot served by GET /health.
package runtime

import (
	"context"
	"os/exec"
	"sync"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/cards"
	"github.com/graeme-lockley/ai-harness/internal/project"
)

const DefaultVersion = "0.1.0"
const DefaultListen = "127.0.0.1:8741"
const DefaultAgentSlots = 1

// Test seam — overridden in tests only.
var lookPath = exec.LookPath

// ProjectLister lists registered projects in serving order.
type ProjectLister interface {
	List(ctx context.Context) ([]project.Project, error)
}

// SlotLister lists the held agent slots.
type SlotLister interface {
	Slots(ctx context.Context) ([]cards.HeldSlot, error)
}

// Pi status of a held slot whose card has no run in flight.
const Idle = "idle"

// Snapshot is the process-local view served by GET /health.
type Snapshot struct {
	mu sync.RWMutex

	Version    string
	Listen     string
	AgentSlots int
	LogRoot    string // empty => null in JSON
	ServerLog  string // empty => omitted in JSON

	storePath string
	storeErr  string
	projects  ProjectLister
	slots     SlotLister
	piStatus  func(card string) string
}

// New returns a snapshot with idle defaults. Until SetStore is called the store is unavailable.
func New(listen string, agentSlots int, logRoot, serverLog string) *Snapshot {
	if listen == "" {
		listen = DefaultListen
	}
	if agentSlots < 0 {
		agentSlots = DefaultAgentSlots
	}
	return &Snapshot{
		Version:    DefaultVersion,
		Listen:     listen,
		AgentSlots: agentSlots,
		LogRoot:    logRoot,
		ServerLog:  serverLog,
		storeErr:   "store not opened",
	}
}

// SetListen updates the advertised bind address (after flag parse / Listen).
func (s *Snapshot) SetListen(listen string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Listen = listen
}

// SetStore records the store path and whether it opened. projects is nil when it did not.
func (s *Snapshot) SetStore(path string, openErr error, projects ProjectLister) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storePath = path
	s.storeErr = ""
	if openErr != nil {
		s.storeErr = openErr.Error()
	}
	s.projects = projects
}

// SetSlots reports held agent slots from slots, each with its card's live Pi status from
// piStatus while the card has a run in flight.
func (s *Snapshot) SetSlots(slots SlotLister, piStatus func(card string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots, s.piStatus = slots, piStatus
}

// Health builds the wire Health payload.
func (s *Snapshot) Health(ctx context.Context) api.Health {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var root *string
	if s.LogRoot != "" {
		r := s.LogRoot
		root = &r
	}

	h := api.Health{
		Status:  api.HealthStatusOk,
		Version: s.Version,
		Listen:  s.Listen,
		Agents: api.HealthAgents{
			Slots:   s.AgentSlots,
			Held:    0,
			Running: []api.HealthAgentRun{},
		},
		Pi:       ProbePi(),
		Logs:     api.HealthLogs{Root: root, Server: s.ServerLog, Slots: nil},
		Store:    api.HealthStore{State: api.HealthStoreStateOpen, Path: s.storePath},
		Projects: []api.HealthProject{},
	}

	storeErr := s.storeErr
	if storeErr == "" {
		ps, err := s.projects.List(ctx)
		if err != nil {
			storeErr = err.Error()
		}
		for _, p := range ps {
			h.Projects = append(h.Projects, api.HealthProject{
				Id: api.ID(p.ID), Name: p.Name, Url: p.URL, State: api.HealthProjectState(p.State), Error: p.Error, Boards: p.Boards,
			})
		}
		if err := s.addSlots(ctx, &h); err != nil {
			storeErr = err.Error()
		}
	}
	if storeErr != "" {
		h.Status = api.HealthStatusUnavailable
		h.Store.State = api.HealthStoreStateUnavailable
		h.Store.Error = storeErr
	}
	return h
}

// addSlots fills in the held agent slots, when a slot lister is set.
func (s *Snapshot) addSlots(ctx context.Context, h *api.Health) error {
	if s.slots == nil {
		return nil
	}
	held, err := s.slots.Slots(ctx)
	if err != nil {
		return err
	}
	h.Agents.Held = len(held)
	for _, slot := range held {
		status := Idle
		if st := s.piStatus(slot.Card); slot.Running && st != "" {
			status = st
		}
		h.Agents.Running = append(h.Agents.Running, api.HealthAgentRun{
			Slot: slot.Slot, CardId: slot.Card, Project: slot.Project, PiStatus: status, LogUrl: slot.Log,
		})
		if slot.Log != "" {
			h.Logs.Slots = append(h.Logs.Slots, api.HealthLogLink{Slot: slot.Slot, Path: slot.Log})
		}
	}
	return nil
}

// ProbePi reports whether the pi binary is on PATH and where.
func ProbePi() api.HealthPi {
	path, err := lookPath("pi")
	if err != nil {
		return api.HealthPi{
			Available: false,
			Detail:    "pi not found on PATH",
		}
	}
	return api.HealthPi{
		Available: true,
		Detail:    path,
	}
}
