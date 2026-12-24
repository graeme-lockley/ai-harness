package runner

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/execute"
)

// ResultCap is the most bytes of a tool result kept in a transcript entry.
const ResultCap = 16 << 10

// transcript turns Pi's events into the structured transcript, one JSONL entry per finished
// element. A nil writer is a no-op.
type transcript struct {
	mu       sync.Mutex
	w        io.Writer
	now      func() time.Time
	text     strings.Builder
	thinking strings.Builder
	entries  int
}

func newTranscript(w io.Writer, now func() time.Time) *transcript {
	return &transcript{w: w, now: now}
}

func (t *transcript) at() string { return t.now().UTC().Format(time.RFC3339Nano) }

func (t *transcript) write(e api.TranscriptEntry) {
	if t.w == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.At == "" {
		e.At = t.at()
	}
	execute.WriteEntry(t.w, e)
	t.entries++
}

// user records one operator message delivered to Pi, with the text the operator typed and the
// effective delivery mode. An empty text writes nothing.
func (t *transcript) user(text, mode string) {
	if text == "" {
		return
	}
	t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindUser, Text: text,
		Mode: api.TranscriptEntryMode(mode)})
}

func (t *transcript) emit(kind api.TranscriptEntryKind, text string) {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return
	}
	t.write(api.TranscriptEntry{Kind: kind, Text: text})
}

func (t *transcript) event(raw json.RawMessage) {
	var e piEvent
	if json.Unmarshal(raw, &e) != nil {
		return
	}
	switch e.Type {
	case "message_update":
		switch e.AssistantMessageEvent.Type {
		case "text_delta":
			t.text.WriteString(e.AssistantMessageEvent.Delta)
		case "thinking_delta":
			t.thinking.WriteString(e.AssistantMessageEvent.Delta)
		}
	case "message_end":
		if e.Message.Role != "assistant" {
			return
		}
		if e.Message.Content != nil {
			t.text.Reset()
			t.thinking.Reset()
			for _, b := range e.Message.Content {
				switch b.Type {
				case "text":
					t.emit(api.TranscriptEntryKindText, b.Text)
				case "thinking":
					t.emit(api.TranscriptEntryKindThinking, cmp.Or(b.Thinking, b.Text))
				}
			}
		} else {
			t.flush()
		}
		if e.Message.StopReason == "error" {
			t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindError, Message: e.Message.ErrorMessage})
		}
	case "tool_execution_start":
		at := t.at()
		t.write(api.TranscriptEntry{At: at, Kind: api.TranscriptEntryKindTool, CallId: e.ToolCallID,
			Name: e.ToolName, Args: e.Args, StartedAt: at})
	case "tool_execution_end":
		at := t.at()
		result, truncated := capResult(resultText(e.Result.Content))
		t.write(api.TranscriptEntry{At: at, Kind: api.TranscriptEntryKindTool, CallId: e.ToolCallID,
			EndedAt: at, Result: result, Truncated: truncated, Error: e.IsError})
	case "auto_retry_start":
		t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindRetry, Attempt: e.Attempt,
			MaxAttempts: e.MaxAttempts, Message: e.ErrorMessage})
	case "auto_retry_end":
		if e.Success != nil && !*e.Success {
			t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindError, Message: "retries failed: " + e.FinalError})
		}
	case "response":
		if e.Success != nil && !*e.Success {
			t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindError,
				Message: fmt.Sprintf("%s refused: %s", e.Command, e.Error)})
		}
	case "agent_settled":
		t.write(api.TranscriptEntry{Kind: api.TranscriptEntryKindSettled, Aborted: e.Aborted})
	}
}

func (t *transcript) flush() {
	if t.text.Len() > 0 {
		t.emit(api.TranscriptEntryKindText, t.text.String())
		t.text.Reset()
	}
	if t.thinking.Len() > 0 {
		t.emit(api.TranscriptEntryKindThinking, t.thinking.String())
		t.thinking.Reset()
	}
}

// errWriter remembers the first write error so a rebuild fails instead of silently dropping an
// entry.
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	n, err := e.w.Write(p)
	e.err = err
	return n, err
}

// readEventLines reads every JSONL line from r without a scanner token limit.
func readEventLines(r io.Reader) ([][]byte, error) {
	br := bufio.NewReader(r)
	var lines [][]byte
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			lines = append(lines, line)
		}
		if errors.Is(err, io.EOF) {
			return lines, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// eventTime spreads events evenly between start and end by index; one event, or an end not
// after start, puts every entry at start.
func eventTime(start, end time.Time, i, n int) time.Time {
	if n <= 1 || !end.After(start) {
		return start
	}
	return start.Add(time.Duration(int64(end.Sub(start)) * int64(i) / int64(n-1)))
}

// RebuildTranscript converts one run's Pi events into the structured transcript, spreading
// entry times between start and end in event order, and returns how many entries it wrote. The
// events stream is JSONL; a malformed line is skipped, not fatal.
func RebuildTranscript(events io.Reader, w io.Writer, start, end time.Time) (int, error) {
	lines, err := readEventLines(events)
	if err != nil {
		return 0, err
	}
	ew := &errWriter{w: w}
	tr := newTranscript(ew, nil)
	for i, line := range lines {
		tr.now = func() time.Time { return eventTime(start, end, i, len(lines)) }
		tr.event(json.RawMessage(line))
	}
	return tr.entries, ew.err
}

func (t *transcript) stderr(line string) { t.emit(api.TranscriptEntryKindStderr, line) }

func (t *transcript) note(line string) { t.emit(api.TranscriptEntryKindNote, line) }

func resultText(content []piContent) string {
	parts := make([]string, 0, len(content))
	for _, c := range content {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n")
}

func capResult(s string) (string, bool) {
	if len(s) <= ResultCap {
		return s, false
	}
	i := ResultCap
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i], true
}
