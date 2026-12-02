package ui

import (
	"testing"
	"time"
)

func TestMessageQueryResolve(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)
	to := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	tests := []struct {
		name             string
		q                MessageQuery
		wantFrom, wantTo time.Time
	}{
		{"any time leaves dates unset", MessageQuery{}, time.Time{}, time.Time{}},
		{"relative resolves against now", MessageQuery{Range: TimeRange{Mode: TimeRangeRelative, PresetIdx: 1}}, now.Add(-time.Hour), now},
		{"absolute passes through", MessageQuery{Range: TimeRange{Mode: TimeRangeAbsolute, From: from, To: to}}, from, to},
		{"open-ended absolute keeps the zero side", MessageQuery{Range: TimeRange{Mode: TimeRangeAbsolute, From: from}}, from, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.q.Resolve(now)
			if !got.FromDate.Equal(tt.wantFrom) || !got.ToDate.Equal(tt.wantTo) {
				t.Errorf("Resolve() dates = %v → %v, want %v → %v", got.FromDate, got.ToDate, tt.wantFrom, tt.wantTo)
			}
		})
	}

	t.Run("type and max count carry over", func(t *testing.T) {
		got := MessageQuery{JMSType: "order-created", MaxCount: 10}.Resolve(now)
		if got.JMSType != "order-created" || got.MaxCount != 10 {
			t.Errorf("Resolve() = %+v, want type order-created, max 10", got)
		}
	})

	t.Run("relative moves with now", func(t *testing.T) {
		q := MessageQuery{Range: TimeRange{Mode: TimeRangeRelative, PresetIdx: 0}} // 15m
		later := now.Add(time.Hour)
		if a, b := q.Resolve(now).FromDate, q.Resolve(later).FromDate; !b.Equal(a.Add(time.Hour)) {
			t.Errorf("From at now+1h = %v, want %v", b, a.Add(time.Hour))
		}
	})
}
