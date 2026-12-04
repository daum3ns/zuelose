package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCacheFresh(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	ttl := 24 * time.Hour

	tests := []struct {
		name      string
		checkedAt time.Time
		want      bool
	}{
		{name: "just checked", checkedAt: now, want: true},
		{name: "within ttl", checkedAt: now.Add(-23 * time.Hour), want: true},
		{name: "exactly ttl", checkedAt: now.Add(-ttl)},
		{name: "older than ttl", checkedAt: now.Add(-25 * time.Hour)},
		{name: "zero", checkedAt: time.Time{}},
		{name: "future", checkedAt: now.Add(time.Hour)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := Cache{CheckedAt: tt.checkedAt}
			if got := cache.Fresh(now, ttl); got != tt.want {
				t.Fatalf("Fresh() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCacheFreshZeroTTL(t *testing.T) {
	cache := Cache{CheckedAt: time.Now()}
	if cache.Fresh(time.Now(), 0) {
		t.Fatal("expected a zero TTL to be stale")
	}
}

func TestCacheLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "update.json")
	checkedAt := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	want := Cache{
		CheckedAt:        checkedAt,
		Latest:           &release,
		DismissedVersion: "v0.1.5",
	}

	if err := SaveCache(path, want); err != nil {
		t.Fatalf("SaveCache() error: %v", err)
	}
	got, err := LoadCache(path)
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if !got.CheckedAt.Equal(want.CheckedAt) {
		t.Fatalf("CheckedAt = %v, want %v", got.CheckedAt, want.CheckedAt)
	}
	if got.DismissedVersion != want.DismissedVersion {
		t.Fatalf("DismissedVersion = %q, want %q", got.DismissedVersion, want.DismissedVersion)
	}
	if got.Latest == nil || got.Latest.Tag != release.Tag {
		t.Fatalf("Latest = %+v, want tag %q", got.Latest, release.Tag)
	}
	if len(got.Latest.Assets) != len(release.Assets) {
		t.Fatalf("len(Assets) = %d, want %d", len(got.Latest.Assets), len(release.Assets))
	}
	if got.Latest.Assets[0] != release.Assets[0] {
		t.Fatalf("asset = %+v, want %+v", got.Latest.Assets[0], release.Assets[0])
	}
}

func TestCacheMissingFile(t *testing.T) {
	cache, err := LoadCache(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadCache() error: %v", err)
	}
	if !cache.CheckedAt.IsZero() || cache.Latest != nil || cache.DismissedVersion != "" {
		t.Fatalf("cache = %+v, want zero value", cache)
	}
}

func TestCacheEmptyPathIsNoop(t *testing.T) {
	cache, err := LoadCache("")
	if err != nil || cache.Latest != nil {
		t.Fatalf("LoadCache(\"\") = %+v, %v", cache, err)
	}
	if err := SaveCache("", Cache{}); err != nil {
		t.Fatalf("SaveCache(\"\") error: %v", err)
	}
}

func TestCacheCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write cache: %v", err)
	}
	if _, err := LoadCache(path); err == nil {
		t.Fatal("expected an error for a corrupt cache")
	}
}

func TestSaveCacheLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "update.json")
	if err := SaveCache(path, Cache{DismissedVersion: "v0.2.0"}); err != nil {
		t.Fatalf("SaveCache() error: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read cache directory: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "update.json" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("unexpected cache directory contents: %v", names)
	}
}

func TestDefaultCachePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	want := filepath.Join(dir, "zuelose", "update.json")
	if got := DefaultCachePath(); got != want {
		t.Fatalf("DefaultCachePath() = %q, want %q", got, want)
	}
}
