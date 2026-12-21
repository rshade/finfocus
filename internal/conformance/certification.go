package conformance

import (
	"fmt"
	"strings"
	"time"
)

// CertificationReport represents the result of a plugin certification process.
type CertificationReport struct {
	PluginName    string    `json:"plugin_name"`
	PluginVersion string    `json:"plugin_version"`
	Certified     bool      `json:"certified"`
	CertifiedAt   time.Time `json:"certified_at"`
	Issues        []string  `json:"issues,omitempty"`
	SuiteSummary  Summary   `json:"suite_summary"`
	SpecLevel     string    `json:"spec_level,omitempty"`
}

// Certify evaluates a SuiteReport and returns a CertificationReport for the specified plugin name and version.
// It sets CertifiedAt to the current time and copies the suite summary from suiteReport.
// If the suite summary indicates any failures, Certified is set to false and Issues is populated with entries
// formatted as "<TestName>: <Error>" for each result whose status is StatusFail or StatusError.
// If there are no failures, Certified is set to true.
// The returned *CertificationReport contains the plugin identification, certification status, timestamp,
// any collected issues, and the suite summary.
func Certify(suiteReport *SuiteReport, name, version string) *CertificationReport {
	report := &CertificationReport{
		PluginName:    name,
		PluginVersion: version,
		CertifiedAt:   time.Now(),
		SuiteSummary:  suiteReport.Summary,
		SpecLevel:     suiteReport.SpecLevel,
	}

	// A skipped required probe is unverified, so it blocks certification like a failure.
	// Skipped unadvertised optional-service suites and advisory warnings do not.
	for _, res := range suiteReport.Results {
		switch res.Status {
		case StatusFail, StatusError:
			report.Issues = append(report.Issues, fmt.Sprintf("%s: %s", res.TestName, res.Error))
		case StatusSkip:
			if !isOptionalServiceSkip(res) {
				report.Issues = append(report.Issues, fmt.Sprintf("%s: skipped: %s", res.TestName, res.Error))
			}
		case StatusPass, StatusWarn:
		}
	}
	report.Certified = len(report.Issues) == 0 &&
		suiteReport.Summary.Failed == 0 &&
		suiteReport.Summary.Errors == 0

	return report
}

// GenerateMarkdown generates a markdown report for certification.
func (r *CertificationReport) GenerateMarkdown() string {
	status := "❌ FAILED"
	if r.Certified {
		status = "✅ CERTIFIED"
	}

	var sb strings.Builder
	sb.WriteString("# FinFocus Plugin Certification\n\n")
	fmt.Fprintf(&sb, "**Plugin**: %s\n", r.PluginName)
	fmt.Fprintf(&sb, "**Version**: %s\n", r.PluginVersion)
	fmt.Fprintf(&sb, "**Status**: %s\n", status)
	fmt.Fprintf(&sb, "**Date**: %s\n", r.CertifiedAt.Format(time.RFC1123))
	if r.SpecLevel != "" {
		fmt.Fprintf(&sb, "**Spec Level**: %s\n", r.SpecLevel)
	}
	sb.WriteString("\n")

	sb.WriteString("## Summary\n\n")
	fmt.Fprintf(&sb, "- Total Tests: %d\n", r.SuiteSummary.Total)
	fmt.Fprintf(&sb, "- Passed: %d\n", r.SuiteSummary.Passed)
	fmt.Fprintf(&sb, "- Failed: %d\n", r.SuiteSummary.Failed)
	fmt.Fprintf(&sb, "- Errors: %d\n", r.SuiteSummary.Errors)
	fmt.Fprintf(&sb, "- Skipped: %d\n", r.SuiteSummary.Skipped)
	fmt.Fprintf(&sb, "- Warnings: %d\n\n", r.SuiteSummary.Warnings)

	if len(r.Issues) > 0 {
		sb.WriteString("## Issues\n\n")
		for _, issue := range r.Issues {
			sb.WriteString("- " + issue + "\n")
		}
	}

	return sb.String()
}
