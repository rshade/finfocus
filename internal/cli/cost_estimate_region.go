package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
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

// estimateRegion is the region a single-resource estimate resolved. Secret
// reports a project aws:region that FinFocus never reads because it is a
// Pulumi secret, so the error can say so instead of asking for it again.
type estimateRegion struct {
	Value  string
	Secret bool
}

// resolveEstimateRegion picks the region of a single-resource estimate in
// Pulumi's own order: --region, the project's aws:region (inside a Pulumi
// project), then AWS_REGION and AWS_DEFAULT_REGION. Only an AWS estimate reads
// the last two, so an Azure or GCP estimate is never given an AWS region.
// An explicit --region applies to any provider. A project config that cannot
// be read is reported on warnings, and fails with a validation error when the
// user named the stack, since the region they asked for cannot be found.
func resolveEstimateRegion(
	ctx context.Context,
	warnings io.Writer,
	stack string,
	params CostEstimateParams,
) (estimateRegion, error) {
	if params.Region != "" {
		return estimateRegion{Value: params.Region}, nil
	}
	if !isAWSEstimate(params.Provider) {
		return estimateRegion{}, nil
	}
	project, err := projectConfigRegion(ctx, warnings, stack, params.ResourceType)
	if err != nil {
		return estimateRegion{}, toValidationError(ctx, err)
	}
	if project.Value != "" {
		return project, nil
	}
	if region := os.Getenv("AWS_REGION"); region != "" {
		return estimateRegion{Value: region, Secret: project.Secret}, nil
	}
	return estimateRegion{Value: os.Getenv("AWS_DEFAULT_REGION"), Secret: project.Secret}, nil
}

func projectConfigRegion(
	ctx context.Context,
	warnings io.Writer,
	stack, resourceType string,
) (estimateRegion, error) {
	source, detectErr := DetectProjectSource(".")
	if detectErr != nil {
		logging.FromContext(ctx).Debug().Ctx(ctx).Err(detectErr).Msg("no project to read aws:region from")
		return estimateRegion{}, nil
	}
	if source.Kind != ProjectKindPulumi {
		return estimateRegion{}, nil
	}
	setting, configErr := stackload.ConfigRegion(ctx, source.Dir, stack, resourceType)
	if configErr == nil {
		return estimateRegion{Value: setting.Region, Secret: setting.Secret}, nil
	}
	log := logging.FromContext(ctx)
	log.Debug().Ctx(ctx).Err(configErr).Msg("pulumi config failed")
	log.Warn().Ctx(ctx).Err(stackload.Redacted(configErr)).
		Msg("could not read the Pulumi project's aws:region")
	if stack != "" {
		return estimateRegion{}, fmt.Errorf(
			"could not read aws:region from the Pulumi project for stack %q: %w", stack, configErr)
	}
	fmt.Fprintf(warnings,
		"warning: could not read aws:region from the Pulumi project (%v); checking AWS_REGION\n", configErr)
	return estimateRegion{}, nil
}

const (
	errCodeEstimateRegion   = "region_required"
	errCodeEstimateUnpriced = "estimate_unpriced"
)

// unpricedEstimateError fails a single-resource estimate whose modified side
// has no price, so a one-off estimate that cannot be priced never looks like
// $0.00. A missing region on an AWS estimate is a user-input error (exit 2);
// any other reason is the plugin's (exit 1). The plugin's own words always
// travel in the plugin_response field of ax's error envelope, which ax writes
// as JSON on stderr whatever the output mode.
func unpricedEstimateError(
	ctx context.Context,
	result *engine.EstimateResult,
	params CostEstimateParams,
	region estimateRegion,
) error {
	reason := result.ModifiedUnpricedReason()
	if reason == "" {
		return nil
	}
	missingRegion := region.Value == "" && isAWSEstimate(params.Provider)
	message := fmt.Sprintf("could not price %s", params.ResourceType)
	code, options := errCodeEstimateUnpriced, []ax.ErrorOption{}
	if missingRegion {
		message = fmt.Sprintf(
			"no AWS region for %s: checked --region, the project's aws:region, AWS_REGION, and AWS_DEFAULT_REGION."+
				" Pass --region, set aws:region in the Pulumi project config, or set AWS_REGION",
			params.ResourceType,
		)
		if region.Secret {
			message = fmt.Sprintf(
				"no AWS region for %s: the project's aws:region is set as a Pulumi secret, which FinFocus never reads."+
					" Pass --region or set AWS_REGION",
				params.ResourceType,
			)
		}
		code = errCodeEstimateRegion
		options = append(options, ax.WithErrorExitCode(ax.ExitValidation))
	}
	options = append(options,
		ax.WithErrorCause(errors.New(reason)),
		ax.WithErrorContext(map[string]any{"plugin_response": reason}),
	)
	return ax.NewError(ctx, code, message, options...)
}
