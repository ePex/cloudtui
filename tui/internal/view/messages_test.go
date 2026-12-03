package view

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/ePex/cloudtui/tui/internal/dialog"
	"github.com/ePex/cloudtui/tui/internal/queue"
	"github.com/ePex/cloudtui/tui/internal/snippet"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

func newTestMessagesView(t testing.TB) (*fakeViewHost, *dialog.ConfirmDialog, *dialog.MovePicker, *MessagesView) {
	t.Helper()
	host := newFakeViewHost()
	messageFilter := dialog.NewMessageFilter(host, dialog.NewTimeRangeModal(host))
	sendMessage := dialog.NewSendMessageOverlay(host, dialog.NewSnippetPicker(host, snippet.NewStore("")), dialog.NewConfirmDialog(host))
	confirm := dialog.NewConfirmDialog(host)
	movePicker := dialog.NewMovePicker(host)
	return host, confirm, movePicker, NewMessagesView(host, messageFilter, sendMessage, confirm, movePicker, dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)), dialog.NewTextPrompt(host), func(string, queue.Message) {})
}

// newTestMessagesViewWithMsgs builds a MessagesView already populated via
// repaint, as it would be after a real load().
func newTestMessagesViewWithMsgs(t *testing.T, msgs []queue.Message) *MessagesView {
	t.Helper()
	_, _, _, mv := newTestMessagesView(t)
	mv.repaint(msgs)
	return mv
}

func TestMessagesViewHeaderLabels(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	want := []string{"", "ID", "TYPE", "CORR.ID", "TIMESTAMP", "PREVIEW"}
	for col, label := range want {
		cell := mv.table.GetCell(0, col)
		if cell == nil {
			t.Fatalf("header cell at column %d is nil", col)
		}
		if got := cell.Text; got != label {
			t.Errorf("header col %d = %q, want %q", col, got, label)
		}
	}
}

func TestMessagesViewColumnCount(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	if got, want := mv.table.GetColumnCount(), 6; got != want {
		t.Errorf("GetColumnCount() = %d, want %d", got, want)
	}
}

func TestMessagesViewShortcutRPresent(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	for _, s := range mv.Shortcuts() {
		if s.Key == "r" {
			return
		}
	}
	t.Error("Shortcuts() missing key \"r\"")
}

func TestMessagesViewShortcutsIncludeMultiSelectKeys(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	want := []string{"space", "a/n", "d", "m", "e"} // a/n share a line: the panel holds 12
	for _, k := range want {
		found := false
		for _, s := range mv.Shortcuts() {
			if s.Key == k {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Shortcuts() missing key %q", k)
		}
	}
}

// TestMessagesViewShortcutsFitTopBar guards against shortcut entries
// silently clipping off the bottom of the context panel: the top bar's
// height is fixed (ui.ShortcutPanelRows), not scrollable, so a
// Shortcuts() list longer than that is invisible rather than an error —
// exactly what happened live when '/' and 'f' were added without bumping
// ShortcutPanelRows to match (found via manual verification, not tests).
func TestMessagesViewShortcutsFitTopBar(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	if got := len(mv.Shortcuts()); got > ui.ShortcutPanelRows {
		t.Errorf("len(Shortcuts()) = %d, want <= %d (ui.ShortcutPanelRows) or entries clip off the context panel", got, ui.ShortcutPanelRows)
	}
}

func TestMessagesViewShortcutsIncludeFilterKeys(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	want := []string{"/", "f"}
	for _, k := range want {
		found := false
		for _, s := range mv.Shortcuts() {
			if s.Key == k {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Shortcuts() missing key %q", k)
		}
	}
}

func TestMessagesViewWrapShortcutPresent(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	for _, s := range mv.Shortcuts() {
		if s.Key == "w" {
			return
		}
	}
	t.Error("Shortcuts() missing key \"w\"")
}

// longPreview is long enough to wrap into multiple lines regardless of
// wrap width (these tests never give their table a real SetRect, so
// dynamicWrapWidth always computes its clamped minimum of 20 here):
// 20 * len("lorem ") = 120 chars.
var longPreview = strings.Repeat("lorem ", 20)

func TestMessagesViewWrapProducesContinuationRows(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0), Preview: longPreview},
	})
	if got := mv.table.GetRowCount(); got != 2 { // header + 1, wrap off
		t.Fatalf("row count with wrap off = %d, want 2", got)
	}

	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))

	if got := mv.table.GetRowCount(); got <= 2 { // header + primary + at least 1 continuation
		t.Fatalf("row count with wrap on = %d, want > 2 (continuation rows expected)", got)
	}
	if got := mv.table.GetCell(1, 5).Text; got == longPreview || got == "" {
		t.Errorf("primary row preview = %q, want the first (shorter) wrapped line", got)
	}
	cont := mv.table.GetCell(2, 5)
	if got := cont.Text; got == "" {
		t.Error("continuation row text is empty")
	}
	if !cont.NotSelectable {
		t.Error("continuation row should be non-selectable")
	}
	if !mv.table.GetCell(2, 0).NotSelectable {
		t.Error("continuation row's marker column should also be non-selectable")
	}
}

func TestMessagesViewWrapPreservesRealNewlines(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0), Preview: "first line\nsecond line\nthird line"},
	})
	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))

	if got := mv.table.GetCell(1, 5).Text; got != "first line" {
		t.Errorf("primary row = %q, want %q", got, "first line")
	}
	if got := mv.table.GetCell(2, 5).Text; got != "second line" {
		t.Errorf("continuation row 1 = %q, want %q", got, "second line")
	}
	if got := mv.table.GetCell(3, 5).Text; got != "third line" {
		t.Errorf("continuation row 2 = %q, want %q", got, "third line")
	}
}

func TestMessagesViewWrapCapsLinesWithIndicator(t *testing.T) {
	manyLines := strings.Repeat("line\n", 70)
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0), Preview: manyLines},
	})
	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))

	if got := mv.table.GetRowCount(); got != 1+maxWrapLines { // header + capped lines
		t.Fatalf("row count = %d, want %d (header + maxWrapLines)", got, 1+maxWrapLines)
	}
	lastRow := mv.table.GetCell(maxWrapLines, 5).Text
	if !strings.Contains(lastRow, "more line(s)") {
		t.Errorf("last row = %q, want it to contain the truncation indicator", lastRow)
	}
}

func TestMessagesViewWrapNavigationSkipsContinuationRows(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(2, 0), Preview: longPreview},
		{ID: "msg-2", Timestamp: time.Unix(1, 0), Preview: "short"},
	})
	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))
	mv.table.Select(1, 0)

	// 'j' must go through InputHandler(), not just the raw capture func:
	// the capture only remaps 'j' to a KeyDown event: the actual row
	// movement (and its non-selectable-row-skipping) happens in
	// tview.Table's own default handling of that KeyDown event, which
	// GetInputCapture() alone never reaches.
	mv.table.InputHandler()(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone), func(tview.Primitive) {})

	row, _ := mv.table.GetSelection()
	if row != mv.idxToRow[1] {
		t.Errorf("selection after j = %d, want %d (msg-2's primary row, skipping msg-1's continuation row)", row, mv.idxToRow[1])
	}
}

func TestMessagesViewWrapSelectedFuncOpensCorrectMessage(t *testing.T) {
	host := newFakeViewHost()
	messageFilter := dialog.NewMessageFilter(host, dialog.NewTimeRangeModal(host))
	sendMessage := dialog.NewSendMessageOverlay(host, dialog.NewSnippetPicker(host, snippet.NewStore("")), dialog.NewConfirmDialog(host))
	confirm := dialog.NewConfirmDialog(host)
	movePicker := dialog.NewMovePicker(host)
	var selected queue.Message
	mv := NewMessagesView(host, messageFilter, sendMessage, confirm, movePicker, dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)), dialog.NewTextPrompt(host), func(_ string, m queue.Message) {
		selected = m
	})
	mv.repaint([]queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(2, 0), Preview: longPreview},
		{ID: "msg-2", Timestamp: time.Unix(1, 0), Preview: "short"},
	})
	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))

	mv.table.Select(mv.idxToRow[1], 0)
	mv.table.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})

	if selected.ID != "msg-2" {
		t.Errorf("selected message ID = %q, want %q (rowToIdx should offset past msg-1's continuation row)", selected.ID, "msg-2")
	}
}

func TestMessagesViewWrapPreservesMarksAcrossToggle(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0), Preview: longPreview},
	})
	mv.table.Select(1, 0)
	mv.toggleMark()
	if !mv.marked["msg-1"] {
		t.Fatal("msg-1 should be marked before toggling wrap")
	}

	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))

	if !mv.marked["msg-1"] {
		t.Error("mark on msg-1 was lost after toggling wrap on")
	}
	if got := mv.table.GetCell(1, 0).Text; got != "✓" {
		t.Errorf("marker cell after wrap toggle = %q, want the mark glyph", got)
	}
}

func TestMessagesViewToggleMarkAdvancesPastWrappedItem(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(2, 0), Preview: longPreview},
		{ID: "msg-2", Timestamp: time.Unix(1, 0), Preview: "short"},
	})
	capture := mv.table.GetInputCapture()
	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))
	mv.table.Select(mv.idxToRow[0], 0)

	mv.toggleMark()

	row, _ := mv.table.GetSelection()
	if row != mv.idxToRow[1] {
		t.Errorf("selection after marking a wrapped item = %d, want %d (msg-2's primary row)", row, mv.idxToRow[1])
	}
}

func TestMessagesViewWrapContextHintReflectsState(t *testing.T) {
	host, _, _, mv := newTestMessagesView(t)
	capture := mv.table.GetInputCapture()

	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))
	if !strings.Contains(host.contextHint, "wrap: on") {
		t.Errorf("contextHint after first 'w' = %q, want it to contain \"wrap: on\"", host.contextHint)
	}

	capture(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone))
	if !strings.Contains(host.contextHint, "wrap: off") {
		t.Errorf("contextHint after second 'w' = %q, want it to contain \"wrap: off\"", host.contextHint)
	}
}

func TestMessagesViewQuickSearchFilters(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("order")
	mv.repaint([]queue.Message{
		{ID: "msg-1", JMSType: "order-created", Timestamp: time.Unix(2, 0)},
		{ID: "msg-2", JMSType: "invoice-created", Timestamp: time.Unix(1, 0)},
	})

	if got := mv.table.GetRowCount(); got != 2 { // header + 1 match
		t.Errorf("row count = %d, want 2 (header + 1 match)", got)
	}
	if len(mv.msgs) != 1 || mv.msgs[0].ID != "msg-1" {
		t.Errorf("mv.msgs = %v, want just msg-1", mv.msgs)
	}
}

// withBody returns a message carrying body as its full text body, the way
// both backends deliver it (RawFields["text"]), with the preview trimmed
// like theirs.
func withBody(id string, ts int64, body string) queue.Message {
	preview := body
	if len(preview) > 2000 {
		preview = preview[:2000]
	}
	return queue.Message{ID: id, Timestamp: time.Unix(ts, 0), Preview: preview, RawFields: map[string]any{"text": body}}
}

func shownIDs(mv *MessagesView) []string {
	ids := make([]string, len(mv.msgs))
	for i, m := range mv.msgs {
		ids[i] = m.ID
	}
	return ids
}

func TestMessagesViewQuickSearchMatchesFullBody(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("order-4711")
	mv.repaint([]queue.Message{
		withBody("msg-1", 1, strings.Repeat("x", 2500)+"order-4711"),
		withBody("msg-2", 2, strings.Repeat("x", 2500)+"order-4712"),
	})

	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-1" {
		t.Errorf("shown = %v, want just msg-1 (match past the preview)", got)
	}
}

func TestMessagesViewQuickSearchIgnoresCaseInBody(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("hello")
	mv.repaint([]queue.Message{
		withBody("msg-1", 1, `{"greeting":"HeLLo world"}`),
		withBody("msg-2", 2, "goodbye"),
	})

	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-1" {
		t.Errorf("shown = %v, want just msg-1", got)
	}
}

func TestMessagesViewQuickSearchMatchesCorrelationID(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("corr-42")
	mv.repaint([]queue.Message{
		{ID: "msg-1", CorrelationID: "CORR-42", Timestamp: time.Unix(1, 0)},
		{ID: "msg-2", CorrelationID: "corr-43", Timestamp: time.Unix(2, 0)},
	})

	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-1" {
		t.Errorf("shown = %v, want just msg-1", got)
	}
}

func TestMessagesViewQuickSearchDoesNotMatchAcrossFields(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	m := withBody("msg-1", 1, "body")
	m.JMSType, m.CorrelationID = "type", "corr"
	for _, search := range []string{"typecorr", "corrbody", "typebody"} {
		mv.applyQuickSearch(search)
		mv.repaint([]queue.Message{m})
		if got := shownIDs(mv); len(got) != 0 {
			t.Errorf("search %q: shown = %v, want none", search, got)
		}
	}
}

func TestMessagesViewQuickSearchSkipsBinaryPlaceholder(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("binary")
	mv.repaint([]queue.Message{
		{ID: "msg-1", JMSType: "bytes", Preview: "(binary)", Timestamp: time.Unix(1, 0)},
		{ID: "msg-2", JMSType: "binary-upload", Preview: "(binary)", Timestamp: time.Unix(2, 0)},
	})

	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-2" {
		t.Errorf("shown = %v, want just msg-2 (matched by its JMS type)", got)
	}
}

func TestMessagesViewQuickSearchUsesTheNewLoadsBodies(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("alpha")
	mv.repaint([]queue.Message{withBody("msg-1", 1, "alpha"), withBody("msg-2", 2, "gamma")})
	// A new load of the same size, same IDs, different bodies: the index
	// built for the first load must not be reused.
	mv.repaint([]queue.Message{withBody("msg-1", 1, "beta"), withBody("msg-2", 2, "alpha")})

	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-2" {
		t.Errorf("shown = %v, want just msg-2", got)
	}
}

func TestMessagesViewQuickSearchKeystrokesReuseTheIndex(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.repaint([]queue.Message{withBody("msg-1", 1, "alpha"), withBody("msg-2", 2, "alps")})
	if mv.searchKeys != nil {
		t.Fatal("index built before any search")
	}
	mv.applyQuickSearch("al")
	keys := mv.searchKeys
	mv.applyQuickSearch("alp")
	mv.applyQuickSearch("alph")

	if len(mv.searchKeys) == 0 || &mv.searchKeys[0] != &keys[0] {
		t.Error("index rebuilt on a keystroke; want it reused within one load")
	}
	if got := shownIDs(mv); len(got) != 1 || got[0] != "msg-1" {
		t.Errorf("shown = %v, want just msg-1", got)
	}
}

// BenchmarkMessagesViewQuickSearch measures quick search over a full
// page of large bodies: "index" is the first search after a load (it
// builds the lowercased index), "keystroke" a later search on a built
// index. The search text never matches, so every body is scanned to the
// end. The result decided the per-body cap question in
// cr-quick-search-full-body.
func BenchmarkMessagesViewQuickSearch(b *testing.B) {
	const count = 500
	for _, size := range []int{100 << 10, 1 << 20} {
		msgs := make([]queue.Message, count)
		for i := range msgs {
			chunk := fmt.Sprintf(`{"orderId":"ORD-%06d","Customer":"Example Customer","items":[1,2,3]},`, i)
			msgs[i] = withBody(fmt.Sprintf("msg-%d", i), int64(i), strings.Repeat(chunk, size/len(chunk)+1)[:size])
		}
		b.Run(fmt.Sprintf("index/%dKB", size>>10), func(b *testing.B) {
			_, _, _, mv := newTestMessagesView(b)
			b.ReportAllocs()
			for b.Loop() {
				mv.repaint(msgs)
				mv.applyQuickSearch("zz-no-match")
			}
		})
		b.Run(fmt.Sprintf("keystroke/%dKB", size>>10), func(b *testing.B) {
			_, _, _, mv := newTestMessagesView(b)
			mv.repaint(msgs)
			mv.applyQuickSearch("zz-no-match")
			b.ReportAllocs()
			for b.Loop() {
				mv.applyQuickSearch("zz-no-matc")
				mv.applyQuickSearch("zz-no-match")
			}
		})
	}
}

func TestMessagesViewQuickSearchPersistsAfterRepaint(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("order")
	mv.repaint([]queue.Message{{ID: "msg-1", JMSType: "order-created", Timestamp: time.Unix(1, 0)}})
	// Second repaint with new data — quick search must still apply.
	mv.repaint([]queue.Message{
		{ID: "msg-1", JMSType: "order-created", Timestamp: time.Unix(1, 0)},
		{ID: "msg-2", JMSType: "invoice-created", Timestamp: time.Unix(2, 0)},
	})

	if got := mv.table.GetRowCount(); got != 2 { // header + 1 match
		t.Errorf("row count after second repaint = %d, want 2 (header + 1 match)", got)
	}
}

func TestMessagesViewQuickSearchClear(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("order")
	mv.repaint([]queue.Message{
		{ID: "msg-1", JMSType: "order-created", Timestamp: time.Unix(1, 0)},
		{ID: "msg-2", JMSType: "invoice-created", Timestamp: time.Unix(2, 0)},
	})
	mv.applyQuickSearch("")

	if got := mv.table.GetRowCount(); got != 3 { // header + 2 rows
		t.Errorf("row count after clear = %d, want 3", got)
	}
}

func TestMessagesViewMarkAllOnlyMarksSearchFilteredRows(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.applyQuickSearch("order")
	mv.repaint([]queue.Message{
		{ID: "msg-1", JMSType: "order-created", Timestamp: time.Unix(2, 0)},
		{ID: "msg-2", JMSType: "invoice-created", Timestamp: time.Unix(1, 0)},
	})

	mv.markAll()

	if len(mv.marked) != 1 || !mv.marked["msg-1"] {
		t.Errorf("marked = %v, want just msg-1 (search-filtered out msg-2)", mv.marked)
	}
}

func TestMessagesViewTitleUpdatesWithFilterAndSearch(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.updateTitle()
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: max=500) "; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}

	mv.query = ui.MessageQuery{JMSType: "order-created"}
	mv.updateTitle()
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: type=order-created max=500) "; got != want {
		t.Errorf("title with filter = %q, want %q", got, want)
	}

	mv.applyQuickSearch("foo")
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: type=order-created max=500) [search: foo] "; got != want {
		t.Errorf("title with filter and search = %q, want %q", got, want)
	}

	mv.query = ui.MessageQuery{JMSType: "order-created", MaxCount: 25}
	mv.updateTitle()
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: type=order-created max=25) [search: foo] "; got != want {
		t.Errorf("title with explicit max count = %q, want %q", got, want)
	}
}

func TestBrowseNote(t *testing.T) {
	tests := []struct {
		name     string
		filtered bool
		n        int
		hasMore  bool
		pending  int64
		want     string
	}{
		{"unfiltered, broker stopped at 400", false, 400, true, 1600, "showing 400 of 1600"},
		{"unfiltered, maxCount reached", false, 500, true, 1600, "showing 500 of 1600"},
		{"unfiltered, hasMore wrongly false", false, 400, false, 1600, "showing 400 of 1600"},
		{"unfiltered, whole queue", false, 10, false, 10, ""},
		{"unfiltered, pending unknown, hasMore", false, 400, true, -1, "first 400 browsed, more on queue"},
		{"unfiltered, pending unknown, complete", false, 10, false, -1, ""},
		{"filtered, hasMore", true, 0, true, -1, "first 0 browsed, more on queue"},
		{"filtered, complete", true, 3, false, -1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := browseNote(tt.filtered, tt.n, tt.hasMore, tt.pending); got != tt.want {
				t.Errorf("browseNote() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNarrowsMessages(t *testing.T) {
	tests := []struct {
		name string
		f    queue.MessageFilter
		want bool
	}{
		{"max count only", queue.MessageFilter{MaxCount: 500}, false},
		{"JMS type", queue.MessageFilter{JMSType: "TypeB", MaxCount: 500}, true},
		{"message ID", queue.MessageFilter{MessageID: "ID:1"}, true},
		{"from date", queue.MessageFilter{FromDate: time.Unix(1, 0)}, true},
		{"to date", queue.MessageFilter{ToDate: time.Unix(1, 0)}, true},
	}
	for _, tt := range tests {
		if got := narrowsMessages(tt.f); got != tt.want {
			t.Errorf("%s: narrowsMessages() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestMessagesViewApplyLoadSetsTheTitleNote covers what a completed Load
// does with hasMore and the pending count: the note lands in the title,
// between the filter description and the quick search.
func TestMessagesViewApplyLoadSetsTheTitleNote(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	unfiltered := withDefaultMaxCount(queue.MessageFilter{})

	mv.applyLoad("orders", unfiltered, make([]queue.Message, 400), true, 1600, nil)
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: max=500) (showing 400 of 1600) "; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}

	mv.query = ui.MessageQuery{JMSType: "TypeB"}
	mv.applyQuickSearch("foo")
	mv.applyLoad("orders", withDefaultMaxCount(mv.query.Resolve(time.Now())), nil, true, -1, nil)
	want := " Messages — orders (filter: type=TypeB max=500) (first 0 browsed, more on queue) [search: foo] "
	if got := mv.table.GetTitle(); got != want {
		t.Errorf("filtered title = %q, want %q", got, want)
	}

	mv.applyLoad("orders", withDefaultMaxCount(mv.query.Resolve(time.Now())), nil, false, -1, nil)
	if got, want := mv.table.GetTitle(), " Messages — orders (filter: type=TypeB max=500) [search: foo] "; got != want {
		t.Errorf("complete browse title = %q, want %q (no note)", got, want)
	}
}

// TestMessagesViewTitleNoteActuallyRenders guards against the note being
// swallowed as a color tag when drawn (titles use "(…)", never "[…]").
func TestMessagesViewTitleNoteActuallyRenders(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"

	mv.applyLoad("orders", withDefaultMaxCount(queue.MessageFilter{}), make([]queue.Message, 400), true, 1600, nil)

	rendered := renderedScreenText(t, mv.table, 120, 10)
	if !strings.Contains(rendered, "(showing 400 of 1600)") {
		t.Errorf("rendered screen = %q, want it to contain %q", rendered, "(showing 400 of 1600)")
	}
}

// loadedMessages applies a completed load of n messages (TypeA, then TypeB
// alternating), as Load would.
func loadedMessages(mv *MessagesView, n int, hasMore bool, pending int64) {
	msgs := make([]queue.Message, n)
	for i := range msgs {
		typ := "TypeA"
		if i%2 == 1 {
			typ = "TypeB"
		}
		msgs[i] = queue.Message{ID: fmt.Sprintf("ID:%d", i), JMSType: typ, Timestamp: time.Unix(int64(i), 0)}
	}
	mv.applyLoad("orders", withDefaultMaxCount(queue.MessageFilter{}), msgs, hasMore, pending, nil)
}

func TestMessagesViewExportSetMarkedOnly(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	loadedMessages(mv, 6, true, 1600)
	mv.marked = map[string]bool{"ID:1": true, "ID:4": true}

	set := mv.exportSet()

	if len(set.msgs) != 2 || set.total != 0 || set.hasMore {
		t.Errorf("set = %d msgs, total %d, hasMore %v; want exactly the 2 marked, never incomplete", len(set.msgs), set.total, set.hasMore)
	}
}

func TestMessagesViewExportSetShownRespectsQuickSearch(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	loadedMessages(mv, 6, false, 6)
	mv.applyQuickSearch("TypeB")

	set := mv.exportSet()

	if len(set.msgs) != 3 {
		t.Fatalf("set has %d msgs, want the 3 TypeB ones shown", len(set.msgs))
	}
	for _, m := range set.msgs {
		if m.JMSType != "TypeB" {
			t.Errorf("exported %s, which the quick search hides", m.ID)
		}
	}
	if set.total != 0 || set.hasMore {
		t.Errorf("total %d, hasMore %v; want no note — the load saw the whole queue", set.total, set.hasMore)
	}
}

func TestMessagesViewExportSetSaysWhenTheLoadWasIncomplete(t *testing.T) {
	tests := []struct {
		name        string
		hasMore     bool
		pending     int64
		wantTotal   int64
		wantHasMore bool
	}{
		{"pending known", true, 1600, 1600, true},
		{"hasMore only, pending unknown", true, -1, 0, true},
		{"complete", false, 4, 0, false},
	}
	for _, tt := range tests {
		_, _, _, mv := newTestMessagesView(t)
		mv.queueName = "orders"
		loadedMessages(mv, 4, tt.hasMore, tt.pending)

		set := mv.exportSet()

		if set.total != tt.wantTotal || set.hasMore != tt.wantHasMore {
			t.Errorf("%s: total %d, hasMore %v; want %d, %v", tt.name, set.total, set.hasMore, tt.wantTotal, tt.wantHasMore)
		}
		if tt.wantTotal > 0 && !strings.Contains(exportedStatus("/x", set), "4 of 1600 message(s) (only what the list shows)") {
			t.Errorf("%s: status = %q", tt.name, exportedStatus("/x", set))
		}
	}
}

func TestMessagesViewExportKey(t *testing.T) {
	host, _, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	press := func() { mv.table.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'e', tcell.ModNone)) }

	press()
	if mv.export.prompt.Visible() || !strings.Contains(host.status, "No messages to export") {
		t.Errorf("empty list: prompt visible %v, status %q; want no prompt and a note", mv.export.prompt.Visible(), host.status)
	}

	loadedMessages(mv, 3, false, 3)
	press()
	if !mv.export.prompt.Visible() {
		t.Error("'e' with messages shown didn't open the export prompt")
	}
}

func TestWithDefaultMaxCount(t *testing.T) {
	tests := []struct {
		name string
		in   queue.MessageFilter
		want int
	}{
		{"unset defaults", queue.MessageFilter{}, defaultBrowseMaxCount},
		{"negative defaults", queue.MessageFilter{MaxCount: -1}, defaultBrowseMaxCount},
		{"positive unchanged", queue.MessageFilter{MaxCount: 25}, 25},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := withDefaultMaxCount(tt.in)
			if got.MaxCount != tt.want {
				t.Errorf("withDefaultMaxCount(%+v).MaxCount = %d, want %d", tt.in, got.MaxCount, tt.want)
			}
		})
	}

	original := queue.MessageFilter{JMSType: "order-created"}
	if got := withDefaultMaxCount(original); got.JMSType != "order-created" {
		t.Errorf("withDefaultMaxCount changed JMSType: got %q", got.JMSType)
	}
	if original.MaxCount != 0 {
		t.Errorf("withDefaultMaxCount mutated its input: MaxCount = %d, want 0", original.MaxCount)
	}
}

func TestMessagesViewToggleMarkMarksAndUnmarks(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(3, 0)},
		{ID: "msg-2", Timestamp: time.Unix(2, 0)},
	})
	mv.table.Select(1, 0) // row 1 = msg-1 (newest first)

	mv.toggleMark()
	if !mv.marked["msg-1"] {
		t.Fatal("toggleMark() did not mark msg-1")
	}
	if got := mv.table.GetCell(1, 0).Text; got != "✓" {
		t.Errorf("marker cell = %q, want \"✓\"", got)
	}

	// toggleMark advances the cursor to row 2; toggle again unmarks... no,
	// it marks row 2. Move back to row 1 explicitly to test unmarking it.
	mv.table.Select(1, 0)
	mv.toggleMark()
	if mv.marked["msg-1"] {
		t.Fatal("second toggleMark() on msg-1 should have unmarked it")
	}
	if got := mv.table.GetCell(1, 0).Text; got != " " {
		t.Errorf("marker cell after unmark = %q, want \" \"", got)
	}
}

func TestMessagesViewToggleMarkAdvancesCursor(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(2, 0)},
		{ID: "msg-2", Timestamp: time.Unix(1, 0)},
	})
	mv.table.Select(1, 0)
	mv.toggleMark()
	if row, _ := mv.table.GetSelection(); row != 2 {
		t.Errorf("cursor row after toggleMark() = %d, want 2", row)
	}
}

func TestMessagesViewToggleMarkSkipsMessagesWithoutID(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "", Timestamp: time.Unix(1, 0)},
	})
	mv.table.Select(1, 0)
	mv.toggleMark()
	if len(mv.marked) != 0 {
		t.Errorf("toggleMark() on ID-less message marked something: %v", mv.marked)
	}
}

func TestMessagesViewMarkAllSkipsMessagesWithoutID(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(3, 0)},
		{ID: "", Timestamp: time.Unix(2, 0)},
		{ID: "msg-3", Timestamp: time.Unix(1, 0)},
	})
	mv.markAll()
	if got, want := len(mv.marked), 2; got != want {
		t.Fatalf("marked count = %d, want %d", got, want)
	}
	if !mv.marked["msg-1"] || !mv.marked["msg-3"] {
		t.Errorf("markAll() did not mark expected IDs: %v", mv.marked)
	}
}

func TestMessagesViewClearMarksResetsAll(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0)},
	})
	mv.markAll()
	mv.clearMarks()
	if len(mv.marked) != 0 {
		t.Errorf("marked after clearMarks() = %v, want empty", mv.marked)
	}
	if got := mv.table.GetCell(1, 0).Text; got != " " {
		t.Errorf("marker cell after clearMarks() = %q, want \" \"", got)
	}
}

func TestMessagesViewMarkedIDsMatchesDisplayOrder(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "old", Timestamp: time.Unix(1, 0)},
		{ID: "new", Timestamp: time.Unix(2, 0)},
	})
	mv.markAll() // display order is newest-first: "new", then "old"

	ids := mv.markedIDs()
	want := []string{"new", "old"}
	if len(ids) != len(want) {
		t.Fatalf("markedIDs() = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("markedIDs()[%d] = %q, want %q", i, ids[i], want[i])
		}
	}
}

func TestMessagesViewRepaintClearsMarks(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "msg-1", Timestamp: time.Unix(1, 0)},
	})
	mv.markAll()
	mv.repaint([]queue.Message{{ID: "msg-1", Timestamp: time.Unix(1, 0)}})
	if len(mv.marked) != 0 {
		t.Errorf("marked after repaint() = %v, want empty (marks reset on reload)", mv.marked)
	}
}

// TestMessagesViewPurgeKeyShowsJMSTypePrompt is the regression test for
// purge inside a queue skipping the JMS Type prompt (spec-wip
// bugfix-purge-completeness, defect 3): 'p' must open the prompt first,
// exactly like the queue list's 'p'.
func TestMessagesViewPurgeKeyShowsJMSTypePrompt(t *testing.T) {
	_, confirm, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"

	mv.table.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModNone))

	if !mv.purge.prompt.Visible() {
		t.Error("JMS Type prompt is not visible after pressing 'p'")
	}
	if confirm.Visible() {
		t.Error("confirm dialog is visible before the JMS Type prompt was continued past")
	}
}

// TestMessagesViewPurgePromptContinuesToConfirm follows the purge past the
// prompt: Enter on a blank JMS Type continues to the confirm dialog.
func TestMessagesViewPurgePromptContinuesToConfirm(t *testing.T) {
	host, confirm, _, mv := newTestMessagesView(t)
	// The prompt's automatic scan would finish on its own goroutine (the
	// fake host runs QueueUpdateDraw inline), racing the key press below.
	host.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	mv.queueName = "orders"
	mv.table.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModNone))

	focusTree(mv.purge.prompt.Primitive())
	send(mv.purge.prompt.Primitive(), key(tcell.KeyEnter))

	if mv.purge.prompt.Visible() {
		t.Error("JMS Type prompt still visible after Enter on a blank field")
	}
	if !confirm.Visible() {
		t.Error("confirm dialog not visible after continuing past the JMS Type prompt")
	}
}

func TestMessagesViewDeleteMarkedNoopOnEmptyList(t *testing.T) {
	_, confirm, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.repaint(nil)

	mv.deleteMarked()

	if confirm.Visible() {
		t.Error("deleteMarked() on an empty list should not open the confirm dialog")
	}
}

func TestMessagesViewMoveMarkedNoopOnEmptyList(t *testing.T) {
	_, _, movePicker, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.repaint(nil)

	mv.moveMarked()

	if movePicker.Visible() {
		t.Error("moveMarked() on an empty list should not open the move picker")
	}
}

func TestMessagesViewDeleteFallsBackToCursorWhenNothingMarked(t *testing.T) {
	_, confirm, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.repaint([]queue.Message{{ID: "msg-1", Timestamp: time.Unix(1, 0)}})
	mv.table.Select(1, 0) // cursor on the only row; nothing marked

	mv.deleteMarked()

	if !confirm.Visible() {
		t.Fatal("deleteMarked() with a cursor row but no marks should open the confirm dialog")
	}
	want := `Delete message from "orders"?`
	if got := renderedScreenText(t, confirm.Primitive(), 60, 8); !strings.Contains(got, want) {
		t.Errorf("rendered confirm dialog = %q, want it to contain %q", got, want)
	}
}

func TestMessagesViewMoveFallsBackToCursorWhenNothingMarked(t *testing.T) {
	_, _, movePicker, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.repaint([]queue.Message{{ID: "msg-1", Timestamp: time.Unix(1, 0)}})
	mv.table.Select(1, 0) // cursor on the only row; nothing marked

	mv.moveMarked()

	if !movePicker.Visible() {
		t.Error("moveMarked() with a cursor row but no marks should open the move picker")
	}
}

func TestMessagesViewTargetIDsPrefersMarkedOverCursor(t *testing.T) {
	mv := newTestMessagesViewWithMsgs(t, []queue.Message{
		{ID: "new", Timestamp: time.Unix(2, 0)},
		{ID: "old", Timestamp: time.Unix(1, 0)},
	})
	mv.table.Select(1, 0) // cursor on "new"
	mv.marked = map[string]bool{"old": true}

	ids := mv.targetIDs()
	if len(ids) != 1 || ids[0] != "old" {
		t.Errorf("targetIDs() = %v, want [\"old\"] (the marked set, not the cursor row)", ids)
	}
}

func TestMessagesViewDeleteFallsBackNoopWhenCursorRowHasNoID(t *testing.T) {
	_, confirm, _, mv := newTestMessagesView(t)
	mv.queueName = "orders"
	mv.repaint([]queue.Message{{ID: "", Timestamp: time.Unix(1, 0)}})
	mv.table.Select(1, 0)

	mv.deleteMarked()

	if confirm.Visible() {
		t.Error("deleteMarked() should not fall back to a cursor row with no ID")
	}
}

// TestMessagesViewRepaintScrollsToTopWithManyRows guards against the same
// bug fixed for queuesView (spec/11-bugfix-queues-scroll-to-top):
// tview.Table's "track end" auto-scroll latches on during the table's
// first, still-empty draw and stays latched through repaint, scrolling a
// long list to the bottom instead of the top.
func TestMessagesViewRepaintScrollsToTopWithManyRows(t *testing.T) {
	_, _, _, mv := newTestMessagesView(t)
	mv.table.SetRect(0, 0, 60, 15) // fewer visible rows than messages below

	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatalf("screen.Init: %v", err)
	}
	screen.SetSize(60, 15)

	// First draw while the table is still empty (header only), mirroring
	// the real sequence: OpenMessages draws before the async load returns.
	mv.table.Draw(screen)

	msgs := make([]queue.Message, 50)
	for i := range msgs {
		msgs[i] = queue.Message{ID: fmt.Sprintf("id-%02d", i), Timestamp: time.Unix(int64(i), 0)}
	}
	mv.repaint(msgs)

	// The redraw that follows repaint via QueueUpdateDraw.
	mv.table.Draw(screen)

	if row, _ := mv.table.GetOffset(); row != 0 {
		t.Errorf("table scrolled away from top: rowOffset = %d, want 0", row)
	}
}

// newTestMessagesViewWithDrawSignal is newTestMessagesView with a
// draw-signaling host and backend b, for tests that wait on Load().
func newTestMessagesViewWithDrawSignal(t *testing.T, b *fakeQueueBackend) (*drawSignalingHost, *MessagesView) {
	t.Helper()
	base := newFakeViewHost()
	base.backend = b
	host := &drawSignalingHost{fakeViewHost: base, drawn: make(chan struct{}, 4)}
	mv := NewMessagesView(host, dialog.NewMessageFilter(host, dialog.NewTimeRangeModal(host)),
		dialog.NewSendMessageOverlay(host, dialog.NewSnippetPicker(host, snippet.NewStore("")), dialog.NewConfirmDialog(host)),
		dialog.NewConfirmDialog(host), dialog.NewMovePicker(host), dialog.NewJMSTypePrompt(host, dialog.NewTimeRangeModal(host)), dialog.NewTextPrompt(host),
		func(string, queue.Message) {})
	return host, mv
}

func TestMessagesViewLoadRunsAsAnAbortableOperation(t *testing.T) {
	backend := &fakeQueueBackend{browseFn: func(context.Context, string, queue.MessageFilter) ([]queue.Message, bool, error) {
		return []queue.Message{{ID: "ID:1", Timestamp: time.Unix(1, 0)}}, false, nil
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	mv.queueName = "orders"

	mv.Load()
	<-host.drawn

	op := host.lastOperation()
	if op == nil {
		t.Fatal("Load() started no operation")
	}
	if op.title != `Loading messages from "orders"` || op.total != 0 || op.kind != ui.OpAbortable {
		t.Errorf("operation = %q, total %d, kind %v; want the queue's loading title, 0, abortable", op.title, op.total, op.kind)
	}
	if !op.isFinished() {
		t.Error("operation not finished after the load")
	}
	if len(mv.msgs) != 1 {
		t.Errorf("loaded %d message(s), want 1", len(mv.msgs))
	}
}

func TestMessagesViewLoadCancelledDropsTheOldMessages(t *testing.T) {
	started := make(chan struct{})
	backend := &fakeQueueBackend{browseFn: func(ctx context.Context, _ string, _ queue.MessageFilter) ([]queue.Message, bool, error) {
		close(started)
		<-ctx.Done()
		return nil, false, ctx.Err()
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	mv.queueName = "orders"
	mv.repaint([]queue.Message{{ID: "ID:old", Timestamp: time.Unix(1, 0)}}) // another load's messages
	mv.marked["ID:old"] = true

	mv.Load()
	<-started
	op := host.lastOperation()
	op.stop()
	<-host.drawn

	if got := mv.table.GetCell(1, 0).Text; got != loadCancelledStatus {
		t.Errorf("row(1,0) after Esc = %q, want %q", got, loadCancelledStatus)
	}
	if len(mv.msgs) != 0 || len(mv.marked) != 0 {
		t.Errorf("after Esc: %d message(s), %d mark(s); want none left to act on", len(mv.msgs), len(mv.marked))
	}
	if ids := mv.targetIDs(); len(ids) != 0 {
		t.Errorf("targetIDs() = %v, want nothing for d/m to act on", ids)
	}
	if !op.isFinished() {
		t.Error("cancelled operation not finished")
	}
}

func TestRunEachStopsBeforeTheNextOne(t *testing.T) {
	host := newFakeViewHost()
	op := host.StartOperation("Deleting", 3, ui.OpStoppable).(*fakeOperation)
	var called []string
	done, failed := runEach(op, []string{"a", "b", "c"}, func(id string) error {
		called = append(called, id)
		if id == "b" {
			op.stop() // Esc while "b" is in flight
			return errors.New("broken")
		}
		return nil
	})

	if done != 2 || failed != 1 {
		t.Errorf("runEach() = %d done, %d failed; want 2, 1", done, failed)
	}
	if strings.Join(called, ",") != "a,b" {
		t.Errorf("called %v, want a and b only (stop before c)", called)
	}
	if got, want := fmt.Sprint(op.stepsTaken()), "[[1 0] [2 1]]"; got != want {
		t.Errorf("steps = %s, want %s (failures count as done)", got, want)
	}
}

func TestBulkStatus(t *testing.T) {
	tests := []struct {
		verb, target        string
		done, failed, total int
		want                string
	}{
		{"Deleted", "", 3, 0, 3, "Deleted 3 message(s)"},
		{"Deleted", "", 1, 0, 1, "Deleted message"},
		{"Deleted", "", 3, 1, 3, "[red]Deleted 2/3 message(s); 1 failed[-]"},
		{"Deleted", "", 1, 0, 3, "[yellow]Deleted 1 of 3 message(s); cancelled[-]"},
		{"Moved", ` to "archive"`, 2, 1, 5, `[red]Moved 1 of 5 message(s) to "archive"; 1 failed; cancelled[-]`},
		{"Moved", ` to "archive"`, 1, 0, 1, `Moved message to "archive"`},
	}
	for _, tt := range tests {
		if got := bulkStatus(tt.verb, tt.target, tt.done, tt.failed, tt.total); got != tt.want {
			t.Errorf("bulkStatus(%q, %q, %d, %d, %d) = %q, want %q", tt.verb, tt.target, tt.done, tt.failed, tt.total, got, tt.want)
		}
	}
}

// threeMarked loads three messages into mv and marks them all.
func threeMarked(mv *MessagesView) {
	mv.queueName = "orders"
	mv.repaint([]queue.Message{
		{ID: "ID:1", Timestamp: time.Unix(3, 0)},
		{ID: "ID:2", Timestamp: time.Unix(2, 0)},
		{ID: "ID:3", Timestamp: time.Unix(1, 0)},
	})
	for _, m := range mv.msgs {
		mv.marked[m.ID] = true
	}
}

func TestMessagesViewDeleteMarkedRunsACountedOperation(t *testing.T) {
	var mu sync.Mutex
	var removed []string
	backend := &fakeQueueBackend{removeMessageFn: func(_ context.Context, _, id string) error {
		mu.Lock()
		removed = append(removed, id)
		mu.Unlock()
		return nil
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	threeMarked(mv)

	mv.deleteMarked()
	confirmYes(mv.confirm)
	<-host.drawn // the delete's result
	<-host.drawn // the reload it starts

	ops := host.operationsSnapshot()
	if len(ops) != 2 {
		t.Fatalf("started %d operation(s), want the delete and the reload", len(ops))
	}
	op := ops[0]
	if op.title != `Deleting 3 message(s) from "orders"` || op.total != 3 || op.kind != ui.OpStoppable {
		t.Errorf("operation = %q, total %d, kind %v; want the counted delete, stoppable", op.title, op.total, op.kind)
	}
	if got, want := fmt.Sprint(op.stepsTaken()), "[[1 0] [2 0] [3 0]]"; got != want {
		t.Errorf("steps = %s, want %s", got, want)
	}
	if !op.isFinished() {
		t.Error("delete operation not finished")
	}
	if host.status != "Deleted 3 message(s)" {
		t.Errorf("status = %q, want %q", host.status, "Deleted 3 message(s)")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(removed) != 3 {
		t.Errorf("removed %v, want all three", removed)
	}
}

func TestMessagesViewDeleteStoppedMidwayReportsCancelled(t *testing.T) {
	var host *drawSignalingHost
	calls := 0
	backend := &fakeQueueBackend{removeMessageFn: func(context.Context, string, string) error {
		calls++
		host.lastOperation().stop() // Esc during the first removal
		return nil
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	threeMarked(mv)

	mv.deleteMarked()
	confirmYes(mv.confirm)
	<-host.drawn
	<-host.drawn

	if calls != 1 {
		t.Errorf("%d removal(s), want 1 (stop before the next)", calls)
	}
	if want := "[yellow]Deleted 1 of 3 message(s); cancelled[-]"; host.status != want {
		t.Errorf("status = %q, want %q", host.status, want)
	}
}

func TestMessagesViewDeleteCursorRowRunsAnUncountedOperation(t *testing.T) {
	host, mv := newTestMessagesViewWithDrawSignal(t, &fakeQueueBackend{})
	mv.queueName = "orders"
	mv.repaint([]queue.Message{{ID: "ID:1", Timestamp: time.Unix(1, 0)}})
	mv.table.Select(1, 0)

	mv.deleteMarked()
	confirmYes(mv.confirm)
	<-host.drawn
	<-host.drawn

	op := host.operationsSnapshot()[0]
	if op.title != `Deleting message from "orders"` || op.total != 0 {
		t.Errorf("operation = %q, total %d; want the single delete, uncounted", op.title, op.total)
	}
}

func TestMessagesViewRunBulkMove(t *testing.T) {
	tests := []struct {
		marked    bool
		wantTitle string
		wantTotal int
	}{
		{true, `Moving 2 message(s) from "orders" to "archive"`, 2},
		{false, `Moving message from "orders" to "archive"`, 0},
	}
	for _, tt := range tests {
		var mu sync.Mutex
		var moved []string
		backend := &fakeQueueBackend{moveMessageFn: func(_ context.Context, _, id, target string) error {
			mu.Lock()
			moved = append(moved, id+">"+target)
			mu.Unlock()
			return nil
		}}
		host, mv := newTestMessagesViewWithDrawSignal(t, backend)
		mv.queueName = "orders"
		restored := false
		ids := []string{"ID:1", "ID:2"}
		if !tt.marked {
			ids = ids[:1]
		}

		mv.runBulkMove("orders", "archive", ids, tt.marked, func() { restored = true })
		<-host.drawn // the reload

		op := host.operationsSnapshot()[0]
		if op.title != tt.wantTitle || op.total != tt.wantTotal || op.kind != ui.OpStoppable {
			t.Errorf("marked %v: operation = %q, total %d, kind %v; want %q, %d, stoppable", tt.marked, op.title, op.total, op.kind, tt.wantTitle, tt.wantTotal)
		}
		if !op.isFinished() || !restored {
			t.Errorf("marked %v: finished %v, restored %v; want both", tt.marked, op.isFinished(), restored)
		}
		mu.Lock()
		if len(moved) != len(ids) {
			t.Errorf("marked %v: moved %v, want %d", tt.marked, moved, len(ids))
		}
		mu.Unlock()
	}
}

// TestDescribeMessageQueryRange: the title shows the time range as the
// modal labels it — local time, a bare date for whole days, minutes
// otherwise — and a relative one as "last …". It used to format the
// stored UTC instant date-only, which showed the previous day east of UTC
// and dropped the time of day.
func TestDescribeMessageQueryRange(t *testing.T) {
	zone := time.FixedZone("UTC+2", 2*60*60)
	orig := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = orig })

	tests := []struct {
		name string
		q    ui.MessageQuery
		want string
	}{
		{"any time shows no range", ui.MessageQuery{}, "max=500"},
		{"relative", ui.MessageQuery{JMSType: "order-created", Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}, MaxCount: 100}, "type=order-created last 1h max=100"},
		{"absolute in local time", ui.MessageQuery{Range: ui.TimeRange{
			Mode: ui.TimeRangeAbsolute,
			From: time.Date(2026, 12, 1, 0, 0, 0, 0, zone).UTC(),
			To:   time.Date(2026, 12, 2, 16, 0, 0, 0, zone).UTC(),
		}}, "2026-12-01 → 2026-12-02 16:00 max=500"},
		{"open-ended", ui.MessageQuery{Range: ui.TimeRange{
			Mode: ui.TimeRangeAbsolute,
			From: time.Date(2026, 12, 1, 15, 30, 0, 0, zone),
		}}, "from 2026-12-01 15:30 max=500"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describeMessageQuery(tt.q); got != tt.want {
				t.Errorf("describeMessageQuery() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMessagesViewLoadResolvesRelativeRange: every Load resolves a
// relative range against the current time, so "last 15m" moves with each
// refresh instead of staying where it was when applied.
func TestMessagesViewLoadResolvesRelativeRange(t *testing.T) {
	var mu sync.Mutex
	var got []queue.MessageFilter
	backend := &fakeQueueBackend{browseFn: func(_ context.Context, _ string, f queue.MessageFilter) ([]queue.Message, bool, error) {
		mu.Lock()
		got = append(got, f)
		mu.Unlock()
		return nil, false, nil
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	mv.queueName = "orders"
	mv.query = ui.MessageQuery{Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 0}} // 15m

	var before, after [2]time.Time
	for i := range 2 {
		before[i] = time.Now()
		mv.Load()
		<-host.drawn
		after[i] = time.Now()
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("browsed %d times, want 2", len(got))
	}
	for i, f := range got {
		if f.ToDate.Before(before[i]) || f.ToDate.After(after[i]) {
			t.Errorf("load %d: To = %v, want the time of that load (%v … %v)", i, f.ToDate, before[i], after[i])
		}
		if d := f.ToDate.Sub(f.FromDate); d != 15*time.Minute {
			t.Errorf("load %d: window = %v, want 15m", i, d)
		}
	}
}

// TestMessagesViewPurgePrefillsTheActiveFilter: 'p' starts the purge from
// the active filter's type and time range, without its max count (bulk
// operations take none).
func TestMessagesViewPurgePrefillsTheActiveFilter(t *testing.T) {
	var got *queue.MessageFilter
	backend := &fakeQueueBackend{deleteMessagesFn: func(_ context.Context, _ string, f queue.MessageFilter) (int, error) {
		got = &f
		return 1, nil
	}}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	host.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	mv.queueName = "orders"
	mv.query = ui.MessageQuery{JMSType: "TypeB", Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}, MaxCount: 25}

	mv.table.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModNone))
	focusTree(mv.purge.prompt.Primitive())
	send(mv.purge.prompt.Primitive(), key(tcell.KeyEnter))
	confirmYes(mv.purge.confirm)
	<-host.drawn

	if got == nil {
		t.Fatal("purge didn't call DeleteMessages")
	}
	if got.JMSType != "TypeB" || got.ToDate.Sub(got.FromDate) != time.Hour || got.MaxCount != 0 {
		t.Errorf("DeleteMessages filter = %+v, want TypeB over the last 1h, no max count", *got)
	}
}

// TestMessagesViewMoveAllPrefillsTheActiveFilter: 'M' moves from the open
// queue like the queue list's 'M', starting from the active filter's type
// and time range, and reloads the view afterwards.
func TestMessagesViewMoveAllPrefillsTheActiveFilter(t *testing.T) {
	moved := make(chan queue.MessageFilter, 1)
	backend := &fakeQueueBackend{
		summaries: []queue.Summary{{Name: "orders"}, {Name: "archive"}},
		moveMessagesFn: func(_ context.Context, src, _ string, f queue.MessageFilter) (int, error) {
			if src != "orders" {
				t.Errorf("moved from %q, want the open queue", src)
			}
			moved <- f
			return 1, nil
		},
	}
	host, mv := newTestMessagesViewWithDrawSignal(t, backend)
	host.scanJMSTypesFn = func(context.Context, string, int) (ui.JMSTypeScan, error) { select {} }
	mv.queueName = "orders"
	mv.query = ui.MessageQuery{JMSType: "TypeB", Range: ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}, MaxCount: 25}

	mv.table.GetInputCapture()(tcell.NewEventKey(tcell.KeyRune, 'M', tcell.ModNone))
	if !mv.moveAll.prompt.Visible() {
		t.Fatal("'M' didn't open the filter prompt")
	}
	focusTree(mv.moveAll.prompt.Primitive())
	send(mv.moveAll.prompt.Primitive(), key(tcell.KeyEnter))
	<-host.drawn // the picker's queue list
	focusTree(mv.moveAll.picker.Primitive())
	send(mv.moveAll.picker.Primitive(), key(tcell.KeyEnter))

	select {
	case got := <-moved:
		if got.JMSType != "TypeB" || got.ToDate.Sub(got.FromDate) != time.Hour || got.MaxCount != 0 {
			t.Errorf("MoveMessages filter = %+v, want TypeB over the last 1h, no max count", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("choosing a target didn't move anything")
	}
	<-host.drawn // the move's result
	select {
	case <-host.drawn: // the reload
	case <-time.After(2 * time.Second):
		t.Fatal("the view didn't reload after the move")
	}
	ops := host.operationsSnapshot()
	if last := ops[len(ops)-1]; last.title != `Loading messages from "orders"` {
		t.Errorf("last operation = %q, want the reload", last.title)
	}
}
