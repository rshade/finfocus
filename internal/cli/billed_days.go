package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
)

// billedDaysTargetTimeout bounds the OpenTofu and git calls that name a
// Terraform root. A save ignores cancellation, so a stuck one would hold the
// command open.
const billedDaysTargetTimeout = 5 * time.Second

var errBilledDaysTarget = errors.New("finding the Terraform root took too long")

// actualFetches collects the actual costs that one operation fetches, so its
// billed days are written together after the result is shown.
type actualFetches struct {
	mu   sync.Mutex
	list []engine.ActualCostFetch
}

// collectActualFetches returns a context whose actual-cost fetches are added to
// the returned collection.
func collectActualFetches(ctx context.Context) (context.Context, *actualFetches) {
	fetches := &actualFetches{}
	return engine.WithActualCostRecorder(ctx, fetches), fetches
}

// RecordActualCosts implements engine.ActualCostRecorder.
func (f *actualFetches) RecordActualCosts(fetch engine.ActualCostFetch) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list = append(f.list, fetch)
}

func (f *actualFetches) all() []engine.ActualCostFetch {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list)
}

// billedDaySaver keeps the billed days of one stack that a command or a
// dashboard stack fetched anyway. A provider returns them for a short time only.
//
// Nobody asked for this write, so it never fails its caller. It does nothing
// when history is off, on a dry run, or when the resources do not say which
// stack they belong to. A failure is one warning on stderr.
type billedDaySaver struct {
	stderr io.Writer
	dryRun bool
	// stack is the --stack value, empty when none was given.
	stack string
	// terraformInput is an explicit Terraform state or plan file.
	terraformInput string
	// includeWorkspace is the Terraform workspace setting that names the root.
	includeWorkspace bool
	// historyDir and now replace the resolved directory and the clock in tests.
	historyDir string
	now        func() time.Time
	// targetTimeout is billedDaysTargetTimeout, and shorter in tests.
	targetTimeout time.Duration

	// writing keeps this process from waiting on its own file lock.
	writing    sync.Mutex
	background sync.WaitGroup

	mu sync.Mutex
	// pending holds fetches that wait for the background save that is running.
	pending  []engine.ActualCostFetch
	saving   bool
	holding  bool
	held     []string
	reported map[string]struct{}
}

// newBilledDaySaver reads cmd now: a command is not safe to read from the
// dashboard's queries, which save at the same time.
func newBilledDaySaver(cmd *cobra.Command, stack, terraformInput string) *billedDaySaver {
	stderr := io.Discard
	if cmd != nil {
		stderr = cmd.ErrOrStderr()
	}
	return &billedDaySaver{
		stderr: stderr, dryRun: dryRunRequested(cmd),
		stack: stack, terraformInput: terraformInput, includeWorkspace: terraformIncludeWorkspace(cmd),
		now: time.Now, targetTimeout: billedDaysTargetTimeout, reported: map[string]struct{}{},
	}
}

// save writes the billed days in fetches. A canceled operation saves nothing.
func (s *billedDaySaver) save(ctx context.Context, fetches *actualFetches) {
	if ctx.Err() != nil {
		return
	}
	// The write is short, and stopping it partway would only lose the days.
	ctx = context.WithoutCancel(ctx)
	cfg := config.GetGlobalConfig()
	if cfg == nil {
		cfg = config.New()
	}
	if !automaticHistoryEnabled(cfg) || s.dryRun {
		return
	}
	all := fetches.all()
	now := s.now()
	billed := engine.SettledBilledDays(all)
	if len(billed) == 0 {
		return
	}
	points, unusable, rejected := billedDayPoints(billed, now)
	keep := append(unpricedResources(all), unusable...)

	s.writing.Lock()
	defer s.writing.Unlock()
	target, known, err := s.target(ctx, fetchedResources(all))
	if err != nil {
		s.report(fmt.Sprintf("Warning: billed days were not saved: %v", err))
		return
	}
	if !known {
		logging.FromContext(ctx).Debug().Ctx(ctx).
			Str("component", "history").
			Str("operation", "save_billed_days").
			Msg("the resources do not name one stack that matches the command, so billed days are not saved")
		return
	}
	// Resolving the directory can create it, so the target must be known first.
	dir := s.historyDir
	if dir == "" {
		dir = gatedHistoryDir(ctx, cfg)
	}
	if len(points) == 0 {
		name, nameErr := history.DailyFileNameFor(target.Project, target.Stack)
		s.report(unsavedWarning(filepath.Join(dir, name), cmp.Or(nameErr, rejected)))
		return
	}
	done, err := writeDailyActuals(
		dir, target, history.UniqueDailyPoints(points), costHistoryRetention(ctx, cfg, dir), now, keep)
	if done.pruned > 0 {
		logging.FromContext(ctx).Info().Ctx(ctx).
			Str("component", "history").
			Str("operation", "save_billed_days").
			Int("pruned", done.pruned).
			Str("path", done.path).
			Msg("removed billed days past the age limit")
	}
	if done.upgraded {
		s.report(fmt.Sprintf(
			"Notice: upgraded %s to save billed days. FinFocus v0.5.19 and earlier can't read it any more.",
			done.path,
		))
	}
	switch {
	case err != nil:
		s.report(unsavedWarning(done.path, err))
	case rejected != nil:
		s.report(fmt.Sprintf("Warning: some billed days were not saved to %s: %v", done.path, rejected))
	}
}

func unsavedWarning(path string, err error) string {
	reason := err.Error()
	switch {
	case history.DailyFileInUse(err):
		reason = "another process is using the file"
	case strings.Contains(reason, path):
		return "Warning: billed days were not saved: " + reason
	}
	return fmt.Sprintf("Warning: billed days were not saved to %s: %s", path, reason)
}

// saveInBackground is save for a caller that must answer first. wait joins it.
// The caller's context ends with its answer, which must not stop the save.
func (s *billedDaySaver) saveInBackground(ctx context.Context, fetches *actualFetches) {
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, fetches.all()...)
	if s.saving {
		return
	}
	s.saving = true
	ctx = context.WithoutCancel(ctx)
	s.background.Go(func() {
		for batch := s.nextBatch(); batch != nil; batch = s.nextBatch() {
			s.save(ctx, batch)
		}
	})
}

// nextBatch takes everything that is waiting, so a locked file delays shutdown
// by one more try however many queries ran. It is nil when nothing waits.
func (s *billedDaySaver) nextBatch() *actualFetches {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		s.saving = false
		return nil
	}
	batch := &actualFetches{list: s.pending}
	s.pending = nil
	return batch
}

// wait returns when every background save has finished.
func (s *billedDaySaver) wait() {
	s.background.Wait()
}

// target names the file `cost history collect-daily` uses for the resources.
// Pulumi resources name their own project and stack, and --stack must agree.
// Terraform resources do not, so they belong to the root in the working
// directory, unless an explicit input came from somewhere else.
func (s *billedDaySaver) target(
	ctx context.Context, ids []string,
) (historyTarget, bool, error) {
	project, stack := history.ProjectFromURN(ids[0]), history.StackFromURN(ids[0])
	for _, id := range ids {
		if history.ProjectFromURN(id) != project || history.StackFromURN(id) != stack {
			return historyTarget{}, false, nil
		}
	}
	if project != "" && stack != "" {
		wantProject, wantStack := history.SplitStack(s.stack)
		if (wantProject != "" && wantProject != project) || (wantStack != "" && wantStack != stack) {
			return historyTarget{}, false, nil
		}
		return historyTarget{Project: project, Stack: stack}, true, nil
	}
	if s.terraformInput != "" && !inWorkingDirectory(s.terraformInput) {
		return historyTarget{}, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.targetTimeout)
	defer cancel()
	target, known, err := terraformHistoryTargetContext(ctx, "", s.includeWorkspace)
	if ctx.Err() != nil {
		// A Git lookup that was cut off looks like a root outside Git, which has
		// another file.
		return historyTarget{}, false, errBilledDaysTarget
	}
	return target, known, err
}

func inWorkingDirectory(path string) bool {
	// Abs comes first: it follows $PWD, which can be a link to the directory.
	file, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	file, err = filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}
	root, err := filepath.Abs(".")
	if err != nil {
		return false
	}
	root, err = filepath.EvalSymlinks(root)
	return err == nil && filepath.Dir(file) == root
}

// billedDayPoints also returns the resources whose amounts can't be stored, and
// the first reason. A day is stored for a URN as a whole or not at all, so those
// get no points, even for another cloud resource under the same URN.
func billedDayPoints(billed []engine.BilledDays, now time.Time) ([]history.DailyPoint, []string, error) {
	var points []history.DailyPoint
	var unusable []string
	var rejected error
	for _, days := range billed {
		owner := history.DailyOwner{
			ResourceID: days.ResourceID, CloudIdentity: days.CloudIdentity, ARN: days.CloudARN,
		}
		built, err := history.PointsFromObservations(owner, observedCosts(days.Observations), now)
		if err != nil {
			rejected = cmp.Or(rejected, err)
			unusable = append(unusable, days.ResourceID)
			continue
		}
		points = append(points, built...)
	}
	points = slices.DeleteFunc(points, func(point history.DailyPoint) bool {
		return slices.Contains(unusable, point.ResourceID)
	})
	return points, unusable, rejected
}

func fetchedResources(fetches []engine.ActualCostFetch) []string {
	var ids []string
	for _, fetch := range fetches {
		for _, row := range fetch.Rows {
			ids = append(ids, row.Resource.ID)
		}
	}
	return ids
}

// unpricedResources are the resources no plugin answered for. Their stored days
// are not pruned: nothing newer replaced them in this run.
func unpricedResources(fetches []engine.ActualCostFetch) []string {
	var ids []string
	for _, fetch := range fetches {
		for _, row := range fetch.Rows {
			if row.Result == nil || row.Result.Error != nil {
				ids = append(ids, row.Resource.ID)
			}
		}
	}
	return ids
}

// hold keeps messages back while something else owns the terminal.
func (s *billedDaySaver) hold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holding = true
}

// release prints the held messages, and later ones as they come.
func (s *billedDaySaver) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holding = false
	for _, message := range s.held {
		_, _ = fmt.Fprintln(s.stderr, message)
	}
	s.held = nil
}

// report prints a message once, however often the dashboard repeats a query.
func (s *billedDaySaver) report(message string) {
	message = strings.TrimSpace(message)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, seen := s.reported[message]; seen {
		return
	}
	s.reported[message] = struct{}{}
	if s.holding {
		s.held = append(s.held, message)
		return
	}
	_, _ = fmt.Fprintln(s.stderr, message)
}
