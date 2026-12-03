package queue

import (
	"context"
	"time"
)

// Summary holds the key metrics for a single queue.
type Summary struct {
	Name          string
	PendingCount  int64
	ConsumerCount int64
	EnqueueCount  int64
	DequeueCount  int64
	ProducerCount int64
}

// Message represents a single message browsed from a queue.
type Message struct {
	ID            string
	JMSType       string // jMSType header, or inferred type ("text"/"bytes"/"other")
	CorrelationID string // jMSCorrelationID header
	Timestamp     time.Time
	Preview       string         // body text cut to the backend's previewMaxLen (2000); "(binary)" for non-text messages
	RawFields     map[string]any // full Jolokia response map for the message

	// JMSTypeInferred is true when the message carried no JMSType header
	// and JMSType was inferred from the body instead — so callers that
	// must not treat that placeholder as a real header value (e.g. saving
	// a snippet) can tell the two apart.
	JMSTypeInferred bool
}

// MessageFilter selects which messages a browse, bulk delete, or bulk
// move operation applies to. A zero-value field means "don't filter on
// this" — a zero-value MessageFilter matches every message on the queue.
type MessageFilter struct {
	JMSType   string
	MessageID string
	FromDate  time.Time
	ToDate    time.Time
	MaxCount  int // 0 = unlimited
}

// SendMessageRequest carries the fields for composing a new message.
// JMSType and Body are required by callers; CorrelationID, GroupID, and
// Headers are optional — a zero value means "don't set this" on the
// outgoing message.
type SendMessageRequest struct {
	JMSType       string
	Body          string
	CorrelationID string
	GroupID       string
	Headers       map[string]string
}

// Backend is the interface all queue data sources must implement.
//
// BrowseMessages' bool is hasMore: true when more matching messages exist
// beyond the returned ones, or may exist beyond the part of the queue the
// broker let the backend browse. A backend that can't tell returns false.
//
// PurgeQueue returns how many messages it deleted — on error, how many it
// had deleted before failing.
type Backend interface {
	List(ctx context.Context) ([]Summary, error)
	BrowseMessages(ctx context.Context, queueName string, filter MessageFilter) ([]Message, bool, error)
	PurgeQueue(ctx context.Context, queueName string) (int, error)
	RemoveMessage(ctx context.Context, queueName, messageID string) error
	MoveMessage(ctx context.Context, sourceQueue, messageID, targetQueue string) error
	MoveAllMessages(ctx context.Context, sourceQueue, targetQueue string) (int, error)
	SendMessage(ctx context.Context, queueName string, req SendMessageRequest) error
	DeleteMessages(ctx context.Context, queueName string, filter MessageFilter) (int, error)
	MoveMessages(ctx context.Context, sourceQueue, targetQueue string, filter MessageFilter) (int, error)
}
