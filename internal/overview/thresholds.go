package overview

import "time"

// Default activity thresholds shared by server classification and clients.
const (
	Moved   = 10 * time.Minute
	Stalled = 15 * time.Minute
	Silent  = time.Hour
)

// DefaultThresholds returns the shared threshold table in wire seconds.
func DefaultThresholds() Thresholds {
	return Thresholds{
		MovedSeconds:   int(Moved / time.Second),
		StalledSeconds: int(Stalled / time.Second),
		SilentSeconds:  int(Silent / time.Second),
	}
}
