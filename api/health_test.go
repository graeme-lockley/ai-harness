package api_test

import (
	"encoding/json"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
)

func TestHealthJSONRoundTrip(t *testing.T) {
	root := "/tmp/runs"
	in := api.Health{
		Status:  "ok",
		Version: "0.1.0",
		Listen:  "127.0.0.1:8741",
		Agents: api.HealthAgents{
			Slots: 2,
			Held:  1,
			Running: []api.HealthAgentRun{{
				Slot:     0,
				CardID:   "c1",
				Project:  "ai-harness",
				PiStatus: "running",
				LogURL:   "file:///tmp/runs/0.log",
			}},
		},
		Pi: api.HealthPi{Available: true, Detail: "/bin/pi"},
		Logs: api.HealthLogs{
			Root:  &root,
			Slots: []api.HealthLogLink{{Slot: 0, Path: "/tmp/runs/0.log"}},
		},
	}

	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out api.Health
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != in.Status || out.Listen != in.Listen || out.Agents.Slots != 2 {
		t.Fatalf("round-trip mismatch: %+v", out)
	}
	if out.Logs.Root == nil || *out.Logs.Root != root {
		t.Fatalf("logs.root = %v", out.Logs.Root)
	}
	if len(out.Agents.Running) != 1 || out.Agents.Running[0].CardID != "c1" {
		t.Fatalf("running = %+v", out.Agents.Running)
	}
}
