package runner

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
)

func decodeEntries(t *testing.T, s string) []api.TranscriptEntry {
	t.Helper()
	var out []api.TranscriptEntry
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if line == "" {
			continue
		}
		var e api.TranscriptEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("bad transcript line %q: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

func TestTranscript(t *testing.T) {
	var b bytes.Buffer
	now := func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC) }
	tr := newTranscript(&b, now)
	long := "a" + strings.Repeat("é", ResultCap/2+5)
	for _, e := range []string{
		`not json`,
		`{"type":"agent_start"}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"toolcall_delta","delta":"ignored"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"deep "}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"\n"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"hello\n"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop"}}`,
		`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"stale"}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"t1"},{"type":"thinking","text":"t2"},{"type":"text","text":"a\n\n"},{"type":"text","text":"\n"},{"type":"image"},{"type":"text","text":"b"}]}}`,
		`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"prompt"}]}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"429"}}`,
		`{"type":"tool_execution_start","toolName":"read","toolCallId":"call-1","args":{"path":"a.go"}}`,
		`{"type":"tool_execution_end","toolName":"read","toolCallId":"call-1","isError":false,"result":{"content":[{"text":"ok"},{"text":"done"}]}}`,
		`{"type":"tool_execution_start","toolName":"bash","toolCallId":"call-2","args":{"command":"big"}}`,
		`{"type":"tool_execution_end","toolName":"bash","toolCallId":"call-2","isError":true,"result":{"content":[{"text":"` + long + `"}]}}`,
		`{"type":"auto_retry_start","attempt":2,"maxAttempts":4,"errorMessage":"529"}`,
		`{"type":"auto_retry_end","success":true}`,
		`{"type":"auto_retry_end"}`,
		`{"type":"auto_retry_end","success":false,"finalError":"gave up"}`,
		`{"type":"response","command":"prompt","success":true}`,
		`{"type":"response","command":"prompt","success":false,"error":"no model"}`,
		`{"type":"agent_settled","aborted":true}`,
		`{"type":"agent_settled"}`,
	} {
		tr.event(json.RawMessage(e))
	}
	tr.stderr("line\n\n")
	tr.stderr("\n")
	tr.note("the note\n")

	got := decodeEntries(t, b.String())
	at := "2026-01-02T03:04:05.000000006Z"
	want := []api.TranscriptEntry{
		{At: at, Kind: api.TranscriptEntryKindText, Text: "hello"},
		{At: at, Kind: api.TranscriptEntryKindThinking, Text: "deep "},
		{At: at, Kind: api.TranscriptEntryKindThinking, Text: "t1"},
		{At: at, Kind: api.TranscriptEntryKindThinking, Text: "t2"},
		{At: at, Kind: api.TranscriptEntryKindText, Text: "a"},
		{At: at, Kind: api.TranscriptEntryKindText, Text: "b"},
		{At: at, Kind: api.TranscriptEntryKindError, Message: "429"},
		{At: at, Kind: api.TranscriptEntryKindTool, CallId: "call-1", Name: "read", Args: map[string]any{"path": "a.go"}, StartedAt: at},
		{At: at, Kind: api.TranscriptEntryKindTool, CallId: "call-1", EndedAt: at, Result: "ok\ndone"},
		{At: at, Kind: api.TranscriptEntryKindTool, CallId: "call-2", Name: "bash", Args: map[string]any{"command": "big"}, StartedAt: at},
		{At: at, Kind: api.TranscriptEntryKindTool, CallId: "call-2", EndedAt: at, Result: long[:ResultCap-1], Truncated: true, Error: true},
		{At: at, Kind: api.TranscriptEntryKindRetry, Attempt: 2, MaxAttempts: 4, Message: "529"},
		{At: at, Kind: api.TranscriptEntryKindError, Message: "retries failed: gave up"},
		{At: at, Kind: api.TranscriptEntryKindError, Message: "prompt refused: no model"},
		{At: at, Kind: api.TranscriptEntryKindSettled, Aborted: true},
		{At: at, Kind: api.TranscriptEntryKindSettled},
		{At: at, Kind: api.TranscriptEntryKindStderr, Text: "line"},
		{At: at, Kind: api.TranscriptEntryKindNote, Text: "the note"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d:\n%s", len(got), len(want), b.String())
	}
	for i := range want {
		gj, _ := json.Marshal(got[i])
		wj, _ := json.Marshal(want[i])
		if string(gj) != string(wj) {
			t.Errorf("entry %d = %s, want %s", i, gj, wj)
		}
	}
}

func TestTranscriptNilWriterIsNoOp(t *testing.T) {
	tr := newTranscript(nil, time.Now)
	tr.event(json.RawMessage(`{"type":"tool_execution_start","toolName":"bash"}`))
	tr.stderr("line")
	tr.note("note")
}
