package update

import (
	"errors"
	"testing"
)

func TestIsReleaseVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{name: "release", version: "v1.2.3", want: true},
		{name: "zero", version: "v0.0.0", want: true},
		{name: "multi digit", version: "v10.20.30", want: true},
		{name: "missing v", version: "1.2.3"},
		{name: "missing patch", version: "v1.2"},
		{name: "prerelease", version: "v1.2.3-rc.1"},
		{name: "build metadata", version: "v1.2.3+build"},
		{name: "git describe", version: "v0.1.0-3-g5f020d3"},
		{name: "dirty", version: "v0.1.0-dirty"},
		{name: "development", version: "dev"},
		{name: "empty", version: ""},
		{name: "leading zero", version: "v01.2.3"},
		{name: "whitespace", version: " v1.2.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsReleaseVersion(tt.version); got != tt.want {
				t.Fatalf("IsReleaseVersion(%q) = %v, want %v", tt.version, got, tt.want)
			}
		})
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
		want    int
	}{
		{name: "newer available", current: "v1.2.3", latest: "v1.3.0", want: -1},
		{name: "patch newer", current: "v1.2.3", latest: "v1.2.4", want: -1},
		{name: "current newer", current: "v2.0.0", latest: "v1.9.9", want: 1},
		{name: "equal", current: "v1.2.3", latest: "v1.2.3", want: 0},
		{name: "optional v prefix", current: "1.2.3", latest: "v1.2.4", want: -1},
		{name: "build metadata ignored", current: "v1.2.3+build.5", latest: "v1.2.3", want: 0},
		{name: "prerelease is older", current: "v1.2.3-rc.1", latest: "v1.2.3", want: -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CompareVersions(tt.current, tt.latest)
			if err != nil {
				t.Fatalf("CompareVersions(%q, %q) error: %v", tt.current, tt.latest, err)
			}
			if got != tt.want {
				t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tt.current, tt.latest, got, tt.want)
			}
		})
	}
}

func TestCompareVersionsRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
	}{
		{name: "development build", current: "dev", latest: "v1.2.3"},
		{name: "invalid latest", current: "v1.2.3", latest: "latest"},
		{name: "empty current", current: "", latest: "v1.2.3"},
		{name: "empty latest", current: "v1.2.3", latest: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := CompareVersions(tt.current, tt.latest); !errors.Is(err, ErrInvalidVersion) {
				t.Fatalf("CompareVersions(%q, %q) error = %v, want ErrInvalidVersion", tt.current, tt.latest, err)
			}
		})
	}
}
