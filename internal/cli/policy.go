package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"

	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/spec"
)

func newPolicyCmd() *cobra.Command {
	group := &cobra.Command{Use: "policy", Short: "Inspect plugin policy results"}
	params := costProjectedParams{utilization: 1}
	var code int
	var allowUnknown bool
	check := &cobra.Command{
		Use: "check", Short: "Show policy failures weighted by projected monthly cost",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			format, err := resolvedCommandOutput(cmd, params.output)
			if err != nil {
				return err
			}
			if err = validateCostProjectedParams(params); err != nil {
				return toValidationError(cmd.Context(), err)
			}
			if code < 0 || code > 255 {
				return toValidationError(cmd.Context(), errors.New("--exit-code must be between 0 and 255"))
			}
			report, err := runPolicyCheck(cmd, params)
			if err != nil {
				return err
			}
			if err = writePolicyReport(cmd.OutOrStdout(), format, report); err != nil {
				return fmt.Errorf("writing policy report: %w", err)
			}
			return policyGate(cmd.Context(), report, code, allowUnknown)
		},
	}
	flags := check.Flags()
	flags.StringVar(&params.pulumiJSONPath, "pulumi-json", "", "Pulumi preview JSON file")
	flags.StringVar(&params.pulumiState, "pulumi-state", "", "Pulumi stack export JSON file")
	flags.StringVar(&params.terraformPlan, "terraform-plan", "", "Terraform or OpenTofu show -json file")
	flags.StringVar(&params.terraformState, "terraform-state", "", "Terraform state file")
	flags.StringVar(&params.output, "output", "", "Output format: table, json, or ndjson")
	flags.IntVar(&code, "exit-code", 1, "Exit code for mandatory failures or incomplete checks (0 disables the gate)")
	flags.BoolVar(&allowUnknown, "allow-unknown", false, "Allow missing policy results and plugin startup failures")
	addProjectedBasisFlag(check)
	group.AddCommand(check)
	return group
}

func policyGate(ctx context.Context, report engine.PolicyReport, code int, allowUnknown bool) error {
	if code == 0 {
		return nil
	}
	if report.MandatoryFailure {
		return ax.NewError(ctx, "policy_failed", "mandatory policy failed", ax.WithErrorExitCode(code))
	}
	if allowUnknown || len(report.Errors) == 0 {
		return nil
	}
	details := make([]string, 0, len(report.Errors))
	for _, e := range report.Errors {
		details = append(details, e.Display())
	}
	return ax.NewError(
		ctx,
		"policy_incomplete",
		"policy check incomplete: "+strings.Join(details, ", "),
		ax.WithErrorExitCode(code),
	)
}

func policySources(clients []*pluginhost.Client) []*pluginhost.Client {
	var sources []*pluginhost.Client
	for _, c := range clients {
		// Legacy pricing plugins advertise all capabilities implicitly.
		if c != nil && c.Metadata != nil && len(c.Metadata.Capabilities) > 0 &&
			c.AdvertisesCapability(pbc.PluginCapability_PLUGIN_CAPABILITY_POLICY_SOURCE) {
			sources = append(sources, c)
		}
	}
	return sources
}

func runPolicyCheck(cmd *cobra.Command, params costProjectedParams) (engine.PolicyReport, error) {
	ctx := cmd.Context()
	audit := newAuditContext(ctx, "policy check", map[string]string{auditKeyOutput: params.output})
	var failures []engine.PluginStartupError
	if params.openPlugins == nil {
		params.openPlugins = projectedOpener(&failures)
	}
	clients, closePlugins, err := params.openPlugins(ctx, "", audit)
	if err != nil {
		return engine.PolicyReport{}, err
	}
	defer closePlugins()
	sources := policySources(clients)
	if len(sources) == 0 {
		return engine.PolicyReport{}, toValidationError(ctx, missingPolicySource(failures))
	}
	resources, _, _, err := loadProjectedInventory(ctx, cmd, params, audit)
	if err != nil {
		return engine.PolicyReport{}, projectedLoadError(ctx, params, audit, err)
	}
	cfg, dir := projectedPricingConfig("")
	eng, store, cleanup := newEngineWithCache(ctx, cmd, clients, spec.NewLoader(dir), cfg)
	defer cleanup()
	if err = applyProjectionSettings(cmd, eng, cfg); err != nil {
		return engine.PolicyReport{}, toValidationError(ctx, err)
	}
	eng = eng.WithPricingSpecFallback(pricingSpecFallbackForCmd(cmd, false, cfg))
	resources = resolveResourceTypes(ctx, clients, store, resources)
	engine.ResolveInventoryRefs(ctx, resources)
	return buildPolicyReport(ctx, eng, sources, liveDescriptors(resources), failures)
}

// missingPolicySource keeps the install guidance and names every plugin that
// failed to start.
func missingPolicySource(failures []engine.PluginStartupError) error {
	var report engine.PolicyReport
	addStartupFailures(&report, failures)
	missing := &engine.PolicySourceMissingError{}
	for _, failure := range report.Errors {
		missing.Failed = append(missing.Failed, failure.Source)
	}
	return missing
}

// addStartupFailures lists plugins that never started. Their capabilities are
// unknown, so any of them may have been a policy source.
func addStartupFailures(report *engine.PolicyReport, failures []engine.PluginStartupError) {
	seen := make(map[string]bool, len(failures))
	for _, failure := range failures {
		if !seen[failure.Name] {
			seen[failure.Name] = true
			report.Errors = append(report.Errors,
				engine.PolicyError{Source: failure.Name, Error: "plugin failed to start"})
		}
	}
}

func buildPolicyReport(
	ctx context.Context,
	eng *engine.Engine,
	sources []*pluginhost.Client,
	resources []engine.ResourceDescriptor,
	failures []engine.PluginStartupError,
) (engine.PolicyReport, error) {
	if len(sources) == 0 {
		return engine.PolicyReport{}, missingPolicySource(failures)
	}
	report, err := eng.CheckPolicies(ctx, resources, sources)
	if err != nil {
		return report, err
	}
	addStartupFailures(&report, failures)
	return report, nil
}

func (d *webData) policyCheck(ctx context.Context) (engine.PolicyReport, error) {
	// The session engine must exist, and the query gate keeps the plugin set
	// from being replaced under this check.
	_, release, err := d.queryEngine(ctx)
	if err != nil {
		return engine.PolicyReport{}, err
	}
	defer release()
	inventory, err := d.plannedResources()
	if err != nil {
		return engine.PolicyReport{}, err
	}
	// Match Overview filters against original types while retaining the
	// resolved target properties for both sides of billed pricing.
	carryInventoryRefs(ctx, d.clients, d.cache, inventory, inventory)
	resources, err := d.filterResources(liveDescriptors(inventory))
	if err != nil {
		return engine.PolicyReport{}, err
	}
	resources = resolveResourceTypes(ctx, d.clients, d.cache, resources)
	// Price with the project's settings and local specs, as the command does.
	cfg, specDir := projectedPricingConfig("")
	eng, err := d.buildQueryEngine(ctx, cfg, d.pricingClients(), spec.NewLoader(specDir))
	if err != nil {
		return engine.PolicyReport{}, err
	}
	return buildPolicyReport(ctx, eng, policySources(d.clients), resources, d.pluginStartupFailures())
}

// overviewPolicies checks the overview's rows with the plugins the dashboard uses
// now. It leaves the query gate before it asks a source: a source can take a
// minute, and every other page needs the gate. A plugin reload can then close a
// client in use, which only leaves unknown results until the check that follows
// each reload.
func (d *webData) overviewPolicies(
	ctx context.Context, rows []engine.OverviewRow, checking func(),
) (*engine.OverviewPolicies, error) {
	eng, release, err := d.queryEngine(ctx)
	if err != nil {
		return nil, err
	}
	sources := policySources(d.clients)
	release()
	if len(sources) == 0 {
		return nil, nil //nolint:nilnil // no source means no policy results, which is not a failure
	}
	checking()
	return eng.CheckOverviewPolicies(ctx, rows, sources)
}

func writePolicyReport(w io.Writer, format string, report engine.PolicyReport) error {
	if format != outputFormatTable {
		return json.NewEncoder(w).Encode(report)
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, tabPadding, ' ', 0)
	if err := engine.WritePolicyRules(tw, report.Rules, true); err != nil {
		return err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, e := range report.Errors {
		fmt.Fprintln(&b, e.Display())
	}
	if len(report.BasisErrors) > 0 {
		b.WriteString("\nBILLED RATE NOTES\n")
	}
	for _, e := range report.BasisErrors {
		fmt.Fprintf(&b, "%q %q: %q\n", e.ResourceType, e.ResourceID, e.Message)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
