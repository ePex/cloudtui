package view

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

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
	count, err := doMoveAll(context.Background(), b, "orders", "orders-archive", byType(""))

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
	count, err := doMoveAll(context.Background(), b, "orders", "orders-archive", byType("OrderCreated"))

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
	if got, want := moveAllTitle("orders", "archive", byType("")), `Moving all messages from "orders" to "archive"`; got != want {
		t.Errorf("moveAllTitle() = %q, want %q", got, want)
	}
	if got, want := moveAllTitle("orders", "archive", byType("TypeB")), `Moving TypeB messages from "orders" to "archive"`; got != want {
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

			qv.moveAll.run("orders", "archive", byType(""), qv.Load, qv.showError)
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

// TestMoveAllTimeRangeCallsMoveMessages: a time range alone is a filter
// too — it takes MoveMessages with the dates, never the native move-all.
func TestMoveAllTimeRangeCallsMoveMessages(t *testing.T) {
	from := time.Date(2026, 12, 1, 14, 30, 0, 0, time.UTC)
	for _, f := range []queue.MessageFilter{
		{FromDate: from},
		{JMSType: "TypeB", FromDate: from, ToDate: from.Add(time.Hour)},
	} {
		var got *queue.MessageFilter
		b := &fakeQueueBackend{
			moveAllMessagesFn: func(context.Context, string, string) (int, error) {
				t.Errorf("filter %+v: MoveAllMessages called, want MoveMessages", f)
				return 0, nil
			},
			moveMessagesFn: func(_ context.Context, _, _ string, filter queue.MessageFilter) (int, error) {
				got = &filter
				return 1, nil
			},
		}
		if _, err := doMoveAll(context.Background(), b, "orders", "archive", f); err != nil {
			t.Fatalf("doMoveAll() error = %v", err)
		}
		if got == nil || *got != f {
			t.Errorf("MoveMessages filter = %v, want %+v", got, f)
		}
	}
}

// TestMoveAllWordingNamesTheWindow: progress title and status line name
// the type and the window, in local time; unfiltered wording is unchanged.
func TestMoveAllWordingNamesTheWindow(t *testing.T) {
	useTestZone(t)
	f := queue.MessageFilter{
		JMSType:  "TypeB",
		FromDate: time.Date(2026, 12, 1, 14, 30, 0, 0, testZone),
		ToDate:   time.Date(2026, 12, 1, 15, 30, 0, 0, testZone),
	}
	if got, want := moveAllTitle("orders", "archive", f), `Moving TypeB messages (2026-12-01 14:30 → 2026-12-01 15:30) from "orders" to "archive"`; got != want {
		t.Errorf("moveAllTitle() = %q, want %q", got, want)
	}
	if got, want := movedStatus("orders", "archive", f, 2), `Moved 2 TypeB message(s) (2026-12-01 14:30 → 2026-12-01 15:30) from "orders" to "archive"`; got != want {
		t.Errorf("movedStatus() = %q, want %q", got, want)
	}
	if got, want := movedStatus("orders", "archive", queue.MessageFilter{}, 2), `Moved 2 message(s) from "orders" to "archive"`; got != want {
		t.Errorf("movedStatus(unfiltered) = %q, want %q", got, want)
	}
}

// TestMoveAllFlowResolvesTheRangeOnceAtContinue drives prompt → picker →
// move: the relative range becomes one window when the prompt is
// continued, and that window is what MoveMessages gets and the title names.
func TestMoveAllFlowResolvesTheRangeOnceAtContinue(t *testing.T) {
	moved := make(chan queue.MessageFilter, 1)
	backend := &fakeQueueBackend{
		summaries: []queue.Summary{{Name: "orders"}, {Name: "archive"}},
		moveMessagesFn: func(_ context.Context, _, target string, f queue.MessageFilter) (int, error) {
			if target != "archive" {
				t.Errorf("moved to %q, want archive", target)
			}
			moved <- f
			return 2, nil
		},
	}
	host, qv := newTestQueuesViewWithDrawSignal(t, backend, 8)
	host.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	initial := ui.MessageQuery{JMSType: "TypeB", Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}} // 1h

	before := time.Now()
	qv.moveAll.start("orders", initial, func() {}, func() {}, func(err error) { t.Errorf("onError(%v)", err) })
	focusTree(qv.moveAll.prompt.Primitive())
	send(qv.moveAll.prompt.Primitive(), key(tcell.KeyEnter))
	continued := time.Now()
	<-host.drawn // the picker's queue list
	time.Sleep(5 * time.Millisecond)
	focusTree(qv.moveAll.picker.Primitive())
	send(qv.moveAll.picker.Primitive(), key(tcell.KeyEnter))

	var got queue.MessageFilter
	select {
	case got = <-moved:
	case <-time.After(2 * time.Second):
		t.Fatal("choosing a target didn't move anything")
	}
	<-host.drawn // the result
	if got.JMSType != "TypeB" || got.ToDate.Sub(got.FromDate) != time.Hour {
		t.Errorf("MoveMessages filter = %+v, want TypeB over 1h", got)
	}
	if got.ToDate.Before(before) || got.ToDate.After(continued) {
		t.Errorf("window ends %v, want when the prompt was continued (%v … %v)", got.ToDate, before, continued)
	}
	if ops := host.operationsSnapshot(); len(ops) == 0 || ops[len(ops)-1].title != moveAllTitle("orders", "archive", got) {
		t.Errorf("operations = %v, want the last titled %q", ops, moveAllTitle("orders", "archive", got))
	}
}
