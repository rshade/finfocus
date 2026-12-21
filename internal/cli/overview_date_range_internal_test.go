package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveOverviewDateRange_DefaultsToTheLocalMonthInWholeUTCDays(t *testing.T) {
	t.Parallel()

	central := time.FixedZone("CST", -6*60*60)
	east := time.FixedZone("UTC+10", 10*60*60)
	december := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		toStr     string
		now       time.Time
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name:      "UTC mid-month",
			now:       time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
			wantStart: december,
		},
		{
			name:      "US Central mid-month starts at UTC midnight",
			now:       time.Date(2026, 12, 17, 6, 0, 0, 0, central),
			wantStart: december,
		},
		{
			name:      "US Central evening of the last local day still shows that month",
			now:       time.Date(2026, 11, 30, 20, 0, 0, 0, central),
			wantStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "UTC+10 mid-month starts at UTC midnight",
			now:       time.Date(2026, 12, 17, 6, 0, 0, 0, east),
			wantStart: december,
		},
		{
			name:      "UTC+10 before the first UTC midnight starts at local midnight",
			now:       time.Date(2026, 12, 1, 5, 0, 0, 0, east),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, east),
		},
		{
			name:      "UTC+10 at the first UTC midnight still starts at local midnight",
			now:       time.Date(2026, 12, 1, 10, 0, 0, 0, east),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, east),
		},
		{
			name:      "explicit to keeps the default start",
			toStr:     "2026-12-17",
			now:       time.Date(2026, 12, 17, 12, 0, 0, 0, central),
			wantStart: december,
			wantEnd:   time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := resolveOverviewDateRange("", tt.toStr, tt.now)
			require.NoError(t, err)
			assert.True(t, tt.wantStart.Equal(got.Start), "start: want %s, got %s", tt.wantStart, got.Start)
			if tt.toStr != "" {
				assert.Equal(t, tt.wantEnd, got.End)
				return
			}
			assert.Equal(t, tt.now, got.End, "the end keeps the local zone, which sets the days in the month")
		})
	}
}

func TestResolveOverviewDateRange_RejectsAnEndBeforeTheStart(t *testing.T) {
	t.Parallel()

	_, err := resolveOverviewDateRange("2026-12-17", "2026-12-07", time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	require.Error(t, err)
}
