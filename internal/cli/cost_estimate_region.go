package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/rshade/ax-go"

	"github.com/rshade/finfocus/internal/engine"
	"github.com/rshade/finfocus/internal/logging"
	"github.com/rshade/finfocus/internal/resourcetype"
	"github.com/rshade/finfocus/internal/stackload"
)

const awsEstimateProvider = "aws"

func isAWSEstimate(provider string) bool {
	return resourcetype.NormalizeProvider(provider) == awsEstimateProvider
}

// resolveEstimateRegion picks the region of a single-resource estimate in
// Pulumi's own order: --region, the project's aws:region (inside a Pulumi
// project), then AWS_REGION and AWS_DEFAULT_REGION. Only an AWS estimate reads
// the last two, so an Azure or GCP estimate is never given an AWS region.
// An explicit --region applies to any provider.
func resolveEstimateRegion(ctx context.Context, stack string, params CostEstimateParams) string {
	if params.Region != "" {
		return params.Region
	}
	if !isAWSEstimate(params.Provider) {
		return ""
	}
	if region := projectConfigRegion(ctx, stack, params.ResourceType); region != "" {
		return region
	}
	if region := os.Getenv("AWS_REGION"); region != "" {
		return region
	}
	return os.Getenv("AWS_DEFAULT_REGION")
}

func projectConfigRegion(ctx context.Context, stack, resourceType string) string {
	source, err := DetectProjectSource(".")
	if err != nil || source.Kind != ProjectKindPulumi {
		return ""
	}
	region, configErr := stackload.ConfigRegion(ctx, source.Dir, stack, resourceType)
	if configErr != nil {
		logging.FromContext(ctx).Warn().Ctx(ctx).Err(configErr).
			Msg("could not read the Pulumi project's aws:region; checking the environment")
		return ""
	}
	return region
}

const (
	errCodeEstimateRegion   = "region_required"
	errCodeEstimateUnpriced = "estimate_unpriced"
)

// unpricedEstimateError fails a single-resource estimate whose modified side
// has no price, so a one-off estimate that cannot be priced never looks like
// $0.00. A missing region on an AWS estimate is a user-input error (exit 2);
// any other reason is the plugin's (exit 1). The plugin's own words travel in
// the plugin_response field of ax's error envelope, and in the message for a
// human reader.
func unpricedEstimateError(
	ctx context.Context,
	machine bool,
	result *engine.EstimateResult,
	params CostEstimateParams,
	region string,
) error {
	reason := result.ModifiedUnpricedReason()
	if reason == "" {
		return nil
	}
	missingRegion := region == "" && isAWSEstimate(params.Provider)
	message := fmt.Sprintf("could not price %s", params.ResourceType)
	code, options := errCodeEstimateUnpriced, []ax.ErrorOption{}
	if missingRegion {
		message = fmt.Sprintf(
			"no AWS region for %s: checked --region, the project's aws:region, AWS_REGION, and AWS_DEFAULT_REGION."+
				" Pass --region, set aws:region in the Pulumi project config, or set AWS_REGION",
			params.ResourceType,
		)
		code = errCodeEstimateRegion
		options = append(options, ax.WithErrorExitCode(ax.ExitValidation))
	}
	options = append(options, ax.WithErrorCause(errors.New(reason)))
	if machine {
		options = append(options, ax.WithErrorContext(map[string]any{"plugin_response": reason}))
	} else {
		message += "\nplugin response: " + reason
	}
	return ax.NewError(ctx, code, message, options...)
}
