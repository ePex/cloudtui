package view

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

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

// start opens the filter prompt for srcQueue, then the move picker. onClose
// runs whenever the prompt or the picker closes, as for their Show. After
// the move, on the UI goroutine: onDone on success or a stop (after the
// status line is set), onError on failure.
func (mf moveAllFlow) start(srcQueue string, onClose, onDone func(), onError func(error)) {
	mf.prompt.Show("Move All", srcQueue, ui.MessageQuery{}, func(q ui.MessageQuery) {
		mf.picker.Show(srcQueue, func(target string) {
			mf.run(srcQueue, target, q.JMSType, onDone, onError)
		}, onClose)
	}, onClose)
}

// run moves srcQueue's messages (or only jmsType's) to target via
// doMoveAll, as a stoppable operation in the progress modal (spec/24),
// and reports the result. It blocks on the backend, so it must run off
// the UI goroutine (the move picker calls onSelect in a goroutine of its
// own).
func (mf moveAllFlow) run(srcQueue, target, jmsType string, onDone func(), onError func(error)) {
	b := mf.backend()
	op := mf.host.StartOperation(moveAllTitle(srcQueue, target, jmsType), 0, ui.OpStoppable)
	count, err := doMoveAll(op.Ctx(), b, srcQueue, target, jmsType)
	err = unlessQueueEmptied(b, srcQueue, queue.MessageFilter{JMSType: jmsType}, err)
	var warning string
	if err == nil {
		warning = filteredRemainderWarning(context.Background(), b, srcQueue, queue.MessageFilter{JMSType: jmsType})
	}
	mf.host.QueueUpdateDraw(func() {
		op.Finish()
		if errors.Is(err, context.Canceled) {
			mf.host.SetStatus(fmt.Sprintf("Moved %d message(s) from %q to %q", count, srcQueue, target) + cancelledSuffix)
			onDone()
			return
		}
		if err != nil {
			slog.Error("move all failed", "src", srcQueue, "dst", target, "jmsType", jmsType, "error", err)
			onError(err)
			return
		}
		mf.host.SetStatus(fmt.Sprintf("Moved %d message(s) from %q to %q", count, srcQueue, target) + warning)
		onDone()
	})
}

// moveAllTitle is the progress modal's title for a move-all.
func moveAllTitle(srcQueue, target, jmsType string) string {
	if jmsType == "" {
		return fmt.Sprintf("Moving all messages from %q to %q", srcQueue, target)
	}
	return fmt.Sprintf("Moving %s messages from %q to %q", jmsType, srcQueue, target)
}

// doMoveAll dispatches to the backend call matching jmsType:
// MoveAllMessages (the existing fast, native path) when empty, or
// MoveMessages with a JMSType filter otherwise — same reasoning as
// purge (purge.go).
func doMoveAll(ctx context.Context, b queue.Backend, srcQueue, target, jmsType string) (int, error) {
	if jmsType == "" {
		return b.MoveAllMessages(ctx, srcQueue, target)
	}
	return b.MoveMessages(ctx, srcQueue, target, queue.MessageFilter{JMSType: jmsType})
}
