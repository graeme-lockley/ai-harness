package boardstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
	"unicode/utf8"
)

// Log follow defaults: how often a followed log is read for growth, and the most bytes one
// message carries.
const (
	PollInterval = 200 * time.Millisecond
	ChunkSize    = 64 << 10
)

// Message types on the log stream.
const (
	TypeLog = "log"
	TypeEnd = "end"
)

// LogRun is a run whose log is followed. Ended reports its outcome once it has ended.
type LogRun struct {
	Card  string
	Run   string
	Path  string
	Ended func(ctx context.Context) (outcome string, ended bool, err error)
}

// LogMessage is a piece of a followed log.
type LogMessage struct {
	Type string   `json:"type"`
	TS   string   `json:"ts"`
	Data LogChunk `json:"data"`
}

// LogChunk is Text, the log from byte Offset on.
type LogChunk struct {
	Run    string `json:"run"`
	Offset int64  `json:"offset"`
	Text   string `json:"text"`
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

// FollowLog streams run's log to conn from its start, as it grows, until the run ends (then an
// end message and a normal close), ctx ends (the client went), the connection fails, or the hub
// closes.
func (h *Hub) FollowLog(ctx context.Context, conn Conn, run LogRun) {
	s, ok := h.join(conn)
	if !ok {
		return
	}
	defer h.leave(s)
	h.log.InfoContext(ctx, "log followed", "card", run.Card, "run_id", run.Run, "path", run.Path)
	f := &follow{hub: h, conn: conn, run: run}
	e := f.loop(ctx, s)
	conn.Close(e.status, e.reason)
	h.log.InfoContext(ctx, "log follow closed", "card", run.Card, "run_id", run.Run, "reason", e.reason, "bytes", f.offset)
}

// endRun is a followed run that ended.
var endRun = end{"ended", StatusNormal}

type follow struct {
	hub    *Hub
	conn   Conn
	run    LogRun
	offset int64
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

// send writes what the log has grown by. A rune cut at the end is held back for the next read,
// unless the run has ended. A log not yet created has not grown.
func (f *follow) send(ctx context.Context, ended bool) error {
	file, err := os.Open(f.run.Path)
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
		msg, _ := json.Marshal(LogMessage{Type: TypeLog, TS: f.ts(), Data: LogChunk{Run: f.run.Run, Offset: f.offset, Text: string(chunk)}})
		if err := f.conn.Write(ctx, msg); err != nil {
			return err
		}
		f.offset += int64(len(chunk))
		if n < len(buf) {
			return nil
		}
	}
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
