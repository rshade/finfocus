// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"context"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/pluginhost"
)

const (
	// commitmentPageSize is the page size asked of GetContractCommitments.
	commitmentPageSize = 1000
	// commitmentPageCap bounds the pages read from one plugin.
	commitmentPageCap = 100
	// commitmentCallTimeout bounds each GetContractCommitments call.
	commitmentCallTimeout = 10 * time.Second
	// commitmentRetryDelay is how long a read that may pass later is held back.
	commitmentRetryDelay = time.Minute
)

// commitmentIndex holds the commitment end dates plugins returned, read once
// per engine the first time a billed rate names a commitment.
type commitmentIndex struct {
	mu     sync.Mutex
	loaded bool
	// retryAt holds back a retry after a read that may pass later, so one
	// Overview run does not rescan, and wait out timeouts, for every row.
	retryAt time.Time
	ends    map[string]time.Time
}

// commitmentEnds returns each commitment's end date by contract commitment id,
// from every plugin that serves contract commitments, for commitments whose
// period overlaps the span from the start of the billed window to the end of
// the warning horizon, so one that expired while the bill was read is named. A plugin that fails is logged and
// skipped: a missing end date is shown as none, never guessed. The answer is
// kept for the engine's life unless a read failed in a way a later call may
// not (a canceled context, Unavailable, DeadlineExceeded); then it is asked
// again after commitmentRetryDelay, so a long-lived web engine is not left
// without end dates by one bad moment.
func (e *Engine) commitmentEnds(ctx context.Context) map[string]time.Time {
	e.commitments.mu.Lock()
	defer e.commitments.mu.Unlock()
	now := e.now()
	windowStart, _ := billedWindowFor(now)
	if e.commitments.loaded || now.Before(e.commitments.retryAt) {
		return e.commitments.ends
	}
	ends := make(map[string]time.Time)
	settled := true
	for _, client := range e.clients {
		if client == nil || client.Conn == nil ||
			!client.AdvertisesCapability(pbc.PluginCapability_PLUGIN_CAPABILITY_CONTRACT_COMMITMENTS) {
			continue
		}
		if !readPluginCommitments(ctx, client, windowStart, now, ends) {
			settled = false
		}
	}
	e.commitments.loaded = settled
	if !settled {
		e.commitments.retryAt = e.now().Add(commitmentRetryDelay)
	}
	e.commitments.ends = ends
	return ends
}

// readPluginCommitments adds one plugin's end dates to ends. It reports false
// when the read failed in a way a later call may not.
func readPluginCommitments(
	ctx context.Context, client *pluginhost.Client, windowStart, now time.Time, ends map[string]time.Time,
) bool {
	service := pbc.NewSupplementalDatasetServiceClient(client.Conn)
	request := &pbc.GetContractCommitmentsRequest{
		Start:    timestamppb.New(windowStart),
		End:      timestamppb.New(now.Add(commitmentWarningHorizon)),
		PageSize: commitmentPageSize,
	}
	for range commitmentPageCap {
		callCtx, cancel := context.WithTimeout(ctx, commitmentCallTimeout)
		response, err := service.GetContractCommitments(callCtx, request)
		cancel()
		if err != nil {
			logging.FromContext(ctx).Warn().Ctx(ctx).
				Str("component", "engine").
				Str("operation", "get_contract_commitments").
				Str("plugin", client.Name).
				Err(err).
				Msg("contract commitments unavailable; billed rates show no end date")
			return ctx.Err() == nil && !supportsFailureIsTransient(err)
		}
		for _, commitment := range response.GetCommitments() {
			end, ok := commitmentEnd(commitment)
			id := commitment.GetContractCommitmentId()
			if !ok || id == "" {
				continue
			}
			if existing, seen := ends[id]; !seen || end.Before(existing) {
				ends[id] = end
			}
		}
		if response.GetNextPageToken() == "" {
			return true
		}
		request.PageToken = response.GetNextPageToken()
	}
	return true
}

// commitmentEnd is when a commitment's obligations end. The commitment period
// applies when either of its bounds is set, otherwise the contract period, as
// GetContractCommitments matches windows.
func commitmentEnd(commitment *pbc.ContractCommitment) (time.Time, bool) {
	end := commitment.GetContractPeriodEnd()
	if commitment.GetContractCommitmentPeriodStart() != nil || commitment.GetContractCommitmentPeriodEnd() != nil {
		end = commitment.GetContractCommitmentPeriodEnd()
	}
	if end == nil {
		return time.Time{}, false
	}
	return end.AsTime().UTC(), true
}
