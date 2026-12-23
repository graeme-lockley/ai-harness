package boardstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
	"unicode/utf8"

	"github.com/graeme-lockley/ai-harness/api"
)

// Log follow defaults: how often a followed log is read for growth, and the most bytes one
// message carries.
const (
	PollInterval = 200 * time.Millisecond
	ChunkSize    = 64 << 10
)

// Message types on the log stream.
const (
	TypeLog        = "log"
	TypeTranscript = "transcript"
	TypeEnd        = "end"
)

// FormatText is the format of a log stream's text chunks.
const FormatText = "text"

// LogRun is a run whose log is followed. Path is the text log; Transcript is the agent run's
// transcript path, empty when the run has none. Ended reports its outcome once it has ended.
type LogRun struct {
	Card       string
	Run        string
	Path       string
	Transcript string
	Ended      func(ctx context.Context) (outcome string, ended bool, err error)
}

// LogMessage is a piece of a followed log.
type LogMessage struct {
	Type string   `json:"type"`
	TS   string   `json:"ts"`
	Data LogChunk `json:"data"`
}

// LogChunk is Text, the log from byte Offset on. Format is always FormatText.
type LogChunk struct {
	Run    string `json:"run"`
	Offset int64  `json:"offset"`
	Text   string `json:"text"`
	Format string `json:"format"`
}

// TranscriptMessage is one transcript entry as it lands.
type TranscriptMessage struct {
	Type string          `json:"type"`
	TS   string          `json:"ts"`
	Data TranscriptChunk `json:"data"`
}

// TranscriptChunk is one whole entry of the followed run's transcript.
type TranscriptChunk struct {
	Run   string              `json:"run"`
	Entry api.TranscriptEntry `json:"entry"`
}

// EndMessage is the last message on a log stream: the run ended with Outcome.
type EndMessage struct {
	Type string `json:"type"`
	TS   string `json:"ts"`
	Data LogEnd `json:"data"`
}

// LogEnd is how the followed run ended.
type LogEnd struct {
	Run     string `json:"run"`
	Outcome string `json:"outcome"`
}

// FollowLog streams run's text log to conn from its start, as it grows, until the run ends (then
// an end message and a normal close), ctx ends (the client went), the connection fails, or the
// hub closes.
func (h *Hub) FollowLog(ctx context.Context, conn Conn, run LogRun) {
	h.follow(ctx, conn, run, false)
}

// FollowTranscript streams run's transcript to conn one whole entry at a time as lines land,
// waiting for a not-yet-created file, until the run ends (then an end message and a normal
// close), ctx ends, the connection fails, or the hub closes.
func (h *Hub) FollowTranscript(ctx context.Context, conn Conn, run LogRun) {
	h.follow(ctx, conn, run, true)
}

func (h *Hub) follow(ctx context.Context, conn Conn, run LogRun, transcript bool) {
	s, ok := h.join(conn)
	if !ok {
		return
	}
	defer h.leave(s)
	path, kind := run.Path, "log"
	if transcript {
		path, kind = run.Transcript, "transcript"
	}
	h.log.InfoContext(ctx, kind+" followed", "card", run.Card, "run_id", run.Run, "path", path)
	f := &follow{hub: h, conn: conn, run: run, path: path, transcript: transcript}
	e := f.loop(ctx, s)
	conn.Close(e.status, e.reason)
	h.log.InfoContext(ctx, kind+" follow closed", "card", run.Card, "run_id", run.Run, "reason", e.reason, "bytes", f.offset)
}

// endRun is a followed run that ended.
var endRun = end{"ended", StatusNormal}

type follow struct {
	hub        *Hub
	conn       Conn
	run        LogRun
	path       string
	transcript bool
	offset     int64
}

func (f *follow) loop(ctx context.Context, s *sub) end {
	t := time.NewTicker(f.hub.poll)
	defer t.Stop()
	for {
		outcome, ended, err := f.run.Ended(ctx)
		if err != nil {
			return f.failed(ctx, endError)
		}
		if err := f.send(ctx, ended); err != nil {
			return f.failed(ctx, endError)
		}
		if ended {
			msg, _ := json.Marshal(EndMessage{Type: TypeEnd, TS: f.ts(), Data: LogEnd{Run: f.run.Run, Outcome: outcome}})
			if err := f.conn.Write(ctx, msg); err != nil {
				return f.failed(ctx, endError)
			}
			return endRun
		}
		select {
		case <-ctx.Done():
			return endClient
		case <-s.stop:
			return endShutdown
		case <-t.C:
		}
	}
}

// failed is e, or the client going when that is why it failed.
func (f *follow) failed(ctx context.Context, e end) end {
	if ctx.Err() != nil {
		return endClient
	}
	return e
}

func (f *follow) ts() string { return f.hub.now().UTC().Format(time.RFC3339Nano) }

func (f *follow) send(ctx context.Context, ended bool) error {
	if f.transcript {
		return f.sendTranscript(ctx, ended)
	}
	return f.sendText(ctx, ended)
}

// sendText writes what the log has grown by. A rune cut at the end is held back for the next
// read, unless the run has ended. A log not yet created has not grown.
func (f *follow) sendText(ctx context.Context, ended bool) error {
	file, err := os.Open(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	buf := make([]byte, ChunkSize)
	for {
		n, err := file.ReadAt(buf, f.offset)
		if err != nil && err != io.EOF {
			return err
		}
		chunk := buf[:n]
		if !ended {
			chunk = chunk[:whole(chunk)]
		}
		if len(chunk) == 0 {
			return nil
		}
		msg, _ := json.Marshal(LogMessage{Type: TypeLog, TS: f.ts(), Data: LogChunk{Run: f.run.Run, Offset: f.offset, Text: string(chunk), Format: FormatText}})
		if err := f.conn.Write(ctx, msg); err != nil {
			return err
		}
		f.offset += int64(len(chunk))
		if n < len(buf) {
			return nil
		}
	}
}

// sendTranscript writes what the transcript has grown by, one whole JSONL entry per message. A
// line cut at the end is held back for the next read, unless the run has ended. A transcript not
// yet created has not grown.
func (f *follow) sendTranscript(ctx context.Context, ended bool) error {
	file, err := os.Open(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.NewSectionReader(file, f.offset, 1<<62))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[:i+1]
	} else if !ended {
		return nil
	}
	for start := 0; start < len(data); {
		end := bytes.IndexByte(data[start:], '\n')
		next := len(data)
		if end >= 0 {
			next = start + end + 1
		} else {
			end = len(data) - start
		}
		if err := f.transcriptEntry(ctx, data[start:start+end]); err != nil {
			return err
		}
		f.offset += int64(next - start)
		start = next
	}
	return nil
}

// transcriptEntry sends one transcript line, skipping blank lines.
func (f *follow) transcriptEntry(ctx context.Context, raw []byte) error {
	line := bytes.TrimSpace(raw)
	if len(line) == 0 {
		return nil
	}
	var e api.TranscriptEntry
	if err := json.Unmarshal(line, &e); err != nil {
		return err
	}
	if e.At == "" || !e.Kind.Valid() {
		return errors.New("malformed transcript entry")
	}
	msg, _ := json.Marshal(TranscriptMessage{Type: TypeTranscript, TS: f.ts(), Data: TranscriptChunk{Run: f.run.Run, Entry: e}})
	return f.conn.Write(ctx, msg)
}

// whole is the length of b without a rune cut short at its end.
func whole(b []byte) int {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if utf8.FullRune(b[i:]) {
				return len(b)
			}
			return i
		}
	}
	return len(b)
}
