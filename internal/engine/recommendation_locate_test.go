package engine_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/sourcepos"
)

const (
	locateWebURN   = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::web"
	locateDBURN    = "urn:pulumi:dev::shop::aws:rds/instance:Instance::db"
	locateGoneURN  = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::gone"
	locateTwinAURN = "urn:pulumi:dev::shop::aws:ec2/volume:Volume::a"
	locateTwinBURN = "urn:pulumi:dev::shop::aws:ec2/volume:Volume::b"
	locateSwapURN  = "urn:pulumi:dev::shop::aws:ec2/instance:Instance::swap"
)

func locateRows() []engine.OverviewRow {
	return []engine.OverviewRow{
		{
			URN: locateWebURN, ResourceID: "i-0abc", Status: engine.StatusActive,
			Location: &sourcepos.Location{File: "index.ts", Line: 12, Column: 5},
		},
		{
			URN: locateDBURN, ResourceID: locateWebURN, Status: engine.StatusUpdating,
			Location: &sourcepos.Location{File: "db.ts", Line: 3},
		},
		{
			URN: locateGoneURN, ResourceID: "i-0gone", Status: engine.StatusDeleting,
			Location: &sourcepos.Location{File: "old.ts", Line: 9},
		},
		{
			URN: locateSwapURN, ResourceID: "i-0swap", Status: engine.StatusReplacing,
			Location: &sourcepos.Location{File: "swap.ts", Line: 7},
		},
		{URN: locateTwinAURN, ResourceID: "vol-twin", Status: engine.StatusActive},
		{URN: locateTwinBURN, ResourceID: "vol-twin", Status: engine.StatusActive},
	}
}

func TestLocateRecommendations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		resourceID   string
		wantURN      string
		wantLocation *sourcepos.Location
	}{
		{
			name:         "URN match",
			resourceID:   locateWebURN,
			wantURN:      locateWebURN,
			wantLocation: &sourcepos.Location{File: "index.ts", Line: 12, Column: 5},
		},
		{
			name:         "unique cloud ID match",
			resourceID:   "i-0abc",
			wantURN:      locateWebURN,
			wantLocation: &sourcepos.Location{File: "index.ts", Line: 12, Column: 5},
		},
		{name: "no match", resourceID: "i-unknown"},
		{name: "cloud ID shared by two resources", resourceID: "vol-twin"},
		{name: "empty resource ID", resourceID: ""},
		{name: "deleting resource keeps its URN only", resourceID: "i-0gone", wantURN: locateGoneURN},
		{
			name:         "a resource being replaced keeps its declaration",
			resourceID:   "i-0swap",
			wantURN:      locateSwapURN,
			wantLocation: &sourcepos.Location{File: "swap.ts", Line: 7},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			recs := []engine.Recommendation{{ResourceID: tt.resourceID, Type: "RIGHTSIZE"}}
			engine.LocateRecommendations(recs, locateRows())
			assert.Equal(t, tt.wantURN, recs[0].URN)
			assert.Equal(t, tt.wantLocation, recs[0].Location)
		})
	}
}

func TestLocateRecommendations_URNWinsOverCloudID(t *testing.T) {
	t.Parallel()

	// The db row's cloud ID collides with the web row's URN; the URN match wins.
	recs := []engine.Recommendation{{ResourceID: locateWebURN}}
	engine.LocateRecommendations(recs, locateRows())
	assert.Equal(t, locateWebURN, recs[0].URN)
	require.NotNil(t, recs[0].Location)
	assert.Equal(t, "index.ts", recs[0].Location.File)
}

func TestLocateRecommendations_ClonesLocation(t *testing.T) {
	t.Parallel()

	rows := locateRows()
	recs := []engine.Recommendation{{ResourceID: locateWebURN}, {ResourceID: "i-0abc"}}
	engine.LocateRecommendations(recs, rows)
	require.NotNil(t, recs[0].Location)
	assert.NotSame(t, rows[0].Location, recs[0].Location)
	assert.NotSame(t, recs[0].Location, recs[1].Location)
	recs[0].Location.Line = 99
	assert.Equal(t, 12, rows[0].Location.Line)
	assert.Equal(t, 12, recs[1].Location.Line)
}

func TestLocateRecommendations_ReplacesStaleAnnotation(t *testing.T) {
	t.Parallel()

	recs := []engine.Recommendation{{
		ResourceID: "i-unknown",
		URN:        locateWebURN,
		Location:   &sourcepos.Location{File: "stale.ts", Line: 1},
	}}
	engine.LocateRecommendations(recs, locateRows())
	assert.Empty(t, recs[0].URN)
	assert.Nil(t, recs[0].Location)
}

func TestLocateRecommendations_EmptyInputs(t *testing.T) {
	t.Parallel()

	assert.NotPanics(t, func() { engine.LocateRecommendations(nil, locateRows()) })
	recs := []engine.Recommendation{{ResourceID: locateWebURN}}
	engine.LocateRecommendations(recs, nil)
	assert.Empty(t, recs[0].URN)
	assert.Nil(t, recs[0].Location)
}
