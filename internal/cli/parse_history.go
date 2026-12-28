package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/history"
	"github.com/rshade/finfocus/internal/sourceid"
)

const (
	flagInput       = "input"
	flagInputFormat = "input-format"

	// parserIdentityPrefix keeps any --input-format value, even "tf", out of
	// the namespace of Terraform histories.
	parserIdentityPrefix = "parse-id-"
)

// addHistoryInputFlags lets a history command name a parser project. Without
// it, Terraform files in the same directory select the Terraform history.
func addHistoryInputFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagInput, "",
		"Template file or project directory whose history to use, as passed to cost projected --input")
	cmd.Flags().String(flagInputFormat, "",
		"Format of --input (cfn, bicep, helm, kustomize); detected when omitted")
}

// resolveHistoryReadTarget is resolveHistoryCommandTarget for the commands that
// read or prune stored projections, which parser projects also have. --input
// wins, then a Terraform directory, then --stack, then a parser project
// detected in the working directory.
func resolveHistoryReadTarget(cmd *cobra.Command, dir string) (historyTarget, error) {
	target, selected, err := inputHistoryTarget(cmd, dir)
	if selected || err != nil {
		return target, err
	}
	target, err = resolveHistoryCommandTarget(cmd, dir)
	if !errors.Is(err, ErrStackRequired) {
		return target, err
	}
	detected, found, detectErr := detectedParserHistoryTarget(commandContext(cmd), dir)
	if detectErr != nil {
		return historyTarget{}, detectErr
	}
	if !found {
		return historyTarget{}, err
	}
	return detected, nil
}

// detectedParserHistoryTarget resolves the parser project in the working
// directory. It reports false when there is none, or when the directory is a
// Pulumi or Terraform project.
func detectedParserHistoryTarget(ctx context.Context, dir string) (historyTarget, bool, error) {
	source, err := DetectProjectOrParseSource(".")
	if err != nil || source.Kind != ProjectKindParse {
		return historyTarget{}, false, nil //nolint:nilerr // an unreadable directory holds no detected project
	}
	target, err := parserHistoryTarget(ctx, dir, parseTarget(costProjectedParams{}, source))
	return target, err == nil, err
}

// inputHistoryTarget resolves --input. It reports false when the flag is unset.
func inputHistoryTarget(cmd *cobra.Command, dir string) (historyTarget, bool, error) {
	input, err := cmd.Flags().GetString(flagInput)
	if err != nil {
		return historyTarget{}, false, err
	}
	format, err := cmd.Flags().GetString(flagInputFormat)
	if err != nil {
		return historyTarget{}, false, err
	}
	ctx := commandContext(cmd)
	if input == "" {
		if format != "" {
			return historyTarget{}, false, toValidationError(ctx, errors.New("--input-format requires --input"))
		}
		return historyTarget{}, false, nil
	}
	if stackSelected(cmd) {
		return historyTarget{}, false, toValidationError(ctx, errors.New("--input and --stack cannot be used together"))
	}
	target, err := parserHistoryTarget(ctx, dir, costProjectedParams{inputPath: input, inputFormat: format})
	if err != nil {
		return historyTarget{}, false, toValidationError(ctx, err)
	}
	return target, true, nil
}

func stackSelected(cmd *cobra.Command) bool {
	flag := cmd.Flag("stack")
	return flag != nil && flag.Value.String() != ""
}

// parserHistoryTarget is the timeline of one parser project. Its key holds the
// format and the path, so a CloudFormation template and a Terraform root in one
// directory keep separate histories.
func parserHistoryTarget(ctx context.Context, dir string, params costProjectedParams) (historyTarget, error) {
	path, format, err := parserHistorySource(params)
	if err != nil {
		return historyTarget{}, err
	}
	// Absolute first. EvalSymlinks leaves a relative directory such as "."
	// unchanged, and Getwd keeps the $PWD spelling of a symlinked working
	// directory. A directory is resolved itself, because the link may be its
	// last component. A file keeps its own name and only its directory is
	// resolved, so a symlinked file is not followed.
	path, err = filepath.Abs(path)
	if err != nil {
		return historyTarget{}, err
	}
	info, statErr := os.Stat(path)
	if statErr == nil && info.IsDir() {
		if resolved, linkErr := filepath.EvalSymlinks(path); linkErr == nil {
			path = resolved
		}
	} else if resolved, linkErr := filepath.EvalSymlinks(filepath.Dir(path)); linkErr == nil {
		path = filepath.Join(resolved, filepath.Base(path))
	}
	gitDir := path
	if statErr != nil || !info.IsDir() {
		gitDir = filepath.Dir(path)
	}
	identity, err := sourceid.Resolve(ctx, parserIdentityPrefix+format, gitDir, path, "")
	if err != nil {
		return historyTarget{}, err
	}
	name, err := history.CostFileNameFor(identity.Project, identity.Stack)
	if err != nil {
		return historyTarget{}, err
	}
	return historyTarget{
		Path:    filepath.Join(historyDir(dir), name),
		Project: identity.Project,
		Stack:   identity.Stack,
		Label:   format + ":" + identity.Label,
	}, nil
}

// parserHistorySource gives one path and format to every way of naming the same
// project: the directory, its only template, or a chart's marker file.
func parserHistorySource(params costProjectedParams) (string, string, error) {
	path := filepath.Clean(params.inputPath)
	format := strings.ToLower(strings.TrimSpace(params.inputFormat))
	if format == "" {
		detected, found, err := detectFormatForPath(path)
		if err != nil {
			return "", "", fmt.Errorf("detecting format for %q: %w", path, err)
		}
		if !found {
			return "", "", fmt.Errorf("could not detect format for %q; specify --%s", path, flagInputFormat)
		}
		format = detected
	}
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		source, detectErr := detectParseSource(path)
		if detectErr != nil {
			return "", "", detectErr
		}
		if source.Format == format && source.File != "" {
			path = source.File
		}
		return path, format, nil
	}
	marker := classifyParseFile(filepath.Base(path))
	if marker == format && (marker == formatHelm || marker == formatKustomize) {
		path = filepath.Dir(path)
	}
	return path, format, nil
}
