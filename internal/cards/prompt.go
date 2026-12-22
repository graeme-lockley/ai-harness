package cards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/graeme-lockley/ai-harness/internal/board"
	"github.com/graeme-lockley/ai-harness/internal/project"
	"github.com/graeme-lockley/ai-harness/internal/requirements"
	"github.com/graeme-lockley/ai-harness/internal/serverconfig"
)

// LogTail is how much of a stuck run's log a retry prompt carries.
const LogTail = 4096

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
	b.WriteString(contract)
	return b.String(), nil
}

// contract is how an agent works with the harness.
const contract = `## Harness contract

- The card is the file at ` + "`$HARNESS_CARD`" + `. Edit it to record your work; the harness takes your
  edit back when you finish. Its id, project, board and template cannot change.
- The facts recorded on the card are in ` + "`$HARNESS_FACTS`" + ` as JSON.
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
		for _, f := range g.Closed {
			fmt.Fprintf(b, "- Field `%s`%s: every card it names must be closed before the card leaves %s\n",
				f.Name, declared(f.Declared, kindOf(f), f.Guidance, req.Template), col.ID)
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
