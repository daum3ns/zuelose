// Package update checks for and installs Zuelose releases.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// Repository is the GitHub repository that publishes Zuelose releases.
	Repository = "daum3ns/zuelose"

	// ChecksumName is the release asset holding SHA-256 checksums.
	ChecksumName = "SHA256SUMS"

	defaultBaseURL   = "https://api.github.com"
	defaultUserAgent = "zuelose-updater"
	requestTimeout   = 10 * time.Second
	maxResponseBytes = 1 << 20
)

// Errors reported by release lookup and asset selection.
var (
	ErrUnsupportedPlatform = errors.New("unsupported platform")
	ErrAssetNotFound       = errors.New("release asset not found")
)

// Asset is a downloadable release asset.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// Release describes a published stable GitHub release.
type Release struct {
	Tag    string  `json:"tag"`
	Assets []Asset `json:"assets"`
}

// Options configures a Client. Zero values select production defaults.
type Options struct {
	// BaseURL is the GitHub API root, without a trailing slash.
	BaseURL string
	// Repository is the "owner/name" repository to query.
	Repository string
	// HTTPClient is used for requests; a 10 second client is used when nil.
	HTTPClient *http.Client
	// UserAgent is sent with every request. GitHub rejects requests without one.
	UserAgent string
}

// Client looks up the latest published release on GitHub.
type Client struct {
	baseURL    string
	repository string
	http       *http.Client
	userAgent  string
}

// NewClient builds a Client from opts.
func NewClient(opts Options) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	repository := strings.TrimSpace(opts.Repository)
	if repository == "" {
		repository = Repository
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: requestTimeout}
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	return &Client{
		baseURL:    baseURL,
		repository: repository,
		http:       httpClient,
		userAgent:  userAgent,
	}
}

// Latest fetches the newest stable release. Drafts, prereleases, and tags that
// are not stable versions are rejected.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	endpoint := c.baseURL + "/repos/" + c.repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, fmt.Errorf("build latest release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("fetch latest release: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Release{}, fmt.Errorf("read latest release: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Release{}, responseError(resp.StatusCode, body)
	}
	return parseRelease(body)
}

// AssetFor returns the archive for goos/goarch.
func (r Release) AssetFor(goos, goarch string) (Asset, error) {
	if !Supported(goos, goarch) {
		return Asset{}, fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}
	name := ArchiveName(r.Tag, goos, goarch)
	for _, asset := range r.Assets {
		if asset.Name == name {
			return asset, nil
		}
	}
	return Asset{}, fmt.Errorf("%w: %s", ErrAssetNotFound, name)
}

// ChecksumAsset returns the SHA256SUMS asset.
func (r Release) ChecksumAsset() (Asset, error) {
	for _, asset := range r.Assets {
		if asset.Name == ChecksumName {
			return asset, nil
		}
	}
	return Asset{}, fmt.Errorf("%w: %s", ErrAssetNotFound, ChecksumName)
}

// ValidateFor reports whether the release has everything needed to install on
// goos/goarch: the platform archive and the checksum file.
func (r Release) ValidateFor(goos, goarch string) error {
	if _, err := r.AssetFor(goos, goarch); err != nil {
		return err
	}
	if _, err := r.ChecksumAsset(); err != nil {
		return err
	}
	return nil
}

// ArchiveName returns the release archive name for a version and platform.
func ArchiveName(version, goos, goarch string) string {
	return fmt.Sprintf("zuelose_%s_%s_%s.tar.gz", strings.TrimPrefix(version, "v"), goos, goarch)
}

// Supported reports whether self-update is implemented for the platform.
func Supported(goos, goarch string) bool {
	switch goos + "/" + goarch {
	case "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64":
		return true
	default:
		return false
	}
}

func parseRelease(body []byte) (Release, error) {
	var payload struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Release{}, fmt.Errorf("decode latest release: %w", err)
	}
	if payload.Draft || payload.Prerelease {
		return Release{}, fmt.Errorf("latest release %q is a draft or prerelease", payload.TagName)
	}
	if !IsReleaseVersion(payload.TagName) {
		return Release{}, fmt.Errorf("latest release tag %q is not a stable version", payload.TagName)
	}
	if len(payload.Assets) == 0 {
		return Release{}, fmt.Errorf("latest release %q has no assets", payload.TagName)
	}

	release := Release{Tag: payload.TagName}
	for _, asset := range payload.Assets {
		if asset.Name == "" {
			return Release{}, fmt.Errorf("latest release %q has an asset without a name", payload.TagName)
		}
		if asset.Size < 0 {
			return Release{}, fmt.Errorf("latest release %q asset %q has a negative size", payload.TagName, asset.Name)
		}
		release.Assets = append(release.Assets, Asset{
			Name: asset.Name,
			URL:  asset.URL,
			Size: asset.Size,
		})
	}
	return release, nil
}

func responseError(status int, body []byte) error {
	switch status {
	case http.StatusNotFound:
		return fmt.Errorf("latest release: repository or release not found (HTTP %d)", status)
	case http.StatusForbidden, http.StatusTooManyRequests:
		return fmt.Errorf("latest release: GitHub API rate limit or access denied (HTTP %d)", status)
	}
	message := strings.TrimSpace(string(body))
	if len(message) > 200 {
		message = message[:200]
	}
	if message != "" {
		return fmt.Errorf("latest release: unexpected HTTP %d: %s", status, message)
	}
	return fmt.Errorf("latest release: unexpected HTTP %d", status)
}
