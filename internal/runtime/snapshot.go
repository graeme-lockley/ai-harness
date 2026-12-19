// Package runtime holds the process-local server snapshot served by GET /health.
// No coordinator yet — allocations stay empty until later slices.
package runtime

import (
	"context"
	"os/exec"
	"sync"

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

// Health builds the wire Health payload. Running/held stay empty until allocations exist.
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
	}
	if storeErr != "" {
		h.Status = api.HealthStatusUnavailable
		h.Store.State = api.HealthStoreStateUnavailable
		h.Store.Error = storeErr
	}
	return h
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
