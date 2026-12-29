package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/depends"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
)

// LogTail is how much of a stuck run's log a retry prompt carries.
const LogTail = 4096

// Columns of the delivery board that pick prompt wording.
const (
	buildColumn  = "build"
	reviewColumn = "review"
	planColumn   = "plan"
)

// buildCardSections are the card sections the build column's prompt carries.
var buildCardSections = []string{
	"Solution", "Task graph", "Tasks", "Acceptance criteria",
	"Work log", "Review", "Sent back from review", "Sent back from rebase",
}

// cardText is the card content an agent prompt carries: the whole card file except in the
// build column, which gets its working sections, or the whole file when it has none of them.
func cardText(colID, file string) string {
	if colID != buildColumn {
		return strings.TrimRight(file, "\n")
	}
	var b strings.Builder
	for _, heading := range buildCardSections {
		body := requirements.Section(file, heading)
		if body == "" {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", heading, body)
	}
	if b.Len() == 0 {
		return strings.TrimRight(file, "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// cardNote tells the agent the card is below and not to re-read the harness variables.
const cardNote = "The card is below; do not `cat` `$HARNESS_CARD` and do not `echo` `$HARNESS_*` variables. The one exception is `echo \"$HARNESS_FACTS\"`, which build.md relies on."

// SetServerConfig gives the models agent steps resolve their model names through; until it is
// called only Pi's default model is known.
func (s *Service) SetServerConfig(cfg serverconfig.Config) { s.cfg = cfg }

// appendix is what follows an agent's prompt file: what the column's card gates require, the
// evidence of the latest failure in the column when this is a retry, the evidence from the
// column that sent the card back here, and the harness contract.
func (s *Service) appendix(ctx context.Context, col board.Column, c Card, d project.Definitions) (string, error) {
	var b strings.Builder
	if len(col.CardGates()) > 0 {
		writeRequirements(&b, col, columnRequirements(col, c, d))
	}
	if c.Attempts > 0 {
		evidence, err := s.evidence(ctx, col, c)
		if err != nil {
			return "", err
		}
		if evidence != "" {
			b.WriteString("## Previous attempt\n\n" + evidence + "\n")
		}
	}
	if from, ok := c.Facts["rework_from"].(string); ok && from != "" {
		evidence, err := s.evidence(ctx, board.Column{ID: from}, c)
		if err != nil {
			return "", err
		}
		if evidence != "" {
			b.WriteString("## Sent back from " + from + "\n\n" + evidence + "\n")
		}
	}
	if c.Parent != nil {
		b.WriteString(parentPointer(c.Parent))
	}
	var others string
	if col.ID == planColumn {
		var err error
		others, err = s.otherOpenCards(ctx, c)
		if err != nil {
			return "", err
		}
	}
	deps, err := s.dependencies(ctx, c)
	if err != nil {
		return "", err
	}
	b.WriteString(deps)
	if col.ID == planColumn {
		b.WriteString(others)
	}
	b.WriteString("## The card\n\n" + cardNote + "\n\n" + cardText(col.ID, c.File) + "\n\n")
	if col.ID == reviewColumn {
		b.WriteString(reviewEvidence)
	}
	b.WriteString(contract)
	return b.String(), nil
}

// parentPointer renders the one-line Parent pointer for p: its collapsed title, id, board,
// position and the read-only card show command. It carries no parent body, Solution, children
// or facts.
func parentPointer(p *Family) string {
	title := strings.Join(strings.Fields(p.Title), " ")
	pos := label(Position{Column: p.Column, SubColumn: p.SubColumn})
	return fmt.Sprintf("## Parent\n\n%s (`%s`) · board `%s` · %s · `harness card show %s --json`\n\n",
		title, p.ID, p.Board, pos, p.ID)
}

// dependencies describes each declared dependency and carries its plan sections, so an agent
// can build on cards that are not closed yet. Unresolved entries are named, not dropped.
func (s *Service) dependencies(ctx context.Context, c Card) (string, error) {
	st, err := s.depState(ctx, c)
	if err != nil {
		return "", err
	}
	if len(st.Links) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("## Dependencies\n\n")
	for _, l := range st.Links {
		if l.ID == "" {
			kind := "unknown"
			if strings.Contains(st.Reason, `ambiguous dependency "`+l.Ref+`"`) {
				kind = "ambiguous"
			}
			fmt.Fprintf(&b, "### `%s` (%s)\n\n%s dependency `%s`.\n\n", l.Ref, kind, kind, l.Ref)
			continue
		}
		body, err := s.cardBody(ctx, l.ID)
		if err != nil {
			return "", err
		}
		state := "open"
		if l.Closed {
			state = "closed"
		}
		fmt.Fprintf(&b, "### %s\n\n`%s` · %s · %s\n\n#### Solution\n\n%s\n\n#### Task graph\n\n%s\n\n",
			l.Title, l.ID, label(Position{Column: l.Column, SubColumn: l.Sub}), state,
			requirements.Section(body, "Solution"), requirements.Section(body, "Task graph"))
	}
	return b.String(), nil
}

// otherOpenCards lists the other non-closed cards on c's board for the plan appendix, by id,
// with only their title, id and column; it returns "" when there are none.
func (s *Service) otherOpenCards(ctx context.Context, c Card) (string, error) {
	all, err := s.boardCards(ctx, s.store.DB(), c.ProjectID, c.Board)
	if err != nil {
		return "", err
	}
	var open []depends.Card
	for _, d := range all {
		if d.ID == c.ID || d.Column == Closed {
			continue
		}
		open = append(open, d)
	}
	if len(open) == 0 {
		return "", nil
	}
	sort.Slice(open, func(i, j int) bool { return open[i].ID < open[j].ID })
	var b strings.Builder
	b.WriteString("## Other open cards\n\n")
	for _, d := range open {
		fmt.Fprintf(&b, "- %s (`%s`) · %s\n", d.Title, d.ID, d.Column)
	}
	b.WriteString("\n")
	return b.String(), nil
}

// cardBody reads a card's stored markdown body.
func (s *Service) cardBody(ctx context.Context, id string) (string, error) {
	var body string
	err := s.store.DB().QueryRowContext(ctx, `SELECT body FROM cards WHERE id = ?`, id).Scan(&body)
	return body, err
}

// reviewEvidence tells a review agent to read the diff and commits the harness wrote.
const reviewEvidence = "## Review evidence\n\n" +
	"The harness wrote this branch's diff against `origin/main` to `.harness/diff.patch` and its commit log to `.harness/commits.txt` before this run started. " +
	"Read those files instead of running `git diff origin/main...HEAD` or `git log --stat --decorate=no origin/main..HEAD` and dumping the patch into a tool result.\n\n"

// contract is how an agent works with the harness.
const contract = `## Harness contract

- The card is the file at ` + "`$HARNESS_CARD`" + `. Edit it to record your work; the harness takes your
  edit back when you finish. Its id, project, board and template cannot change.
- The facts recorded on the card are in ` + "`$HARNESS_FACTS`" + ` as JSON.
- Do not run mutating ` + "`harness`" + ` CLI commands; read-only ` + "`harness card show <card> [--json]`" + ` is allowed to follow the Parent pointer or a dependency. The card file, ` + "`$HARNESS_FACTS`" + `, ` + "`$HARNESS_OUTPUT`" + ` and this appendix are your whole I/O contract.
- When you have finished, write ` + "`" + `{"summary": "what you did", "facts": {"name": "value"}}` + "`" + ` to
  ` + "`$HARNESS_OUTPUT`" + `; facts are optional.
- If you cannot finish, write ` + "`" + `{"outcome": "stuck", "summary": "why"}` + "`" + ` to ` + "`$HARNESS_OUTPUT`" + ` instead.
`

// writeRequirements describes req, which must be met before the card leaves col.
func writeRequirements(b *strings.Builder, col board.Column, req requirements.Requirements) {
	fmt.Fprintf(b, "## Card requirements\n\nThe card must meet these before it leaves %s.\n", col.ID)
	if req.Problem != "" {
		fmt.Fprintf(b, "\nThe requirements cannot be checked yet: %s.\n", req.Problem)
	}
	for _, g := range req.Gates {
		fmt.Fprintf(b, "\n### Gate %s\n\n", g.ID)
		for _, f := range g.Fields {
			fmt.Fprintf(b, "- Field `%s`%s\n", f.Name, declared(f.Declared, kindOf(f), f.Guidance, req.Template))
		}
		for _, sec := range g.Sections {
			fmt.Fprintf(b, "- Section `## %s`%s\n", sec.Heading, declared(sec.Declared, "", sec.Guidance, req.Template))
		}
		for _, sec := range g.Checklists {
			fmt.Fprintf(b, "- Checklist `## %s`, every item ticked%s\n", sec.Heading, declared(sec.Declared, "", sec.Guidance, req.Template))
		}
		for _, h := range g.Header {
			fmt.Fprintf(b, "- Header `%s` must not be blank\n", h)
		}
		for _, f := range g.Closed {
			fmt.Fprintf(b, "- Field `%s`%s: every card it names must be closed before the card leaves %s\n",
				f.Name, declared(f.Declared, kindOf(f), f.Guidance, req.Template), col.ID)
		}
		for _, f := range g.Resolved {
			fmt.Fprintf(b, "- Field `%s`%s: every entry must name exactly one existing card\n",
				f.Name, declared(f.Declared, kindOf(f), f.Guidance, req.Template))
		}
	}
	b.WriteString("\n")
}

// kindOf describes a field's type: an enum lists its values.
func kindOf(f requirements.Field) string {
	if len(f.Values) > 0 {
		return f.Type + ": " + strings.Join(f.Values, ", ")
	}
	return f.Type
}

// declared is what the template says about a required name: its kind and guidance, or that it
// does not declare it.
func declared(ok bool, kind, guidance, tmpl string) string {
	if !ok {
		return fmt.Sprintf(" (not declared by template %s)", tmpl)
	}
	var out string
	if kind != "" {
		out = " (" + kind + ")"
	}
	if guidance != "" {
		out += ": " + guidance
	}
	return out
}

// evidence describes the latest failure of c in col: a stuck run's summary and the end of its
// log, a failed card gate's unmet lines, or a failed human answer's note. It is "" when there
// is none.
func (s *Service) evidence(ctx context.Context, col board.Column, c Card) (string, error) {
	var kind, step, note, summary, log string
	err := s.store.DB().QueryRowContext(ctx,
		`SELECT e.kind, json_extract(e.detail, '$.step'), COALESCE(json_extract(e.detail, '$.note'), ''),
		        COALESCE(r.summary, ''), COALESCE(r.log, '')
		 FROM card_events e LEFT JOIN runs r ON r.id = json_extract(e.detail, '$.run_id')
		 WHERE e.card_id = ? AND e.kind IN ('run', 'answer') AND json_extract(e.detail, '$.column') = ?
		   AND json_extract(e.detail, '$.outcome') IN ('stuck', 'fail')
		 ORDER BY e.id DESC LIMIT 1`, c.ID, col.ID).Scan(&kind, &step, &note, &summary, &log)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	case kind == "answer":
		return fmt.Sprintf("The human step %s failed the card with this note:\n\n%s\n", step, quote(note)), nil
	case log == "":
		return fmt.Sprintf("The card gate %s found these unmet:\n\n%s\n", step, bullets(summary)), nil
	}
	out := fmt.Sprintf("The %s run was stuck: %s\n", step, orNone(summary))
	if strings.Contains(summary, "\n") {
		out = fmt.Sprintf("The %s run was stuck:\n\n```\n%s\n```\n", step, summary)
	}
	if t := tail(log); t != "" {
		out += "\nThe end of its log:\n\n```\n" + t + "\n```\n"
	}
	return out, nil
}

// tail is the last LogTail bytes of the log at path, from a line start, or "" when it cannot be read.
func tail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(data) > LogTail {
		data = data[len(data)-LogTail:]
		if i := strings.IndexByte(string(data), '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return strings.TrimRight(string(data), "\n")
}

func quote(s string) string {
	if s == "" {
		return "> (no note)"
	}
	return "> " + strings.ReplaceAll(s, "\n", "\n> ")
}

func bullets(s string) string {
	return "- " + strings.ReplaceAll(s, "\n", "\n- ")
}

func orNone(s string) string {
	if s == "" {
		return "no summary"
	}
	return s
}
