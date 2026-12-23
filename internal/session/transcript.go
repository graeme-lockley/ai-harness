package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/graeme-lockley/ai-harness/api"
)

const (
	// ReplayEntries is the most transcript entries replayed when a stream connects.
	ReplayEntries = 200
	// ReplayBytes is the most transcript bytes replayed when a stream connects.
	ReplayBytes = 1 << 20
	// SubscriberQueue is how many unread updates a stream subscriber may queue.
	SubscriberQueue = 16
)

// Snapshot is what a stream sends before following updates.
type Snapshot struct {
	Status    api.ProjectSessionStatus
	Entries   []api.TranscriptEntry
	Truncated bool
}

// Update is one live change on a project session.
type Update struct {
	Status *api.ProjectSessionStatus
	Entry  *api.TranscriptEntry
}

type subscriber struct {
	ch chan Update
}

type replay struct {
	entries   []api.TranscriptEntry
	sizes     []int64
	bytes     int64
	truncated bool
}

func (r *replay) add(e api.TranscriptEntry, size int64) {
	r.entries = append(r.entries, e)
	r.sizes = append(r.sizes, size)
	r.bytes += size
	for len(r.entries) > 0 && (len(r.entries) > ReplayEntries || r.bytes > ReplayBytes) {
		r.bytes -= r.sizes[0]
		r.entries = r.entries[1:]
		r.sizes = r.sizes[1:]
		r.truncated = true
	}
}

func (r *replay) snapshot() []api.TranscriptEntry {
	out := make([]api.TranscriptEntry, len(r.entries))
	copy(out, r.entries)
	return out
}

func parseTranscriptEntry(line []byte) (api.TranscriptEntry, error) {
	var e api.TranscriptEntry
	if err := json.Unmarshal(line, &e); err != nil {
		return e, err
	}
	if e.At == "" || !e.Kind.Valid() {
		return e, errors.New("malformed transcript entry")
	}
	return e, nil
}

// Watch returns the project's status, replay and a channel of live updates. unwatch must be
// called when the stream closes. The project's workspace is not cloned by Watch.
func (s *Service) Watch(ctx context.Context, projectName string) (Snapshot, <-chan Update, func(), error) {
	if _, err := s.lookup(ctx, projectName); err != nil {
		return Snapshot{}, nil, nil, err
	}
	s.mu.Lock()
	e := s.entries[projectName]
	if e == nil {
		sub := s.addSubLocked(projectName)
		s.mu.Unlock()
		snap := Snapshot{Status: neverUsedStatus(projectName, s.defaultModel)}
		return snap, sub.ch, s.unwatch(projectName, sub), nil
	}
	s.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	sub := s.addSub(projectName)
	unwatch := s.unwatch(projectName, sub)
	if err := s.ensureTranscriptLocked(e); err != nil {
		unwatch()
		return Snapshot{}, nil, nil, err
	}
	status, err := s.statusLocked(ctx, e)
	if err != nil {
		unwatch()
		return Snapshot{}, nil, nil, err
	}
	snap := Snapshot{
		Status:    status,
		Entries:   e.replay.snapshot(),
		Truncated: e.replay.truncated,
	}
	return snap, sub.ch, unwatch, nil
}

func (s *Service) addSubLocked(projectName string) *subscriber {
	sub := &subscriber{ch: make(chan Update, SubscriberQueue)}
	if s.subs[projectName] == nil {
		s.subs[projectName] = map[*subscriber]struct{}{}
	}
	s.subs[projectName][sub] = struct{}{}
	return sub
}

func (s *Service) addSub(projectName string) *subscriber {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addSubLocked(projectName)
}

func (s *Service) unwatch(projectName string, sub *subscriber) func() {
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		set := s.subs[projectName]
		if _, ok := set[sub]; !ok {
			return
		}
		delete(set, sub)
		close(sub.ch)
		if len(set) == 0 {
			delete(s.subs, projectName)
		}
	}
}

func (s *Service) publish(projectName string, u Update) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub := range s.subs[projectName] {
		select {
		case sub.ch <- u:
		default:
			delete(s.subs[projectName], sub)
			close(sub.ch)
		}
	}
	if len(s.subs[projectName]) == 0 {
		delete(s.subs, projectName)
	}
}

// ensureTranscriptLocked loads the existing transcript into the replay once, setting the follow
// offset to its current end. It requires e.mu held.
func (s *Service) ensureTranscriptLocked(e *entry) error {
	if e.transcriptLoaded {
		return nil
	}
	b, err := readFile(s.transcriptPath(e.project))
	if errors.Is(err, fs.ErrNotExist) {
		e.transcriptLoaded = true
		return nil
	}
	if err != nil {
		return err
	}
	var r replay
	for rest := b; len(rest) > 0; {
		line := rest
		n := int64(len(rest))
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line = rest[:i]
			n = int64(i + 1)
			rest = rest[i+1:]
		} else {
			rest = nil
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		entry, err := parseTranscriptEntry(trimmed)
		if err != nil {
			return fmt.Errorf("session transcript: %w", err)
		}
		r.add(entry, n)
	}
	e.replay = r
	e.transcriptOffset = int64(len(b))
	e.transcriptLoaded = true
	return nil
}

// tailLocked publishes transcript entries written since the last follow offset and updates the
// replay. It requires e.mu held.
func (s *Service) tailLocked(e *entry) error {
	b, err := readFile(s.transcriptPath(e.project))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if int64(len(b)) < e.transcriptOffset {
		e.transcriptOffset = 0
	}
	if int64(len(b)) == e.transcriptOffset {
		return nil
	}
	rest := b[e.transcriptOffset:]
	var firstErr error
	consumed := int64(0)
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			break
		}
		line := rest[:i]
		n := int64(i + 1)
		rest = rest[n:]
		consumed += n
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		entry, err := parseTranscriptEntry(trimmed)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		e.replay.add(entry, n)
		pub := entry
		s.publish(e.project, Update{Entry: &pub})
	}
	e.transcriptOffset += consumed
	return firstErr
}
