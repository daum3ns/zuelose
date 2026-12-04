package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type releaseFixture struct {
	release Release
	archive []byte
	server  *httptest.Server
}

// newReleaseFixture serves a release archive and its checksums. When checksums
// is empty a valid file is generated.
func newReleaseFixture(t *testing.T, binary, checksums string) releaseFixture {
	t.Helper()

	archive := makeArchive(t, archiveEntry{name: "zuelose", body: binary})
	if checksums == "" {
		checksums = sha256Hex(archive) + "  zuelose_0.2.0_linux_amd64.tar.gz\n"
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA256SUMS":
			_, _ = w.Write([]byte(checksums))
		case "/archive.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	release := Release{
		Tag: "v0.2.0",
		Assets: []Asset{
			{Name: "zuelose_0.2.0_linux_amd64.tar.gz", URL: server.URL + "/archive.tar.gz", Size: int64(len(archive))},
			{Name: ChecksumName, URL: server.URL + "/SHA256SUMS", Size: int64(len(checksums))},
		},
	}
	return releaseFixture{release: release, archive: archive, server: server}
}

func writeTarget(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "zuelose")
	if err := os.WriteFile(target, []byte(content), mode); err != nil {
		t.Fatalf("write target: %v", err)
	}
	return target
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func assertOnlyTarget(t *testing.T, target string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("read target directory: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(target) {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("leftover files in target directory: %v", names)
	}
}

func TestInstallReplacesExecutable(t *testing.T) {
	fixture := newReleaseFixture(t, "new binary", "")
	target := writeTarget(t, "old binary", 0o750)

	var stages []Stage
	sawBytes := false
	installer := &Installer{
		HTTPClient: fixture.server.Client(),
		Target:     target,
		Progress: func(progress Progress) {
			stages = append(stages, progress.Stage)
			if progress.Stage == StageDownloading && progress.Downloaded > 0 {
				sawBytes = true
			}
		},
	}

	version, err := installer.Install(context.Background(), fixture.release, "linux", "amd64")
	if err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	if version != "v0.2.0" {
		t.Fatalf("Install() version = %q, want %q", version, "v0.2.0")
	}
	if got := readFile(t, target); got != "new binary" {
		t.Fatalf("installed content = %q", got)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("installed mode = %o, want 750", info.Mode().Perm())
	}
	assertOnlyTarget(t, target)

	for _, want := range []Stage{StageDownloading, StageVerifying, StageInstalling} {
		if !containsStage(stages, want) {
			t.Fatalf("stages = %v, missing %q", stages, want)
		}
	}
	if !sawBytes {
		t.Fatal("no download progress with bytes was reported")
	}
}

func TestInstallReplacesSymlinkTarget(t *testing.T) {
	fixture := newReleaseFixture(t, "new binary", "")

	targetDir := t.TempDir()
	realTarget := filepath.Join(targetDir, "zuelose-real")
	if err := os.WriteFile(realTarget, []byte("old binary"), 0o750); err != nil {
		t.Fatalf("write target: %v", err)
	}

	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "zuelose")
	if err := os.Symlink(realTarget, link); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	installer := &Installer{HTTPClient: fixture.server.Client(), Target: link}
	version, err := installer.Install(context.Background(), fixture.release, "linux", "amd64")
	if err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	if version != "v0.2.0" {
		t.Fatalf("Install() version = %q, want %q", version, "v0.2.0")
	}

	if got := readFile(t, realTarget); got != "new binary" {
		t.Fatalf("symlink target content = %q, want %q", got, "new binary")
	}
	info, err := os.Stat(realTarget)
	if err != nil {
		t.Fatalf("stat symlink target: %v", err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("symlink target mode = %o, want 750", info.Mode().Perm())
	}

	linkInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("stat symlink: %v", err)
	}
	if linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("install replaced the symlink itself")
	}
	resolved, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("read symlink: %v", err)
	}
	if resolved != realTarget {
		t.Fatalf("symlink target = %q, want %q", resolved, realTarget)
	}

	assertOnlyTarget(t, realTarget)
	entries, err := os.ReadDir(linkDir)
	if err != nil {
		t.Fatalf("read symlink directory: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(link) {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("unexpected symlink directory contents: %v", names)
	}
}

func TestInstallChecksumMismatchLeavesTargetUntouched(t *testing.T) {
	badChecksums := strings.Repeat("c", 64) + "  zuelose_0.2.0_linux_amd64.tar.gz\n"
	fixture := newReleaseFixture(t, "new binary", badChecksums)
	target := writeTarget(t, "old binary", 0o755)

	installer := &Installer{HTTPClient: fixture.server.Client(), Target: target}
	if _, err := installer.Install(context.Background(), fixture.release, "linux", "amd64"); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("Install() error = %v, want ErrChecksumMismatch", err)
	}
	if got := readFile(t, target); got != "old binary" {
		t.Fatalf("target changed after failed update: %q", got)
	}
	assertOnlyTarget(t, target)
}

func TestInstallMissingChecksumEntry(t *testing.T) {
	checksums := sha256Hex([]byte("unrelated")) + "  other.tar.gz\n"
	fixture := newReleaseFixture(t, "new binary", checksums)
	target := writeTarget(t, "old binary", 0o755)

	installer := &Installer{HTTPClient: fixture.server.Client(), Target: target}
	if _, err := installer.Install(context.Background(), fixture.release, "linux", "amd64"); !errors.Is(err, ErrChecksumNotFound) {
		t.Fatalf("Install() error = %v, want ErrChecksumNotFound", err)
	}
	if got := readFile(t, target); got != "old binary" {
		t.Fatalf("target changed after failed update: %q", got)
	}
}

func TestInstallHTTPFailuresLeaveTargetUntouched(t *testing.T) {
	tests := []struct {
		name        string
		checksums   int
		archive     int
		wantMessage string
	}{
		{name: "checksums unavailable", checksums: http.StatusInternalServerError, archive: http.StatusOK, wantMessage: "500"},
		{name: "archive unavailable", checksums: http.StatusOK, archive: http.StatusNotFound, wantMessage: "404"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				status := tt.checksums
				if r.URL.Path == "/archive.tar.gz" {
					status = tt.archive
				}
				w.WriteHeader(status)
				if status == http.StatusOK && r.URL.Path == "/SHA256SUMS" {
					_, _ = w.Write([]byte(strings.Repeat("a", 64) + "  zuelose_0.2.0_linux_amd64.tar.gz\n"))
				}
			}))
			t.Cleanup(server.Close)

			release := Release{Tag: "v0.2.0", Assets: []Asset{
				{Name: "zuelose_0.2.0_linux_amd64.tar.gz", URL: server.URL + "/archive.tar.gz"},
				{Name: ChecksumName, URL: server.URL + "/SHA256SUMS"},
			}}
			target := writeTarget(t, "old binary", 0o755)

			installer := &Installer{HTTPClient: server.Client(), Target: target}
			_, err := installer.Install(context.Background(), release, "linux", "amd64")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.wantMessage) {
				t.Fatalf("error %q does not mention %s", err, tt.wantMessage)
			}
			if got := readFile(t, target); got != "old binary" {
				t.Fatalf("target changed after failed update: %q", got)
			}
			assertOnlyTarget(t, target)
		})
	}
}

func TestInstallRefusesInsecureURLs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(server.Close)

	release := Release{Tag: "v0.2.0", Assets: []Asset{
		{Name: "zuelose_0.2.0_linux_amd64.tar.gz", URL: server.URL + "/archive.tar.gz"},
		{Name: ChecksumName, URL: server.URL + "/SHA256SUMS"},
	}}
	target := writeTarget(t, "old binary", 0o755)

	installer := &Installer{HTTPClient: server.Client(), Target: target}
	_, err := installer.Install(context.Background(), release, "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("Install() error = %v, want an insecure URL error", err)
	}
	if got := readFile(t, target); got != "old binary" {
		t.Fatalf("target changed after failed update: %q", got)
	}
}

func TestInstallRejectsInvalidVersionAndPlatform(t *testing.T) {
	fixture := newReleaseFixture(t, "new binary", "")
	target := writeTarget(t, "old binary", 0o755)
	installer := &Installer{HTTPClient: fixture.server.Client(), Target: target}

	development := fixture.release
	development.Tag = "dev"
	if _, err := installer.Install(context.Background(), development, "linux", "amd64"); err == nil {
		t.Fatal("expected an error for a development version")
	}

	if _, err := installer.Install(context.Background(), fixture.release, "windows", "amd64"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("Install() error = %v, want ErrUnsupportedPlatform", err)
	}
}

func TestInstallUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	fixture := newReleaseFixture(t, "new binary", "")

	dir := t.TempDir()
	target := filepath.Join(dir, "zuelose")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod directory: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	installer := &Installer{HTTPClient: fixture.server.Client(), Target: target}
	if _, err := installer.Install(context.Background(), fixture.release, "linux", "amd64"); err == nil {
		t.Fatal("expected an error for an unwritable directory")
	}
	if got := readFile(t, target); got != "old binary" {
		t.Fatalf("target changed after failed update: %q", got)
	}
}

func TestDownloadEnforcesLimit(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))
	t.Cleanup(server.Close)

	if _, err := download(context.Background(), server.Client(), server.URL, 4, nil); err == nil {
		t.Fatal("expected an error when the download exceeds the limit")
	}
	if _, err := download(context.Background(), server.Client(), server.URL, 10, nil); err != nil {
		t.Fatalf("download() error at the limit: %v", err)
	}
}

func containsStage(stages []Stage, want Stage) bool {
	for _, stage := range stages {
		if stage == want {
			return true
		}
	}
	return false
}
