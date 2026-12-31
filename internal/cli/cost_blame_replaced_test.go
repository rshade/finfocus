package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const replacedAt = "2026-12-24T00:59:30Z"

// replacedDB is a stack whose database db-1 was replaced by db-2 in update 6 on
// December 24. The plugin bills db-2 $12 a day and knows nothing of db-1.
func replacedDB(t *testing.T, created string) costBlameDeps {
	t.Helper()
	database := func(id, class string) exportResource {
		return dbExport("db", id, map[string]any{"instanceClass": class}, nil)
	}
	replacement := database("db-2", "db.large")
	if created != "" {
		replacement["created"] = created
	}
	after := stackExportJSON(t, replacement)
	client := &exportsClient{exports: map[int][]byte{5: stackExportJSON(t, database("db-1", "db.small")), 6: after}}
	return costBlameDeps{
		snapshot: snapshotOf(t, after), now: blameNow(), daily: billedFrom(24, 12, 12, 12),
		history: blameHistoryDeps{
			stack: devStack(),
			cloud: cloudListing(client, cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))),
		},
	}
}

// listedUpdate is the history of a stack without Pulumi Cloud: update 6 is known
// only by its times and its resource counts.
func listedUpdate(result, counts string) blameHistoryDeps {
	end := december(24).Add(time.Hour)
	page, _ := pages(fmt.Sprintf(
		`{"version":6,"kind":"update","result":%q,"startTime":%q,"endTime":%q,"resourceChanges":%s}`,
		result, end.Add(-time.Minute).Format(time.RFC3339), end.Format(time.RFC3339), counts))
	return blameHistoryDeps{stack: devStack(), page: page}
}

func TestCostBlameReplacementIsNotNewSpend(t *testing.T) {
	t.Parallel()
	for name, deps := range map[string]func(*testing.T) costBlameDeps{
		"exports show it": func(t *testing.T) costBlameDeps {
			return replacedDB(t, replacedAt)
		},
		"exports show it, no creation time": func(t *testing.T) costBlameDeps {
			return replacedDB(t, "")
		},
		"only the update's counts show it": func(t *testing.T) costBlameDeps {
			deps := replacedDB(t, replacedAt)
			deps.history = listedUpdate("succeeded", `{"replace":1,"same":3}`)
			return deps
		},
		"the replacement kept the cloud ID": func(t *testing.T) costBlameDeps {
			database := func(created string) []byte {
				resource := dbExport("db", "db-1", nil, nil)
				resource["created"] = created
				return stackExportJSON(t, resource)
			}
			deps := replacedDB(t, replacedAt)
			after := database(replacedAt)
			deps.snapshot = snapshotOf(t, after)
			update := cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))
			update.ResourceChanges = map[string]int{"replace": 1}
			deps.history.cloud = cloudListing(
				&exportsClient{exports: map[int][]byte{5: database("2026-12-01T00:00:00Z"), 6: after}}, update)
			return deps
		},
		"the update failed afterward": func(t *testing.T) costBlameDeps {
			deps := replacedDB(t, replacedAt)
			deps.history = listedUpdate("failed", `{"replace":1,"same":3}`)
			return deps
		},
		"checkpoints with the same price show it": func(t *testing.T) costBlameDeps {
			deps := replacedDB(t, replacedAt)
			deps.history = listedUpdate("succeeded", `{"create":1,"replace":1}`)
			deps.history.checkpoints = checkpoints(
				checkpoint(5, december(20), pricedDB("db", "small", 300)),
				checkpoint(6, december(24).Add(time.Hour), pricedDB("db", "small", 300)))
			return deps
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps(t))
			require.NoError(t, err)
			assert.Empty(t, report.Inflections, "the cost before the replacement is unknown, not $0")
			assert.Contains(t, strings.Join(report.Availability.Notes, "\n"),
				"No daily cost from before the replacement was found for "+blameURN(blameDBType, "db"))
		})
	}
}

func TestCostBlameCreationBesideAReplacementIsReported(t *testing.T) {
	t.Parallel()
	for name, counts := range map[string]string{
		"created":                      `{"create":1,"same":3}`,
		"created or replaced":          `{"create":1,"replace":1}`,
		"imported, another replaced":   `{"import":1,"replace":1}`,
		"the update recorded no count": `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deps := replacedDB(t, replacedAt)
			deps.history = listedUpdate("succeeded", counts)
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
			require.NoError(t, err)
			require.Len(t, report.Inflections, 1)
			assert.InDelta(t, 12, report.Inflections[0].Causes[0].DailyDelta, 1e-9)
		})
	}
}

// The failed update made two databases and counted one replacement, so the other
// one is a create that failed after it made the database.
func TestCostBlameFailedCreateBesideAReplacementIsReported(t *testing.T) {
	t.Parallel()
	deps := replacedDB(t, replacedAt)
	db, other := dbExport("db", "db-2", nil, nil), dbExport("other", "other-1", nil, nil)
	db["created"], other["created"] = replacedAt, replacedAt
	deps.snapshot = snapshotOf(t, stackExportJSON(t, db, other))
	deps.history = listedUpdate("failed", `{"replace":1}`)
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	require.Len(t, report.Inflections, 1)
	cause := report.Inflections[0].Causes[0]
	assert.InDelta(t, 12, cause.DailyDelta, 1e-9)
	assert.Equal(t, blame.Unattributed, cause.Classification)
	assert.Nil(t, cause.PrimaryUpdate)
}

// The replaced resource is gone since, so only the created one is left to match.
func TestCostBlameFailedUpdateThatCountedACreateIsReported(t *testing.T) {
	t.Parallel()
	deps := replacedDB(t, replacedAt)
	deps.history = listedUpdate("failed", `{"create":1,"replace":1}`)
	report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
	require.NoError(t, err)
	require.Len(t, report.Inflections, 1)
	assert.InDelta(t, 12, report.Inflections[0].Causes[0].DailyDelta, 1e-9)
}

// The earlier cloud ID suggests a replacement, and the exports show a creation.
func TestCostBlameExportsCorrectAnInferredReplacement(t *testing.T) {
	t.Parallel()
	for _, window := range []string{"24h", "48h"} {
		t.Run(window, func(t *testing.T) {
			t.Parallel()
			deps := replacedDB(t, replacedAt)
			after := dbExport("db", "db-2", nil, nil)
			after["created"] = replacedAt
			update := cloudUpdate(6, "update", "succeeded", december(24).Add(time.Hour))
			update.ResourceChanges = map[string]int{"create": 1, "replace": 1}
			deps.history.cloud = cloudListing(&exportsClient{exports: map[int][]byte{
				5: stackExportJSON(t, bucketExport()), 6: stackExportJSON(t, bucketExport(), after),
			}}, update)
			deps.history.identities = seenBefore
			report, err := executeCostBlame(
				t.Context(), blameQuery(t, blame.RawQuery{CorrelationWindow: window}), deps)
			require.NoError(t, err)
			require.Len(t, report.Inflections, 1)
			assert.Equal(t, blame.OperationCreate, report.Inflections[0].Causes[0].Operation)
		})
	}
}

// seenBefore is the resource history of a stack whose database was once db-1.
func seenBefore(time.Time, time.Time) ([]history.ResourceHistoryEntry, error) {
	return replacedStore{}.GetAllForStack("", 0, 0)
}

func TestCostBlameEarlierLifeDoesNotHideACreation(t *testing.T) {
	t.Parallel()
	t.Run("the counts show a create", func(t *testing.T) {
		t.Parallel()
		deps := replacedDB(t, replacedAt)
		deps.history = listedUpdate("succeeded", `{"create":1,"same":3}`)
		deps.history.identities = seenBefore
		report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
		require.NoError(t, err)
		require.Len(t, report.Inflections, 1)
		cause := report.Inflections[0].Causes[0]
		assert.Equal(t, blame.OperationCreate, cause.Operation)
		assert.InDelta(t, 12, cause.DailyDelta, 1e-9)
	})
	t.Run("the counts of a failed update show a create", func(t *testing.T) {
		t.Parallel()
		deps := replacedDB(t, replacedAt)
		deps.history = listedUpdate("failed", `{"create":1,"same":3}`)
		deps.history.identities = seenBefore
		report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
		require.NoError(t, err)
		require.Len(t, report.Inflections, 1)
		assert.InDelta(t, 12, report.Inflections[0].Causes[0].DailyDelta, 1e-9)
	})
	t.Run("the checkpoints show a deletion and a create", func(t *testing.T) {
		t.Parallel()
		deps := recreatedDB(t)
		again := dbExport("db", "db-2", nil, nil)
		again["created"] = "2026-12-21T00:59:30Z"
		deps.snapshot = snapshotOf(t, stackExportJSON(t, bucketExport(), again))
		page, _ := pages(historyEntry(7, "update", "succeeded", december(21).Add(time.Hour)) + "," +
			historyEntry(6, "update", "succeeded", december(18).Add(time.Hour)))
		deps.history = blameHistoryDeps{
			stack: devStack(), page: page, identities: seenBefore,
			checkpoints: checkpoints(
				checkpoint(5, december(10), pricedDB("db", "small", 300)),
				checkpoint(6, december(18).Add(time.Hour)),
				checkpoint(7, december(21).Add(time.Hour), pricedDB("db", "small", 300))),
		}
		report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{From: "2026-12-14"}), deps)
		require.NoError(t, err)
		require.Len(t, report.Inflections, 1)
		assert.Equal(t, "2026-12-21", report.Inflections[0].Date)
		cause := report.Inflections[0].Causes[0]
		assert.Equal(t, blame.OperationCreate, cause.Operation)
		assert.InDelta(t, 10, cause.DailyDelta, 1e-9)
	})
}

//nolint:paralleltest // runBlame sets the environment and the working directory
func TestCostBlamePrintsTheReplacementNote(t *testing.T) {
	note := "No daily cost from before the replacement was found for " + blameURN(blameDBType, "db") +
		", so a cost change there is not listed."
	db := dbExport("db", "db-2", nil, nil)
	db["created"] = replacedAt
	export := stackExportJSON(t, db)
	readers := func(deps *costBlameDeps) {
		deps.history = listedUpdate("succeeded", `{"replace":1}`)
		deps.daily = billedFrom(24, 12, 12, 12)
	}
	table := runBlame(t, export, readers)
	require.NoError(t, table.err)
	assert.Contains(t, table.stdout, "No spend inflections detected")
	assert.Equal(t, 1, strings.Count(table.stdout, "Note: "+note))

	report := runBlame(t, export, readers, "--output", "json").report(t)
	assert.Empty(t, report.Inflections)
	assert.Contains(t, report.Availability.Notes, note)

	lines := runBlame(t, export, readers, "--output", "ndjson")
	require.NoError(t, lines.err)
	assert.Empty(t, lines.stdout)
	assert.Equal(t, 1, strings.Count(lines.stderr, "Note: "+note))
}

// replacedStore saw db-1 before the replacement.
type replacedStore struct{ history.Store }

func (replacedStore) IsEnabled() bool { return true }

func (replacedStore) GetAllForStack(string, int64, int64) ([]history.ResourceHistoryEntry, error) {
	return []history.ResourceHistoryEntry{{
		URN: blameURN(blameDBType, "db"), Type: blameDBType, Provider: "aws", CloudID: "db-1",
		FirstSeen: december(1).Unix(), LastSeen: december(23).Unix(),
	}}, nil
}

func (replacedStore) GetDeletedResources(
	string, map[string]bool, int64, int64,
) ([]history.ResourceHistoryEntry, error) {
	return nil, nil
}

func TestCostBlameReplacementWithAKnownIdentity(t *testing.T) {
	t.Parallel()
	bill := func(id string, from, to int, cost float64) engine.CostResult {
		result := livePrice(from, to, true)
		result.CloudIdentity = id
		for i := range result.DailyObservations {
			result.DailyObservations[i].Cost = cost
		}
		return result
	}
	for result, want := range map[string]blame.Classification{
		"succeeded": blame.Direct, "failed": blame.Unattributed,
	} {
		t.Run(result, func(t *testing.T) {
			t.Parallel()
			deps := replacedDB(t, replacedAt)
			deps.store = replacedStore{}
			deps.history = listedUpdate(result, `{"replace":1}`)
			fake := &fakeDaily{priced: &engine.CostResultWithErrors{Results: []engine.CostResult{
				bill("db-1", 13, 23, 10), bill("db-2", 24, 26, 12),
			}}}
			deps.daily = fake.deps()
			report, err := executeCostBlame(t.Context(), blameQuery(t, blame.RawQuery{}), deps)
			require.NoError(t, err)
			assert.Len(t, fake.asked, 2, "both cloud resources are asked about")
			require.Len(t, report.Inflections, 1)
			cause := report.Inflections[0].Causes[0]
			assert.Equal(t, want, cause.Classification, "a failed update is never the cause")
			assert.InDelta(t, 10, cause.BaselineDaily, 1e-9)
			assert.InDelta(t, 2, cause.DailyDelta, 1e-9)
			assert.NotContains(t, strings.Join(report.Availability.Notes, "\n"), "before the replacement")
		})
	}
}
