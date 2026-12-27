// Command fakerunner stands in for harness-runner in tests: it dials HARNESS_RUNNER_URL with
// HARNESS_RUNNER_TOKEN and plays a script instead of running Pi.
//
// FAKE_RUNNER is a comma-separated list of scripts; with FAKE_RUNNER_STATE naming a counter
// file, each run plays the next script (the last one repeats), else every run plays the first.
// Every run writes the prompt it was sent to $PROJECT_HOME/.harness/prompt.md and the raw run
// payload to run-payload.json there (or under the run cwd when PROJECT_HOME is unset).
//
// Scripts:
//
//	ok          events, a card edit, output with a summary and facts, result ok
//	stuck       events, result stuck "the model fell over"
//	giveup      output {"outcome":"stuck"}, result ok
//	unavailable result with the model-gateway unavailable outcome
//	odd         result with an unknown outcome
//	hang        acks the run (and a cancel) but never reports
//	slow        like ok, after FAKE_RUNNER_DELAY
//	env         prints PROJECT_HOME, HARNESS_CARD and whether HARNESS_REQUIREMENTS is set, then ok
//	activity    emits assistant text, a long tool-call start, failed tool output with a secret, a retry and raw noise, then ok
//	disconnect  closes the connection after the run is acked
//	exit        exits 3 without connecting
//	silent      never connects
//	plainget    makes a plain HTTP request with its token, then never connects
//	badtoken    dials with the wrong token, then with its own token twice
//	sess-ok     session: acks session, sends a short event stream, waits for end
//	sess-command session: acks session, answers prompt/abort/command, waits for end
//	sess-exited session: acks session, sends events, then exited {code: 7, signal: SIGTERM}
//	sess-hang   session: acks session and waits until the connection closes (ignores end)
//	sess-disconnect session: acks session, closes the connection and exits 1
//	sess-exit   exits 3 without connecting
//	sess-noack  session: receives session, never acks it
//	sess-env    session: prints the session environment, then waits for end
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type message struct {
	Type    string          `json:"type"`
	TS      string          `json:"ts"`
	RunID   string          `json:"run_id,omitempty"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func main() { os.Exit(run()) }

func script() string {
	scripts := strings.Split(os.Getenv("FAKE_RUNNER"), ",")
	state := os.Getenv("FAKE_RUNNER_STATE")
	if state == "" {
		return scripts[0]
	}
	b, _ := os.ReadFile(state)
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	os.WriteFile(state, []byte(strconv.Itoa(n+1)), 0o644)
	return scripts[min(n, len(scripts)-1)]
}

func dial(ctx context.Context, token string) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(ctx, os.Getenv("HARNESS_RUNNER_URL"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}},
	})
	return c, err
}

func run() int {
	ctx := context.Background()
	mode := script()
	token := os.Getenv("HARNESS_RUNNER_TOKEN")
	switch mode {
	case "exit", "sess-exit":
		return 3
	case "silent":
		time.Sleep(time.Hour)
	case "plainget":
		// A plain request with the right token is no WebSocket; the run never connects.
		url := "http" + strings.TrimPrefix(os.Getenv("HARNESS_RUNNER_URL"), "ws")
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			fmt.Println("fakerunner: plain get", resp.StatusCode)
		}
		time.Sleep(time.Hour)
	case "badtoken":
		if _, err := dial(ctx, "wrong"); err == nil {
			fmt.Println("fakerunner: wrong token accepted")
		}
		c, err := dial(ctx, token)
		if err != nil {
			fmt.Println("fakerunner: own token refused")
			return 1
		}
		if _, err := dial(ctx, token); err == nil {
			fmt.Println("fakerunner: token used twice")
		} else {
			fmt.Println("fakerunner: second use refused")
		}
		c.Close(websocket.StatusNormalClosure, "")
		return 0
	}
	c, err := dial(ctx, token)
	if err != nil {
		fmt.Println("fakerunner:", err)
		return 1
	}
	defer c.CloseNow()
	runID := os.Getenv("HARNESS_RUN_ID")
	send := func(typ, id string, payload any) {
		m := message{Type: typ, TS: time.Now().UTC().Format(time.RFC3339Nano), RunID: runID, ID: id}
		if payload != nil {
			m.Payload, _ = json.Marshal(payload)
		}
		data, _ := json.Marshal(m)
		c.Write(ctx, websocket.MessageText, data)
	}
	read := func() (message, bool) {
		_, data, err := c.Read(ctx)
		if err != nil {
			return message{}, false
		}
		var m message
		json.Unmarshal(data, &m)
		return m, true
	}

	send("ready", "", map[string]int{"pid": os.Getpid()})
	m, ok := read()
	if !ok {
		return 1
	}
	if strings.HasPrefix(mode, "sess-") {
		return serveSession(ctx, c, mode, m, send, read)
	}
	if m.Type != "run" {
		return 1
	}
	var p struct{ Prompt, Model, Cwd string }
	json.Unmarshal(m.Payload, &p)
	send("ack", m.ID, nil)
	home := os.Getenv("PROJECT_HOME")
	if home == "" {
		home = p.Cwd
	}
	harness := filepath.Join(home, ".harness")
	os.MkdirAll(harness, 0o755)
	os.WriteFile(filepath.Join(harness, "prompt.md"), []byte(p.Prompt), 0o644)
	os.WriteFile(filepath.Join(harness, "run-payload.json"), m.Payload, 0o644)

	event := func(e any) { send("pi_event", "", e) }
	switch mode {
	case "hang":
		for {
			m, ok := read()
			if !ok {
				return 1
			}
			if m.Type == "cancel" {
				send("ack", m.ID, nil)
			}
		}
	case "disconnect":
		c.Close(websocket.StatusNormalClosure, "")
		return 1
	case "slow":
		d, _ := time.ParseDuration(os.Getenv("FAKE_RUNNER_DELAY"))
		time.Sleep(d)
		mode = "ok"
	case "env":
		for _, k := range []string{"PROJECT_HOME", "HARNESS_CARD", "HARNESS_REQUIREMENTS"} {
			v, ok := os.LookupEnv(k)
			fmt.Printf("env %s=%s set=%v\n", k, v, ok)
		}
		mode = "ok"
	case "activity":
		event(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "SECRET-PROSE"}})
		event(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "stopReason": "stop"}})
		event(map[string]any{"type": "tool_execution_start", "toolName": "read", "toolCallId": "call-2", "args": map[string]any{"path": strings.Repeat("long-path-", 20)}})
		event(map[string]any{"type": "tool_execution_end", "toolName": "bash", "toolCallId": "call-1", "isError": true,
			"result": map[string]any{"content": []map[string]any{{"type": "text", "text": "SECRET-TOOL-RESULT"}}}})
		event(map[string]any{"type": "auto_retry_start", "attempt": 1, "maxAttempts": 2, "errorMessage": "SECRET-RETRY"})
		c.Write(ctx, websocket.MessageText, []byte("RAW-NOISE"))
	}

	c.Write(ctx, websocket.MessageText, []byte("not json"))
	event(map[string]any{"type": "agent_start"})
	event(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "Working on "}})
	event(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "it.\n"}})
	event(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "stopReason": "stop"}})
	event(map[string]any{"type": "tool_execution_start", "toolName": "bash", "toolCallId": "call-1", "args": map[string]any{"command": "go test ./..."}})
	event(map[string]any{"type": "tool_execution_end", "toolName": "bash", "toolCallId": "call-1", "isError": true,
		"result": map[string]any{"content": []map[string]any{{"type": "text", "text": "FAIL\nexit 1"}}}})
	send("pi_stderr", "", map[string]string{"line": "model: " + p.Model})

	outcome, summary := "ok", ""
	switch mode {
	case "ok":
		card := os.Getenv("HARNESS_CARD")
		b, _ := os.ReadFile(card)
		os.WriteFile(card, append(b, "\nEdited by the agent.\n"...), 0o644)
		os.WriteFile(os.Getenv("HARNESS_OUTPUT"), []byte(`{"summary":"did it","facts":{"agent":"yes"}}`), 0o644)
	case "stuck":
		outcome, summary = "stuck", "the model fell over"
	case "unavailable":
		outcome, summary = "unavailable", "gateway down (UND_ERR_CONNECT_TIMEOUT)"
	case "giveup":
		os.WriteFile(os.Getenv("HARNESS_OUTPUT"), []byte(`{"outcome":"stuck","summary":"cannot do it"}`), 0o644)
	case "odd":
		outcome = "maybe"
	}
	event(map[string]any{"type": "agent_settled", "aborted": false})
	send("result", "result", map[string]string{"outcome": outcome, "summary": summary})
	for {
		m, ok := read()
		if !ok || m.Type == "ack" {
			return 0
		}
	}
}

// serveSession plays a project session: ack `session`, then answer prompts, aborts, commands
// and end as the script says. It records every message as JSONL under PROJECT_HOME.
func serveSession(ctx context.Context, c *websocket.Conn, mode string, sessionMsg message,
	send func(typ, id string, payload any), read func() (message, bool)) int {
	if sessionMsg.Type != "session" {
		return 1
	}
	if home := os.Getenv("PROJECT_HOME"); home != "" {
		if f, err := os.OpenFile(filepath.Join(home, "session-commands.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			json.NewEncoder(f).Encode(sessionMsg)
			f.Close()
		}
	}
	if mode == "sess-noack" {
		time.Sleep(time.Hour)
		return 1
	}
	send("ack", sessionMsg.ID, nil)
	event := func(e any) { send("pi_event", "", e) }
	announce := func() {
		event(map[string]any{"type": "agent_start"})
		event(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "delta": "Working on it.\n"}})
		event(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "stopReason": "stop"}})
		send("pi_stderr", "", map[string]string{"line": "session ready"})
		event(map[string]any{"type": "agent_settled", "aborted": false})
	}
	switch mode {
	case "sess-disconnect":
		c.Close(websocket.StatusNormalClosure, "")
		return 1
	case "sess-exited":
		announce()
		send("exited", "", map[string]any{"code": 7, "signal": "SIGTERM"})
		c.Close(websocket.StatusNormalClosure, "")
		return 0
	case "sess-env":
		for _, k := range []string{"PROJECT_HOME", "SYSTEM_HOME", "HARNESS_ADDR", "HARNESS_BOARD", "HARNESS_CARD", "HARNESS_FACTS",
			"HARNESS_REQUIREMENTS", "HARNESS_OUTPUT", "HARNESS_RUNNER_MODE", "HARNESS_RUN_ID"} {
			v, ok := os.LookupEnv(k)
			fmt.Printf("env %s=%s set=%v\n", k, v, ok)
		}
	case "sess-ok":
		announce()
	}
	for {
		m, ok := read()
		if !ok {
			return 1
		}
		if home := os.Getenv("PROJECT_HOME"); home != "" {
			if f, err := os.OpenFile(filepath.Join(home, "session-commands.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				json.NewEncoder(f).Encode(m)
				f.Close()
			}
		}
		switch m.Type {
		case "end":
			send("ack", m.ID, nil)
			if mode == "sess-hang" {
				continue
			}
			c.Close(websocket.StatusNormalClosure, "")
			return 0
		case "prompt", "steer", "follow_up":
			if mode != "sess-hang" {
				send("ack", m.ID, nil)
			}
			if mode == "sess-command" && m.Type == "prompt" {
				event(map[string]any{"type": "agent_start"})
				event(map[string]any{"type": "agent_settled", "aborted": false})
			}
		case "abort":
			if mode != "sess-hang" {
				send("ack", m.ID, nil)
			}
			if mode == "sess-command" {
				event(map[string]any{"type": "agent_settled", "aborted": true})
			}
		case "command":
			if mode == "sess-hang" {
				continue
			}
			send("ack", m.ID, nil)
			var cp struct {
				Name string
				Args map[string]any
			}
			json.Unmarshal(m.Payload, &cp)
			if cp.Name == "compact" {
				send("command_result", m.ID, map[string]any{"id": m.ID, "success": false, "error": "compact refused"})
			} else {
				send("command_result", m.ID, map[string]any{
					"id": m.ID, "success": true, "data": map[string]any{"name": cp.Name, "args": cp.Args},
				})
			}
		}
	}
}
