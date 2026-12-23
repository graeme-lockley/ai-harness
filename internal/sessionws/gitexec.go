package sessionws

import (
	"context"

	"github.com/graeme-lockley/ai-harness/internal/gitclient"
)

// Exec adapts gitclient.Exec to Git.
type Exec struct{ gitclient.Exec }

func (e Exec) Clone(ctx context.Context, remote, dir string) (string, error) {
	return e.Exec.Clone(ctx, remote, dir)
}
