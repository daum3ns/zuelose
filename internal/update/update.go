package update

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
)

// CheckInterval is how long a successful update check stays valid.
const CheckInterval = 24 * time.Hour

// Errors reported by Check.
var (
	// ErrNotUpdatable means the running build is not a stable release.
	ErrNotUpdatable = errors.New("current build is not updatable")
	// ErrNoUpdate means no newer release is available.
	ErrNoUpdate = errors.New("no update available")
)

// Checker looks up releases and caches the result. Zero values select
// production defaults.
type Checker struct {
	// Client queries GitHub. A default client is used when nil.
	Client *Client
	// CachePath stores the last check. Empty selects DefaultCachePath; if no
	// path can be determined caching is disabled.
	CachePath string
	// GOOS and GOARCH select the release asset. Empty values use the running
	// platform.
	GOOS   string
	GOARCH string
	// Now supplies the current time; time.Now is used when nil.
	Now func() time.Time
	// TTL overrides CheckInterval when positive.
	TTL time.Duration
}

// Check returns a newer release for current. A fresh cache avoids a network
// request unless bypassCache is set. ErrNoUpdate is returned when the cached or
// fetched release is not newer, or when it cannot be installed on this
// platform.
func (c *Checker) Check(ctx context.Context, current string, bypassCache bool) (Release, error) {
	if !IsReleaseVersion(current) {
		return Release{}, fmt.Errorf("%w: %q", ErrNotUpdatable, current)
	}
	goos, goarch := c.platform()
	if !Supported(goos, goarch) {
		return Release{}, fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, goos, goarch)
	}

	now := c.now()
	cachePath := c.cachePath()
	cache, _ := LoadCache(cachePath)
	dismissed := cache.DismissedVersion
	if bypassCache {
		// Manual checks report a release even if the user postponed it.
		dismissed = ""
	}

	if !bypassCache && cache.Fresh(now, c.ttl()) {
		if cache.Latest == nil {
			return Release{}, ErrNoUpdate
		}
		return c.selectRelease(*cache.Latest, current, dismissed, goos, goarch)
	}

	release, err := c.client().Latest(ctx)
	if err != nil {
		return Release{}, err
	}

	// A release missing the archive or checksums is treated as no update and
	// is not cached, so a fixed release is picked up on the next check.
	if err := release.ValidateFor(goos, goarch); err != nil {
		return Release{}, ErrNoUpdate
	}

	cache.CheckedAt = now
	cache.Latest = &release
	_ = SaveCache(cachePath, cache)

	return c.selectRelease(release, current, dismissed, goos, goarch)
}

func (c *Checker) selectRelease(release Release, current, dismissed, goos, goarch string) (Release, error) {
	if err := release.ValidateFor(goos, goarch); err != nil {
		return Release{}, ErrNoUpdate
	}
	comparison, err := CompareVersions(current, release.Tag)
	if err != nil {
		return Release{}, err
	}
	if comparison >= 0 {
		return Release{}, ErrNoUpdate
	}
	if dismissed == release.Tag {
		return Release{}, ErrNoUpdate
	}
	return release, nil
}

// Dismiss records version so it does not prompt again. It returns an error
// only when the cache cannot be written.
func (c *Checker) Dismiss(version string) error {
	if version == "" {
		return nil
	}
	cachePath := c.cachePath()
	cache, _ := LoadCache(cachePath)
	cache.DismissedVersion = version
	return SaveCache(cachePath, cache)
}

func (c *Checker) client() *Client {
	if c.Client != nil {
		return c.Client
	}
	return NewClient(Options{})
}

func (c *Checker) cachePath() string {
	if c.CachePath != "" {
		return c.CachePath
	}
	return DefaultCachePath()
}

func (c *Checker) platform() (string, string) {
	goos, goarch := c.GOOS, c.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Checker) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return CheckInterval
}
