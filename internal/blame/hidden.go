package blame

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/rshade/finfocus/internal/history"
)

// noiseFloor is the smallest daily change of a running resource that counts as
// a hidden shift, about 3.04 a month. A cent more on a resource that costs a few
// cents passes the relative rules, so without it nearly every stack would have
// hidden shifts. A proven creation or deletion is not noise and counts at any size.
const noiseFloor = 0.10

// hiddenShifts counts the shifts of one resource that only the minimum delta
// kept out of shown. It scores the days again without a minimum, because a shift
// resets the baseline, so finding the small ones in the first pass would change
// the others. A step can start under the minimum and pass it on the next day, so
// one that is in shown on a later day, before the next shift, is not counted.
func hiddenShifts(
	query Query, now time.Time, points []history.DailyPoint, evidence seriesEvidence, shown []shift,
) int {
	minimum := query.MinDelta
	query.MinDelta = 0
	count := 0
	all := scoreSeries(query, now, points, evidence).shifts
	for i, found := range all {
		size := math.Abs(found.observed - found.baseline)
		listed := slices.ContainsFunc(shown, func(s shift) bool {
			later := s.day.After(found.day) && (i+1 == len(all) || s.day.Before(all[i+1].day))
			return s.day.Equal(found.day) || later && reaches(size, minimum)
		})
		if !listed && (found.proven || reaches(size, noiseFloor)) {
			count++
		}
	}
	return count
}

func hiddenNote(count int) string {
	subject := "1 shift below the minimum daily change is"
	if count > 1 {
		subject = fmt.Sprintf("%d shifts below the minimum daily change are", count)
	}
	return subject + " not listed. To list every shift, run finfocus cost blame with --min-delta 0."
}
