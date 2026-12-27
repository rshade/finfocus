package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compareProjectedRow(urn, typ string, monthly float64) OverviewRow {
	return OverviewRow{
		URN:  urn,
		Type: typ,
		ProjectedCost: &ProjectedCostData{
			MonthlyCost: monthly,
			Currency:    "USD",
		},
	}
}

func compareActualRow(urn, typ string, mtd float64) OverviewRow {
	return OverviewRow{
		URN:  urn,
		Type: typ,
		ActualCost: &ActualCostData{
			MTDCost:  mtd,
			Currency: "USD",
		},
	}
}

func TestCompareStacks_Validation(t *testing.T) {
	t.Parallel()

	devRow := compareProjectedRow(
		"urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
		"aws:ec2/instance:Instance",
		10,
	)
	otherProjRow := compareProjectedRow(
		"urn:pulumi:prod::other::aws:ec2/instance:Instance::web",
		"aws:ec2/instance:Instance",
		20,
	)

	tests := []struct {
		name        string
		a           []OverviewRow
		b           []OverviewRow
		opts        CompareOptions
		errContains string
	}{
		{
			name:        "empty stack A",
			opts:        CompareOptions{StackA: "", StackB: "prod"},
			errContains: "both stack names are required",
		},
		{
			name:        "empty stack B",
			opts:        CompareOptions{StackA: "dev", StackB: " "},
			errContains: "both stack names are required",
		},
		{
			name:        "same stack name",
			opts:        CompareOptions{StackA: "dev", StackB: "dev"},
			errContains: "with itself",
		},
		{
			name:        "unsupported basis",
			opts:        CompareOptions{StackA: "dev", StackB: "prod", Basis: "forecast"},
			errContains: "unsupported basis",
		},
		{
			name:        "negative threshold",
			opts:        CompareOptions{StackA: "dev", StackB: "prod", Threshold: -1},
			errContains: "threshold",
		},
		{
			name:        "negative top",
			opts:        CompareOptions{StackA: "dev", StackB: "prod", Top: -2},
			errContains: "top",
		},
		{
			name:        "different projects",
			a:           []OverviewRow{devRow},
			b:           []OverviewRow{otherProjRow},
			opts:        CompareOptions{StackA: "dev", StackB: "prod"},
			errContains: "different projects",
		},
		{
			name: "multiple projects inside one stack",
			a: []OverviewRow{
				devRow,
				compareProjectedRow(
					"urn:pulumi:dev::other::aws:ec2/instance:Instance::api",
					"aws:ec2/instance:Instance",
					5,
				),
			},
			opts:        CompareOptions{StackA: "dev", StackB: "prod"},
			errContains: "multiple projects",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := CompareStacks(tt.a, tt.b, tt.opts)
			require.Error(t, err)
			require.ErrorIs(t, err, ErrCompareValidation)
			assert.ErrorContains(t, err, tt.errContains)
		})
	}
}

func TestCompareStacks_PairingRankingAndOnlySides(t *testing.T) {
	t.Parallel()

	a := []OverviewRow{
		compareProjectedRow(
			"urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"aws:ec2/instance:Instance",
			50,
		),
		compareProjectedRow(
			"urn:pulumi:dev::app::aws:rds/instance:Instance::db",
			"aws:rds/instance:Instance",
			100,
		),
		compareProjectedRow("urn:pulumi:dev::app::aws:s3/bucket:Bucket::dev-only", "aws:s3/bucket:Bucket", 25),
		compareProjectedRow("urn:pulumi:dev::app::pkg:mod:Parent$pkg:mod:Child::worker", "pkg:mod:Child", 10),
	}
	b := []OverviewRow{
		compareProjectedRow(
			"urn:pulumi:prod::app::aws:ec2/instance:Instance::web",
			"aws:ec2/instance:Instance",
			150,
		),
		compareProjectedRow(
			"urn:pulumi:prod::app::aws:rds/instance:Instance::db",
			"aws:rds/instance:Instance",
			400,
		),
		compareProjectedRow(
			"urn:pulumi:prod::app::aws:eks/cluster:Cluster::prod-only",
			"aws:eks/cluster:Cluster",
			200,
		),
		compareProjectedRow("urn:pulumi:prod::app::pkg:mod:Parent$pkg:mod:Child::worker", "pkg:mod:Child", 60),
	}

	res, err := CompareStacks(a, b, CompareOptions{StackA: "dev", StackB: "prod"})
	require.NoError(t, err)

	assert.Equal(t, "app", res.Project)
	assert.Equal(t, "dev", res.StackA)
	assert.Equal(t, "prod", res.StackB)
	assert.Equal(t, CompareBasisProjected, res.Basis)
	assert.Equal(t, "USD", res.Currency)
	assert.False(t, res.TotalsWithheld)

	require.NotNil(t, res.TotalA)
	require.NotNil(t, res.TotalB)
	require.NotNil(t, res.Gap)
	require.NotNil(t, res.Ratio)
	assert.InDelta(t, 185.0, *res.TotalA, 1e-6)
	assert.InDelta(t, 810.0, *res.TotalB, 1e-6)
	assert.InDelta(t, 625.0, *res.Gap, 1e-6)
	assert.InDelta(t, 810.0/185.0, *res.Ratio, 1e-6)
	assert.Equal(t, "$185.00", res.TotalADisplay)
	assert.Equal(t, "$810.00", res.TotalBDisplay)
	assert.Equal(t, "+$625.00", res.GapDisplay)
	assert.Equal(t, "4.38x", res.RatioDisplay)

	// Paired deltas: db (+300), web (+100), worker (+50), plus what only one stack has: 675 in all
	require.Len(t, res.Paired, 3)
	assert.Equal(t, 3, res.PairedTotal)
	assert.Equal(t, "urn:pulumi:::app::aws:rds/instance:Instance::db", res.Paired[0].Key)
	assert.InDelta(t, 300.0, res.Paired[0].Delta, 1e-6)
	assert.InDelta(t, 300.0/675.0*100, res.Paired[0].SharePercent, 1e-6)
	assert.InDelta(t, 300.0/675.0*100, res.Paired[0].CumulativeSharePercent, 1e-6)
	assert.Equal(t, "44.4%", res.Paired[0].ShareDisplay)
	assert.Equal(t, "59.3%", res.Paired[1].CumulativeShareDisplay)

	assert.Equal(t, "urn:pulumi:::app::aws:ec2/instance:Instance::web", res.Paired[1].Key)
	assert.InDelta(t, 100.0, res.Paired[1].Delta, 1e-6)
	assert.InDelta(t, 400.0/675.0*100, res.Paired[1].CumulativeSharePercent, 1e-6)

	assert.Equal(t, "urn:pulumi:::app::pkg:mod:Parent$pkg:mod:Child::worker", res.Paired[2].Key)
	assert.InDelta(t, 50.0, res.Paired[2].Delta, 1e-6)
	assert.InDelta(t, 450.0/675.0*100, res.Paired[2].CumulativeSharePercent, 1e-6)

	require.Len(t, res.OnlyInA, 1)
	assert.Equal(t, "urn:pulumi:::app::aws:s3/bucket:Bucket::dev-only", res.OnlyInA[0].Key)
	require.Len(t, res.OnlyInB, 1)
	assert.Equal(t, "urn:pulumi:::app::aws:eks/cluster:Cluster::prod-only", res.OnlyInB[0].Key)
	assert.Empty(t, res.Unpriced)
	assert.Equal(t, 0, res.UnpricedTotal)
}

func TestCompareStacks_UnpricedExcludedFromGap(t *testing.T) {
	t.Parallel()

	a := []OverviewRow{
		compareProjectedRow(
			"urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			"aws:ec2/instance:Instance",
			100,
		),
		{
			URN:      "urn:pulumi:dev::app::aws:iam/role:Role::r1",
			Type:     "aws:iam/role:Role",
			Unpriced: []string{"Declined by plugin: free resource"},
		},
		compareProjectedRow(
			"urn:pulumi:dev::app::aws:rds/instance:Instance::half",
			"aws:rds/instance:Instance",
			200,
		),
	}
	b := []OverviewRow{
		compareProjectedRow(
			"urn:pulumi:prod::app::aws:ec2/instance:Instance::web",
			"aws:ec2/instance:Instance",
			150,
		),
		{URN: "urn:pulumi:prod::app::aws:iam/role:Role::r1", Type: "aws:iam/role:Role"},
		{
			URN:      "urn:pulumi:prod::app::aws:rds/instance:Instance::half",
			Type:     "aws:rds/instance:Instance",
			Unpriced: []string{"Declined by plugin: missing SKU"},
		},
		{URN: "urn:pulumi:prod::app::aws:lambda/function:Function::fn", Type: "aws:lambda/function:Function"},
	}

	res, err := CompareStacks(a, b, CompareOptions{StackA: "dev", StackB: "prod"})
	require.NoError(t, err)

	// Only "web" is priced on both stacks, so neither "r1", "half", nor "fn" enter the gap.
	require.NotNil(t, res.TotalA)
	require.NotNil(t, res.TotalB)
	require.NotNil(t, res.Gap)
	assert.InDelta(t, 100.0, *res.TotalA, 1e-6)
	assert.InDelta(t, 150.0, *res.TotalB, 1e-6)
	assert.InDelta(t, 50.0, *res.Gap, 1e-6)
	assert.Len(t, res.Paired, 1)

	assert.Equal(t, 3, res.UnpricedTotal)
	assert.Equal(t, 1, res.UnpricedCountA)
	assert.Equal(t, 3, res.UnpricedCountB)
	assert.Empty(t, res.OnlyInA)
	assert.Empty(t, res.OnlyInB, "an unpriced resource is listed once")
	sides := map[string]string{}
	for _, row := range res.Unpriced {
		sides[row.Type] = row.Side
	}
	assert.Equal(t, map[string]string{
		"aws:iam/role:Role":            "both",
		"aws:rds/instance:Instance":    "b",
		"aws:lambda/function:Function": "b",
	}, sides)
}

func TestCompareStacks_ZeroTotals(t *testing.T) {
	t.Parallel()

	res, err := CompareStacks(nil, nil, CompareOptions{StackA: "dev", StackB: "prod"})
	require.NoError(t, err)
	require.NotNil(t, res.TotalA)
	require.NotNil(t, res.TotalB)
	require.NotNil(t, res.Gap)
	assert.Nil(t, res.Ratio)
	assert.Equal(t, "n/a", res.RatioDisplay)
	assert.InDelta(t, 0, *res.TotalA, 0)
	assert.InDelta(t, 0, *res.TotalB, 0)
	assert.InDelta(t, 0, *res.Gap, 0)
}

func TestCompareStacks_TopAndThreshold(t *testing.T) {
	t.Parallel()

	a := []OverviewRow{
		compareProjectedRow("urn:pulumi:dev::app::t::big", "t", 10),
		compareProjectedRow("urn:pulumi:dev::app::t::med", "t", 10),
		compareProjectedRow("urn:pulumi:dev::app::t::small", "t", 10),
	}
	b := []OverviewRow{
		compareProjectedRow("urn:pulumi:prod::app::t::big", "t", 110),
		compareProjectedRow("urn:pulumi:prod::app::t::med", "t", 30),
		compareProjectedRow("urn:pulumi:prod::app::t::small", "t", 12),
	}

	res, err := CompareStacks(a, b, CompareOptions{
		StackA:    "dev",
		StackB:    "prod",
		Threshold: 5,
		Top:       1,
	})
	require.NoError(t, err)
	assert.Equal(t, 3, res.PairedTotal)
	assert.True(t, res.PairedTruncated)
	require.Len(t, res.Paired, 1)
	assert.Equal(t, "urn:pulumi:::app::t::big", res.Paired[0].Key)
	// Totals still reflect all priced resources.
	require.NotNil(t, res.Gap)
	assert.InDelta(t, 122.0, *res.Gap, 1e-6)
}

func TestCompareStacks_ThresholdAlone(t *testing.T) {
	t.Parallel()

	var a, b []OverviewRow
	for name, delta := range map[string]float64{"big": 100, "edge": 5, "small": 2} {
		a = append(a, compareProjectedRow("urn:pulumi:dev::app::t::"+name, "t", 10))
		b = append(b, compareProjectedRow("urn:pulumi:prod::app::t::"+name, "t", 10+delta))
	}
	res, err := CompareStacks(a, b, CompareOptions{StackA: "dev", StackB: "prod", Threshold: 5})
	require.NoError(t, err)
	require.Len(t, res.Paired, 2)
	assert.InDelta(t, 100, res.Paired[0].Delta, 1e-9)
	assert.InDelta(t, 5, res.Paired[1].Delta, 1e-9, "the threshold itself is kept")
	assert.InDelta(t, 107, *res.Gap, 1e-9)
}

func TestCompareStacks_CountsWhatOverviewCounts(t *testing.T) {
	t.Parallel()

	const node = "urn:pulumi:dev::app::t::node"
	live := compareProjectedRow(node+"/pod", "t", 40)
	live.ExpansionSource = ExpansionSourceLive
	failed := compareProjectedRow("urn:pulumi:dev::app::t::failed", "t", 0)
	failed.ProjectedError = &OverviewRowError{Message: "pricing timed out"}
	res, err := CompareStacks(
		[]OverviewRow{compareProjectedRow(node, "t", 100), live, failed},
		[]OverviewRow{
			compareProjectedRow("urn:pulumi:prod::app::t::node", "t", 250),
			compareProjectedRow("urn:pulumi:prod::app::t::extra", "t", 50),
		},
		CompareOptions{StackA: "dev", StackB: "prod"},
	)
	require.NoError(t, err)
	assert.InDelta(t, 100, *res.TotalA, 1e-9, "a live workload row repeats its cluster's cost")
	assert.InDelta(t, 200, *res.Gap, 1e-9)
	require.Len(t, res.Unpriced, 1)
	assert.Equal(t, "pricing timed out", res.Unpriced[0].Reason)
	require.Len(t, res.Paired, 1)
	assert.InDelta(t, 75, res.Paired[0].CumulativeSharePercent, 1e-9, "the other quarter is only in prod")
}

// TestCompareStacks_SkipsRowsWithNothingToPrice covers the rows Overview does
// not count as unpriced: Pulumi's own provider entries, a resource the preview
// deletes, and, for actual cost, one it has not created yet.
func TestCompareStacks_SkipsRowsWithNothingToPrice(t *testing.T) {
	t.Parallel()

	unpriced := func(name, typ string, status ResourceStatus) OverviewRow {
		return OverviewRow{URN: "urn:pulumi:dev::app::" + typ + "::" + name, Type: typ, Status: status}
	}
	provider := unpriced("default", "pulumi:providers:aws", StatusActive)
	deleting := unpriced("old", "t", StatusDeleting)
	creating := unpriced("new", "t", StatusCreating)
	for basis, want := range map[string]string{
		CompareBasisProjected: creating.URN,
		CompareBasisActual:    deleting.URN,
	} {
		res, err := CompareStacks([]OverviewRow{provider, deleting, creating}, nil,
			CompareOptions{StackA: "dev", StackB: "prod", Basis: basis})
		require.NoError(t, err)
		require.Len(t, res.Unpriced, 1, basis)
		assert.Equal(t, want, res.Unpriced[0].URNA, basis)
		assert.Equal(t, 1, res.UnpricedCountA, basis)
	}
}

func TestCompareStacks_OnlyInPutsALargeCreditFirst(t *testing.T) {
	t.Parallel()

	res, err := CompareStacks([]OverviewRow{
		compareActualRow("urn:pulumi:dev::app::t::small", "t", 1),
		compareActualRow(
			"urn:pulumi:dev::app::aws:rds/instance:Instance::credit",
			"aws:rds/instance:Instance",
			-400,
		),
	}, nil, CompareOptions{StackA: "dev", StackB: "prod", Basis: CompareBasisActual})
	require.NoError(t, err)
	require.Len(t, res.OnlyInA, 2)
	assert.InDelta(t, -400, res.OnlyInA[0].Cost, 1e-9)
}

func TestCompareStacks_ActualBasis(t *testing.T) {
	t.Parallel()

	a := []OverviewRow{compareActualRow("urn:pulumi:dev::app::t::web", "t", 42.5)}
	b := []OverviewRow{compareActualRow("urn:pulumi:prod::app::t::web", "t", 85.0)}

	res, err := CompareStacks(a, b, CompareOptions{
		StackA: "dev",
		StackB: "prod",
		Basis:  CompareBasisActual,
		From:   "2026-01-01",
		To:     "2026-02-01",
	})
	require.NoError(t, err)
	assert.Equal(t, CompareBasisActual, res.Basis)
	assert.Equal(t, "2026-01-01", res.From)
	assert.Equal(t, "2026-02-01", res.To)
	require.NotNil(t, res.TotalA)
	require.NotNil(t, res.TotalB)
	assert.InDelta(t, 42.5, *res.TotalA, 1e-6)
	assert.InDelta(t, 85.0, *res.TotalB, 1e-6)
	assert.Equal(t, "2.00x", res.RatioDisplay)
}

func TestCompareStacks_MarksEstimates(t *testing.T) {
	t.Parallel()

	const typ = "aws:ec2/instance:Instance"
	row := func(stack, name string, mtd float64, estimated bool) OverviewRow {
		r := compareActualRow("urn:pulumi:"+stack+"::app::"+typ+"::"+name, typ, mtd)
		r.actualFromEstimate = estimated
		return r
	}
	a := []OverviewRow{row("dev", "web", 10, true), row("dev", "db", 5, false)}
	b := []OverviewRow{row("prod", "web", 30, false), row("prod", "db", 6, true), row("prod", "cache", 2, true)}

	got, err := CompareStacks(a, b, CompareOptions{StackA: "dev", StackB: "prod", Basis: CompareBasisActual})
	require.NoError(t, err)
	require.Len(t, got.Paired, 2)
	assert.True(t, got.Paired[0].EstimatedA)
	assert.False(t, got.Paired[0].EstimatedB)
	assert.Equal(t, "$10.00*", got.Paired[0].CostADisplay)
	assert.Equal(t, "$30.00", got.Paired[0].CostBDisplay)
	assert.Equal(t, "$5.00", got.Paired[1].CostADisplay)
	assert.True(t, got.Paired[1].EstimatedB)
	assert.Equal(t, "$6.00*", got.Paired[1].CostBDisplay)
	require.Len(t, got.OnlyInB, 1)
	assert.True(t, got.OnlyInB[0].Estimated)
	assert.Equal(t, "$2.00*", got.OnlyInB[0].CostDisplay)
	assert.Equal(t, "$15.00*", got.TotalADisplay)
	assert.Equal(t, "$38.00*", got.TotalBDisplay)
	assert.NotEmpty(t, got.EstimateNote)

	for _, rows := range [][]OverviewRow{a, b} {
		for i := range rows {
			rows[i].ProjectedCost = &ProjectedCostData{MonthlyCost: 7, Currency: "USD"}
		}
	}
	got, err = CompareStacks(a, b, CompareOptions{StackA: "dev", StackB: "prod"})
	require.NoError(t, err)
	assert.Equal(t, "$14.00", got.TotalADisplay)
	assert.Empty(t, got.EstimateNote, "a projected price is never an actual-cost estimate")
}
