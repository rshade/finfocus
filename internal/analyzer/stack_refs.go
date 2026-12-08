// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package analyzer

import (
	"context"
	"maps"

	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
)

// referencedResource is a stack resource whose cross-resource references
// resolved to ref.* tags, so Analyze priced it without them.
type referencedResource struct {
	urn      string
	resource engine.ResourceDescriptor
}

// resolveStackRefs resolves cross-resource references over every resource of
// the stack, which Analyze never sees at once, and returns the resources that
// gained ref.* tags, ready to reprice under the same ID Analyze cached them as.
func resolveStackRefs(ctx context.Context, resources []*pulumirpc.AnalyzerResource) []referencedResource {
	inventory := make([]engine.ResourceDescriptor, 0, len(resources))
	urns := make([]string, 0, len(resources))
	for _, r := range resources {
		if r == nil || r.GetUrn() == "" {
			continue
		}
		desc := MapResource(r)
		desc.ID = r.GetUrn()
		desc.Refs = refsFromAnalyzerDependencies(r.GetPropertyDependencies())
		inventory = append(inventory, desc)
		urns = append(urns, r.GetUrn())
	}
	engine.ResolveInventoryRefs(ctx, inventory)

	var out []referencedResource
	for i, desc := range inventory {
		if desc.Resolved == nil || len(desc.Resolved.Plan) == 0 {
			continue
		}
		priced := desc
		priced.ID = extractResourceID(urns[i])
		priced.Refs = nil
		priced.Resolved = nil
		priced.Properties = make(map[string]any, len(desc.Properties)+len(desc.Resolved.Plan))
		maps.Copy(priced.Properties, desc.Properties)
		maps.Copy(priced.Properties, desc.Resolved.Plan)
		out = append(out, referencedResource{urn: urns[i], resource: priced})
	}
	return out
}

func refsFromAnalyzerDependencies(in map[string]*pulumirpc.AnalyzerPropertyDependencies) map[string][]string {
	var out map[string][]string
	for key, deps := range in {
		urns := deps.GetUrns()
		if len(urns) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string][]string, len(in))
		}
		out[key] = append([]string(nil), urns...)
	}
	return out
}

// repriceReferenced prices each resource again with its ref.* tags, replaces
// its cached cost, and returns the diagnostics that correct the ones Analyze
// printed. A resource whose second pricing fails keeps its first cost, and a repriced
// one keeps the recommendations Analyze merged into the first.
func (s *Server) repriceReferenced(ctx context.Context, resources []referencedResource) []*pulumirpc.AnalyzeDiagnostic {
	log := logging.FromContext(ctx)
	var diagnostics []*pulumirpc.AnalyzeDiagnostic
	for _, ref := range resources {
		resource := ref.resource
		if s.typeResolver != nil {
			if resolved := s.typeResolver(ctx, []engine.ResourceDescriptor{resource}); len(resolved) == 1 {
				resource = resolved[0]
			}
		}
		costs, err := s.calculator.GetProjectedCost(ctx, []engine.ResourceDescriptor{resource})
		if err != nil {
			log.Warn().
				Ctx(ctx).
				Str("component", "analyzer").
				Str("urn", ref.urn).
				Err(err).
				Msg("could not reprice a resource with its cross-resource references")
			continue
		}
		for _, cost := range costs {
			if cost.Error != nil || isErrorNote(cost.Notes) {
				log.Warn().
					Ctx(ctx).
					Str("component", "analyzer").
					Str("urn", ref.urn).
					Msg("repricing with cross-resource references failed; keeping the first cost")
				continue
			}
			if prior, ok := s.cachedCost(cost.ResourceID); ok {
				cost.Recommendations = prior.Recommendations
			}
			s.cacheCost(cost.ResourceID, cost)
			diagnostics = append(diagnostics, CostToDiagnostic(cost, ref.urn, s.version))
		}
	}
	return diagnostics
}
