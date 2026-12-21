package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveOverviewDateRange_DefaultsToUTCMTD(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fromStr   string
		toStr     string
		now       time.Time
		wantStart time.Time
		wantEnd   time.Time
		wantErr   bool
	}{
		{
			name:      "UTC mid-month",
			now:       time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
		},
		{
			name:      "US Central mid-month uses UTC midnight on first",
			now:       time.Date(2026, 12, 17, 6, 0, 0, 0, time.FixedZone("CST", -6*60*60)),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
		},
		{
			name:      "UTC+10 early first of local month uses previous UTC month",
			now:       time.Date(2026, 12, 1, 5, 0, 0, 0, time.FixedZone("UTC+10", 10*60*60)),
			wantStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC),
		},
		{
			name:      "US Central evening of last local day uses next UTC month",
			now:       time.Date(2026, 11, 30, 20, 0, 0, 0, time.FixedZone("CST", -6*60*60)),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC),
		},
		{
			name:      "explicit to with default from uses UTC midnight",
			toStr:     "2026-12-17",
			now:       time.Date(2026, 12, 17, 12, 0, 0, 0, time.FixedZone("CST", -6*60*60)),
			wantStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "to before from returns error",
			fromStr: "2026-12-17",
			toStr:   "2026-12-07",
			now:     time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := resolveOverviewDateRange(tt.fromStr, tt.toStr, tt.now)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantStart, got.Start)
			assert.Equal(t, tt.wantEnd, got.End)
		})
	}
}
