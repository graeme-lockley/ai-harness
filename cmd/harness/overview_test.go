package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/overview"
)

func intPtr(n int) *int { return &n }

// overviewServer stands in for GET /overview and fails the test on any other request.
func overviewServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/overview" {
			t.Errorf("request = %s %s, want GET /overview", r.Method, r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("overview query = %q, want none", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func overviewJSON(t *testing.T, snap overview.Snapshot) string {
	t.Helper()
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}
	return string(b)
}

// sampleOverview is a two-project estate with an active board, an empty board, a folded
// silent board, a frozen board, attention entries and every emitted health kind.
func sampleOverview() overview.Snapshot {
	return overview.Snapshot{
		Seq:        5,
		Thresholds: overview.DefaultThresholds(),
		Seats:      overview.Seats{Used: 1, Agents: 2, Projects: 2},
		Projects: []overview.Project{
			{
				ID: "p1", Name: "acme/tools", URL: "https://example.test/acme/tools",
				Throughput: overview.Throughput{ClosedToday: 2, Days: []overview.ThroughputDay{
					{Date: "2026-03-04", Closed: 0},
					{Date: "2026-03-05", Closed: 1},
					{Date: "2026-03-06", Closed: 2},
					{Date: "2026-03-07", Closed: 0},
					{Date: "2026-03-08", Closed: 1},
					{Date: "2026-03-09", Closed: 0},
					{Date: "2026-03-10", Closed: 2},
				}},
				Boards: []overview.Board{
					{
						ID: "build", Name: "build", Project: "acme/tools", Activity: overview.StateWorking,
						LastActivityAt: "2026-03-10T11:55:00Z",
						OldestInFlow:   &overview.OldestInFlow{Card: "c1", Title: "Card one", Since: "2026-03-10T11:45:00Z", AgeSeconds: 900},
						Columns: []overview.Column{
							{ID: "intake", Name: "intake", State: overview.ColumnStateHuman, Ready: 1},
							{ID: "implement", Name: "implement", State: overview.ColumnStateIdle, WIP: intPtr(2), Full: true, Doing: 1, Done: 1},
						},
						Cards: []overview.Card{
							{
								ID: "c1", Title: "Card one", Kind: "story", Column: "intake", SubColumn: "ready", Step: "review",
								Verb: overview.VerbAwaitingHuman, Attempts: 1, AgeSeconds: 900,
								WaitingOn: []overview.CardRef{
									{Project: "acme/tools", Board: "build", ID: "d1", Title: "Dep"},
									{ID: "raw"},
								},
								WaitingReason: "dependency cycle: c1 → d1 → c1; waiting on d1",
								ChildrenOpen:  2, Since: "2026-03-10T11:45:00Z",
								LastRun: &overview.Run{Step: "action", Status: "running", ElapsedSeconds: 10, Model: "m", LogTail: "tail line"},
							},
							{
								ID: "c2", Title: "Card two", Column: "intake", SubColumn: "ready", Verb: overview.VerbRunning,
								Step: "action", Attempts: 2, AgeSeconds: 40,
							},
						},
					},
					{ID: "slim", Name: "slim", Project: "acme/tools", Activity: overview.StateWorking, Empty: true},
					{ID: "quiet", Name: "quiet", Project: "acme/tools", Activity: overview.StateSilent},
					{ID: "frozenboard", Name: "frozenboard", Project: "acme/tools", Activity: overview.StateFrozen, Frozen: true},
				},
			},
			{
				ID: "p2", Name: "other/tools", URL: "https://example.test/other/tools",
				Boards: []overview.Board{
					{ID: "build", Name: "build", Project: "other/tools", Activity: overview.StateWorking, Empty: true},
					{ID: "ideas", Name: "ideas", Project: "other/tools", Activity: overview.StateWorking, Empty: true},
				},
			},
		},
		Attention: []overview.AttentionItem{
			{Project: "acme/tools", Board: "build", Card: "c1", Title: "Card one", Verb: overview.VerbAwaitingHuman, Step: "review", Attempts: 1, AgeSeconds: 900},
			{Project: "acme/tools", Board: "quiet", Card: "cQ", Title: "Quiet card", Verb: overview.VerbAwaitingHuman, Step: "done", Attempts: 1, AgeSeconds: 120},
			{Project: "other/tools", Board: "build", Card: "cX", Title: "Other card", Verb: overview.VerbFailed, Step: "5", Attempts: 2, AgeSeconds: 60},
		},
		Health: []overview.HealthItem{
			{Kind: overview.HealthModelBackoff, Project: "acme/tools", Message: "model gateway backoff until 2026-03-10T12:15:00Z", Until: "2026-03-10T12:15:00Z"},
			{Kind: overview.HealthPullFailed, Project: "other/tools", Message: "mirror down"},
			{Kind: overview.HealthInvalidConfig, Project: "acme/tools", Board: "ideas", Message: "bad board"},
			{Kind: overview.HealthInvalidConfig, Project: "other/tools", Board: "build", Message: "bad other"},
		},
	}
}

func TestRun_StatusOverview(t *testing.T) {
	ts := overviewServer(t, http.StatusOK, overviewJSON(t, sampleOverview()))
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := stdout.String()
	wantParts := []string{
		"seats 1/2 agents  projects 2  thresholds moved 10m, stalled 15m, silent 1h\n",
		"acme/tools  closed today 2  ▁▄█▁▄▁█\n",
		"  build  working  oldest 15m\n",
		"    intake  wip unlimited  ready 1  doing 0  done 0  published 0\n",
		"    implement (full)  wip 2  ready 0  doing 1  done 1  published 0\n",
		"    c1  Card one  awaiting_human  step review  attempts 1  age 15m  waiting on build #d1, raw  waiting reason: dependency cycle: c1 → d1 → c1; waiting on d1  children 2  last run action running 10s m \"tail line\"\n",
		"    c2  Card two  running  step action  attempts 2  age 40s\n",
		"  slim  working  (empty)\n",
		"  silent (1): quiet\n",
		"  frozen: frozenboard\n",
		"other/tools\n  build  working  (empty)\n  ideas  working  (empty)\n",
		"attention:\n  acme/tools/build#c1  Card one  awaiting_human  step review  attempts 1  age 15m\n",
		"  acme/tools/quiet#cQ  Quiet card  awaiting_human  step done  attempts 1  age 2m\n",
		"  other/tools/build#cX  Other card  failed  step 5  attempts 2  age 1m\n",
		"health:\n  model_backoff  acme/tools  model gateway backoff until 2026-03-10T12:15:00Z  until 2026-03-10T12:15:00Z\n",
		"  pull_failed  other/tools  mirror down\n",
		"  invalid_config  acme/tools/ideas  bad board\n",
		"  invalid_config  other/tools/build  bad other\n",
	}
	for _, want := range wantParts {
		if !strings.Contains(out, want) {
			t.Errorf("status output missing %q\n%s", want, out)
		}
	}
}

func TestRun_StatusOverviewJSON(t *testing.T) {
	snap := sampleOverview()
	ts := overviewServer(t, http.StatusOK, overviewJSON(t, snap))
	var stdout bytes.Buffer
	if code := run([]string{"status", "--json", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	var got overview.Snapshot
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if got.Seq != snap.Seq || len(got.Projects) != len(snap.Projects) || got.Thresholds != snap.Thresholds {
		t.Errorf("snapshot = %+v, want seq %d with two projects and default thresholds", got, snap.Seq)
	}
	for _, key := range []string{`"seq": 5`, `"moved_seconds": 600`, `"closed_today": 2`, `"seats"`, `"state": "human"`, `"waiting_reason": "dependency cycle: c1 → d1 → c1; waiting on d1"`} {
		if !strings.Contains(stdout.String(), key) {
			t.Errorf("json missing %s:\n%s", key, stdout.String())
		}
	}
}

func TestRun_StatusOverviewFilter(t *testing.T) {
	ts := overviewServer(t, http.StatusOK, overviewJSON(t, sampleOverview()))

	decodeStatus := func(t *testing.T, args []string, getenv func(string) string) overview.Snapshot {
		t.Helper()
		var stdout bytes.Buffer
		if code := run(append([]string{"status", "--json", "--addr", ts.URL}, args...), nil, &stdout, io.Discard, getenv, ts.Client()); code != 0 {
			t.Fatalf("%v: code = %d", args, code)
		}
		var snap overview.Snapshot
		if err := json.Unmarshal(stdout.Bytes(), &snap); err != nil {
			t.Fatalf("%v: decode: %v\n%s", args, err, stdout.String())
		}
		return snap
	}

	t.Run("board filter spans projects", func(t *testing.T) {
		snap := decodeStatus(t, []string{"--board", "build"}, getenvEmpty)
		if len(snap.Projects) != 2 {
			t.Fatalf("projects = %d, want 2", len(snap.Projects))
		}
		for _, p := range snap.Projects {
			if len(p.Boards) != 1 || p.Boards[0].ID != "build" {
				t.Errorf("%s boards = %+v, want only build", p.Name, p.Boards)
			}
		}
		if len(snap.Attention) != 2 || snap.Attention[0].Board != "build" || snap.Attention[1].Board != "build" {
			t.Errorf("attention = %+v, want the two build items", snap.Attention)
		}
		if len(snap.Health) != 3 {
			t.Errorf("health = %+v, want three build/project items", snap.Health)
		}
		for _, h := range snap.Health {
			if h.Message == "bad board" {
				t.Errorf("health kept the ideas item: %+v", snap.Health)
			}
		}
	})

	t.Run("board only in one project drops the other", func(t *testing.T) {
		snap := decodeStatus(t, []string{"--board", "ideas"}, getenvEmpty)
		if len(snap.Projects) != 1 || snap.Projects[0].Name != "other/tools" || len(snap.Projects[0].Boards) != 1 || snap.Projects[0].Boards[0].ID != "ideas" {
			t.Errorf("projects = %+v", snap.Projects)
		}
		if len(snap.Attention) != 0 {
			t.Errorf("attention = %+v, want none", snap.Attention)
		}
		if len(snap.Health) != 2 || snap.Health[0].Board != "" || snap.Health[1].Board != "" {
			t.Errorf("health = %+v, want only project-level items", snap.Health)
		}
	})

	t.Run("project filter narrows projects attention and health", func(t *testing.T) {
		snap := decodeStatus(t, []string{"--project", "acme/tools"}, getenvEmpty)
		if len(snap.Projects) != 1 || snap.Projects[0].Name != "acme/tools" || len(snap.Projects[0].Boards) != 4 {
			t.Errorf("projects = %+v", snap.Projects)
		}
		if len(snap.Attention) != 2 {
			t.Errorf("attention = %+v, want two acme items", snap.Attention)
		}
		if len(snap.Health) != 2 {
			t.Errorf("health = %+v, want two acme items", snap.Health)
		}
		for _, h := range snap.Health {
			if h.Project != "acme/tools" {
				t.Errorf("health kept %q", h.Project)
			}
		}
	})

	t.Run("project and board together", func(t *testing.T) {
		snap := decodeStatus(t, []string{"--project", "acme/tools", "--board", "quiet"}, getenvEmpty)
		if len(snap.Projects) != 1 || len(snap.Projects[0].Boards) != 1 || snap.Projects[0].Boards[0].ID != "quiet" {
			t.Errorf("projects = %+v", snap.Projects)
		}
		if len(snap.Attention) != 1 || snap.Attention[0].Card != "cQ" {
			t.Errorf("attention = %+v", snap.Attention)
		}
		if len(snap.Health) != 1 || snap.Health[0].Kind != overview.HealthModelBackoff {
			t.Errorf("health = %+v, want the project-level backoff", snap.Health)
		}
	})

	t.Run("project selected by id", func(t *testing.T) {
		snap, err := filterOverview(sampleOverview(), "p1", "")
		if err != nil || len(snap.Projects) != 1 || snap.Projects[0].Name != "acme/tools" {
			t.Errorf("projects = %+v err = %v", snap.Projects, err)
		}
	})

	t.Run("no filters returns the snapshot untouched", func(t *testing.T) {
		in := sampleOverview()
		snap, err := filterOverview(in, "", "")
		if err != nil || len(snap.Projects) != len(in.Projects) || len(snap.Health) != len(in.Health) {
			t.Errorf("filter no-op = %+v err = %v", snap, err)
		}
	})

	for _, tc := range []struct {
		name string
		args []string
		msg  string
	}{
		{"unknown project", []string{"--project", "nope"}, "unknown_project: nope is not served"},
		{"unknown board with project", []string{"--project", "acme/tools", "--board", "nope"}, `unknown_board: no served board "nope"`},
		{"unknown board", []string{"--board", "nope"}, `unknown_board: no served board "nope"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(append([]string{"status", "--addr", ts.URL}, tc.args...), nil, io.Discard, &stderr, getenvEmpty, ts.Client())
			if code != 1 || !strings.Contains(stderr.String(), tc.msg) {
				t.Errorf("code = %d stderr = %q, want %q", code, stderr.String(), tc.msg)
			}
		})
	}

	t.Run("environment defaults", func(t *testing.T) {
		getenv := func(k string) string {
			switch k {
			case "HARNESS_PROJECT":
				return "acme/tools"
			case "HARNESS_BOARD":
				return "quiet"
			}
			return ""
		}
		snap := decodeStatus(t, nil, getenv)
		if len(snap.Projects) != 1 || snap.Projects[0].Name != "acme/tools" || len(snap.Projects[0].Boards) != 1 || snap.Projects[0].Boards[0].ID != "quiet" {
			t.Errorf("env-filtered snapshot = %+v", snap.Projects)
		}
		// An explicit flag overrides the environment default.
		projectOnly := func(k string) string {
			if k == "HARNESS_PROJECT" {
				return "acme/tools"
			}
			return ""
		}
		snap = decodeStatus(t, []string{"--project", "other/tools"}, projectOnly)
		if len(snap.Projects) != 1 || snap.Projects[0].Name != "other/tools" {
			t.Errorf("override snapshot = %+v", snap.Projects)
		}
	})
}

func TestRun_StatusOverviewFoldSilentAndFrozen(t *testing.T) {
	snap := overview.Snapshot{
		Seq:        2,
		Thresholds: overview.DefaultThresholds(),
		Projects: []overview.Project{{
			ID: "p1", Name: "acme/tools",
			Boards: []overview.Board{
				{ID: "quiet", Name: "quiet", Project: "acme/tools", Activity: overview.StateSilent},
				{ID: "old", Name: "old", Project: "acme/tools", Activity: overview.StateSilent},
				{ID: "frozenboard", Name: "frozenboard", Project: "acme/tools", Activity: overview.StateWorking, Frozen: true, Cards: []overview.Card{{ID: "c9"}}},
				{ID: "empty", Name: "empty", Project: "acme/tools", Activity: overview.StateWorking, Empty: true},
			},
		}},
		Attention: []overview.AttentionItem{
			{Project: "acme/tools", Board: "frozenboard", Card: "c9", Title: "Waiting", Verb: overview.VerbAwaitingHuman, Step: "review", Attempts: 1, AgeSeconds: 5},
		},
	}
	ts := overviewServer(t, http.StatusOK, overviewJSON(t, snap))
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := stdout.String()
	for _, want := range []string{
		"  silent (2): quiet, old\n",
		"  frozen: frozenboard\n",
		"  empty  working  (empty)\n",
		"attention:\n  acme/tools/frozenboard#c9  Waiting  awaiting_human  step review  attempts 1  age 5s\n",
		"health: none\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "  frozenboard  working") {
		t.Errorf("frozen board was expanded:\n%s", out)
	}

	empty := overviewServer(t, http.StatusOK, overviewJSON(t, overview.Snapshot{Seq: 1, Thresholds: overview.DefaultThresholds()}))
	stdout.Reset()
	if code := run([]string{"status", "--addr", empty.URL}, nil, &stdout, io.Discard, getenvEmpty, empty.Client()); code != 0 || stdout.String() != "no projects registered\n" {
		t.Errorf("no projects: code = %d output = %q", code, stdout.String())
	}
}

func TestRun_StatusOverviewThresholdsFromSnapshot(t *testing.T) {
	snap := overview.Snapshot{
		Seq:        1,
		Thresholds: overview.Thresholds{MovedSeconds: 120, StalledSeconds: 300, SilentSeconds: 7200},
		Projects:   []overview.Project{{ID: "p1", Name: "acme/tools"}},
	}
	ts := overviewServer(t, http.StatusOK, overviewJSON(t, snap))
	var stdout bytes.Buffer
	if code := run([]string{"status", "--addr", ts.URL}, nil, &stdout, io.Discard, getenvEmpty, ts.Client()); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := stdout.String()
	for _, want := range []string{
		"thresholds moved 2m, stalled 5m, silent 2h\n",
		"acme/tools\n  no boards\n",
		"attention: none\n",
		"health: none\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"10m", "15m", "1h"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("output used default threshold %q:\n%s", unwanted, out)
		}
	}
}

func TestRun_StatusOverviewErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		msg    string
	}{
		{"store unavailable", http.StatusServiceUnavailable, `{"error":{"code":"store_unavailable","message":"the store is not open"}}`, "store_unavailable: the store is not open"},
		{"not json", http.StatusOK, "nope", "decode overview"},
		{"raw error", http.StatusInternalServerError, "oops", "GET /overview"},
	}
	for _, tc := range cases {
		ts := overviewServer(t, tc.status, tc.body)
		var stderr bytes.Buffer
		if code := run([]string{"status", "--addr", ts.URL}, nil, io.Discard, &stderr, getenvEmpty, ts.Client()); code != 1 || !strings.Contains(stderr.String(), tc.msg) {
			t.Errorf("%s: code=%d stderr=%q, want %q", tc.name, code, stderr.String(), tc.msg)
		}
	}

	// Transport, read and URL errors surface from getOverview with the operation prefix.
	var stderr bytes.Buffer
	if code := run([]string{"status", "--addr", "127.0.0.1:1"}, nil, io.Discard, &stderr, getenvEmpty, &http.Client{Timeout: 50 * time.Millisecond}); code != 1 || !strings.Contains(stderr.String(), "GET /overview") {
		t.Errorf("transport: code=%d stderr=%q", code, stderr.String())
	}
	readErrClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{}), Header: make(http.Header)}, nil
	})}
	if _, _, err := getOverview(context.Background(), readErrClient, "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "GET /overview: boom") {
		t.Errorf("read error = %v", err)
	}
	if _, _, err := getOverview(context.Background(), &http.Client{}, "http://[::1"); err == nil || !strings.Contains(err.Error(), "GET /overview") {
		t.Errorf("url error = %v", err)
	}

	ok := overviewServer(t, http.StatusOK, overviewJSON(t, sampleOverview()))
	if snap, code, err := getOverview(context.Background(), nil, ok.URL); err != nil || code != http.StatusOK || snap.Seq != 5 {
		t.Errorf("nil client = %+v code=%d err=%v", snap, code, err)
	}
	if err := cmdStatus(errWriter{}, ok.Client(), ok.URL, "", "", false); err == nil {
		t.Error("expected text write error")
	}
	if err := cmdStatus(errWriter{}, ok.Client(), ok.URL, "", "", true); err == nil {
		t.Error("expected json write error")
	}

	stderr.Reset()
	if code := run([]string{"status", "extra"}, nil, io.Discard, &stderr, getenvEmpty, nil); code != 2 || !strings.Contains(stderr.String(), "Usage: harness status") {
		t.Errorf("extra arg: code=%d stderr=%q", code, stderr.String())
	}
	if code := run([]string{"health", "--json"}, nil, io.Discard, io.Discard, getenvEmpty, nil); code != 2 {
		t.Errorf("--json on health: code=%d", code)
	}
}

func TestRenderOverview_AttentionHealthAndPeek(t *testing.T) {
	snap := overview.Snapshot{
		Seq:        3,
		Thresholds: overview.DefaultThresholds(),
		Seats:      overview.Seats{Used: 1, Agents: 4, Projects: 2},
		Projects: []overview.Project{
			{
				ID: "p1", Name: "acme/tools",
				Throughput: overview.Throughput{Days: []overview.ThroughputDay{{Closed: 0}, {Closed: 0}, {Closed: 0}, {Closed: 0}, {Closed: 0}, {Closed: 0}, {Closed: 0}}},
				Boards: []overview.Board{{
					ID: "build", Name: "build", Project: "acme/tools", Activity: overview.StateWorking,
					Columns: []overview.Column{{ID: "wipcol", Name: "wipcol", State: overview.ColumnStateWaiting, WIP: intPtr(1), Full: true, Ready: 1, Doing: 2, Done: 3, Published: 4}},
					Cards: []overview.Card{
						{
							ID: "c1", Title: "Hover", Column: "wipcol", SubColumn: "doing", Verb: overview.VerbRunning,
							Step: "action", Attempts: 2, AgeSeconds: 75,
							LastRun: &overview.Run{Step: "action", Status: "ok", ElapsedSeconds: 3661, Model: "model-a"},
						},
						{
							ID: "c2", Title: "Raw ref", Column: "wipcol", SubColumn: "ready", Verb: overview.VerbWaitingOnDependency,
							Step: "wait", AgeSeconds: 0,
							WaitingOn: []overview.CardRef{{ID: "rawref"}},
						},
					},
				}},
			},
			{ID: "p2", Name: "other/empty"},
		},
		Attention: []overview.AttentionItem{
			{Project: "acme/tools", Board: "build", Card: "c1", Title: "Hover", Verb: overview.VerbRunning, Step: "action", Attempts: 2, AgeSeconds: 75},
		},
		Health: []overview.HealthItem{
			{Kind: overview.HealthModelBackoff, Project: "acme/tools", Message: "model gateway backoff until T", Until: "T"},
			{Kind: overview.HealthPullFailed, Project: "other/empty", Message: "mirror down"},
			{Kind: overview.HealthInvalidConfig, Project: "acme/tools", Board: "ideas", Message: "bad config"},
		},
	}
	out := renderOverview(snap)
	for _, want := range []string{
		"acme/tools  closed today 0  ▁▁▁▁▁▁▁\n",
		"  build  working\n",
		"    wipcol (full)  wip 1  ready 1  doing 2  done 3  published 4\n",
		"    c1  Hover  running  step action  attempts 2  age 1m15s  last run action ok 1h1m1s model-a\n",
		"    c2  Raw ref  waiting_on_dependency  step wait  attempts 0  age 0s  waiting on rawref\n",
		"other/empty\n  no boards\n",
		"attention:\n  acme/tools/build#c1  Hover  running  step action  attempts 2  age 1m15s\n",
		"health:\n  model_backoff  acme/tools  model gateway backoff until T  until T\n",
		"  pull_failed  other/empty  mirror down\n",
		"  invalid_config  acme/tools/ideas  bad config\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "oldest") {
		t.Errorf("render showed oldest for a board without one:\n%s", out)
	}
	if got := renderOverview(overview.Snapshot{}); got != "no projects registered\n" {
		t.Errorf("empty render = %q", got)
	}
}

func TestRenderOverview_WaitReason(t *testing.T) {
	snap := overview.Snapshot{
		Seq:        6,
		Thresholds: overview.DefaultThresholds(),
		Projects: []overview.Project{{
			ID: "p1", Name: "acme/tools",
			Boards: []overview.Board{{
				ID: "build", Name: "build", Project: "acme/tools", Activity: overview.StateNeedsYou,
				Cards: []overview.Card{
					{ID: "c1", Title: "Cycle", Verb: overview.VerbWaitingOnDependency, Step: "wait",
						WaitingOn:     []overview.CardRef{{Board: "depboard", ID: "d1"}},
						WaitingReason: "dependency cycle: c1 → d1 → c1; waiting on d1"},
					{ID: "c2", Title: "Plain", Verb: overview.VerbWaitingOnDependency, Step: "wait",
						WaitingOn:     []overview.CardRef{{Board: "depboard", ID: "d1"}},
						WaitingReason: "waiting on d1"},
					{ID: "c3", Title: "Reason only", Verb: overview.VerbWaitingOnDependency, Step: "wait",
						WaitingReason: "failed dependency d1"},
				},
			}},
		}},
	}
	out := renderOverview(snap)
	for _, want := range []string{
		"    c1  Cycle  waiting_on_dependency  step wait  attempts 0  age 0s  waiting on depboard #d1  waiting reason: dependency cycle: c1 → d1 → c1; waiting on d1\n",
		"    c2  Plain  waiting_on_dependency  step wait  attempts 0  age 0s  waiting on depboard #d1\n",
		"    c3  Reason only  waiting_on_dependency  step wait  attempts 0  age 0s  waiting reason: failed dependency d1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Plain  waiting_on_dependency  step wait  attempts 0  age 0s  waiting on depboard #d1  waiting reason") {
		t.Errorf("plain reason repeated:\n%s", out)
	}
}

func TestRenderOverview_Verbs(t *testing.T) {
	snap := overview.Snapshot{
		Seq:        4,
		Thresholds: overview.DefaultThresholds(),
		Projects: []overview.Project{{
			ID: "p1", Name: "acme/tools",
			Boards: []overview.Board{{
				ID: "build", Name: "build", Project: "acme/tools", Activity: overview.StateNeedsYou,
				Cards: []overview.Card{
					{ID: "c1", Title: "Run", Verb: overview.VerbRunning, Step: "action"},
					{ID: "c2", Title: "Dep", Verb: overview.VerbWaitingOnDependency, Step: "wait", WaitingOn: []overview.CardRef{{Board: "depboard", ID: "d1"}}},
					{ID: "c3", Title: "Seat", Verb: overview.VerbWaitingForSeat, Step: "wait"},
					{ID: "c4", Title: "Human", Verb: overview.VerbAwaitingHuman, Step: "review"},
					{ID: "c5", Title: "Failed", Verb: overview.VerbFailed, Step: "5", Failed: true},
					{ID: "c6", Title: "Deliver", Verb: overview.VerbDelivering, Step: "publish", ChildrenOpen: 3},
				},
			}},
		}},
	}
	out := renderOverview(snap)
	if !strings.Contains(out, "  build  needs_you\n") {
		t.Errorf("activity missing from render:\n%s", out)
	}
	for _, verb := range []string{
		overview.VerbRunning,
		overview.VerbWaitingOnDependency,
		overview.VerbWaitingForSeat,
		overview.VerbAwaitingHuman,
		overview.VerbFailed,
		overview.VerbDelivering,
	} {
		if !strings.Contains(out, "  "+verb+"  step ") {
			t.Errorf("render missing verb %q:\n%s", verb, out)
		}
	}
	for _, want := range []string{"waiting on depboard #d1", "children 3", "attention: none\n", "health: none\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q:\n%s", want, out)
		}
	}
}

func TestDurationLabelAndSparkline(t *testing.T) {
	cases := []struct {
		sec  int64
		want string
	}{
		{-1, "0s"},
		{0, "0s"},
		{59, "59s"},
		{60, "1m"},
		{90, "1m30s"},
		{3600, "1h"},
		{3660, "1h1m"},
		{3661, "1h1m1s"},
	}
	for _, tc := range cases {
		if got := durationLabel(tc.sec); got != tc.want {
			t.Errorf("durationLabel(%d) = %q, want %q", tc.sec, got, tc.want)
		}
	}
	if got := sparkline(nil); got != "" {
		t.Errorf("sparkline(nil) = %q", got)
	}
	if got := sparkline([]overview.ThroughputDay{{Closed: 0}, {Closed: 0}}); got != "▁▁" {
		t.Errorf("zero sparkline = %q", got)
	}
	if got := sparkline([]overview.ThroughputDay{{Closed: 2}, {Closed: -1}, {Closed: 1}}); got != "█▁▄" {
		t.Errorf("sparkline = %q, want █▁▄", got)
	}
	if got := refLabel(overview.CardRef{ID: "raw"}); got != "raw" {
		t.Errorf("refLabel raw = %q", got)
	}
}
