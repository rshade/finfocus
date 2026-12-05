package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeriveActualCostWindowMonthlyProjection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		duration time.Duration
	}{
		{name: "12 hours", duration: 12 * time.Hour},
		{name: "24 hours", duration: 24 * time.Hour},
		{name: "24.8 hours", duration: 24*time.Hour + 48*time.Minute},
		{name: "36 hours", duration: 36 * time.Hour},
		{name: "47.9 hours", duration: 47*time.Hour + 54*time.Minute},
		{name: "48 hours", duration: 48 * time.Hour},
		{name: "71.9 hours", duration: 71*time.Hour + 54*time.Minute},
		{name: "three weeks and six hours", duration: (21*24 + 6) * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
			to := from.Add(tt.duration)
			const hourlyRate = 0.0832
			totalCost := hourlyRate * tt.duration.Hours()
			monthly, hourly, daily, notes := deriveActualCostWindow(totalCost, from, to)

			// $0.0832/hour over the engine's 730-hour month is $60.736,
			// regardless of where the query ends within a day.
			assert.InDelta(t, 60.736, monthly, 1e-9)
			assert.InDelta(t, hourlyRate, hourly, 1e-12)
			assert.Equal(t, fmt.Sprintf("Actual cost from %s to %s",
				from.Format("2006-01-02"), to.Format("2006-01-02")), notes)

			days := int(tt.duration.Hours() / 24)
			require.Len(t, daily, days)
			for _, cost := range daily {
				assert.InDelta(t, totalCost/float64(days), cost, 1e-12)
			}
		})
	}
}

func TestDeriveActualCostWindowNonPositiveDuration(t *testing.T) {
	t.Parallel()

	for _, duration := range []time.Duration{0, -time.Hour} {
		t.Run(duration.String(), func(t *testing.T) {
			t.Parallel()

			from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
			monthly, hourly, daily, _ := deriveActualCostWindow(1, from, from.Add(duration))
			assert.Zero(t, monthly)
			assert.Zero(t, hourly)
			assert.Empty(t, daily)
		})
	}
}
