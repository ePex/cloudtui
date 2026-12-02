package ui

import "time"

// TimeRangePreset is one relative time window offered by the time range
// modal's Relative tab (spec/34-fe-cloudwatch-logs decision 4 — relative
// presets, not free-form timestamps).
type TimeRangePreset struct {
	Label    string
	Duration time.Duration
}

var TimeRangePresets = []TimeRangePreset{
	{"15m", 15 * time.Minute},
	{"1h", time.Hour},
	{"4h", 4 * time.Hour},
	{"1d", 24 * time.Hour},
	{"2d", 48 * time.Hour},
	{"3d", 72 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
	{"15d", 15 * 24 * time.Hour},
	{"1mo", 30 * 24 * time.Hour}, // approximate — time.Duration has no calendar-aware month
}

// DefaultPresetIdx is "1h" — a reasonable default investigation window.
const DefaultPresetIdx = 1

// TimeRangeMode selects which of TimeRange's representations is active —
// no time filter at all, a relative preset (index into TimeRangePresets),
// or an absolute [from, to] window (spec/53-fe-log-time-range-modal).
type TimeRangeMode int

const (
	// TimeRangeAny is "no time filter" — only offered where a time range
	// is optional (the message filter and purge/move-all). First, so the
	// zero TimeRange means "any time"; the Logs views always set a Mode
	// explicitly.
	TimeRangeAny TimeRangeMode = iota
	TimeRangeRelative
	TimeRangeAbsolute
)

// TimeRange is the shared time-window selection for logSearchView,
// datadogLogsView and the message filter, driven by the shared
// Relative/Absolute modal (spec/53-fe-log-time-range-modal). Only one of
// PresetIdx or From/To is meaningful, selected by Mode; an absolute
// From or To may be zero for an open-ended window.
type TimeRange struct {
	Mode      TimeRangeMode
	PresetIdx int
	From, To  time.Time
}

// Bounds returns the window for tr, resolving a relative preset against
// now. A zero bound means unbounded on that side: both are zero for
// TimeRangeAny.
func (tr TimeRange) Bounds(now time.Time) (start, end time.Time) {
	switch tr.Mode {
	case TimeRangeAny:
		return time.Time{}, time.Time{}
	case TimeRangeAbsolute:
		return tr.From, tr.To
	}
	return now.Add(-TimeRangePresets[tr.PresetIdx].Duration), now
}

// QueryLabel renders tr for the message filter and purge/move-all: like
// Label, but a relative preset reads "last 1h" rather than a bare "1h".
func (tr TimeRange) QueryLabel() string {
	if tr.Mode == TimeRangeRelative {
		return "last " + tr.Label()
	}
	return tr.Label()
}

// Label renders tr for display in a view's title. Absolute From/To go
// through FormatFilterBound, which renders them in local time — matching
// the results table's own timestamp display (repaint's
// e.Timestamp.Local()) and the Absolute tab's fields for the same range.
// An open-ended absolute window reads "from …" or "until …".
func (tr TimeRange) Label() string {
	switch tr.Mode {
	case TimeRangeAny:
		return "any time"
	case TimeRangeAbsolute:
		from, to := FormatFilterBound(tr.From, BoundStart), FormatFilterBound(tr.To, BoundEnd)
		switch {
		case from == "" && to == "":
			return "any time"
		case to == "":
			return "from " + from
		case from == "":
			return "until " + to
		}
		return from + " → " + to
	}
	return TimeRangePresets[tr.PresetIdx].Label
}
