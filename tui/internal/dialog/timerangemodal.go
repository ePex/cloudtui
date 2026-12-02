package dialog

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/ePex/cloudtui/tui/internal/config"
	"github.com/ePex/cloudtui/tui/internal/ui"
)

// TimeRangeModal is the shared Relative/Absolute time range overlay
// (spec/53), used by both logSearchView and datadogLogsView. Unlike most
// other overlays it has no view-specific state of its own — the caller
// supplies current/onApply each time Show is called. Named TimeRangeModal,
// not TimeRange, to avoid shadowing ui.TimeRange, the value type it edits.
type TimeRangeModal struct {
	host         ui.Host
	flex         *tview.Flex
	tabs         *tview.TextView
	pages        *tview.Pages
	relativeList *tview.List
	absoluteForm *tview.Form
	visible      bool
	activeTab    ui.TimeRangeMode
	allowAny     bool
	onApply      func(ui.TimeRange)
	onClose      func()
}

// NewTimeRangeModal builds the time range overlay's widgets.
func NewTimeRangeModal(host ui.Host) *TimeRangeModal {
	tm := &TimeRangeModal{host: host}
	tm.tabs = tview.NewTextView().SetDynamicColors(true)
	tm.relativeList = tview.NewList().ShowSecondaryText(false)
	tm.relativeList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case 'j':
			return tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
		case 'k':
			return tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone)
		}
		return event
	})

	tm.absoluteForm = tview.NewForm()
	tm.absoluteForm.
		AddInputField("From (YYYY-MM-DD HH:MM or RFC3339)", "", 30, nil, nil).
		AddInputField("Until (YYYY-MM-DD HH:MM or RFC3339)", "", 30, nil, nil).
		AddButton("Apply", func() { tm.applyAbsolute() }).
		AddButton("Cancel", func() { tm.close() })

	tm.pages = tview.NewPages().
		AddPage("relative", tm.relativeList, true, true).
		AddPage("absolute", tm.absoluteForm, true, false)

	tm.flex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tm.tabs, 1, 0, false).
		AddItem(tm.pages, 0, 1, true)
	tm.flex.SetBorder(true).SetTitle(" Time Range ")
	// Set on the Flex itself (fires before descending to whichever child —
	// the relative list or the absolute form/its fields — currently has
	// focus), not on the individual tabs: 'R'/'A' must switch tabs
	// regardless of which one is focused. Uppercase specifically to avoid
	// colliding with typed text in the Absolute tab's date fields (same
	// reasoning as 'S'/'E' in datadoglogs.go); Left/Right were ruled out
	// because tview.InputField already consumes those for in-field cursor
	// movement while a date field has focus.
	tm.flex.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch {
		case event.Key() == tcell.KeyEscape:
			tm.close()
			return nil
		case event.Rune() == 'R':
			tm.switchTab(ui.TimeRangeRelative)
			return nil
		case event.Rune() == 'A':
			tm.switchTab(ui.TimeRangeAbsolute)
			return nil
		}
		return event
	})
	return tm
}

// Show opens the shared Relative/Absolute time range overlay, prefilled
// from the calling view's current ui.TimeRange (spec/53), and stores
// onApply to be called with the user's selection once they apply (a
// relative preset click, or the Absolute tab's Apply button).
//
// allowAny is for callers where a time range is optional (the message
// filter, purge/move-all): the Relative list then starts with an "any
// time" entry (ui.TimeRangeAny), and the Absolute tab refuses two blank
// fields — a blank one alone is an open-ended window. onClose runs
// whenever the modal closes (apply or cancel), before onApply, to return
// focus to the caller; nil focuses app.pages, which is right for a view
// (the Logs views) but not for a form the modal was opened from.
func (tm *TimeRangeModal) Show(current ui.TimeRange, allowAny bool, onApply func(ui.TimeRange), onClose func()) {
	tm.allowAny = allowAny
	tm.onApply = onApply
	tm.onClose = onClose
	tm.fillRelativeList()

	// Prefill both tabs unconditionally (mirrors MessageFilter.Show
	// filling all fields from mv.filter every time): current.PresetIdx/
	// From/To are zero-valued for whichever mode isn't active, which
	// harmlessly clears the other tab's stale state from a previous
	// view/session instead of leaving it stuck on whatever was there last.
	if current.Mode == ui.TimeRangeAny {
		tm.relativeList.SetCurrentItem(0)
	} else {
		tm.relativeList.SetCurrentItem(current.PresetIdx + tm.presetOffset())
	}
	ui.SetInputFieldText(tm.absoluteForm.GetFormItem(0).(*tview.InputField), ui.FormatFilterBound(current.From, ui.BoundStart))
	ui.SetInputFieldText(tm.absoluteForm.GetFormItem(1).(*tview.InputField), ui.FormatFilterBound(current.To, ui.BoundEnd))

	tm.host.ShowPage("time-range")
	tm.visible = true
	// "Any time" has no tab of its own; it's picked on the Relative one.
	tab := current.Mode
	if tab == ui.TimeRangeAny {
		tab = ui.TimeRangeRelative
	}
	tm.switchTab(tab)
}

// fillRelativeList (re)builds the Relative tab's entries for the current
// Show: an "any time" entry first when allowAny, then the presets.
func (tm *TimeRangeModal) fillRelativeList() {
	tm.relativeList.Clear()
	if tm.allowAny {
		tm.relativeList.AddItem(ui.TimeRange{}.Label(), "", 0, tm.applyAny)
	}
	for i, p := range ui.TimeRangePresets {
		idx := i
		tm.relativeList.AddItem(p.Label, "", 0, func() {
			tm.applyRelative(idx)
		})
	}
}

// presetOffset is the Relative list index of the first preset: 1 behind
// the "any time" entry, else 0.
func (tm *TimeRangeModal) presetOffset() int {
	if tm.allowAny {
		return 1
	}
	return 0
}

// close hides the overlay without applying anything and runs onClose.
// Without one, focus goes to app.pages rather than a specific view's
// table (mirrors themePicker's close, not messageFilter's) — this modal
// is shared across views, so it has no single "the table" to return to;
// app.pages resolves to whichever view is currently the front page.
func (tm *TimeRangeModal) close() {
	tm.host.HidePage("time-range")
	tm.visible = false
	if tm.onClose != nil {
		tm.onClose()
		return
	}
	tm.host.FocusMain()
}

// ApplyPalette recolors the time range overlay for a live theme switch.
func (tm *TimeRangeModal) ApplyPalette(p config.Palette) {
	bg := tcell.GetColor(p.Background)
	tm.flex.SetBackgroundColor(bg)
	tm.flex.SetBorderColor(tcell.GetColor(p.Border))
	tm.flex.SetTitleColor(tcell.GetColor(p.Border))
	tm.tabs.SetBackgroundColor(bg)
	// renderTabs color-tags the two tab labels, but the spaces around them
	// use the text view's own base color, copied at construction.
	tm.tabs.SetTextColor(tcell.GetColor(p.Text))
	tm.renderTabs()
	tm.pages.SetBackgroundColor(bg)
	ui.StyleList(tm.relativeList, p)
	tm.relativeList.SetBackgroundColor(bg)
	tm.absoluteForm.SetBackgroundColor(bg)
	tm.absoluteForm.SetBorderColor(tcell.GetColor(p.Border))
	tm.absoluteForm.SetTitleColor(tcell.GetColor(p.Border))
	ui.StyleForm(tm.absoluteForm, p)
}

var _ ui.Themeable = (*TimeRangeModal)(nil)

// Primitive returns TimeRangeModal's root widget, for sizing/embedding.
func (tm *TimeRangeModal) Primitive() tview.Primitive { return tm.flex }

// Visible reports whether TimeRangeModal is currently shown.
func (tm *TimeRangeModal) Visible() bool { return tm.visible }

// switchTab activates mode's tab: re-renders the tab indicator, switches
// pages, and focuses the tab's primitive (the relative list or the
// absolute form). Called both on open and by the 'R'/'A' shortcuts while
// the modal is visible.
func (tm *TimeRangeModal) switchTab(mode ui.TimeRangeMode) {
	tm.activeTab = mode
	tm.renderTabs()
	switch mode {
	case ui.TimeRangeRelative:
		tm.pages.SwitchToPage("relative")
		tm.host.SetFocus(tm.relativeList)
	case ui.TimeRangeAbsolute:
		tm.pages.SwitchToPage("absolute")
		// tview.Form remembers its internal focus index across SetFocus
		// calls (caught live via verify-live, spec/53) — without resetting
		// it to 0 (the From field) here, reopening the modal after a
		// previous Absolute-tab session that ended on the Apply/Cancel
		// button would silently leave keystrokes going nowhere useful.
		tm.absoluteForm.SetFocus(0)
		tm.host.SetFocus(tm.absoluteForm)
	}
}

// renderTabs redraws the tab indicator, bolding the active tab's label in
// the theme's accent color — a real "[color]...[-]" tag, not literal
// brackets (those are swallowed by tview's tag parser, same gotcha
// documented on queues.go's updateTitle).
func (tm *TimeRangeModal) renderTabs() {
	colors := tm.host.Config().Colors
	accent := colors.Accent
	text := colors.Text
	relative, absolute := "Relative (R)", "Absolute (A)"
	if tm.activeTab == ui.TimeRangeRelative {
		relative = fmt.Sprintf("[%s::b]%s[-:-:-]", accent, relative)
		absolute = fmt.Sprintf("[%s]%s[-]", text, absolute)
	} else {
		relative = fmt.Sprintf("[%s]%s[-]", text, relative)
		absolute = fmt.Sprintf("[%s::b]%s[-:-:-]", accent, absolute)
	}
	tm.tabs.SetText(fmt.Sprintf("  %s    %s  ", relative, absolute))
}

// applyAny closes the modal and hands "any time" (no time filter) to
// onApply — the Relative list's first entry when allowAny.
func (tm *TimeRangeModal) applyAny() {
	tm.close()
	tm.onApply(ui.TimeRange{Mode: ui.TimeRangeAny})
}

// applyRelative builds a relative ui.TimeRange for presetIdx, closes the
// modal, and hands it to onApply — wired as each relativeList item's
// selected-func, so selecting a preset applies immediately (no separate
// Apply step, unlike the Absolute tab).
func (tm *TimeRangeModal) applyRelative(presetIdx int) {
	tr := ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: presetIdx}
	tm.close()
	tm.onApply(tr)
}

// applyAbsolute parses the Absolute tab's From/Until fields via the
// shared ui.ParseFilterDate (RFC3339, local "YYYY-MM-DD HH:MM", or a bare
// "YYYY-MM-DD" covering that whole local day). On a parse error, the status bar
// reports it and the modal stays open for correction — same pattern as
// messageFilter.apply.
func (tm *TimeRangeModal) applyAbsolute() {
	from := tm.absoluteForm.GetFormItem(0).(*tview.InputField).GetText()
	until := tm.absoluteForm.GetFormItem(1).(*tview.InputField).GetText()

	fromT, err := ui.ParseFilterDate("from", from, ui.BoundStart)
	if err != nil {
		tm.host.SetStatus(fmt.Sprintf("[red]%s[-]", err))
		return
	}
	untilT, err := ui.ParseFilterDate("until", until, ui.BoundEnd)
	if err != nil {
		tm.host.SetStatus(fmt.Sprintf("[red]%s[-]", err))
		return
	}
	if tm.allowAny && fromT.IsZero() && untilT.IsZero() {
		tm.host.SetStatus(`[red]Enter a From or Until date, or pick "any time" on the Relative tab[-]`)
		return
	}

	tr := ui.TimeRange{Mode: ui.TimeRangeAbsolute, From: fromT, To: untilT}
	tm.close()
	tm.onApply(tr)
}
