package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/runner"
	"github.com/graeme-lockley/ai-harness/internal/sessionws"
)

// liveSession is one live Pi handle plus the files its turn appends to.
type liveSession struct {
	sess          Session
	resolvedModel string
	logFile       *os.File
	transcript    *os.File
	closeOnce     sync.Once
}

func (l *liveSession) closeFiles() {
	l.closeOnce.Do(func() {
		_ = l.transcript.Close()
		_ = l.logFile.Close()
	})
}

func validMode(mode string) bool {
	switch mode {
	case "", ModePrompt, ModeSteer, ModeFollowUp:
		return true
	default:
		return false
	}
}

// Send delivers a message to the project session. With no live Pi it first ensures the
// workspace, resolves the model and starts Pi (resuming a saved conversation); with a live Pi it
// delivers the message as prompt, steer or follow_up rather than queueing it silently.
func (s *Service) Send(ctx context.Context, projectName, board string, req MessageRequest) error {
	p, err := s.lookup(ctx, projectName, board)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.Text) == "" {
		return fmt.Errorf("%w: text is empty", ErrInvalidRequest)
	}
	if !validMode(req.Mode) {
		return fmt.Errorf("%w: mode %q is not prompt, steer or follow_up", ErrInvalidRequest, req.Mode)
	}
	text := s.promptText(ctx, req.Text, req.Context)
	user := req.Text

	e := s.entry(Key{Project: projectName, Board: board}, p.ID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return err
	}
	if e.live == nil {
		return s.startLocked(ctx, e, text, user)
	}
	return s.promptLocked(ctx, e, text, user, req.Mode)
}

// startLocked ensures the workspace and starts Pi on the session seat, then sends the first
// prompt. It requires e.mu held.
func (s *Service) startLocked(ctx context.Context, e *entry, text, user string) error {
	if err := s.ensureWorkspaceLocked(ctx, e); err != nil {
		return err
	}
	resolved, err := s.models.Model(e.model)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrUnknownModel, e.model)
	}
	dir := s.sessionDir(e.key)
	if err := mkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := s.ensureTranscriptLocked(e); err != nil {
		return err
	}
	logPath := filepath.Join(dir, "session.log")
	eventsPath := filepath.Join(dir, "session.events.jsonl")
	transcriptPath := filepath.Join(dir, "session.transcript.jsonl")
	piDir := filepath.Join(dir, "pi")

	logFile, err := openFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	transcriptFile, err := openFile(transcriptPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		_ = logFile.Close()
		return err
	}
	spec := runner.SessionSpec{
		Project:      e.project,
		Board:        e.key.Board,
		Dir:          e.workspace.Dir(),
		Model:        resolved,
		SessionDir:   piDir,
		AppendPrompt: appendPrompt(e.workspace.Dir(), e.key.Board),
		Resume:       hasConversation(piDir),
		Env:          sessionEnv(e.project, e.key.Board, s.cliDir),
		Log:          logFile,
		Events:       eventsPath,
		Transcript:   transcriptFile,
	}
	// The runner ends a live session when its context is cancelled, and ctx is the request
	// that started Pi; Pi must outlive it until idle, new, reset or shutdown ends it.
	sess, err := s.runner.Session(context.WithoutCancel(ctx), spec)
	if err != nil {
		_ = transcriptFile.Close()
		_ = logFile.Close()
		return err
	}
	live := &liveSession{sess: sess, resolvedModel: resolved, logFile: logFile, transcript: transcriptFile}
	started := now().UTC()
	e.live = live
	e.busy = true
	e.startedAt = started
	e.lastActivity = started
	s.resetIdleLocked(e, live)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.watch(e, live)
	}()
	s.log.Info("session started", "project", e.project, "board", e.key.Board, "model", resolved)
	s.publishStatusLocked(ctx, e)
	if err := sess.Prompt(runner.PromptMessage{Text: text, User: user, Mode: ModePrompt}); err != nil {
		s.stopLiveLocked(e, live, false)
		sess.End()
		return err
	}
	s.followTranscriptLocked(e)
	s.log.Info("session message", "project", e.project, "board", e.key.Board, "model", resolved, "mode", ModePrompt)
	return nil
}

// promptLocked delivers a message to a live Pi: prompt when idle, otherwise steer or follow_up
// by request mode. It requires e.mu held.
func (s *Service) promptLocked(ctx context.Context, e *entry, text, user, reqMode string) error {
	mode := ModePrompt
	if e.busy {
		mode = ModeSteer
		if reqMode == ModeFollowUp {
			mode = ModeFollowUp
		}
	}
	prevBusy := e.busy
	e.busy = true
	if err := e.live.sess.Prompt(runner.PromptMessage{Text: text, User: user, Mode: mode}); err != nil {
		e.busy = prevBusy
		return err
	}
	s.followTranscriptLocked(e)
	e.lastActivity = now().UTC()
	s.resetIdleLocked(e, e.live)
	s.log.Info("session message", "project", e.project, "board", e.key.Board, "model", e.live.resolvedModel, "mode", mode)
	s.publishStatusLocked(ctx, e)
	return nil
}

func (s *Service) ensureWorkspaceLocked(ctx context.Context, e *entry) error {
	if e.workspace != nil {
		return nil
	}
	ws, err := s.workspaces.Ensure(ctx, e.project, e.key.Board)
	if err != nil {
		if errors.Is(err, sessionws.ErrNotServed) {
			return fmt.Errorf("%w: %s", ErrProjectRemoved, e.project)
		}
		return err
	}
	e.workspace = ws
	return nil
}

func (s *Service) resetIdleLocked(e *entry, live *liveSession) {
	if e.idleTimer != nil {
		e.idleTimer.Stop()
	}
	e.idleTimer = afterFunc(s.idle, func() { s.idleFired(e, live) })
}

func (s *Service) idleFired(e *entry, live *liveSession) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.live != live {
		return
	}
	s.stopLiveLocked(e, live, false)
	s.log.Info("session idle", "project", e.project, "board", e.key.Board, "model", live.resolvedModel)
	live.sess.End()
}

// stopLiveLocked detaches a live Pi from the entry, clears lifecycle fields and publishes the
// resulting status. It does not end the Pi process; callers do that where needed.
func (s *Service) stopLiveLocked(e *entry, live *liveSession, logEnded bool) {
	if e.live != live {
		return
	}
	e.live = nil
	e.busy = false
	e.startedAt = time.Time{}
	if e.idleTimer != nil {
		e.idleTimer.Stop()
		e.idleTimer = nil
	}
	if logEnded {
		s.log.Info("session ended", "project", e.project, "board", e.key.Board, "model", live.resolvedModel)
	}
	s.publishStatusLocked(context.Background(), e)
}

// watch forwards the runner's events and transcript tail for one live Pi. It closes the
// artifact files after the runner is done.
func (s *Service) watch(e *entry, live *liveSession) {
	events := live.sess.Events()
	done := live.sess.Done()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			s.handleEvent(e, live, ev)
			if ev.Kind == runner.SessionEventExited {
				<-done
				live.closeFiles()
				return
			}
		case <-done:
			e.mu.Lock()
			s.stopLiveLocked(e, live, true)
			e.mu.Unlock()
			live.closeFiles()
			return
		}
	}
}

func (s *Service) handleEvent(e *entry, live *liveSession, ev runner.SessionEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.live != live {
		return
	}
	e.lastActivity = now().UTC()
	s.resetIdleLocked(e, live)
	s.followTranscriptLocked(e)
	if ev.Kind == runner.SessionEventExited {
		s.stopLiveLocked(e, live, true)
		return
	}
	if ev.Kind != runner.SessionEventPiEvent {
		return
	}
	var raw struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(ev.Raw, &raw); err != nil {
		return
	}
	switch raw.Type {
	case "agent_start":
		if !e.busy {
			e.busy = true
			s.publishStatusLocked(context.Background(), e)
		}
	case "agent_settled":
		e.busy = false
		s.publishStatusLocked(context.Background(), e)
	case "tool_execution_end":
		s.publishStatusLocked(context.Background(), e)
	}
}

// followTranscriptLocked tails the transcript and logs a follow failure without failing the
// caller. It requires e.mu held.
func (s *Service) followTranscriptLocked(e *entry) {
	if err := s.tailLocked(e); err != nil {
		s.log.WarnContext(context.Background(), "session transcript follow failed", "project", e.project, "board", e.key.Board, "err", err)
	}
}

type statsPayload struct {
	Tokens        int      `json:"tokens"`
	ContextTokens int      `json:"contextTokens"`
	Limit         int      `json:"limit"`
	ContextWindow int      `json:"contextWindow"`
	Percent       *float32 `json:"percent"`
}

// contextLocked asks Pi for session usage while live; absent when the command fails or reports
// no context limit. It requires e.mu held.
func (e *entry) contextLocked() *api.SessionContext {
	if e.live == nil {
		return nil
	}
	res, err := e.live.sess.Command("get_session_stats", nil)
	if err != nil || !res.Success || len(res.Data) == 0 {
		return nil
	}
	var payload statsPayload
	if err := json.Unmarshal(res.Data, &payload); err != nil {
		return nil
	}
	tokens := payload.Tokens
	if tokens == 0 {
		tokens = payload.ContextTokens
	}
	limit := payload.Limit
	if limit == 0 {
		limit = payload.ContextWindow
	}
	if limit <= 0 {
		return nil
	}
	percent := float32(tokens) * 100 / float32(limit)
	if payload.Percent != nil {
		percent = *payload.Percent
	}
	return &api.SessionContext{Tokens: tokens, Limit: limit, Percent: percent}
}

// promptText prepends the short structured context preamble, in card-then-file order. Card
// bodies and file contents are never inlined.
func (s *Service) promptText(ctx context.Context, text string, mc *MessageContext) string {
	if mc == nil || (mc.Card == "" && mc.File == "") {
		return text
	}
	lines := make([]string, 0, 2)
	if mc.Card != "" {
		line := fmt.Sprintf("card: %s (not found)", mc.Card)
		if s.cards != nil {
			if c, err := s.cards.Get(ctx, mc.Card); err == nil {
				pos := c.Position.Column
				if c.Position.SubColumn != "" {
					if pos != "" {
						pos += "/"
					}
					pos += c.Position.SubColumn
				}
				line = fmt.Sprintf("card: %s %q (%s)", c.ID, c.Title, pos)
			}
		}
		lines = append(lines, line)
	}
	if mc.File != "" {
		lines = append(lines, "file: "+mc.File)
	}
	return strings.Join(lines, "\n") + "\n\n" + text
}

// Abort asks Pi to stop the turn in flight. It leaves Pi live.
func (s *Service) Abort(ctx context.Context, projectName, board string) error {
	if _, err := s.lookup(ctx, projectName, board); err != nil {
		return err
	}
	e := s.existingEntry(Key{Project: projectName, Board: board})
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return err
	}
	if e.live == nil {
		return nil
	}
	return e.live.sess.Abort()
}

// New starts a fresh Pi conversation, clears the transcript file and keeps the workspace
// untouched. With no live Pi it removes the saved Pi session directory.
func (s *Service) New(ctx context.Context, projectName, board string) error {
	p, err := s.lookup(ctx, projectName, board)
	if err != nil {
		return err
	}
	key := Key{Project: projectName, Board: board}
	e := s.entry(key, p.ID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return err
	}
	if e.live != nil {
		res, err := e.live.sess.Command("new_session", nil)
		if err != nil {
			return err
		}
		if !res.Success {
			return fmt.Errorf("new_session: %s", res.Error)
		}
	} else {
		if err := removeAll(filepath.Join(s.sessionDir(key), "pi")); err != nil {
			return err
		}
	}
	if err := s.clearTranscript(key); err != nil {
		return err
	}
	e.replay = replay{}
	e.transcriptLoaded = true
	e.transcriptOffset = 0
	s.publishStatusLocked(ctx, e)
	return nil
}

// Reset aborts any turn in flight, resets the workspace to origin's branch (main by default)
// and emits status. The tree is untouched when origin does not have the branch.
func (s *Service) Reset(ctx context.Context, projectName, board, branch string) error {
	p, err := s.lookup(ctx, projectName, board)
	if err != nil {
		return err
	}
	e := s.entry(Key{Project: projectName, Board: board}, p.ID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return err
	}
	if e.live != nil {
		if err := e.live.sess.Abort(); err != nil {
			return err
		}
	}
	if err := s.ensureWorkspaceLocked(ctx, e); err != nil {
		return err
	}
	branchLog := branch
	if branchLog == "" {
		branchLog = "main"
	}
	st, err := e.workspace.Reset(ctx, branch)
	if err != nil {
		if strings.Contains(err.Error(), "is not on origin") {
			return fmt.Errorf("%w: %s", ErrUnknownBranch, branchLog)
		}
		return err
	}
	s.log.Info("session reset", "project", e.project, "board", e.key.Board, "branch", branchLog)
	status := s.statusFromLocked(e, st)
	s.publish(e.key, Update{Status: &status})
	return nil
}

// SetModel validates a server-defined model name, asks live Pi to switch when one is live and
// emits status. The model is not sent to Pi when the name is unknown.
func (s *Service) SetModel(ctx context.Context, projectName, board, name string) (api.ProjectSessionStatus, error) {
	p, err := s.lookup(ctx, projectName, board)
	if err != nil {
		return api.ProjectSessionStatus{}, err
	}
	resolved, err := s.models.Model(name)
	if err != nil {
		return api.ProjectSessionStatus{}, fmt.Errorf("%w: %s", ErrUnknownModel, name)
	}
	e := s.entry(Key{Project: projectName, Board: board}, p.ID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return api.ProjectSessionStatus{}, err
	}
	if e.live != nil {
		provider, modelID, found := strings.Cut(resolved, "/")
		if !found {
			provider, modelID = "", resolved
		}
		args := map[string]any{"provider": provider, "modelId": modelID}
		res, err := e.live.sess.Command("set_model", args)
		if err != nil {
			return api.ProjectSessionStatus{}, err
		}
		if !res.Success {
			return api.ProjectSessionStatus{}, fmt.Errorf("set_model: %s", res.Error)
		}
	}
	e.model = name
	status := s.freshStatusLocked(ctx, e)
	s.publish(e.key, Update{Status: &status})
	return status, nil
}

// Compact asks live Pi to compact its context. With no live Pi it is a no-op.
func (s *Service) Compact(ctx context.Context, projectName, board string) error {
	if _, err := s.lookup(ctx, projectName, board); err != nil {
		return err
	}
	e := s.existingEntry(Key{Project: projectName, Board: board})
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkRemoved(); err != nil {
		return err
	}
	if e.live == nil {
		return nil
	}
	res, err := e.live.sess.Command("compact", nil)
	if err != nil {
		return err
	}
	if !res.Success {
		return fmt.Errorf("compact: %s", res.Error)
	}
	return nil
}
