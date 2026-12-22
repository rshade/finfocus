// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rs/zerolog"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/proto"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/support"
)

// maxProductLookupBatchSize is the maximum number of ProductLookup items
// permitted in a single SupportLifecycleSourceService or
// VulnerabilitySourceService RPC.
const maxProductLookupBatchSize = 100

// sourceTarget is one priced result a source may be asked about.
type sourceTarget struct {
	result   *CostResult
	provider string
	resType  string
	lookup   *pbc.ProductLookup
}

// sourceAnswer is a source's answer for one item. apply writes it to the result
// and returns why any part of it was not used.
type sourceAnswer struct {
	itemError string
	apply     func(*CostResult) error
}

// sourceQuery is one kind of source lookup: which plugins answer it, which
// results still need it, and how it is asked.
type sourceQuery struct {
	operation  string
	capability string
	needs      func(*CostResult) bool
	covers     func(client *pluginhost.Client, provider, resType string) bool
	ask        func(context.Context, *pluginhost.Client, []*pbc.ProductLookup) ([]sourceAnswer, error)
}

func sourceQueries() []sourceQuery {
	return []sourceQuery{
		{
			operation:  "enrich_lifecycle_sources",
			capability: pluginhost.CapabilityLifecycleSource,
			needs:      func(r *CostResult) bool { return !r.SupportLifecycle.IsComplete() },
			covers:     (*pluginhost.Client).AdvertisesLifecycle,
			ask:        askLifecycles,
		},
		{
			operation:  "enrich_vulnerability_sources",
			capability: pluginhost.CapabilityVulnerabilitySource,
			needs:      func(r *CostResult) bool { return r.Vulnerabilities == nil },
			covers:     (*pluginhost.Client).AdvertisesVulnerabilities,
			ask:        askVulnerabilities,
		},
	}
}

func askLifecycles(
	ctx context.Context, client *pluginhost.Client, items []*pbc.ProductLookup,
) ([]sourceAnswer, error) {
	resp, err := client.GetSupportLifecycles(ctx, &pbc.GetSupportLifecyclesRequest{Items: items})
	if err != nil {
		return nil, err
	}
	answers := make([]sourceAnswer, len(resp.GetResults()))
	for i, res := range resp.GetResults() {
		answers[i].itemError = res.GetError().GetMessage()
		lifecycle := res.GetLifecycle()
		if lifecycle == nil {
			continue
		}
		answers[i].apply = func(result *CostResult) error {
			merged, conflicted := support.MergeProto(result.SupportLifecycle, lifecycle)
			result.SupportLifecycle = merged
			if conflicted {
				return errors.New("conflicting or invalid support lifecycle fields")
			}
			return nil
		}
	}
	return answers, nil
}

func askVulnerabilities(
	ctx context.Context, client *pluginhost.Client, items []*pbc.ProductLookup,
) ([]sourceAnswer, error) {
	resp, err := client.GetVulnerabilities(ctx, &pbc.GetVulnerabilitiesRequest{Items: items})
	if err != nil {
		return nil, err
	}
	answers := make([]sourceAnswer, len(resp.GetResults()))
	for i, res := range resp.GetResults() {
		answers[i].itemError = res.GetError().GetMessage()
		summary := res.GetSummary()
		if summary == nil {
			continue
		}
		answers[i].apply = func(result *CostResult) error {
			counts, invalid := support.VulnerabilitiesFromProto(summary)
			if invalid != nil {
				return invalid
			}
			result.Vulnerabilities = counts
			return nil
		}
	}
	return answers, nil
}

// enrichProjectedSources fills missing or incomplete support lifecycle dates
// and fetches vulnerability counts from source plugins after pricing completes.
// resources[i] is the resource results[i] prices. Source failures are logged and
// never drop or alter pricing results. When no source plugin is installed, this
// is a no-op. It stops early once ctx ends, which the caller reports.
func (e *Engine) enrichProjectedSources(
	ctx context.Context,
	resources []ResourceDescriptor,
	results []CostResult,
) {
	if len(resources) != len(results) {
		return
	}
	for _, query := range sourceQueries() {
		var targets []sourceTarget
		for _, client := range e.clients {
			if ctx.Err() != nil {
				return
			}
			if client == nil || !client.HasCapability(query.capability) {
				continue
			}
			if targets == nil {
				targets = sourceTargets(ctx, query, resources, results)
			}
			askSource(ctx, query, client, targets)
		}
	}
}

func sourceTargets(
	ctx context.Context, query sourceQuery, resources []ResourceDescriptor, results []CostResult,
) []sourceTarget {
	targets := make([]sourceTarget, 0, len(results))
	for i := range results {
		if !query.needs(&results[i]) {
			continue
		}
		targets = append(targets, sourceTarget{
			result:   &results[i],
			provider: resourceProvider(resources[i]),
			resType:  resources[i].Type,
			lookup:   buildProductLookup(ctx, resources[i], results[i]),
		})
	}
	return targets
}

// askSource asks one plugin about the targets it covers that an earlier plugin
// did not answer.
func askSource(ctx context.Context, query sourceQuery, client *pluginhost.Client, targets []sourceTarget) {
	log := logging.FromContext(ctx).With().
		Str("component", "engine").
		Str("operation", query.operation).
		Str("plugin", client.Name).
		Logger()

	var open []sourceTarget
	for _, target := range targets {
		if query.needs(target.result) && query.covers(client, target.provider, target.resType) {
			open = append(open, target)
		}
	}
	for chunk := range slices.Chunk(open, maxProductLookupBatchSize) {
		if ctx.Err() != nil {
			return
		}
		items := make([]*pbc.ProductLookup, len(chunk))
		for i, target := range chunk {
			items[i] = target.lookup
		}
		callCtx, cancel := context.WithTimeout(ctx, perResourceTimeout)
		answers, err := query.ask(callCtx, client, items)
		cancel()
		if err == nil && len(answers) != len(items) {
			err = fmt.Errorf("source sent %d answers for %d items", len(answers), len(items))
		}
		if err != nil {
			log.Warn().Ctx(ctx).Err(err).Int("batch_size", len(items)).
				Msg("source lookup failed; keeping pricing result")
			continue
		}
		applySourceAnswers(ctx, log, chunk, answers)
	}
}

// applySourceAnswers applies answers[i] to chunk[i]; the two have equal length.
func applySourceAnswers(ctx context.Context, log zerolog.Logger, chunk []sourceTarget, answers []sourceAnswer) {
	for i, answer := range answers {
		resourceID := chunk[i].lookup.GetResource().GetId()
		if answer.itemError != "" {
			log.Warn().Ctx(ctx).Str("resource_id", resourceID).Str("error_message", answer.itemError).
				Msg("source returned item error; keeping pricing result")
		}
		if answer.apply == nil {
			continue
		}
		if err := answer.apply(chunk[i].result); err != nil {
			log.Warn().Ctx(ctx).Err(err).Str("resource_id", resourceID).
				Msg("source answer not used in full")
		}
	}
}

func buildProductLookup(
	ctx context.Context,
	resource ResourceDescriptor,
	result CostResult,
) *pbc.ProductLookup {
	product, version := result.SupportLifecycle.ProductHint()
	desc := proto.PrepareProjectedDescriptor(
		ctx,
		resource.ID,
		resource.Provider,
		resource.Type,
		ConvertToProto(resource.Properties),
		BuildAttributes(ctx, resource.Properties),
	)
	return &pbc.ProductLookup{
		Resource: desc,
		Product:  product,
		Version:  version,
	}
}

func resourceProvider(resource ResourceDescriptor) string {
	if named := resourcetype.NormalizeProvider(resource.Provider); named != "" {
		return named
	}
	return resourcetype.ExtractProvider(resource.Type)
}
