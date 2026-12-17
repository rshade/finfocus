// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package proto

import (
	"encoding/json"
	"slices"
	"strings"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

// bucketCommitmentIDs lists the commitments a billed bucket names: its
// commitment_discount_id and every ContractCommitmentId in contract_applied,
// sorted and without duplicates. contract_applied is the FOCUS 1.4
// ContractAppliedObject JSON, or a bare commitment id from the deprecated SDK
// setter. A malformed object names nothing rather than being read as an id.
func bucketCommitmentIDs(focus *pbc.FocusCostRecord) []string {
	if focus == nil {
		return nil
	}
	var ids []string
	if id := strings.TrimSpace(focus.GetCommitmentDiscountId()); id != "" {
		ids = append(ids, id)
	}
	ids = append(ids, contractAppliedCommitmentIDs(focus.GetContractApplied())...)
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func contractAppliedCommitmentIDs(applied string) []string {
	applied = strings.TrimSpace(applied)
	if applied == "" {
		return nil
	}
	if !strings.HasPrefix(applied, "{") {
		return []string{applied}
	}
	var document struct {
		Elements []struct {
			ContractCommitmentID string `json:"ContractCommitmentId"`
		} `json:"Elements"`
	}
	if err := json.Unmarshal([]byte(applied), &document); err != nil {
		return nil
	}
	var ids []string
	for _, element := range document.Elements {
		if id := strings.TrimSpace(element.ContractCommitmentID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
