package queryinput_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rshade/finfocus/internal/queryinput"
)

func testNow() time.Time { return time.Date(2026, 12, 29, 15, 4, 5, 0, time.UTC) }

func TestParseDate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input string
		want        time.Time
		wantErr     string
	}{
		{name: "date only", input: "2026-12-20", want: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)},
		{name: "rfc3339", input: "2026-12-20T10:30:00Z", want: time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)},
		{
			name:    "malformed",
			input:   "12/20/2026",
			wantErr: "unable to parse date: 12/20/2026 (use YYYY-MM-DD or RFC3339)",
		},
		{name: "empty", input: "", wantErr: "unable to parse date"},
		{name: "future", input: "2026-12-30", wantErr: "date cannot be in the future: 2026-12-30"},
		{name: "too old", input: "2020-01-01", wantErr: "date too far in past: 2020-01-01 (max 5 years ago)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := queryinput.ParseDate(tc.input, testNow())
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.True(t, tc.want.Equal(got))
		})
	}
}

func TestParseEndDate(t *testing.T) {
	t.Parallel()

	end, err := queryinput.ParseEndDate("2026-12-20", testNow())
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC), end)

	end, err = queryinput.ParseEndDate("2026-12-29", testNow())
	require.NoError(t, err, "today is a valid day although its end is still ahead")
	assert.Equal(t, time.Date(2026, 12, 29, 23, 59, 59, 0, time.UTC), end)

	end, err = queryinput.ParseEndDate("2026-12-20T10:30:00Z", testNow())
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC), end.UTC(), "an RFC3339 bound is an instant")

	_, err = queryinput.ParseEndDate("2026-12-30", testNow())
	require.ErrorContains(t, err, "date cannot be in the future")
	_, err = queryinput.ParseEndDate("nope", testNow())
	require.ErrorContains(t, err, "unable to parse date")
}

func TestValidateFilters(t *testing.T) {
	t.Parallel()
	require.NoError(t, queryinput.ValidateFilters(nil))
	require.NoError(t, queryinput.ValidateFilters([]string{
		"type=aws:s3/bucket:Bucket", "status=active", "provider=aws",
	}))
	for _, tc := range []struct{ filter, want string }{
		{"nope", `invalid filter "nope": expected key=value format (allowed keys: type, status, provider)`},
		{"=value", `invalid filter "=value": key and value must be non-empty`},
		{"type=", `invalid filter "type=": key and value must be non-empty`},
		{"region=us-east-1", `unknown filter key "region" (allowed: type, status, provider)`},
	} {
		require.EqualError(t, queryinput.ValidateFilters([]string{"type=x", tc.filter}), tc.want)
	}
}
