package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"

	"google.golang.org/grpc/status"

	"github.com/rshade/finfocus/internal/ingest"
	"github.com/rshade/finfocus/internal/pluginhost"
	"github.com/rshade/finfocus/internal/webui"
)

type missingParserError struct{ error }

// parserLoadError marks a failure to parse the input, so the web overview
// explains it as one. Other load-phase failures, such as a bad --filter, keep
// the generic message.
type parserLoadError struct{ error }

func (e parserLoadError) Unwrap() error { return e.error }

// validateWebParseOptions rejects options the session could not use: a bad
// key=value, or a source that no parser plugin reads.
func validateWebParseOptions(params overviewParams) error {
	if len(params.parseOptions) == 0 {
		return nil
	}
	if _, err := ingest.BuildParseOptions(params.parseOptions); err != nil {
		return err
	}
	if webParseTarget(params) == nil {
		return fmt.Errorf("--%s applies only to a project a parser plugin reads, "+
			"such as CloudFormation, Bicep, Helm, or Kustomize", parseOptionFlag)
	}
	return nil
}

// parserFailureMessage exposes only the location of a parser diagnostic.
// Error text can include source lines, absolute paths and provider secrets.
func parserFailureMessage(target costProjectedParams, err error) string {
	if _, ok := errors.AsType[missingParserError](err); ok {
		return fmt.Sprintf(
			"No compatible parser for %s. Install a plugin supporting this format and input mode, then restart finfocus --web.",
			target.inputFormat,
		)
	}
	message := "Could not parse the project. Check the input and the parser plugin. " +
		"The terminal shows the reason. If the parser needs an option, " +
		"restart finfocus --web with --parse-option key=value."
	rpc, ok := status.FromError(err)
	if !ok {
		return message
	}
	location := regexp.MustCompile(
		`(?:^|[[:space:]/\\])([A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}\.(?:ya?ml|json|template|bicep)):([1-9][0-9]{0,8})\b`,
	)
	parts := location.FindStringSubmatch(rpc.Message())
	if parts == nil {
		return message
	}
	if !parsedInputHasFile(target, parts[1]) {
		return message
	}
	return fmt.Sprintf("Could not parse %s at line %s. Check the input and retry.", parts[1], parts[2])
}

// parsedInputHasFile reports whether name, from a plugin diagnostic, is the
// parsed file or a file inside the parsed directory, so the dashboard never
// names a file the parser was not given.
func parsedInputHasFile(target costProjectedParams, name string) bool {
	if target.detectedFile != "" {
		return filepath.Base(target.detectedFile) == name
	}
	root := target.inputPath
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	found := false
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // An unreadable entry is not the named file.
		}
		if entry.Type().IsRegular() && entry.Name() == name {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// publishParserSource reports the actual input after content/path negotiation.
func (p costProjectedParams) publishParserSource(parser *pluginhost.Client, warnings int, declaresOnly bool) {
	if p.reportParser == nil {
		return
	}
	source := webui.ParserSource{
		Format: p.inputFormat, Input: filepath.Base(p.inputPath), Warnings: warnings, DeclaresOnly: declaresOnly,
	}
	if parser != nil {
		source.Plugin = parser.Name
	}
	p.reportParser(source)
}
