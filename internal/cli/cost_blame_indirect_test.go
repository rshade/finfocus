package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const (
	natType     = "aws:ec2/natGateway:NatGateway"
	serviceType = "aws:ecs/service:Service"
	subnetType  = "aws:ec2/subnet:Subnet"
	rtaType     = "aws:ec2/routeTableAssociation:RouteTableAssociation"
	tableType   = "aws:ec2/routeTable:RouteTable"
	routeType   = "aws:ec2/route:Route"
)

func wired(resourceType, name string, dependencies ...string) exportResource {
	return exportResource{
		"urn": blameURN(resourceType, name), "type": resourceType, "id": name, "custom": true,
		"dependencies": dependencies,
	}
}

// gatewayStack adds a service in a private subnet that reaches the internet
// through nat, and grows the database, both in update 6.
func gatewayStack(t *testing.T) costBlameDeps {
	t.Helper()
	subnet, table, nat := blameURN(subnetType, "priv"), blameURN(tableType, "priv"), blameURN(natType, "nat")
	base := []exportResource{
		wired(subnetType, "priv"), wired(tableType, "priv"), wired(natType, "nat"),
		wired(rtaType, "priv", subnet, table), wired(routeType, "out", table, nat),
	}
	before := stackExportJSON(t, append(base[:5:5],
		dbExport("db", "db-1", map[string]any{"instanceClass": "small"}, nil))...)
	after := stackExportJSON(t, append(base[:5:5],
		dbExport("db", "db-1", map[string]any{"instanceClass": "large"}, nil), wired(serviceType, "worker", subnet))...)
	free := &engine.ProjectedCostData{Currency: "USD"}
	return costBlameDeps{
		snapshot: snapshotOf(t, after), now: blameNow(), plugins: usePlugins(engine.New(nil, nil)),
		rows: []engine.OverviewRow{
			{URN: blameURN(rtaType, "priv"), Type: rtaType, ProjectedCost: free},
			{URN: blameURN(routeType, "out"), Type: routeType, ProjectedCost: free},
		},
		daily: (&fakeDaily{stored: append(
			steppedDays(blameURN(blameDBType, "db"), 24, 28, 10, 40),
			steppedDays(nat, 24, 28, 4, 14)...)}).deps(),
		history: blameHistoryDeps{stack: devStack(), cloud: cloudListing(
			&exportsClient{exports: map[int][]byte{5: before, 6: after}},
			cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour)))},
	}
}

func TestCostBlameDirectAndIndirectShares(t *testing.T) {
	t.Parallel()
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), gatewayStack(t))
	require.NoError(t, err)
	assert.True(t, report.Availability.DependencyGraph)
	require.Len(t, report.Inflections, 1)
	causes := report.Inflections[0].Causes
	require.Len(t, causes, 2)
	assert.Equal(t, blame.Direct, causes[0].Classification)
	assert.InDelta(t, 75, *causes[0].SharePercent, 1e-9)
	assert.Equal(t, blame.Indirect, causes[1].Classification)
	assert.InDelta(t, 25, *causes[1].SharePercent, 1e-9)
	require.Len(t, causes[1].IndirectDrivers, 1)
	driver := causes[1].IndirectDrivers[0]
	assert.Equal(t, blameURN(serviceType, "worker"), driver.URN)
	assert.Equal(t, blame.OperationCreate, driver.Operation)
	assert.Equal(t, 5, driver.Hops)
	assert.Equal(t, "worker → priv ← priv → priv ← out → nat", driver.PathDisplay)
}

func TestCostBlameFindsDriversOutsideTheScope(t *testing.T) {
	t.Parallel()
	for name, raw := range map[string]blame.RawQuery{
		"filter": {Filter: []string{"type=" + natType}},
		"urn":    {URN: blameURN(natType, "nat")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			report, err := executeCostBlame(t.Context(), blameQuery(t, raw), gatewayStack(t))
			require.NoError(t, err)
			assert.Equal(t, 1, report.Considered)
			require.Len(t, report.Inflections, 1)
			require.Len(t, report.Inflections[0].Causes, 1)
			cause := report.Inflections[0].Causes[0]
			assert.Equal(t, blame.Indirect, cause.Classification)
			assert.Len(t, cause.IndirectDrivers, 1)
		})
	}
}

func TestCostBlameEvidenceNeedsAPluginsWord(t *testing.T) {
	t.Parallel()
	failure := &engine.OverviewRowError{Message: "unavailable"}
	for name, tc := range map[string]struct {
		row  engine.OverviewRow
		want bool
	}{
		"priced at zero": {engine.OverviewRow{ProjectedCost: &engine.ProjectedCostData{}}, true},
		"declined":       {engine.OverviewRow{Unpriced: []string{"Declined by aws-public: no price"}}, true},
		"priced":         {engine.OverviewRow{ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 1}}, false},
		"billed": {engine.OverviewRow{
			ProjectedCost: &engine.ProjectedCostData{}, ActualCost: &engine.ActualCostData{MTDCost: 1},
		}, false},
		"nobody answered":  {engine.OverviewRow{}, false},
		"pricing failed":   {engine.OverviewRow{ProjectedPricingFailed: true, Unpriced: []string{"Declined"}}, false},
		"projected failed": {engine.OverviewRow{ProjectedError: failure, Unpriced: []string{"Declined"}}, false},
		"actual failed":    {engine.OverviewRow{ActualError: failure, ProjectedCost: &engine.ProjectedCostData{}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.row.URN, tc.row.Type = blameURN(rtaType, "a"), rtaType
			assert.Equal(t, tc.want, costsNothing(t.Context(), engine.New(nil, nil), &tc.row))
		})
	}
}

func TestCostBlameEvidencePricesOnlyFilteredOutConnectors(t *testing.T) {
	t.Parallel()
	deps := gatewayStack(t)
	deps.rows = deps.rows[:1]
	evidence, err := blameCostEvidence(t.Context(), deps)
	require.NoError(t, err)
	assert.Len(t, evidence, 2, "the route is priced, and nothing but the two connectors is")
	assert.True(t, evidence[blameURN(rtaType, "priv")].ZeroCost)
	assert.False(t, evidence[blameURN(routeType, "out")].ZeroCost, "no plugin answered for it")

	none, err := blameCostEvidence(t.Context(), costBlameDeps{})
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestDepartureDays(t *testing.T) {
	t.Parallel()
	gone := dbResource("gone")
	gone.Properties = map[string]any{engine.PropertyPulumiLastSeen: "2026-12-20T00:00:00Z"}
	points := append(storedDays("gone", 13, 19, blameNow(), history.DailyProvenanceBilled),
		storedDays("live", 13, 19, blameNow(), history.DailyProvenanceBilled)...)
	assert.Equal(t, []time.Time{december(20)},
		departureDays([]engine.ResourceDescriptor{gone, dbResource("live")},
			blame.ScoredSpans(blameQuery(t, blame.RawQuery{}), blameNow(), points)))
}
