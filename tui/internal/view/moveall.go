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

// moveAllFlow is the move-all action (spec/09): filter prompt → move
// picker → backend call → status line. Shared like purgeFlow, so every
// view's `M` behaves the same.
type moveAllFlow struct {
	host    ui.Host
	backend func() queue.Backend // read at move time: the active connection can change
	prompt  *dialog.JMSTypePrompt
	picker  *dialog.MovePicker
}

// start opens the filter prompt for srcQueue, prefilled with initial (a
// JMS type and time range; the messages view passes its active filter),
// then the move picker. The chosen filter is resolved once, when the
// prompt is continued, so a relative range is one window throughout.
// onClose runs whenever the prompt or the picker closes, as for their
// Show. After the move, on the UI goroutine: onDone on success or a stop
// (after the status line is set), onError on failure.
func (mf moveAllFlow) start(srcQueue string, initial ui.MessageQuery, onClose, onDone func(), onError func(error)) {
	mf.prompt.Show("Move All", srcQueue, initial, func(q ui.MessageQuery) {
		f := q.Resolve(time.Now())
		mf.picker.Show(srcQueue, func(target string) {
			mf.run(srcQueue, target, f, onDone, onError)
		}, onClose)
	}, onClose)
}

// run moves srcQueue's messages (or only those f selects) to target via
// doMoveAll, as a stoppable operation in the progress modal (spec/24),
// and reports the result. It blocks on the backend, so it must run off
// the UI goroutine (the move picker calls onSelect in a goroutine of its
// own).
func (mf moveAllFlow) run(srcQueue, target string, f queue.MessageFilter, onDone func(), onError func(error)) {
	b := mf.backend()
	op := mf.host.StartOperation(moveAllTitle(srcQueue, target, f), 0, ui.OpStoppable)
	count, err := doMoveAll(op.Ctx(), b, srcQueue, target, f)
	err = unlessQueueEmptied(b, srcQueue, f, err)
	var warning string
	if err == nil {
		warning = filteredRemainderWarning(context.Background(), b, srcQueue, f)
	}
	mf.host.QueueUpdateDraw(func() {
		op.Finish()
		if errors.Is(err, context.Canceled) {
			mf.host.SetStatus(movedStatus(srcQueue, target, f, count) + cancelledSuffix)
			onDone()
			return
		}
		if err != nil {
			slog.Error("move all failed", "src", srcQueue, "dst", target, "jmsType", f.JMSType, "from", f.FromDate, "to", f.ToDate, "error", err)
			onError(err)
			return
		}
		mf.host.SetStatus(movedStatus(srcQueue, target, f, count) + warning)
		onDone()
	})
}

// moveAllTitle is the progress modal's title for a move-all.
func moveAllTitle(srcQueue, target string, f queue.MessageFilter) string {
	if !narrowsMessages(f) {
		return fmt.Sprintf("Moving all messages from %q to %q", srcQueue, target)
	}
	return fmt.Sprintf("Moving %s from %q to %q", messagesPhrase(f, "messages"), srcQueue, target)
}

// movedStatus is the status line after a move-all, naming the type and
// window when f selects some.
func movedStatus(srcQueue, target string, f queue.MessageFilter, n int) string {
	if !narrowsMessages(f) {
		return fmt.Sprintf("Moved %d message(s) from %q to %q", n, srcQueue, target)
	}
	return fmt.Sprintf("Moved %d %s from %q to %q", n, messagesPhrase(f, "message(s)"), srcQueue, target)
}

// doMoveAll dispatches to the backend call matching f: MoveAllMessages
// (the existing fast, native path) when it selects nothing, or
// MoveMessages with f otherwise (a type, a time range, or both) — same
// reasoning as purge (purge.go).
func doMoveAll(ctx context.Context, b queue.Backend, srcQueue, target string, f queue.MessageFilter) (int, error) {
	if !narrowsMessages(f) {
		return b.MoveAllMessages(ctx, srcQueue, target)
	}
	return b.MoveMessages(ctx, srcQueue, target, f)
}
