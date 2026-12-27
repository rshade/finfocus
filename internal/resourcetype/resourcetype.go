// Package resourcetype provides helpers for parsing resource type strings
// (Pulumi tokens and Terraform types). It is a leaf package with no internal
// dependencies so both engine and router can consume it without import cycles.
package resourcetype

import (
	"strings"
	"unicode"
)

// ProviderUnknown is the sentinel value for resources with indeterminate providers.
const ProviderUnknown = "unknown"

// minPulumiTypeColons is the number of colons in package:module:Type.
const minPulumiTypeColons = 2

// IsFullTypeToken reports whether resourceType is specific enough to price.
// A Pulumi token has at least two colons (package:module:Type). A Terraform
// type has an underscore and no colon. A short name such as "ec2:Instance"
// is neither.
func IsFullTypeToken(resourceType string) bool {
	resourceType = strings.TrimSpace(resourceType)
	if resourceType == "" {
		return false
	}
	if strings.Count(resourceType, ":") >= minPulumiTypeColons {
		return true
	}
	return !strings.Contains(resourceType, ":") && strings.Contains(resourceType, "_")
}

// NormalizeProvider trims and lowercases name and maps a package or provider
// name to the cloud that bills it. This switch is the only alias table: keep it
// small and explicit, because unknown names pass through unchanged rather than
// being guessed.
//
//   - "aws-native" → "aws"
//   - "azure-native", "azurerm" → "azure"
//   - "google-native", "google" → "gcp"
//
// Names with no alias, including "pulumi", "*", and the empty string, pass
// through trimmed and lowercased.
func NormalizeProvider(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	switch key {
	case "aws-native":
		return "aws"
	case "azure-native", "azurerm":
		return "azure"
	case "google-native", "google":
		return "gcp"
	default:
		return key
	}
}

// ExtractProvider returns the cloud that bills a resource type:
// NormalizeProvider applied to ExtractPackage. It is the value for
// ResourceDescriptor.Provider and for provider routing.
//
// Examples:
//   - "aws:ec2/instance:Instance" → "aws"
//   - "aws-native:ec2:Instance" → "aws"
//   - "azure-native:compute:VirtualMachine" → "azure"
//   - "azurerm_linux_virtual_machine" → "azure"
//   - "google_compute_instance" → "gcp"
//   - "kubernetes:core/v1:Pod" → "kubernetes"
//   - "pulumi:providers:aws" → "pulumi"
//   - "" → "unknown"
func ExtractProvider(resourceType string) string {
	return NormalizeProvider(ExtractPackage(resourceType))
}

// ExtractPackage returns the raw prefix of a resource type string: the Pulumi
// package ("aws-native", "azure") or the Terraform provider ("azurerm",
// "google"). Use it where the package itself matters, such as display; use
// ExtractProvider for routing and aggregation.
//
// Pulumi types follow the format "package:service/module:Type". Types without a
// colon are treated as Terraform-style and split on the first underscore
// ("aws_instance" → "aws"); types with neither a colon nor an underscore are
// returned as-is.
//
// Examples:
//   - "aws:ec2/instance:Instance" → "aws"
//   - "aws-native:ec2:Instance" → "aws-native"
//   - "pulumi:providers:aws" → "pulumi"
//   - "aws_instance" → "aws" (Terraform-style type, no colon)
//   - "azurerm_linux_virtual_machine" → "azurerm"
//   - "" → "unknown"
//
// If resourceType is empty or has an empty first colon-separated segment, it
// returns ProviderUnknown.
func ExtractPackage(resourceType string) string {
	if resourceType == "" {
		return ProviderUnknown
	}
	if idx := strings.Index(resourceType, ":"); idx >= 0 {
		if idx > 0 {
			return resourceType[:idx]
		}
		return ProviderUnknown
	}
	// Terraform-style types carry no colon: "aws_instance" -> "aws".
	if idx := strings.Index(resourceType, "_"); idx > 0 {
		return resourceType[:idx]
	}
	return resourceType
}

// ShortTypeToken returns token without a type name that its module path already
// spells, such as "aws:ec2/instance:Instance" → "aws:ec2/instance". ok is false
// for a token whose module does not name one type ("aws-native:ec2:Instance",
// "kubernetes:apps/v1:Deployment"), because shortening it would name a whole
// module.
func ShortTypeToken(token string) (string, bool) {
	parts := strings.Split(token, ":")
	if len(parts) != pulumiTokenParts {
		return "", false
	}
	pkg, module, name := parts[0], parts[1], parts[2]
	_, leaf, found := strings.Cut(module, "/")
	if pkg == "" || !found || name == "" || leaf != lowerFirst(name) {
		return "", false
	}
	return pkg + ":" + module, true
}

// BridgedTerraformType returns the Terraform resource type behind a token that
// Pulumi's Terraform bridge generated, such as "aws:index/ebsVolume:EbsVolume"
// → "aws_ebs_volume". The bridge puts every resource in the "index" module and
// camel-cases the Terraform name, so the rule needs no knowledge of the cloud.
// ok is false for native tokens ("aws:ebs/volume:Volume"), for the provider
// ("aws:index:Provider"), and for anything whose module is not the lower-camel
// form of its type name, so a derived name is never a guess.
func BridgedTerraformType(token string) (string, bool) {
	parts := strings.Split(token, ":")
	if len(parts) != pulumiTokenParts {
		return "", false
	}
	pkg, module, name := parts[0], parts[1], parts[2]
	camel, found := strings.CutPrefix(module, "index/")
	if pkg == "" || !found || name == "" || camel != lowerFirst(name) {
		return "", false
	}
	return pkg + "_" + camelToSnake(name), true
}

// pulumiTokenParts is the number of colon-separated parts in package:module:Type.
const pulumiTokenParts = 3

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func camelToSnake(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
