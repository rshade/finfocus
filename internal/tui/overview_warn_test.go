package tui

import (
	"context"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
)

func TestBuildOverviewTable_WarnColumn(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rows := []engine.OverviewRow{
		{
			URN: "my-instance", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
			Warnings: []engine.OverviewWarning{engine.WarnDrift, engine.WarnError},
		},
		{
			URN: "my-bucket", Type: "aws:s3/bucket:Bucket", Status: engine.StatusCreating,
			Warnings: []engine.OverviewWarning{engine.WarnNew},
		},
	}
	model, _ := NewOverviewModel(ctx, rows, len(rows), nil, nil)
	model.width = 140
	view := model.buildOverviewTable().View()
	t.Logf("overview table:\n%s", view)
	assert.Contains(t, view, "Warn")
	assert.Contains(t, view, "drift+1")
	assert.Contains(t, view, "new")
	assert.NotContains(t, view, "drift,error")
	assert.NotContains(t, view, "estimate")
	assert.NotContains(t, view, "stale")
}

func TestFormatOverviewWarnCell(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "-", formatOverviewWarnCell(nil))
	assert.Equal(t, "drift", formatOverviewWarnCell([]engine.OverviewWarning{engine.WarnDrift}))
	assert.Equal(t, "new", formatOverviewWarnCell([]engine.OverviewWarning{engine.WarnNew}))
	assert.Equal(t, "drift+1", formatOverviewWarnCell([]engine.OverviewWarning{engine.WarnDrift, engine.WarnError}))
	assert.Equal(t, "drift+2", formatOverviewWarnCell([]engine.OverviewWarning{
		engine.WarnDrift, engine.WarnError, engine.WarnNew,
	}))
	assert.Equal(t, "estimate", formatOverviewWarnCell([]engine.OverviewWarning{engine.WarnEstimate}))
	assert.LessOrEqual(t, utf8.RuneCountInString("estimate"), colWidthWarn)
	assert.Equal(t, "calc", formatOverviewWarnCell([]engine.OverviewWarning{engine.WarnCalculated}))
	assert.LessOrEqual(t, utf8.RuneCountInString("calc"), colWidthWarn)
	assert.Equal(t, "calc+1", formatOverviewWarnCell([]engine.OverviewWarning{
		engine.WarnCalculated, engine.WarnEstimate,
	}))
	assert.LessOrEqual(t, utf8.RuneCountInString("calc+1"), colWidthWarn)
}

func TestBuildOverviewTable_EstimateWarnFits(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rows := []engine.OverviewRow{{
		URN: "my-instance", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
		Warnings: []engine.OverviewWarning{engine.WarnEstimate},
	}}
	model, _ := NewOverviewModel(ctx, rows, len(rows), nil, nil)
	model.width = 120
	view := model.buildOverviewTable().View()
	assert.Contains(t, view, "estimate")
	assert.NotContains(t, view, "estimate+0")
}

func TestBuildOverviewTable_CalculatedWarnFits(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	alone := engine.OverviewRow{
		URN: "my-instance", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
		Warnings: []engine.OverviewWarning{engine.WarnCalculated},
	}
	withMore := engine.OverviewRow{
		URN: "my-bucket", Type: "aws:s3/bucket:Bucket", Status: engine.StatusActive,
		Warnings: []engine.OverviewWarning{engine.WarnCalculated, engine.WarnEstimate},
	}
	model, _ := NewOverviewModel(ctx, []engine.OverviewRow{alone, withMore}, 2, nil, nil)
	model.width = 120
	view := model.buildOverviewTable().View()
	assert.Contains(t, view, "calc")
	assert.Contains(t, view, "calc+1")
	assert.LessOrEqual(t, utf8.RuneCountInString("calc+1"), colWidthWarn)
}

func TestBuildOverviewTable_EstimateWithErrorKeepsTheCount(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	row := engine.OverviewRow{
		URN: "my-instance", Type: "aws:ec2/instance:Instance", Status: engine.StatusActive,
		Warnings: []engine.OverviewWarning{engine.WarnError, engine.WarnEstimate},
	}
	model, _ := NewOverviewModel(ctx, []engine.OverviewRow{row}, 1, nil, nil)
	model.width = 120
	assert.Contains(t, model.buildOverviewTable().View(), "error+1")
}
