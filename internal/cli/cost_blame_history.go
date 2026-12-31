package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/cloudhistory"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pulumicloud"
)

const (
	updateKindUpdate  = "update"
	updateKindDestroy = "destroy"

	// maxComparedUpdates bounds the exports that one report downloads.
	maxComparedUpdates  = 50
	exportDownloadLimit = 4
)

// blameHistoryDeps reads deployment history. A nil function is a source that
// this input does not have. None of them writes.
type blameHistoryDeps struct {
	// stack is the stack the sources below describe.
	stack history.StackContext
	// checkpoints returns every collected cost snapshot and its annotation.
	checkpoints func(context.Context) ([]history.CostSnapshot, []history.CostAnnotation, error)
	// page returns one page of `pulumi stack history --json`, newest first.
	page func(ctx context.Context, number int) ([]byte, error)
	// identities returns the cloud IDs seen in a period.
	identities func(from, to time.Time) ([]history.ResourceHistoryEntry, error)
	// cloud lists the updates Pulumi Cloud holds.
	cloud func(context.Context) (cloudhistory.UpdateListing, cloudhistory.Request, error)
	// required is true when an unreadable Pulumi Cloud must fail the report.
	required bool
}

// blameUpdate is one stack update from any source, with every kind and result.
type blameUpdate struct {
	blame.DeploymentEvent

	start  time.Time
	end    time.Time
	counts map[string]int
}

// explains reports whether the update can have changed deployed resources.
func (u blameUpdate) explains() bool {
	return (u.Kind == updateKindUpdate || u.Kind == updateKindDestroy) &&
		(u.Result == blame.ResultSucceeded || u.Result == blame.ResultFailed)
}

// updateID tells the updates of one stack apart.
type updateID struct {
	version int
	start   int64
	kind    string
}

func versionID(version int) updateID { return updateID{version: version} }

// id is the version when there is one. A self-managed backend records version 0
// for every update, so there the start time and the kind identify it.
func (u blameUpdate) id() updateID {
	if u.Version > 0 {
		return versionID(u.Version)
	}
	started := u.start
	if started.IsZero() {
		started = u.Timestamp
	}
	return updateID{start: started.Unix(), kind: u.Kind}
}

// updateChanges holds what each update changed, by URN.
type updateChanges map[updateID]map[string]blame.ResourceChangeSummary

// keptResources holds the URNs that the checkpoints on both sides of an update
// price the same. A replacement can leave the price as it was.
type keptResources map[updateID]map[string]bool

// blameHistory is the deployment evidence of one report.
type blameHistory struct {
	deployments []blame.Deployment
	source      string
	notes       []string

	client     pulumicloud.Client
	ref        pulumicloud.StackRef
	comparison updateComparison
}

// updateComparison is how far the exports of one report were compared.
type updateComparison struct {
	// tried holds the version of each update whose exports were asked for.
	tried map[int]bool
	// unread counts the updates whose exports could not be read.
	unread int
	// overLimit is true when maxComparedUpdates left an update out.
	overLimit bool
	// noCloud is true when an update needed Pulumi Cloud, which is not enabled.
	noCloud bool
	// unversioned is true when an update has no version to export.
	unversioned bool
}

func (c updateComparison) notes() []string {
	var notes []string
	if c.noCloud {
		notes = append(notes, "What the updates near these shifts changed is not fully verified. "+
			"For a stack in Pulumi Cloud, set cost.history.pulumi_cloud.enabled to auto to compare it before and "+
			"after each update.")
	}
	if c.unversioned {
		notes = append(notes, "Some updates near these shifts have no version number, as in a self-managed Pulumi "+
			"backend. The stack before and after them can't be compared, so what they changed is not fully verified.")
	}
	if c.overLimit {
		notes = append(notes, fmt.Sprintf(
			"Only %d updates were compared in full, newest first. Use a shorter correlation window to compare the rest.",
			maxComparedUpdates,
		))
	}
	if c.unread > 0 {
		notes = append(notes, fmt.Sprintf("Pulumi Cloud could not supply the resources of %s, "+
			"so what changed there is not verified.", pluralize(c.unread, "update", "updates")))
	}
	return notes
}

// loadBlameHistory reads the updates in (since, until] and what the local
// sources say they changed. compareUpdates adds what only an export shows.
func loadBlameHistory(
	ctx context.Context,
	deps blameHistoryDeps,
	since, until time.Time,
	resources []engine.ResourceDescriptor,
) (blameHistory, error) {
	result := blameHistory{source: blame.SourceUnavailable}
	if inputStackMismatch(resources, deps.stack) || inputProjectMismatch(resources, deps.stack) {
		result.notes = append(result.notes, "The input belongs to a different stack than the project's selected one, "+
			"so no deployment history was read. Run from that stack's project and select the stack.")
		return result, nil
	}
	cloudUpdates, err := result.readCloud(ctx, deps)
	if err != nil {
		return blameHistory{}, err
	}
	snapshots, checkpointUpdates := readCheckpoints(ctx, deps)
	inPeriod := func(update blameUpdate) bool {
		return update.explains() && update.Timestamp.After(since) && !update.Timestamp.After(until)
	}
	localUpdates := checkpointUpdates
	// Old checkpoints say nothing about the updates of this period.
	hasLocal := slices.ContainsFunc(checkpointUpdates, inPeriod)
	// The Pulumi CLI reads the same list from Pulumi Cloud, only slower.
	if result.client == nil {
		listed, ok := readStackHistory(ctx, deps, since)
		localUpdates, hasLocal = mergeUpdates(listed, checkpointUpdates), hasLocal || ok
	}
	if ctx.Err() != nil {
		return blameHistory{}, ctx.Err()
	}
	switch hasCloud := result.client != nil; {
	case hasCloud && hasLocal:
		result.source = blame.SourceMerged
	case hasCloud:
		result.source = blame.SourcePulumiCloud
	case hasLocal:
		result.source = blame.SourceLocal
	default:
		result.notes = append(result.notes, "No deployment history is available. "+
			"Run finfocus cost history collect, or set cost.history.pulumi_cloud.enabled to auto and log in to Pulumi Cloud.")
	}
	updates := mergeUpdates(cloudUpdates, localUpdates)
	changes, kept := checkpointChanges(snapshots, updates)
	addCreatedResources(ctx, changes, kept, updates, resources, deps, since, until)
	for _, update := range updates {
		if !inPeriod(update) {
			continue
		}
		result.deployments = append(result.deployments, blame.Deployment{
			DeploymentEvent: update.DeploymentEvent,
			Changes:         changes[update.id()],
			ResourceChanges: update.counts,
		})
	}
	return result, nil
}

// inputProjectMismatch reports whether the resources name another project than
// the one the history belongs to.
func inputProjectMismatch(resources []engine.ResourceDescriptor, stack history.StackContext) bool {
	project := projectOfResources(resources)
	return project != "" && stack.Project != "" && project != stack.Project
}

func (h *blameHistory) readCloud(ctx context.Context, deps blameHistoryDeps) ([]blameUpdate, error) {
	if deps.cloud == nil {
		return nil, nil
	}
	listing, request, err := deps.cloud(ctx)
	if err != nil {
		return nil, err
	}
	switch listing.Reason {
	case "":
	case string(pulumicloud.NonCloudBackend):
		return nil, nil
	default:
		h.notes = append(h.notes, fmt.Sprintf("Pulumi Cloud updates could not be read (%s).", listing.Reason))
		return nil, nil
	}
	h.client, h.ref = listing.Client, request.Stack
	updates := make([]blameUpdate, 0, len(listing.Updates))
	for _, item := range listing.Updates {
		updates = append(updates, newBlameUpdate(blame.SourcePulumiCloud, history.StackUpdate{
			Version: item.Version, Kind: item.Kind, Result: item.Result,
			Start: unixTime(item.Start), End: unixTime(item.End),
			Commit: item.Commit, Branch: item.Branch, PullRequest: item.PullRequest,
			ResourceChanges: item.ResourceChanges,
		}))
	}
	return updates, nil
}

func unixTime(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}

func newBlameUpdate(source string, update history.StackUpdate) blameUpdate {
	at := update.End
	if at.IsZero() {
		at = update.Start
	}
	return blameUpdate{
		Version: update.Version, Timestamp: at, Kind: update.Kind, Result: update.Result,
		Commit: update.Commit, Branch: update.Branch, PullRequest: update.PullRequest, Source: source,
		start: update.Start, end: update.End, counts: update.ResourceChanges,
	}
}

// mergeUpdates joins two lists by update ID. The first list wins, because its
// source records more about an update.
func mergeUpdates(first, second []blameUpdate) []blameUpdate {
	merged := slices.Clone(first)
	seen := make(map[updateID]struct{}, len(first))
	for _, update := range first {
		seen[update.id()] = struct{}{}
	}
	for _, update := range second {
		if _, known := seen[update.id()]; !known {
			seen[update.id()] = struct{}{}
			merged = append(merged, update)
		}
	}
	slices.SortStableFunc(merged, func(a, b blameUpdate) int {
		return cmp.Or(cmp.Compare(a.Version, b.Version), a.Timestamp.Compare(b.Timestamp))
	})
	return merged
}

func readCheckpoints(ctx context.Context, deps blameHistoryDeps) ([]history.CostSnapshot, []blameUpdate) {
	if deps.checkpoints == nil {
		return nil, nil
	}
	snapshots, annotations, err := deps.checkpoints(ctx)
	if err != nil {
		logBlameSource(ctx, err, "cost checkpoints unreadable")
		return nil, nil
	}
	notes := make(map[int]history.CostAnnotation, len(annotations))
	for _, annotation := range annotations {
		notes[annotation.Version] = annotation
	}
	updates := make([]blameUpdate, 0, len(snapshots))
	for _, snapshot := range snapshots {
		note := notes[snapshot.Version]
		// Collecting keeps only succeeded updates.
		updates = append(updates, newBlameUpdate(blame.SourceLocal, history.StackUpdate{
			Version: snapshot.Version, Start: snapshot.Timestamp.UTC(),
			Kind: cmp.Or(note.Kind, updateKindUpdate), Result: blame.ResultSucceeded,
			ResourceChanges: note.ResourceChanges,
		}))
	}
	return snapshots, updates
}

// readStackHistory reads pages until one reaches back past since. A page that
// fails ends the read and keeps the pages before it, and the result is false
// when the first one does.
func readStackHistory(ctx context.Context, deps blameHistoryDeps, since time.Time) ([]blameUpdate, bool) {
	if deps.page == nil {
		return nil, false
	}
	var updates []blameUpdate
	seen := make(map[updateID]struct{})
	for number := 1; number <= maxHistoryPages; number++ {
		raw, err := deps.page(ctx, number)
		if err != nil {
			logBlameSource(ctx, err, "stack history unreadable")
			return updates, number > 1
		}
		parsed, err := history.ParseStackHistory(raw)
		if err != nil {
			logBlameSource(ctx, err, "stack history malformed")
			return updates, number > 1
		}
		fresh, older := false, false
		for _, item := range parsed {
			update := newBlameUpdate(blame.SourceLocal, item)
			if _, known := seen[update.id()]; !known {
				seen[update.id()] = struct{}{}
				updates = append(updates, update)
				fresh = true
			}
			older = older || !update.Timestamp.After(since)
		}
		if !fresh || older {
			break
		}
	}
	return updates, true
}

// logBlameSource records a failed source at debug level only: subprocess text
// can hold paths and account names.
func logBlameSource(ctx context.Context, err error, message string) {
	logging.FromContext(ctx).Debug().Ctx(ctx).Err(err).
		Str("component", "cli").Str("operation", "cost_blame").Msg(message)
}

// checkpointChanges compares each collected checkpoint with the one before it.
// Two checkpoints with another update between them are not compared, because the
// change could belong to that update. Only versions show that nothing lies
// between two checkpoints, so one without a version is not compared. The second
// result lists the resources that both checkpoints hold unchanged.
func checkpointChanges(
	snapshots []history.CostSnapshot, updates []blameUpdate,
) (updateChanges, keptResources) {
	ordered := slices.DeleteFunc(slices.Clone(snapshots), func(snapshot history.CostSnapshot) bool {
		return snapshot.Version <= 0
	})
	slices.SortFunc(ordered, func(a, b history.CostSnapshot) int { return cmp.Compare(a.Version, b.Version) })
	unchanged := make(map[int]bool, len(updates))
	for _, update := range updates {
		unchanged[update.Version] = !update.explains()
	}
	changes, kept := make(updateChanges), make(keptResources)
	for i := 1; i < len(ordered); i++ {
		before, after := ordered[i-1], ordered[i]
		adjacent := true
		for version := before.Version + 1; version < after.Version; version++ {
			adjacent = adjacent && unchanged[version]
		}
		if adjacent {
			id := versionID(after.Version)
			changes[id], kept[id] = compareCheckpoints(before, after)
		}
	}
	return changes, kept
}

func compareCheckpoints(before, after history.CostSnapshot) (map[string]blame.ResourceChangeSummary, map[string]bool) {
	older := checkpointResources(before)
	newer := checkpointResources(after)
	changes, kept := make(map[string]blame.ResourceChangeSummary), make(map[string]bool)
	for urn, now := range newer {
		change := blame.ResourceChangeSummary{
			URN: urn, Type: now.Type, Provider: now.Provider, Operation: blame.OperationCreate,
			AfterSKU: now.SKU, AfterRegion: now.Region, AfterMonthly: &now.MonthlyCost,
		}
		if was, existed := older[urn]; existed {
			if was == now {
				kept[urn] = true
				continue
			}
			change.Operation, change.BeforeType = blame.OperationUpdate, was.Type
			change.BeforeSKU, change.BeforeRegion, change.BeforeMonthly = was.SKU, was.Region, &was.MonthlyCost
		}
		changes[urn] = change
	}
	for urn, was := range older {
		if _, exists := newer[urn]; !exists {
			changes[urn] = blame.ResourceChangeSummary{
				URN: urn, Type: was.Type, Provider: was.Provider, Operation: blame.OperationDelete,
				BeforeSKU: was.SKU, BeforeRegion: was.Region, BeforeMonthly: &was.MonthlyCost,
			}
		}
	}
	return changes, kept
}

func checkpointResources(snapshot history.CostSnapshot) map[string]history.CostResource {
	resources := make(map[string]history.CostResource, len(snapshot.Resources))
	for _, resource := range snapshot.Resources {
		resources[resource.URN] = resource
	}
	return resources
}

// addCreatedResources marks a resource as created or replaced by the update that
// was running when its cloud resource was made.
func addCreatedResources(
	ctx context.Context,
	changes updateChanges,
	kept keptResources,
	updates []blameUpdate,
	resources []engine.ResourceDescriptor,
	deps blameHistoryDeps,
	since, until time.Time,
) {
	madeBy := make(map[int][]engine.ResourceDescriptor)
	for _, resource := range resources {
		if index := makingUpdate(updates, resource); index >= 0 {
			madeBy[index] = append(madeBy[index], resource)
		}
	}
	earlier := earlierCloudIDs(ctx, deps, since, until)
	for index, made := range madeBy {
		update := updates[index]
		found := changes[update.id()]
		if found == nil {
			found = make(map[string]blame.ResourceChangeSummary, len(made))
			changes[update.id()] = found
		}
		for _, resource := range made {
			change, listed := found[resource.ID]
			if !listed {
				change = blame.ResourceChangeSummary{
					URN:       resource.ID,
					Type:      resource.Type,
					Provider:  resource.Provider,
					Operation: blame.OperationCreate,
				}
			}
			if change.AfterCloudID == "" {
				change.AfterCloudID = exportedCloudID(engine.ConvertToProto(resource.Properties))
			}
			earlierID := earlier.before(resource.ID, change.AfterCloudID, update.start)
			switch {
			case kept[update.id()][resource.ID], existedBefore(update, len(made), change, listed, earlierID):
				change.Operation, change.BeforeCloudID = blame.OperationReplace, earlierID
				change.BeforeType = cmp.Or(change.BeforeType, change.Type)
			case update.Result == blame.ResultFailed:
				continue
			}
			found[resource.ID] = change
		}
	}
}

// makingUpdate returns the index of the update that was running when the cloud
// resource was made, and -1 when none is known to have been.
func makingUpdate(updates []blameUpdate, resource engine.ResourceDescriptor) int {
	created := createdTime(resource)
	if created.IsZero() || resource.Properties[engine.PropertyPulumiExternal] != nil {
		return -1
	}
	return slices.IndexFunc(updates, func(update blameUpdate) bool {
		return update.explains() && !update.start.IsZero() && !update.end.IsZero() &&
			!created.Before(update.start) && created.Before(update.end.Add(time.Second))
	})
}

// existedBefore is the one rule, without exports, for whether a resource that
// update made replaced an earlier one. The checkpoints on each side of the update
// settle it when they are listed. Otherwise the update's counts do, because Pulumi
// counts a replacement once and not as a create. An earlier cloud ID decides only
// what those leave open: it can belong to a life of the URN that had ended.
func existedBefore(
	update blameUpdate, made int, change blame.ResourceChangeSummary, listed bool, earlierID string,
) bool {
	replaced := update.counts[blame.OperationReplace]
	added := update.counts[blame.OperationCreate] + update.counts["import"]
	switch {
	case listed:
		return change.Operation == blame.OperationUpdate
	case update.Result == blame.ResultFailed:
		// Pulumi doesn't count a create that failed after it made the resource, so
		// counts of one kind must account for everything the update made.
		switch {
		case added == 0 && made <= replaced:
			return true
		case replaced == 0 && made <= added:
			return false
		}
		return earlierID != ""
	case len(update.counts) == 0 || replaced > 0 && added > 0:
		return earlierID != ""
	default:
		return replaced > 0
	}
}

type cloudIDHistory map[string][]history.ResourceHistoryEntry

func earlierCloudIDs(ctx context.Context, deps blameHistoryDeps, since, until time.Time) cloudIDHistory {
	seen := make(cloudIDHistory)
	if deps.identities == nil {
		return seen
	}
	entries, err := deps.identities(since, until)
	if err != nil {
		logBlameSource(ctx, err, "resource history unreadable")
		return seen
	}
	for _, entry := range entries {
		seen[entry.URN] = append(seen[entry.URN], entry)
	}
	return seen
}

// before returns the newest other cloud ID that urn had before at.
func (h cloudIDHistory) before(urn, current string, at time.Time) string {
	found := history.ResourceHistoryEntry{}
	for _, entry := range h[urn] {
		if entry.CloudID != current && entry.FirstSeen < at.Unix() && entry.LastSeen > found.LastSeen {
			found = entry
		}
	}
	return found.CloudID
}

// compareUpdates downloads the stack before and after each update that can
// explain a shift on one of days, and records exactly what the update changed.
// Everything stays in memory.
func (h *blameHistory) compareUpdates(
	ctx context.Context, deps blameHistoryDeps, days []time.Time, window time.Duration,
) error {
	wanted := h.uncompared(days, window)
	if h.client == nil {
		h.comparison.noCloud = h.comparison.noCloud || len(wanted) > 0 && deps.cloud == nil
		return nil
	}
	if skipped := len(wanted) - (maxComparedUpdates - len(h.comparison.tried)); skipped > 0 {
		wanted = wanted[skipped:]
		h.comparison.overLimit = true
	}
	if h.comparison.tried == nil {
		h.comparison.tried = make(map[int]bool, len(wanted))
	}
	exports, err := h.exports(ctx, wanted)
	if err != nil {
		return err
	}
	for _, i := range wanted {
		deployment := &h.deployments[i]
		h.comparison.tried[deployment.Version] = true
		before, hasBefore := exports[deployment.Version-1]
		after, hasAfter := exports[deployment.Version]
		if !hasBefore || !hasAfter {
			h.comparison.unread++
			continue
		}
		deployment.Changes = withMonthlyCosts(diffResources(before, after), deployment.Changes)
		deployment.Verified = true
	}
	if h.comparison.unread > 0 && deps.required {
		return cloudhistory.UnreadableUpdates()
	}
	return nil
}

// uncompared lists the updates near days, failed ones included, whose exports
// were not asked for yet. An update without a version has no export.
func (h *blameHistory) uncompared(days []time.Time, window time.Duration) []int {
	var wanted []int
	for i, deployment := range h.deployments {
		near := slices.ContainsFunc(days, func(day time.Time) bool {
			return blame.InWindow(day, deployment.Timestamp, window)
		})
		switch {
		case !near || h.comparison.tried[deployment.Version]:
		case deployment.Version <= 0:
			h.comparison.unversioned = true
		default:
			wanted = append(wanted, i)
		}
	}
	return wanted
}

// exports reads each version once. A version that can't be read is left out.
func (h *blameHistory) exports(ctx context.Context, wanted []int) (map[int]map[string]deployedResource, error) {
	exports := map[int]map[string]deployedResource{0: {}}
	var versions []int
	for _, i := range wanted {
		version := h.deployments[i].Version
		versions = append(versions, version-1, version)
	}
	slices.Sort(versions)
	versions = slices.DeleteFunc(slices.Compact(versions), func(version int) bool { return version <= 0 })
	read := make([]map[string]deployedResource, len(versions))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(exportDownloadLimit)
	for i, version := range versions {
		group.Go(func() error {
			data, err := h.client.ExportVersion(groupCtx, h.ref, version)
			if err == nil {
				read[i], err = exportedResources(groupCtx, data)
			}
			if err != nil {
				logBlameSource(groupCtx, err, "stack export unreadable")
			}
			return groupCtx.Err()
		})
	}
	if err := group.Wait(); err != nil {
		return nil, errors.Join(ctx.Err(), err)
	}
	for i, version := range versions {
		if read[i] != nil {
			exports[version] = read[i]
		}
	}
	return exports, nil
}

// withMonthlyCosts adds the prices that checkpoints recorded to the changes that
// the exports proved. An export holds no price, so it can't disprove that one
// moved, as when another resource sets it. It does disprove every other change
// that only the checkpoints show, so of those just the two prices are kept.
func withMonthlyCosts(
	verified, priced map[string]blame.ResourceChangeSummary,
) map[string]blame.ResourceChangeSummary {
	for urn, known := range priced {
		change, proven := verified[urn]
		if !proven {
			if known.BeforeMonthly == nil || known.AfterMonthly == nil || *known.BeforeMonthly == *known.AfterMonthly {
				continue
			}
			change = blame.ResourceChangeSummary{
				URN: urn, Type: known.Type, Provider: known.Provider, Operation: blame.OperationUpdate,
			}
		}
		change.BeforeMonthly, change.AfterMonthly = known.BeforeMonthly, known.AfterMonthly
		verified[urn] = change
	}
	return verified
}
