package update

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

var fixedNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

type checkFixture struct {
	client   *Client
	requests *atomic.Int32
}

func newCheckFixture(t *testing.T, handler http.HandlerFunc) checkFixture {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return checkFixture{
		client:   NewClient(Options{BaseURL: server.URL, Repository: "owner/name"}),
		requests: &requests,
	}
}

func releaseHandler(tag string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(releaseBody(tag, false, false, standardAssets(trimV(tag))...)))
	}
}

func trimV(version string) string {
	if len(version) > 0 && version[0] == 'v' {
		return version[1:]
	}
	return version
}

func newChecker(fixture checkFixture, cachePath string) *Checker {
	return &Checker{
		Client:    fixture.client,
		CachePath: cachePath,
		GOOS:      "linux",
		GOARCH:    "amd64",
		Now:       func() time.Time { return fixedNow },
	}
}

func saveTestCache(t *testing.T, path string, cache Cache) {
	t.Helper()
	if err := SaveCache(path, cache); err != nil {
		t.Fatalf("SaveCache() error: %v", err)
	}
}

func TestCheckUsesFreshCache(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network request with a fresh cache")
	})
	path := filepath.Join(t.TempDir(), "update.json")
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{CheckedAt: fixedNow, Latest: &release})

	got, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if got.Tag != "v0.2.0" {
		t.Fatalf("Check() = %q, want v0.2.0", got.Tag)
	}
	if n := fixture.requests.Load(); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}

func TestCheckStaleCacheRefreshes(t *testing.T) {
	fixture := newCheckFixture(t, releaseHandler("v0.3.0"))
	path := filepath.Join(t.TempDir(), "update.json")
	old := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{CheckedAt: fixedNow.Add(-25 * time.Hour), Latest: &old})

	got, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if got.Tag != "v0.3.0" {
		t.Fatalf("Check() = %q, want v0.3.0", got.Tag)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
	cache, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if !cache.CheckedAt.Equal(fixedNow) {
		t.Fatalf("CheckedAt = %v, want %v", cache.CheckedAt, fixedNow)
	}
	if cache.Latest == nil || cache.Latest.Tag != "v0.3.0" {
		t.Fatalf("cached release = %+v, want v0.3.0", cache.Latest)
	}
}

func TestCheckFreshCacheEqualVersion(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network request with a fresh cache")
	})
	path := filepath.Join(t.TempDir(), "update.json")
	release := Release{Tag: "v0.1.0", Assets: standardAssets("0.1.0")}
	saveTestCache(t, path, Cache{CheckedAt: fixedNow, Latest: &release})

	if _, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("Check() error = %v, want ErrNoUpdate", err)
	}
}

func TestCheckDismissedVersion(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network request with a fresh cache")
	})
	path := filepath.Join(t.TempDir(), "update.json")
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{
		CheckedAt:        fixedNow,
		Latest:           &release,
		DismissedVersion: "v0.2.0",
	})

	if _, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("Check() error = %v, want ErrNoUpdate", err)
	}
}

func TestCheckBypassIgnoresDismissedVersion(t *testing.T) {
	fixture := newCheckFixture(t, releaseHandler("v0.2.0"))
	path := filepath.Join(t.TempDir(), "update.json")
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{
		CheckedAt:        fixedNow,
		Latest:           &release,
		DismissedVersion: "v0.2.0",
	})

	got, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", true)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if got.Tag != "v0.2.0" {
		t.Fatalf("Check() = %q, want v0.2.0", got.Tag)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

func TestCheckBypassesCache(t *testing.T) {
	fixture := newCheckFixture(t, releaseHandler("v0.3.0"))
	path := filepath.Join(t.TempDir(), "update.json")
	cached := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{CheckedAt: fixedNow, Latest: &cached})

	got, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", true)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if got.Tag != "v0.3.0" {
		t.Fatalf("Check() = %q, want v0.3.0", got.Tag)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

func TestCheckRejectsDevelopmentBuilds(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network request for a development build")
	})
	path := filepath.Join(t.TempDir(), "update.json")

	for _, current := range []string{"dev", "v0.1.0-3-g5f020d3", ""} {
		if _, err := newChecker(fixture, path).Check(context.Background(), current, false); !errors.Is(err, ErrNotUpdatable) {
			t.Fatalf("Check(%q) error = %v, want ErrNotUpdatable", current, err)
		}
	}
}

func TestCheckIgnoresCorruptCache(t *testing.T) {
	fixture := newCheckFixture(t, releaseHandler("v0.2.0"))
	path := filepath.Join(t.TempDir(), "update.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}

	got, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false)
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if got.Tag != "v0.2.0" {
		t.Fatalf("Check() = %q, want v0.2.0", got.Tag)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
	cache, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() after refresh error: %v", err)
	}
	if cache.Latest == nil || cache.Latest.Tag != "v0.2.0" {
		t.Fatalf("cache was not replaced: %+v", cache)
	}
}

func TestCheckFailedRefreshPreservesCache(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	path := filepath.Join(t.TempDir(), "update.json")
	old := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	checkedAt := fixedNow.Add(-25 * time.Hour)
	saveTestCache(t, path, Cache{CheckedAt: checkedAt, Latest: &old})

	if _, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false); err == nil {
		t.Fatal("expected a network error")
	}
	cache, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if !cache.CheckedAt.Equal(checkedAt) {
		t.Fatalf("CheckedAt = %v, want %v", cache.CheckedAt, checkedAt)
	}
	if cache.Latest == nil || cache.Latest.Tag != "v0.2.0" {
		t.Fatalf("cache changed after a failed refresh: %+v", cache)
	}
}

func TestCheckIncompleteReleaseIsNoUpdate(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		// Archive present, checksum file missing.
		_, _ = w.Write([]byte(releaseBody("v0.2.0", false, false, standardAssets("0.2.0")[:4]...)))
	})
	path := filepath.Join(t.TempDir(), "update.json")

	if _, err := newChecker(fixture, path).Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("Check() error = %v, want ErrNoUpdate", err)
	}
	cache, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if !cache.CheckedAt.IsZero() {
		t.Fatalf("incomplete release was cached: %+v", cache)
	}
}

func TestCheckCachesNoUpdateResult(t *testing.T) {
	fixture := newCheckFixture(t, releaseHandler("v0.1.0"))
	path := filepath.Join(t.TempDir(), "update.json")
	checker := newChecker(fixture, path)

	if _, err := checker.Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("Check() error = %v, want ErrNoUpdate", err)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}

	// A second check within the TTL must not hit the network even though the
	// result was "no update".
	if _, err := checker.Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("second Check() error = %v, want ErrNoUpdate", err)
	}
	if n := fixture.requests.Load(); n != 1 {
		t.Fatalf("requests after cached no-update = %d, want 1", n)
	}
}

func TestCheckUnsupportedPlatform(t *testing.T) {
	fixture := newCheckFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network request for an unsupported platform")
	})
	checker := newChecker(fixture, filepath.Join(t.TempDir(), "update.json"))
	checker.GOOS = "windows"

	if _, err := checker.Check(context.Background(), "v0.1.0", false); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("Check() error = %v, want ErrUnsupportedPlatform", err)
	}
}

func TestCheckDismiss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	saveTestCache(t, path, Cache{CheckedAt: fixedNow, Latest: &release})
	checker := newChecker(checkFixture{}, path)

	if err := checker.Dismiss("v0.2.0"); err != nil {
		t.Fatalf("Dismiss() error: %v", err)
	}
	cache, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if cache.DismissedVersion != "v0.2.0" {
		t.Fatalf("DismissedVersion = %q, want v0.2.0", cache.DismissedVersion)
	}
	if cache.Latest == nil || cache.Latest.Tag != "v0.2.0" {
		t.Fatalf("Dismiss() dropped the cached release: %+v", cache)
	}
}

func TestDismissEmptyVersionIsNoop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	if err := (&Checker{CachePath: path}).Dismiss(""); err != nil {
		t.Fatalf("Dismiss(\"\") error: %v", err)
	}
	if _, err := LoadCache(path); err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
}
