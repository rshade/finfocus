package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/stackload"
	"github.com/rshade/finfocus/internal/webui"
)

const parseOptionFlag = "parse-option"

func loadProjectedWithPlugins(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	audit *auditContext,
) ([]engine.ResourceDescriptor, bool, *stackload.Snapshot, []*pluginhost.Client, func(), error) {
	if resolved, useParser := resolveParseTarget(params); useParser {
		clients, cleanup, err := params.openPlugins(ctx, resolved.adapter, audit)
		if err != nil {
			return nil, false, nil, nil, nil, err
		}
		resources, err := loadParsedInput(ctx, cmd, resolved, clients)
		if err != nil {
			cleanup()
			return nil, false, nil, nil, nil, parseLoadError(ctx, audit, err)
		}
		return resources, false, nil, clients, cleanup, nil
	}
	resources, unchanged, snapshot, err := loadProjectedInventory(ctx, cmd, params, audit)
	if err != nil {
		return nil, false, nil, nil, nil, projectedLoadError(ctx, params, audit, err)
	}
	return resources, unchanged, snapshot, nil, func() {}, nil
}

func resolveParseTarget(params costProjectedParams) (costProjectedParams, bool) {
	if params.inputPath != "" {
		return params, true
	}
	if params.terraformState != "" || params.terraformPlan != "" ||
		params.pulumiJSONPath != "" || params.pulumiState != "" {
		return params, false
	}
	source, err := DetectProjectOrParseSource(".")
	if err != nil || source.Kind != ProjectKindParse {
		return params, false
	}
	return parseTarget(params, source), true
}

func parseTarget(params costProjectedParams, source ProjectSource) costProjectedParams {
	params.inputPath = source.Dir
	if params.inputFormat == "" || params.inputFormat == source.Format {
		params.detectedFile = source.File
	}
	if strings.TrimSpace(params.inputFormat) == "" {
		params.inputFormat = source.Format
	}
	return params
}

func webParseTarget(params overviewParams) *costProjectedParams {
	if params.pulumiState != "" || params.pulumiJSON != "" || params.terraformState != "" ||
		params.terraformPlan != "" {
		return nil
	}
	source, err := DetectProjectOrParseSource(params.projectDir)
	if err != nil || source.Kind != ProjectKindParse {
		return nil
	}
	target := parseTarget(costProjectedParams{parseOptions: params.parseOptions}, source)
	return &target
}

// loadParserRows returns the filtered overview rows of the parser project, and
// the parsed resources the other dashboard pages price, which apply the filter
// themselves.
func (p *OverviewPipeline) loadParserRows(
	ctx context.Context,
	target costProjectedParams,
	clients []*pluginhost.Client,
) ([]engine.OverviewRow, []engine.ResourceDescriptor, error) {
	resources := []engine.ResourceDescriptor{}
	rows, err := webui.LoadParsedOverview(ctx, func(ctx context.Context) ([]engine.ResourceDescriptor, error) {
		parsed, parseErr := loadParsedInput(ctx, p.cfg.cmd, target, clients)
		for _, resource := range parsed {
			// A parser that names no action declares the resource, and a
			// template does not say it is deployed.
			resource.Operation = cmp.Or(resource.Operation, engine.DiffOperationCreate)
			resources = append(resources, resource)
		}
		return resources, parseErr
	})
	if err != nil {
		return nil, nil, parserLoadError{err}
	}
	rows, err = validateAndApplyOverviewFilters(rows, p.cfg.params.filter)
	return rows, resources, err
}

func ensurePlugins(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	audit *auditContext,
	clients []*pluginhost.Client,
	resources []engine.ResourceDescriptor,
) ([]*pluginhost.Client, func(), error) {
	if clients != nil {
		return clients, func() {}, nil
	}
	opened, cleanup, err := params.openPlugins(ctx, params.adapter, audit)
	if err != nil {
		return nil, nil, err
	}
	warnNoTypeResolvingPlugin(cmd, params.terraformState, opened, resources)
	return opened, cleanup, nil
}

// errParseInput marks local user-input failures so parseLoadError classifies them
// as validation errors without masking operational RPC/plugin failures.
var errParseInput = errors.New("parse input")

func loadParsedInput(
	ctx context.Context,
	cmd *cobra.Command,
	params costProjectedParams,
	clients []*pluginhost.Client,
) ([]engine.ResourceDescriptor, error) {
	if params.detectedFile != "" &&
		pluginhost.SelectParserPlugin(clients, params.inputFormat, pluginhost.ParseInputModeContent) != nil {
		params.inputPath = params.detectedFile
	}
	info, err := os.Stat(params.inputPath)
	if err != nil {
		return nil, fmt.Errorf("%w: stat input %q: %w", errParseInput, params.inputPath, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: expected a regular file or directory: %q", errParseInput, params.inputPath)
	}
	if strings.TrimSpace(params.inputFormat) == "" {
		detected, found, detectErr := detectFormatForPath(params.inputPath)
		if detectErr != nil {
			return nil, fmt.Errorf("%w: detecting format for %q: %w", errParseInput, params.inputPath, detectErr)
		}
		if !found {
			return nil, fmt.Errorf(
				"%w: could not detect format for %q; specify --input-format",
				errParseInput,
				params.inputPath,
			)
		}
		params.inputFormat = detected
	}

	mode := pluginhost.ParseInputModeContent
	if info.IsDir() {
		mode = pluginhost.ParseInputModePath
	}

	parser := pluginhost.SelectParserPlugin(clients, params.inputFormat, mode)
	params.publishParserSource(parser, 0, false)
	if parser == nil {
		return nil, fmt.Errorf(
			"%w: %w",
			errParseInput,
			missingParserError{noParserPluginError(clients, params.inputFormat, mode)},
		)
	}

	opts, err := ingest.BuildParseOptions(params.parseOptions)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errParseInput, err)
	}

	var req *pbc.ParseRequest
	if mode == pluginhost.ParseInputModePath {
		req, err = ingest.BuildParseRootPathRequest(params.inputFormat, params.inputPath, opts)
	} else {
		req, err = ingest.BuildParseFileRequest(
			params.inputFormat,
			params.inputPath,
			parser.ParseLimits().MaxInputBytes,
			opts,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errParseInput, err)
	}

	resp, err := parser.Parse(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("parsing %s input %q: %w", params.inputFormat, params.inputPath, err)
	}
	if err = pluginsdk.ValidateParseResponse(req, resp); err != nil {
		return nil, fmt.Errorf("invalid parse response from plugin %q for %s input %q: %w",
			parser.Name, params.inputFormat, params.inputPath, err)
	}

	resources := ingest.AdaptParseResponse(resp)
	params.publishParserSource(parser, countParseWarnings(resp.GetWarnings()), declaresOnly(resources))
	printParseWarnings(cmd, resp.GetWarnings())
	return resources, nil
}

// declaresOnly reports whether no parsed resource is said to exist already. A
// resource with no action is only declared.
func declaresOnly(resources []engine.ResourceDescriptor) bool {
	return !slices.ContainsFunc(resources, func(resource engine.ResourceDescriptor) bool {
		return resource.Operation != "" && engine.MapOperationToStatus(resource.Operation) != engine.StatusCreating
	})
}

// parseLoadError wraps user-input parse errors as validation errors while
// preserving operational RPC/plugin failures (Unavailable, Internal, Canceled, etc.).
func parseLoadError(ctx context.Context, audit *auditContext, err error) error {
	audit.logFailure(ctx, err)
	if isParseValidationError(err) {
		return toValidationError(ctx, err)
	}
	return err
}

func isParseValidationError(err error) bool {
	if errors.Is(err, errParseInput) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	if gs, ok := errors.AsType[interface {
		error
		GRPCStatus() *status.Status
	}](err); ok {
		switch gs.GRPCStatus().Code() {
		case codes.InvalidArgument, codes.FailedPrecondition, codes.ResourceExhausted:
			return true
		case codes.OK, codes.Canceled, codes.Unknown, codes.DeadlineExceeded, codes.NotFound,
			codes.AlreadyExists, codes.PermissionDenied, codes.Aborted, codes.OutOfRange,
			codes.Unimplemented, codes.Internal, codes.Unavailable, codes.DataLoss, codes.Unauthenticated:
			return false
		}
	}
	return false
}

func noParserPluginError(clients []*pluginhost.Client, format, mode string) error {
	for _, client := range clients {
		if client != nil && client.SupportsParseFormat(format) {
			return fmt.Errorf(
				"plugin %q supports format %q but does not advertise %q input mode (modes: %s)",
				client.Name,
				format,
				mode,
				strings.Join(client.ParseLimits().InputModes, ", "),
			)
		}
	}
	return fmt.Errorf(
		"no installed plugin advertises %s capability for format %q with %q input mode",
		pluginhost.CapabilityCostParse,
		format,
		mode,
	)
}

// countParseWarnings counts the entries printParseWarnings labels WARNING.
func countParseWarnings(warnings []*pbc.ParseWarning) int {
	count := 0
	for _, w := range warnings {
		if w != nil && w.GetSeverity() != pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_INFO {
			count++
		}
	}
	return count
}

func printParseWarnings(cmd *cobra.Command, warnings []*pbc.ParseWarning) {
	if cmd == nil || len(warnings) == 0 {
		return
	}
	for _, w := range warnings {
		if w == nil {
			continue
		}
		severity := "WARNING"
		if w.GetSeverity() == pbc.ParseWarningSeverity_PARSE_WARNING_SEVERITY_INFO {
			severity = "INFO"
		}
		if sourceID := w.GetSourceId(); sourceID != "" {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s (%s): %s\n", severity, w.GetCode(), sourceID, w.GetMessage())
		} else {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s: %s\n", severity, w.GetCode(), w.GetMessage())
		}
	}
}
