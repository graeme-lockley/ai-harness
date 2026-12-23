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

func (e Exec) Status(ctx context.Context, dir string) (Status, error) {
	st, err := e.Exec.Status(ctx, dir)
	if err != nil {
		return Status{}, err
	}
	files := make([]File, 0, len(st.Files))
	for _, f := range st.Files {
		files = append(files, File{Path: f.Path, XY: f.XY, RenamedFrom: f.RenamedFrom})
	}
	return Status{
		Branch:   st.Branch,
		Detached: st.Detached,
		Commit:   st.Commit,
		Upstream: st.Upstream,
		Ahead:    st.Ahead,
		Behind:   st.Behind,
		Files:    files,
	}, nil
}

func (e Exec) Reset(ctx context.Context, dir, branch string) (string, error) {
	return e.Exec.Reset(ctx, dir, branch)
}
