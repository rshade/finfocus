package viewmodel

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/rshade/finfocus/internal/blame"
	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/history"
)

const (
	blameBranch     = "  ├─ "
	blameLastBranch = "  └─ "
	blameStem       = "  │    "
	blameLastStem   = "       "
	blameLeaf       = "├─ "
	blameLastLeaf   = "└─ "
)

// RenderBlameTable prints report as a tree. It reads the display strings, so
// call PopulateBlameDisplay first.
func RenderBlameTable(w io.Writer, report blame.Report) error {
	var lines []string
	for i, inflection := range report.Inflections {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, blameInflectionLines(inflection)...)
	}
	if len(report.Inflections) == 0 && report.Display != nil {
		lines = append(lines, report.Display.Status)
	}
	if len(report.Inflections) > 0 && len(report.Availability.Notes) > 0 {
		lines = append(lines, "")
	}
	for _, note := range report.Availability.Notes {
		lines = append(lines, "Note: "+note)
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, blamePrintable(line)); err != nil {
			return fmt.Errorf("writing blame table: %w", err)
		}
	}
	return nil
}

// blamePrintable drops control characters: names, paths, and notes come from
// the stack and must not drive the terminal.
func blamePrintable(line string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, line)
}

func blameInflectionLines(inflection blame.SpendInflection) []string {
	lines := []string{inflection.Display.Headline}
	for i, cause := range inflection.Causes {
		branch, stem := blameBranch, blameStem
		if i == len(inflection.Causes)-1 {
			branch, stem = blameLastBranch, blameLastStem
		}
		lines = append(lines, branch+blameCauseHeading(cause), stem+blameCauseDetail(cause))
		children := blameCauseChildren(cause)
		for j, child := range children {
			leaf := blameLeaf
			if j == len(children)-1 {
				leaf = blameLastLeaf
			}
			lines = append(lines, stem+leaf+child)
		}
	}
	return lines
}

func blameCauseHeading(cause blame.AttributionCause) string {
	heading := cause.Display.Classification
	if cause.Display.Share != "" {
		heading += " (" + cause.Display.Share + ")"
	}
	reason := cause.Display.Update
	switch cause.Classification {
	case blame.Unattributed:
		reason = cause.Display.UnattributedReason
	case blame.Indirect:
		if reason == "" {
			reason = blameDriverUpdates(cause.IndirectDrivers)
		}
	case blame.Direct:
	}
	if reason == "" {
		return heading
	}
	return heading + ": " + reason
}

func blameDriverUpdates(drivers []blame.IndirectDriver) string {
	var labels []string
	for _, driver := range drivers {
		if !slices.Contains(labels, driver.Update.Display) {
			labels = append(labels, driver.Update.Display)
		}
	}
	return strings.Join(labels, "; ")
}

func blameCauseDetail(cause blame.AttributionCause) string {
	detail := cause.ResourceType + "::" + engine.ExtractResourceDisplayName(cause.URN)
	if cause.Display.Change != "" {
		detail += "  " + cause.Display.Change
	}
	detail += fmt.Sprintf("  (%s, %s)", cause.Display.DailyDelta, cause.Display.MonthlyDelta)
	if cause.Provenance == history.DailyProvenanceEstimated {
		detail += " [" + cause.Display.Provenance + "]"
	}
	return detail
}

func blameCauseChildren(cause blame.AttributionCause) []string {
	var children []string
	if cause.Classification == blame.Indirect {
		children = append(children, cause.Display.Drivers...)
		var sites []string
		for _, driver := range cause.IndirectDrivers {
			if driver.Location != nil && !slices.Contains(sites, driver.Location.Display) {
				sites = append(sites, driver.Location.Display)
			}
		}
		children = append(children, sites...)
	} else if cause.Display.Location != "" {
		children = append(children, cause.Display.Location)
	}
	for _, candidate := range cause.CandidateUpdates {
		children = append(children, "Candidate: "+candidate.Display)
	}
	return children
}
