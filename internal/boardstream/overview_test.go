package boardstream

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/overview"
)

type fakeOverview struct {
	mu    sync.Mutex
	snap  overview.Snapshot
	seq   int64
	err   error
	reads int
}

func (o *fakeOverview) set(s overview.Snapshot, seq int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.snap, o.seq = s, seq
}

func (o *fakeOverview) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.reads
}

func (o *fakeOverview) view(context.Context) (overview.Snapshot, int64, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reads++
	return o.snap, o.seq, o.err
}

func serveOverview(h *Hub, ctx context.Context, conn Conn, since int64, view OverviewView) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		h.ServeOverview(ctx, conn, since, view)
		close(done)
	}()
	return done
}

func nextOverview(t *testing.T, c *fakeConn) OverviewMessage {
	t.Helper()
	select {
	case raw := <-c.raw:
		var m OverviewMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("bad overview message %q: %v", raw, err)
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no overview message")
		return OverviewMessage{}
	}
}

func waitReads(t *testing.T, o *fakeOverview, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for o.count() < n {
		if time.Now().After(deadline) {
			t.Fatalf("reads = %d, want %d", o.count(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func testSnapshot(activity string, used int) overview.Snapshot {
	return overview.Snapshot{
		Thresholds: overview.DefaultThresholds(),
		Seats:      overview.Seats{Used: used, Agents: 4, Projects: 2},
		Projects: []overview.Project{{
			ID: "p1", Name: "acme/tools",
			Boards: []overview.Board{{
				ID: "build", Name: "Build", Project: "acme/tools", Activity: activity,
				Columns: []overview.Column{{ID: "plan", Name: "Plan", State: overview.ColumnStateIdle, Ready: 1}},
			}},
		}},
	}
}

func TestServeOverview_SendsSnapshotOnChange(t *testing.T) {
	h, _ := newHub()
	o := &fakeOverview{snap: testSnapshot(overview.StateWorking, 1), seq: 5}
	ctx, cancel := context.WithCancel(context.Background())
	conn := newConn()
	done := serveOverview(h, ctx, conn, 4, o.view)

	select {
	case raw := <-conn.raw:
		var first OverviewMessage
		if err := json.Unmarshal(raw, &first); err != nil {
			t.Fatalf("bad overview message %q: %v", raw, err)
		}
		if first.Type != TypeOverview || first.Seq != 5 || first.TS != "2026-12-20T09:00:00Z" {
			t.Errorf("first message = %+v", first)
		}
		if first.Data.Seats != (overview.Seats{Used: 1, Agents: 4, Projects: 2}) ||
			len(first.Data.Projects) != 1 || first.Data.Projects[0].Boards[0].Activity != overview.StateWorking {
			t.Errorf("first data = %+v", first.Data)
		}
		for _, key := range []string{`"type":"overview"`, `"ts":"2026-12-20T09:00:00Z"`, `"seq":5`, `"moved_seconds":600`, `"stalled_seconds":900`, `"silent_seconds":3600`, `"activity":"working"`, `"state":"idle"`, `"seats"`, `"projects"`} {
			if !strings.Contains(string(raw), key) {
				t.Errorf("raw lacks %s: %s", key, raw)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no overview message")
	}

	o.set(testSnapshot(overview.StateStalled, 2), 6)
	h.Changed()
	second := nextOverview(t, conn)
	if second.Seq != 6 || second.Data.Seats.Used != 2 || second.Data.Projects[0].Boards[0].Activity != overview.StateStalled {
		t.Errorf("second = %+v", second)
	}
	if second.Data.Thresholds != (overview.Thresholds{MovedSeconds: 600, StalledSeconds: 900, SilentSeconds: 3600}) {
		t.Errorf("thresholds = %+v", second.Data.Thresholds)
	}

	cancel()
	<-done
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("closed = %s", s)
	}
}

func TestServeOverview_BaselineSkipsUnchanged(t *testing.T) {
	h, _ := newHub()
	o := &fakeOverview{snap: testSnapshot(overview.StateWorking, 1), seq: 5}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := newConn()
	done := serveOverview(h, ctx, conn, 5, o.view)
	waitReads(t, o, 1)

	select {
	case raw := <-conn.raw:
		t.Fatalf("baseline sent %s", raw)
	case <-time.After(20 * time.Millisecond):
	}

	h.Changed()
	waitReads(t, o, 2)
	select {
	case raw := <-conn.raw:
		t.Fatalf("dedupe sent %s", raw)
	case <-time.After(20 * time.Millisecond):
	}

	o.set(testSnapshot(overview.StateNeedsYou, 2), 6)
	h.Changed()
	m := nextOverview(t, conn)
	if m.Seq != 6 || m.Data.Projects[0].Boards[0].Activity != overview.StateNeedsYou {
		t.Errorf("changed = %+v", m)
	}
	cancel()
	<-done
}

func TestServeOverview_PollsForThresholdChange(t *testing.T) {
	h, _ := newHub()
	h.overviewPoll = time.Millisecond
	o := &fakeOverview{snap: testSnapshot(overview.StateWorking, 1), seq: 5}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := newConn()
	done := serveOverview(h, ctx, conn, 5, o.view)
	waitReads(t, o, 1)
	select {
	case raw := <-conn.raw:
		t.Fatalf("initial baseline sent %s", raw)
	case <-time.After(5 * time.Millisecond):
	}

	// Same store seq, only the threshold classification moved.
	o.set(testSnapshot(overview.StateSilent, 1), 5)
	m := nextOverview(t, conn)
	if m.Seq != 5 || m.Data.Projects[0].Boards[0].Activity != overview.StateSilent {
		t.Errorf("polled = %+v", m)
	}
	cancel()
	<-done
}

func TestServeOverview_ReadErrorClosesInternal(t *testing.T) {
	h, _ := newHub()
	o := &fakeOverview{err: errors.New("store down")}
	conn := newConn()
	done := serveOverview(h, context.Background(), conn, 0, o.view)
	<-done
	if s := conn.waitClosed(t); s != "1011 error" {
		t.Errorf("closed = %s", s)
	}
}

func TestServeOverview_LogsStreamFields(t *testing.T) {
	h, logs := newHub()
	o := &fakeOverview{snap: testSnapshot(overview.StateWorking, 1), seq: 7}
	ctx, cancel := context.WithCancel(context.Background())
	conn := newConn()
	done := serveOverview(h, ctx, conn, 3, o.view)
	m := nextOverview(t, conn)
	if m.Seq != 7 {
		t.Errorf("catch-up = %+v", m)
	}
	cancel()
	<-done
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("closed = %s", s)
	}
	sub := logs.records(t, "stream subscribed")
	if len(sub) != 1 || sub[0]["stream"] != TypeOverview || sub[0]["since"] != float64(3) {
		t.Errorf("subscribed = %v", sub)
	}
	if _, ok := sub[0]["project"]; ok {
		t.Errorf("overview log has project: %v", sub[0])
	}
	closed := logs.records(t, "stream closed")
	if len(closed) != 1 || closed[0]["stream"] != TypeOverview || closed[0]["reason"] != "client" || closed[0]["seq"] != float64(7) {
		t.Errorf("closed = %v", closed)
	}

	conn2 := newConn()
	done2 := serveOverview(h, context.Background(), conn2, 7, o.view)
	settle(t, h, 1)
	h.Close()
	<-done2
	if s := conn2.waitClosed(t); s != "1001 shutdown" {
		t.Errorf("shutdown closed = %s", s)
	}
	closed = logs.records(t, "stream closed")
	if len(closed) != 2 || closed[1]["reason"] != "shutdown" || closed[1]["seq"] != float64(7) {
		t.Errorf("shutdown closed logs = %v", closed)
	}
	if strings.Contains(logs.b.String(), "board_gone") {
		t.Error("overview stream logged board_gone")
	}
}
