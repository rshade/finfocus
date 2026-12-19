// Copyright 2025-2026 Richard Shade. All rights reserved.
// Licensed under the Apache License, Version 2.0. See LICENSE for details.

package specadoption

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"gopkg.in/yaml.v3"
)

const (
	// BaselineFile is the name of the seeded descriptor-name snapshot.
	BaselineFile = "spec-baseline.txt"
	// AdoptionFile is the name of the file that classifies names added after
	// the baseline.
	AdoptionFile = "spec-adoption.yaml"

	baselineHeader = "# finfocus-spec "
	wildcardSuffix = ".*"
	notApplicable  = "n/a: "
)

var issueRef = regexp.MustCompile(`^#[1-9][0-9]*$`)

// Names is the descriptor name set of one proto package.
type Names struct {
	// All holds every service, RPC, message field, enum value, and extension,
	// sorted.
	// An enum value is named after its enum, for example
	// finfocus.v1.PluginCapability.PLUGIN_CAPABILITY_CARBON.
	All []string
	// Containers holds every message and enum full name, the only valid
	// targets of an adoption wildcard.
	Containers map[string]bool
}

// BaselineNames returns what the baseline records: every name in All plus
// every message and enum name, so a wildcard can tell an old message that
// had no fields from a new one.
func (n *Names) BaselineNames() []string {
	return slices.Concat(n.All, slices.Collect(maps.Keys(n.Containers)))
}

// Collect returns the descriptor names of every file in pkg that files has
// registered. Synthetic map-entry messages are skipped, since the map field
// that declares one is already named.
func Collect(files *protoregistry.Files, pkg protoreflect.FullName) Names {
	names := Names{Containers: map[string]bool{}}
	files.RangeFilesByPackage(pkg, func(fd protoreflect.FileDescriptor) bool {
		services := fd.Services()
		for i := range services.Len() {
			svc := services.Get(i)
			names.All = append(names.All, string(svc.FullName()))
			methods := svc.Methods()
			for j := range methods.Len() {
				names.All = append(names.All, string(methods.Get(j).FullName()))
			}
		}
		names.addMessages(fd.Messages())
		names.addEnums(fd.Enums())
		names.addExtensions(fd.Extensions())
		return true
	})
	slices.Sort(names.All)
	return names
}

func (n *Names) addMessages(messages protoreflect.MessageDescriptors) {
	for i := range messages.Len() {
		msg := messages.Get(i)
		if msg.IsMapEntry() {
			continue
		}
		n.Containers[string(msg.FullName())] = true
		fields := msg.Fields()
		for j := range fields.Len() {
			n.All = append(n.All, string(fields.Get(j).FullName()))
		}
		n.addMessages(msg.Messages())
		n.addEnums(msg.Enums())
		n.addExtensions(msg.Extensions())
	}
}

// addExtensions records fields pkg declares on another package's messages,
// such as a custom method option. The extended message does not list them.
func (n *Names) addExtensions(extensions protoreflect.ExtensionDescriptors) {
	for i := range extensions.Len() {
		n.All = append(n.All, string(extensions.Get(i).FullName()))
	}
}

func (n *Names) addEnums(enums protoreflect.EnumDescriptors) {
	for i := range enums.Len() {
		enum := enums.Get(i)
		n.Containers[string(enum.FullName())] = true
		values := enum.Values()
		for j := range values.Len() {
			n.All = append(n.All, string(enum.FullName())+"."+string(values.Get(j).Name()))
		}
	}
}

// FormatBaseline renders the baseline file: a header naming the spec version,
// then one sorted name per line, with LF endings and a trailing newline.
func FormatBaseline(version string, names []string) []byte {
	sorted := slices.Sorted(slices.Values(names))
	var buf bytes.Buffer
	buf.WriteString(baselineHeader + version + "\n")
	for _, name := range slices.Compact(sorted) {
		buf.WriteString(name + "\n")
	}
	return buf.Bytes()
}

// ParseBaseline reads a file FormatBaseline wrote. It returns the spec
// version from the header and the names that follow.
func ParseBaseline(data []byte) (string, []string, error) {
	header, body, _ := strings.Cut(string(data), "\n")
	version, ok := strings.CutPrefix(header, baselineHeader)
	if !ok || strings.TrimSpace(version) == "" {
		return "", nil, fmt.Errorf("%s must start with %q and the spec version", BaselineFile, baselineHeader)
	}
	var names []string
	for line := range strings.SplitSeq(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return strings.TrimSpace(version), names, nil
}

// ParseAdoption reads the adoption file: a YAML map from a descriptor name,
// or a message or enum wildcard such as finfocus.v1.SomeNewRecord.*, to its
// classification. An empty file is an empty map. A second YAML document is an
// error, since its entries would otherwise be ignored.
func ParseAdoption(data []byte) (map[string]string, error) {
	var adoption map[string]string
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&adoption); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w (quote each value: \"#NNNN\" or \"n/a: <reason>\")", AdoptionFile, err)
	}
	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s must be one YAML document; remove the --- separator", AdoptionFile)
	}
	return adoption, nil
}

// ValidClassification checks one adoption value: the core issue that adopts
// the name ("#NNNN") or the reason core does not need it ("n/a: <reason>").
func ValidClassification(value string) error {
	if issueRef.MatchString(value) {
		return nil
	}
	if reason, ok := strings.CutPrefix(value, notApplicable); ok && strings.TrimSpace(reason) != "" {
		return nil
	}
	if value == "" {
		return errors.New(`is empty; quote it, since # starts a YAML comment: "#NNNN" or "n/a: <reason>"`)
	}
	return fmt.Errorf(`%q is neither "#NNNN" nor "n/a: <reason>"`, value)
}

// Report lists everything Check found wrong. A zero Report means every name
// is classified and neither file names anything the descriptors lack.
type Report struct {
	// Unclassified names are in neither file.
	Unclassified []string
	// StaleBaseline names are in the baseline but no longer in the descriptors.
	StaleBaseline []string
	// StaleAdoption keys name nothing the descriptors define, or are
	// wildcards that do not name one wholly new message or enum: one with no
	// name in the baseline.
	StaleAdoption []string
	// Redundant keys name a baseline name exactly.
	Redundant []string
	// Malformed lists "key: problem" for each invalid classification. A
	// wildcard must be "n/a: <reason>": names core adopts are listed one by one.
	Malformed []string
}

// Check compares the descriptor names with the baseline and adoption files.
func Check(names Names, baseline []string, adoption map[string]string) Report {
	current := make(map[string]bool, len(names.All))
	for _, name := range names.All {
		current[name] = true
	}
	inBaseline := make(map[string]bool, len(baseline))
	var report Report
	for _, name := range baseline {
		inBaseline[name] = true
		if !current[name] && !names.Containers[name] {
			report.StaleBaseline = append(report.StaleBaseline, name)
		}
	}

	var wildcards []string
	for key, value := range adoption {
		target, isWildcard := strings.CutSuffix(key, wildcardSuffix)
		if err := ValidClassification(value); err != nil {
			report.Malformed = append(report.Malformed, key+": "+err.Error())
		} else if isWildcard && !strings.HasPrefix(value, notApplicable) {
			report.Malformed = append(report.Malformed,
				key+": a wildcard must be \"n/a: <reason>\"; list each name core adopts with its issue")
		}
		switch {
		case isWildcard && !names.Containers[target]:
			report.StaleAdoption = append(report.StaleAdoption, key)
		case isWildcard && !wholeNew(names.All, target, inBaseline):
			report.StaleAdoption = append(report.StaleAdoption, key)
		case isWildcard:
			wildcards = append(wildcards, target+".")
		case !current[key]:
			report.StaleAdoption = append(report.StaleAdoption, key)
		case inBaseline[key]:
			report.Redundant = append(report.Redundant, key)
		}
	}

	for _, name := range names.All {
		if _, listed := adoption[name]; listed || inBaseline[name] || hasAnyPrefix(name, wildcards) {
			continue
		}
		report.Unclassified = append(report.Unclassified, name)
	}

	slices.Sort(report.StaleAdoption)
	slices.Sort(report.Redundant)
	slices.Sort(report.Malformed)
	return report
}

// wholeNew reports whether target is not in the baseline, has members, and
// none of them is in the baseline, so a wildcard over it cannot hide
// additions to an older message, including one that had no fields.
func wholeNew(all []string, target string, inBaseline map[string]bool) bool {
	if inBaseline[target] {
		return false
	}
	prefix := target + "."
	members := 0
	for _, name := range all {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if inBaseline[name] {
			return false
		}
		members++
	}
	return members > 0
}

func hasAnyPrefix(name string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// Err returns nil for a clean report, or an error whose text lists every
// problem and how to fix it.
func (r Report) Err() error {
	var b strings.Builder
	section := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		b.WriteString("\n" + title + "\n")
		for _, item := range items {
			b.WriteString("  " + item + "\n")
		}
	}
	section(fmt.Sprintf("%d new finfocus-spec names have no decision. Add each to %s as "+
		`name: "#NNNN" (the core issue that adopts it) or name: "n/a: <reason>":`,
		len(r.Unclassified), AdoptionFile), r.Unclassified)
	section(fmt.Sprintf("%s names the descriptors no longer define. Delete these lines:", BaselineFile),
		r.StaleBaseline)
	section(fmt.Sprintf("%s keys that name no current descriptor, or wildcards that are not over one "+
		"wholly new message or enum (no baseline names). Delete them or list the names one by one:", AdoptionFile),
		r.StaleAdoption)
	section(fmt.Sprintf("%s keys already in %s. Delete them:", AdoptionFile, BaselineFile), r.Redundant)
	section(fmt.Sprintf("%s values that are not \"#NNNN\" or \"n/a: <reason>\":", AdoptionFile), r.Malformed)
	if b.Len() == 0 {
		return nil
	}
	return errors.New("finfocus-spec adoption check failed (files in internal/specadoption/testdata):" + b.String())
}
