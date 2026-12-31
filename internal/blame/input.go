package blame

import (
	"time"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/sourcepos"
)

// Input is the evidence Analyze reads. Analyze does no I/O and changes nothing
// in it.
type Input struct {
	Query Query
	Now   time.Time
	Stack string
	// Daily holds one point per resource and UTC day, as
	// history.SeriesByResource folds them. Its ResourceID is the target's URN.
	Daily []history.DailyPoint
	// Targets are the resources to report on, after every filter. A resource
	// that left the stack is one too.
	Targets []Target
	// Deployments are the updates that could explain a shift, in any order.
	Deployments []Deployment
	// Graph is the whole stack's graph, whatever the filters.
	Graph engine.DependencyGraph
	// Costs says what each resource of the stack costs, by URN.
	Costs map[string]CostEvidence
	// Locations maps each URN of the stack to its declaration.
	Locations map[string]sourcepos.Location
	// Availability carries the sources and notes the caller found. Analyze adds
	// the settled day, the graph flag, and its own notes.
	Availability AvailabilityStatus
}

// Target is one resource to report on.
type Target struct {
	URN  string
	Type string
	// Created is the pulumi:created time, and zero when it is not known.
	Created time.Time
}

// Deployment is one update with the changes that could be verified.
type Deployment struct {
	DeploymentEvent

	// Changes maps a URN to what the update did to it.
	Changes map[string]ResourceChangeSummary
	// Verified is true when the states before and after the update were
	// compared, so a resource missing from Changes did not change.
	Verified bool
	// ResourceChanges counts the update's resources by operation. It is empty
	// when Pulumi recorded no counts.
	ResourceChanges map[string]int
}

// ResourceChangeSummary is what one update did to one resource. It holds the SKU,
// the region, and input names, never another input value.
type ResourceChangeSummary struct {
	URN           string
	Type          string
	Provider      string
	Operation     string
	BeforeType    string
	BeforeCloudID string
	AfterCloudID  string
	BeforeSKU     string
	AfterSKU      string
	BeforeRegion  string
	AfterRegion   string
	// BeforeMonthly and AfterMonthly are the checkpoint's projected monthly
	// costs, and nil when no checkpoint priced the resource.
	BeforeMonthly *float64
	AfterMonthly  *float64
	ChangedInputs []string
	// Undisclosed is true when an input changed that must not be named, because
	// it is or holds a secret.
	Undisclosed bool
}

// CostEvidence is what is known about one resource's cost. The zero value is no
// evidence, which never proves that a resource is free.
type CostEvidence struct {
	// ZeroCost is true when a plugin priced the resource at $0 and it was billed
	// nothing, when its pricing metadata marks it non-billable, or when every
	// plugin declined its type. A failed call sets it to false.
	ZeroCost bool
}
