package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ePex/cloudtui/tui/internal/queue"
)

// filterDateLayout is the bare "YYYY-MM-DD" (date-only, no time-of-day)
// format ParseFilterDate accepts in addition to RFC3339 and
// filterDateTimeLayout — interpreted as a whole *local* day: its start or
// its end, depending on which bound is being parsed (see FilterBound).
const filterDateLayout = "2006-01-02"

// filterDateTimeLayout is the bare "YYYY-MM-DD HH:MM" (minute precision)
// format ParseFilterDate accepts in addition to RFC3339 and
// filterDateLayout — interpreted in the *local* timezone, not UTC (see
// ParseFilterDate's doc comment for why). Added for the time range
// modal's Absolute tab (spec/53-fe-log-time-range-modal decision 4).
const filterDateTimeLayout = "2006-01-02 15:04"

// FilterBound says which end of a time window a typed date is: it decides
// what a bare filterDateLayout date means (the start or the end of that
// day), and how FormatFilterBound renders a whole-day bound back.
type FilterBound int

const (
	BoundStart FilterBound = iota
	BoundEnd
)

// endOfDay is how far past local midnight a whole-day BoundEnd lands:
// the day's last millisecond. Inclusive, because both backends compare
// the upper bound inclusively (Jolokia: m.Timestamp.After(to); mq-proxy:
// JMSTimestamp <= to), and millisecond precision is what JMS timestamps
// carry.
const endOfDay = 24*time.Hour - time.Millisecond

// ParseFilterDate parses s as RFC3339 (explicit zone honored as written),
// filterDateTimeLayout (local timezone), or filterDateLayout (a whole
// local day: midnight for BoundStart, endOfDay for BoundEnd) — in that
// order. Local, not UTC: the results tables display timestamps via
// .Local() (see logsearch.go/datadoglogs.go/messages.go's repaint), so
// parsing a typed time as UTC would silently filter a different window
// than what the table then displays, offset by the local UTC offset —
// reported live as "I filtered 15:00-15:30 and got a message timestamped
// 17:29". A bare date as To/Until covers that whole day; it used to be
// UTC midnight at its start, which excluded the very day typed
// (spec-wip cr-message-filter-time).
//
// An empty (post-trim) s returns the zero time with no error — "unset".
// label is used only to name the field in the returned error. Shared by
// ParseMessageFilterForm and the time range modal's Absolute tab.
func ParseFilterDate(label, s string, bound FilterBound) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.ParseInLocation(filterDateTimeLayout, s, time.Local); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.ParseInLocation(filterDateLayout, s, time.Local); err == nil {
		if bound == BoundEnd {
			t = t.Add(endOfDay)
		}
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid %s %q: want RFC3339, YYYY-MM-DD HH:MM, or YYYY-MM-DD", label, s)
}

// FormatFilterBound renders t, a bound ParseFilterDate produced, back in
// a form ParseFilterDate turns into the same window: a bare YYYY-MM-DD
// when t is a whole-day bound (local midnight for BoundStart, endOfDay
// for BoundEnd), otherwise YYYY-MM-DD HH:MM — both in local time, since
// t is stored as UTC. "" for a zero t (unset). Used to prefill the date
// fields and in titles, so reopening and re-applying never shifts or
// widens the window.
func FormatFilterBound(t time.Time, bound FilterBound) string {
	if t.IsZero() {
		return ""
	}
	t = t.Local()
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	if (bound == BoundStart && t.Equal(midnight)) || (bound == BoundEnd && t.Equal(midnight.Add(endOfDay))) {
		return t.Format(filterDateLayout)
	}
	return t.Format(filterDateTimeLayout)
}

// ParseMessageFilterForm parses the message filter form's four field values
// into a queue.MessageFilter. from/to accept any format ParseFilterDate
// does. maxCount must be a non-negative integer; empty fields
// are left unset (zero value).
func ParseMessageFilterForm(jmsType, from, to, maxCount string) (queue.MessageFilter, error) {
	f := queue.MessageFilter{JMSType: strings.TrimSpace(jmsType)}

	var err error
	if f.FromDate, err = ParseFilterDate("from", from, BoundStart); err != nil {
		return queue.MessageFilter{}, err
	}
	if f.ToDate, err = ParseFilterDate("to", to, BoundEnd); err != nil {
		return queue.MessageFilter{}, err
	}

	maxCount = strings.TrimSpace(maxCount)
	if maxCount != "" {
		n, err := strconv.Atoi(maxCount)
		if err != nil || n < 0 {
			return queue.MessageFilter{}, fmt.Errorf("invalid max count %q: want a non-negative integer", maxCount)
		}
		f.MaxCount = n
	}

	return f, nil
}
