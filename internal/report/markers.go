package report

import (
	"context"
	"strings"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
	"github.com/graeme-lockley/ai-harness/internal/githubrepo"
)

// Mirror refreshes a project's pull-only definition clone and returns its directory.
type Mirror interface {
	Refresh(ctx context.Context, project string) (dir string, err error)
}

// MarkerGit reads commits on main touching the instruction areas.
type MarkerGit interface {
	CommitsTouching(ctx context.Context, dir string, from, to time.Time, paths ...string) ([]gitclient.PathCommit, error)
}

const (
	markerAreaHarness = ".ai-harness"
	markerAreaSkills  = ".pi/skills"
	markerAreaAgents  = "AGENTS.md"
)

var (
	markerPathspecs = []string{
		":(top)" + markerAreaHarness,
		":(top)" + markerAreaSkills,
		":(top)" + markerAreaAgents,
	}
	markerAreaOrder = []string{markerAreaHarness, markerAreaSkills, markerAreaAgents}
)

// attachMarkers refreshes the project mirror and attaches main's instruction markers. A pull
// or git failure degrades to an empty array and a redacted error while keeping the cards.
func (s *Service) attachMarkers(ctx context.Context, req Request, out *Report) {
	out.Markers = []Marker{}
	dir, err := s.mirror.Refresh(ctx, req.Project)
	if err == nil {
		var commits []gitclient.PathCommit
		commits, err = s.markerGit.CommitsTouching(ctx, dir, req.From, req.To, markerPathspecs...)
		if err == nil {
			for _, c := range commits {
				paths := markerAreas(c.Paths)
				if len(paths) == 0 {
					continue
				}
				out.Markers = append(out.Markers, Marker{
					SHA: c.SHA, At: c.At.UTC(), Subject: c.Subject, Paths: paths,
				})
			}
			return
		}
	}
	out.Markers = []Marker{}
	msg := githubrepo.RedactText(err.Error())
	out.MarkersError = msg
	s.log.WarnContext(ctx, "report markers unavailable", "project", req.Project, "err", msg)
}

// markerAreas maps changed paths to the touched instruction areas in fixed order and deduped.
func markerAreas(paths []string) []string {
	hit := map[string]bool{}
	for _, p := range paths {
		if p == markerAreaHarness || strings.HasPrefix(p, markerAreaHarness+"/") {
			hit[markerAreaHarness] = true
		}
		if p == markerAreaSkills || strings.HasPrefix(p, markerAreaSkills+"/") {
			hit[markerAreaSkills] = true
		}
		if p == markerAreaAgents {
			hit[markerAreaAgents] = true
		}
	}
	out := make([]string, 0, len(hit))
	for _, area := range markerAreaOrder {
		if hit[area] {
			out = append(out, area)
		}
	}
	return out
}
