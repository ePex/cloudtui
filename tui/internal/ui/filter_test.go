package ui

import (
	"strings"
	"testing"
	"time"
)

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

func TestParseFilterDate(t *testing.T) {
	useTestZone(t)
	tests := []struct {
		name  string
		s     string
		bound FilterBound
		want  time.Time
	}{
		{"empty is unset", "  ", BoundStart, time.Time{}},
		{"date-only start is local midnight", "2026-12-01", BoundStart, time.Date(2026, 12, 1, 0, 0, 0, 0, testZone)},
		{"date-only end is the day's last millisecond", "2026-12-01", BoundEnd, time.Date(2026, 12, 1, 23, 59, 59, 999_000_000, testZone)},
		{"date+time is local, either bound", "2026-12-01 15:30", BoundEnd, time.Date(2026, 12, 1, 15, 30, 0, 0, testZone)},
		{"RFC3339 keeps its zone", "2026-12-01T15:30:00Z", BoundEnd, time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseFilterDate("from", tt.s, tt.bound)
			if err != nil {
				t.Fatalf("ParseFilterDate(%q) error = %v", tt.s, err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseFilterDate(%q) = %v, want %v", tt.s, got, tt.want)
			}
		})
	}

	if _, err := ParseFilterDate("until", "yesterday", BoundEnd); err == nil || !strings.Contains(err.Error(), "invalid until") {
		t.Errorf("ParseFilterDate(invalid) error = %v, want one naming the field", err)
	}
}

func TestFormatFilterBound(t *testing.T) {
	useTestZone(t)
	tests := []struct {
		name  string
		t     time.Time
		bound FilterBound
		want  string
	}{
		{"zero is empty", time.Time{}, BoundStart, ""},
		{"local midnight start is a bare date", time.Date(2026, 12, 1, 0, 0, 0, 0, testZone), BoundStart, "2026-12-01"},
		{"end of day end is a bare date", time.Date(2026, 12, 1, 23, 59, 59, 999_000_000, testZone), BoundEnd, "2026-12-01"},
		{"midnight as an end keeps its time", time.Date(2026, 12, 1, 0, 0, 0, 0, testZone), BoundEnd, "2026-12-01 00:00"},
		{"end of day as a start keeps its time", time.Date(2026, 12, 1, 23, 59, 59, 999_000_000, testZone), BoundStart, "2026-12-01 23:59"},
		{"other times show minutes", time.Date(2026, 12, 1, 15, 30, 0, 0, testZone), BoundStart, "2026-12-01 15:30"},
		{"UTC input renders in local time", time.Date(2026, 11, 30, 22, 0, 0, 0, time.UTC), BoundStart, "2026-12-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FormatFilterBound(tt.t, tt.bound); got != tt.want {
				t.Errorf("FormatFilterBound(%v) = %q, want %q", tt.t, got, tt.want)
			}
		})
	}
}

// TestFilterBoundRoundTrip: what FormatFilterBound renders parses back to
// the same instant, so reopening a form and re-applying keeps the window.
func TestFilterBoundRoundTrip(t *testing.T) {
	useTestZone(t)
	for _, in := range []string{"2026-12-01", "2026-12-01 15:30"} {
		for _, bound := range []FilterBound{BoundStart, BoundEnd} {
			parsed, err := ParseFilterDate("from", in, bound)
			if err != nil {
				t.Fatalf("ParseFilterDate(%q) error = %v", in, err)
			}
			if got := FormatFilterBound(parsed, bound); got != in {
				t.Errorf("bound %v: %q formatted back as %q", bound, in, got)
			}
		}
	}
}

func TestParseMessageFilterForm(t *testing.T) {
	tests := []struct {
		name         string
		jmsType, max string
		want         MessageQuery
		wantErr      bool
	}{
		{name: "all empty", want: MessageQuery{}},
		{name: "jms type only, trimmed", jmsType: " order-created ", want: MessageQuery{JMSType: "order-created"}},
		{name: "max count", max: "100", want: MessageQuery{MaxCount: 100}},
		{name: "max count zero", max: "0", want: MessageQuery{}},
		{name: "combined", jmsType: "order-created", max: "10", want: MessageQuery{JMSType: "order-created", MaxCount: 10}},
		{name: "invalid max count", max: "abc", wantErr: true},
		{name: "negative max count", max: "-1", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseMessageFilterForm(tt.jmsType, tt.max)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseMessageFilterForm() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMessageFilterForm() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("ParseMessageFilterForm() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
