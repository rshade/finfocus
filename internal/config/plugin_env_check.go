package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// PluginEnvIssue is a plugin naming problem that keeps a setting from its
// plugin: one plugin spelled two ways across the config files (or against an
// installed or catalog name), or a FINFOCUS_PLUGIN_* variable that names no
// known plugin and is stored as a phantom entry. It carries names only, never
// a value. finfocus reports these and resolves nothing on the user's behalf.
type PluginEnvIssue struct {
	// File is the config file the Path belongs to. It is empty for a finding
	// about an environment variable, and on the dashboard Config page, which
	// names tiers rather than paths.
	File       string `json:"file,omitempty"`
	Path       string `json:"path"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

type issueSeverity int

const (
	severityWarning issueSeverity = iota
	severityError
)

// pluginEnvSeverity is how ValidatePluginEnv reports a PluginEnvIssue. It is
// deliberately a warning for now, so a misspelled plugin name does not stop
// an existing setup. Setting it to severityError is the whole switch to make
// every command that loads the config fail with exit 2.
const pluginEnvSeverity = severityWarning

const installedPluginLabel = "the installed or catalog plugin"

// isPluginRuntimeEnv reports a FINFOCUS_PLUGIN_* variable that configures a
// plugin process rather than naming a plugin setting: the health server of
// plugins built from the finfocus plugin init scaffold. Plugins inherit it
// from the finfocus environment, so it is not reported.
func isPluginRuntimeEnv(variable string) bool {
	switch variable {
	case "FINFOCUS_PLUGIN_HEALTH_ENDPOINT", "FINFOCUS_PLUGIN_HEALTH_PORT":
		return true
	default:
		return false
	}
}

// pluginEnvSources is what pluginEnvIssues reads: the two decoded config
// files, how to name each in a message, and the process environment.
type pluginEnvSources struct {
	global       map[string]any
	project      map[string]any
	globalLabel  string
	projectLabel string
	globalPath   string
	projectPath  string
	environ      []string
}

// spellingSource ranks where a plugin name comes from, lowest precedence first.
type spellingSource int

const (
	spellingInstalled spellingSource = iota
	spellingGlobal
	spellingProject
)

type pluginSpelling struct {
	name   string
	where  string
	file   string
	source spellingSource
}

// ValidatePluginEnv reports plugin naming problems in the global config file
// at globalPath, the project config file in projectDir (empty when no project
// resolves), and the FINFOCUS_PLUGIN_* variables in environ. The findings are
// warnings or errors as pluginEnvSeverity says.
func ValidatePluginEnv(globalPath, projectDir string, environ []string) (ValidationResult, error) {
	result := newValidationResult("")
	sources := pluginEnvSources{environ: environ}
	var err error
	if sources.global, _, err = loadDocument(globalPath); err != nil {
		return result, err
	}
	if globalPath != "" {
		sources.globalPath = PreferredConfigPath(globalPath)
		sources.globalLabel = fmt.Sprintf("the global config file (%s)", sources.globalPath)
	}
	if projectDir != "" {
		projectPath := ProjectConfigPath(projectDir)
		if sources.project, _, err = loadDocument(projectPath); err != nil {
			return result, err
		}
		sources.projectPath = PreferredConfigPath(projectPath)
		sources.projectLabel = fmt.Sprintf("the project config file (%s)", sources.projectPath)
	}
	for _, issue := range pluginEnvIssues(sources) {
		switch pluginEnvSeverity {
		case severityError:
			result.Errors = append(result.Errors, ValidationError{
				File: issue.File, Path: issue.Path, Message: issue.Message, Hint: issue.Suggestion,
			})
		case severityWarning:
			result.Warnings = append(result.Warnings, ValidationWarning{
				File: issue.File, Path: issue.Path, Message: issue.Message, Suggestion: issue.Suggestion,
			})
		}
	}
	result.Valid = len(result.Errors) == 0
	return result, nil
}

// pageEnvIssues is pluginEnvIssues for the dashboard Config page, which names
// the tiers instead of file paths.
func pageEnvIssues(globalDoc, projectDoc map[string]any, environ []string) []PluginEnvIssue {
	issues := pluginEnvIssues(pluginEnvSources{
		global:       globalDoc,
		project:      projectDoc,
		globalLabel:  "the global config file",
		projectLabel: "the project config file",
		environ:      environ,
	})
	if issues == nil {
		return []PluginEnvIssue{}
	}
	return issues
}

// pluginEnvIssues finds both kinds of PluginEnvIssue. It resolves variables
// with the same names the loader and the Config page use (pageEnvNames).
func pluginEnvIssues(src pluginEnvSources) []PluginEnvIssue {
	pluginDir, _ := src.global[keyPluginDir].(string)
	known := knownPluginNames(pluginDir)
	shared := sharedSegments(src, known)
	issues := spellingIssues(shared)
	names := pageEnvNames(src.global, src.project)
	prefixes := []string{PluginEnvPrefix}
	env := environMap(src.environ)
	if env["FINFOCUS_COMPAT"] == "1" || env["FINFOCUS_COMPAT"] == envBoolTrue {
		prefixes = append(prefixes, legacyPluginEnvPrefix)
	}
	for _, variable := range slices.Sorted(maps.Keys(env)) {
		for _, prefix := range prefixes {
			if issue, found := variableIssue(names, shared, prefix, variable); found {
				issues = append(issues, issue)
			}
		}
	}
	return issues
}

// sharedSegments groups every known and configured plugin name by its
// variable segment and keeps the segments more than one spelling shares
// where at least one spelling comes from a config file.
func sharedSegments(src pluginEnvSources, known map[string]struct{}) map[string][]pluginSpelling {
	bySegment := map[string][]pluginSpelling{}
	add := func(spelling pluginSpelling) {
		segment := pluginEnvSegment(spelling.name)
		bySegment[segment] = append(bySegment[segment], spelling)
	}
	for name := range known {
		add(pluginSpelling{name: name, where: installedPluginLabel, source: spellingInstalled})
	}
	for name := range docPluginKeys(src.global) {
		add(pluginSpelling{name: name, where: src.globalLabel, file: src.globalPath, source: spellingGlobal})
	}
	for name := range docPluginKeys(src.project) {
		add(pluginSpelling{name: name, where: src.projectLabel, file: src.projectPath, source: spellingProject})
	}
	shared := map[string][]pluginSpelling{}
	for segment, spellings := range bySegment {
		distinct := map[string]bool{}
		fromFile := false
		for _, spelling := range spellings {
			distinct[spelling.name] = true
			fromFile = fromFile || spelling.source != spellingInstalled
		}
		if len(distinct) > 1 && fromFile {
			slices.SortFunc(spellings, func(a, b pluginSpelling) int {
				return cmp.Or(cmp.Compare(a.source, b.source), cmp.Compare(a.name, b.name))
			})
			shared[segment] = spellings
		}
	}
	return shared
}

func spellingIssues(shared map[string][]pluginSpelling) []PluginEnvIssue {
	issues := make([]PluginEnvIssue, 0, len(shared))
	for _, segment := range slices.Sorted(maps.Keys(shared)) {
		spellings := shared[segment]
		named := make([]string, 0, len(spellings))
		for _, spelling := range spellings {
			if spelling.source == spellingInstalled {
				named = append(named, fmt.Sprintf("%s %s", installedPluginLabel, spelling.name))
				continue
			}
			named = append(named, fmt.Sprintf("plugins.%s in %s", spelling.name, spelling.where))
		}
		winner := spellings[len(spellings)-1]
		prefix := PluginEnvPrefix + segment + "_"
		issues = append(issues, PluginEnvIssue{
			File: winner.file,
			Path: "plugins." + winner.name,
			Message: fmt.Sprintf(
				"%s share the variable prefix %s, so a %s<KEY> variable matches none of them "+
					"and the plugin may not receive that setting.",
				strings.Join(named, " and "), prefix, prefix),
			Suggestion: "Spell the plugin one way in every config file: its install name, " +
				"as finfocus plugin list shows it.",
		})
	}
	return issues
}

// variableIssue reports a plugin setting variable that names no known plugin,
// so the loader files it under its first segment as a phantom entry.
func variableIssue(
	names pluginEnvNames,
	shared map[string][]pluginSpelling,
	prefix, variable string,
) (PluginEnvIssue, bool) {
	if isPluginRuntimeEnv(variable) {
		return PluginEnvIssue{}, false
	}
	match, ok := names.match(prefix, variable)
	if !ok || match.known {
		return PluginEnvIssue{}, false
	}
	phantom := "plugins." + match.plugin + "." + match.key
	consequence := fmt.Sprintf(
		"so finfocus stores it as the unknown key %s and the plugin may not receive that setting.",
		phantom,
	)
	if spellings, ambiguous := sharedPrefix(shared, strings.TrimPrefix(variable, prefix)); ambiguous {
		return PluginEnvIssue{
			Path: phantom,
			Message: fmt.Sprintf("%s matches more than one plugin spelling (%s), %s",
				variable, spellingNames(spellings), consequence),
			Suggestion: "Spell the plugin one way in every config file.",
		}, true
	}
	return PluginEnvIssue{
		Path:    phantom,
		Message: fmt.Sprintf("%s matches no installed, catalog, or configured plugin, %s", variable, consequence),
		Suggestion: fmt.Sprintf("Check the variable name: %s<PLUGIN>_<KEY>, with the plugin's install name "+
			"in upper case and hyphens as underscores.", prefix),
	}, true
}

// sharedPrefix returns the spellings of the longest shared segment that
// prefixes rest (the variable without its prefix).
func sharedPrefix(shared map[string][]pluginSpelling, rest string) ([]pluginSpelling, bool) {
	upper := strings.ToUpper(rest)
	best := ""
	for segment := range shared {
		if strings.HasPrefix(upper, segment+"_") && len(segment) > len(best) {
			best = segment
		}
	}
	if best == "" {
		return nil, false
	}
	return shared[best], true
}

func spellingNames(spellings []pluginSpelling) string {
	distinct := map[string]bool{}
	for _, spelling := range spellings {
		distinct[spelling.name] = true
	}
	return strings.Join(slices.Sorted(maps.Keys(distinct)), ", ")
}
