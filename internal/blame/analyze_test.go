package blame

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/sourcepos"
)

func pointsFor(urn string, from int, amounts ...float64) []history.DailyPoint {
	points := billed(from, amounts...)
	for i := range points {
		points[i].ResourceID = urn
	}
	return points
}

func step(urn string, before, after float64) []history.DailyPoint {
	return pointsFor(urn, 15, before, before, before, before, before, after)
}

func input(points []history.DailyPoint, urns ...string) Input {
	in := Input{
		Query: testQuery(nil), Now: scoreNow(), Stack: "org/demo/dev", Daily: points,
		Availability: AvailabilityStatus{DailySource: SourceStored, DeploymentHistory: SourcePulumiCloud},
	}
	for _, urn := range urns {
		in.Targets = append(in.Targets, Target{URN: urn, Type: "aws:x/y:Z"})
	}
	return in
}

func join(series ...[]history.DailyPoint) []history.DailyPoint {
	var all []history.DailyPoint
	for _, points := range series {
		all = append(all, points...)
	}
	return all
}

func causeURNs(inflection SpendInflection) []string {
	urns := make([]string, 0, len(inflection.Causes))
	for _, cause := range inflection.Causes {
		urns = append(urns, cause.URN)
	}
	return urns
}

func TestAnalyzeEmptyReport(t *testing.T) {
	t.Parallel()
	report := Analyze(input(nil, "a", "b"))
	assert.Equal(t, 2, report.Considered)
	assert.Equal(t, "org/demo/dev", report.Stack)
	assert.Equal(t, engine.DateRange{Start: dec(20), End: dec(27).Add(-time.Second)}, report.Window)
	assert.EqualValues(t, 172800, report.CorrelationWindowSeconds)
	assert.Equal(t, "2026-12-26", report.Availability.SettledThrough)
	assert.Empty(t, report.Currency)
	assert.Empty(t, report.Availability.Notes)
	encoded, err := json.Marshal(report)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"inflections":[]`)
}

func TestAnalyzeOrdersAndSums(t *testing.T) {
	t.Parallel()
	report := Analyze(input(join(
		step("b", 10, 20), step("c", 10, 40), step("a", 10, 20),
		pointsFor("d", 15, 10, 10, 10, 10, 10, 10, 25),
		pointsFor("skipped", 15, 10, 10, 10, 10, 10, 99),
	), "a", "b", "c", "d"))
	require.Len(t, report.Inflections, 2)
	assert.Equal(t, "2026-12-21", report.Inflections[0].Date, "newest first")
	first := report.Inflections[1]
	assert.Equal(t, "2026-12-20", first.Date)
	assert.Equal(t, []string{"c", "a", "b"}, causeURNs(first))
	assert.InDelta(t, 50, first.DailyDelta, 1e-9)
	assert.InDelta(t, 50*730.0/24, first.MonthlyDelta, 1e-9)
	assert.Equal(t, "USD", first.Currency)
	assert.Equal(t, "USD", report.Currency)
	cause := first.Causes[0]
	assert.Equal(t, "aws:x/y:Z", cause.ResourceType)
	assert.Equal(t, history.DailyProvenanceBilled, cause.Provenance)
	assert.InDelta(t, 30*730.0/24, cause.MonthlyDelta, 1e-9)
	require.NotNil(t, cause.PercentChange)
	assert.InDelta(t, 300, *cause.PercentChange, 1e-9)
	require.NotNil(t, cause.SharePercent)
	assert.InDelta(t, 60, *cause.SharePercent, 1e-9)
}

func TestAnalyzeShares(t *testing.T) {
	t.Parallel()
	mixed := Analyze(input(join(step("a", 10, 30), step("b", 10, 20), step("c", 10, 5)), "a", "b", "c"))
	causes := mixed.Inflections[0].Causes
	require.Len(t, causes, 3)
	assert.InDelta(t, 100*20.0/30, *causes[0].SharePercent, 1e-9, "a share of the increases only")
	assert.InDelta(t, 100, *causes[2].SharePercent, 1e-9)

	netZero := Analyze(input(join(step("a", 10, 15), step("b", 10, 5)), "a", "b"))
	for _, cause := range netZero.Inflections[0].Causes {
		assert.Nil(t, cause.SharePercent)
	}
}

func TestAnalyzeNewResourceHasNoPercent(t *testing.T) {
	t.Parallel()
	in := input(pointsFor("a", 22, 30, 30), "a")
	in.Targets[0].Created = dec(22).Add(time.Hour)
	report := Analyze(in)
	require.Len(t, report.Inflections, 1)
	cause := report.Inflections[0].Causes[0]
	assert.Nil(t, cause.PercentChange)
	assert.Nil(t, cause.BaselineWindow)
	assert.Equal(t, ReasonNoDeployment, cause.UnattributedReason)
}

func TestAnalyzeURNLimitsTheTargets(t *testing.T) {
	t.Parallel()
	in := input(join(step("a", 10, 20), step("b", 10, 20)), "a", "b", "a")
	assert.Equal(t, 2, Analyze(in).Considered, "a repeated target counts once")
	in.Query.URN = "b"
	report := Analyze(in)
	assert.Equal(t, 1, report.Considered)
	assert.Equal(t, []string{"b"}, causeURNs(report.Inflections[0]))
}

func TestAnalyzeWindowEnd(t *testing.T) {
	t.Parallel()
	settled, complete := dec(27).Add(-time.Second), dec(29).Add(-time.Second)
	in := input(estimated(20, 5, 5, 5, 5, 5, 5), testURN)
	assert.Equal(t, complete, Analyze(in).Window.End)
	in.Query.ToExplicit = true
	assert.Equal(t, settled, Analyze(in).Window.End)
	assert.Equal(t, settled, Analyze(input(billed(15, 5, 5, 5, 5, 5, 5), testURN)).Window.End)
	assert.Equal(t, settled, Analyze(input(estimated(25, 5), testURN)).Window.End, "nothing was scored")
}

func TestAnalyzeNotesTheSettledCutoff(t *testing.T) {
	t.Parallel()
	past := func(points []history.DailyPoint) Report {
		in := input(points, testURN)
		in.Availability.Notes = []string{"earlier note"}
		in.Query.From, in.Query.To, in.Query.ToExplicit = dec(27), dec(29).Add(-time.Second), true
		return Analyze(in)
	}
	report := past(billed(15, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 50))
	assert.Empty(t, report.Inflections)
	require.Len(t, report.Availability.Notes, 2)
	assert.Contains(t, report.Availability.Notes[1], "2026-12-26")
	assert.Len(t, past(nil).Availability.Notes, 2)
	assert.Len(t, past(estimated(20, 5, 5, 5, 5, 5, 5, 5, 5)).Availability.Notes, 1, "an estimate does not post late")
}

func TestAnalyzeNotesBillsThatEndBeforeTheWindow(t *testing.T) {
	t.Parallel()
	estimates := estimated(20, 5, 5, 5, 5, 5, 5)
	for i := range estimates {
		estimates[i].ResourceID = "estimated"
	}
	mixed := Analyze(input(append(billed(15, 5, 5, 5, 5, 5, 5), estimates...), testURN, "estimated"))
	assert.Equal(t, dec(29).Add(-time.Second), mixed.Window.End)
	require.Len(t, mixed.Availability.Notes, 1)
	assert.Contains(t, mixed.Availability.Notes[0], "Bills after 2026-12-26 are still posting")
	assert.Empty(t, Analyze(input(estimates, "estimated")).Availability.Notes)
	assert.Empty(t, Analyze(input(billed(15, 5, 5, 5, 5, 5, 5), testURN)).Availability.Notes)
}

func TestAnalyzeDirectCauseAndSharedLocation(t *testing.T) {
	t.Parallel()
	in := input(step("a", 10, 20), "a")
	in.Deployments = []Deployment{
		update(47, dec(19), changes{"a": skuChange("a")}), update(48, dec(20), changes{"a": skuChange("a")}),
	}
	in.Locations = map[string]sourcepos.Location{
		"a": {File: "infra/db.ts", Line: 47, Column: 18}, "z": {File: "infra/db.ts", Line: 47, Column: 2},
		"m": {File: "infra/db.ts", Line: 47}, "n": {File: "infra/db.ts", Line: 48},
	}
	cause := Analyze(in).Inflections[0].Causes[0]
	assert.Equal(t, Direct, cause.Classification)
	assert.Equal(t, OperationUpdate, cause.Operation)
	assert.Equal(t, 48, cause.PrimaryUpdate.Version)
	assert.Equal(t, []int{47}, versions(cause.CandidateUpdates))
	assert.Equal(t, []PricingTransition{{Field: FieldSKU, Before: "small", After: "large"}}, cause.Transitions)
	assert.Equal(t, &DeclarationSite{
		File: "infra/db.ts", Line: 47, Column: 18, SharedCount: 3, SharedURNs: []string{"a", "m", "z"},
	}, cause.Location)

	in.Locations = map[string]sourcepos.Location{"a": {File: "infra/db.ts", Line: 47}}
	assert.Zero(t, Analyze(in).Inflections[0].Causes[0].Location.SharedCount)
	in.Locations = nil
	assert.Nil(t, Analyze(in).Inflections[0].Causes[0].Location)
}

func TestAnalyzeDeletedResource(t *testing.T) {
	t.Parallel()
	in := input(pointsFor("gone", 18, 30, 30, 30, 30), "gone")
	in.Deployments = []Deployment{update(9, dec(21).Add(time.Hour), changes{"gone": {
		Operation: OperationDelete, BeforeSKU: "large",
	}})}
	report := Analyze(in)
	require.Len(t, report.Inflections, 1)
	assert.Equal(t, "2026-12-22", report.Inflections[0].Date)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, Direct, cause.Classification)
	assert.Equal(t, OperationDelete, cause.Operation)
	assert.InDelta(t, -30, cause.DailyDelta, 0)
	assert.InDelta(t, -100, *cause.PercentChange, 0)
}

func natInput(t *testing.T) (Input, stackFixture) {
	t.Helper()
	fixture := loadFixture(t, "nat_private_subnet")
	nat := fixture.urns["nat-main"]
	in := input(step(nat, 4, 18), nat)
	in.Graph, in.Costs = fixture.graph, fixture.costs
	return in, fixture
}

func TestAnalyzeIndirectCause(t *testing.T) {
	t.Parallel()
	in, fixture := natInput(t)
	worker, mailer, web := fixture.urns["worker-svc"], fixture.urns["mailer-svc"], fixture.urns["public-web"]
	in.Locations = map[string]sourcepos.Location{
		worker: {File: "infra/workers.ts", Line: 112}, mailer: {File: "infra/workers.ts", Line: 112},
	}
	scaled := ResourceChangeSummary{Operation: OperationUpdate, ChangedInputs: []string{"desiredCount"}}
	in.Deployments = []Deployment{
		failed(49, dec(20).Add(time.Hour)),
		update(48, dec(20), changes{worker: scaled, mailer: {Operation: OperationCreate}, web: skuChange(web)}),
		update(47, dec(19), changes{worker: skuChange(worker)}),
	}
	report := Analyze(in)
	assert.True(t, report.Availability.DependencyGraph)
	cause := report.Inflections[0].Causes[0]
	assert.Equal(t, Indirect, cause.Classification)
	assert.Nil(t, cause.PrimaryUpdate)
	assert.Empty(t, cause.UnattributedReason)
	assert.Equal(t, []int{49}, versions(cause.CandidateUpdates))
	require.Len(t, cause.IndirectDrivers, 2, "the public instance shares only the VPC")
	assert.Equal(t, mailer, cause.IndirectDrivers[0].URN)
	driver := cause.IndirectDrivers[1]
	assert.Equal(t, worker, driver.URN)
	assert.Equal(t, "aws:ecs/service:Service", driver.ResourceType)
	assert.Equal(t, 48, driver.Update.Version, "the driver's most recent change")
	assert.Equal(t, []string{"desiredCount"}, driver.ChangedInputs)
	assert.Equal(t, 5, driver.Hops)
	assert.Len(t, driver.Path, 6)
	assert.Equal(t, "priv-rta priv-route", names(driver.ConnectorURNs))
	assert.False(t, driver.Reverse)
	assert.Equal(t, 2, driver.Location.SharedCount)
}

func TestAnalyzeDirectWinsOverNeighbor(t *testing.T) {
	t.Parallel()
	in, fixture := natInput(t)
	nat, worker := fixture.urns["nat-main"], fixture.urns["worker-svc"]
	in.Deployments = []Deployment{
		update(48, dec(20), changes{worker: skuChange(worker)}), update(47, dec(19), changes{nat: skuChange(nat)}),
	}
	cause := Analyze(in).Inflections[0].Causes[0]
	assert.Equal(t, Direct, cause.Classification)
	assert.Empty(t, cause.IndirectDrivers)
}

func TestAnalyzeFallsBackToUnattributed(t *testing.T) {
	t.Parallel()
	in, fixture := natInput(t)
	worker, web := fixture.urns["worker-svc"], fixture.urns["public-web"]
	in.Deployments = []Deployment{update(48, dec(20), changes{web: skuChange(web)})}
	cause := Analyze(in).Inflections[0].Causes[0]
	assert.Equal(t, Unattributed, cause.Classification)
	assert.Equal(t, ReasonNoDeployment, cause.UnattributedReason)

	partial := failed(49, dec(20))
	partial.Changes = changes{worker: skuChange(worker)}
	in.Deployments = []Deployment{partial}
	cause = Analyze(in).Inflections[0].Causes[0]
	assert.Equal(t, Unattributed, cause.Classification)
	assert.Empty(t, cause.IndirectDrivers)
	assert.Equal(t, ReasonUnverifiedUpdate, cause.UnattributedReason)
}

func TestAnalyzeReverseDriver(t *testing.T) {
	t.Parallel()
	fixture := loadFixture(t, "bucket_object")
	object, bucket := fixture.urns["demo-file"], fixture.urns["demo-bucket"]
	in := input(step(object, 4, 18), object)
	in.Graph = fixture.graph
	in.Deployments = []Deployment{update(3, dec(20), changes{bucket: skuChange(bucket)})}
	driver := Analyze(in).Inflections[0].Causes[0].IndirectDrivers[0]
	assert.True(t, driver.Reverse)
	assert.Equal(t, 1, driver.Hops)
}

func TestAnalyzeDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	in := input(step("a", 10, 20), "a")
	in.Deployments = []Deployment{
		update(1, dec(19), changes{"a": {Operation: OperationUpdate, ChangedInputs: []string{"z", "a"}}}),
		update(2, dec(20), nil),
	}
	first := Analyze(in)
	assert.Equal(t, 1, in.Deployments[0].Version)
	assert.Equal(t, []string{"z", "a"}, in.Deployments[0].Changes["a"].ChangedInputs)
	assert.Equal(t, first, Analyze(in))
}
