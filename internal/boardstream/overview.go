package boardstream

import (
	"context"
	"time"

	"github.com/graeme-lockley/ai-harness/internal/overview"
)

// TypeOverview is the message type on the estate-wide overview stream.
const TypeOverview = "overview"

// OverviewPollInterval is how often the overview stream re-reads its snapshot so threshold
// transitions are emitted without a store change. It is separate from the log follow poll.
const OverviewPollInterval = 15 * time.Second

// OverviewView reads the estate-wide overview snapshot and the store seq it was read at.
type OverviewView func(ctx context.Context) (overview.Snapshot, int64, error)

// OverviewMessage is one full overview snapshot on the stream.
type OverviewMessage struct {
	Type string            `json:"type"`
	TS   string            `json:"ts"`
	Seq  int64             `json:"seq"`
	Data overview.Snapshot `json:"data"`
}

// ServeOverview streams the full estate-wide overview snapshot to conn until ctx ends (the
// client went), the connection fails, the subscriber falls QueueSize messages behind, or the
// hub closes. The current snapshot is sent at once when the store has moved past since; after
// that, a snapshot is sent whenever it differs from the last one sent, including threshold
// transitions found by the overview poll.
func (h *Hub) ServeOverview(ctx context.Context, conn Conn, since int64, view OverviewView) {
	h.serve(ctx, conn, feed{
		attrs: []any{"stream", TypeOverview},
		since: since,
		seqd:  true,
		poll:  h.overviewPoll,
		read: func(ctx context.Context) (any, int64, error) {
			s, seq, err := view(ctx)
			return s, seq, err
		},
		message: func(ts string, seq int64, data any) any {
			return OverviewMessage{Type: TypeOverview, TS: ts, Seq: seq, Data: data.(overview.Snapshot)}
		},
	})
}
