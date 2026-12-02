package ui

import (
	"testing"
	"time"
)

func TestTimeRangeBounds(t *testing.T) {
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)

	t.Run("relative resolves against now", func(t *testing.T) {
		tr := TimeRange{Mode: TimeRangeRelative, PresetIdx: 4} // "2d"
		start, end := tr.Bounds(now)
		if !end.Equal(now) {
			t.Errorf("end = %v, want %v", end, now)
		}
		if want := now.Add(-48 * time.Hour); !start.Equal(want) {
			t.Errorf("start = %v, want %v", start, want)
		}
	})

	t.Run("any time is unbounded, and the zero value", func(t *testing.T) {
		start, end := TimeRange{}.Bounds(now)
		if !start.IsZero() || !end.IsZero() {
			t.Errorf("bounds = %v, %v, want both zero", start, end)
		}
	})

	t.Run("absolute ignores now", func(t *testing.T) {
		from := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)
		tr := TimeRange{Mode: TimeRangeAbsolute, From: from, To: to}
		start, end := tr.Bounds(now)
		if !start.Equal(from) || !end.Equal(to) {
			t.Errorf("bounds = %v, %v, want %v, %v", start, end, from, to)
		}
	})
}

func TestTimeRangeLabel(t *testing.T) {
	t.Run("relative uses preset label", func(t *testing.T) {
		tr := TimeRange{Mode: TimeRangeRelative, PresetIdx: 4}
		if got, want := tr.Label(), "2d"; got != want {
			t.Errorf("label = %q, want %q", got, want)
		}
	})

	t.Run("absolute renders both timestamps in local time", func(t *testing.T) {
		useTestZone(t)
		// UTC instants, as ParseFilterDate stores them: 07:30Z is 09:30
		// in testZone.
		from := time.Date(2026, 8, 1, 7, 30, 0, 0, time.UTC)
		to := time.Date(2026, 8, 2, 15, 45, 0, 0, time.UTC)
		tr := TimeRange{Mode: TimeRangeAbsolute, From: from, To: to}
		want := "2026-08-01 09:30 → 2026-08-02 17:45"
		if got := tr.Label(); got != want {
			t.Errorf("label = %q, want %q", got, want)
		}
	})

	t.Run("absolute whole days render as bare dates", func(t *testing.T) {
		useTestZone(t)
		from := time.Date(2026, 12, 1, 0, 0, 0, 0, testZone)
		to := time.Date(2026, 12, 1, 23, 59, 59, 999_000_000, testZone)
		tr := TimeRange{Mode: TimeRangeAbsolute, From: from, To: to}
		want := "2026-12-01 → 2026-12-01"
		if got := tr.Label(); got != want {
			t.Errorf("label = %q, want %q", got, want)
		}
	})

	t.Run("any time", func(t *testing.T) {
		if got, want := (TimeRange{}).Label(), "any time"; got != want {
			t.Errorf("label = %q, want %q", got, want)
		}
	})

	t.Run("open-ended absolute", func(t *testing.T) {
		useTestZone(t)
		at := time.Date(2026, 12, 1, 15, 30, 0, 0, testZone)
		tests := []struct {
			tr   TimeRange
			want string
		}{
			{TimeRange{Mode: TimeRangeAbsolute, From: at}, "from 2026-12-01 15:30"},
			{TimeRange{Mode: TimeRangeAbsolute, To: at}, "until 2026-12-01 15:30"},
			{TimeRange{Mode: TimeRangeAbsolute}, "any time"},
		}
		for _, tt := range tests {
			if got := tt.tr.Label(); got != tt.want {
				t.Errorf("label(%+v) = %q, want %q", tt.tr, got, tt.want)
			}
		}
	})
}
