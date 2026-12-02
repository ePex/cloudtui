package view

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ePex/cloudtui/tui/internal/dialog"
	"github.com/ePex/cloudtui/tui/internal/queue"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

// purgeFlow is the purge action shared by the queue list and the message
// browser (spec/09): JMS Type prompt → confirm → backend call → status
// line. Both views' `p` go through it, so the two entry points can't
// drift apart again.
type purgeFlow struct {
	host    ui.Host
	backend func() queue.Backend // read at purge time: the active connection can change
	prompt  *dialog.JMSTypePrompt
	confirm *dialog.ConfirmDialog
}

// start opens the filter prompt for queueName, prefilled with initial (a
// JMS type and time range; the messages view passes its active filter).
// onClose runs whenever the prompt closes (continue or Esc), as for
// JMSTypePrompt.Show. The chosen filter is resolved once, when the prompt
// is continued, so a relative range ("last 1h") is the same window in the
// confirm question and in the purge itself. After a confirmed purge, on
// the UI goroutine: onDone on success or a stop (after the status line is
// set), onError on failure. The purge runs as a stoppable operation in
// the progress modal; Esc stops it before its next request (spec/24).
func (pf purgeFlow) start(queueName string, initial ui.MessageQuery, onClose, onDone func(), onError func(error)) {
	pf.prompt.Show("Purge", queueName, initial, func(q ui.MessageQuery) {
		f := q.Resolve(time.Now())
		pf.confirm.Show(purgeQuestion(queueName, f), func() {
			op := pf.host.StartOperation(purgeTitle(queueName, f), 0, ui.OpStoppable)
			go func() {
				b := pf.backend()
				n, err := purge(op.Ctx(), b, queueName, f)
				err = unlessQueueEmptied(b, queueName, f, err)
				var warning string
				if err == nil {
					warning = filteredRemainderWarning(context.Background(), b, queueName, f)
				}
				pf.host.QueueUpdateDraw(func() {
					op.Finish()
					pf.finish(queueName, f, n, warning, err, onDone, onError)
				})
			}()
		})
	}, onClose)
}

// messagesPhrase names the messages f selects for the purge/move-all
// wording, with noun ("messages" or "message(s)") after the type and the
// time window appended as the time range modal labels it: "messages",
// "order-created messages (2026-12-01 14:30 → 2026-12-01 15:30)",
// "messages (from 2026-12-01 14:30)". The window is local time, like the
// tables.
func messagesPhrase(f queue.MessageFilter, noun string) string {
	phrase := noun
	if f.JMSType != "" {
		phrase = f.JMSType + " " + noun
	}
	if !f.FromDate.IsZero() || !f.ToDate.IsZero() {
		window := ui.TimeRange{Mode: ui.TimeRangeAbsolute, From: f.FromDate, To: f.ToDate}
		phrase += " (" + window.Label() + ")"
	}
	return phrase
}

// purgeTitle is the progress modal's title for a purge.
func purgeTitle(queueName string, f queue.MessageFilter) string {
	if !narrowsMessages(f) {
		return fmt.Sprintf("Purging %q", queueName)
	}
	return fmt.Sprintf("Purging %s from %q", messagesPhrase(f, "messages"), queueName)
}

// cancelledSuffix ends the status line of an operation the user stopped
// with Esc before it was done.
const cancelledSuffix = " (cancelled)"

// unlessQueueEmptied clears err when it's a stop (context.Canceled) of an
// unfiltered purge or move-all that had already emptied queueName: its
// last request removed everything and the stop only skipped the check
// for more, so nothing was cancelled. A filtered one (by type or time
// range) keeps the stop — the queue's total can't tell whether matching
// messages are left — as does one whose pending count can't be read.
func unlessQueueEmptied(b queue.Backend, queueName string, f queue.MessageFilter, err error) error {
	if !errors.Is(err, context.Canceled) || narrowsMessages(f) {
		return err
	}
	if n, ok := pendingCount(context.Background(), b, queueName); ok && n == 0 {
		return nil
	}
	return err
}

// finish applies a completed purge's outcome — split out from start's
// goroutine so tests can call it directly, like the dialogs'
// handleScanResult. warning (from filteredRemainderWarning) is appended to
// the status line. A purge stopped with Esc isn't an error: it reports
// what it removed so far, marked as cancelled.
func (pf purgeFlow) finish(queueName string, f queue.MessageFilter, n int, warning string, err error, onDone func(), onError func(error)) {
	if errors.Is(err, context.Canceled) {
		pf.host.SetStatus(purgedStatus(queueName, f, n) + cancelledSuffix)
		onDone()
		return
	}
	if err != nil {
		slog.Error("purge failed", "queue", queueName, "jmsType", f.JMSType, "from", f.FromDate, "to", f.ToDate, "deleted", n, "error", err)
		onError(err)
		return
	}
	pf.host.SetStatus(purgedStatus(queueName, f, n) + warning)
	onDone()
}

// filteredWindowWarnAt is ActiveMQ's default maxPageSize: a consumer with a
// JMS selector only sees matches among the first this-many messages the
// broker pages in, so a filtered purge/move-all can miss matches behind
// more non-matching messages than that (spec-wip bugfix-purge-completeness,
// "What JMS can and can't reach"). A heuristic: a broker configured with a
// larger window makes the warning show more often than needed.
const filteredWindowWarnAt = 200

// filteredRemainderWarning is the status-line suffix after a filtered
// (by type or time range) purge or move-all: when more than filteredWindowWarnAt
// messages remain on queueName, matching ones further back may not have
// been reached. "May": the TUI can't tell whether the remaining messages
// include matches. Empty for an unfiltered operation, at or below the
// threshold, or when the pending count can't be read (logged, not an
// error — the operation itself succeeded).
func filteredRemainderWarning(ctx context.Context, b queue.Backend, queueName string, f queue.MessageFilter) string {
	if !narrowsMessages(f) {
		return ""
	}
	if n, ok := pendingCount(ctx, b, queueName); ok && n > filteredWindowWarnAt {
		return fmt.Sprintf(" — %d message(s) remain; matching messages further back may not have been reached", n)
	}
	return ""
}

// pendingCount reads queueName's pending count via List. ok is false when
// List fails (logged) or doesn't include the queue.
func pendingCount(ctx context.Context, b queue.Backend, queueName string) (int64, bool) {
	summaries, err := b.List(ctx)
	if err != nil {
		slog.Warn("can't read the queue's pending count", "queue", queueName, "error", err)
		return 0, false
	}
	for _, s := range summaries {
		if s.Name == queueName {
			return s.PendingCount, true
		}
	}
	return 0, false
}

// purge dispatches to the backend call matching f: PurgeQueue (the
// existing fast, native path) when it selects nothing, or DeleteMessages
// with f otherwise (a type, a time range, or both) — see spec/09's
// "Preserving the existing unfiltered path" for why these stay two
// different backend calls rather than DeleteMessages with an
// always-empty-filter fallback.
func purge(ctx context.Context, b queue.Backend, queueName string, f queue.MessageFilter) (int, error) {
	if !narrowsMessages(f) {
		return b.PurgeQueue(ctx, queueName)
	}
	return b.DeleteMessages(ctx, queueName, f)
}

// purgeQuestion is the confirm dialog's question, worded by f (no filter
// = every message).
func purgeQuestion(queueName string, f queue.MessageFilter) string {
	return fmt.Sprintf("Purge %q? All %s will be deleted.", queueName, messagesPhrase(f, "messages"))
}

// purgedStatus is the status line after a successful purge.
func purgedStatus(queueName string, f queue.MessageFilter, n int) string {
	if !narrowsMessages(f) {
		return fmt.Sprintf("Purged %d message(s) from %q", n, queueName)
	}
	return fmt.Sprintf("Purged %d %s from %q", n, messagesPhrase(f, "message(s)"), queueName)
}
