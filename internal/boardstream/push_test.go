package boardstream

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func pushMsg(kind string) []byte {
	b, _ := json.Marshal(Message{Type: kind, TS: "2026-12-20T09:00:00Z"})
	return b
}

func readRaw(t *testing.T, c *fakeConn) string {
	t.Helper()
	select {
	case b := <-c.raw:
		return string(b)
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
		return ""
	}
}

func TestServePush_SendsInitialThenUpdates(t *testing.T) {
	h, logs := newHub()
	conn := newConn()
	updates := make(chan []byte, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		h.ServePush(ctx, conn, PushFeed{
			Attrs:   []any{"stream", "session", "project", "acme/tools"},
			Initial: [][]byte{pushMsg("first"), pushMsg("second")},
			Updates: updates,
		})
		close(done)
	}()
	if got := readRaw(t, conn); !strings.Contains(got, `"type":"first"`) {
		t.Fatalf("first = %s", got)
	}
	if got := readRaw(t, conn); !strings.Contains(got, `"type":"second"`) {
		t.Fatalf("second = %s", got)
	}
	updates <- pushMsg("third")
	if got := readRaw(t, conn); !strings.Contains(got, `"type":"third"`) {
		t.Fatalf("third = %s", got)
	}
	cancel()
	<-done
	if s := conn.waitClosed(t); s != "1000 client" {
		t.Errorf("closed = %s", s)
	}
	if r := logs.records(t, "stream subscribed"); len(r) != 1 || r[0]["stream"] != "session" || r[0]["project"] != "acme/tools" {
		t.Errorf("stream subscribed = %v", r)
	}
	if r := logs.records(t, "stream closed"); len(r) != 1 || r[0]["reason"] != "client" || r[0]["stream"] != "session" {
		t.Errorf("stream closed = %v", r)
	}
}

func TestServePush_Ends(t *testing.T) {
	t.Run("queue overflow", func(t *testing.T) {
		h, _ := newHub()
		h.queue = 1
		conn := newConn()
		conn.block = true
		updates := make(chan []byte, 8)
		for i := 0; i < 8; i++ {
			updates <- pushMsg("update")
		}
		done := make(chan struct{})
		go func() {
			h.ServePush(context.Background(), conn, PushFeed{Updates: updates})
			close(done)
		}()
		<-done
		if s := conn.waitClosed(t); s != "1013 slow" {
			t.Errorf("closed = %s", s)
		}
	})
	t.Run("source closes", func(t *testing.T) {
		h, _ := newHub()
		conn := newConn()
		updates := make(chan []byte)
		close(updates)
		done := make(chan struct{})
		go func() {
			h.ServePush(context.Background(), conn, PushFeed{Updates: updates})
			close(done)
		}()
		<-done
		if s := conn.waitClosed(t); s != "1013 slow" {
			t.Errorf("closed = %s", s)
		}
	})
	t.Run("initial write fails", func(t *testing.T) {
		h, _ := newHub()
		conn := newConn()
		conn.writeErr = context.DeadlineExceeded
		updates := make(chan []byte)
		done := make(chan struct{})
		go func() {
			h.ServePush(context.Background(), conn, PushFeed{Initial: [][]byte{pushMsg("first")}, Updates: updates})
			close(done)
		}()
		<-done
		if s := conn.waitClosed(t); s != "1011 error" {
			t.Errorf("closed = %s", s)
		}
	})
	t.Run("ping fails", func(t *testing.T) {
		h, _ := newHub()
		h.ping = time.Millisecond
		conn := newConn()
		conn.pingFailAt = 2
		updates := make(chan []byte)
		done := make(chan struct{})
		go func() {
			h.ServePush(context.Background(), conn, PushFeed{Updates: updates})
			close(done)
		}()
		<-done
		if s := conn.waitClosed(t); s != "1001 ping" {
			t.Errorf("closed = %s", s)
		}
	})
	t.Run("server stops", func(t *testing.T) {
		h, _ := newHub()
		conn := newConn()
		updates := make(chan []byte)
		done := make(chan struct{})
		go func() {
			h.ServePush(context.Background(), conn, PushFeed{Attrs: []any{"stream", "session"}, Updates: updates})
			close(done)
		}()
		settle(t, h, 1)
		go h.Close()
		<-done
		if s := conn.waitClosed(t); s != "1001 shutdown" {
			t.Errorf("closed = %s", s)
		}
	})
	t.Run("hub already closed", func(t *testing.T) {
		h, _ := newHub()
		h.Close()
		conn := newConn()
		h.ServePush(context.Background(), conn, PushFeed{Attrs: []any{"stream", "session"}})
		if s := conn.waitClosed(t); s != "1001 server stopping" {
			t.Errorf("closed = %s", s)
		}
	})
}
