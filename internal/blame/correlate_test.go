package blame

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type changes = map[string]ResourceChangeSummary

func update(version int, at time.Time, changed changes) Deployment {
	return Deployment{
		DeploymentEvent: DeploymentEvent{
			Version: version, Timestamp: at, Kind: "update", Result: ResultSucceeded, Source: SourcePulumiCloud,
		},
		Changes: changed, Verified: true,
	}
}

func failed(version int, at time.Time) Deployment {
	deployment := update(version, at, nil)
	deployment.Result, deployment.Verified = ResultFailed, false
	return deployment
}

func skuChange(urn string) ResourceChangeSummary {
	return ResourceChangeSummary{
		URN: urn, Type: "aws:rds/instance:Instance", Operation: OperationUpdate, BeforeSKU: "small", AfterSKU: "large",
	}
}

func correlate(day time.Time, deployments ...Deployment) attribution {
	return newCorrelator(DefaultCorrelationWindow, SourceMerged, deployments).attribute(testURN, day, shiftKind{})
}

func versions(events []DeploymentEvent) []int {
	numbers := make([]int, 0, len(events))
	for _, event := range events {
		numbers = append(numbers, event.Version)
	}
	return numbers
}

func TestCorrelationWindowBounds(t *testing.T) {
	t.Parallel()
	changed := changes{testURN: skuChange(testURN)}
	dayEnd := dec(21).Add(-time.Nanosecond)
	for name, tc := range map[string]struct {
		at   time.Time
		want Classification
	}{
		"at the open lower bound": {dayEnd.Add(-48 * time.Hour), Unattributed},
		"just inside":             {dec(19), Direct},
		"last instant of the day": {dayEnd, Direct},
		"next day":                {dec(21), Unattributed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, correlate(dec(20), update(4, tc.at, changed)).classification)
		})
	}
}

func TestMostRecentUpdateIsPrimary(t *testing.T) {
	t.Parallel()
	changed := changes{testURN: skuChange(testURN)}
	got := correlate(dec(20),
		update(5, dec(19).Add(time.Hour), changed),
		failed(6, dec(19).Add(2*time.Hour)),
		update(8, dec(20).Add(2*time.Hour), changes{"other": skuChange("other")}),
		update(7, dec(20).Add(time.Hour), changed),
	)
	assert.Equal(t, Direct, got.classification)
	require.NotNil(t, got.primary)
	assert.Equal(t, 7, got.primary.Version)
	assert.Equal(t, []int{6, 5}, versions(got.candidates), "newest first, without the unrelated update")
	assert.Equal(t, ResultFailed, got.candidates[0].Result)
	assert.Empty(t, got.reason)
}

func TestDirectTriggers(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change ResourceChangeSummary
		want   []PricingTransition
	}{
		"sku": {
			ResourceChangeSummary{Operation: OperationUpdate, BeforeSKU: "a", AfterSKU: "b"},
			[]PricingTransition{{Field: FieldSKU, Before: "a", After: "b"}},
		},
		"region": {
			ResourceChangeSummary{Operation: OperationUpdate, BeforeRegion: "us-east-1", AfterRegion: "eu-west-1"},
			[]PricingTransition{{Field: FieldRegion, Before: "us-east-1", After: "eu-west-1"}},
		},
		"type": {
			ResourceChangeSummary{Operation: OperationUpdate, BeforeType: "a:b:C", Type: "a:b:D"},
			[]PricingTransition{{Field: FieldType, Before: "a:b:C", After: "a:b:D"}},
		},
		"replacement": {
			ResourceChangeSummary{Operation: OperationReplace, BeforeCloudID: "i-1", AfterCloudID: "i-2"},
			[]PricingTransition{{Field: FieldCloudID, Before: "i-1", After: "i-2"}},
		},
		"monthly cost": {
			ResourceChangeSummary{Operation: OperationUpdate, BeforeMonthly: ptr(12.5), AfterMonthly: ptr(40)},
			[]PricingTransition{{Field: FieldProjectedMonthly, Before: "12.5", After: "40"}},
		},
		"changed inputs": {
			ResourceChangeSummary{Operation: OperationUpdate, ChangedInputs: []string{"desiredCount"}}, nil,
		},
		"create": {
			ResourceChangeSummary{Operation: OperationCreate, AfterSKU: "a", AfterCloudID: "i-1", AfterRegion: "us-east-1"},
			[]PricingTransition{{Field: FieldSKU, After: "a"}},
		},
		"delete": {
			ResourceChangeSummary{Operation: OperationDelete, BeforeSKU: "a"},
			[]PricingTransition{{Field: FieldSKU, Before: "a"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := correlate(dec(20), update(4, dec(20), changes{testURN: tc.change}))
			require.Equal(t, Direct, got.classification)
			assert.Equal(t, tc.change.Operation, got.change.operation)
			assert.Equal(t, tc.want, got.change.transitions)
			assert.Equal(t, tc.change.ChangedInputs, got.change.inputs)
		})
	}
}

func TestUpdateWithoutAChangeIsNotDirect(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]ResourceChangeSummary{
		"same values": {
			Operation: OperationUpdate, BeforeSKU: "a", AfterSKU: "a", BeforeMonthly: ptr(5), AfterMonthly: ptr(5.001),
		},
		"one side unknown": {Operation: OperationUpdate, AfterSKU: "a", AfterMonthly: ptr(5), AfterRegion: "us-east-1"},
		"only unsafe names": {
			Operation: OperationUpdate, ChangedInputs: []string{"password", "__defaults"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := correlate(dec(20), update(4, dec(20), changes{testURN: change}))
			assert.Equal(t, Unattributed, got.classification)
			assert.Equal(t, ReasonNoDeployment, got.reason)
			assert.Empty(t, got.candidates)
		})
	}
}

func TestChangedInputsDropUnsafeNames(t *testing.T) {
	t.Parallel()
	change := ResourceChangeSummary{
		Operation: OperationUpdate, ChangedInputs: []string{"masterPassword", "size", "__defaults", "count"},
	}
	got := correlate(dec(20), update(4, dec(20), changes{testURN: change}))
	assert.Equal(t, []string{"count", "size"}, got.change.inputs)
}

func TestUnattributedReasons(t *testing.T) {
	t.Parallel()
	unverified := func(version int, counts map[string]int) Deployment {
		deployment := update(version, dec(20), nil)
		deployment.Verified, deployment.ResourceChanges = false, counts
		return deployment
	}
	attribute := func(source string, kind shiftKind, deployments ...Deployment) attribution {
		return newCorrelator(DefaultCorrelationWindow, source, deployments).attribute(testURN, dec(20), kind)
	}
	onset, drop := shiftKind{onset: true}, shiftKind{drop: true}

	assert.Equal(t, ReasonHistoryUnavailable, attribute(SourceUnavailable, shiftKind{}).reason)
	assert.Equal(t, ReasonNoDeployment, attribute(SourceLocal, shiftKind{}).reason)
	assert.Equal(t, ReasonNoDeployment, attribute(SourceLocal, shiftKind{}, update(4, dec(20), nil)).reason)

	for name, tc := range map[string]struct {
		kind   shiftKind
		counts map[string]int
		want   string
	}{
		"no counts":                {shiftKind{}, nil, ReasonUnverifiedUpdate},
		"updated some":             {shiftKind{}, map[string]int{"update": 1, "same": 3}, ReasonUnverifiedUpdate},
		"replaced some":            {shiftKind{}, map[string]int{"replace": 1}, ReasonUnverifiedUpdate},
		"changed nothing":          {shiftKind{}, map[string]int{"same": 3}, ReasonNoDeployment},
		"created another resource": {shiftKind{}, map[string]int{"create": 1}, ReasonNoDeployment},
		"created, for an onset":    {onset, map[string]int{"create": 1}, ReasonUnverifiedUpdate},
		"deleted, for a drop":      {drop, map[string]int{"delete": 1}, ReasonUnverifiedUpdate},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := attribute(SourceLocal, tc.kind, unverified(4, tc.counts))
			assert.Equal(t, tc.want, got.reason)
			assert.Equal(t, tc.want == ReasonUnverifiedUpdate, len(got.candidates) == 1)
		})
	}

	got := attribute(SourceLocal, shiftKind{}, failed(3, dec(19)), unverified(4, nil))
	assert.Equal(t, Unattributed, got.classification)
	assert.Nil(t, got.primary)
	assert.Equal(t, ReasonUnverifiedUpdate, got.reason)
	assert.Equal(t, []int{4, 3}, versions(got.candidates))
}

func TestFailedUpdateIsNeverPrimary(t *testing.T) {
	t.Parallel()
	partial := failed(4, dec(20))
	partial.Changes = changes{testURN: skuChange(testURN)}
	got := correlate(dec(20), partial)
	assert.Equal(t, Unattributed, got.classification)
	assert.Equal(t, ReasonUnverifiedUpdate, got.reason)
	assert.Equal(t, []int{4}, versions(got.candidates))
}

func TestLifecycleProofSources(t *testing.T) {
	t.Parallel()
	change := func(operation string) *correlator {
		return newCorrelator(DefaultCorrelationWindow, SourceLocal, []Deployment{
			update(4, dec(20), changes{testURN: {Operation: operation}}),
		})
	}
	target := Target{URN: testURN}
	assert.True(t, change(OperationCreate).proof(target)(time.Time{}, dec(20), lifecycleCreated))
	assert.False(t, change(OperationReplace).proof(target)(time.Time{}, dec(20), lifecycleCreated),
		"the resource existed before its replacement")
	assert.True(t, change(OperationReplace).proof(target)(time.Time{}, dec(20), lifecycleReplaced))
	assert.False(t, change(OperationUpdate).proof(target)(time.Time{}, dec(20), lifecycleCreated))
	assert.False(t, change(OperationCreate).proof(target)(time.Time{}, dec(23), lifecycleCreated), "outside the window")
	assert.True(t, change(OperationDelete).proof(target)(time.Time{}, dec(20), lifecycleDeleted))
	assert.False(t, change(OperationReplace).proof(target)(time.Time{}, dec(20), lifecycleDeleted))

	none := newCorrelator(DefaultCorrelationWindow, SourceUnavailable, nil)
	target.Created = dec(20).Add(time.Hour)
	assert.True(t, none.proof(target)(time.Time{}, dec(20), lifecycleCreated))
	assert.False(t, none.proof(target)(time.Time{}, dec(25), lifecycleCreated))
	assert.False(t, none.proof(target)(time.Time{}, dec(20), lifecycleDeleted))
}
