package forecast

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/support"
)

func TestSupportStepsKeepGrowthAndStatisticalBounds(t *testing.T) {
	t.Parallel()
	var l support.Lifecycle
	require.NoError(
		t,
		l.UnmarshalJSON(
			[]byte(
				`{"phases":[{"phase":"SUPPORT_PHASE_STANDARD","end":"2030-02-01T00:00:00Z","monthlyCost":30},{"phase":"SUPPORT_PHASE_EXTENDED","start":"2030-02-01T00:00:00Z","monthlyCost":40}]}`,
			),
		),
	)
	start := time.Date(2030, 1, 15, 0, 0, 0, 0, time.UTC)
	rate := 0.1
	base, err := Project(
		[]Resource{
			{
				ID:               "db",
				Provider:         "fixture",
				Monthly:          100,
				Currency:         "USD",
				GrowthType:       GrowthLinear,
				GrowthRate:       &rate,
				SupportLifecycle: &l,
			},
		},
		2,
		start,
	)
	require.NoError(t, err)
	// Only the phase-to-phase +10 increment affects the primary projection.
	assert.InDelta(t, 120, base.Forecast.Points[1].Value, 1e-9)
	assert.InDelta(t, 130, base.ByProvider[0].Points[2].Value, 1e-9)
	require.Len(t, base.SupportChanges, 1)
	feb := base.Forecast.Points[1].Time
	stat := Projection{
		Forecast: Series{Points: []Point{{Time: feb, Value: 20}}},
		Lower:    Series{Points: []Point{{Time: feb, Value: 10}}},
		Upper:    Series{Points: []Point{{Time: feb, Value: 30}}},
	}
	stat.WithSupportBaseline(base)
	assert.InDelta(t, 30, stat.Forecast.Points[0].Value, 1e-9)
	assert.InDelta(t, 20, stat.Lower.Points[0].Value, 1e-9)
	assert.InDelta(t, 40, stat.Upper.Points[0].Value, 1e-9)
	assert.Equal(t, base.Forecast.Points, stat.Baseline.Points)
	assert.Equal(t, base.SupportChanges, stat.SupportChanges)
}
