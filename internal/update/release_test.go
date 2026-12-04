package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func releaseBody(tag string, draft, prerelease bool, assets ...Asset) string {
	payload := map[string]any{
		"tag_name":   tag,
		"draft":      draft,
		"prerelease": prerelease,
	}
	items := make([]map[string]any, 0, len(assets))
	for _, asset := range assets {
		items = append(items, map[string]any{
			"name":                 asset.Name,
			"browser_download_url": asset.URL,
			"size":                 asset.Size,
		})
	}
	payload["assets"] = items

	body, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	return string(body)
}

func standardAssets(version string) []Asset {
	return []Asset{
		{Name: "zuelose_" + version + "_linux_amd64.tar.gz", URL: "https://example.com/linux_amd64.tar.gz", Size: 1024},
		{Name: "zuelose_" + version + "_linux_arm64.tar.gz", URL: "https://example.com/linux_arm64.tar.gz", Size: 1024},
		{Name: "zuelose_" + version + "_darwin_amd64.tar.gz", URL: "https://example.com/darwin_amd64.tar.gz", Size: 1024},
		{Name: "zuelose_" + version + "_darwin_arm64.tar.gz", URL: "https://example.com/darwin_arm64.tar.gz", Size: 1024},
		{Name: ChecksumName, URL: "https://example.com/SHA256SUMS", Size: 256},
	}
}

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(Options{
		BaseURL:    server.URL,
		Repository: "owner/name",
	}), server
}

func TestClientLatest(t *testing.T) {
	var gotPath, gotUserAgent, gotAccept, gotAPIVersion string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUserAgent = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		gotAPIVersion = r.Header.Get("X-GitHub-Api-Version")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(releaseBody("v0.2.0", false, false, standardAssets("0.2.0")...)))
	})

	release, err := client.Latest(context.Background())
	if err != nil {
		t.Fatalf("Latest() error: %v", err)
	}
	if release.Tag != "v0.2.0" {
		t.Fatalf("Tag = %q, want %q", release.Tag, "v0.2.0")
	}
	if len(release.Assets) != 5 {
		t.Fatalf("len(Assets) = %d, want 5", len(release.Assets))
	}
	if gotPath != "/repos/owner/name/releases/latest" {
		t.Fatalf("request path = %q", gotPath)
	}
	if gotUserAgent == "" {
		t.Fatal("missing User-Agent header")
	}
	if gotAccept != "application/vnd.github+json" {
		t.Fatalf("Accept = %q", gotAccept)
	}
	if gotAPIVersion == "" {
		t.Fatal("missing X-GitHub-Api-Version header")
	}
}

func TestClientLatestRejectsDraftAndPrerelease(t *testing.T) {
	tests := []struct {
		name       string
		draft      bool
		prerelease bool
	}{
		{name: "draft", draft: true},
		{name: "prerelease", prerelease: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(releaseBody("v0.2.0", tt.draft, tt.prerelease, standardAssets("0.2.0")...)))
			})
			if _, err := client.Latest(context.Background()); err == nil {
				t.Fatal("expected an error for draft or prerelease releases")
			}
		})
	}
}

func TestClientLatestRejectsUnstableTags(t *testing.T) {
	for _, tag := range []string{"v0.2.0-rc.1", "v0.2", "latest", "", "0.2.0"} {
		t.Run(tag, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(releaseBody(tag, false, false, standardAssets("0.2.0")...)))
			})
			if _, err := client.Latest(context.Background()); err == nil {
				t.Fatalf("expected an error for tag %q", tag)
			}
		})
	}
}

func TestClientLatestRejectsMalformedJSON(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":`))
	})
	if _, err := client.Latest(context.Background()); err == nil {
		t.Fatal("expected an error for malformed JSON")
	}
}

func TestClientLatestRejectsEmptyAssets(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(releaseBody("v0.2.0", false, false)))
	})
	if _, err := client.Latest(context.Background()); err == nil {
		t.Fatal("expected an error for a release without assets")
	}
}

func TestClientLatestRejectsInvalidAssets(t *testing.T) {
	tests := []struct {
		name   string
		assets []Asset
	}{
		{name: "unnamed asset", assets: []Asset{{URL: "https://example.com/a", Size: 1}}},
		{name: "negative size", assets: []Asset{{Name: "a", URL: "https://example.com/a", Size: -1}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(releaseBody("v0.2.0", false, false, tt.assets...)))
			})
			if _, err := client.Latest(context.Background()); err == nil {
				t.Fatal("expected an error for invalid assets")
			}
		})
	}
}

func TestClientLatestHTTPErrors(t *testing.T) {
	tests := []struct {
		status int
		body   string
	}{
		{status: http.StatusNotFound},
		{status: http.StatusForbidden},
		{status: http.StatusTooManyRequests},
		{status: http.StatusInternalServerError, body: "boom"},
	}

	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			})
			_, err := client.Latest(context.Background())
			if err == nil {
				t.Fatalf("expected an error for HTTP %d", tt.status)
			}
			if !containsStatus(err.Error(), tt.status) {
				t.Fatalf("error %q does not mention HTTP %d", err, tt.status)
			}
		})
	}
}

func TestClientLatestRespectsContext(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	client.http = &http.Client{}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.Latest(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Latest() error = %v, want context.DeadlineExceeded", err)
	}
}

func TestAssetFor(t *testing.T) {
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}

	tests := []struct {
		goos   string
		goarch string
		want   string
	}{
		{goos: "linux", goarch: "amd64", want: "zuelose_0.2.0_linux_amd64.tar.gz"},
		{goos: "linux", goarch: "arm64", want: "zuelose_0.2.0_linux_arm64.tar.gz"},
		{goos: "darwin", goarch: "amd64", want: "zuelose_0.2.0_darwin_amd64.tar.gz"},
		{goos: "darwin", goarch: "arm64", want: "zuelose_0.2.0_darwin_arm64.tar.gz"},
	}

	for _, tt := range tests {
		t.Run(tt.goos+"/"+tt.goarch, func(t *testing.T) {
			asset, err := release.AssetFor(tt.goos, tt.goarch)
			if err != nil {
				t.Fatalf("AssetFor() error: %v", err)
			}
			if asset.Name != tt.want {
				t.Fatalf("asset = %q, want %q", asset.Name, tt.want)
			}
		})
	}
}

func TestAssetForUnsupportedPlatform(t *testing.T) {
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	for _, platform := range [][2]string{{"windows", "amd64"}, {"linux", "386"}, {"freebsd", "arm64"}} {
		if _, err := release.AssetFor(platform[0], platform[1]); !errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("AssetFor(%q, %q) error = %v, want ErrUnsupportedPlatform", platform[0], platform[1], err)
		}
	}
}

func TestAssetForMissingArchive(t *testing.T) {
	release := Release{Tag: "v0.2.0", Assets: []Asset{{Name: ChecksumName, URL: "https://example.com/SHA256SUMS"}}}
	if _, err := release.AssetFor("linux", "amd64"); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("AssetFor() error = %v, want ErrAssetNotFound", err)
	}
}

func TestChecksumAsset(t *testing.T) {
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}
	asset, err := release.ChecksumAsset()
	if err != nil {
		t.Fatalf("ChecksumAsset() error: %v", err)
	}
	if asset.Name != ChecksumName {
		t.Fatalf("asset = %q, want %q", asset.Name, ChecksumName)
	}

	missing := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")[:4]}
	if _, err := missing.ChecksumAsset(); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("ChecksumAsset() error = %v, want ErrAssetNotFound", err)
	}
}

func TestValidateFor(t *testing.T) {
	release := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")}

	for _, platform := range [][2]string{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
	} {
		if err := release.ValidateFor(platform[0], platform[1]); err != nil {
			t.Fatalf("ValidateFor(%q, %q) error: %v", platform[0], platform[1], err)
		}
	}

	if err := release.ValidateFor("windows", "amd64"); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("ValidateFor(windows, amd64) error = %v, want ErrUnsupportedPlatform", err)
	}
}

func TestValidateForMissingAssets(t *testing.T) {
	noArchive := Release{Tag: "v0.2.0", Assets: []Asset{{Name: ChecksumName, URL: "https://example.com/SHA256SUMS"}}}
	if err := noArchive.ValidateFor("linux", "amd64"); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("ValidateFor() error = %v, want ErrAssetNotFound", err)
	}

	noChecksums := Release{Tag: "v0.2.0", Assets: standardAssets("0.2.0")[:4]}
	if err := noChecksums.ValidateFor("linux", "amd64"); !errors.Is(err, ErrAssetNotFound) {
		t.Fatalf("ValidateFor() error = %v, want ErrAssetNotFound", err)
	}
}

func TestArchiveName(t *testing.T) {
	tests := []struct{ version, want string }{
		{version: "v0.2.0", want: "zuelose_0.2.0_linux_amd64.tar.gz"},
		{version: "0.2.0", want: "zuelose_0.2.0_linux_amd64.tar.gz"},
	}
	for _, tt := range tests {
		if got := ArchiveName(tt.version, "linux", "amd64"); got != tt.want {
			t.Fatalf("ArchiveName(%q) = %q, want %q", tt.version, got, tt.want)
		}
	}
}

func containsStatus(message string, status int) bool {
	return strings.Contains(message, strconv.Itoa(status))
}
