package execute

import (
	"context"
	"io"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
)

// ExecGit adapts gitclient.Exec to Git, translating gitclient's landing into the executor's.
type ExecGit struct{ gitclient.Exec }

func (g ExecGit) Land(ctx context.Context, dir, branch string, out io.Writer) (Landing, error) {
	l, err := g.Exec.Land(ctx, dir, branch, out)
	return Landing{Commit: l.Commit, Already: l.Already, Tries: l.Tries}, err
}
