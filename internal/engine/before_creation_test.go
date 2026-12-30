package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBeforeCreationAsksForTheWholeWindow(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	resource := ResourceDescriptor{
		ID: "db", Properties: map[string]any{PropertyPulumiCreated: "2026-12-24T01:00:00Z"},
	}
	request := ActualCostRequest{From: from, To: from.AddDate(0, 0, 16)}
	start, existed := request.startFor(resource)
	assert.True(t, existed)
	assert.Equal(t, 24, start.Day())
	assert.NotContains(t, actualCostCacheFilters(request), "before_creation", "existing keys stay the same")

	request.BeforeCreation = true
	start, existed = request.startFor(resource)
	assert.True(t, existed)
	assert.Equal(t, from, start)
	batched, ok := actualBatchStart(resource, request)
	assert.True(t, ok)
	assert.Equal(t, from, batched)
	assert.Equal(t, "true", actualCostCacheFilters(request)["before_creation"])

	request.To = from.AddDate(0, 0, 5)
	_, existed = request.startFor(resource)
	assert.True(t, existed, "a window that ends before the creation time is asked for too")
}
