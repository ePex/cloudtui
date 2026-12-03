package view

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/ePex/cloudtui/tui/internal/config"
	"github.com/ePex/cloudtui/tui/internal/dialog"
	"github.com/ePex/cloudtui/tui/internal/queue"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

// MessagesView shows the messages currently in a specific queue. It is not a
// registered ui.View (no SwitchTo / home dashboard entry); it is opened
// exclusively via App.OpenMessages and returns to "queues" on Esc/Backspace.
//
// Messages can be multi-selected ("marked", tracked in marked by message ID)
// independently of the table's cursor: space toggles the mark on the row
// under the cursor, 'a' marks all, 'n' clears all marks, and 'd'/'m' act on
// the marked set (delete / move). If nothing is marked, 'd'/'m' fall back to
// the single message under the cursor, so they also work as a single-item
// shortcut without requiring an explicit mark first. Marks are cleared on
// every reload (load), since a refreshed list may reorder or drop messages.
//
// Two independent, composable filter mechanisms narrow what's shown: the
// server-side filter ('f', a queue.MessageFilter applied by the backend —
// see load) determines what's fetched; quick search ('/', a live,
// client-side substring match of the JMS type, correlation ID and full body
// of the already-fetched allMsgs — see applyQuickSearch/refilter)
// determines what's displayed from that. Mark/
// target logic only ever sees msgs, the currently-displayed (search-
// filtered) set.
type MessagesView struct {
	table         *tview.Table
	searchInput   *tview.InputField
	flex          *tview.Flex
	host          ui.MessagesHost
	messageFilter *dialog.MessageFilter
	sendMessage   *dialog.SendMessageOverlay
	confirm       *dialog.ConfirmDialog
	movePicker    *dialog.MovePicker
	purge         purgeFlow
	moveAll       moveAllFlow
	queueName     string
	allMsgs       []queue.Message // full set from the last load, pre-quick-search
	searchKeys    [][]string      // lowercased searchFields per allMsgs entry; nil until the first search on this load
	quickSearch   string          // active quick-search text (client-side)
	query         ui.MessageQuery // active server-side filter; resolved on every Load
	browseNote    string          // last load's "showing n of m"-style title note (browseNote)
	loadHasMore   bool            // last load: the backend reported more (for the export's note)
	loadPending   int64           // last load: the queue's pending count, -1 if unknown
	export        exportFlow
	msgs          []queue.Message // sorted, quick-search-filtered snapshot, index 0 = row 1
	marked        map[string]bool // message IDs currently marked
	wrap          bool            // preview column word-wrap toggle
	rowToIdx      []int           // row -> index into msgs; index 0 unused (header placeholder)
	idxToRow      []int           // msgs index -> that item's primary row
}

var _ ui.Themeable = (*MessagesView)(nil)

// ApplyPalette recolors the messages view for a live theme switch.
func (mv *MessagesView) ApplyPalette(p config.Palette) {
	bg := tcell.GetColor(p.Background)
	mv.table.SetBackgroundColor(bg)
	mv.table.SetBorderColor(tcell.GetColor(p.ViewColor("queues")))
	mv.table.SetTitleColor(tcell.GetColor(p.ViewColor("queues")))
	ui.StyleFilterInput(mv.searchInput, p)
	mv.table.SetBordersColor(tcell.GetColor(p.Border)) // the column separators
	// The header row's cells are colored when they're created, not on
	// every palette change, so redraw them with the new palette.
	mv.setHeader()
}

func (mv *MessagesView) Primitive() tview.Primitive { return mv.flex }
func (mv *MessagesView) Table() *tview.Table        { return mv.table }
func (mv *MessagesView) FilterInputs() []tview.Primitive {
	return []tview.Primitive{mv.searchInput}
}

// QueueName returns the queue this view is currently showing messages for.
func (mv *MessagesView) QueueName() string { return mv.queueName }

// Query returns the active server-side filter.
func (mv *MessagesView) Query() ui.MessageQuery { return mv.query }

// AllMessages returns the full set from the last load, pre-quick-search
// (see allMsgs's own doc comment) — used by the message filter overlay's
// JMS Type autocomplete to suggest types already visible without a fresh
// fetch.
func (mv *MessagesView) AllMessages() []queue.Message { return mv.allMsgs }

// ApplyQuery sets q as the active server-side filter, updates the title,
// and reloads.
func (mv *MessagesView) ApplyQuery(q ui.MessageQuery) {
	mv.query = q
	mv.updateTitle()
	mv.Load()
}

// Open switches this view to show queueName's messages. Quick search and
// the server-side filter persist when reopened on the same queue, but
// reset when switching to a different one — carrying a leftover filter
// across queues would silently narrow what the user sees without them
// asking.
func (mv *MessagesView) Open(queueName string) {
	if mv.queueName != queueName {
		mv.query = ui.MessageQuery{}
		mv.quickSearch = ""
		mv.searchInput.SetText("")
	}
	mv.queueName = queueName
	mv.updateTitle()
	mv.setHeader()
	mv.Load()
}

// restoreShortcuts returns focus to the message table and rewrites the
// context panel's shortcut hints after an overlay opened from here closes
// (the purge flow's JMS Type prompt) — QueuesView.restoreShortcuts' twin.
func (mv *MessagesView) restoreShortcuts() {
	mv.host.SetFocus(mv.table)
	lines := make([]string, 0, len(mv.Shortcuts()))
	for _, sc := range mv.Shortcuts() {
		lines = append(lines, fmt.Sprintf("[%s]<%s>[-] %s", mv.host.Config().Colors.Accent, sc.Key, sc.Description))
	}
	mv.host.SetContextHint(strings.Join(lines, "\n"))
}

func (mv *MessagesView) Shortcuts() []ui.Shortcut {
	wrap := "off"
	if mv.wrap {
		wrap = "on"
	}
	return []ui.Shortcut{
		{Key: "space", Description: "mark"},
		{Key: "a/n", Description: "mark all/none"},
		{Key: "d", Description: "delete marked/current"},
		{Key: "m", Description: "move marked/current"},
		{Key: "r", Description: "refresh"},
		{Key: "p/M", Description: "purge/move queue"},
		{Key: "c", Description: "create message"},
		{Key: "e", Description: "export marked/shown"},
		{Key: "/", Description: "quick search"},
		{Key: "f", Description: "filter"},
		{Key: "w", Description: "wrap: " + wrap},
		{Key: "Esc", Description: "back"},
	}
}

// NewMessagesView constructs the messages view. The queue name is set later
// via app.OpenMessages before the view is shown.
func NewMessagesView(a ui.MessagesHost, messageFilter *dialog.MessageFilter, sendMessage *dialog.SendMessageOverlay, confirm *dialog.ConfirmDialog, movePicker *dialog.MovePicker, jmsTypePrompt *dialog.JMSTypePrompt, textPrompt *dialog.TextPrompt, onSelect func(queueName string, msg queue.Message)) *MessagesView {
	table := tview.NewTable()
	table.SetBorder(true).SetTitle(" Messages ")
	table.SetSelectable(true, false)
	table.SetFixed(1, 0)

	p := a.Config().Colors
	searchInput := tview.NewInputField()
	searchInput.SetLabel(" / search: ")
	ui.StyleFilterInput(searchInput, p)

	flex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(table, 0, 1, true).
		AddItem(searchInput, 1, 0, false)

	mv := &MessagesView{table: table, searchInput: searchInput, flex: flex, host: a, messageFilter: messageFilter, sendMessage: sendMessage, confirm: confirm, movePicker: movePicker}
	mv.purge = purgeFlow{host: a, backend: a.Backend, prompt: jmsTypePrompt, confirm: confirm}
	mv.moveAll = moveAllFlow{host: a, backend: a.Backend, prompt: jmsTypePrompt, picker: movePicker}
	mv.export = newExportFlow(a, textPrompt, confirm)
	mv.setHeader()

	searchInput.SetChangedFunc(func(text string) {
		mv.applyQuickSearch(text)
	})
	searchInput.SetDoneFunc(func(_ tcell.Key) {
		mv.applyQuickSearch(mv.searchInput.GetText())
		mv.host.SetFocus(mv.table)
	})
	searchInput.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyUp || event.Key() == tcell.KeyDown {
			mv.applyQuickSearch(mv.searchInput.GetText())
			mv.host.SetFocus(mv.table)
			mv.table.InputHandler()(event, func(tview.Primitive) {})
			return nil
		}
		return event
	})

	table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch {
		case event.Rune() == ' ':
			mv.toggleMark()
			return nil
		case event.Rune() == 'a':
			mv.markAll()
			return nil
		case event.Rune() == 'n':
			mv.clearMarks()
			return nil
		case event.Rune() == 'd':
			mv.deleteMarked()
			return nil
		case event.Rune() == 'm':
			mv.moveMarked()
			return nil
		case event.Rune() == 'r':
			mv.Load()
			return nil
		case event.Rune() == '/':
			ui.SetInputFieldText(mv.searchInput, mv.quickSearch)
			mv.host.SetFocus(mv.searchInput)
			return nil
		case event.Rune() == 'f':
			mv.messageFilter.Show()
			return nil
		case event.Rune() == 'w':
			mv.wrap = !mv.wrap
			mv.renderRows()
			lines := make([]string, 0, len(mv.Shortcuts()))
			for _, sc := range mv.Shortcuts() {
				lines = append(lines, fmt.Sprintf("[%s]<%s>[-] %s", a.Config().Colors.Accent, sc.Key, sc.Description))
			}
			a.SetContextHint(strings.Join(lines, "\n"))
			return nil
		case event.Rune() == 'e':
			set := mv.exportSet()
			if len(set.msgs) == 0 {
				mv.host.SetStatus("[yellow]No messages to export[-]")
				return nil
			}
			mv.export.start(mv.queueName, func(context.Context) (exportSet, error) { return set, nil }, mv.restoreShortcuts)
			return nil
		case event.Rune() == 'c':
			name := mv.queueName
			mv.sendMessage.Show(name, func() {
				a.SetFocus(mv.table)
				lines := make([]string, 0, len(mv.Shortcuts()))
				for _, sc := range mv.Shortcuts() {
					lines = append(lines, fmt.Sprintf("[%s]<%s>[-] %s", a.Config().Colors.Accent, sc.Key, sc.Description))
				}
				a.SetContextHint(strings.Join(lines, "\n"))
			})
			return nil
		case event.Rune() == 'p':
			mv.purge.start(mv.queueName, mv.query, mv.restoreShortcuts, mv.Load, mv.showError)
			return nil
		case event.Rune() == 'M':
			mv.moveAll.start(mv.queueName, mv.query, mv.restoreShortcuts, mv.Load, mv.showError)
			return nil
		case event.Rune() == 'j':
			return tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
		case event.Rune() == 'k':
			return tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone)
		case event.Key() == tcell.KeyEscape, event.Key() == tcell.KeyBackspace, event.Key() == tcell.KeyBackspace2:
			a.SwitchTo("queues")
			return nil
		}
		return event
	})

	table.SetSelectedFunc(func(row, _ int) {
		if row <= 0 || row >= len(mv.rowToIdx) {
			return
		}
		msgIdx := mv.rowToIdx[row]
		if msgIdx < 0 || msgIdx >= len(mv.msgs) {
			return
		}
		onSelect(mv.queueName, mv.msgs[msgIdx])
	})

	return mv
}

// messageColumns are the messages table's columns, in order — one entry
// per column index. Header and data cells share this so a column's
// weight is never set in two places that can drift apart (which is
// exactly what happened before: the header blanket-set every column to
// Expansion(1), and since tview.Table computes a column's effective
// expansion as the max across every row including the header, that
// silently overrode data cells' own (lower, or unset/0) values — most
// visibly the marker column, which grew on resize despite never
// wanting any extra width at all).
//
// idColumn/corrIDColumn additionally cap their cells' MaxWidth: a full
// message ID or correlation UUID is long but rarely what someone's
// actually trying to read, so — found live — they were consistently
// eating space PREVIEW needed far more. Expansion alone can't shrink a
// column below its content's natural width; MaxWidth does (tview clips
// with the same "…" indicator already used for narrow columns). TYPE's
// cap (40) is a safety bound rather than a real-world limit — JMS type
// strings are typically well under it — added only so
// messagesOtherColumnsWidth (below) has a known worst case to subtract;
// an uncapped column has no such bound, which is exactly what let
// PREVIEW's dynamic wrap width still exceed the real available space
// on messages with a long Type value (found live, CR 92 follow-up).
var messageColumns = []struct {
	label     string
	expansion int
	maxWidth  int // 0 = uncapped
}{
	{"", 0, 0},
	{"ID", 0, 20},
	{"TYPE", 1, 40},
	{"CORR.ID", 0, 20},
	{"TIMESTAMP", 1, 0},
	{"PREVIEW", 10, 0},
}

const previewColumn = 5 // index into messageColumns

// messagesOtherColumnsWidth estimates every non-PREVIEW column's
// rendered width — used by dynamicWrapWidth (wraptext.go) to derive how
// much space is actually left for PREVIEW at render time: each
// capped column's MaxWidth, plus TIMESTAMP's fixed
// "2006-01-02 15:04:05" content width (19 — never capped, since it's
// always exactly that long), plus a margin for inter-column spacing.
const messagesOtherColumnsWidth = 3 /* marker */ +
	20 /* ID */ +
	40 /* Type */ +
	20 /* Corr.ID */ +
	19 /* Timestamp */ +
	8 /* inter-column spacing */

func (mv *MessagesView) setHeader() {
	p := mv.host.Config().Colors
	bg := tcell.GetColor(p.Label)
	fg := tcell.GetColor(p.Background)

	for i, col := range messageColumns {
		mv.table.SetCell(0, i,
			tview.NewTableCell(col.label).
				SetTextColor(fg).
				SetBackgroundColor(bg).
				SetSelectable(false).
				SetExpansion(col.expansion).
				SetAlign(tview.AlignCenter))
	}
}

// defaultBrowseMaxCount caps how many messages a browse fetches when the
// user hasn't set an explicit Max Count via the filter form — mq-proxy
// requires list-messages' filter.maxCount to be set (spec
// 51-cr-mq-proxy-require-list-messages-maxcount), and even for the Jolokia
// backend (which has no request-time cap) this bounds what gets rendered.
const defaultBrowseMaxCount = 500

// withDefaultMaxCount returns f unchanged if it already has a positive
// MaxCount, otherwise a copy with MaxCount set to defaultBrowseMaxCount.
// mv.query itself is never mutated by this — see Load.
func withDefaultMaxCount(f queue.MessageFilter) queue.MessageFilter {
	if f.MaxCount <= 0 {
		f.MaxCount = defaultBrowseMaxCount
	}
	return f
}

// Load browses the queue in the background, with mv.query resolved
// against the current time — so a relative range ("last 1h") moves with
// every load and refresh. An unfiltered browse also
// fetches the queue's pending count, concurrently, so the title can say
// when the browser shows only part of the queue (browseNote). It runs as
// an abortable operation in the progress modal: Esc cancels the requests
// and leaves loadCancelledStatus in the table.
func (mv *MessagesView) Load() {
	queueName := mv.queueName
	filter := withDefaultMaxCount(mv.query.Resolve(time.Now()))
	mv.browseNote = "" // the previous load's; a different queue or filter makes it wrong
	mv.loadHasMore, mv.loadPending = false, -1
	mv.updateTitle()
	op := mv.host.StartOperation(fmt.Sprintf("Loading messages from %q", queueName), 0, ui.OpAbortable)
	go func() {
		ctx := op.Ctx()
		backend := mv.host.Backend()
		pending := int64(-1)
		var wg sync.WaitGroup
		if !narrowsMessages(filter) {
			wg.Go(func() {
				if n, ok := pendingCount(ctx, backend, queueName); ok {
					pending = n
				}
			})
		}
		msgs, hasMore, err := backend.BrowseMessages(ctx, queueName, filter)
		wg.Wait()
		mv.host.QueueUpdateDraw(func() {
			op.Finish()
			if op.Stopped() {
				mv.showCancelled()
				return
			}
			mv.applyLoad(queueName, filter, msgs, hasMore, pending, err)
		})
	}()
}

// showCancelled drops whatever the table held — it may be another queue's
// or filter's messages, which d/m must not act on — and leaves
// loadCancelledStatus in its place.
func (mv *MessagesView) showCancelled() {
	mv.repaint(nil)
	for mv.table.GetRowCount() > 1 {
		mv.table.RemoveRow(mv.table.GetRowCount() - 1)
	}
	mv.table.SetCell(1, 0,
		tview.NewTableCell(loadCancelledStatus).
			SetTextColor(tcell.GetColor(mv.host.Config().Colors.Accent)).
			SetSelectable(false).
			SetExpansion(3),
	)
}

// applyLoad applies a completed Load — split out from its goroutine so
// tests can call it directly. pending is the queue's pending count, or -1
// when it wasn't fetched (a filtered browse) or couldn't be read.
func (mv *MessagesView) applyLoad(queueName string, filter queue.MessageFilter, msgs []queue.Message, hasMore bool, pending int64, err error) {
	if err != nil {
		slog.Error("messages: failed to browse messages", "queue", queueName, "error", err)
		mv.showError(err)
		return
	}
	mv.browseNote = browseNote(narrowsMessages(filter), len(msgs), hasMore, pending)
	mv.loadHasMore, mv.loadPending = hasMore, pending
	mv.updateTitle()
	mv.repaint(msgs)
	if len(msgs) > 0 && msgs[0].ID == "" {
		mv.host.SetStatus("[yellow]Note: limited message info — individual move/delete unavailable[-]")
	}
}

// searchFields returns the fields quick search matches, each on its own
// so a search can't match across two of them: the JMS type, the
// correlation ID and the full body text (not the trimmed preview, and
// nothing for a message without a text body).
func searchFields(m queue.Message) []string {
	body, _ := m.Body()
	return []string{m.JMSType, m.CorrelationID, body}
}

// narrowsMessages reports whether f selects a subset of the queue (by JMS
// type, message ID or date) rather than just capping how many are shown —
// only an unfiltered browse is comparable with the queue's pending count.
func narrowsMessages(f queue.MessageFilter) bool {
	return f.JMSType != "" || f.MessageID != "" || !f.FromDate.IsZero() || !f.ToDate.IsZero()
}

// browseNote says, for the title, when a browse of n messages shows only
// part of what's on the queue — the broker stops browsing at its browse
// limit (400 by default), and mq-proxy reports that as hasMore (spec-wip
// bugfix-purge-completeness). Unfiltered with a known pending count, it
// compares the two, which works even when hasMore doesn't; otherwise it
// relies on hasMore. Empty when the browse looks complete.
func browseNote(filtered bool, n int, hasMore bool, pending int64) string {
	if !filtered && pending >= 0 {
		if int64(n) < pending {
			return fmt.Sprintf("showing %d of %d", n, pending)
		}
		return ""
	}
	if hasMore {
		return fmt.Sprintf("first %d browsed, more on queue", n)
	}
	return ""
}

// applyQuickSearch sets the active quick-search text and re-filters the
// currently-loaded messages against it, without re-fetching from the
// backend — unlike the server-side filter form, this is purely client-side
// and safe to call on every keystroke.
func (mv *MessagesView) applyQuickSearch(s string) {
	mv.quickSearch = s
	mv.updateTitle()
	mv.refilter()
}

// updateTitle sets the table's border title, reflecting the queue name plus
// whichever of the two filter mechanisms are active, and the last load's
// browseNote. Parens/brackets wrap active segments only — see queues.go's
// updateTitle for why "(text)" is used instead of "[text]" (square
// brackets are swallowed as color tags).
func (mv *MessagesView) updateTitle() {
	title := fmt.Sprintf(" Messages — %s ", mv.queueName)
	if desc := describeMessageQuery(mv.query); desc != "" {
		title = fmt.Sprintf(" Messages — %s (filter: %s) ", mv.queueName, desc)
	}
	if mv.browseNote != "" {
		title = strings.TrimRight(title, " ") + fmt.Sprintf(" (%s) ", mv.browseNote)
	}
	if mv.quickSearch != "" {
		title = strings.TrimRight(title, " ") + fmt.Sprintf(" [search: %s] ", mv.quickSearch)
	}
	mv.table.SetTitle(title)
}

// describeMessageQuery renders q as a short human-readable summary for the
// table title, e.g. "type=order-created last 1h max=100". The time range
// reads as its label (local time), a relative one prefixed "last"; the max
// is the one Load browses with, defaultBrowseMaxCount when q sets none.
func describeMessageQuery(q ui.MessageQuery) string {
	var parts []string
	if q.JMSType != "" {
		parts = append(parts, "type="+q.JMSType)
	}
	if q.Range.Mode != ui.TimeRangeAny {
		parts = append(parts, q.Range.QueryLabel())
	}
	maxCount := q.MaxCount
	if maxCount <= 0 {
		maxCount = defaultBrowseMaxCount
	}
	parts = append(parts, fmt.Sprintf("max=%d", maxCount))
	return strings.Join(parts, " ")
}

// repaint replaces the loaded set with msgs and shows it through the
// active quick search. The search index belongs to the previous set, so
// it is dropped here and rebuilt on the next search.
func (mv *MessagesView) repaint(msgs []queue.Message) {
	mv.allMsgs = msgs
	mv.searchKeys = nil
	mv.refilter()
}

// refilter redraws allMsgs through the active quick search. The search
// index (searchKeys) is built on the first search of a load, so a load
// that is never searched costs nothing extra and each keystroke after
// that is a plain substring check per message.
func (mv *MessagesView) refilter() {
	filtered := mv.allMsgs
	if mv.quickSearch != "" {
		if mv.searchKeys == nil {
			mv.searchKeys = make([][]string, len(mv.allMsgs))
			for i, m := range mv.allMsgs {
				fields := searchFields(m)
				for j, f := range fields {
					fields[j] = strings.ToLower(f)
				}
				mv.searchKeys[i] = fields
			}
		}
		lower := strings.ToLower(mv.quickSearch)
		filtered = make([]queue.Message, 0, len(mv.allMsgs))
		for i, m := range mv.allMsgs {
			if slices.ContainsFunc(mv.searchKeys[i], func(f string) bool { return strings.Contains(f, lower) }) {
				filtered = append(filtered, m)
			}
		}
	}

	// Sort descending by timestamp (newest first).
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Timestamp.After(filtered[j].Timestamp)
	})
	mv.msgs = filtered
	mv.marked = map[string]bool{} // a reload may reorder/drop messages; marks don't survive it

	mv.renderRows()

	if mv.table.GetRowCount() > 1 {
		mv.table.Select(1, 0)
		// Select alone isn't enough — see queues.go's repaint for why
		// SetOffset is also needed (tview.Table's "track end" auto-scroll
		// latches on during the table's first, still-empty draw).
		mv.table.SetOffset(0, 0)
	}
}

// renderRows rebuilds the table body from mv.msgs, wrap-aware, without
// touching mv.allMsgs/mv.quickSearch/mv.marked or the active filter —
// unlike repaint (which also re-fetches/re-filters/re-sorts and resets
// marks on every call), this only redraws. Used both by repaint, after
// it's done its own data processing, and directly by the wrap toggle,
// which has no reason to touch any of that — toggling wrap is purely
// cosmetic and shouldn't silently drop the user's marks.
//
// Preserves the currently-selected message across the rebuild (by
// index, not identity — mv.msgs's order/set doesn't change from a call
// to this function alone), since row numbers shift once wrapping
// changes how many rows an item spans.
func (mv *MessagesView) renderRows() {
	selectedIdx := -1
	if row, _ := mv.table.GetSelection(); row > 0 && row < len(mv.rowToIdx) {
		selectedIdx = mv.rowToIdx[row]
	}

	for mv.table.GetRowCount() > 1 {
		mv.table.RemoveRow(mv.table.GetRowCount() - 1)
	}

	p := mv.host.Config().Colors
	idColor := tcell.GetColor(p.Value)
	tsColor := tcell.GetColor(p.Label)
	textColor := tcell.GetColor(p.Text)

	mv.rowToIdx = make([]int, 1, len(mv.msgs)+1) // index 0 unused (header)
	mv.idxToRow = make([]int, len(mv.msgs))

	var wrapWidth int
	if mv.wrap {
		wrapWidth = dynamicWrapWidth(mv.table, messagesOtherColumnsWidth)
	}

	row := 1
	for i, m := range mv.msgs {
		mv.idxToRow[i] = row
		mv.rowToIdx = append(mv.rowToIdx, i)

		lines := []string{m.Preview}
		if mv.wrap {
			lines = wrapMultilineText(m.Preview, wrapWidth, maxWrapLines)
		}

		mv.table.SetCell(row, 0, mv.markerCell(mv.marked[m.ID]))
		mv.table.SetCell(row, 1, tview.NewTableCell(m.ID).SetTextColor(idColor).
			SetExpansion(messageColumns[1].expansion).SetMaxWidth(messageColumns[1].maxWidth))
		mv.table.SetCell(row, 2, tview.NewTableCell(m.JMSType).SetTextColor(tsColor).
			SetExpansion(messageColumns[2].expansion).SetMaxWidth(messageColumns[2].maxWidth))
		mv.table.SetCell(row, 3, tview.NewTableCell(m.CorrelationID).SetTextColor(idColor).
			SetExpansion(messageColumns[3].expansion).SetMaxWidth(messageColumns[3].maxWidth))
		mv.table.SetCell(row, 4, tview.NewTableCell(m.Timestamp.Local().Format("2006-01-02 15:04:05")).SetTextColor(tsColor).
			SetExpansion(messageColumns[4].expansion))
		mv.table.SetCell(row, previewColumn, tview.NewTableCell(lines[0]).SetTextColor(textColor).
			SetExpansion(messageColumns[previewColumn].expansion))
		row++

		for _, extra := range lines[1:] {
			mv.rowToIdx = append(mv.rowToIdx, i)
			setContinuationRow(mv.table, row, len(messageColumns), previewColumn, extra, textColor, messageColumns[previewColumn].expansion)
			row++
		}
	}

	if selectedIdx >= 0 && selectedIdx < len(mv.idxToRow) {
		mv.table.Select(mv.idxToRow[selectedIdx], 0)
	}
}

// markerCell builds the checkbox cell shown in the marker column. Plain "[x]"
// text doesn't work here: tview.Table always interprets "[...]" in cell text
// as a color/region tag, so it gets silently swallowed instead of displayed.
func (mv *MessagesView) markerCell(marked bool) *tview.TableCell {
	p := mv.host.Config().Colors
	text, color := " ", tcell.GetColor(p.Text)
	if marked {
		text, color = "✓", tcell.GetColor(p.Accent)
	}
	return tview.NewTableCell(text).SetTextColor(color).SetAlign(tview.AlignCenter)
}

// refreshMarkerColumn redraws column 0 to reflect the current marked set,
// without re-fetching, resorting, or rebuilding wrapped rows — mv.idxToRow
// (not i+1) since an earlier message may have wrapped into more than one
// row, shifting every row after it.
func (mv *MessagesView) refreshMarkerColumn() {
	for i, m := range mv.msgs {
		mv.table.SetCell(mv.idxToRow[i], 0, mv.markerCell(mv.marked[m.ID]))
	}
}

// markedIDs returns the IDs of currently marked messages, in the table's
// current display order.
// exportSet is what 'e' exports: the marked messages if any are marked —
// exactly those, never "incomplete" — otherwise every message shown (the
// server-side filter and quick search applied). The latter says when the
// last load itself was incomplete, so "of <pending>" reaches the result
// line (spec-wip fe-message-export).
func (mv *MessagesView) exportSet() exportSet {
	if len(mv.marked) > 0 {
		var msgs []queue.Message
		for _, m := range mv.msgs {
			if mv.marked[m.ID] {
				msgs = append(msgs, m)
			}
		}
		return exportSet{msgs: msgs}
	}
	set := exportSet{msgs: append([]queue.Message(nil), mv.msgs...), hasMore: mv.loadHasMore, why: "only what the list shows"}
	if mv.loadPending > int64(len(mv.allMsgs)) {
		set.total = mv.loadPending
	}
	return set
}

func (mv *MessagesView) markedIDs() []string {
	ids := make([]string, 0, len(mv.marked))
	for _, m := range mv.msgs {
		if mv.marked[m.ID] {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// targetIDs returns the marked message IDs, or — if nothing is marked — the
// single message under the cursor (if it has an ID), so 'd'/'m' also work as
// a single-item shortcut without requiring an explicit mark first.
func (mv *MessagesView) targetIDs() []string {
	if ids := mv.markedIDs(); len(ids) > 0 {
		return ids
	}
	row, _ := mv.table.GetSelection()
	if row <= 0 || row >= len(mv.rowToIdx) {
		return nil
	}
	idx := mv.rowToIdx[row]
	if idx < 0 || idx >= len(mv.msgs) || mv.msgs[idx].ID == "" {
		return nil
	}
	return []string{mv.msgs[idx].ID}
}

// toggleMark flips the mark on the row under the cursor and advances the
// cursor, so repeated space presses mark a run of messages quickly. Messages
// without an ID (limited-info mode) can't be marked, matching the existing
// restriction on individual move/delete.
func (mv *MessagesView) toggleMark() {
	row, _ := mv.table.GetSelection()
	if row <= 0 || row >= len(mv.rowToIdx) {
		return
	}
	idx := mv.rowToIdx[row]
	if idx < 0 || idx >= len(mv.msgs) {
		return
	}
	m := mv.msgs[idx]
	if m.ID == "" {
		mv.host.SetStatus("[yellow]Cannot mark: message ID unavailable[-]")
		return
	}
	if mv.marked == nil {
		mv.marked = map[string]bool{}
	}
	if mv.marked[m.ID] {
		delete(mv.marked, m.ID)
	} else {
		mv.marked[m.ID] = true
	}
	mv.refreshMarkerColumn()
	// Forward a synthetic KeyDown through the table's own InputHandler
	// rather than a raw Select(row+1, 0) — tview.Table's built-in down()
	// already skips non-selectable rows (see wraptext.go), so this
	// correctly lands on the next message's primary row even when the
	// current one wrapped into more than one row, with no extra code.
	mv.table.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
}

// markAll marks every message that has an ID.
func (mv *MessagesView) markAll() {
	if mv.marked == nil {
		mv.marked = map[string]bool{}
	}
	skipped := 0
	for _, m := range mv.msgs {
		if m.ID == "" {
			skipped++
			continue
		}
		mv.marked[m.ID] = true
	}
	mv.refreshMarkerColumn()
	if skipped > 0 {
		mv.host.SetStatus(fmt.Sprintf("Marked %d message(s); %d skipped (no ID)", len(mv.marked), skipped))
	} else {
		mv.host.SetStatus(fmt.Sprintf("Marked %d message(s)", len(mv.marked)))
	}
}

// clearMarks deselects every marked message.
func (mv *MessagesView) clearMarks() {
	if len(mv.marked) == 0 {
		return
	}
	mv.marked = map[string]bool{}
	mv.refreshMarkerColumn()
	mv.host.SetStatus("Cleared marks")
}

// deleteMarked confirms and deletes every marked message, or — if nothing is
// marked — the single message under the cursor. Each deletion is
// independent, so one failure doesn't stop the rest; the status bar reports
// how many of the batch actually succeeded. It runs as a stoppable
// operation in the progress modal, counted for marked messages ("3 of 10",
// one request each); Esc stops it before the next message.
func (mv *MessagesView) deleteMarked() {
	ids := mv.targetIDs()
	if len(ids) == 0 {
		mv.host.SetStatus("[yellow]No message marked or selected[-]")
		return
	}
	a := mv.host
	queueName := mv.queueName
	marked := len(mv.markedIDs()) > 0
	question := fmt.Sprintf("Delete message from %q?", queueName)
	title, total := fmt.Sprintf("Deleting message from %q", queueName), 0
	if marked {
		question = fmt.Sprintf("Delete %d marked message(s) from %q?", len(ids), queueName)
		title, total = fmt.Sprintf("Deleting %d message(s) from %q", len(ids), queueName), len(ids)
	}
	mv.confirm.Show(question, func() {
		op := a.StartOperation(title, total, ui.OpStoppable)
		go func() {
			done, failed := runEach(op, ids, func(id string) error {
				err := a.Backend().RemoveMessage(op.Ctx(), queueName, id)
				if err != nil {
					slog.Error("messages: bulk delete failed", "queue", queueName, "id", id, "error", err)
				}
				return err
			})
			a.QueueUpdateDraw(func() {
				op.Finish()
				a.SetStatus(bulkStatus("Deleted", "", done, failed, len(ids)))
				mv.Load()
			})
		}()
	})
}

// runEach calls do for each id, one after another, reporting progress to
// op after each and stopping before the next once the user pressed Esc.
// It returns how many were attempted and how many of those failed.
func runEach(op ui.Operation, ids []string, do func(id string) error) (done, failed int) {
	for _, id := range ids {
		if op.Stopped() {
			break
		}
		if do(id) != nil {
			failed++
		}
		done++
		op.Step(done, failed)
	}
	return done, failed
}

// bulkStatus is the status line after a bulk delete/move: verb ("Deleted",
// "Moved") of done attempts, failed of which failed, out of total, and
// target (" to \"queue\"" for a move, else empty). Fewer attempts than
// total means the user stopped it.
func bulkStatus(verb, target string, done, failed, total int) string {
	succeeded := done - failed
	switch {
	case done < total && failed > 0:
		return fmt.Sprintf("[red]%s %d of %d message(s)%s; %d failed; cancelled[-]", verb, succeeded, total, target, failed)
	case done < total:
		return fmt.Sprintf("[yellow]%s %d of %d message(s)%s; cancelled[-]", verb, succeeded, total, target)
	case failed > 0:
		return fmt.Sprintf("[red]%s %d/%d message(s)%s; %d failed[-]", verb, succeeded, total, target, failed)
	case total == 1:
		return fmt.Sprintf("%s message%s", verb, target)
	default:
		return fmt.Sprintf("%s %d message(s)%s", verb, total, target)
	}
}

// moveMarked opens the move picker once and, on target selection, moves
// every marked message there, or — if nothing is marked — the single
// message under the cursor. As with deleteMarked, one failure doesn't stop
// the rest, and it runs in the progress modal, stoppable with Esc.
func (mv *MessagesView) moveMarked() {
	ids := mv.targetIDs()
	if len(ids) == 0 {
		mv.host.SetStatus("[yellow]No message marked or selected[-]")
		return
	}
	a := mv.host
	srcQueue := mv.queueName
	restore := func() {
		a.SetFocus(mv.table)
		lines := make([]string, 0, len(mv.Shortcuts()))
		for _, sc := range mv.Shortcuts() {
			lines = append(lines, fmt.Sprintf("[%s]<%s>[-] %s", a.Config().Colors.Accent, sc.Key, sc.Description))
		}
		a.SetContextHint(strings.Join(lines, "\n"))
	}
	marked := len(mv.markedIDs()) > 0
	mv.movePicker.Show(srcQueue, func(target string) {
		mv.runBulkMove(srcQueue, target, ids, marked, restore)
	}, restore)
}

// runBulkMove moves ids from srcQueue to target, one request each, as a
// stoppable operation in the progress modal — counted when the ids are
// marked messages — then reports, runs restore and reloads. It blocks on
// the backend, so it must run off the UI goroutine (the move picker calls
// onSelect in a goroutine of its own).
func (mv *MessagesView) runBulkMove(srcQueue, target string, ids []string, marked bool, restore func()) {
	a := mv.host
	title, total := fmt.Sprintf("Moving message from %q to %q", srcQueue, target), 0
	if marked {
		title, total = fmt.Sprintf("Moving %d message(s) from %q to %q", len(ids), srcQueue, target), len(ids)
	}
	op := a.StartOperation(title, total, ui.OpStoppable)
	done, failed := runEach(op, ids, func(id string) error {
		err := a.Backend().MoveMessage(op.Ctx(), srcQueue, id, target)
		if err != nil {
			slog.Error("messages: bulk move failed", "src", srcQueue, "dst", target, "id", id, "error", err)
		}
		return err
	})
	a.QueueUpdateDraw(func() {
		op.Finish()
		a.SetStatus(bulkStatus("Moved", fmt.Sprintf(" to %q", target), done, failed, len(ids)))
		restore()
		mv.Load()
	})
}

func (mv *MessagesView) showError(err error) {
	for mv.table.GetRowCount() > 1 {
		mv.table.RemoveRow(mv.table.GetRowCount() - 1)
	}
	mv.table.SetCell(1, 0,
		tview.NewTableCell(fmt.Sprintf("Error: %v", err)).
			SetTextColor(tcell.ColorRed).
			SetExpansion(3),
	)
}
