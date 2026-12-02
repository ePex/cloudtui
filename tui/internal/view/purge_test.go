package view

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/ePex/cloudtui/tui/internal/dialog"
	"github.com/ePex/cloudtui/tui/internal/queue"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

// TestPurgeUnfilteredCallsPurgeQueue confirms an empty jmsType keeps using
// the existing fast, native PurgeQueue path rather than DeleteMessages
// with an empty filter — see spec/09's "Preserving the existing
// unfiltered path".
func TestPurgeUnfilteredCallsPurgeQueue(t *testing.T) {
	var gotQueue string
	deleteCalled := false
	b := &fakeQueueBackend{
		purgeQueueFn: func(_ context.Context, queueName string) (int, error) {
			gotQueue = queueName
			return 7, nil
		},
		deleteMessagesFn: func(context.Context, string, queue.MessageFilter) (int, error) {
			deleteCalled = true
			return 0, nil
		},
	}

	n, err := purge(context.Background(), b, "orders", byType(""))

	if err != nil {
		t.Fatalf("purge() error = %v", err)
	}
	if n != 7 {
		t.Errorf("purge() = %d, want 7 (PurgeQueue's count)", n)
	}
	if gotQueue != "orders" {
		t.Errorf("queue passed to PurgeQueue = %q, want %q", gotQueue, "orders")
	}
	if deleteCalled {
		t.Error("DeleteMessages was called for an empty JMS type, want PurgeQueue only")
	}
}

// TestPurgeFilteredCallsDeleteMessages confirms a non-empty jmsType routes
// through DeleteMessages with the filter set, not PurgeQueue.
func TestPurgeFilteredCallsDeleteMessages(t *testing.T) {
	var gotQueue string
	var gotFilter queue.MessageFilter
	purgeCalled := false
	b := &fakeQueueBackend{
		purgeQueueFn: func(context.Context, string) (int, error) {
			purgeCalled = true
			return 0, nil
		},
		deleteMessagesFn: func(_ context.Context, queueName string, filter queue.MessageFilter) (int, error) {
			gotQueue, gotFilter = queueName, filter
			return 3, nil
		},
	}

	n, err := purge(context.Background(), b, "orders", byType("OrderCreated"))

	if err != nil {
		t.Fatalf("purge() error = %v", err)
	}
	if n != 3 {
		t.Errorf("purge() = %d, want 3 (DeleteMessages' count)", n)
	}
	if purgeCalled {
		t.Error("PurgeQueue was called for a non-empty JMS type, want DeleteMessages only")
	}
	if gotQueue != "orders" {
		t.Errorf("queue passed to DeleteMessages = %q, want %q", gotQueue, "orders")
	}
	if want := (queue.MessageFilter{JMSType: "OrderCreated"}); gotFilter != want {
		t.Errorf("filter passed to DeleteMessages = %+v, want %+v", gotFilter, want)
	}
}

func TestPurgeQuestion(t *testing.T) {
	tests := []struct {
		jmsType, want string
	}{
		{"", `Purge "orders"? All messages will be deleted.`},
		{"TypeB", `Purge "orders"? All TypeB messages will be deleted.`},
	}
	for _, tt := range tests {
		if got := purgeQuestion("orders", byType(tt.jmsType)); got != tt.want {
			t.Errorf("purgeQuestion(%q) = %q, want %q", tt.jmsType, got, tt.want)
		}
	}
}

// byType is a filter selecting only by JMS type ("" = none).
func byType(jmsType string) queue.MessageFilter {
	return queue.MessageFilter{JMSType: jmsType}
}

func newTestPurgeFlow(host *fakeViewHost) purgeFlow {
	return purgeFlow{
		host:    host,
		backend: func() queue.Backend { return host.backend },
		prompt:  dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)),
		confirm: dialog.NewConfirmDialog(host),
	}
}

func TestPurgeFlowFinishSuccessSetsStatusThenCallsOnDone(t *testing.T) {
	tests := []struct {
		jmsType, want string
	}{
		{"", `Purged 1600 message(s) from "orders"`},
		{"TypeB", `Purged 800 TypeB message(s) from "orders"`},
	}
	for _, tt := range tests {
		host := newFakeViewHost()
		n := 1600
		if tt.jmsType != "" {
			n = 800
		}
		var statusAtDone string
		newTestPurgeFlow(host).finish("orders", byType(tt.jmsType), n, "", nil,
			func() { statusAtDone = host.status },
			func(err error) { t.Errorf("onError(%v) called on success", err) })

		if statusAtDone != tt.want {
			t.Errorf("status when onDone ran = %q, want %q", statusAtDone, tt.want)
		}
	}
}

func TestPurgeFlowFinishAppendsTheWarning(t *testing.T) {
	host := newFakeViewHost()
	warning := " — 1600 message(s) remain; matching messages further back may not have been reached"

	newTestPurgeFlow(host).finish("orders", byType("TypeB"), 0, warning, nil, func() {}, func(error) {})

	if want := `Purged 0 TypeB message(s) from "orders"` + warning; host.status != want {
		t.Errorf("status = %q, want %q", host.status, want)
	}
}

func TestFilteredRemainderWarning(t *testing.T) {
	const warn1600 = " — 1600 message(s) remain; matching messages further back may not have been reached"
	tests := []struct {
		name    string
		jmsType string
		pending int64
		listErr error
		want    string
	}{
		{"filtered, above the window", "TypeB", 1600, nil, warn1600},
		{"filtered, just above the window", "TypeB", 201, nil, " — 201 message(s) remain; matching messages further back may not have been reached"},
		{"filtered, at the window", "TypeB", 200, nil, ""},
		{"filtered, below the window", "TypeB", 10, nil, ""},
		{"unfiltered never warns", "", 1600, nil, ""},
		{"List fails", "TypeB", 1600, errors.New("boom"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listCalled := false
			b := &fakeQueueBackend{listFn: func(context.Context) ([]queue.Summary, error) {
				listCalled = true
				if tt.listErr != nil {
					return nil, tt.listErr
				}
				return []queue.Summary{{Name: "other", PendingCount: 9999}, {Name: "orders", PendingCount: tt.pending}}, nil
			}}

			if got := filteredRemainderWarning(context.Background(), b, "orders", byType(tt.jmsType)); got != tt.want {
				t.Errorf("filteredRemainderWarning() = %q, want %q", got, tt.want)
			}
			if tt.jmsType == "" && listCalled {
				t.Error("List was called for an unfiltered operation")
			}
		})
	}
}

func TestPurgeFlowFinishErrorCallsOnErrorOnly(t *testing.T) {
	host := newFakeViewHost()
	wantErr := errors.New("boom")
	var gotErr error

	newTestPurgeFlow(host).finish("orders", byType(""), 400, "", wantErr,
		func() { t.Error("onDone called on error") },
		func(err error) { gotErr = err })

	if gotErr != wantErr {
		t.Errorf("onError got %v, want %v", gotErr, wantErr)
	}
	if host.status != "" {
		t.Errorf("status = %q, want it untouched on error", host.status)
	}
}

func TestPurgeTitle(t *testing.T) {
	if got, want := purgeTitle("orders", byType("")), `Purging "orders"`; got != want {
		t.Errorf("purgeTitle() = %q, want %q", got, want)
	}
	if got, want := purgeTitle("orders", byType("TypeB")), `Purging TypeB messages from "orders"`; got != want {
		t.Errorf("purgeTitle(TypeB) = %q, want %q", got, want)
	}
}

func TestPurgeFlowRunsAStoppableOperation(t *testing.T) {
	base := newFakeViewHost()
	host := &drawSignalingHost{fakeViewHost: base, drawn: make(chan struct{}, 2)}
	// The JMS Type prompt starts a scan whose result would also draw;
	// keep it from finishing, so the only draw is the purge's.
	base.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	var gotCtx context.Context
	base.backend = &fakeQueueBackend{purgeQueueFn: func(ctx context.Context, _ string) (int, error) {
		gotCtx = ctx
		return 5, nil
	}}
	pf := purgeFlow{
		host:    host,
		backend: func() queue.Backend { return base.backend },
		prompt:  dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)),
		confirm: dialog.NewConfirmDialog(host),
	}
	pf.start("orders", ui.MessageQuery{}, func() {}, func() {}, func(err error) { t.Errorf("onError(%v)", err) })
	focusTree(pf.prompt.Primitive())
	send(pf.prompt.Primitive(), key(tcell.KeyEnter))
	confirmYes(pf.confirm)
	<-host.drawn

	op := host.lastOperation()
	if op == nil {
		t.Fatal("purge started no operation")
	}
	if op.title != `Purging "orders"` || op.total != 0 || op.kind != ui.OpStoppable {
		t.Errorf("operation = %q, total %d, kind %v; want the purge, uncounted, stoppable", op.title, op.total, op.kind)
	}
	if gotCtx != op.Ctx() {
		t.Error("purge didn't run with the operation's context, so Esc couldn't reach it")
	}
	if !op.isFinished() {
		t.Error("purge operation not finished")
	}
	if want := `Purged 5 message(s) from "orders"`; host.status != want {
		t.Errorf("status = %q, want %q", host.status, want)
	}
}

func TestPurgeFlowFinishCancelledReportsAndReloads(t *testing.T) {
	host := newFakeViewHost()
	done := false
	err := fmt.Errorf("purge queue %q: %w", "orders", context.Canceled)
	newTestPurgeFlow(host).finish("orders", byType(""), 400, "", err,
		func() { done = true },
		func(err error) { t.Errorf("onError(%v) called for a stop", err) })

	if want := `Purged 400 message(s) from "orders" (cancelled)`; host.status != want {
		t.Errorf("status = %q, want %q", host.status, want)
	}
	if !done {
		t.Error("onDone not called after a stop, want the view reloaded")
	}
}

func TestUnlessQueueEmptied(t *testing.T) {
	stopped := fmt.Errorf("purge queue: %w", context.Canceled)
	broken := errors.New("broken")
	tests := []struct {
		name    string
		jmsType string
		pending []queue.Summary
		err     error
		want    error
	}{
		{"no error", "", nil, nil, nil},
		{"other error", "", []queue.Summary{{Name: "orders"}}, broken, broken},
		{"stopped, queue emptied", "", []queue.Summary{{Name: "orders", PendingCount: 0}}, stopped, nil},
		{"stopped, messages left", "", []queue.Summary{{Name: "orders", PendingCount: 5}}, stopped, stopped},
		{"stopped, filtered", "TypeB", []queue.Summary{{Name: "orders", PendingCount: 0}}, stopped, stopped},
		{"stopped, count unreadable", "", nil, stopped, stopped},
	}
	for _, tt := range tests {
		b := &fakeQueueBackend{summaries: tt.pending}
		if got := unlessQueueEmptied(b, "orders", byType(tt.jmsType), tt.err); got != tt.want {
			t.Errorf("%s: unlessQueueEmptied() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestPurgeFlowStoppedAfterEmptyingReportsComplete: a stop that only
// skipped the check for more (the queue is empty) isn't reported as
// cancelled.
func TestPurgeFlowStoppedAfterEmptyingReportsComplete(t *testing.T) {
	base := newFakeViewHost()
	host := &drawSignalingHost{fakeViewHost: base, drawn: make(chan struct{}, 2)}
	base.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	base.backend = &fakeQueueBackend{
		summaries: []queue.Summary{{Name: "orders", PendingCount: 0}},
		purgeQueueFn: func(context.Context, string) (int, error) {
			return 1600, fmt.Errorf("purge queue: %w", context.Canceled)
		},
	}
	pf := purgeFlow{
		host:    host,
		backend: func() queue.Backend { return base.backend },
		prompt:  dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)),
		confirm: dialog.NewConfirmDialog(host),
	}
	pf.start("orders", ui.MessageQuery{}, func() {}, func() {}, func(err error) { t.Errorf("onError(%v)", err) })
	focusTree(pf.prompt.Primitive())
	send(pf.prompt.Primitive(), key(tcell.KeyEnter))
	confirmYes(pf.confirm)
	<-host.drawn

	if want := `Purged 1600 message(s) from "orders"`; host.status != want {
		t.Errorf("status = %q, want %q (nothing was left to cancel)", host.status, want)
	}
}

// testZone is a fixed, non-UTC local zone for tests: with the machine
// running in UTC, a local-vs-UTC mix-up would go unnoticed.
var testZone = time.FixedZone("UTC+2", 2*60*60)

// useTestZone sets time.Local to testZone for the rest of the test.
func useTestZone(t *testing.T) {
	t.Helper()
	orig := time.Local
	time.Local = testZone
	t.Cleanup(func() { time.Local = orig })
}

// TestPurgeTimeRangeCallsDeleteMessages: a time range alone is a filter
// too — it takes DeleteMessages with the dates, never the native purge
// that empties the whole queue.
func TestPurgeTimeRangeCallsDeleteMessages(t *testing.T) {
	from := time.Date(2026, 12, 1, 14, 30, 0, 0, time.UTC)
	to := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)
	for _, f := range []queue.MessageFilter{
		{FromDate: from, ToDate: to},
		{FromDate: from},
		{ToDate: to},
		{JMSType: "TypeB", FromDate: from, ToDate: to},
	} {
		var got *queue.MessageFilter
		b := &fakeQueueBackend{
			purgeQueueFn: func(context.Context, string) (int, error) {
				t.Errorf("filter %+v: PurgeQueue called, want DeleteMessages", f)
				return 0, nil
			},
			deleteMessagesFn: func(_ context.Context, _ string, filter queue.MessageFilter) (int, error) {
				got = &filter
				return 1, nil
			},
		}
		if _, err := purge(context.Background(), b, "orders", f); err != nil {
			t.Fatalf("purge() error = %v", err)
		}
		if got == nil || *got != f {
			t.Errorf("DeleteMessages filter = %v, want %+v", got, f)
		}
	}
}

// TestPurgeWordingNamesTheWindow: confirm question, progress title and
// status line name the type and the window, in local time.
func TestPurgeWordingNamesTheWindow(t *testing.T) {
	useTestZone(t)
	from := time.Date(2026, 12, 1, 14, 30, 0, 0, testZone)
	to := time.Date(2026, 12, 1, 15, 30, 0, 0, testZone)
	tests := []struct {
		name                    string
		f                       queue.MessageFilter
		question, title, status string
	}{
		{
			"type and window", queue.MessageFilter{JMSType: "TypeB", FromDate: from.UTC(), ToDate: to.UTC()},
			`Purge "orders"? All TypeB messages (2026-12-01 14:30 → 2026-12-01 15:30) will be deleted.`,
			`Purging TypeB messages (2026-12-01 14:30 → 2026-12-01 15:30) from "orders"`,
			`Purged 3 TypeB message(s) (2026-12-01 14:30 → 2026-12-01 15:30) from "orders"`,
		},
		{
			"window only, open-ended", queue.MessageFilter{FromDate: from},
			`Purge "orders"? All messages (from 2026-12-01 14:30) will be deleted.`,
			`Purging messages (from 2026-12-01 14:30) from "orders"`,
			`Purged 3 message(s) (from 2026-12-01 14:30) from "orders"`,
		},
		{
			"a type containing the noun", queue.MessageFilter{JMSType: "messages-v2"},
			`Purge "orders"? All messages-v2 messages will be deleted.`,
			`Purging messages-v2 messages from "orders"`,
			`Purged 3 messages-v2 message(s) from "orders"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := purgeQuestion("orders", tt.f); got != tt.question {
				t.Errorf("purgeQuestion() = %q, want %q", got, tt.question)
			}
			if got := purgeTitle("orders", tt.f); got != tt.title {
				t.Errorf("purgeTitle() = %q, want %q", got, tt.title)
			}
			if got := purgedStatus("orders", tt.f, 3); got != tt.status {
				t.Errorf("purgedStatus() = %q, want %q", got, tt.status)
			}
		})
	}
}

// TestPurgeTimeRangeOnlyIsFiltered: a stop of a time-only purge stays a
// stop, and a time-only purge gets the remainder warning — like a typed
// one, the queue's total can't tell whether matches are left.
func TestPurgeTimeRangeOnlyIsFiltered(t *testing.T) {
	f := queue.MessageFilter{FromDate: time.Date(2026, 12, 1, 14, 30, 0, 0, time.UTC)}
	b := &fakeQueueBackend{listFn: func(context.Context) ([]queue.Summary, error) {
		return []queue.Summary{{Name: "orders", PendingCount: 0}}, nil
	}}
	if err := unlessQueueEmptied(b, "orders", f, context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("unlessQueueEmptied() = %v, want the stop kept", err)
	}

	b.listFn = func(context.Context) ([]queue.Summary, error) {
		return []queue.Summary{{Name: "orders", PendingCount: filteredWindowWarnAt + 1}}, nil
	}
	if got := filteredRemainderWarning(context.Background(), b, "orders", f); got == "" {
		t.Error("filteredRemainderWarning() = \"\", want the warning for a time-only purge")
	}
}

// TestPurgeFlowResolvesTheRangeOnceAtContinue: a relative range becomes
// one window when the prompt is continued — the one the progress title
// names and DeleteMessages gets — not a later one at confirm time.
func TestPurgeFlowResolvesTheRangeOnceAtContinue(t *testing.T) {
	base := newFakeViewHost()
	host := &drawSignalingHost{fakeViewHost: base, drawn: make(chan struct{}, 2)}
	base.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	var got queue.MessageFilter
	base.backend = &fakeQueueBackend{deleteMessagesFn: func(_ context.Context, _ string, f queue.MessageFilter) (int, error) {
		got = f
		return 2, nil
	}}
	pf := newTestPurgeFlow(base)
	pf.host = host
	initial := ui.MessageQuery{JMSType: "TypeB", Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}} // 1h

	before := time.Now()
	pf.start("orders", initial, func() {}, func() {}, func(err error) { t.Errorf("onError(%v)", err) })
	focusTree(pf.prompt.Primitive())
	send(pf.prompt.Primitive(), key(tcell.KeyEnter))
	continued := time.Now()
	time.Sleep(5 * time.Millisecond)
	confirmYes(pf.confirm)
	<-host.drawn

	if got.JMSType != "TypeB" || got.ToDate.Sub(got.FromDate) != time.Hour {
		t.Errorf("DeleteMessages filter = %+v, want TypeB over 1h", got)
	}
	if got.ToDate.Before(before) || got.ToDate.After(continued) {
		t.Errorf("window ends %v, want when the prompt was continued (%v … %v)", got.ToDate, before, continued)
	}
	if op := host.lastOperation(); op == nil || op.title != purgeTitle("orders", got) {
		t.Errorf("operation title = %v, want %q", op, purgeTitle("orders", got))
	}
}

// TestPurgeFlowPromptStartsFromItsInitialQuery: the prompt is shared by
// the queue list and the messages view, so the filter one view prefilled
// mustn't carry over to a purge started empty from the other.
func TestPurgeFlowPromptStartsFromItsInitialQuery(t *testing.T) {
	host := newFakeViewHost()
	host.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	purged := make(chan struct{}, 1)
	host.backend = &fakeQueueBackend{
		purgeQueueFn: func(context.Context, string) (int, error) { purged <- struct{}{}; return 0, nil },
		deleteMessagesFn: func(_ context.Context, _ string, f queue.MessageFilter) (int, error) {
			t.Errorf("DeleteMessages(%+v), want the unfiltered PurgeQueue", f)
			return 0, nil
		},
	}
	pf := newTestPurgeFlow(host)

	pf.start("orders", ui.MessageQuery{JMSType: "TypeB", Range: ui.TimeRange{Mode: ui.TimeRangeRelative}}, func() {}, func() {}, func(error) {})
	focusTree(pf.prompt.Primitive())
	send(pf.prompt.Primitive(), key(tcell.KeyEscape))

	pf.start("orders", ui.MessageQuery{}, func() {}, func() {}, func(err error) { t.Errorf("onError(%v)", err) })
	focusTree(pf.prompt.Primitive())
	send(pf.prompt.Primitive(), key(tcell.KeyEnter))
	confirmYes(pf.confirm)

	select {
	case <-purged:
	case <-time.After(2 * time.Second):
		t.Error("purge started empty didn't call PurgeQueue")
	}
}
