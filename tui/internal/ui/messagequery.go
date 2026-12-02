package ui

import (
	"time"

	"github.com/ePex/cloudtui/tui/internal/queue"
)

// MessageQuery is what the message filter and the purge/move-all prompt
// select: a JMS type, a time range and a max count. Unlike
// queue.MessageFilter it can hold a relative range ("last 1h"), so it's
// what the UI keeps; Resolve turns it into the absolute filter a backend
// call takes, right before each call. The zero value matches everything.
type MessageQuery struct {
	JMSType  string
	Range    TimeRange
	MaxCount int
}

// Resolve returns q as a queue.MessageFilter, with a relative range
// resolved against now.
func (q MessageQuery) Resolve(now time.Time) queue.MessageFilter {
	from, to := q.Range.Bounds(now)
	return queue.MessageFilter{JMSType: q.JMSType, FromDate: from, ToDate: to, MaxCount: q.MaxCount}
}
