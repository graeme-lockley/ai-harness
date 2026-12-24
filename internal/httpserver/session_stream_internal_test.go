package httpserver

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/session"
)

func TestForwardSessionUpdates(t *testing.T) {
	t.Run("status entry and ignored empty update", func(t *testing.T) {
		src := make(chan session.Update, 4)
		st := api.ProjectSessionStatus{Project: "acme/tools", Model: "fast"}
		entry := api.TranscriptEntry{At: "2026-12-23T13:50:56Z", Kind: api.TranscriptEntryKindText, Text: "hi"}
		src <- session.Update{Status: &st}
		src <- session.Update{}
		src <- session.Update{Entry: &entry}
		close(src)
		out := make(chan []byte, 4)
		forwardSessionUpdates(context.Background(), out, src)
		var msgs []map[string]any
		for b := range out {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("message %s: %v", b, err)
			}
			msgs = append(msgs, m)
		}
		if len(msgs) != 2 || msgs[0]["type"] != "status" || msgs[1]["type"] != "entry" {
			t.Fatalf("messages = %v", msgs)
		}
		if ts, ok := msgs[0]["ts"].(string); !ok || ts == "" {
			t.Errorf("ts = %v", msgs[0]["ts"])
		} else if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
			t.Errorf("ts %q not RFC3339Nano: %v", ts, err)
		}
		data, _ := msgs[1]["data"].(map[string]any)
		if _, present := data["truncated"]; present {
			t.Errorf("live entry carries truncated: %v", data)
		}
	})

	t.Run("cancelled context exits and leaves out open", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		src := make(chan session.Update)
		out := make(chan []byte)
		forwardSessionUpdates(ctx, out, src)
		select {
		case <-out:
			t.Error("out closed on cancel, which ServePush would read as a slow subscriber")
		default:
		}
	})

	t.Run("cancelled while blocked sending", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		src := make(chan session.Update, 1)
		st := api.ProjectSessionStatus{Project: "acme/tools"}
		src <- session.Update{Status: &st}
		out := make(chan []byte)
		done := make(chan struct{})
		go func() {
			forwardSessionUpdates(ctx, out, src)
			close(done)
		}()
		deadline := time.Now().Add(time.Second)
		for len(src) > 0 {
			if time.Now().After(deadline) {
				t.Fatal("update not consumed")
			}
			time.Sleep(time.Millisecond)
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("forward did not return after cancel")
		}
	})
}
