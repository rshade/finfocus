package engine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const monthsPerYear = 12

// ParseCommitmentTermMonths parses free-text commitment terms such as
// "1 Year", "3yr", "ONE_YEAR", "THREE_YEARS" or "36 months" into months.
// Returns (0, false) for empty, non-positive, or unparseable terms.
func ParseCommitmentTermMonths(term string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(term))
	if strings.HasPrefix(s, "-") {
		return 0, false
	}
	s = strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(s)), " ")
	// The count is the leading digits, or a spelled-out number AWS uses.
	unit := strings.TrimLeft(s, "0123456789")
	count, err := strconv.Atoi(s[:len(s)-len(unit)])
	if err != nil {
		word, rest, _ := strings.Cut(s, " ")
		count, unit = slices.Index([]string{"one", "two", "three"}, word)+1, rest
	}
	if count <= 0 {
		return 0, false
	}
	switch strings.TrimSpace(unit) {
	case "y", "yr", "yrs", "year", "years":
		return count * monthsPerYear, true
	case "m", "mo", "mos", "month", "months":
		return count, true
	default:
		return 0, false
	}
}

// commitmentTermMonths returns the term of a commitment recommendation.
func commitmentTermMonths(rec Recommendation) (int, bool) {
	if rec.ActionDetail == nil || rec.ActionDetail.Commitment == nil {
		return 0, false
	}
	return ParseCommitmentTermMonths(rec.ActionDetail.Commitment.Term)
}

// HasCommitmentTerm reports whether any recommendation is a commitment whose
// term AnnotateCommitmentSupportWarnings can read.
func HasCommitmentTerm(recs []Recommendation) bool {
	return slices.ContainsFunc(recs, func(rec Recommendation) bool {
		_, ok := commitmentTermMonths(rec)
		return ok
	})
}

// AnnotateCommitmentSupportWarnings sets SupportWarning on each commitment
// recommendation whose term, started now, runs past the standard-support end
// of a stack resource it covers. Without a readable term or support dates the
// recommendation is left unchanged.
func AnnotateCommitmentSupportWarnings(recs []Recommendation, resources []ResourceSupport, now time.Time) {
	index := newResourceIndex(len(resources), func(i int) (string, string) {
		return resources[i].URN, resources[i].CloudID
	})
	for i := range recs {
		months, ok := commitmentTermMonths(recs[i])
		if !ok {
			continue
		}
		earliest, affected := earliestSupportEnd(
			coveredResources(recs[i], resources, index),
			now.UTC().AddDate(0, months, 0),
		)
		if affected == 0 {
			continue
		}
		plural := "s"
		if affected == 1 {
			plural = ""
		}
		recs[i].SupportWarning = fmt.Sprintf(
			"Commitment term (%s) extends past standard support end %s for %d resource%s",
			strings.TrimSpace(recs[i].ActionDetail.Commitment.Term), earliest.UTC().Format(time.DateOnly),
			affected, plural,
		)
	}
}

// earliestSupportEnd returns the earliest standard-support end before termEnd
// among the covered resources, and how many end before it.
func earliestSupportEnd(covered []ResourceSupport, termEnd time.Time) (time.Time, int) {
	var earliest time.Time
	affected := 0
	for _, resource := range covered {
		end, ok := resource.Lifecycle.StandardSupportEnd()
		if !ok || !end.Before(termEnd) {
			continue
		}
		if affected == 0 || end.Before(earliest) {
			earliest = end
		}
		affected++
	}
	return earliest, affected
}

// coveredResources matches resources by the SKU or instance family the commitment
// names, or, when it names none, takes the one resource its ID names. A region on
// both sides must agree.
func coveredResources(rec Recommendation, resources []ResourceSupport, index resourceIndex) []ResourceSupport {
	var info RecommendationResourceInfo
	if rec.ResourceInfo != nil {
		info = *rec.ResourceInfo
	}
	want := strings.ToLower(strings.TrimSpace(info.SKU))
	candidates := resources
	if want == "" {
		i, ok := index.match(rec.ResourceID)
		if !ok {
			return nil
		}
		candidates = resources[i : i+1]
	}
	var covered []ResourceSupport
	for _, resource := range candidates {
		if info.Region != "" && resource.Region != "" && !strings.EqualFold(info.Region, resource.Region) {
			continue
		}
		have := strings.ToLower(strings.TrimSpace(resource.SKU))
		if want == "" || have == want || strings.HasPrefix(have, want+".") {
			covered = append(covered, resource)
		}
	}
	return covered
}
