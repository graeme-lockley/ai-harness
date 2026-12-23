// Package runtime holds the process-local server snapshot served by GET /health.
package runtime

import (
	"context"
	"os/exec"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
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

// AgentsView is the agent slot pool as /health reports it.
type AgentsView interface {
	Agents(ctx context.Context) (api.HealthAgents, error)
}

// SessionsView reports live project sessions as /health lists them.
type SessionsView interface {
	Health() []api.HealthSession
}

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
	agents    AgentsView
	sessions  SessionsView
	models    []string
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

// SetAgents reports the agent slot pool from agents; until it is called the pool is AgentSlots
// slots, none held.
func (s *Snapshot) SetAgents(agents AgentsView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agents = agents
}

// SetSessions reports live project sessions; without it /health lists none.
func (s *Snapshot) SetSessions(sessions SessionsView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = sessions
}

// SetModels sets the configured server model names reported in /health.
func (s *Snapshot) SetModels(models []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if models == nil {
		s.models = nil
		return
	}
	s.models = append([]string(nil), models...)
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

	models := []string{}
	if s.models != nil {
		models = append(models, s.models...)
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
		Sessions: []api.HealthSession{},
		Models:   models,
	}

	storeErr := s.storeErr
	if storeErr == "" {
		ps, err := s.projects.List(ctx)
		if err != nil {
			storeErr = err.Error()
		}
		for _, p := range ps {
			hp := api.HealthProject{
				Id: api.ID(p.ID), Name: p.Name, Url: p.URL, State: api.HealthProjectState(p.State), Error: p.Error, Boards: p.Boards,
			}
			if !p.Mirror.At.IsZero() {
				m := &api.HealthProjectMirror{State: api.HealthProjectMirrorStateOk, At: p.Mirror.At.Format(time.RFC3339)}
				if p.Mirror.Error != "" {
					m.State = api.HealthProjectMirrorStateFailed
					m.Error = p.Mirror.Error
				}
				hp.Mirror = m
			}
			h.Projects = append(h.Projects, hp)
		}
		if err := s.addAgents(ctx, &h); err != nil {
			storeErr = err.Error()
		}
	}
	if s.sessions != nil {
		h.Sessions = s.sessions.Health()
	}
	if storeErr != "" {
		h.Status = api.HealthStatusUnavailable
		h.Store.State = api.HealthStoreStateUnavailable
		h.Store.Error = storeErr
	}
	return h
}

// addAgents fills in the pool and its held slots, when the pool is set.
func (s *Snapshot) addAgents(ctx context.Context, h *api.Health) error {
	if s.agents == nil {
		return nil
	}
	a, err := s.agents.Agents(ctx)
	if err != nil {
		return err
	}
	h.Agents = a
	for _, r := range a.Running {
		if r.LogUrl != "" {
			h.Logs.Slots = append(h.Logs.Slots, api.HealthLogLink{Slot: r.Slot, Path: r.LogUrl})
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
