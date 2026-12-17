package writers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/writers"
)

func TestWriteResultDisplay(t *testing.T) {
	t.Parallel()

	res := writers.WriteResult{
		Stack:             "myorg/myproj/dev",
		StackVersion:      42,
		DryRun:            true,
		UsageProfile:      "default",
		Currency:          "USD",
		AnnotationBytes:   3840,
		ProjectedCoverage: engine.TotalCoverage{Priced: 19, Unpriced: 35},
		ActualCoverage:    engine.TotalCoverage{Priced: 18, Unpriced: 36},
		Outcomes: []writers.WriteOutcome{
			{
				Target: "finfocus:projected",
				Kind:   writers.OutcomeKindTag,
				Status: writers.OutcomeSkipped,
				Value:  "173.61 USD",
			},
			{Target: "finfocus:mtd", Kind: writers.OutcomeKindTag, Status: writers.OutcomeFailed, Reason: "timeout"},
			{
				Target: "finfocus:unpriced", Kind: writers.OutcomeKindTag, Status: writers.OutcomeFailed,
				Value: "35", Reason: "timeout",
			},
			{Target: "finfocus:projected", Kind: writers.OutcomeKindTag, Status: writers.OutcomeAlreadyAbsent},
			{
				Target:    "finfocus-cost",
				Kind:      writers.OutcomeKindAnnotation,
				Status:    writers.OutcomeSkipped,
				SizeBytes: 3840,
			},
		},
	}

	assert.Equal(t, writers.ResultDisplay{
		Stack:    "myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)",
		Coverage: "projected 19/54 priced (35 unpriced), mtd 18/54 priced, annotation 3840 bytes",
		Outcomes: []writers.OutcomeDisplay{
			{Target: "finfocus:projected", Status: "skipped", Detail: "173.61 USD"},
			{Target: "finfocus:mtd", Status: "failed", Detail: "timeout"},
			{Target: "finfocus:unpriced", Status: "failed", Detail: "35 (timeout)"},
			{Target: "finfocus:projected", Status: "already_absent", Detail: "-"},
			{Target: "finfocus-cost", Status: "skipped", Detail: "3840 bytes"},
		},
	}, res.Display())

	res.DryRun = false
	assert.Contains(t, res.Display().Stack, "currency USD, live)")
}

func TestWriteResultDisplay_NamesTheRequestedAndEffectiveBasis(t *testing.T) {
	t.Parallel()

	res := writers.WriteResult{
		Stack: "o/p/s", StackVersion: 3, UsageProfile: "default", Currency: "USD",
		ProjectedBasis: "billed", EffectiveBasis: "billed",
	}
	assert.Equal(t, "o/p/s (update version 3, profile default, basis billed, currency USD, live)",
		res.Display().Stack, "a homogeneous billed total keeps the billed label")
	assert.Empty(t, res.Display().BasisNote)

	res.EffectiveBasis = "mixed"
	res.BasisNote = "Total mixes bases: 1 billed, 2 list price."
	display := res.Display()
	assert.Equal(t, "o/p/s (update version 3, profile default, basis billed (effective mixed), currency USD, live)",
		display.Stack)
	assert.Equal(t, "Total mixes bases: 1 billed, 2 list price.", display.BasisNote)

	res.EffectiveBasis = "list"
	res.BasisNote = ""
	assert.Contains(t, res.Display().Stack, "basis billed (effective list)")
}
