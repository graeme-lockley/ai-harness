// Package overview builds the estate-wide overview snapshot and the board/card
// classification the CLI, UI and documentation consume.
package overview

// Board activity states, in classification priority order.
const (
	StateWorking  = "working"
	StateNeedsYou = "needs_you"
	StateStalled  = "stalled"
	StateSilent   = "silent"
	StateFrozen   = "frozen"
)

// Column states, in classification priority order.
const (
	ColumnStateBlocked = "blocked"
	ColumnStateHuman   = "human"
	ColumnStateWaiting = "waiting"
	ColumnStateOK      = "ok"
	ColumnStateIdle    = "idle"
)

// Card verbs for cards in a flow column.
const (
	VerbRunning             = "running"
	VerbWaitingOnDependency = "waiting_on_dependency"
	VerbWaitingForSeat      = "waiting_for_seat"
	VerbAwaitingHuman       = "awaiting_human"
	VerbFailed              = "failed"
	VerbDelivering          = "delivering"
)

// Health strip item kinds. StreamDisconnected is reserved for clients and is
// never emitted by the server.
const (
	HealthModelBackoff       = "model_backoff"
	HealthPullFailed         = "pull_failed"
	HealthInvalidConfig      = "invalid_config"
	HealthStreamDisconnected = "stream_disconnected"
)

// Seam kinds on a board row.
const (
	SeamWaitingOnDependency = "waiting_on_dependency"
	SeamChildrenOpen        = "children_open"
)

// Snapshot is the complete estate-wide overview payload.
type Snapshot struct {
	Seq        int64           `json:"seq"`
	Thresholds Thresholds      `json:"thresholds"`
	Projects   []Project       `json:"projects"`
	Attention  []AttentionItem `json:"attention"`
	Seats      Seats           `json:"seats"`
	Health     []HealthItem    `json:"health"`
}

// Thresholds are the server's classification boundaries in seconds.
type Thresholds struct {
	MovedSeconds   int `json:"moved_seconds"`
	StalledSeconds int `json:"stalled_seconds"`
	SilentSeconds  int `json:"silent_seconds"`
}

// Project is one served project in registry order.
type Project struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	URL        string     `json:"url"`
	Throughput Throughput `json:"throughput"`
	Boards     []Board    `json:"boards"`
}

// Board is one served board with its columns, flowing cards and seams.
type Board struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Project        string        `json:"project"`
	Frozen         bool          `json:"frozen"`
	Empty          bool          `json:"empty"`
	Activity       string        `json:"activity"`
	LastActivityAt string        `json:"last_activity_at"`
	OldestInFlow   *OldestInFlow `json:"oldest_in_flow"`
	Columns        []Column      `json:"columns"`
	Cards          []Card        `json:"cards"`
	Seams          []Seam        `json:"seams"`
}

// OldestInFlow is the oldest card in the board's flow columns.
type OldestInFlow struct {
	Card       string `json:"card"`
	Title      string `json:"title"`
	Since      string `json:"since"`
	AgeSeconds int64  `json:"age_seconds"`
}

// Column is one declared board column and its sub-column occupancy.
type Column struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	WIP       *int   `json:"wip"`
	Full      bool   `json:"full"`
	Ready     int    `json:"ready"`
	Doing     int    `json:"doing"`
	Done      int    `json:"done"`
	Published int    `json:"published"`
}

// Card is one in-flow card with its derived verb and hover-peek run.
type Card struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Kind          string    `json:"kind"`
	Column        string    `json:"column"`
	SubColumn     string    `json:"sub_column"`
	Step          string    `json:"step"`
	Verb          string    `json:"verb"`
	Attempts      int       `json:"attempts"`
	Failed        bool      `json:"failed"`
	WaitingOn     []CardRef `json:"waiting_on"`
	WaitingReason string    `json:"waiting_reason"`
	ChildrenOpen  int       `json:"children_open"`
	Since         string    `json:"since"`
	AgeSeconds    int64     `json:"age_seconds"`
	LastRun       *Run      `json:"last_run"`
}

// Run is the compact hover-peek summary of a card's latest run.
type Run struct {
	Step           string `json:"step"`
	Status         string `json:"status"`
	ElapsedSeconds int64  `json:"elapsed_seconds"`
	Model          string `json:"model"`
	LogTail        string `json:"log_tail"`
}

// CardRef identifies a card across projects and boards.
type CardRef struct {
	Project string `json:"project"`
	Board   string `json:"board"`
	ID      string `json:"id"`
	Title   string `json:"title"`
}

// Seam is a dependency or open-children link on a board row.
type Seam struct {
	Kind          string `json:"kind"`
	Card          string `json:"card"`
	TargetProject string `json:"target_project"`
	TargetBoard   string `json:"target_board"`
	TargetCard    string `json:"target_card"`
	Count         int    `json:"count"`
	Label         string `json:"label"`
}

// AttentionItem is one card that needs a human or has failed, oldest first.
type AttentionItem struct {
	Project    string `json:"project"`
	Board      string `json:"board"`
	Card       string `json:"card"`
	Title      string `json:"title"`
	Verb       string `json:"verb"`
	Step       string `json:"step"`
	Attempts   int    `json:"attempts"`
	Since      string `json:"since"`
	AgeSeconds int64  `json:"age_seconds"`
}

// Seats is the estate-wide agent seat capacity.
type Seats struct {
	Used     int `json:"used"`
	Agents   int `json:"agents"`
	Projects int `json:"projects"`
}

// HealthItem is one health-strip warning.
type HealthItem struct {
	Kind    string `json:"kind"`
	Project string `json:"project"`
	Board   string `json:"board"`
	Message string `json:"message"`
	Until   string `json:"until"`
}

// Throughput is a project's closed-today headline and seven-day UTC series.
type Throughput struct {
	ClosedToday int             `json:"closed_today"`
	Days        []ThroughputDay `json:"days"`
}

// ThroughputDay is one UTC day in the throughput series.
type ThroughputDay struct {
	Date   string `json:"date"`
	Closed int    `json:"closed"`
}
