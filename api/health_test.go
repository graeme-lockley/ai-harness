package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/graeme-lockley/ai-harness/api"
)

func TestHealthJSONRoundTrip(t *testing.T) {
	root := "/tmp/runs"
	in := api.Health{
		Status:  api.HealthStatusOk,
		Version: "0.1.0",
		Listen:  "127.0.0.1:8741",
		Agents: api.HealthAgents{
			Slots: 2,
			Held:  1,
			Running: []api.HealthAgentRun{{
				Slot: 0, CardId: "c1", Project: "acme/tools", PiStatus: "running", LogUrl: "file:///tmp/runs/0.log",
			}},
		},
		Pi:       api.HealthPi{Available: true, Detail: "/bin/pi"},
		Logs:     api.HealthLogs{Root: &root, Slots: []api.HealthLogLink{{Slot: 0, Path: "/tmp/runs/0.log"}}},
		Store: api.HealthStore{State: api.HealthStoreStateOpen},
		Projects: []api.HealthProject{{
			Id: uuid.New(), Name: "acme/tools", Url: "https://github.com/acme/tools",
			State: api.HealthProjectStateServing, Boards: []string{"build"},
			Mirror: &api.HealthProjectMirror{State: api.HealthProjectMirrorStateFailed, At: "2026-01-01T00:00:00Z", Error: "offline"},
		}},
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
	if len(out.Agents.Running) != 1 || out.Agents.Running[0].CardId != "c1" {
		t.Fatalf("running = %+v", out.Agents.Running)
	}
	if len(out.Projects) != 1 || out.Projects[0].Mirror == nil || *out.Projects[0].Mirror != *in.Projects[0].Mirror {
		t.Fatalf("projects = %+v", out.Projects)
	}
}

func TestHealthProject_MirrorOmittedWhenNil(t *testing.T) {
	b, err := json.Marshal(api.HealthProject{
		Id: uuid.New(), Name: "acme/tools", Url: "https://github.com/acme/tools",
		State: api.HealthProjectStateServing, Boards: []string{"build"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"mirror"`) {
		t.Fatalf("project = %s, want mirror omitted", b)
	}
}

func TestHealthLogsRootNull(t *testing.T) {
	b, _ := json.Marshal(api.HealthLogs{})
	if !strings.Contains(string(b), `"root":null`) {
		t.Fatalf("logs = %s, want root null", b)
	}
}

func TestID(t *testing.T) {
	want := uuid.New()
	if got := api.ID(want.String()); got != want {
		t.Errorf("ID = %v, want %v", got, want)
	}
	if got := api.ID("not-a-uuid"); got != uuid.Nil {
		t.Errorf("ID(bad) = %v, want nil UUID", got)
	}
}
