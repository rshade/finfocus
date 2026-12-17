package writers_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
	"github.com/rshade/finfocus/internal/writers"
	"github.com/rshade/finfocus/pkg/version"
)

func TestCostValueRoundingAndJSON(t *testing.T) {
	t.Parallel()

	zero := writers.NewPricedCost(-0.0001)
	require.NoError(t, zero.Validate())
	raw, err := json.Marshal(zero)
	require.NoError(t, err)
	assert.Equal(t, "0", string(raw))

	rounded := writers.NewPricedCost(12.345)
	raw, err = json.Marshal(rounded)
	require.NoError(t, err)
	assert.Equal(t, "12.35", string(raw))

	noData := writers.NoCostData()
	require.NoError(t, noData.Validate())
	raw, err = json.Marshal(noData)
	require.NoError(t, err)
	assert.Equal(t, `"no_cost_data"`, string(raw))

	errData := writers.CostDataError()
	require.NoError(t, errData.Validate())
	raw, err = json.Marshal(errData)
	require.NoError(t, err)
	assert.Equal(t, `"no_cost_data:error"`, string(raw))

	for _, invalid := range []writers.CostValue{
		writers.NewPricedCost(math.NaN()),
		writers.NewPricedCost(math.Inf(1)),
		writers.NewPricedCost(-0.01),
		{Kind: writers.CostValuePriced, Amount: nil},
	} {
		require.Error(t, invalid.Validate())
	}
}

func TestBuildPublicationOverviewParityAndWhitelist(t *testing.T) {
	t.Parallel()

	loc := &sourcepos.Location{File: "infra/main.go", Line: 42}
	rows := []engine.OverviewRow{
		{
			URN:        "urn:pulumi:dev::app::aws:ec2/instance:Instance::web",
			Type:       "aws:ec2/instance:Instance",
			ResourceID: "i-secret-id-012345",
			Status:     engine.StatusActive,
			Properties: map[string]any{"userData": "SECRET_CREDENTIAL_VALUE", "instanceType": "t3.micro"},
			ProjectedProperties: map[string]any{
				"secretEnv": "SUPER_SECRET_PASSWORD",
			},
			ActualCost:    &engine.ActualCostData{MTDCost: 1.654, Currency: "USD", Period: validUTCRange()},
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 73.004, Currency: "USD"},
			Recommendations: []engine.Recommendation{
				{ResourceID: "i-secret-id-012345", Description: "secret recommendation note"},
			},
			Warnings:      []engine.OverviewWarning{engine.WarnDrift},
			PropertyDiffs: []engine.PropertyDiff{{Key: "token", OldValue: "SECRET_OLD", NewValue: "SECRET_NEW"}},
			Location:      loc,
		},
		{
			// HasError must take precedence even when a cost pointer is present.
			URN:           "urn:pulumi:dev::app::aws:ec2/eip:Eip::nat",
			Type:          "aws:ec2/eip:Eip",
			Status:        engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 5.0, Currency: "USD"},
			Error: &engine.OverviewRowError{
				URN:       "urn:pulumi:dev::app::aws:ec2/eip:Eip::nat",
				ErrorType: engine.ErrorTypeNetwork,
				Message:   "SENSITIVE_ERROR_MESSAGE_BODY",
			},
		},
		{
			URN:                    "urn:pulumi:dev::app::aws:ec2/routeTable:RouteTable::rt",
			Type:                   "aws:ec2/routeTable:RouteTable",
			Status:                 engine.StatusActive,
			ProjectedPricingFailed: true,
		},
		{
			URN:    "urn:pulumi:dev::app::pulumi:pulumi:Stack::app-dev",
			Type:   "pulumi:pulumi:Stack",
			Status: engine.StatusActive,
		},
		{
			URN:             "urn:pulumi:dev::app::k8s:core/v1:Pod::live-split",
			Type:            "k8s:core/v1:Pod",
			Status:          engine.StatusActive,
			ExpansionSource: engine.ExpansionSourceLive,
			ProjectedCost:   &engine.ProjectedCostData{MonthlyCost: 999.0, Currency: "USD"},
		},
		{
			URN:             "urn:pulumi:dev::app::k8s:apps/v1:Deployment::declared-workload",
			Type:            "k8s:apps/v1:Deployment",
			Status:          engine.StatusActive,
			ExpansionSource: engine.ExpansionSourceProjected,
			ProjectedCost:   &engine.ProjectedCostData{MonthlyCost: 100.61, Currency: "USD"},
		},
	}

	overview := engine.ComputeOverviewResult(rows, 1)
	localTZ := time.FixedZone("CST", -6*3600)
	generated := time.Date(2026, 12, 1, 12, 30, 0, 0, localTZ)
	period := engine.DateRange{
		Start: time.Date(2026, 12, 1, 0, 0, 0, 0, localTZ),
		End:   time.Date(2026, 12, 1, 12, 30, 0, 0, localTZ),
	}

	pub, err := writers.BuildPublication(writers.PublicationInput{
		Org:             "myorg",
		Project:         "app",
		Stack:           "dev",
		StackVersion:    42,
		GeneratedAt:     generated,
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "prod",
		Period:          period,
		Overview:        overview,
	})
	require.NoError(t, err)

	assert.Equal(t, time.UTC, pub.GeneratedAt.Location())
	assert.Equal(t, time.UTC, pub.Period.Start.Location())
	assert.Equal(t, time.UTC, pub.Period.End.Location())
	assert.Equal(t, "USD", pub.Currency)
	require.NotNil(t, pub.ProjectedTotal)
	assert.InDelta(t, 173.61, *pub.ProjectedTotal, 1e-9)
	require.NotNil(t, pub.MTDTotal)
	assert.InDelta(t, 1.65, *pub.MTDTotal, 1e-9)
	assert.Equal(t, overview.Summary.ProjectedCoverage, pub.ProjectedCoverage)
	assert.Equal(t, overview.Summary.ActualCoverage, pub.ActualCoverage)
	assert.Equal(t, 2, pub.ProjectedCoverage.Priced)
	assert.Equal(t, 2, pub.ProjectedCoverage.Unpriced)

	// 5 deployed rows (ExpansionSourceLive excluded, ExpansionSourceProjected and Stack retained), sorted by URN.
	require.Len(t, pub.Resources, 5)
	for i := 1; i < len(pub.Resources); i++ {
		assert.Less(t, pub.Resources[i-1].URN, pub.Resources[i].URN)
	}

	byURN := map[string]writers.ResourceEntry{}
	for _, r := range pub.Resources {
		byURN[r.URN] = r
	}
	assert.NotContains(t, byURN, "urn:pulumi:dev::app::k8s:core/v1:Pod::live-split")
	assert.Contains(t, byURN, "urn:pulumi:dev::app::k8s:apps/v1:Deployment::declared-workload")
	assert.Contains(t, byURN, "urn:pulumi:dev::app::pulumi:pulumi:Stack::app-dev")

	eip := byURN["urn:pulumi:dev::app::aws:ec2/eip:Eip::nat"]
	assert.Equal(t, writers.CostValueError, eip.Projected.Kind)
	assert.Equal(t, writers.CostValueError, eip.MTD.Kind)

	rt := byURN["urn:pulumi:dev::app::aws:ec2/routeTable:RouteTable::rt"]
	assert.Equal(t, writers.CostValueError, rt.Projected.Kind)
	assert.Equal(t, writers.CostValueNoData, rt.MTD.Kind)

	stackRow := byURN["urn:pulumi:dev::app::pulumi:pulumi:Stack::app-dev"]
	assert.Equal(t, writers.CostValueNoData, stackRow.Projected.Kind)
	assert.Equal(t, writers.CostValueNoData, stackRow.MTD.Kind)

	// FR-013 whitelist check on serialized JSON.
	raw, err := json.Marshal(pub)
	require.NoError(t, err)
	serialized := string(raw)
	for _, forbidden := range []string{
		"i-secret-id-012345",
		"SECRET_CREDENTIAL_VALUE",
		"SUPER_SECRET_PASSWORD",
		"secret recommendation note",
		"SECRET_OLD",
		"SECRET_NEW",
		"SENSITIVE_ERROR_MESSAGE_BODY",
		"infra/main.go",
		"t3.micro",
	} {
		assert.NotContains(t, serialized, forbidden)
	}
}

func TestBuildPublication_FailedLookupMarksOnlyItsBasis(t *testing.T) {
	t.Parallel()

	actualFailure := &engine.OverviewRowError{
		URN: "urn:a", ErrorType: engine.ErrorTypeNetwork, Message: "billing down",
	}
	projectedFailure := &engine.OverviewRowError{
		URN: "urn:c", ErrorType: engine.ErrorTypeNetwork, Message: "pricing down",
	}
	rows := []engine.OverviewRow{
		{
			URN: "urn:a", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 40, Currency: "USD"},
			ActualError:   actualFailure,
			Error:         actualFailure,
		},
		{
			URN: "urn:b", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ActualCost:    &engine.ActualCostData{MTDCost: 2, Currency: "USD", Period: validUTCRange()},
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 5, Currency: "USD"},
		},
		{
			URN: "urn:c", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ActualCost:     &engine.ActualCostData{MTDCost: 3, Currency: "USD", Period: validUTCRange()},
			ProjectedError: projectedFailure,
			Error:          projectedFailure,
		},
	}

	pub, err := writers.BuildPublication(writers.PublicationInput{
		Org:             "o",
		Project:         "p",
		Stack:           "s",
		StackVersion:    3,
		GeneratedAt:     time.Now().UTC(),
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "default",
		Period:          validUTCRange(),
		Overview:        engine.ComputeOverviewResult(rows, 1),
	})
	require.NoError(t, err)

	byURN := map[string]writers.ResourceEntry{}
	for _, r := range pub.Resources {
		byURN[r.URN] = r
	}

	a := byURN["urn:a"]
	assert.Equal(t, writers.CostValuePriced, a.Projected.Kind)
	require.NotNil(t, a.Projected.Amount)
	assert.InDelta(t, 40.0, *a.Projected.Amount, 1e-9)
	assert.Equal(t, writers.CostValueError, a.MTD.Kind)

	c := byURN["urn:c"]
	assert.Equal(t, writers.CostValueError, c.Projected.Kind)
	assert.Equal(t, writers.CostValuePriced, c.MTD.Kind)
	require.NotNil(t, c.MTD.Amount)
	assert.InDelta(t, 3.0, *c.MTD.Amount, 1e-9)

	require.NotNil(t, pub.ProjectedTotal)
	assert.InDelta(t, 45.0, *pub.ProjectedTotal, 1e-9)
	require.NotNil(t, pub.MTDTotal)
	assert.InDelta(t, 5.0, *pub.MTDTotal, 1e-9)

	var projectedSum, mtdSum float64
	for _, r := range pub.Resources {
		if r.Projected.Kind == writers.CostValuePriced {
			projectedSum += *r.Projected.Amount
		}
		if r.MTD.Kind == writers.CostValuePriced {
			mtdSum += *r.MTD.Amount
		}
	}
	assert.InDelta(t, *pub.ProjectedTotal, projectedSum, 1e-9)
	assert.InDelta(t, *pub.MTDTotal, mtdSum, 1e-9)
}

func TestBuildPublication_CarriesProjectedBasis(t *testing.T) {
	t.Parallel()

	rows := []engine.OverviewRow{
		{
			URN: "urn:billed", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 40, Currency: "USD", Basis: "billed"},
		},
		{
			URN: "urn:list", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 5, Currency: "USD", Basis: "list"},
		},
	}

	pub, err := writers.BuildPublication(writers.PublicationInput{
		Org:             "o",
		Project:         "p",
		Stack:           "s",
		StackVersion:    3,
		GeneratedAt:     time.Now().UTC(),
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "default",
		ProjectedBasis:  "billed",
		Period:          validUTCRange(),
		Overview:        engine.ComputeOverviewResult(rows, 1),
	})
	require.NoError(t, err)

	assert.Equal(t, "billed", pub.ProjectedBasis)
	basisByURN := map[string]string{}
	for _, r := range pub.Resources {
		basisByURN[r.URN] = r.ProjectedBasis
	}
	assert.Equal(t, map[string]string{"urn:billed": "billed", "urn:list": "list"}, basisByURN)
}

func TestBuildPublication_EffectiveBasisIsWhatThePricedRowsHold(t *testing.T) {
	t.Parallel()

	row := func(urn, basis string) engine.OverviewRow {
		return engine.OverviewRow{
			URN: urn, Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			ProjectedCost: &engine.ProjectedCostData{MonthlyCost: 10, Currency: "USD", Basis: basis},
		}
	}
	tests := []struct {
		name      string
		rows      []engine.OverviewRow
		effective string
		note      string
	}{
		{"all billed", []engine.OverviewRow{row("a", "billed"), row("b", "billed")}, "billed", ""},
		{"billed and list", []engine.OverviewRow{row("a", "billed"), row("b", "list"), row("c", "list")}, "mixed",
			"Total mixes bases: 1 billed, 2 list price."},
		{"all list", []engine.OverviewRow{row("a", "list")}, "list", ""},
		{
			"billed requested, all fell back to list",
			[]engine.OverviewRow{row("a", "list"), row("b", "list")}, "list", "",
		},
		{"an unlabeled amount counts as list price", []engine.OverviewRow{row("a", ""), row("b", "billed")}, "mixed",
			"Total mixes bases: 1 billed, 1 list price."},
		{"no priced row", []engine.OverviewRow{{
			URN: "z", Type: "aws:s3/bucket:Bucket", Status: engine.StatusActive,
		}}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pub, err := writers.BuildPublication(writers.PublicationInput{
				Org: "o", Project: "p", Stack: "s", StackVersion: 1, GeneratedAt: time.Now().UTC(),
				FinFocusVersion: version.Version("0.5.11"), UsageProfile: "default", ProjectedBasis: "billed",
				Period: validUTCRange(), Overview: engine.ComputeOverviewResult(tt.rows, 1),
			})
			require.NoError(t, err)
			assert.Equal(t, "billed", pub.ProjectedBasis, "the requested mode is kept")
			assert.Equal(t, tt.effective, pub.EffectiveBasis)
			assert.Equal(t, tt.note, pub.BasisNote)
		})
	}
}

func TestBuildPublicationTotalsUnavailableVsEmptyStack(t *testing.T) {
	t.Parallel()

	t.Run("all unpriced cloud resources yield nil totals", func(t *testing.T) {
		t.Parallel()
		rows := []engine.OverviewRow{
			{URN: "urn:a", Type: "aws:s3/bucket:Bucket", Status: engine.StatusActive},
		}
		pub, err := writers.BuildPublication(writers.PublicationInput{
			Org:             "o",
			Project:         "p",
			Stack:           "s",
			StackVersion:    1,
			GeneratedAt:     time.Now().UTC(),
			FinFocusVersion: version.Version("0.5.11"),
			UsageProfile:    "default",
			Period:          validUTCRange(),
			Overview:        engine.ComputeOverviewResult(rows, 1),
		})
		require.NoError(t, err)
		assert.Nil(t, pub.ProjectedTotal)
		assert.Nil(t, pub.MTDTotal)
		assert.Equal(t, "USD", pub.Currency)
	})

	t.Run("empty destroyed stack yields zero totals", func(t *testing.T) {
		t.Parallel()
		rows := []engine.OverviewRow{
			{URN: "urn:stack", Type: "pulumi:pulumi:Stack", Status: engine.StatusActive},
		}
		pub, err := writers.BuildPublication(writers.PublicationInput{
			Org:             "o",
			Project:         "p",
			Stack:           "s",
			StackVersion:    2,
			GeneratedAt:     time.Now().UTC(),
			FinFocusVersion: version.Version("0.5.11"),
			UsageProfile:    "default",
			Period:          validUTCRange(),
			Overview:        engine.ComputeOverviewResult(rows, 1),
		})
		require.NoError(t, err)
		require.NotNil(t, pub.ProjectedTotal)
		require.NotNil(t, pub.MTDTotal)
		assert.InDelta(t, 0.0, *pub.ProjectedTotal, 1e-9)
		assert.InDelta(t, 0.0, *pub.MTDTotal, 1e-9)
		assert.Equal(t, "USD", pub.Currency)
	})
}

func TestBuildPublicationValidationErrors(t *testing.T) {
	t.Parallel()

	base := writers.PublicationInput{
		Org:             "o",
		Project:         "p",
		Stack:           "s",
		StackVersion:    1,
		GeneratedAt:     time.Now().UTC(),
		FinFocusVersion: version.Version("0.5.11"),
		UsageProfile:    "default",
		Period:          validUTCRange(),
		Overview:        engine.ComputeOverviewResult(nil, 1),
	}
	_, err := writers.BuildPublication(base)
	require.NoError(t, err)

	tests := []struct {
		name   string
		mutate func(*writers.PublicationInput)
		want   error
	}{
		{
			"mixed currencies",
			func(in *writers.PublicationInput) { in.Overview.Summary.MixedCurrencies = true },
			engine.ErrMixedCurrencies,
		},
		{
			"blank currency",
			func(in *writers.PublicationInput) { in.Overview.Summary.Currency = " " },
			writers.ErrInvalidPublication,
		},
		{
			"blank usage profile",
			func(in *writers.PublicationInput) { in.UsageProfile = "" },
			writers.ErrInvalidPublication,
		},
		{
			"invalid period",
			func(in *writers.PublicationInput) { in.Period = engine.DateRange{} },
			writers.ErrInvalidPublication,
		},
		{"missing org", func(in *writers.PublicationInput) { in.Org = "" }, writers.ErrInvalidPublication},
		{
			"negative stack version",
			func(in *writers.PublicationInput) { in.StackVersion = -1 },
			writers.ErrInvalidPublication,
		},
		{
			"missing generated time",
			func(in *writers.PublicationInput) { in.GeneratedAt = time.Time{} },
			writers.ErrInvalidPublication,
		},
		{
			"empty finfocus version",
			func(in *writers.PublicationInput) { in.FinFocusVersion = "" },
			writers.ErrInvalidPublication,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := base
			tc.mutate(&in)
			_, gotErr := writers.BuildPublication(in)
			require.ErrorIs(t, gotErr, tc.want)
		})
	}
}

func TestCostValueUnmarshalAndWriteResultHelpers(t *testing.T) {
	t.Parallel()

	var cv writers.CostValue
	require.NoError(t, json.Unmarshal([]byte(`42.556`), &cv))
	assert.Equal(t, writers.CostValuePriced, cv.Kind)
	require.NotNil(t, cv.Amount)
	assert.InDelta(t, 42.56, *cv.Amount, 1e-9)

	require.NoError(t, json.Unmarshal([]byte(`"no_cost_data"`), &cv))
	assert.Equal(t, writers.CostValueNoData, cv.Kind)
	assert.Nil(t, cv.Amount)

	require.NoError(t, json.Unmarshal([]byte(`"no_cost_data:error"`), &cv))
	assert.Equal(t, writers.CostValueError, cv.Kind)
	assert.Nil(t, cv.Amount)

	for _, bad := range []string{`-1`, `"priced"`, `"bogus"`, `{}`} {
		require.Error(t, json.Unmarshal([]byte(bad), &cv), bad)
	}

	pub := writers.Publication{Org: "o", Project: "p", Stack: "s"}
	assert.Equal(t, "o/p/s", pub.StackPath())

	res := writers.WriteResult{
		Outcomes: []writers.WriteOutcome{
			{Target: "finfocus:projected", Status: writers.OutcomeWritten},
		},
	}
	assert.False(t, res.HasFailures())
	res.Outcomes = append(res.Outcomes, writers.WriteOutcome{
		Target: "finfocus:mtd",
		Status: writers.OutcomeFailed,
	})
	assert.True(t, res.HasFailures())
}

func validUTCRange() engine.DateRange {
	return engine.DateRange{
		Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	}
}
