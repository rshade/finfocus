package cli

import (
	"path/filepath"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/history"
)

// dailyWrite is what one write to a stack's daily actuals file did.
type dailyWrite struct {
	path   string
	pruned int
	// kept counts stored days that the write did not replace.
	kept int
	// upgraded reports that this write replaced an older format, which earlier
	// versions could read.
	upgraded bool
}

// writeDailyActuals stores points in target's daily actuals file and applies the
// age limit in retention. The file is open only for this call. Points of the
// resources in keep are not pruned. The result is filled in as far as the write
// got, so an upgrade is reported even when a later step fails.
func writeDailyActuals(
	dir string,
	target historyTarget,
	points []history.DailyPoint,
	retention config.CostHistoryRetention,
	now time.Time,
	keep []string,
) (dailyWrite, error) {
	var done dailyWrite
	name, err := history.DailyFileNameFor(target.Project, target.Stack)
	if err != nil {
		return done, err
	}
	done.path = filepath.Join(dir, name)
	db, err := history.OpenDailyDB(done.path, target.Project, target.Stack)
	if err != nil {
		return done, err
	}
	defer func() { _ = db.Close() }()
	done.upgraded = db.Upgraded()
	if done.kept, err = db.Replace(points); err != nil {
		return done, err
	}
	done.pruned, err = pruneDailyAge(db, retention, now, keep)
	return done, err
}

func pruneDailyAge(
	db *history.DailyDB, retention config.CostHistoryRetention, now time.Time, keep []string,
) (int, error) {
	cutoff, ok := dailyAgeCutoff(retention, now)
	if !ok {
		return 0, nil
	}
	return db.PruneBefore(cutoff, keep)
}

func dailyAgeCutoff(retention config.CostHistoryRetention, now time.Time) (time.Time, bool) {
	if !retention.AutoPrune || retention.MaxAgeDays <= 0 {
		return time.Time{}, false
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return today.AddDate(0, 0, -retention.MaxAgeDays), true
}
