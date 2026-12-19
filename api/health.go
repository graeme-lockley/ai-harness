// Package api holds wire types matching docs/api/openapi.yaml for the shipped surface.
package api

// Health statuses.
const (
	StatusOK          = "ok"
	StatusUnavailable = "unavailable"
)

// Health is the GET /health response body.
type Health struct {
	Status   string          `json:"status"`
	Version  string          `json:"version,omitempty"`
	Listen   string          `json:"listen"`
	Agents   HealthAgents    `json:"agents"`
	Pi       HealthPi        `json:"pi"`
	Logs     HealthLogs      `json:"logs"`
	Store    HealthStore     `json:"store"`
	Projects []HealthProject `json:"projects"`
}

// HealthAgents is the agent-slot pool snapshot.
type HealthAgents struct {
	Slots   int              `json:"slots"`
	Held    int              `json:"held"`
	Running []HealthAgentRun `json:"running"`
}

// HealthAgentRun is one held/running slot.
type HealthAgentRun struct {
	Slot     int    `json:"slot"`
	CardID   string `json:"cardId,omitempty"`
	Project  string `json:"project,omitempty"`
	PiStatus string `json:"piStatus"`
	LogURL   string `json:"logUrl,omitempty"`
}

// HealthPi is a light Pi availability probe result.
type HealthPi struct {
	Available bool   `json:"available"`
	Detail    string `json:"detail,omitempty"`
}

// HealthLogs locates run logs when configured, and the server log.
type HealthLogs struct {
	Root   *string         `json:"root"`
	Server string          `json:"server,omitempty"`
	Slots  []HealthLogLink `json:"slots,omitempty"`
}

// HealthLogLink is a per-slot log path.
type HealthLogLink struct {
	Slot int    `json:"slot"`
	Path string `json:"path"`
}

// HealthStore reports whether the store is usable.
type HealthStore struct {
	State string `json:"state"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// Store states.
const (
	StoreOpen        = "open"
	StoreUnavailable = "unavailable"
)

// HealthProject is one registered project.
type HealthProject struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	State  string   `json:"state"`
	Error  string   `json:"error,omitempty"`
	Boards []string `json:"boards"`
}
