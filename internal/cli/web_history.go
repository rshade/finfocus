package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rshade/finfocus/internal/config"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/tui/detail"
	"github.com/rshade/finfocus/internal/webui"
)

// historyView answers the dashboard's `cost history view` for the session
// stack through readHistoryView, the function runView uses, plus the global
// budget the CLI chart draws. Like runView, it opens the database before it
// parses the dates, so a stack with no history answers that first.
func (d *webData) historyView(ctx context.Context, query webui.HistoryViewQuery) (webui.HistoryViewResult, error) {
	db, stack, err := d.openSessionHistory(ctx)
	if err != nil {
		return webui.HistoryViewResult{}, err
	}
	defer func() { _ = db.Close() }()
	from, to, err := historyViewBounds(query.From, query.To)
	if err != nil {
		return webui.HistoryViewResult{}, err
	}
	doc, err := readHistoryView(db, stack, from, to, history.CurrencyChoice{
		Currency: query.Currency,
		Strict:   query.Strict,
	})
	if err != nil {
		return webui.HistoryViewResult{}, err
	}
	result := webui.HistoryViewResult{Document: doc}
	if cfg := d.historyConfig(); cfg != nil {
		result.Thresholds = history.ChartBudgets(cfg.Cost.Budgets, doc.Snapshots)
		if thresholds := result.Thresholds; len(thresholds) > 0 && thresholds[0].Provider == "" {
			result.Budget = &thresholds[0].Amount
			result.BudgetCurrency = cfg.Cost.Budgets.GetGlobalCurrency()
		}
	}
	return result, nil
}

// historyDiff answers the dashboard's `cost history diff` for the session
// stack through readHistoryDiff, the function runDiff uses.
func (d *webData) historyDiff(ctx context.Context, query webui.HistoryDiffQuery) (history.DiffDocument, error) {
	diffQuery := historyDiffQuery{From: query.From, To: query.To, Threshold: query.Threshold}
	if err := checkDiffInputs(diffQuery); err != nil {
		return history.DiffDocument{}, err
	}
	db, stack, err := d.openSessionHistory(ctx)
	if err != nil {
		return history.DiffDocument{}, err
	}
	defer func() { _ = db.Close() }()
	diff, err := readHistoryDiff(db, diffQuery)
	if err != nil {
		return history.DiffDocument{}, err
	}
	return history.NewDiffDocument(stack, diff), nil
}

// historyResource loads one resource's series through loadDetailHistory, the
// function behind the overview and cost TUI detail views.
func (d *webData) historyResource(ctx context.Context, id string) ([]webui.HistoryPoint, error) {
	stack, err := d.historyStack(ctx)
	if err != nil {
		return nil, err
	}
	points, err := loadDetailHistory(ctx, d.historyDirOverride, stack, id)
	if errors.Is(err, detail.ErrHistorySkipped) {
		return nil, fmt.Errorf("%w: %w", history.ErrNoCostHistory, err)
	}
	if err != nil {
		return nil, err
	}
	out := make([]webui.HistoryPoint, len(points))
	for i, point := range points {
		out[i] = webui.HistoryPoint{Timestamp: point.Timestamp, Amount: point.Amount, Currency: point.Currency}
	}
	return out, nil
}

// dailyPoints reads the session stack's stored daily actuals, complete UTC
// days only: the web handler passes them through engine.SelectAnomalies, the
// same function the CLI command applies. A stack without a daily file is an
// empty series, not a failure.
func (d *webData) dailyPoints(ctx context.Context) ([]history.DailyPoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unlock, err := d.lock(ctx)
	if err != nil {
		return nil, err
	}
	// The stack and the project come from one snapshot, read under one hold of
	// the gate: a preview can replace the snapshot between two holds.
	stack := d.forecastStack()
	// The project comes from the loaded snapshot's Pulumi URNs, the same rule
	// the CLI command reads from its loaded rows: a fully qualified stack
	// carries its own project anyway, and a bare one would otherwise miss the
	// file the collector wrote and fall back to a legacy name.
	project := d.snapshotProject()
	unlock()
	return loadDailyAnomalySeries(
		ctx, d.historyDirOverride, stack, project, engine.DateRange{}, time.Now(), false,
	)
}

// snapshotProject names the project the session's loaded snapshot identifies.
// It is empty when the session loaded no snapshot with URNs. The gate is
// already held when this runs.
func (d *webData) snapshotProject() string {
	project, _ := snapshotIdentity(d.snapshot)
	return project
}

// snapshotIdentity is the project and stack of the first Pulumi URN among the
// snapshot's state, component, and step entries. The components include the
// stack itself, so a stack with no resources left still has an identity.
func snapshotIdentity(snapshot *stackload.Snapshot) (string, string) {
	if snapshot == nil {
		return "", ""
	}
	for i := range snapshot.State {
		if project := history.ProjectFromURN(snapshot.State[i].URN); project != "" {
			return project, history.StackFromURN(snapshot.State[i].URN)
		}
	}
	for _, urn := range snapshot.ComponentURNs {
		if project := history.ProjectFromURN(urn); project != "" {
			return project, history.StackFromURN(urn)
		}
	}
	for i := range snapshot.Steps {
		if project := history.ProjectFromURN(snapshot.Steps[i].URN); project != "" {
			return project, history.StackFromURN(snapshot.Steps[i].URN)
		}
	}
	return "", ""
}

// historyStack reads the session stack under the query gate and releases the
// gate before any history file is opened.
func (d *webData) historyStack(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	unlock, err := d.lock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	return d.forecastStack(), nil
}

// openSessionHistory resolves the session stack's database the way
// resolveHistoryCommandTarget does, with the merged config's workspace
// setting in place of the flag, and opens it read-only.
func (d *webData) openSessionHistory(ctx context.Context) (*history.CostDB, string, error) {
	return d.openProjectHistory(ctx, currentProjectName())
}

// openProjectHistory is openSessionHistory for a Pulumi stack of project.
func (d *webData) openProjectHistory(ctx context.Context, project string) (*history.CostDB, string, error) {
	stack, err := d.historyStack(ctx)
	if err != nil {
		return nil, "", err
	}
	cfg := d.historyConfig()
	includeWorkspace := cfg != nil && cfg.Cost.Terraform.IncludeWorkspace
	target, ok, err := terraformHistoryTargetContext(ctx, d.historyDirOverride, includeWorkspace)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		if strings.TrimSpace(stack) == "" {
			return nil, "", fmt.Errorf("%w: the session has no stack", history.ErrNoCostHistory)
		}
		if target, err = resolveHistoryTargetFor(d.historyDirOverride, stack, project); err != nil {
			return nil, "", err
		}
	}
	db, err := openHistoryTargetReadOnly(target)
	if err != nil {
		return nil, "", err
	}
	return db, target.Stack, nil
}

// withMergedConfig records the project-merged config the root command built.
func (d *webData) withMergedConfig(cfg *config.Config) *webData {
	d.mergedCfg = cfg
	return d
}

// historyConfig is the config the CLI history commands read: the merged project
// and global config when the root command initialized it, else the session's.
func (d *webData) historyConfig() *config.Config {
	if d.mergedCfg != nil {
		return d.mergedCfg
	}
	return d.params.cfg
}
