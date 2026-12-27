package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/boardstream"
)

// humanBoard keeps every card in human columns, so only the coordinator's start and the test's
// answers move cards.
const humanBoard = `id: build
version: 1
entry: intake
columns:
  - id: intake
    wip: unlimited
    action: { type: human }
    gates:
      - { id: review, type: human }
  - id: approve
    wip: 1
    action: { type: human }
`

func boardSnapshot(t *testing.T, addr string) api.BoardsSnapshot {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/boards?project=acme/tools&board=build")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var snap api.BoardsSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /boards = %d %v", resp.StatusCode, err)
	}
	return snap
}

func streamURL(addr string, since int64) string {
	return fmt.Sprintf("ws://%s/ws/board?project=acme/tools&board=build&since=%d", addr, since)
}

func dialStream(t *testing.T, addr string, since int64) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, streamURL(addr, since), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// nextBoard reads stream messages until ok accepts one, failing if none does in time.
func nextBoard(t *testing.T, c *websocket.Conn, ok func(boardstream.Message, api.Board) bool) boardstream.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		var m boardstream.Message
		var raw struct {
			Data struct {
				Board api.Board `json:"board"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &m); err != nil || json.Unmarshal(data, &raw) != nil {
			t.Fatalf("message %s: %v", data, err)
		}
		if ok(m, raw.Data.Board) {
			return m
		}
	}
}

func inColumn(b api.Board, column, sub, id string) bool {
	for _, c := range b.Columns {
		if c.Id == column {
			return containsCard(map[string][]api.CardRef{"ready": c.Ready, "doing": c.Doing, "done": c.Done, "published": c.Published}[sub], id)
		}
	}
	return false
}

func TestRun_BoardStream(t *testing.T) {
	d, addrs := testDeps(commandRepo(t, humanBoard))
	r := start(t, []string{"-home", t.TempDir(), "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	snap := boardSnapshot(t, r.addr)
	c := dialStream(t, r.addr, snap.Seq)
	id := postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n"}`, http.StatusCreated).Id
	started := nextBoard(t, c, func(_ boardstream.Message, b api.Board) bool { return inColumn(b, "intake", "doing", id) })
	if started.Type != boardstream.TypeBoard || started.Seq <= snap.Seq || started.Data.Project.Name != "acme/tools" {
		t.Fatalf("coordinator's start = %+v", started)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")

	postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"built"}`, http.StatusOK)
	c = dialStream(t, r.addr, started.Seq)
	nextBoard(t, c, func(m boardstream.Message, b api.Board) bool {
		awaiting := ""
		for _, ref := range b.Columns[0].Doing {
			awaiting = ref.Awaiting
		}
		if m.Seq <= started.Seq || awaiting != "review" {
			t.Fatalf("after reconnecting, the first message is the missed answer: seq %d awaiting %q", m.Seq, awaiting)
		}
		return true
	})
	postCard(t, r.addr, "/cards/"+id+"/answer", `{"outcome":"pass","note":"reviewed"}`, http.StatusOK)
	nextBoard(t, c, func(_ boardstream.Message, b api.Board) bool { return inColumn(b, "approve", "doing", id) })
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// TestRun_SlowSubscriberDropped holds a subscriber that never reads, behind a tiny receive
// buffer, while cards keep being added and started, until the server drops it as slow.
func TestRun_SlowSubscriberDropped(t *testing.T) {
	d, addrs := testDeps(commandRepo(t, humanBoard))
	r := start(t, []string{"-home", t.TempDir(), "-log-format", "json", "-repos", "https://github.com/acme/tools"}, d, addrs)
	defer r.stop(t)

	dialer := &net.Dialer{Control: func(_, _ string, rc syscall.RawConn) error {
		var serr error
		err := rc.Control(func(fd uintptr) { serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 1024) })
		if err != nil {
			return err
		}
		return serr
	}}
	client := &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	slow, _, err := websocket.Dial(ctx, streamURL(r.addr, 0), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	defer slow.CloseNow()

	var last string
	for deadline := time.Now().Add(60 * time.Second); !strings.Contains(r.stderr.String(), `"reason":"slow"`); {
		if time.Now().After(deadline) {
			t.Fatalf("the slow subscriber was never dropped:\n%s", r.stderr.String())
		}
		last = postCard(t, r.addr, "/cards", `{"board":"build","template":"story","submit":true,"content":"---\ntitle: Card\n---\n"}`, http.StatusCreated).Id
	}
	waitBoards(t, r.addr, func(s api.BoardsSnapshot) bool { return inColumn(s.Projects[0].Boards[0], "intake", "doing", last) })
	if closed := byMsg(jsonRecords(t, r.stderr.String()), "stream closed"); len(closed) != 1 || closed[0]["reason"] != "slow" ||
		closed[0]["board"] != "build" || closed[0]["project"] != "acme/tools" {
		t.Errorf("stream closed = %v", closed)
	}
}
