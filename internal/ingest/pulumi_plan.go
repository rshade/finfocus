package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/resourcetype"
)

const (
	minURNParts = 3
)

// ErrPulumiPreviewFailed indicates that Pulumi emitted a preview with error diagnostics.
var ErrPulumiPreviewFailed = errors.New("preview failed: Pulumi reported errors and the plan may be incomplete")

// PulumiPlan represents the top-level structure of a Pulumi preview JSON output.
type PulumiPlan struct {
	Steps         []PulumiStep   `json:"steps"`
	ChangeSummary map[string]int `json:"changeSummary,omitempty"`
	// Config is the preview's stack configuration. Pulumi blinds secret values
	// as "[secret]", but non-secret values, credentials included, appear in
	// plain text, so Config must never be logged or serialized.
	Config map[string]any `json:"config,omitempty"`
}

// PulumiStep represents a single resource operation step in a Pulumi plan.
type PulumiStep struct {
	Op                   string              `json:"op"`
	URN                  string              `json:"urn"`
	Type                 string              `json:"type"`
	Provider             string              `json:"provider"`
	Inputs               map[string]any      `json:"inputs"`
	Outputs              map[string]any      `json:"outputs"`
	Parent               string              `json:"parent,omitempty"`
	Dependencies         []string            `json:"dependencies,omitempty"`
	PropertyDependencies map[string][]string `json:"propertyDependencies,omitempty"`
	NewState             *PulumiState        `json:"newState,omitempty"`
	OldState             *PulumiState        `json:"oldState,omitempty"`
}

// ResourceType returns the step's resource type. Pulumi preview JSON puts it
// under newState (or oldState for a delete), so the top-level field is only a
// fallback, followed by the type embedded in the URN.
func (s PulumiStep) ResourceType() string {
	switch {
	case s.NewState != nil && s.NewState.Type != "":
		return s.NewState.Type
	case s.OldState != nil && s.OldState.Type != "":
		return s.OldState.Type
	case s.Type != "":
		return s.Type
	default:
		return extractTypeFromURN(s.URN)
	}
}

// PulumiState represents the state of a resource in a Pulumi step.
type PulumiState struct {
	ID                   string              `json:"id,omitempty"`
	Type                 string              `json:"type"`
	URN                  string              `json:"urn"`
	Custom               *bool               `json:"custom,omitempty"`
	Inputs               map[string]any      `json:"inputs"`
	Outputs              map[string]any      `json:"outputs"`
	Provider             string              `json:"provider"`
	Parent               string              `json:"parent,omitempty"`
	Dependencies         []string            `json:"dependencies,omitempty"`
	PropertyDependencies map[string][]string `json:"propertyDependencies,omitempty"`
	// DeletedWith names the resource whose deletion also deletes this one.
	DeletedWith string `json:"deletedWith,omitempty"`
	// ReplaceWith names the resources whose replacement also replaces this one.
	ReplaceWith []string `json:"replaceWith,omitempty"`
	// SourcePosition is the raw position Pulumi recorded for the declaration.
	SourcePosition string `json:"sourcePosition,omitempty"`
	// StackTrace holds the recorded call frames, innermost first.
	StackTrace []StackFrame `json:"stackTrace,omitempty"`
}

// Step operation names shared by plan extraction and descriptor mapping.
const (
	stepCreate            = "create"
	stepDelete            = "delete"
	stepReplace           = "replace"
	stepCreateReplacement = "create-replacement"
	stepDeleteReplaced    = "delete-replaced"
)

// PulumiResource contains the detailed information about a resource in a Pulumi step.
type PulumiResource struct {
	Type                 string
	URN                  string
	Provider             string
	Inputs               map[string]any
	Outputs              map[string]any
	OldID                string // Cloud ID from OldState (populated for replace/delete ops)
	NewID                string // Cloud ID from NewState (populated for replace/create ops)
	Parent               string
	Dependencies         []string
	PropertyDependencies map[string][]string
	// Operation is the Pulumi step op (create, update, delete, same, replace).
	Operation string
	// OldInputs is OldState.Inputs when the step has an old state. Inputs stays
	// the properties callers already price (new state, or old state for deletes).
	OldInputs map[string]any
	// OldOutputs is OldState.Outputs when the step has an old state. With
	// OldInputs it describes the resource before the step; Outputs may come
	// from the new state and must not leak into that side.
	OldOutputs map[string]any
	// OldPropertyDependencies is OldState.PropertyDependencies when the step has
	// an old state.
	OldPropertyDependencies map[string][]string
}

// ParsePulumiPlan parses a Pulumi plan from JSON bytes.
// The data parameter should contain the raw Pulumi plan JSON output.
// It returns the parsed *PulumiPlan, or an error if the data cannot be unmarshaled into a PulumiPlan.
func ParsePulumiPlan(data []byte) (*PulumiPlan, error) {
	return ParsePulumiPlanWithContext(context.Background(), data)
}

// ParsePulumiPlanWithContext rejects failed previews even when Pulumi
// emitted valid JSON containing some completed steps.
func ParsePulumiPlanWithContext(ctx context.Context, data []byte) (*PulumiPlan, error) {
	log := logging.FromContext(ctx)
	log.Debug().
		Ctx(ctx).
		Str("component", "ingest").
		Str("operation", "parse_plan").
		Int("data_size_bytes", len(data)).
		Msg("parsing Pulumi plan from bytes")

	var plan struct {
		PulumiPlan

		// Diagnostic messages can contain sensitive provider output.
		Diagnostics []struct {
			Severity string `json:"severity"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		log.Error().
			Ctx(ctx).
			Str("component", "ingest").
			Str("operation", "parse_plan").
			Err(err).
			Msg("failed to parse plan JSON")
		return nil, fmt.Errorf("parsing plan JSON: %w", err)
	}

	for _, diagnostic := range plan.Diagnostics {
		if diagnostic.Severity == "error" {
			return nil, ErrPulumiPreviewFailed
		}
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "ingest").
		Int("step_count", len(plan.Steps)).
		Msg("plan parsed successfully")

	return &plan.PulumiPlan, nil
}

// LoadPulumiPlan loads and parses a Pulumi plan JSON file from the specified path.
func LoadPulumiPlan(path string) (*PulumiPlan, error) {
	return LoadPulumiPlanWithContext(context.Background(), path)
}

// LoadPulumiPlanWithContext loads and parses the Pulumi plan JSON file at the given path using the logger carried in ctx.
// It logs progress and any errors encountered to the context's logger.
// path is the filesystem path to the Pulumi plan JSON file to read and parse.
// It returns the parsed *PulumiPlan on success.
// It returns a non-nil error if the file cannot be read or if parsing the JSON fails.
func LoadPulumiPlanWithContext(ctx context.Context, path string) (*PulumiPlan, error) {
	log := logging.FromContext(ctx)
	log.Debug().
		Ctx(ctx).
		Str("component", "ingest").
		Str("operation", "load_plan").
		Str("plan_path", path).
		Msg("loading Pulumi plan")

	data, err := os.ReadFile(path)
	if err != nil {
		log.Error().
			Ctx(ctx).
			Str("component", "ingest").
			Err(err).
			Str("plan_path", path).
			Msg("failed to read plan file")
		return nil, fmt.Errorf("reading plan file: %w", err)
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "ingest").
		Int("file_size_bytes", len(data)).
		Msg("plan file read successfully")

	return ParsePulumiPlanWithContext(ctx, data)
}

// GetResources extracts all resources from the Pulumi plan steps.
func (p *PulumiPlan) GetResources() []PulumiResource {
	return p.GetResourcesWithContext(context.Background())
}

// GetResourcesWithContext extracts all resources from the Pulumi plan steps with logging context.
// It processes create, update, same, replace, and delete operations.
// For replace/delete ops, OldID is populated from OldState.ID.
// For replace/create ops, NewID is populated from NewState.ID.
func (p *PulumiPlan) GetResourcesWithContext(ctx context.Context) []PulumiResource {
	log := logging.FromContext(ctx)
	var resources []PulumiResource
	var skippedOps []string

	for _, step := range p.Steps {
		var res PulumiResource
		switch step.Op {
		case stepCreate, "update", "same":
			res = extractForwardResource(step)
		case stepReplace, stepCreateReplacement:
			res = extractReplaceResource(step)
		case stepDelete, stepDeleteReplaced:
			res = extractDeleteResource(step)
		default:
			skippedOps = append(skippedOps, step.Op)
			continue
		}
		res.Operation = step.Op
		if step.OldState != nil {
			res.OldInputs = step.OldState.Inputs
			res.OldOutputs = step.OldState.Outputs
			res.OldPropertyDependencies = clonePropertyDependencies(step.OldState.PropertyDependencies)
		}
		resources = append(resources, res)

		log.Debug().
			Ctx(ctx).
			Str("component", "ingest").
			Str("resource_type", step.Type).
			Str("operation", step.Op).
			Str("urn", step.URN).
			Msg("extracted resource from plan")
	}

	log.Debug().
		Ctx(ctx).
		Str("component", "ingest").
		Int("total_steps", len(p.Steps)).
		Int("extracted_resources", len(resources)).
		Int("skipped_operations", len(skippedOps)).
		Msg("resource extraction complete")

	return resources
}

// extractForwardResource extracts a resource from a create/update/same step.
// Prefers NewState fields over top-level step fields, falling back to step-level
// and URN-derived values when NewState is nil or its fields are empty.
func extractForwardResource(step PulumiStep) PulumiResource {
	resType := step.Type
	inputs := step.Inputs

	// Prefer NewState as source of truth (richer data from engine).
	if step.NewState != nil {
		if step.NewState.Type != "" {
			resType = step.NewState.Type
		}
		if step.NewState.Inputs != nil {
			inputs = step.NewState.Inputs
		}
	}

	if resType == "" {
		resType = extractTypeFromURN(step.URN)
	}

	res := PulumiResource{
		Type:     resType,
		URN:      step.URN,
		Provider: extractProviderFromURN(step.URN),
		Inputs:   inputs,
		Outputs:  resolveStepOutputs(step),
	}

	if step.NewState != nil {
		res.NewID = step.NewState.ID
	}
	if step.OldState != nil {
		res.OldID = step.OldState.ID
	}
	applyRelationship(&res, step, step.NewState)

	return res
}

// extractReplaceResource extracts a resource from a replace or create-replacement step.
// Prefers NewState for type/inputs (the replacement resource), populates both OldID and NewID.
func extractReplaceResource(step PulumiStep) PulumiResource {
	resType := step.Type
	inputs := step.Inputs

	// Prefer NewState as source of truth (richer data from engine).
	if step.NewState != nil {
		if step.NewState.Type != "" {
			resType = step.NewState.Type
		}
		if step.NewState.Inputs != nil {
			inputs = step.NewState.Inputs
		}
	}

	if resType == "" {
		resType = extractTypeFromURN(step.URN)
	}

	res := PulumiResource{
		Type:     resType,
		URN:      step.URN,
		Provider: extractProviderFromURN(step.URN),
		Inputs:   inputs,
		Outputs:  resolveStepOutputs(step),
	}

	if step.OldState != nil {
		res.OldID = step.OldState.ID
	}
	if step.NewState != nil {
		res.NewID = step.NewState.ID
	}
	applyRelationship(&res, step, step.NewState)

	return res
}

// extractDeleteResource extracts a resource from a delete or delete-replaced step.
// Prefers OldState for type/inputs (the resource being removed), populates OldID.
func extractDeleteResource(step PulumiStep) PulumiResource {
	resType := step.Type
	inputs := step.Inputs

	// Prefer OldState as source of truth for deletions (richer data from engine).
	if step.OldState != nil {
		if step.OldState.Type != "" {
			resType = step.OldState.Type
		}
		if step.OldState.Inputs != nil {
			inputs = step.OldState.Inputs
		}
	}

	if resType == "" {
		resType = extractTypeFromURN(step.URN)
	}

	res := PulumiResource{
		Type:     resType,
		URN:      step.URN,
		Provider: extractProviderFromURN(step.URN),
		Inputs:   inputs,
		Outputs:  resolveStepOutputs(step),
	}

	if step.OldState != nil {
		res.OldID = step.OldState.ID
	}
	applyRelationship(&res, step, step.OldState)

	return res
}

// applyRelationship copies parent, dependencies, and propertyDependencies onto res.
// state wins when it carries a value; otherwise the step-level fields are used.
// parent is the Pulumi component parent (usually the stack) and is not a pricing reference.
func applyRelationship(res *PulumiResource, step PulumiStep, state *PulumiState) {
	parent := step.Parent
	deps := step.Dependencies
	propDeps := step.PropertyDependencies
	if state != nil {
		if state.Parent != "" {
			parent = state.Parent
		}
		if state.Dependencies != nil {
			deps = state.Dependencies
		}
		if state.PropertyDependencies != nil {
			propDeps = state.PropertyDependencies
		}
	}
	res.Parent = parent
	if deps == nil {
		res.Dependencies = nil
	} else {
		res.Dependencies = append([]string{}, deps...)
	}
	res.PropertyDependencies = clonePropertyDependencies(propDeps)
}

// clonePropertyDependencies returns a deep copy of propertyDependencies.
// A nil map stays nil. Empty URN lists are preserved so callers can tell
// "not a reference" apart from a missing key.
func clonePropertyDependencies(in map[string][]string) map[string][]string {
	if in == nil {
		return nil
	}
	out := make(map[string][]string, len(in))
	for key, urns := range in {
		if urns == nil {
			out[key] = nil
			continue
		}
		out[key] = append([]string{}, urns...)
	}
	return out
}

// resolveStepOutputs picks the best available Outputs for a step.
// resolveStepOutputs returns the outputs map for a PulumiStep.
// It selects outputs with the following priority: step-level Outputs, NewState.Outputs,
// and for operations "update" or "same" falls back to OldState.Outputs.
// Returns nil if no outputs are available.
func resolveStepOutputs(step PulumiStep) map[string]any {
	switch {
	case len(step.Outputs) > 0:
		return step.Outputs
	case step.NewState != nil && len(step.NewState.Outputs) > 0:
		return step.NewState.Outputs
	case (step.Op == "update" || step.Op == "same") &&
		step.OldState != nil && len(step.OldState.Outputs) > 0:
		return step.OldState.Outputs
	default:
		return nil
	}
}

// extractTypeFromURN extracts the resource type from a Pulumi URN.
// It returns the third '::'-separated segment when the URN contains at least
// minURNParts segments; otherwise it returns an empty string. A child of a
// component carries its parents' types joined by '$' (for example
// "pkg:index:Component$aws:ec2/instance:Instance"); only the leaf type after
// the last '$' is the resource's own type.
func extractTypeFromURN(urn string) string {
	parts := strings.Split(urn, "::")
	if len(parts) < minURNParts {
		return ""
	}
	if _, leaf, found := strings.CutLast(parts[2], "$"); found {
		return leaf
	}
	return parts[2]
}

func extractProviderFromURN(urn string) string {
	return resourcetype.ExtractProvider(extractTypeFromURN(urn))
}
