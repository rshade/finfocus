package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// sniffMaxBytes bounds how much of a candidate template file detection reads.
	sniffMaxBytes = 64 << 10

	formatCFN       = "cfn"
	formatHelm      = "helm"
	formatKustomize = "kustomize"
	formatBicep     = "bicep"
)

// classifyParseFile identifies project markers without opening the file.
// A CFN candidate needs a content check after higher priority markers.
func classifyParseFile(name string) string {
	switch name {
	case "Chart.yaml":
		return formatHelm
	case "kustomization.yaml", "kustomization.yml", "Kustomization":
		return formatKustomize
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".bicep":
		return formatBicep
	case ".yaml", ".yml", ".json", ".template":
		return formatCFN
	}
	return ""
}

// detectParseSource keeps a unique file for content-only plugins. With multiple
// candidates only the directory is safe to use as the project input.
func detectParseSource(dir string) (ProjectSource, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ProjectSource{}, fmt.Errorf("reading directory %q: %w", dir, err)
	}
	source := ProjectSource{Kind: ProjectKindParse, Dir: dir}
	candidates := map[string][]string{}
	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() {
			continue
		}
		format := classifyParseFile(entry.Name())
		switch format {
		case formatHelm, formatKustomize:
			source.Format = format
			return source, nil
		case formatBicep, formatCFN:
			candidates[format] = append(candidates[format], filepath.Join(dir, entry.Name()))
		}
	}
	for _, format := range []string{formatBicep, formatCFN} {
		for _, path := range candidates[format] {
			if format == formatCFN && !looksLikeCFNFile(path) {
				continue
			}
			if source.File != "" {
				source.File = ""
				return source, nil
			}
			source.Format, source.File = format, path
		}
		if source.Format != "" {
			return source, nil
		}
	}
	return ProjectSource{}, nil
}

func detectFormatForPath(path string) (string, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err
	}
	if info.IsDir() {
		source, detectErr := detectParseSource(path)
		return source.Format, source.Format != "", detectErr
	}
	format := classifyParseFile(filepath.Base(path))
	if format == formatCFN && !looksLikeCFNFile(path) {
		return "", false, nil
	}
	return format, format != "", nil
}

func looksLikeCFNFile(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()

	buf, err := io.ReadAll(io.LimitReader(file, sniffMaxBytes))
	if err != nil {
		return false
	}
	head := string(buf)
	return strings.Contains(head, "AWSTemplateFormatVersion") ||
		strings.Contains(head, "AWS::Serverless-2016-10-31")
}
