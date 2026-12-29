package overview

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/api"
	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/boardstate"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/store"
)

// ProjectBoards lists the served projects and their loaded boards.
type ProjectBoards interface {
	Boards(context.Context) ([]project.ProjectBoards, error)
}

// FreezeStates reads every board's persisted freeze flag.
type FreezeStates interface {
	States(context.Context) (map[boardstate.Key]bool, error)
}

// Agents reports the agent slot pool capacity and held slots.
type Agents interface {
	Agents(context.Context) (api.HealthAgents, error)
}

// Backoffs reports active model-gateway backoff deadlines keyed by project id.
type Backoffs interface {
	ModelBackoffs() map[string]time.Time
}

// Service builds estate-wide overview snapshots from the store and server services.
type Service struct {
	st       *store.Store
	projects ProjectBoards
	freezes  FreezeStates
	agents   Agents
	backoffs Backoffs
	log      *slog.Logger

	// Test seams.
	seq  func(context.Context) (int64, error)
	now  func() time.Time
	tail func(string) string
}

// New builds an overview service over the store and the server's project, freeze,
// seat and backoff sources. freezes and backoffs may be nil.
func New(st *store.Store, projects ProjectBoards, freezes FreezeStates, agents Agents, backoffs Backoffs, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Service{
		st:       st,
		projects: projects,
		freezes:  freezes,
		agents:   agents,
		backoffs: backoffs,
		log:      log,
		seq:      st.Seq,
		now:      time.Now,
		tail:     readTail,
	}
}

// Snapshot reads the store sequence first, then builds the full overview payload.
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	seq, err := s.seq(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	now := s.now()
	projects, err := s.projects.Boards(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	var freezes map[boardstate.Key]bool
	if s.freezes != nil {
		freezes, err = s.freezes.States(ctx)
		if err != nil {
			return Snapshot{}, err
		}
	}
	var held, slots int
	if s.agents != nil {
		a, err := s.agents.Agents(ctx)
		if err != nil {
			return Snapshot{}, err
		}
		held, slots = a.Held, a.Slots
	}
	var backoffs map[string]time.Time
	if s.backoffs != nil {
		backoffs = s.backoffs.ModelBackoffs()
	}
	out := Snapshot{
		Seq:        seq,
		Thresholds: DefaultThresholds(),
		Projects:   make([]Project, 0, len(projects)),
		Attention:  []AttentionItem{},
		Seats:      Seats{Used: held, Agents: slots, Projects: len(projects)},
		Health:     []HealthItem{},
	}
	for _, p := range projects {
		out.Health = append(out.Health, projectHealth(p, backoffs, now)...)
		d, err := s.loadProjectData(ctx, p.Project.ID, p.Project.Name)
		if err != nil {
			return Snapshot{}, err
		}
		row := s.projectRow(d, p, freezes, s.freezes != nil, now)
		out.Attention = append(out.Attention, row.attention...)
		out.Projects = append(out.Projects, row.project)
	}
	sortAttention(out.Attention)
	sortHealth(out.Health)
	return out, nil
}

type projectRowResult struct {
	project   Project
	attention []AttentionItem
}

// projectRow builds one project's throughput, boards and attention items.
func (s *Service) projectRow(d *projectData, p project.ProjectBoards, freezes map[boardstate.Key]bool, haveFreezes bool, now time.Time) projectRowResult {
	lastRuns := latestRuns(d)
	cardSince := cardSinceTimes(d)
	boardLast, boardHas := boardActivity(d)
	row := Project{ID: p.Project.ID, Name: p.Project.Name, URL: p.Project.URL, Throughput: throughput(d, now), Boards: []Board{}}
	out := projectRowResult{project: row}
	for _, loaded := range p.Boards {
		if !loaded.Valid() {
			continue
		}
		key := boardstate.Key{ProjectID: p.Project.ID, Board: loaded.Board.ID}
		frozen := freezeFlag(freezes, haveFreezes, key)
		b, att := s.boardRow(d, loaded.Board, p.Project.Name, frozen, now, lastRuns, cardSince, boardLast[loaded.Board.ID], boardHas[loaded.Board.ID])
		out.project.Boards = append(out.project.Boards, b)
		out.attention = append(out.attention, att...)
	}
	return out
}

// boardRow builds one board's columns, in-flow cards, seams, activity, oldest flow card
// and attention items.
func (s *Service) boardRow(d *projectData, b board.Board, projectName string, frozen bool, now time.Time, lastRuns map[string]storedRun, cardSince map[string]time.Time, lastActivity time.Time, hasActivity bool) (Board, []AttentionItem) {
	row := Board{
		ID:      b.ID,
		Name:    b.ID,
		Project: projectName,
		Frozen:  frozen,
		Columns: make([]Column, 0, len(b.Columns)),
		Cards:   []Card{},
		Seams:   []Seam{},
	}
	if hasActivity && !lastActivity.IsZero() {
		row.LastActivityAt = formatTime(lastActivity)
	}
	counts := map[string]map[string]int{}
	doing := false
	for _, c := range d.cards {
		if c.Board != b.ID {
			continue
		}
		if counts[c.Column] == nil {
			counts[c.Column] = map[string]int{}
		}
		counts[c.Column][c.SubColumn]++
		if c.SubColumn == "doing" {
			doing = true
		}
	}
	for _, col := range b.Columns {
		cc := Column{ID: col.ID, Name: col.ID}
		if col.WIP != nil && !col.WIP.Unlimited {
			wip := col.WIP.Limit
			cc.WIP = &wip
		}
		n := counts[col.ID]
		cc.Ready, cc.Doing, cc.Done, cc.Published = n["ready"], n["doing"], n["done"], n["published"]
		total := cc.Ready + cc.Doing + cc.Done + cc.Published
		cc.Full = !col.Open(total)
		row.Columns = append(row.Columns, cc)
	}
	needsYou := false
	hasRunning := false
	for _, c := range d.cards {
		if c.Board != b.ID {
			continue
		}
		if c.Running {
			hasRunning = true
		}
	}
	var oldest *Card
	var attention []AttentionItem
	byColumn := map[string][]Card{}
	for _, c := range orderedCards(d, b) {
		v, _, _ := verbFor(b, d, c)
		since, ok := cardSince[c.ID]
		card := Card{
			ID:            c.ID,
			Title:         c.Title,
			Kind:          c.Kind,
			Column:        c.Column,
			SubColumn:     c.SubColumn,
			Step:          v.Step,
			Verb:          v.Verb,
			Attempts:      c.Attempts,
			Failed:        c.Failed,
			WaitingOn:     cardRefs(d, c.ID),
			WaitingReason: d.deps[c.ID].Reason,
			ChildrenOpen:  d.children[c.ID],
			LastRun:       nil,
		}
		if ok {
			card.Since = formatTime(since)
			card.AgeSeconds = ageSeconds(now, since)
		}
		if r, found := lastRuns[c.ID]; found {
			card.LastRun = s.runRow(r, now)
		}
		row.Cards = append(row.Cards, card)
		byColumn[c.Column] = append(byColumn[c.Column], card)
		row.Seams = append(row.Seams, cardSeams(d, c)...)
		if v.Verb == VerbAwaitingHuman || v.Verb == VerbFailed {
			needsYou = true
			attention = append(attention, AttentionItem{
				Project: projectName, Board: b.ID, Card: card.ID, Title: card.Title,
				Verb: card.Verb, Step: card.Step, Attempts: card.Attempts,
				Since: card.Since, AgeSeconds: card.AgeSeconds,
			})
		}
		if oldest == nil || since.Before(cardSince[oldest.ID]) {
			cc := card
			oldest = &cc
		}
	}
	for i, col := range b.Columns {
		row.Columns[i].State = ClassifyColumn(col, byColumn[col.ID])
	}
	if len(row.Cards) == 0 {
		row.Empty = true
	}
	if oldest != nil {
		row.OldestInFlow = &OldestInFlow{Card: oldest.ID, Title: oldest.Title, Since: oldest.Since, AgeSeconds: oldest.AgeSeconds}
	}
	row.Activity = ClassifyBoard(BoardInput{
		Frozen:       frozen,
		NeedsYou:     needsYou,
		HasRunning:   hasRunning,
		Doing:        doing,
		HasActivity:  hasActivity,
		LastActivity: lastActivity,
		Now:          now,
	})
	return row, attention
}

// orderedCards returns the board's in-flow cards in declared column, sub-column and rank order.
func orderedCards(d *projectData, b board.Board) []storedCard {
	colOrder := map[string]int{}
	for i, c := range b.Columns {
		colOrder[c.ID] = i
	}
	subOrder := map[string]int{"ready": 0, "doing": 1, "done": 2, "published": 3}
	var out []storedCard
	for _, c := range d.cards {
		if c.Board != b.ID {
			continue
		}
		if _, ok := inFlow(b, c); !ok {
			continue
		}
		out = append(out, c)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			a, z := out[i], out[j]
			less := false
			switch {
			case colOrder[a.Column] != colOrder[z.Column]:
				less = colOrder[a.Column] > colOrder[z.Column]
			case subOrder[a.SubColumn] != subOrder[z.SubColumn]:
				less = subOrder[a.SubColumn] > subOrder[z.SubColumn]
			case a.Rank != z.Rank:
				less = a.Rank > z.Rank
			default:
				less = a.ID > z.ID
			}
			if less {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// latestRuns returns the newest run per card; d.runs is already ordered newest first.
func latestRuns(d *projectData) map[string]storedRun {
	out := map[string]storedRun{}
	for _, r := range d.runs {
		if _, ok := out[r.CardID]; !ok {
			out[r.CardID] = r
		}
	}
	return out
}

// cardSinceTimes maps each card to its latest valid event time, else its valid created_at.
func cardSinceTimes(d *projectData) map[string]time.Time {
	out := map[string]time.Time{}
	for _, e := range d.events {
		at, ok := parseTime(e.At)
		if !ok {
			continue
		}
		if cur, found := out[e.CardID]; !found || at.After(cur) {
			out[e.CardID] = at
		}
	}
	for _, c := range d.cards {
		if _, found := out[c.ID]; found {
			continue
		}
		if at, ok := parseTime(c.CreatedAt); ok {
			out[c.ID] = at
		}
	}
	return out
}

// boardActivity returns each board's latest valid event or run start/end time.
func boardActivity(d *projectData) (map[string]time.Time, map[string]bool) {
	last := map[string]time.Time{}
	has := map[string]bool{}
	mark := func(boardID string, at time.Time) {
		if cur, ok := last[boardID]; !ok || at.After(cur) {
			last[boardID] = at
		}
		has[boardID] = true
	}
	for _, e := range d.events {
		c, ok := d.byID[e.CardID]
		if !ok {
			continue
		}
		at, ok := parseTime(e.At)
		if !ok {
			continue
		}
		mark(c.Board, at)
	}
	for _, r := range d.runs {
		c, ok := d.byID[r.CardID]
		if !ok {
			continue
		}
		if at, ok := parseTime(r.StartedAt); ok {
			mark(c.Board, at)
		}
		if at, ok := parseTime(r.EndedAt); ok {
			mark(c.Board, at)
		}
	}
	return last, has
}

// throughput counts closed transitions per UTC day for the seven days ending today.
func throughput(d *projectData, now time.Time) Throughput {
	today := now.UTC().Truncate(24 * time.Hour)
	start := today.AddDate(0, 0, -6)
	counts := map[string]int{}
	for _, e := range d.events {
		if e.Kind != "transition" {
			continue
		}
		var detail map[string]any
		if json.Unmarshal([]byte(e.Detail), &detail) != nil {
			continue
		}
		to, _ := detail["to"].(string)
		if to != "closed" {
			continue
		}
		at, ok := parseTime(e.At)
		if !ok {
			continue
		}
		day := at.UTC().Truncate(24 * time.Hour)
		if day.Before(start) || day.After(today) {
			continue
		}
		counts[day.Format("2006-01-02")]++
	}
	out := Throughput{Days: make([]ThroughputDay, 0, 7)}
	for i := 0; i < 7; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		n := counts[date]
		out.Days = append(out.Days, ThroughputDay{Date: date, Closed: n})
		if i == 6 {
			out.ClosedToday = n
		}
	}
	return out
}

// runRow builds one card's last-run hover summary.
func (s *Service) runRow(r storedRun, now time.Time) *Run {
	run := &Run{Step: r.Step, Model: r.Model}
	if r.Outcome != "" {
		run.Status = r.Outcome
	} else {
		run.Status = "running"
	}
	start, okStart := parseTime(r.StartedAt)
	if okStart {
		if end, okEnd := parseTime(r.EndedAt); okEnd {
			run.ElapsedSeconds = clampSeconds(end.Sub(start))
		} else if r.EndedAt == "" {
			run.ElapsedSeconds = ageSeconds(now, start)
		}
	}
	if r.Log != "" {
		run.LogTail = s.tail(r.Log)
	}
	return run
}

// projectHealth collects project and board health items for the strip.
func projectHealth(p project.ProjectBoards, backoffs map[string]time.Time, now time.Time) []HealthItem {
	var out []HealthItem
	name := p.Project.Name
	if msg := pullFailure(p.Project); msg != "" {
		out = append(out, HealthItem{Kind: HealthPullFailed, Project: name, Message: msg})
	}
	for _, l := range p.Boards {
		if !l.Valid() {
			out = append(out, HealthItem{Kind: HealthInvalidConfig, Project: name, Board: l.Ref.ID, Message: strings.Join(l.Errors, "; ")})
		}
	}
	if until, ok := backoffs[p.Project.ID]; ok && until.After(now) {
		out = append(out, HealthItem{
			Kind:    HealthModelBackoff,
			Project: name,
			Message: "model gateway backoff until " + formatTime(until),
			Until:   formatTime(until),
		})
	}
	return out
}

// pullFailure returns the redacted pull failure text for a project whose last load or
// refresh failed, preferring the mirror error when both are recorded.
func pullFailure(p project.Project) string {
	if p.Mirror.Error != "" {
		return p.Mirror.Error
	}
	if p.State == project.StateError {
		return p.Error
	}
	return ""
}

func freezeFlag(states map[boardstate.Key]bool, have bool, key boardstate.Key) bool {
	if !have {
		return false
	}
	frozen, ok := states[key]
	if !ok {
		return true
	}
	return frozen
}

func parseTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, false
	}
	return at, true
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func clampSeconds(d time.Duration) int64 {
	if d < 0 {
		return 0
	}
	return int64(d / time.Second)
}

func ageSeconds(now, at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return clampSeconds(now.Sub(at))
}

func sortAttention(items []AttentionItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		ta, _ := parseTime(a.Since)
		tb, _ := parseTime(b.Since)
		if !ta.Equal(tb) {
			return ta.Before(tb)
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Board != b.Board {
			return a.Board < b.Board
		}
		return a.Card < b.Card
	})
}

func sortHealth(items []HealthItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Board != b.Board {
			return a.Board < b.Board
		}
		return a.Message < b.Message
	})
}

// readTail returns the last non-empty trimmed line of path clipped to 200 runes, or
// "" when the file is missing, unreadable or empty.
func readTail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		r := []rune(line)
		if len(r) > 200 {
			r = r[:200]
		}
		return string(r)
	}
	return ""
}
