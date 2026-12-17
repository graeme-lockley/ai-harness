// Package runtime holds an in-memory server snapshot for light /health detail.
// No store or coordinator — allocations stay empty until later slices.
package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/graeme-lockley/ai-harness/api"
)

const DefaultVersion = "0.1.0"
const DefaultListen = "127.0.0.1:8741"
const DefaultAgentSlots = 1

// Test seams — overridden in tests only.
var (
	lookPath    = exec.LookPath
	userHomeDir = os.UserHomeDir
)

// Snapshot is the process-local view served by GET /health.
type Snapshot struct {
	mu sync.RWMutex

	Version    string
	Listen     string
	AgentSlots int
	LogRoot    string // empty => null in JSON
}

// New returns a snapshot with idle defaults.
func New(listen string, agentSlots int, logRoot string) *Snapshot {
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
	}
}

// SetListen updates the advertised bind address (after flag parse / Listen).
func (s *Snapshot) SetListen(listen string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Listen = listen
}

// Health builds the wire Health payload. Running/held stay empty until allocations exist.
func (s *Snapshot) Health() api.Health {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var root *string
	if s.LogRoot != "" {
		r := s.LogRoot
		root = &r
	}

	return api.Health{
		Status:  "ok",
		Version: s.Version,
		Listen:  s.Listen,
		Agents: api.HealthAgents{
			Slots:   s.AgentSlots,
			Held:    0,
			Running: []api.HealthAgentRun{},
		},
		Pi:   probePi(),
		Logs: api.HealthLogs{Root: root, Slots: nil},
	}
}

func probePi() api.HealthPi {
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

// DefaultLogRoot returns ~/.ai-harness/runs when home is known.
func DefaultLogRoot() string {
	home, err := userHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".ai-harness", "runs")
}
