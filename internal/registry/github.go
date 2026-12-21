package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/rshade/ax-go"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const (
	osWindows = "windows"
	extExe    = ".exe"
	extZip    = ".zip"
	extTarGz  = ".tar.gz"

	// downloadTimeout is the timeout for large plugin downloads (15MB+).
	downloadTimeout = 5 * time.Minute

	// githubMaxPerPage is the maximum items per page for GitHub API pagination.
	githubMaxPerPage = 100
)

// ErrReleaseHasNoAssets reports a published release whose assets have not been
// uploaded yet, as between a release being created and its CI upload finishing.
var ErrReleaseHasNoAssets = errors.New("release has no assets")

// NoAssetsError is returned for a release that has no assets at all. It
// matches ErrReleaseHasNoAssets with [errors.Is].
// The message starts with "no asset found for <platform>", which the CLI's
// version fallback recognizes.
type NoAssetsError struct {
	Plugin   string
	Version  string
	Platform string
}

func (e *NoAssetsError) Error() string {
	return fmt.Sprintf(
		"no asset found for %s: release %s of %s has no assets yet (the upload may still be in progress); "+
			"retry shortly or pin an earlier version",
		e.Platform, e.Version, e.Plugin,
	)
}

// Is reports whether target is ErrReleaseHasNoAssets.
func (e *NoAssetsError) Is(target error) bool {
	return target == ErrReleaseHasNoAssets
}

// GitHubRelease represents release metadata from GitHub API.
type GitHubRelease struct {
	TagName    string         `json:"tag_name"`
	Name       string         `json:"name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []ReleaseAsset `json:"assets"`
}

// ReleaseAsset represents a downloadable asset.
type ReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
	ContentType        string `json:"content_type"`
}

// FallbackInfo contains metadata about release selection, including whether
// a fallback occurred during version resolution.
type FallbackInfo struct {
	// Release is the GitHub release that was selected
	Release *GitHubRelease
	// Asset is the platform-compatible asset from the release
	Asset *ReleaseAsset
	// WasFallback is true if the selected version differs from the requested version
	WasFallback bool
	// RequestedVersion is the original version that was requested (empty if @latest)
	RequestedVersion string
	// FallbackReason explains why fallback occurred (e.g., "no compatible assets")
	FallbackReason string
}

// GitHubClient provides GitHub API access for releases.
type GitHubClient struct {
	HTTPClient *http.Client
	BaseURL    string
	token      string
}

// NewGitHubClient creates and returns a GitHubClient configured for the GitHub API.
// It sets BaseURL to "https://api.github.com", constructs an HTTP client using the
// package downloadTimeout for request timeouts, and initializes the client's token
// from the GITHUB_TOKEN environment variable. An empty token makes anonymous
// requests, which are subject to stricter rate limits.
func NewGitHubClient() *GitHubClient {
	token := getGitHubToken()
	return &GitHubClient{
		HTTPClient: ax.NewHTTPClient(ax.WithHTTPTimeout(downloadTimeout)),
		BaseURL:    githubAPIBase(),
		token:      token,
	}
}

// NewAnonymousGitHubClient omits credentials from automatic version requests.
func NewAnonymousGitHubClient() *GitHubClient {
	client := NewGitHubClient()
	client.token = ""
	return client
}

// githubAPIBase is https://api.github.com unless FINFOCUS_GITHUB_API names
// another origin. The dashboard uses that only so tests can serve a stand-in
// catalog. It is not a supported custom-registry setting.
func githubAPIBase() string {
	if base := strings.TrimRight(os.Getenv("FINFOCUS_GITHUB_API"), "/"); base != "" {
		return base
	}
	return "https://api.github.com"
}

// getGitHubToken returns the value of the GITHUB_TOKEN environment variable.
// It returns an empty string if the variable is not set (clients will make anonymous
// requests in that case, which may be subject to stricter rate limits).
func getGitHubToken() string {
	return os.Getenv("GITHUB_TOKEN")
}

// GetLatestRelease returns the latest release for a repository.
func (c *GitHubClient) GetLatestRelease(ctx context.Context, owner, repo string) (*GitHubRelease, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/releases/latest", c.BaseURL, owner, repo)
	return c.fetchRelease(ctx, url)
}

// GetReleaseByTag returns a specific release by tag name.
func (c *GitHubClient) GetReleaseByTag(ctx context.Context, owner, repo, tag string) (*GitHubRelease, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", c.BaseURL, owner, repo, tag)
	return c.fetchRelease(ctx, url)
}

// ListStableReleases fetches all releases and returns only stable (non-draft, non-prerelease)
// releases sorted by creation order (newest first, as returned by GitHub API).
func (c *GitHubClient) ListStableReleases(ctx context.Context, owner, repo string, limit int) ([]GitHubRelease, error) {
	// Fetch paginated releases (up to limit, max githubMaxPerPage per page)
	url := fmt.Sprintf(
		"%s/repos/%s/%s/releases?per_page=%d",
		c.BaseURL, owner, repo, min(limit, githubMaxPerPage),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if c.token != "" {
		req.Header.Set("Authorization", "token "+c.token)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("repository not found")
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, errors.New(
			"GitHub API rate limit exceeded. Set GITHUB_TOKEN for higher limits",
		)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var allReleases []GitHubRelease
	if decodeErr := json.NewDecoder(resp.Body).Decode(&allReleases); decodeErr != nil {
		return nil, fmt.Errorf("failed to decode response: %w", decodeErr)
	}

	// Filter to stable releases only (non-draft, non-prerelease)
	var stableReleases []GitHubRelease
	for _, release := range allReleases {
		if !release.Draft && !release.Prerelease {
			stableReleases = append(stableReleases, release)
			if len(stableReleases) >= limit {
				break
			}
		}
	}

	return stableReleases, nil
}

// prefixedReleaseScan bounds how many recent stable releases are searched for
// a monorepo plugin's tags; core releases are interleaved with plugin releases.
const prefixedReleaseScan = 100

// selectLatestByPrefix returns the release with the highest semver among tags
// carrying prefix. Tags whose remainder is not semver are ignored.
func selectLatestByPrefix(releases []GitHubRelease, prefix string) (*GitHubRelease, error) {
	var best *GitHubRelease
	var bestVer *semver.Version
	for i := range releases {
		tag := releases[i].TagName
		if !strings.HasPrefix(tag, prefix) {
			continue
		}
		v, err := semver.NewVersion(strings.TrimPrefix(CanonicalVersion(tag, prefix), "v"))
		if err != nil {
			continue
		}
		if bestVer == nil || v.GreaterThan(bestVer) {
			best, bestVer = &releases[i], v
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no stable release with tag prefix %q found", prefix)
	}
	return best, nil
}

// selectEarlierWithAssets returns the stable release with the highest semver
// below latest's among tags carrying prefix that have at least one asset. It
// returns nil when there is none or latest's tag is not semver.
func selectEarlierWithAssets(releases []GitHubRelease, prefix string, latest *GitHubRelease) *GitHubRelease {
	ceiling, err := semver.NewVersion(strings.TrimPrefix(CanonicalVersion(latest.TagName, prefix), "v"))
	if err != nil {
		return nil
	}
	var candidates []GitHubRelease
	for _, release := range releases {
		if len(release.Assets) == 0 || !strings.HasPrefix(release.TagName, prefix) {
			continue
		}
		v, verErr := semver.NewVersion(strings.TrimPrefix(CanonicalVersion(release.TagName, prefix), "v"))
		if verErr != nil || !v.LessThan(ceiling) {
			continue
		}
		candidates = append(candidates, release)
	}
	if len(candidates) == 0 {
		return nil
	}
	best, err := selectLatestByPrefix(candidates, prefix)
	if err != nil {
		return nil
	}
	return best
}

// GetLatestReleaseWithPrefix finds the newest (by semver) stable release whose
// tag starts with prefix, for plugins released from a monorepo.
func (c *GitHubClient) GetLatestReleaseWithPrefix(
	ctx context.Context,
	owner, repo, prefix string,
) (*GitHubRelease, error) {
	releases, err := c.ListStableReleases(ctx, owner, repo, prefixedReleaseScan)
	if err != nil {
		return nil, err
	}
	release, err := selectLatestByPrefix(releases, prefix)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", owner, repo, err)
	}
	return release, nil
}

// FindReleaseWithAsset attempts to find a release with a matching platform asset.
// If version is specified, it first tries that exact version. If no asset is found
// for the requested version, or if version is empty, it falls back to searching
// through recent stable releases to find one with a compatible asset.
//
// Parameters:
//   - owner, repo: GitHub repository owner and name
//   - version: specific version to try first (empty string for latest)
//   - projectName: project name used in asset filenames
//   - hints: optional naming hints for asset matching
//
// Returns the release and asset that matched, or an error if none found.
func (c *GitHubClient) FindReleaseWithAsset(
	ctx context.Context,
	owner, repo, version, projectName string,
	hints *AssetNamingHints,
) (*GitHubRelease, *ReleaseAsset, error) {
	info, err := c.FindReleaseWithFallbackInfo(ctx, owner, repo, version, projectName, hints)
	if err != nil {
		return nil, nil, err
	}
	return info.Release, info.Asset, nil
}

// FindReleaseWithFallbackInfo attempts to find a release with a matching platform asset,
// returning detailed information about whether a fallback occurred.
//
// If version is specified, it first tries that exact version. If no asset is found
// for the requested version, or if version is empty, it falls back to searching
// through recent stable releases to find one with a compatible asset.
//
// Parameters:
//   - owner, repo: GitHub repository owner and name
//   - version: specific version to try first (empty string for latest)
//   - projectName: project name used in asset filenames
//   - hints: optional naming hints for asset matching
//
// Returns FallbackInfo containing:
//   - Release and Asset that matched
//   - WasFallback: true if the returned version differs from the requested version
//   - RequestedVersion: the original version that was requested
//   - FallbackReason: explanation if fallback occurred
//
//nolint:gocognit // Complexity is necessary to handle version lookup, fallback search, and asset matching scenarios
func (c *GitHubClient) FindReleaseWithFallbackInfo(
	ctx context.Context,
	owner, repo, version, projectName string,
	hints *AssetNamingHints,
) (*FallbackInfo, error) {
	const maxFallbackReleases = 10

	prefix := tagPrefixOf(hints)
	scan := maxFallbackReleases
	if prefix != "" {
		scan = prefixedReleaseScan
	}

	info := &FallbackInfo{
		RequestedVersion: version,
	}

	// If specific version requested, try it first
	if version != "" {
		release, err := c.GetReleaseByTag(ctx, owner, repo, ReleaseTag(version, prefix))
		if err == nil {
			asset, assetErr := FindPlatformAssetWithHints(release, projectName, hints)
			if assetErr == nil {
				// Found exact match - no fallback needed
				info.Release = release
				info.Asset = asset
				info.WasFallback = false
				return info, nil
			}
			// Asset not found for requested version, will try fallback
			info.FallbackReason = "no compatible assets"
		} else {
			// Release not found
			info.FallbackReason = "release not found"
		}
	}

	// Try stable releases as fallback
	stableReleases, err := c.ListStableReleases(ctx, owner, repo, scan)
	if err != nil {
		if version != "" {
			return nil, fmt.Errorf(
				"version %s not available and failed to list fallback releases: %w",
				version, err,
			)
		}
		return nil, fmt.Errorf("failed to list releases: %w", err)
	}

	if len(stableReleases) == 0 {
		return nil, errors.New("no stable releases found")
	}

	// Try each stable release until we find one with a matching asset
	var lastAssetErr error
	for i := range stableReleases {
		if prefix != "" && !strings.HasPrefix(stableReleases[i].TagName, prefix) {
			continue
		}
		release := &stableReleases[i]
		asset, assetErr := FindPlatformAssetWithHints(release, projectName, hints)
		if assetErr == nil {
			info.Release = release
			info.Asset = asset
			// It's a fallback if we had a specific version requested and got a different one
			info.WasFallback = version != "" &&
				CanonicalVersion(release.TagName, prefix) != CanonicalVersion(ReleaseTag(version, prefix), prefix)
			if !info.WasFallback && version == "" {
				// When no version specified, check if this was the "latest" release
				// If we're iterating through stable releases, first one is latest
				info.WasFallback = i > 0
				if info.WasFallback {
					info.FallbackReason = "latest version lacks compatible assets"
				}
			}
			return info, nil
		}
		lastAssetErr = assetErr
	}

	if version != "" {
		return nil, fmt.Errorf(
			"no compatible asset found for version %s or any of %d fallback releases: %w",
			version, len(stableReleases), lastAssetErr,
		)
	}
	return nil, fmt.Errorf(
		"no compatible asset found in %d stable releases: %w",
		len(stableReleases), lastAssetErr,
	)
}

// retryBackoff waits for an exponential backoff duration while respecting
// context cancellation. It is a no-op for the first attempt (attempt == 0).
// Returns a non-nil error if the context is cancelled during the wait.
func retryBackoff(ctx context.Context, attempt int) error {
	if attempt <= 0 {
		return nil
	}
	backoffDivisor := 2
	d := time.Duration(1<<attempt) * time.Second / time.Duration(backoffDivisor)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("request cancelled during backoff: %w", ctx.Err())
	}
}

// maxFetchReleaseAttempts is the number of retry attempts fetchRelease makes
// before giving up.
const maxFetchReleaseAttempts = 3

// fetchRelease fetches release data with retry logic.
func (c *GitHubClient) fetchRelease(ctx context.Context, url string) (*GitHubRelease, error) {
	var lastErr error
	for attempt := range maxFetchReleaseAttempts {
		if err := retryBackoff(ctx, attempt); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to create request: %w", err)
		}

		req.Header.Set("Accept", "application/vnd.github.v3+json")
		if c.token != "" {
			req.Header.Set("Authorization", "token "+c.token)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("request failed: %w", err)
			continue
		}

		if resp.StatusCode == http.StatusNotFound {
			_ = resp.Body.Close()
			return nil, errors.New("release not found")
		}
		if resp.StatusCode == http.StatusForbidden {
			_ = resp.Body.Close()
			return nil, errors.New(
				"GitHub API rate limit exceeded. Set GITHUB_TOKEN for higher limits",
			)
		}
		if resp.StatusCode >= http.StatusInternalServerError {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("server error: %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
		}

		var release GitHubRelease
		if decodeErr := json.NewDecoder(resp.Body).Decode(&release); decodeErr != nil {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("failed to decode response: %w", decodeErr)
		}
		_ = resp.Body.Close()
		return &release, nil
	}
	return nil, fmt.Errorf("failed after %d attempts: %w", maxFetchReleaseAttempts, lastErr)
}

// FindPlatformAsset locates the release asset matching the current OS and architecture for the given project.
// It tries multiple naming conventions to handle different GoReleaser configurations:
//   - Standard: {project}_{version}_{os}_{arch}.{ext}
//   - Capitalized OS: {project}_{version}_{Os}_{arch}.{ext}
//   - x86_64 arch: {project}_{version}_{os}_x86_64.{ext}
//   - Region-specific: {project}_{version}_{Os}_{arch}_{region}.{ext}
//
// release is the GitHubRelease to search; projectName is the project name used in asset filenames.
// It returns the matching ReleaseAsset or an error that includes the available asset names when no match is found.
func FindPlatformAsset(release *GitHubRelease, projectName string) (*ReleaseAsset, error) {
	return FindPlatformAssetWithHints(release, projectName, nil)
}

// AssetNamingHints provides hints for matching assets with non-standard naming conventions.
type AssetNamingHints struct {
	// AssetPrefix is the project name prefix used in asset filenames
	// (e.g., "finfocus-plugin-aws-public" instead of just "aws-public")
	AssetPrefix string
	// Region specifies a region suffix to match (e.g., "us-east-1")
	Region string
	// VersionPrefix if false, version in asset name has no "v" prefix
	VersionPrefix bool
	// TagPrefix is stripped from release tags to obtain the canonical version.
	TagPrefix string
}

// FindPlatformAssetWithHints locates the release asset with custom naming hints.
func FindPlatformAssetWithHints(
	release *GitHubRelease,
	projectName string,
	hints *AssetNamingHints,
) (*ReleaseAsset, error) {
	goos := runtime.GOOS
	goarch := runtime.GOARCH

	// Determine expected extension
	ext := extTarGz
	if goos == osWindows {
		ext = extZip
	}

	version := CanonicalVersion(release.TagName, tagPrefixOf(hints))

	// Build list of patterns to try (in order of preference)
	patterns := buildAssetPatterns(projectName, version, goos, goarch, ext, hints)

	// Try each pattern
	for _, pattern := range patterns {
		for i := range release.Assets {
			if matchesAssetPattern(release.Assets[i].Name, pattern) {
				return &release.Assets[i], nil
			}
		}
	}

	if len(release.Assets) == 0 {
		return nil, &NoAssetsError{Plugin: projectName, Version: version, Platform: goos + "/" + goarch}
	}

	// List available assets for error message
	var available []string
	for _, asset := range release.Assets {
		available = append(available, asset.Name)
	}

	return nil, fmt.Errorf("no asset found for %s/%s. Available: %v", goos, goarch, available)
}

// buildAssetPatterns generates a list of asset name patterns to try.
//
//nolint:gocognit // Complexity is necessary to handle all naming convention variations
func buildAssetPatterns(
	projectName, version, goos, goarch, ext string,
	hints *AssetNamingHints,
) []string {
	// Project name variations (use asset prefix if provided)
	projectNames := []string{projectName}
	if hints != nil && hints.AssetPrefix != "" && hints.AssetPrefix != projectName {
		// Try asset prefix first (more specific)
		projectNames = []string{hints.AssetPrefix, projectName}
	}

	// OS name variations
	titleCaser := cases.Title(language.Und)
	osNames := []string{
		goos,                                 // linux, darwin, windows
		titleCaser.String(goos),              // Linux, Darwin, Windows
		strings.ToUpper(goos[:1]) + goos[1:], // Linux, Darwin, Windows (manual title case)
	}
	if goos == "darwin" {
		osNames = append(osNames, "Darwin", "macos", "macOS", "MacOS")
	}

	// Architecture variations
	archNames := []string{goarch} // amd64, arm64
	if goarch == "amd64" {
		archNames = append(archNames, "x86_64", "X86_64", "AMD64")
	}
	if goarch == "arm64" {
		archNames = append(archNames, "ARM64", "aarch64", "AARCH64")
	}

	// Version variations (with and without v prefix)
	versions := []string{version}
	if after, ok := strings.CutPrefix(version, "v"); ok {
		versions = append(versions, after)
	} else {
		versions = append(versions, "v"+version)
	}

	// Region suffixes
	regions := []string{""}
	if hints != nil && hints.Region != "" {
		regions = []string{"_" + hints.Region, ""} // Try with region first
	}

	// Generate all combinations
	var patterns []string
	for _, pName := range projectNames {
		for _, ver := range versions {
			for _, osName := range osNames {
				for _, arch := range archNames {
					for _, region := range regions {
						pattern := fmt.Sprintf(
							"%s_%s_%s_%s%s%s",
							pName,
							ver,
							osName,
							arch,
							region,
							ext,
						)
						patterns = append(patterns, pattern)
					}
				}
			}
		}
	}

	return patterns
}

// matchesAssetPattern checks if an asset name matches a pattern.
// Currently uses exact match but could be extended for glob/regex support.
func matchesAssetPattern(assetName, pattern string) bool {
	return assetName == pattern
}

// DownloadAsset downloads a release asset to a local file.
//
//nolint:mnd // magic numbers for buffer size
func (c *GitHubClient) DownloadAsset(
	ctx context.Context,
	url, destPath string,
	progress func(downloaded, total int64),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/octet-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "token "+c.token)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status: %d", resp.StatusCode)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer out.Close()

	total := resp.ContentLength
	var downloaded int64

	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			_, writeErr := out.Write(buf[:n])
			if writeErr != nil {
				return fmt.Errorf("failed to write: %w", writeErr)
			}
			downloaded += int64(n)
			if progress != nil {
				progress(downloaded, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("read error: %w", readErr)
		}
	}

	return nil
}
