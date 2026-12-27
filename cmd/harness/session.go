package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"

	"github.com/graeme-lockley/ai-harness/api"
)

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// resolveSessionBoard picks flagBoard, then HARNESS_BOARD, then the only board in the
// project's served snapshot.
func resolveSessionBoard(ctx context.Context, c *api.ClientWithResponses, project, flagBoard string, getenv func(string) string) (string, error) {
	if flagBoard != "" {
		return flagBoard, nil
	}
	if v := getenv("HARNESS_BOARD"); v != "" {
		return v, nil
	}
	snap, _, err := getBoards(ctx, c, api.GetBoardsParams{Project: project})
	if err != nil {
		return "", err
	}
	var ids []string
	for _, p := range snap.Projects {
		for _, b := range p.Boards {
			ids = append(ids, b.Id)
		}
	}
	switch len(ids) {
	case 1:
		return ids[0], nil
	case 0:
		return "", usageError{fmt.Sprintf("no served boards for %s: pass --board <board>", project)}
	default:
		return "", usageError{fmt.Sprintf("several served boards for %s (%s): pass --board <board>", project, strings.Join(ids, ", "))}
	}
}

// onlySessionFlags reports whether flags holds nothing besides --addr, --project, --board
// and the allowed session flags.
func onlySessionFlags(flags map[string]string, allowed ...string) bool {
	for k := range flags {
		if k == "--addr" || k == "--project" || k == "--board" {
			continue
		}
		ok := false
		for _, a := range allowed {
			if k == a {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func cmdSessionStatus(stdout io.Writer, c *api.ClientWithResponses, project, board string) error {
	resp, err := c.GetSessionWithResponse(context.Background(), &api.GetSessionParams{Project: project, Board: board})
	if err != nil {
		return fmt.Errorf("GET /session: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("GET /session", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return fmt.Errorf("decode session: not JSON\n%s", resp.Body)
	}
	_, err = io.WriteString(stdout, renderSessionStatus(*resp.JSON200))
	return err
}

func cmdSessionSend(c *api.ClientWithResponses, project, board, text, mode string) error {
	body := api.SessionMessageRequest{Text: text, Mode: api.SessionMessageRequestMode(mode)}
	resp, err := c.SendSessionMessageWithResponse(context.Background(), &api.SendSessionMessageParams{Project: project, Board: board}, body)
	if err != nil {
		return fmt.Errorf("POST /session/messages: %w", err)
	}
	if resp.StatusCode() != http.StatusAccepted {
		return apiError("POST /session/messages", resp.StatusCode(), resp.Body)
	}
	return nil
}

func cmdSessionAbort(c *api.ClientWithResponses, project, board string) error {
	resp, err := c.AbortSessionWithResponse(context.Background(), &api.AbortSessionParams{Project: project, Board: board})
	if err != nil {
		return fmt.Errorf("POST /session/abort: %w", err)
	}
	if resp.StatusCode() != http.StatusAccepted {
		return apiError("POST /session/abort", resp.StatusCode(), resp.Body)
	}
	return nil
}

func cmdSessionNew(c *api.ClientWithResponses, project, board string) error {
	resp, err := c.NewSessionWithResponse(context.Background(), &api.NewSessionParams{Project: project, Board: board})
	if err != nil {
		return fmt.Errorf("POST /session/new: %w", err)
	}
	if resp.StatusCode() != http.StatusAccepted {
		return apiError("POST /session/new", resp.StatusCode(), resp.Body)
	}
	return nil
}

func cmdSessionReset(c *api.ClientWithResponses, project, board, branch string) error {
	resp, err := c.ResetSessionWithResponse(context.Background(), &api.ResetSessionParams{Project: project, Board: board}, api.SessionResetRequest{Branch: branch})
	if err != nil {
		return fmt.Errorf("POST /session/reset: %w", err)
	}
	if resp.StatusCode() != http.StatusAccepted {
		return apiError("POST /session/reset", resp.StatusCode(), resp.Body)
	}
	return nil
}

func cmdSessionCompact(c *api.ClientWithResponses, project, board string) error {
	resp, err := c.CompactSessionWithResponse(context.Background(), &api.CompactSessionParams{Project: project, Board: board})
	if err != nil {
		return fmt.Errorf("POST /session/compact: %w", err)
	}
	if resp.StatusCode() != http.StatusAccepted {
		return apiError("POST /session/compact", resp.StatusCode(), resp.Body)
	}
	return nil
}

func cmdSessionModel(stdout io.Writer, c *api.ClientWithResponses, project, board, model string) error {
	resp, err := c.SetSessionModelWithResponse(context.Background(), &api.SetSessionModelParams{Project: project, Board: board}, api.SessionModelRequest{Model: model})
	if err != nil {
		return fmt.Errorf("PUT /session/model: %w", err)
	}
	if resp.StatusCode() != http.StatusOK {
		return apiError("PUT /session/model", resp.StatusCode(), resp.Body)
	}
	if resp.JSON200 == nil {
		return fmt.Errorf("decode session: not JSON\n%s", resp.Body)
	}
	_, err = io.WriteString(stdout, renderSessionStatus(*resp.JSON200))
	return err
}

// renderSessionStatus prints a session status as key: value lines, followed by its dirty
// paths when there are any.
func renderSessionStatus(s api.ProjectSessionStatus) string {
	var b strings.Builder
	fmt.Fprintf(&b, "project: %s\n", s.Project)
	fmt.Fprintf(&b, "live: %t\n", s.Live)
	fmt.Fprintf(&b, "busy: %t\n", s.Busy)
	fmt.Fprintf(&b, "model: %s\n", s.Model)
	fmt.Fprintf(&b, "branch: %s\n", s.Branch)
	fmt.Fprintf(&b, "commit: %s\n", s.Commit)
	fmt.Fprintf(&b, "ahead: %d\n", s.Ahead)
	fmt.Fprintf(&b, "behind: %d\n", s.Behind)
	fmt.Fprintf(&b, "dirty: %d\n", s.Dirty)
	if s.StartedAt != "" {
		fmt.Fprintf(&b, "started_at: %s\n", s.StartedAt)
	}
	if s.LastActivity != "" {
		fmt.Fprintf(&b, "last_activity: %s\n", s.LastActivity)
	}
	if s.Context != nil {
		fmt.Fprintf(&b, "context: %d/%d (%.1f%%)\n", s.Context.Tokens, s.Context.Limit, s.Context.Percent)
	}
	for _, f := range s.Files {
		if f.RenamedFrom != "" {
			fmt.Fprintf(&b, "  %s %s <- %s\n", f.Xy, f.Path, f.RenamedFrom)
		} else {
			fmt.Fprintf(&b, "  %s %s\n", f.Xy, f.Path)
		}
	}
	return b.String()
}

// cmdSessionFollow prints a project session's transcript text as entries stream in, until ctx
// ends or the stream closes.
func cmdSessionFollow(ctx context.Context, stdout io.Writer, addr, project, board string) error {
	q := url.Values{"project": {project}, "board": {board}}
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(baseURL(addr), "http")+"/ws/session?"+q.Encode(), nil)
	if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(resp.Body)
		return apiError("GET /ws/session", resp.StatusCode, body)
	}
	if err != nil {
		return fmt.Errorf("GET /ws/session: %w", err)
	}
	defer conn.CloseNow()
	for {
		_, data, err := conn.Read(ctx)
		var closed websocket.CloseError
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.As(err, &closed):
			return fmt.Errorf("session stream closed: %s (%d)", closed.Reason, closed.Code)
		case err != nil:
			return fmt.Errorf("session stream: %w", err)
		}
		var m struct {
			Type string `json:"type"`
			Data struct {
				Entry api.TranscriptEntry `json:"entry"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("decode session message: %w", err)
		}
		if m.Type != "entry" {
			continue
		}
		if _, err := io.WriteString(stdout, sessionEntryText(m.Data.Entry)); err != nil {
			return err
		}
	}
}

// sessionEntryText renders one transcript entry as readable text in the style of the run log.
func sessionEntryText(e api.TranscriptEntry) string {
	switch e.Kind {
	case api.TranscriptEntryKindText:
		return "assistant: " + e.Text + "\n"
	case api.TranscriptEntryKindTool:
		if e.Name != "" {
			return "tool " + e.Name + "\n"
		}
		if e.Error {
			return "tool failed: " + e.Result + "\n"
		}
		return ""
	case api.TranscriptEntryKindSettled:
		if e.Aborted {
			return "pi: settled (aborted)\n"
		}
		return "pi: settled\n"
	case api.TranscriptEntryKindUser:
		if e.Mode != "" {
			return "operator (" + string(e.Mode) + "): " + e.Text + "\n"
		}
		return "operator: " + e.Text + "\n"
	default:
		if e.Text != "" {
			return e.Text + "\n"
		}
		if e.Message != "" {
			return e.Message + "\n"
		}
		return ""
	}
}
