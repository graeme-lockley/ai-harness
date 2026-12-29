package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/internal/boardstream"
	"github.com/graeme-lockley/ai-harness/internal/overview"
)

func getOverview(t *testing.T, addr string) overview.Snapshot {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var snap overview.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /overview = %d %v", resp.StatusCode, err)
	}
	return snap
}

func overviewCard(snap overview.Snapshot, id string) bool {
	for _, p := range snap.Projects {
		for _, b := range p.Boards {
			for _, c := range b.Cards {
				if c.ID == id {
					return true
				}
			}
		}
	}
	return false
}

func TestRun_OverviewWired(t *testing.T) {
	d, addrs := testDeps(commandRepo(t, humanBoard))
	r := start(t, []string{"-home", t.TempDir(), "-agents", "2", "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	snap := getOverview(t, r.addr)
	if snap.Seq == 0 || snap.Thresholds != overview.DefaultThresholds() {
		t.Fatalf("overview snapshot = %+v", snap)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Name != "acme/tools" || len(snap.Projects[0].Boards) != 1 {
		t.Fatalf("overview projects = %+v", snap.Projects)
	}
	if snap.Seats != (overview.Seats{Used: 0, Agents: 2, Projects: 1}) {
		t.Errorf("overview seats = %+v", snap.Seats)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := "ws://" + r.addr + "/ws/overview?since=" + jsonInt(snap.Seq)
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()

	id := postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n"}`, http.StatusCreated).Id
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("overview stream: %v", err)
		}
		var m boardstream.OverviewMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("message %s: %v", data, err)
		}
		if m.Type != boardstream.TypeOverview || m.Seq <= snap.Seq || m.Data.Seq != m.Seq {
			t.Fatalf("overview message = %+v", m)
		}
		if overviewCard(m.Data, id) {
			break
		}
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
