package update

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"
)

// ErrInvalidVersion is returned for strings that are not valid semantic
// versions.
var ErrInvalidVersion = errors.New("invalid version")

// releaseVersionPattern matches the stable release tags produced by the
// release workflow. Development builds use git describe output such as
// v0.1.0-3-g5f020d3, which is a valid SemVer prerelease but must never be
// treated as an installed release.
var releaseVersionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// IsReleaseVersion reports whether v is a stable release version such as
// v1.2.3.
func IsReleaseVersion(v string) bool {
	return releaseVersionPattern.MatchString(v)
}

// CompareVersions returns -1, 0, or 1 when current is older than, equal to,
// or newer than latest. Both arguments may omit the leading v and may carry
// prerelease or build metadata, which semver.Compare handles.
func CompareVersions(current, latest string) (int, error) {
	c, err := canonicalVersion(current)
	if err != nil {
		return 0, fmt.Errorf("current version: %w", err)
	}
	l, err := canonicalVersion(latest)
	if err != nil {
		return 0, fmt.Errorf("latest version: %w", err)
	}
	return semver.Compare(c, l), nil
}

func canonicalVersion(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("%w: empty string", ErrInvalidVersion)
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return "", fmt.Errorf("%w: %q", ErrInvalidVersion, v)
	}
	return v, nil
}
