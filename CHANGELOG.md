# Changelog

## [0.2.1] - 2026-12-21

### Changed

- Updated the Charmbracelet UI libraries, `gofeed`, `go-runewidth`, and `golang.org/x/mod`.

### Security

- Updated the Go toolchain to 1.26.12 to address `net/http` vulnerability advisories GO-2026-7049, GO-2026-7051, and GO-2026-7052.

## [0.2.0] - 2026-12-04.

### Added

- Automatic update checks for stable release builds, with an explicit install prompt, checksum verification, atomic executable replacement, and retry after a failed installation.
- `zuelose update` and `zuelose update --check` commands.
- A `check_for_updates` setting and Settings toggle.
- A 24-hour update-check cache.

### Changed

- `make install` now installs to `~/.local/bin` by default, and `make link` can add a `/usr/local/bin` symlink for `PATH`.

### Security

- Release downloads are restricted to HTTPS, size-limited, and verified against the published `SHA256SUMS` before installation.

## [0.1.0] - 2026-11-27

### Added

- Radio station search, favourites, and favourite categories.
- Podcast search, subscriptions, episode browsing, and resume playback.
- Multiple colour themes and keyboard-driven pane navigation.
- `make install`, version reporting, automated CI, vulnerability scanning, and tag-based releases.
- Changelog-driven GitHub Release notes.

### Changed

- Expanded and made the help overlay scrollable.
- Moved playback hints into the now-playing pane and notifications into the header.

### Fixed

- Radio playback now starts correctly after pausing a podcast.

### Security

- Updated the Go toolchain and `golang.org/x/net` to versions addressing current vulnerability advisories.

[Unreleased]: https://github.com/daum3ns/zuelose/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/daum3ns/zuelose/releases/tag/v0.2.1
[0.2.0]: https://github.com/daum3ns/zuelose/releases/tag/v0.2.0
[0.1.0]:      https://github.com/daum3ns/zuelose/releases/tag/v0.1.0
