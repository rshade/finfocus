package blame_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/blame"
)

// testNow is a Tuesday afternoon. Its settled cutoff is 2026-12-27T00:00:00Z.
func testNow() time.Time { return time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC) }

func TestParseQueryDefaults(t *testing.T) {
	t.Parallel()
	query, err := blame.ParseQuery(blame.RawQuery{}, testNow())
	require.NoError(t, err)
	assert.Equal(t, blame.Query{
		From:              time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		To:                time.Date(2026, 12, 26, 23, 59, 59, 0, time.UTC),
		Direction:         blame.DirectionIncrease,
		CorrelationWindow: 48 * time.Hour,
		MinDelta:          1,
	}, query)
}

func TestParseQueryValues(t *testing.T) {
	t.Parallel()
	query, err := blame.ParseQuery(blame.RawQuery{
		From: "2026-12-20", To: "2026-12-20", Direction: "all", URN: "urn:pulumi:dev::p::t::n",
		Filter: []string{"provider=aws"}, CorrelationWindow: "720h", MinDelta: "0",
	}, testNow())
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), query.From)
	assert.Equal(t, time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC), query.To, "one whole day")
	assert.True(t, query.ToExplicit)
	assert.Equal(t, blame.DirectionAll, query.Direction)
	assert.Equal(t, "urn:pulumi:dev::p::t::n", query.URN)
	assert.Equal(t, []string{"provider=aws"}, query.Filter)
	assert.Equal(t, 720*time.Hour, query.CorrelationWindow)
	assert.Zero(t, query.MinDelta)

	query, err = blame.ParseQuery(blame.RawQuery{
		From: "2026-12-20T06:00:00+02:00", To: "2026-12-21T12:00:00Z",
	}, testNow())
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC), query.From)
	assert.Equal(t, time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC), query.To, "an RFC3339 bound is an instant")

	query, err = blame.ParseQuery(blame.RawQuery{From: "2026-12-21"}, testNow())
	require.NoError(t, err)
	assert.False(t, query.ToExplicit)
}

func TestParseQueryRejects(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		raw  blame.RawQuery
		want string
	}{
		"from":              {blame.RawQuery{From: "yesterday"}, "parsing 'from' date"},
		"to":                {blame.RawQuery{To: "12/26/2026"}, "parsing 'to' date"},
		"order":             {blame.RawQuery{From: "2026-12-26", To: "2026-12-20"}, "'to' date must be after 'from' date"},
		"from past default": {blame.RawQuery{From: "2026-12-28"}, "last settled day (2026-12-26)"},
		"to before default": {blame.RawQuery{To: "2026-12-10"}, "defaults to 2026-12-20"},
		"direction":         {blame.RawQuery{Direction: "sideways"}, "unsupported direction"},
		"window syntax":     {blame.RawQuery{CorrelationWindow: "two days"}, "correlation window"},
		"window zero":       {blame.RawQuery{CorrelationWindow: "0s"}, "correlation window"},
		"window negative":   {blame.RawQuery{CorrelationWindow: "-1h"}, "correlation window"},
		"window long":       {blame.RawQuery{CorrelationWindow: "720h1s"}, "correlation window"},
		"window half":       {blame.RawQuery{CorrelationWindow: "500ms"}, "whole number of seconds"},
		"window fraction":   {blame.RawQuery{CorrelationWindow: "48h0m0.5s"}, "whole number of seconds"},
		"delta syntax":      {blame.RawQuery{MinDelta: "lots"}, "minimum daily delta"},
		"delta negative":    {blame.RawQuery{MinDelta: "-0.01"}, "minimum daily delta"},
		"delta nan":         {blame.RawQuery{MinDelta: "NaN"}, "minimum daily delta"},
		"delta infinite":    {blame.RawQuery{MinDelta: "+Inf"}, "minimum daily delta"},
		"urn":               {blame.RawQuery{URN: strings.Repeat("u", 1025)}, "1024 bytes"},
		"filter":            {blame.RawQuery{Filter: []string{"region=x"}}, "unknown filter key"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := blame.ParseQuery(tc.raw, testNow())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestReportJSONKeepsEmptyInflections(t *testing.T) {
	t.Parallel()
	body, err := json.Marshal(blame.Report{Inflections: []blame.SpendInflection{}})
	require.NoError(t, err)
	assert.Contains(t, string(body), `"inflections":[]`)
	assert.NotContains(t, string(body), `"display"`)
}
