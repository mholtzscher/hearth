package outbox

import "time"

// Backlog summarizes the rows an outbox has not yet published: how many there
// are and when the oldest was enqueued. OldestAt is nil when the outbox is
// empty. Metrics read it to show a relay falling behind.
type Backlog struct {
	Pending  int64
	OldestAt *time.Time
}
