package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type captureRecorder struct {
	mu      sync.Mutex
	fetches []ActualCostFetch
}

func (c *captureRecorder) RecordActualCosts(fetch ActualCostFetch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fetches = append(c.fetches, fetch)
}

func december(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }

func billedOn(days ...int) []DailyObservation {
	out := make([]DailyObservation, len(days))
	for i, day := range days {
		out[i] = DailyObservation{Timestamp: december(day), Cost: float64(day), Currency: "USD", Billed: true}
	}
	return out
}

func fetchedRow(identity string, observations []DailyObservation) FetchedActualCost {
	resource := ResourceDescriptor{ID: "urn:web", Properties: map[string]any{}}
	if identity != "" {
		resource.Properties[PropertyPulumiCloudID] = identity
	}
	return FetchedActualCost{Resource: resource, Result: &CostResult{DailyObservations: observations}}
}

func createdAt(row FetchedActualCost, created time.Time) FetchedActualCost {
	row.Resource.Properties[PropertyPulumiCreated] = created.Format(time.RFC3339)
	return row
}

func savedDays(saved []BilledDays) map[string][]int {
	out := map[string][]int{}
	for _, resource := range saved {
		for _, observation := range resource.Observations {
			out[resource.CloudIdentity] = append(out[resource.CloudIdentity], observation.Timestamp.Day())
		}
	}
	return out
}

func TestSettledBilledDays(t *testing.T) {
	t.Parallel()

	estimated := billedOn(4)
	estimated[0].Billed, estimated[0].Estimated = false, true
	unmarked := billedOn(4)
	unmarked[0].Billed = false
	external := createdAt(fetchedRow("i-1", billedOn(1, 2, 3)), december(1).Add(6*time.Hour))
	external.Resource.Properties[PropertyPulumiExternal] = true
	failed := func() FetchedActualCost {
		row := fetchedRow("i-2", nil)
		row.Result = nil
		return row
	}
	broken := fetchedRow("i-1", billedOn(1, 2, 3))
	broken.Result.Error = &StructuredError{Message: "no price"}

	tests := []struct {
		name string
		from time.Time
		to   time.Time
		rows []FetchedActualCost
		want map[string][]int
	}{
		{
			name: "settled bills",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1, 2, 9))},
			want: map[string][]int{"i-1": {1, 2, 9}},
		},
		{
			name: "a day at the cutoff has not settled",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(8, 9, 10, 11))},
			want: map[string][]int{"i-1": {8, 9}},
		},
		{
			name: "an estimated day",
			rows: []FetchedActualCost{fetchedRow("i-1", append(billedOn(3, 5), estimated...))},
			want: map[string][]int{"i-1": {3, 5}},
		},
		{
			name: "an unmarked day",
			rows: []FetchedActualCost{fetchedRow("i-1", append(billedOn(3, 5), unmarked...))},
			want: map[string][]int{"i-1": {3, 5}},
		},
		{
			name: "a day billed only in part",
			rows: []FetchedActualCost{fetchedRow("i-1", append(billedOn(3, 4, 5), estimated...))},
			want: map[string][]int{"i-1": {3, 5}},
		},
		{
			name: "several bills on one day stay together",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(3, 4, 4))},
			want: map[string][]int{"i-1": {3, 4, 4}},
		},
		{
			name: "one amount for the whole window",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1))},
		},
		{
			name: "a window that starts and ends partway through a day",
			from: december(1).Add(6 * time.Hour), to: december(4).Add(time.Hour),
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1, 2, 3, 4))},
			want: map[string][]int{"i-1": {2, 3}},
		},
		{
			name: "a window that starts when the resource was created",
			from: december(1).Add(6*time.Hour + 500*time.Millisecond),
			rows: []FetchedActualCost{createdAt(fetchedRow("i-1", billedOn(1, 2)), december(1).Add(6*time.Hour))},
			want: map[string][]int{"i-1": {1, 2}},
		},
		{
			name: "a resource created before a partial first day",
			from: december(1).Add(6 * time.Hour),
			rows: []FetchedActualCost{createdAt(fetchedRow("i-1", billedOn(1, 2)), december(1).Add(5*time.Hour))},
			want: map[string][]int{"i-1": {2}},
		},
		{
			name: "an imported resource existed before its creation time",
			from: december(1).Add(6 * time.Hour),
			rows: []FetchedActualCost{external},
			want: map[string][]int{"i-1": {2, 3}},
		},
		{
			name: "no cloud identity",
			rows: []FetchedActualCost{fetchedRow("", billedOn(1, 2, 3))},
		},
		{
			name: "a bill with no cloud identity beside another resource under the URN",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1, 2, 3)), fetchedRow("", billedOn(2, 3))},
			want: map[string][]int{"i-1": {1}},
		},
		{name: "a failed result", rows: []FetchedActualCost{broken}},
		{
			name: "a failure beside another resource under the URN",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1, 2, 3)), failed()},
		},
		{
			name: "a replacement whose bill has not started",
			rows: []FetchedActualCost{
				fetchedRow("i-1", billedOn(1, 2, 3)), createdAt(failed(), december(3).Add(time.Hour)),
			},
			want: map[string][]int{"i-1": {1, 2}},
		},
		{
			name: "an estimate for another resource under the URN",
			rows: []FetchedActualCost{
				fetchedRow("i-1", billedOn(3, 4, 5)), fetchedRow("i-2", append(billedOn(5, 6), estimated...)),
			},
			want: map[string][]int{"i-1": {3, 5}, "i-2": {5, 6}},
		},
		{
			name: "a new resource with one settled day and later days still posting",
			rows: []FetchedActualCost{createdAt(fetchedRow("i-1", billedOn(9, 10, 11)), december(9).Add(15*time.Hour))},
			want: map[string][]int{"i-1": {9}},
		},
		{
			name: "a new resource whose second day has not posted yet",
			rows: []FetchedActualCost{createdAt(fetchedRow("i-1", billedOn(9)), december(9).Add(15*time.Hour))},
		},
		{
			name: "a replacement after its predecessor",
			rows: []FetchedActualCost{fetchedRow("i-1", billedOn(1, 2, 3)), fetchedRow("i-2", billedOn(3, 4, 5))},
			want: map[string][]int{"i-1": {1, 2, 3}, "i-2": {3, 4, 5}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fetch := ActualCostFetch{From: december(1), To: december(12), Cutoff: december(10), Rows: tc.rows}
			if !tc.from.IsZero() {
				fetch.From = tc.from
			}
			if !tc.to.IsZero() {
				fetch.To = tc.to
			}
			want := tc.want
			if want == nil {
				want = map[string][]int{}
			}
			assert.Equal(t, want, savedDays(SettledBilledDays([]ActualCostFetch{fetch})))
		})
	}
}

func TestSettledBilledDays_SeveralFetches(t *testing.T) {
	t.Parallel()

	fetch := func(row FetchedActualCost) ActualCostFetch {
		return ActualCostFetch{
			From: december(1), To: december(12), Cutoff: december(10), Rows: []FetchedActualCost{row},
		}
	}
	corrected := billedOn(2, 3)
	corrected[0].Cost = 20
	unpriced := fetchedRow("i-1", nil)
	unpriced.Result = nil

	saved := SettledBilledDays([]ActualCostFetch{
		fetch(fetchedRow("i-1", billedOn(1, 2))), fetch(fetchedRow("i-1", corrected)), fetch(unpriced),
	})
	require.Len(t, saved, 1, "a later question with no answer does not undo an answer")
	require.Equal(t, map[string][]int{"i-1": {1, 2, 3}}, savedDays(saved))
	assert.InDelta(t, 20, saved[0].Observations[1].Cost, 0, "the later amount replaces the earlier, never adds to it")
}

func TestSettledBilledDays_AGapInOneFetchBilledInAnother(t *testing.T) {
	t.Parallel()

	fetch := func(rows ...FetchedActualCost) ActualCostFetch {
		return ActualCostFetch{From: december(1), To: december(12), Cutoff: december(10), Rows: rows}
	}
	old := fetchedRow("i-1", billedOn(3, 4))
	estimated := billedOn(4)
	estimated[0].Billed, estimated[0].Estimated = false, true
	gap := fetch(old, fetchedRow("i-2", append(billedOn(3), estimated...)))

	saved := SettledBilledDays([]ActualCostFetch{gap})
	assert.Equal(t, map[string][]int{"i-1": {3}, "i-2": {3}}, savedDays(saved))

	bill := fetch(fetchedRow("i-2", billedOn(4, 5)))
	for name, fetches := range map[string][]ActualCostFetch{"before": {bill, gap}, "after": {gap, bill}} {
		saved = SettledBilledDays(fetches)
		assert.Equal(t, map[string][]int{"i-1": {3, 4}, "i-2": {3, 4, 5}}, savedDays(saved), "bill fetched %s", name)
	}
}

func TestActualCostRecorder(t *testing.T) {
	t.Parallel()

	resource := settledLiveResource("urn:web", december(1).Add(-time.Hour))
	resource.Properties[PropertyPulumiCloudID] = "i-1"
	request := ActualCostRequest{
		Resources: []ResourceDescriptor{resource}, From: december(1), To: issueNow(),
	}

	for name, batch := range map[string]bool{"unary": false, "batch": true} {
		t.Run(name+": the caller's result does not change", func(t *testing.T) {
			t.Parallel()
			eng := engineAt(&settledBillPlugin{rate: 0.5}, batch, issueNow())
			plain, err := eng.GetActualCostWithOptionsAndErrors(t.Context(), request)
			require.NoError(t, err)

			recorder := &captureRecorder{}
			recorded, err := eng.GetActualCostWithOptionsAndErrors(
				WithActualCostRecorder(t.Context(), recorder),
				request,
			)
			require.NoError(t, err)
			assert.Equal(t, plain, recorded)
			require.Len(t, recorder.fetches, 1)
			assert.Equal(t, SettledCutoff(issueNow()), recorder.fetches[0].Cutoff)

			saved := SettledBilledDays(recorder.fetches)
			require.Len(t, saved, 1)
			assert.Equal(t, "i-1", saved[0].CloudIdentity)
			assert.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}, savedDays(saved)["i-1"])
		})
	}

	t.Run("a cached answer is not recorded", func(t *testing.T) {
		t.Parallel()
		eng := engineAt(&settledBillPlugin{rate: 0.5}, false, issueNow()).WithCache(newMockCache(true))
		recorder := &captureRecorder{}
		ctx := WithActualCostRecorder(t.Context(), recorder)
		for range 2 {
			_, err := eng.GetActualCostWithOptionsAndErrors(ctx, request)
			require.NoError(t, err)
		}
		assert.Len(t, recorder.fetches, 1)
	})

	t.Run("an exact window has a cutoff too", func(t *testing.T) {
		t.Parallel()
		exact := request
		exact.ExactWindow = true
		recorder := &captureRecorder{}
		eng := engineAt(&settledBillPlugin{rate: 0.5}, false, issueNow())
		_, err := eng.GetActualCostWithOptionsAndErrors(WithActualCostRecorder(t.Context(), recorder), exact)
		require.NoError(t, err)
		require.Len(t, recorder.fetches, 1)
		assert.Equal(t, SettledCutoff(issueNow()), recorder.fetches[0].Cutoff)
	})

	t.Run("a failed plugin leaves an unpriced row", func(t *testing.T) {
		t.Parallel()
		failing := request
		failing.SkipStateEstimate = true
		recorder := &captureRecorder{}
		eng := engineAt(&settledBillPlugin{fail: errors.New("down")}, false, issueNow())
		_, err := eng.GetActualCostWithOptionsAndErrors(WithActualCostRecorder(t.Context(), recorder), failing)
		require.NoError(t, err)
		require.Len(t, recorder.fetches, 1)
		require.Len(t, recorder.fetches[0].Rows, 1)
		assert.Nil(t, recorder.fetches[0].Rows[0].Result)
	})

	t.Run("a canceled fetch is not recorded", func(t *testing.T) {
		t.Parallel()
		recorder := &captureRecorder{}
		ctx, cancel := context.WithCancel(WithActualCostRecorder(t.Context(), recorder))
		cancel()
		eng := engineAt(&settledBillPlugin{rate: 0.5}, false, issueNow())
		_, err := eng.GetActualCostWithOptionsAndErrors(ctx, request)
		require.Error(t, err)
		assert.Empty(t, recorder.fetches)
	})
}

// A replaced resource leaves the stack, and its provider stops returning its
// bills while the window still includes its last days.
func TestSettledBilledDays_AfterAReplacement(t *testing.T) {
	t.Parallel()
	leftOn := func(row FetchedActualCost, seen time.Time) FetchedActualCost {
		row.Resource.Properties[PropertyPulumiLastSeen] = seen.Format(time.RFC3339)
		return row
	}
	unpriced := func() FetchedActualCost {
		row := fetchedRow("i-old", nil)
		row.Result = nil
		return row
	}
	tests := []struct {
		name string
		old  FetchedActualCost
		next FetchedActualCost
		want []int
	}{
		{
			name: "the day of the replacement and the next one can hold both",
			old:  leftOn(unpriced(), december(2)),
			next: createdAt(fetchedRow("i-new", billedOn(4, 5, 6, 7)), december(4).Add(time.Hour)),
			want: []int{6, 7},
		},
		{
			name: "it was last seen after the replacement was created",
			old:  leftOn(unpriced(), december(5)),
			next: createdAt(fetchedRow("i-new", billedOn(4, 5, 6, 7)), december(4).Add(time.Hour)),
			want: []int{7},
		},
		{
			name: "a replacement with no creation time says nothing about when the old one ended",
			old:  leftOn(unpriced(), december(2)),
			next: fetchedRow("i-new", billedOn(4, 5, 6, 7)),
		},
		{
			name: "a resource still on the stack",
			old:  unpriced(),
			next: createdAt(fetchedRow("i-new", billedOn(4, 5, 6, 7)), december(4).Add(time.Hour)),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			saved := savedDays(SettledBilledDays([]ActualCostFetch{{
				From: december(1), To: december(12), Cutoff: december(10),
				Rows: []FetchedActualCost{tc.old, tc.next},
			}}))
			assert.Equal(t, tc.want, saved["i-new"])
		})
	}
}

// One amount in a window that touches two UTC days can be the cost of both.
func TestSettledBilledDays_OneAmount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		from, to time.Time
		want     map[string][]int
	}{
		{name: "a whole day", from: december(3), to: december(4), want: map[string][]int{"i-1": {3}}},
		{
			name: "from creation to the end of the day", from: december(3).Add(15 * time.Hour), to: december(4),
			want: map[string][]int{"i-1": {3}},
		},
		{
			name: "from creation into the next day",
			from: december(3).Add(15 * time.Hour), to: december(4).Add(12 * time.Hour), want: map[string][]int{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := createdAt(fetchedRow("i-1", billedOn(3)), tc.from)
			assert.Equal(t, tc.want, savedDays(SettledBilledDays([]ActualCostFetch{{
				From: december(1), To: tc.to, Cutoff: december(10), Rows: []FetchedActualCost{row},
			}})))
		})
	}
}

// A charge for a whole month, sent beside daily bills, belongs to none of the
// days, so they are not all the resource cost on them.
func TestSettledBilledDays_ACostThatBelongsToNoDay(t *testing.T) {
	t.Parallel()
	row := fetchedRow("i-1", billedOn(1, 2, 3))
	row.Result.marked.HasUndated = true
	assert.Empty(t, SettledBilledDays([]ActualCostFetch{{
		From: december(1), To: december(8), Cutoff: december(6), Rows: []FetchedActualCost{row},
	}}))
}
