package update

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	cacheFileName = "update.json"
	cacheDirName  = "zuelose"
)

// Cache records the result of the most recent update check.
type Cache struct {
	CheckedAt        time.Time `json:"checked_at"`
	Latest           *Release  `json:"latest_release,omitempty"`
	DismissedVersion string    `json:"dismissed_version,omitempty"`
}

// Fresh reports whether the cache is younger than ttl. Timestamps in the
// future are treated as stale so a clock change cannot pin an old result.
func (c Cache) Fresh(now time.Time, ttl time.Duration) bool {
	if c.CheckedAt.IsZero() || ttl <= 0 {
		return false
	}
	age := now.Sub(c.CheckedAt)
	return age >= 0 && age < ttl
}

// DefaultCachePath returns the platform cache path for update state, or an
// empty string when no cache directory can be determined.
func DefaultCachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, cacheDirName, cacheFileName)
}

// LoadCache reads a cache file. A missing file returns an empty cache and no
// error; a corrupt file returns an error that callers may ignore.
func LoadCache(path string) (Cache, error) {
	if path == "" {
		return Cache{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Cache{}, nil
		}
		return Cache{}, fmt.Errorf("read update cache: %w", err)
	}
	var cache Cache
	if err := json.Unmarshal(data, &cache); err != nil {
		return Cache{}, fmt.Errorf("decode update cache: %w", err)
	}
	return cache, nil
}

// SaveCache writes a cache file atomically through a temporary file in the
// same directory.
func SaveCache(path string, cache Cache) (err error) {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create update cache directory: %w", err)
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return fmt.Errorf("encode update cache: %w", err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(dir, ".update-*.json")
	if err != nil {
		return fmt.Errorf("create update cache: %w", err)
	}
	name := temp.Name()
	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(name)
		}
	}()

	if _, err = temp.Write(data); err != nil {
		return fmt.Errorf("write update cache: %w", err)
	}
	if err = temp.Chmod(0o644); err != nil {
		return fmt.Errorf("set update cache permissions: %w", err)
	}
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("sync update cache: %w", err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("close update cache: %w", err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("replace update cache: %w", err)
	}
	return nil
}
