package update

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const (
	maxChecksumsBytes int64 = 1 << 20
	maxArchiveBytes   int64 = 32 << 20
	maxBinaryBytes    int64 = 64 << 20
	progressInterval  int64 = 256 << 10
	downloadTimeout         = 5 * time.Minute
)

// Stage describes the part of the installation currently running.
type Stage string

// Installation stages reported through Progress.
const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageInstalling  Stage = "installing"
)

// Progress reports installation progress. Total is zero when the download size
// is unknown.
type Progress struct {
	Stage      Stage
	Downloaded int64
	Total      int64
}

// Installer downloads a release and replaces the running executable.
type Installer struct {
	// HTTPClient performs downloads; a five minute client is used when nil.
	HTTPClient *http.Client
	// Target is the executable to replace. Empty selects the running binary.
	Target string
	// Progress receives stage updates; it may be nil.
	Progress func(Progress)
}

// Install downloads, verifies, and installs release, returning the installed
// version tag. The previous executable stays in place on any error.
func (i *Installer) Install(ctx context.Context, release Release, goos, goarch string) (string, error) {
	if !IsReleaseVersion(release.Tag) {
		return "", fmt.Errorf("refusing to install non-release version %q", release.Tag)
	}
	if err := release.ValidateFor(goos, goarch); err != nil {
		return "", err
	}
	archive, err := release.AssetFor(goos, goarch)
	if err != nil {
		return "", err
	}
	checksumAsset, err := release.ChecksumAsset()
	if err != nil {
		return "", err
	}

	client := i.httpClient()
	sumsData, err := download(ctx, client, checksumAsset.URL, maxChecksumsBytes, nil)
	if err != nil {
		return "", fmt.Errorf("download checksums: %w", err)
	}
	sums, err := ParseChecksums(bytes.NewReader(sumsData))
	if err != nil {
		return "", err
	}
	want, err := sums.For(archive.Name)
	if err != nil {
		return "", err
	}

	i.report(Progress{Stage: StageDownloading, Total: archive.Size})
	data, err := download(ctx, client, archive.URL, maxArchiveBytes, func(read, total int64) {
		i.report(Progress{Stage: StageDownloading, Downloaded: read, Total: total})
	})
	if err != nil {
		return "", fmt.Errorf("download %s: %w", archive.Name, err)
	}

	i.report(Progress{Stage: StageVerifying})
	if err := VerifyChecksum(bytes.NewReader(data), want); err != nil {
		return "", err
	}
	binary, err := extractBinary(bytes.NewReader(data), maxBinaryBytes)
	if err != nil {
		return "", err
	}

	i.report(Progress{Stage: StageInstalling})
	target, mode, err := resolveTarget(i.Target)
	if err != nil {
		return "", err
	}
	if err := replaceExecutable(target, binary, mode); err != nil {
		return "", err
	}
	return release.Tag, nil
}

func (i *Installer) httpClient() *http.Client {
	client := &http.Client{Timeout: downloadTimeout}
	if i.HTTPClient != nil {
		clone := *i.HTTPClient
		client = &clone
	}
	// Asset downloads redirect to a CDN; keep every hop on HTTPS.
	client.CheckRedirect = httpsOnlyRedirect
	return client
}

func httpsOnlyRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if request.URL.Scheme != "https" {
		return fmt.Errorf("refusing redirect to insecure URL %q", request.URL.String())
	}
	return nil
}

func (i *Installer) report(progress Progress) {
	if i.Progress != nil {
		i.Progress(progress)
	}
}

// download fetches a URL into memory, enforcing an HTTPS scheme and a size
// limit. progress may be nil.
func download(ctx context.Context, client *http.Client, rawURL string, limit int64, progress func(read, total int64)) ([]byte, error) {
	if err := validateDownloadURL(rawURL); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build download request: %w", err)
	}
	request.Header.Set("User-Agent", defaultUserAgent)

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return nil, fmt.Errorf("download exceeds %d byte limit", limit)
	}

	var body io.Reader = response.Body
	if progress != nil {
		body = &progressReader{
			reader: response.Body,
			total:  response.ContentLength,
			report: progress,
		}
	}

	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read download: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download exceeds %d byte limit", limit)
	}
	return data, nil
}

func validateDownloadURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("refusing insecure download URL %q", rawURL)
	}
	return nil
}

func resolveTarget(target string) (string, os.FileMode, error) {
	if target == "" {
		executable, err := os.Executable()
		if err != nil {
			return "", 0, fmt.Errorf("locate executable: %w", err)
		}
		target = executable
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", 0, fmt.Errorf("resolve executable path: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", 0, fmt.Errorf("stat executable: %w", err)
	}
	mode := info.Mode().Perm()
	if mode&0o111 == 0 {
		mode = 0o755
	}
	return resolved, mode, nil
}

// replaceExecutable writes data to a temporary file beside target, syncs it,
// and renames it over target. The rename is the commit point: a failure at any
// earlier step leaves the existing executable untouched.
func replaceExecutable(target string, data []byte, mode os.FileMode) (err error) {
	dir := filepath.Dir(target)
	temp, err := os.CreateTemp(dir, ".zuelose-update-*")
	if err != nil {
		return fmt.Errorf("create temporary file in %s: %w (is the directory writable?)", dir, err)
	}
	name := temp.Name()
	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(name)
		}
	}()

	if _, err = temp.Write(data); err != nil {
		return fmt.Errorf("write update: %w", err)
	}
	if err = temp.Chmod(mode); err != nil {
		return fmt.Errorf("set update permissions: %w", err)
	}
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("sync update: %w", err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("close update: %w", err)
	}
	if err = os.Rename(name, target); err != nil {
		return fmt.Errorf("replace %s: %w", target, err)
	}
	return nil
}

type progressReader struct {
	reader io.Reader
	total  int64
	read   int64
	last   int64
	report func(read, total int64)
}

func (p *progressReader) Read(buffer []byte) (int, error) {
	n, err := p.reader.Read(buffer)
	p.read += int64(n)
	if p.read-p.last >= progressInterval || err != nil {
		p.last = p.read
		p.report(p.read, p.total)
	}
	return n, err
}
