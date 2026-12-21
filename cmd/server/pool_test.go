package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
)

func getAgents(t *testing.T, addr string) api.HealthAgents {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/agents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var a api.HealthAgents
	if err := json.NewDecoder(resp.Body).Decode(&a); resp.StatusCode != http.StatusOK || err != nil {
		t.Fatalf("GET /agents = %d %v", resp.StatusCode, err)
	}
	return a
}

func putAgents(t *testing.T, addr, body string, status int) api.AgentsSet {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, "http://"+addr+"/agents", strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var set api.AgentsSet
	_ = json.NewDecoder(resp.Body).Decode(&set)
	if resp.StatusCode != status {
		t.Fatalf("PUT /agents %s = %d", body, resp.StatusCode)
	}
	return set
}

func dial(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// nextAgents reads the agents stream until a pool satisfies ok.
func nextAgents(t *testing.T, c *websocket.Conn, ok func(api.HealthAgents) bool) api.HealthAgents {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("agents stream: %v", err)
		}
		var m boardstream.AgentsMessage
		if err := json.Unmarshal(data, &m); err != nil || m.Type != boardstream.TypeAgents {
			t.Fatalf("message %s: %v", data, err)
		}
		if ok(m.Data) {
			return m.Data
		}
	}
}

func serverYAML(t *testing.T, home string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "server.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRun_AgentsResizeLive(t *testing.T) {
	t.Setenv("FAKE_RUNNER_DELAY", "1500ms")
	r, home, restart := agentHome(t, "slow", agentBoard, "# the pool\nmodels:\n  cheap: litellm/deepseek-v4-flash\nagents: 1 # one at a time\n")
	defer r.stop(t)
	if a := getAgents(t, r.addr); a.Slots != 1 || a.Held != 0 || len(a.Running) != 0 {
		t.Fatalf("server.yaml agents = %+v", a)
	}
	ws := dial(t, "ws://"+r.addr+"/ws/agents")
	nextAgents(t, ws, func(a api.HealthAgents) bool { return a.Slots == 1 })

	a := submitAgentCard(t, r.addr)
	nextAgents(t, ws, func(p api.HealthAgents) bool {
		return len(p.Running) == 1 && p.Running[0].CardId == a && p.Running[0].PiStatus == "running"
	})
	set := putAgents(t, r.addr, `{"agents": 0}`, http.StatusOK)
	if set.Previous != 1 || set.Agents.Slots != 0 || set.Agents.Held != 1 || set.Note != "" {
		t.Errorf("burn-down = %+v", set)
	}
	nextAgents(t, ws, func(p api.HealthAgents) bool { return p.Slots == 0 && p.Held == 1 })

	b := submitAgentCard(t, r.addr)
	waitCard(t, r.addr, a, closed)
	nextAgents(t, ws, func(p api.HealthAgents) bool { return p.Held == 0 })
	time.Sleep(300 * time.Millisecond)
	if c := getCard(t, r.addr, b); c.Position.Column != "build" || c.Running != "" {
		t.Errorf("a card started with no slot free: %+v running %q", c.Position, c.Running)
	}
	putAgents(t, r.addr, `{"agents": 1}`, http.StatusOK)
	waitCard(t, r.addr, b, closed)

	putAgents(t, r.addr, `{"agents": -1}`, http.StatusBadRequest)
	putAgents(t, r.addr, `{}`, http.StatusBadRequest)
	if cfg := serverYAML(t, home); !strings.Contains(cfg, "# the pool\n") || !strings.Contains(cfg, "agents: 1 # one at a time\n") ||
		!strings.Contains(cfg, "cheap: litellm/deepseek-v4-flash") {
		t.Errorf("server.yaml = %q", cfg)
	}
	r.stop(t)
	recs := jsonRecords(t, r.stderr.String())
	if s := byMsg(recs, "agents set"); len(s) != 2 || s[0]["from"] != float64(1) || s[0]["to"] != float64(0) || s[0]["held"] != float64(1) ||
		s[1]["to"] != float64(1) || s[0]["path"] != filepath.Join(home, "server.yaml") {
		t.Errorf("agents set = %v", s)
	}
	if s := byMsg(recs, "stream subscribed"); len(s) != 1 || s[0]["stream"] != "agents" {
		t.Errorf("stream subscribed = %v", s)
	}

	r = restart()
	if a := getAgents(t, r.addr); a.Slots != 1 {
		t.Errorf("the saved size after a restart = %d", a.Slots)
	}
	r.stop(t)
	r = restart("-agents", "3")
	if a := getAgents(t, r.addr); a.Slots != 3 {
		t.Errorf("--agents wins at start: %d", a.Slots)
	}
	if set := putAgents(t, r.addr, `{"agents": 2}`, http.StatusOK); set.Previous != 3 || !strings.Contains(set.Note, "--agents") {
		t.Errorf("set under --agents = %+v", set)
	}
	r.stop(t)
	r = restart()
	defer r.stop(t)
	if a := getAgents(t, r.addr); a.Slots != 2 {
		t.Errorf("a size set under --agents is still saved: %d", a.Slots)
	}
}

func TestRun_LogFollow(t *testing.T) {
	t.Setenv("FAKE_RUNNER_DELAY", "1s")
	r, _ := agentServer(t, "slow", "1")
	defer r.stop(t)
	id := submitAgentCard(t, r.addr)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get("http://" + r.addr + "/logs?slot=0")
		if err != nil {
			t.Fatal(err)
		}
		var l api.RunLogRead
		_ = json.NewDecoder(resp.Body).Decode(&l)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if l.Card != id || l.Step != "action" {
				t.Errorf("log read = %+v", l)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET /logs?slot=0 = %d", resp.StatusCode)
		}
	}

	c := dial(t, "ws://"+r.addr+"/ws/logs?card="+id[:8])
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var text strings.Builder
	var end boardstream.EndMessage
	for end.Type == "" {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("log stream: %v", err)
		}
		var chunk boardstream.LogMessage
		if json.Unmarshal(data, &chunk); chunk.Type == boardstream.TypeLog {
			text.WriteString(chunk.Data.Text)
			continue
		}
		json.Unmarshal(data, &end)
	}
	if end.Type != boardstream.TypeEnd || end.Data.Outcome != "ok" || !strings.Contains(text.String(), "assistant: Working on it.\n") ||
		!strings.Contains(text.String(), "harness: agent finished: ok\n") {
		t.Errorf("end %+v after %q", end, text.String())
	}
	if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("close = %v", err)
	}
	waitCard(t, r.addr, id, closed)
	r.stop(t)
	recs := jsonRecords(t, r.stderr.String())
	if f := byMsg(recs, "log followed"); len(f) != 1 || f[0]["card"] != id {
		t.Errorf("log followed = %v", f)
	}
	if f := byMsg(recs, "log follow closed"); len(f) != 1 || f[0]["reason"] != "ended" || f[0]["bytes"].(float64) != float64(len(text.String())) {
		t.Errorf("log follow closed = %v", f)
	}
}
