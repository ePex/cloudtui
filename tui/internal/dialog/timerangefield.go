package dialog

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/ePex/cloudtui/tui/internal/ui"
)

// timeRangeField is the read-only "Time range" form row shared by the
// message filter and the purge/move-all prompt: it shows the selected
// ui.TimeRange and opens the shared TimeRangeModal (with "any time"
// offered) on Enter. Typing does nothing; Tab/Backtab still move through
// the form. The modal hands focus back via onReturn, since by default it
// would focus app.pages instead of the form it was opened from.
type timeRangeField struct {
	field    *tview.InputField
	modal    *TimeRangeModal
	tr       ui.TimeRange
	onReturn func()
}

// newTimeRangeField builds the row, initially "any time". onReturn
// refocuses the parent form when the modal closes.
func newTimeRangeField(modal *TimeRangeModal, onReturn func()) *timeRangeField {
	rf := &timeRangeField{modal: modal, onReturn: onReturn}
	rf.field = tview.NewInputField().SetLabel("Time range (Enter)").SetFieldWidth(40)
	// Enter is handled here, not in a done func: tview.Form moves focus to
	// the next item right after an item's done func, which would steal
	// focus from the modal just opened (tui/CLAUDE.md).
	rf.field.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEnter:
			rf.open()
			return nil
		case tcell.KeyTab, tcell.KeyBacktab, tcell.KeyEscape:
			return event
		}
		return nil
	})
	rf.set(ui.TimeRange{})
	return rf
}

// set selects tr and shows it in the row.
func (rf *timeRangeField) set(tr ui.TimeRange) {
	rf.tr = tr
	ui.SetInputFieldText(rf.field, tr.QueryLabel())
}

// open shows the time range modal prefilled with the current selection;
// applying it updates the row only — the parent form's own Apply/Continue
// is what uses it.
func (rf *timeRangeField) open() {
	rf.modal.Show(rf.tr, true, rf.set, rf.onReturn)
}
