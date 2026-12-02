package view

import (
	"context"
	"fmt"
	"testing"

	"github.com/ePex/cloudtui/tui/internal/queue"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

func TestDoMoveAllUnfilteredCallsMoveAllMessages(t *testing.T) {
	var gotSrc, gotDst string
	moveAllCalled := false
	moveCalled := false
	b := &fakeQueueBackend{
		moveAllMessagesFn: func(_ context.Context, sourceQueue, targetQueue string) (int, error) {
			moveAllCalled = true
			gotSrc, gotDst = sourceQueue, targetQueue
			return 5, nil
		},
		moveMessagesFn: func(context.Context, string, string, queue.MessageFilter) (int, error) {
			moveCalled = true
			return 0, nil
		},
	}
	count, err := doMoveAll(context.Background(), b, "orders", "orders-archive", "")

	if err != nil {
		t.Fatalf("doMoveAll() error = %v", err)
	}
	if !moveAllCalled {
		t.Error("MoveAllMessages was not called for an empty JMS type")
	}
	if moveCalled {
		t.Error("MoveMessages was called for an empty JMS type, want MoveAllMessages only")
	}
	if gotSrc != "orders" || gotDst != "orders-archive" {
		t.Errorf("MoveAllMessages(%q, %q), want (%q, %q)", gotSrc, gotDst, "orders", "orders-archive")
	}
	if count != 5 {
		t.Errorf("doMoveAll() count = %d, want %d", count, 5)
	}
}

func TestDoMoveAllFilteredCallsMoveMessages(t *testing.T) {
	var gotSrc, gotDst string
	var gotFilter queue.MessageFilter
	moveAllCalled := false
	b := &fakeQueueBackend{
		moveAllMessagesFn: func(context.Context, string, string) (int, error) {
			moveAllCalled = true
			return 0, nil
		},
		moveMessagesFn: func(_ context.Context, sourceQueue, targetQueue string, filter queue.MessageFilter) (int, error) {
			gotSrc, gotDst, gotFilter = sourceQueue, targetQueue, filter
			return 2, nil
		},
	}
	count, err := doMoveAll(context.Background(), b, "orders", "orders-archive", "OrderCreated")

	if err != nil {
		t.Fatalf("doMoveAll() error = %v", err)
	}
	if moveAllCalled {
		t.Error("MoveAllMessages was called for a non-empty JMS type, want MoveMessages only")
	}
	if gotSrc != "orders" || gotDst != "orders-archive" {
		t.Errorf("MoveMessages(%q, %q, ...), want (%q, %q)", gotSrc, gotDst, "orders", "orders-archive")
	}
	if want := (queue.MessageFilter{JMSType: "OrderCreated"}); gotFilter != want {
		t.Errorf("filter passed to MoveMessages = %+v, want %+v", gotFilter, want)
	}
	if count != 2 {
		t.Errorf("doMoveAll() count = %d, want %d", count, 2)
	}
}

func TestMoveAllTitle(t *testing.T) {
	if got, want := moveAllTitle("orders", "archive", ""), `Moving all messages from "orders" to "archive"`; got != want {
		t.Errorf("moveAllTitle() = %q, want %q", got, want)
	}
	if got, want := moveAllTitle("orders", "archive", "TypeB"), `Moving TypeB messages from "orders" to "archive"`; got != want {
		t.Errorf("moveAllTitle(TypeB) = %q, want %q", got, want)
	}
}

func TestMoveAllFlowRun(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		pending    int64 // left on "orders" afterwards
		wantStatus string
	}{
		{"done", nil, 0, `Moved 5 message(s) from "orders" to "archive"`},
		{"stopped", fmt.Errorf("move all: %w", context.Canceled), 3, `Moved 5 message(s) from "orders" to "archive" (cancelled)`},
		{"stopped after emptying the queue", fmt.Errorf("move all: %w", context.Canceled), 0, `Moved 5 message(s) from "orders" to "archive"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotCtx context.Context
			backend := &fakeQueueBackend{
				summaries: []queue.Summary{{Name: "orders", PendingCount: tt.pending}},
				moveAllMessagesFn: func(ctx context.Context, _, _ string) (int, error) {
					gotCtx = ctx
					return 5, tt.err
				},
			}
			host, qv := newTestQueuesViewWithDrawSignal(t, backend, 2)

			qv.moveAll.run("orders", "archive", "", qv.Load, qv.showError)
			<-host.drawn // the reload

			ops := host.operationsSnapshot()
			if len(ops) != 2 {
				t.Fatalf("started %d operation(s), want the move and the reload", len(ops))
			}
			op := ops[0]
			if op.title != `Moving all messages from "orders" to "archive"` || op.kind != ui.OpStoppable {
				t.Errorf("operation = %q, kind %v; want the move-all, stoppable", op.title, op.kind)
			}
			if gotCtx != op.Ctx() {
				t.Error("move-all didn't run with the operation's context")
			}
			if !op.isFinished() {
				t.Error("move-all operation not finished")
			}
			if host.status != tt.wantStatus {
				t.Errorf("status = %q, want %q", host.status, tt.wantStatus)
			}
		})
	}
}
