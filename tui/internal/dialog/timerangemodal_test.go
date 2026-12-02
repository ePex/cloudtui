package dialog

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/ePex/cloudtui/tui/internal/ui"
)

func newTestTimeRangeModal(t *testing.T) (*TimeRangeModal, *testHost) {
	t.Helper()
	host := newTestHost()
	return NewTimeRangeModal(host), host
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

func TestShowTimeRangeModalRelativePrefill(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	current := ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 3}

	tm.Show(current, false, func(ui.TimeRange) {}, nil)

	if !tm.visible {
		t.Fatal("TimeRangeModal.Show() did not open the overlay")
	}
	if tm.activeTab != ui.TimeRangeRelative {
		t.Errorf("TimeRangeModal.activeTab = %v, want timeRangeRelative", tm.activeTab)
	}
	if got := tm.relativeList.GetCurrentItem(); got != 3 {
		t.Errorf("relative list current item = %d, want 3", got)
	}
}

// TestShowTimeRangeModalAnyOpensRelative: "any time" has no tab of its
// own, so the modal opens on the Relative one rather than on neither.
func TestShowTimeRangeModalAnyOpensRelative(t *testing.T) {
	tm, host := newTestTimeRangeModal(t)

	tm.Show(ui.TimeRange{}, false, func(ui.TimeRange) {}, nil)

	if tm.activeTab != ui.TimeRangeRelative {
		t.Errorf("TimeRangeModal.activeTab = %v, want TimeRangeRelative", tm.activeTab)
	}
	if host.focused != tm.relativeList {
		t.Errorf("focus = %v, want the relative list", host.focused)
	}
}

func TestShowTimeRangeModalAbsolutePrefill(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	// Non-midnight times so the assertions also prove the time of day
	// survives the round trip, not just the date (spec/53 revision — the
	// Absolute tab must support setting a time, not only a date).
	// Constructed in time.Local (not UTC): ui.FormatFilterBound
	// renders via .Local(), so this is what makes the expected wall-clock
	// strings below correct regardless of the machine's timezone.
	from := time.Date(2026, 8, 1, 9, 30, 0, 0, time.Local)
	to := time.Date(2026, 8, 2, 17, 45, 0, 0, time.Local)
	current := ui.TimeRange{Mode: ui.TimeRangeAbsolute, From: from, To: to}

	tm.Show(current, false, func(ui.TimeRange) {}, nil)

	if tm.activeTab != ui.TimeRangeAbsolute {
		t.Errorf("TimeRangeModal.activeTab = %v, want timeRangeAbsolute", tm.activeTab)
	}
	fromText := tm.absoluteForm.GetFormItem(0).(*tview.InputField).GetText()
	untilText := tm.absoluteForm.GetFormItem(1).(*tview.InputField).GetText()
	if fromText != "2026-08-01 09:30" {
		t.Errorf("From field = %q, want %q", fromText, "2026-08-01 09:30")
	}
	if untilText != "2026-08-02 17:45" {
		t.Errorf("Until field = %q, want %q", untilText, "2026-08-02 17:45")
	}
}

func TestCloseTimeRangeModal(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)

	tm.close()

	if tm.visible {
		t.Error("TimeRangeModal.close() left visible true")
	}
}

func TestTimeRangeModalEscapeCloses(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)

	capture := tm.flex.GetInputCapture()
	if capture == nil {
		t.Fatal("TimeRangeModal.flex has no input capture set")
	}
	if got := capture(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); got != nil {
		t.Errorf("Esc capture returned %v, want nil (event consumed)", got)
	}
	if tm.visible {
		t.Error("Esc did not close the time range modal")
	}
}

func TestTimeRangeModalEscapeDoesNotApply(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	applied := false
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 1}, false, func(ui.TimeRange) {
		applied = true
	}, nil)

	tm.flex.GetInputCapture()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))

	if applied {
		t.Error("Esc must not call onApply")
	}
}

func TestTimeRangeModalTabSwitching(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)
	capture := tm.flex.GetInputCapture()

	if got := capture(tcell.NewEventKey(tcell.KeyRune, 'A', tcell.ModNone)); got != nil {
		t.Errorf("'A' capture returned %v, want nil (event consumed)", got)
	}
	if tm.activeTab != ui.TimeRangeAbsolute {
		t.Errorf("TimeRangeModal.activeTab = %v, want timeRangeAbsolute after 'A'", tm.activeTab)
	}

	if got := capture(tcell.NewEventKey(tcell.KeyRune, 'R', tcell.ModNone)); got != nil {
		t.Errorf("'R' capture returned %v, want nil (event consumed)", got)
	}
	if tm.activeTab != ui.TimeRangeRelative {
		t.Errorf("TimeRangeModal.activeTab = %v, want timeRangeRelative after 'R'", tm.activeTab)
	}
}

// TestSwitchTimeRangeTabResetsAbsoluteFormFocus guards a bug caught live
// (verify-live, spec/53): tview.Form remembers its last-focused item
// across Application.SetFocus calls, so reopening the modal after a
// previous Absolute-tab session that ended on Apply/Cancel would leave
// keystrokes going to the button instead of the From field, unless
// timeRangeModal.switchTab explicitly resets the form's internal focus to 0.
func TestSwitchTimeRangeTabResetsAbsoluteFormFocus(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(ui.TimeRange) {}, nil)
	tm.absoluteForm.SetFocus(2) // simulate a prior session ending on the Apply button

	tm.switchTab(ui.TimeRangeAbsolute)

	item, button := tm.absoluteForm.GetFocusedItemIndex()
	if item != 0 || button != -1 {
		t.Errorf("form focus = (item=%d, button=%d), want (item=0, button=-1) — the From field", item, button)
	}
}

func TestTimeRangeModalOtherKeysPassThrough(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)

	capture := tm.flex.GetInputCapture()
	event := tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone)
	if got := capture(event); got != event {
		t.Errorf("capture() altered/swallowed a non-Esc/R/A key: got %v, want it passed through unchanged", got)
	}
}

func TestApplyTimeRangeRelative(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	var got ui.TimeRange
	applied := false
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(tr ui.TimeRange) {
		applied = true
		got = tr
	}, nil)

	tm.applyRelative(2)

	if !applied {
		t.Fatal("TimeRangeModal.applyRelative() did not call onApply")
	}
	if got.Mode != ui.TimeRangeRelative || got.PresetIdx != 2 {
		t.Errorf("onApply got %+v, want mode=relative presetIdx=2", got)
	}
	if tm.visible {
		t.Error("TimeRangeModal.applyRelative() did not close the modal")
	}
}

func TestApplyTimeRangeAbsoluteValid(t *testing.T) {
	useTestZone(t)
	tm, _ := newTestTimeRangeModal(t)
	var got ui.TimeRange
	applied := false
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(tr ui.TimeRange) {
		applied = true
		got = tr
	}, nil)
	tm.absoluteForm.GetFormItem(0).(*tview.InputField).SetText("2026-08-01")
	tm.absoluteForm.GetFormItem(1).(*tview.InputField).SetText("2026-08-02")

	tm.applyAbsolute()

	if !applied {
		t.Fatal("TimeRangeModal.applyAbsolute() did not call onApply")
	}
	// Bare dates are whole local days: From at the start of the 1st,
	// Until at the end of the 2nd.
	wantFrom := time.Date(2026, 8, 1, 0, 0, 0, 0, testZone)
	wantTo := time.Date(2026, 8, 2, 23, 59, 59, 999_000_000, testZone)
	if got.Mode != ui.TimeRangeAbsolute || !got.From.Equal(wantFrom) || !got.To.Equal(wantTo) {
		t.Errorf("onApply got %+v, want mode=absolute from=%v to=%v", got, wantFrom, wantTo)
	}
	if tm.visible {
		t.Error("TimeRangeModal.applyAbsolute() did not close the modal")
	}
}

// TestTimeRangeModalBareDatesRoundTrip: a whole-day range applied from
// bare dates prefills as the same bare dates, so re-applying it unedited
// keeps the window instead of shifting it to a time of day.
func TestTimeRangeModalBareDatesRoundTrip(t *testing.T) {
	useTestZone(t)
	tm, _ := newTestTimeRangeModal(t)
	var first ui.TimeRange
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(tr ui.TimeRange) { first = tr }, nil)
	tm.absoluteForm.GetFormItem(0).(*tview.InputField).SetText("2026-12-01")
	tm.absoluteForm.GetFormItem(1).(*tview.InputField).SetText("2026-12-01")
	tm.applyAbsolute()

	var second ui.TimeRange
	tm.Show(first, false, func(tr ui.TimeRange) { second = tr }, nil)
	for i, want := range []string{"2026-12-01", "2026-12-01"} {
		if got := tm.absoluteForm.GetFormItem(i).(*tview.InputField).GetText(); got != want {
			t.Errorf("field %d prefilled as %q, want %q", i, got, want)
		}
	}
	tm.applyAbsolute()
	if !second.From.Equal(first.From) || !second.To.Equal(first.To) {
		t.Errorf("re-applied range = %v → %v, want unchanged %v → %v", second.From, second.To, first.From, first.To)
	}
}

// TestApplyTimeRangeAbsoluteWithTime covers spec/53's revision: the
// Absolute tab must support setting a time, not only a date.
func TestApplyTimeRangeAbsoluteWithTime(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	var got ui.TimeRange
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(tr ui.TimeRange) {
		got = tr
	}, nil)
	tm.absoluteForm.GetFormItem(0).(*tview.InputField).SetText("2026-08-01 09:30")
	tm.absoluteForm.GetFormItem(1).(*tview.InputField).SetText("2026-08-02 17:45")

	tm.applyAbsolute()

	// Typed values are interpreted as local time, not UTC (see
	// parseFilterDate's doc comment) — built via time.Local, not a
	// hardcoded UTC offset, so this passes regardless of the machine's
	// timezone.
	wantFrom := time.Date(2026, 8, 1, 9, 30, 0, 0, time.Local)
	wantTo := time.Date(2026, 8, 2, 17, 45, 0, 0, time.Local)
	if !got.From.Equal(wantFrom) || !got.To.Equal(wantTo) {
		t.Errorf("onApply got from=%v to=%v, want from=%v to=%v", got.From, got.To, wantFrom, wantTo)
	}
}

func TestApplyTimeRangeAbsoluteInvalidDate(t *testing.T) {
	tm, host := newTestTimeRangeModal(t)
	applied := false
	tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(ui.TimeRange) {
		applied = true
	}, nil)
	tm.absoluteForm.GetFormItem(0).(*tview.InputField).SetText("not-a-date")
	tm.absoluteForm.GetFormItem(1).(*tview.InputField).SetText("")

	tm.applyAbsolute()

	if applied {
		t.Error("TimeRangeModal.applyAbsolute() called onApply despite an invalid date")
	}
	if !tm.visible {
		t.Error("TimeRangeModal.applyAbsolute() closed the modal despite a parse error")
	}
	if !strings.Contains(host.status, "invalid from") {
		t.Errorf("status = %q, want it to mention the invalid \"from\" field", host.status)
	}
}

// relativeItems returns the Relative list's entry labels.
func relativeItems(tm *TimeRangeModal) []string {
	items := make([]string, tm.relativeList.GetItemCount())
	for i := range items {
		items[i], _ = tm.relativeList.GetItemText(i)
	}
	return items
}

// TestTimeRangeModalAnyEntry: with allowAny the Relative list starts with
// "any time"; without it (the Logs views) the list is the presets alone —
// also after the same modal was shown with allowAny.
func TestTimeRangeModalAnyEntry(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)

	tm.Show(ui.TimeRange{}, true, func(ui.TimeRange) {}, func() {})
	items := relativeItems(tm)
	if len(items) != len(ui.TimeRangePresets)+1 || items[0] != "any time" || items[1] != ui.TimeRangePresets[0].Label {
		t.Errorf("allowAny items = %v, want \"any time\" then the presets", items)
	}

	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)
	items = relativeItems(tm)
	if len(items) != len(ui.TimeRangePresets) || items[0] != ui.TimeRangePresets[0].Label {
		t.Errorf("items without allowAny = %v, want only the presets", items)
	}
}

// TestTimeRangeModalAnyEntryPrefillAndApply: the current item follows the
// "any time" offset, and choosing an entry applies the matching range.
func TestTimeRangeModalAnyEntryPrefillAndApply(t *testing.T) {
	tm, _ := newTestTimeRangeModal(t)
	var got ui.TimeRange

	tm.Show(ui.TimeRange{}, true, func(tr ui.TimeRange) { got = tr }, func() {})
	if cur := tm.relativeList.GetCurrentItem(); cur != 0 {
		t.Errorf("current item for any time = %d, want 0", cur)
	}

	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 3}, true, func(tr ui.TimeRange) { got = tr }, func() {})
	if cur := tm.relativeList.GetCurrentItem(); cur != 4 {
		t.Errorf("current item for preset 3 = %d, want 4 (behind \"any time\")", cur)
	}

	// Enter on the list selects its current item.
	tm.relativeList.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	if got.Mode != ui.TimeRangeRelative || got.PresetIdx != 3 {
		t.Errorf("applied %+v, want relative preset 3", got)
	}

	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative, PresetIdx: 3}, true, func(tr ui.TimeRange) { got = tr }, func() {})
	tm.relativeList.SetCurrentItem(0)
	tm.relativeList.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	if got.Mode != ui.TimeRangeAny {
		t.Errorf("applied %+v, want any time", got)
	}
}

func TestApplyTimeRangeAbsoluteBlankFields(t *testing.T) {
	useTestZone(t)
	t.Run("allowAny refuses two blank fields", func(t *testing.T) {
		tm, host := newTestTimeRangeModal(t)
		applied := false
		tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, true, func(ui.TimeRange) { applied = true }, func() {})

		tm.applyAbsolute()

		if applied || !tm.visible {
			t.Errorf("applied = %v, visible = %v; want the modal kept open", applied, tm.visible)
		}
		if !strings.Contains(host.status, "From or Until") {
			t.Errorf("status = %q, want it to ask for a date", host.status)
		}
	})

	t.Run("allowAny takes one blank field as open-ended", func(t *testing.T) {
		tm, _ := newTestTimeRangeModal(t)
		var got ui.TimeRange
		tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, true, func(tr ui.TimeRange) { got = tr }, func() {})
		tm.absoluteForm.GetFormItem(0).(*tview.InputField).SetText("2026-12-01 15:30")

		tm.applyAbsolute()

		want := time.Date(2026, 12, 1, 15, 30, 0, 0, testZone)
		if got.Mode != ui.TimeRangeAbsolute || !got.From.Equal(want) || !got.To.IsZero() {
			t.Errorf("applied %+v, want from %v with no end", got, want)
		}
	})

	t.Run("without allowAny two blank fields still apply", func(t *testing.T) {
		tm, _ := newTestTimeRangeModal(t)
		applied := false
		tm.Show(ui.TimeRange{Mode: ui.TimeRangeAbsolute}, false, func(ui.TimeRange) { applied = true }, nil)

		tm.applyAbsolute()

		if !applied {
			t.Error("the Logs views' behavior changed: two blank fields no longer apply")
		}
	})
}

// TestTimeRangeModalOnClose: onClose runs on apply and on cancel, before
// onApply, instead of focusing app.pages; nil keeps focusing app.pages.
func TestTimeRangeModalOnClose(t *testing.T) {
	tm, host := newTestTimeRangeModal(t)
	var calls []string
	onApply := func(ui.TimeRange) { calls = append(calls, "apply") }
	onClose := func() { calls = append(calls, "close") }

	tm.Show(ui.TimeRange{}, true, onApply, onClose)
	tm.applyAny()
	if got := strings.Join(calls, ","); got != "close,apply" {
		t.Errorf("calls on apply = %q, want \"close,apply\"", got)
	}

	calls = nil
	tm.Show(ui.TimeRange{}, true, onApply, onClose)
	tm.flex.GetInputCapture()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if got := strings.Join(calls, ","); got != "close" {
		t.Errorf("calls on Esc = %q, want \"close\"", got)
	}
	if host.focusMainCalls != 0 {
		t.Errorf("FocusMain called %d times, want 0 with an onClose", host.focusMainCalls)
	}

	tm.Show(ui.TimeRange{Mode: ui.TimeRangeRelative}, false, func(ui.TimeRange) {}, nil)
	tm.close()
	if host.focusMainCalls != 1 {
		t.Errorf("FocusMain called %d times, want 1 without an onClose", host.focusMainCalls)
	}
}
