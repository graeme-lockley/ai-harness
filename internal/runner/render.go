package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// ArgWidth is how much of a tool call's argument the run log shows.
const ArgWidth = 120

// renderer writes Pi's events into the run log as readable text: assistant text a message at
// a time, tool calls with a short argument, tool errors, retries and how Pi settled.
type renderer struct {
	w        io.Writer
	activity io.Writer
	text     strings.Builder
}

func newRenderer(w io.Writer) *renderer { return &renderer{w: w} }

// piContent is one content block of a Pi message or tool result.
type piContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
}

// piEvent is the part of a Pi RPC record the log and transcript show.
type piEvent struct {
	Type                  string `json:"type"`
	AssistantMessageEvent struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	} `json:"assistantMessageEvent"`
	Message struct {
		Role         string      `json:"role"`
		StopReason   string      `json:"stopReason"`
		ErrorMessage string      `json:"errorMessage"`
		Content      []piContent `json:"content"`
	} `json:"message"`
	ToolName   string         `json:"toolName"`
	ToolCallID string         `json:"toolCallId"`
	Args       map[string]any `json:"args"`
	IsError    bool           `json:"isError"`
	Result     struct {
		Content []piContent `json:"content"`
	} `json:"result"`
	Attempt      int    `json:"attempt"`
	MaxAttempts  int    `json:"maxAttempts"`
	ErrorMessage string `json:"errorMessage"`
	FinalError   string `json:"finalError"`
	Success      *bool  `json:"success"`
	Command      string `json:"command"`
	Error        string `json:"error"`
	Aborted      bool   `json:"aborted"`
}

func (r *renderer) event(raw json.RawMessage) {
	var e piEvent
	if json.Unmarshal(raw, &e) != nil {
		return
	}
	switch e.Type {
	case "message_update":
		if e.AssistantMessageEvent.Type == "text_delta" {
			r.text.WriteString(e.AssistantMessageEvent.Delta)
		}
	case "message_end":
		if e.Message.Role == "assistant" {
			r.flush()
			if e.Message.StopReason == "error" {
				r.line("pi: the model stopped with an error: " + e.Message.ErrorMessage)
			}
		}
	case "tool_execution_start":
		line := fmt.Sprintf("tool %s: %s", e.ToolName, argument(e.Args))
		r.line(line)
		if r.activity != nil {
			fmt.Fprintln(r.activity, line)
		}
	case "tool_execution_end":
		if e.IsError {
			var text string
			if len(e.Result.Content) > 0 {
				text = e.Result.Content[0].Text
			}
			r.line(fmt.Sprintf("tool %s failed: %s", e.ToolName, clip(text)))
		}
	case "auto_retry_start":
		r.line(fmt.Sprintf("pi: retrying (attempt %d of %d): %s", e.Attempt, e.MaxAttempts, e.ErrorMessage))
	case "auto_retry_end":
		if e.Success != nil && !*e.Success {
			r.line("pi: retries failed: " + e.FinalError)
		}
	case "response":
		if e.Success != nil && !*e.Success {
			r.line(fmt.Sprintf("pi: %s refused: %s", e.Command, e.Error))
		}
	case "agent_settled":
		r.flush()
		if e.Aborted {
			r.line("pi: settled (aborted)")
		} else {
			r.line("pi: settled")
		}
	}
}

// line writes one line, after any assistant text waiting.
func (r *renderer) line(s string) {
	r.flush()
	fmt.Fprintln(r.w, s)
}

// flush writes the assistant text gathered so far.
func (r *renderer) flush() {
	if r.text.Len() == 0 {
		return
	}
	fmt.Fprintf(r.w, "assistant: %s\n", strings.TrimRight(r.text.String(), "\n"))
	r.text.Reset()
}

// argument is a tool call's argument worth showing: the command, path, pattern or URL, else
// the first string argument by name, else all of them as JSON.
func argument(args map[string]any) string {
	for _, k := range []string{"command", "path", "file_path", "pattern", "url"} {
		if s, ok := args[k].(string); ok {
			return clip(s)
		}
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if s, ok := args[k].(string); ok {
			return clip(s)
		}
	}
	b, _ := json.Marshal(args)
	return clip(string(b))
}

// clip is s on one line, cut to ArgWidth runes.
func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > ArgWidth {
		return string(r[:ArgWidth]) + "…"
	}
	return s
}
