package onboarding

import (
	"strings"
	"sync"
	"time"
)

// ActivityEntry is one safe, timestamped setup activity line shown by the wizard.
type ActivityEntry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Setup phases recorded while a setup session is running.
const (
	PhasePreparing  = "preparing"
	PhaseProposing  = "proposing"
	PhaseValidating = "validating"
)

const (
	maxSetupActivityEntries = 20
	maxSetupActivityRunes   = 160
	maxSetupActivityBuffer  = maxSetupActivityRunes + 1
)

// activityNow is the package clock seam for deterministic activity timestamps in tests.
var activityNow = time.Now

// activityCollector owns a session's bounded, concurrency-safe activity tail and timestamps.
type activityCollector struct {
	mu             sync.Mutex
	entries        []ActivityEntry
	startedAt      time.Time
	lastActivityAt time.Time
	line           []rune
	dropped        bool
}

func (c *activityCollector) start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := activityNow().UTC()
	c.startedAt = now
	c.lastActivityAt = now
	c.entries = append(c.entries[:0], ActivityEntry{At: now, Text: "Starting setup"})
	c.line = c.line[:0]
	c.dropped = false
}

func (c *activityCollector) note(text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appendLocked(text, activityNow().UTC())
}

func (c *activityCollector) appendLocked(text string, at time.Time) {
	c.entries = append(c.entries, ActivityEntry{At: at, Text: text})
	if len(c.entries) > maxSetupActivityEntries {
		c.entries = c.entries[len(c.entries)-maxSetupActivityEntries:]
	}
	c.lastActivityAt = at
}

func (c *activityCollector) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range string(p) {
		if r == '\n' {
			c.flushLocked()
			continue
		}
		if len(c.line) < maxSetupActivityBuffer {
			c.line = append(c.line, r)
		} else {
			c.dropped = true
		}
	}
	return len(p), nil
}

func (c *activityCollector) flushLocked() {
	text := strings.Join(strings.Fields(string(c.line)), " ")
	dropped := c.dropped
	c.line = c.line[:0]
	c.dropped = false
	if text == "" {
		return
	}
	runes := []rune(text)
	if dropped || len(runes) > maxSetupActivityRunes {
		if len(runes) > maxSetupActivityRunes-1 {
			runes = runes[:maxSetupActivityRunes-1]
		}
		runes = append(runes, '…')
	}
	c.appendLocked(string(runes), activityNow().UTC())
}

func (c *activityCollector) snapshot() (time.Time, time.Time, []ActivityEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ActivityEntry, len(c.entries))
	copy(out, c.entries)
	return c.startedAt, c.lastActivityAt, out
}
