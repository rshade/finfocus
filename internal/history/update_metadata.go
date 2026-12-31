package history

import (
	"encoding/json"
	"strings"
	"unicode"
)

const (
	envGitCommit   = "git.head"
	envGitBranch   = "git.headName"
	envPullRequest = "ci.pr.number"

	maxUpdateMetadataRunes = 256
)

// GitMetadata is the source-control reference Pulumi records with an update.
type GitMetadata struct {
	Commit      string
	Branch      string
	PullRequest string
}

// GitMetadataFromEnvironment reads the commit, branch, and pull request from an
// update's environment. No other key is read: the environment also carries
// author names and addresses.
func GitMetadataFromEnvironment(environment map[string]any) GitMetadata {
	return GitMetadata{
		Commit:      SanitizeUpdateMetadata(environment[envGitCommit]),
		Branch:      SanitizeUpdateMetadata(environment[envGitBranch]),
		PullRequest: SanitizeUpdateMetadata(environment[envPullRequest]),
	}
}

// SanitizeUpdateMetadata returns value as one short printable line. A Pulumi
// secret, and any value that is not text or a number, becomes empty.
func SanitizeUpdateMetadata(value any) string {
	var text string
	switch typed := value.(type) {
	case string:
		text = typed
	case float64:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		text = string(encoded)
	default:
		return ""
	}
	if strings.Contains(text, secretSignature) {
		return ""
	}
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text))
	if runes := []rune(text); len(runes) > maxUpdateMetadataRunes {
		return string(runes[:maxUpdateMetadataRunes])
	}
	return text
}
