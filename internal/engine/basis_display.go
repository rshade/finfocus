// Copyright 2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package engine

import (
	"fmt"
	"strings"
)

const (
	basisDateLayout = "2006-01-02"
	basisSeparator  = " · "
	// commitmentWarningDays is commitmentWarningHorizon in the words users read.
	commitmentWarningDays = 90
)

// BasisDisplay names what a projected amount was taken from. It is the only
// basis label builder; every surface shows its string. It returns "list",
// "billed · 2026-11-30 to 2026-12-13 (14 days)", or "" for an unlabeled amount.
func BasisDisplay(basis string, window *BilledWindow) string {
	switch basis {
	case basisList:
		return basisList
	case basisBilled:
		if window == nil {
			return basisBilled
		}
		return fmt.Sprintf("%s%s%s to %s (%d days)", basisBilled, basisSeparator,
			window.From.UTC().Format(basisDateLayout), window.To.UTC().Format(basisDateLayout), window.Days)
	default:
		return ""
	}
}

// BasisChoiceDisplay describes the basis a command projected with, for a
// header or summary line. Billed applies only where enough bills exist.
func BasisChoiceDisplay(basis string) string {
	if basis == basisBilled {
		return "billed where at least 2 complete billed days exist, list otherwise"
	}
	return basisList
}

// CommitmentNote says a billed rate depends on commitments, and warns when
// one ends within the warning horizon. It names an end date only when a
// plugin returned one. It returns "" when there are no commitments.
func CommitmentNote(commitments []BilledCommitment) string {
	if len(commitments) == 0 {
		return ""
	}
	named := make([]string, 0, len(commitments))
	var soon []string
	for _, commitment := range commitments {
		label := commitment.ID
		if commitment.EndsAt != nil {
			label += " (ends " + commitment.EndsAt.UTC().Format(basisDateLayout) + ")"
		}
		named = append(named, label)
		if commitment.EndsSoon {
			soon = append(soon, commitment.ID)
		}
	}
	note := fmt.Sprintf("Billed under %s %s; the rate may change when %s.",
		plural(len(commitments), "commitment", "commitments"), strings.Join(named, ", "),
		plural(len(commitments), "it ends", "they end"))
	if len(soon) == 0 {
		return note
	}
	return fmt.Sprintf("Warning: %s %s %s within %d days. %s",
		plural(len(soon), "commitment", "commitments"), strings.Join(soon, ", "),
		plural(len(soon), "ends", "end"), commitmentWarningDays, note)
}

// BasisMixNote is the sentence for a total that adds billed and list-price
// amounts. It returns "" when the costs share one basis. A result with an
// error is a placeholder that adds nothing to the total, so it is not counted.
func BasisMixNote(costs []CostResult) string {
	bases := make([]string, 0, len(costs))
	for i := range costs {
		if costs[i].Error == nil {
			bases = append(bases, costs[i].ProjectedBasis)
		}
	}
	return basisMixNote(bases)
}

func basisMixNote(bases []string) string {
	billed, list := 0, 0
	for _, basis := range bases {
		switch basis {
		case basisBilled:
			billed++
		case basisList:
			list++
		}
	}
	return basisMixNoteCounts(billed, list)
}

func basisMixNoteCounts(billed, list int) string {
	return basisMixSentence("Total", billed, list)
}

// BasisCountsNote is the mixed-total sentence for counts of billed and
// list-price amounts. It returns "" when either count is zero.
func BasisCountsNote(billed, list int) string {
	return basisMixNoteCounts(billed, list)
}

// BasisOfCounts names the basis of billed and list-price amounts: list,
// billed, or mixed. It returns "" when there are none.
func BasisOfCounts(billed, list int) string {
	switch {
	case billed > 0 && list > 0:
		return basisMixed
	case billed > 0:
		return basisBilled
	case list > 0:
		return basisList
	default:
		return ""
	}
}

// BeforeBasisMixNote is BasisMixNote for a before total, which can mix bases
// when the after total does not: a deleted resource's bill beside a list-priced
// update. It names the before total so the two notes are not confused.
func BeforeBasisMixNote(costs []CostResult) string {
	billed, list := countBases(costs)
	return basisMixSentence("Before total", billed, list)
}

func basisMixSentence(subject string, billed, list int) string {
	if billed == 0 || list == 0 {
		return ""
	}
	return fmt.Sprintf("%s mixes bases: %d billed, %d list price.", subject, billed, list)
}

func countBases(costs []CostResult) (int, int) {
	billed, list := 0, 0
	for i := range costs {
		if costs[i].Error != nil {
			continue
		}
		switch costs[i].ProjectedBasis {
		case basisBilled:
			billed++
		case basisList:
			list++
		}
	}
	return billed, list
}

// basisMixed is CostsBasis for costs taken from both bases.
const basisMixed = "mixed"

// CostsBasis names the basis of a set of projected costs: list, billed, or
// mixed. It returns "" when none is labeled. Results with an error are
// placeholders and are not counted.
func CostsBasis(costs []CostResult) string {
	return BasisOfCounts(countBases(costs))
}

// ShownBasis is the basis a summary line names. List, the default, is not
// named there; an untagged amount is list price. JSON always carries it.
func ShownBasis(basis string) string {
	if basis == basisList {
		return ""
	}
	return basis
}

// CommitmentWarning is the commitment note of a cost whose commitment ends
// within the warning horizon, for a warnings list. It returns "" otherwise.
func CommitmentWarning(cost CostResult) string {
	for _, commitment := range cost.Commitments {
		if commitment.EndsSoon {
			return CommitmentNote(cost.Commitments)
		}
	}
	return ""
}

// BilledRateWarning is BilledRateUnavailableNote for a cost that kept list
// price because its bill could not be read, for a warnings list. It returns
// "" otherwise.
func BilledRateWarning(cost CostResult) string {
	if cost.BilledRateFailed {
		return BilledRateUnavailableNote
	}
	return ""
}

// BilledRateUnavailableNote is shown for a row whose billed rate could not be
// read. The row kept its list price, or stays unpriced when it had none.
const BilledRateUnavailableNote = "Billed rate unavailable; list price applies."

// basisFailureNote counts rows whose billed rate could not be read, for a
// totals line. It returns "" when there are none.
func basisFailureNote(failures int) string {
	if failures == 0 {
		return ""
	}
	return fmt.Sprintf("Billed rate unavailable for %d %s; list price applies.",
		failures, plural(failures, "resource", "resources"))
}

// BilledTag marks a billed amount in a table column. An untagged amount is
// list price.
const BilledTag = basisBilled

// BasisNote is the row note for a projected amount: its billed window and
// any commitment note. A list-price amount has none; the basis line names it.
func BasisNote(basis string, window *BilledWindow, commitments []BilledCommitment) string {
	if basis != basisBilled {
		return ""
	}
	label := BasisDisplay(basis, window)
	if note := CommitmentNote(commitments); note != "" {
		return label + basisSeparator + note
	}
	return label
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
