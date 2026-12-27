package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

func TestSessionStatusJSONRoundTrip(t *testing.T) {
	ctx := &api.SessionContext{Tokens: 1200, Limit: 200000, Percent: 0.6}
	in := api.ProjectSessionStatus{
		Project: "acme/tools", Board: "build", Live: true, Busy: true, Model: "reasoning",
		Branch: "main", Commit: "abc123", Ahead: 1, Behind: 2, Dirty: 1,
		Files:   []api.ProjectSessionFile{{Path: "a.go", Xy: ".M"}, {Path: "b.go", Xy: "R.", RenamedFrom: "old.go"}},
		Context: ctx, StartedAt: "2026-01-01T00:00:00Z", LastActivity: "2026-01-01T00:01:00Z",
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out api.ProjectSessionStatus
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Project != in.Project || out.Board != "build" || !out.Live || !out.Busy || out.Model != "reasoning" ||
		out.Branch != "main" || out.Commit != "abc123" || out.Ahead != 1 || out.Behind != 2 || out.Dirty != 1 {
		t.Fatalf("round-trip mismatch: %s", b)
	}
	if len(out.Files) != 2 || out.Files[1].RenamedFrom != "old.go" {
		t.Fatalf("files = %+v", out.Files)
	}
	if out.Context == nil || out.Context.Tokens != 1200 || out.Context.Limit != 200000 || out.Context.Percent != 0.6 {
		t.Fatalf("context = %+v", out.Context)
	}
	if out.StartedAt != in.StartedAt || out.LastActivity != in.LastActivity {
		t.Fatalf("times = %q %q", out.StartedAt, out.LastActivity)
	}
}

func TestSessionStatusOmitsAbsentContextAndTimes(t *testing.T) {
	b, err := json.Marshal(api.ProjectSessionStatus{Project: "acme/tools", Board: "build", Files: []api.ProjectSessionFile{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"context"`, `"started_at"`, `"last_activity"`} {
		if strings.Contains(string(b), key) {
			t.Fatalf("status = %s, want %s omitted", b, key)
		}
	}
}

func TestSessionMessageRequestJSON(t *testing.T) {
	var req api.SessionMessageRequest
	if err := json.Unmarshal([]byte(`{"text":"hi","mode":"steer","context":{"card":"abc","file":"a.go"}}`), &req); err != nil {
		t.Fatal(err)
	}
	if req.Text != "hi" || req.Mode != api.SessionMessageRequestModeSteer || req.Context == nil ||
		req.Context.Card != "abc" || req.Context.File != "a.go" {
		t.Fatalf("request = %+v", req)
	}
	for _, m := range []api.SessionMessageRequestMode{req.Mode, api.SessionMessageRequestModePrompt, api.SessionMessageRequestModeFollowUp} {
		if !m.Valid() {
			t.Fatalf("mode %q not valid", m)
		}
	}
	if api.SessionMessageRequestMode("bogus").Valid() {
		t.Fatal("bogus mode valid")
	}
}

func TestTranscriptEntryUserJSON(t *testing.T) {
	in := api.TranscriptEntry{
		At: "2026-01-01T00:00:00Z", Kind: api.TranscriptEntryKindUser,
		Text: "hi", Mode: api.TranscriptEntryModeSteer,
	}
	if !in.Kind.Valid() {
		t.Fatalf("kind %q not valid", in.Kind)
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out api.TranscriptEntry
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Kind != api.TranscriptEntryKindUser || out.Text != "hi" || out.Mode != api.TranscriptEntryModeSteer {
		t.Fatalf("round-trip = %+v", out)
	}
	for _, m := range []api.TranscriptEntryMode{
		api.TranscriptEntryModePrompt, api.TranscriptEntryModeSteer, api.TranscriptEntryModeFollowUp,
	} {
		if !m.Valid() {
			t.Fatalf("mode %q not valid", m)
		}
	}
	if api.TranscriptEntryMode("bogus").Valid() {
		t.Fatal("bogus mode valid")
	}
}

func TestHealthSessionJSONRoundTrip(t *testing.T) {
	in := api.Health{
		Status: api.HealthStatusOk, Listen: "127.0.0.1:8741",
		Agents: api.HealthAgents{Running: []api.HealthAgentRun{}}, Pi: api.HealthPi{},
		Logs: api.HealthLogs{Root: nil}, Store: api.HealthStore{State: api.HealthStoreStateOpen},
		Projects: []api.HealthProject{},
		Sessions: []api.HealthSession{{Project: "acme/tools", Board: "build", Model: "reasoning", Busy: true,
			StartedAt: mustTime(t, "2026-01-01T00:00:00Z"), LastActivity: mustTime(t, "2026-01-01T00:01:00Z")}},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out api.Health
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Sessions) != 1 || out.Sessions[0].Project != "acme/tools" || out.Sessions[0].Board != "build" || !out.Sessions[0].Busy ||
		out.Sessions[0].StartedAt.IsZero() || out.Sessions[0].LastActivity.IsZero() {
		t.Fatalf("sessions = %+v", out.Sessions)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}
