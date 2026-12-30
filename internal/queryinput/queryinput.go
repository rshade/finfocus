// Package queryinput holds the date and filter-syntax rules that every cost
// query shares, so a command and a web handler reject the same input with the
// same message. It is a leaf package: it imports only the standard library.
package queryinput

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// MaxPastYears is how far back a query date may reach.
	MaxPastYears = 5
	// MaxRangeDays is the longest period one query may cover.
	MaxRangeDays = 366

	// FilterKeyType filters by the whole resource type token.
	FilterKeyType = "type"
	// FilterKeyStatus filters by the Overview status.
	FilterKeyStatus = "status"
	// FilterKeyProvider filters by the billing cloud.
	FilterKeyProvider = "provider"
)

// ParseDate parses YYYY-MM-DD or RFC3339. It rejects a date after now and one
// more than MaxPastYears before it.
func ParseDate(value string, now time.Time) (time.Time, error) {
	parsed, _, err := parseDate(value, now)
	return parsed, err
}

// ParseEndDate parses an inclusive end bound by the rules of ParseDate. A
// date-only value means the last second of that UTC day, and an RFC3339 value
// is the instant it names.
func ParseEndDate(value string, now time.Time) (time.Time, error) {
	parsed, dateOnly, err := parseDate(value, now)
	if err != nil {
		return time.Time{}, err
	}
	if dateOnly {
		return parsed.AddDate(0, 0, 1).Add(-time.Second), nil
	}
	return parsed, nil
}

// RangeDays returns the whole days from from to to, and whether a query may cover
// them.
func RangeDays(from, to time.Time) (int, bool) {
	days := int(to.Sub(from) / (24 * time.Hour)) //nolint:mnd // hours in a day
	return days, days <= MaxRangeDays
}

func parseDate(value string, now time.Time) (time.Time, bool, error) {
	dateOnly := true
	parsed, err := time.Parse(time.DateOnly, value)
	if err != nil {
		dateOnly = false
		if parsed, err = time.Parse(time.RFC3339, value); err != nil {
			return time.Time{}, false, fmt.Errorf(
				"unable to parse date: %s (use YYYY-MM-DD or RFC3339): %w", value, err)
		}
	}
	if parsed.After(now) {
		return time.Time{}, false, fmt.Errorf("date cannot be in the future: %s", value)
	}
	if parsed.Before(now.AddDate(-MaxPastYears, 0, 0)) {
		return time.Time{}, false, fmt.Errorf(
			"date too far in past: %s (max %d years ago)", value, MaxPastYears)
	}
	return parsed, dateOnly, nil
}

// ValidateFilters checks that every filter is key=value with a known key and a
// value.
func ValidateFilters(filters []string) error {
	for _, filter := range filters {
		key, value, found := strings.Cut(filter, "=")
		if !found {
			return fmt.Errorf(
				"invalid filter %q: expected key=value format (allowed keys: type, status, provider)", filter)
		}
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			return fmt.Errorf("invalid filter %q: key and value must be non-empty", filter)
		}
		if !slices.Contains([]string{FilterKeyType, FilterKeyStatus, FilterKeyProvider}, key) {
			return fmt.Errorf("unknown filter key %q (allowed: type, status, provider)", key)
		}
	}
	return nil
}
