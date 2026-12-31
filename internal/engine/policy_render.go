package engine

import (
	"cmp"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
)

const maxPolicyMessageRunes = 200

// WritePolicyRules writes the header and one tab-separated row for each rule.
// The caller aligns them. Names come from plugins, so they are quoted.
func WritePolicyRules(w io.Writer, rules []PolicyRule, failedResources bool) error {
	header := "SOURCE\tRULE\tPASS\tFAIL\tN/A\tUNKNOWN\tUNPRICED\tFAILING / APPLICABLE PER MONTH\tFAIL %\tMANDATORY FAILURE"
	if failedResources {
		header += "\tFAILED RESOURCES"
	}
	if _, err := fmt.Fprintln(w, header); err != nil {
		return err
	}
	for i := range rules {
		r := &rules[i]
		display := r.Display()
		row := fmt.Sprintf("%q\t%q\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%t",
			r.Source, r.RuleID, r.Pass, r.Fail, r.NotApplicable, r.Unknown, r.Unpriced,
			display.Monthly, display.Percent, r.MandatoryFailure)
		if failedResources {
			row += fmt.Sprintf("\t%q", r.FailedResources)
		}
		if _, err := fmt.Fprintln(w, row); err != nil {
			return err
		}
	}
	return nil
}

// Display is the line that reports a source's missing results.
func (e PolicyError) Display() string {
	detail := fmt.Sprintf("%q: %s", e.Source, e.Error)
	if e.Unknown > 0 {
		detail += fmt.Sprintf(" (%d unknown)", e.Unknown)
	}
	return detail
}

// writePolicySummary writes the POLICY block of a cost report.
func writePolicySummary(w io.Writer, report *PolicyReport) error {
	if report == nil {
		return nil
	}
	if _, err := fmt.Fprintln(w, "POLICY"); err != nil {
		return err
	}
	if len(report.Rules) > 0 {
		if err := WritePolicyRules(w, report.Rules, false); err != nil {
			return err
		}
	} else if len(report.Errors) == 0 {
		if _, err := fmt.Fprintln(w, "No policy rule applies to these resources."); err != nil {
			return err
		}
	}
	for _, missing := range report.Errors {
		if _, err := fmt.Fprintln(w, missing.Display()); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

// writePolicyFailures lists why resources failed, mandatory failures first. It
// gives whole IDs, because the rows shorten a URN until it names nothing. It
// stands apart from the table because a line under a row would shift the columns
// of the rows after it.
func writePolicyFailures(w io.Writer, report *PolicyReport) error {
	if report == nil || len(report.failures) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w, "\nPOLICY FAILURES"); err != nil {
		return err
	}
	for _, severity := range []string{policyMandatory, policyAdvisory} {
		for _, failure := range report.failures {
			if failure.outcome.Severity != severity {
				continue
			}
			line := fmt.Sprintf("%s: %q %q %s",
				printableID(cmp.Or(failure.resourceID, failure.resourceType)),
				failure.outcome.Source, failure.outcome.RuleID, severity)
			if failure.outcome.Message != "" {
				line += fmt.Sprintf(": %q", shortPolicyMessage(failure.outcome.Message))
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	return nil
}

// printableID quotes an ID only when it holds control characters, which could
// otherwise add lines or drive the terminal.
func printableID(id string) string {
	if strings.ContainsFunc(id, unicode.IsControl) {
		return strconv.Quote(id)
	}
	return id
}

func shortPolicyMessage(message string) string {
	runes := []rune(message)
	if len(runes) <= maxPolicyMessageRunes {
		return message
	}
	return string(runes[:maxPolicyMessageRunes]) + "..."
}

// WriteUnchangedNotes follows the short text of a plan that changes nothing with
// its policy results, the billed-rate notes behind their amounts, and the plugins
// that did not start, any of which could have been a policy source.
func WriteUnchangedNotes(w io.Writer, diff *DiffResult) error {
	if err := WritePolicyResults(w, diff.Policy); err != nil {
		return err
	}
	if err := writeBasisErrors(w, diff.BasisErrors); err != nil {
		return err
	}
	return writePluginStartupErrors(w, diff.PluginStartupErrors)
}

// WritePolicyResults writes the policy block and the failures. It writes nothing
// for a nil report.
func WritePolicyResults(w io.Writer, report *PolicyReport) error {
	if report == nil {
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 0, defaultTabPadding, ' ', 0)
	fmt.Fprintln(tw)
	if err := writePolicySummary(tw, report); err != nil {
		return err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	return writePolicyFailures(w, report)
}
