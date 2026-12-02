package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/daum3ns/zuelose/internal/update"
)

type fakeUpdateService struct {
	release       update.Release
	checkErr      error
	installed     string
	installErr    error
	progress      []update.Progress
	checkCalled   bool
	installCalled bool
	bypass        bool
}

func (f *fakeUpdateService) Check(ctx context.Context, current string, bypassCache bool) (update.Release, error) {
	f.checkCalled = true
	f.bypass = bypassCache
	return f.release, f.checkErr
}

func (f *fakeUpdateService) Install(ctx context.Context, release update.Release, goos, goarch string, progress func(update.Progress)) (string, error) {
	f.installCalled = true
	for _, p := range f.progress {
		progress(p)
	}
	return f.installed, f.installErr
}

func TestHandleVersionArgs(t *testing.T) {
	for _, arg := range []string{"version", "--version", "-version"} {
		t.Run(arg, func(t *testing.T) {
			var out bytes.Buffer
			if !handleVersionArgs([]string{arg}, &out) {
				t.Fatal("expected version argument to be handled")
			}
			if got := strings.TrimSpace(out.String()); !strings.HasPrefix(got, "zuelose version ") {
				t.Fatalf("unexpected version output %q", got)
			}
		})
	}
}

func TestHandleVersionArgsLeavesApplicationArgumentsAlone(t *testing.T) {
	for _, args := range [][]string{nil, {"update"}, {"version", "extra"}, {"--unknown"}} {
		var out bytes.Buffer
		if handleVersionArgs(args, &out) {
			t.Fatalf("expected arguments %q not to be handled", args)
		}
		if out.Len() != 0 {
			t.Fatalf("unexpected output for arguments %q: %q", args, out.String())
		}
	}
}

func runUpdate(t *testing.T, args []string, input string, svc updateService, current string) (int, bool, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code, handled := handleUpdateArgsWith(args, strings.NewReader(input), &stdout, &stderr, svc, "linux", "amd64", current)
	return code, handled, stdout.String(), stderr.String()
}

func TestHandleUpdateArgsLeavesOtherArgumentsAlone(t *testing.T) {
	for _, args := range [][]string{nil, {"version"}, {"--unknown"}} {
		svc := &fakeUpdateService{}
		code, handled, stdout, stderr := runUpdate(t, args, "", svc, "v0.1.0")
		if handled || code != 0 || stdout != "" || stderr != "" || svc.checkCalled {
			t.Fatalf("arguments %q unexpectedly handled: code=%d handled=%v out=%q err=%q", args, code, handled, stdout, stderr)
		}
	}
}

func TestHandleUpdateArgsUsage(t *testing.T) {
	code, handled, _, stderr := runUpdate(t, []string{"update", "--bad"}, "", &fakeUpdateService{}, "v0.1.0")
	if !handled || code != 2 {
		t.Fatalf("code = %d, handled = %v, want 2, true", code, handled)
	}
	if !strings.Contains(stderr, "usage:") {
		t.Fatalf("stderr = %q, want usage", stderr)
	}
}

func TestHandleUpdateArgsCheckOnly(t *testing.T) {
	svc := &fakeUpdateService{release: update.Release{Tag: "v0.2.0"}}
	code, handled, stdout, stderr := runUpdate(t, []string{"update", "--check"}, "", svc, "v0.1.0")
	if !handled || code != 0 {
		t.Fatalf("code = %d, handled = %v, want 0, true", code, handled)
	}
	if !strings.Contains(stdout, "Update available: v0.2.0") {
		t.Fatalf("stdout = %q", stdout)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !svc.checkCalled || !svc.bypass {
		t.Fatalf("check called = %v, bypass = %v, want true, true", svc.checkCalled, svc.bypass)
	}
	if svc.installCalled {
		t.Fatal("install must not run with --check")
	}
}

func TestHandleUpdateArgsUpToDate(t *testing.T) {
	svc := &fakeUpdateService{checkErr: update.ErrNoUpdate}
	code, handled, stdout, _ := runUpdate(t, []string{"update", "--check"}, "", svc, "v0.1.0")
	if !handled || code != 0 {
		t.Fatalf("code = %d, handled = %v, want 0, true", code, handled)
	}
	if !strings.Contains(stdout, "is up to date") {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestHandleUpdateArgsCheckFailure(t *testing.T) {
	svc := &fakeUpdateService{checkErr: errors.New("network down")}
	code, handled, _, stderr := runUpdate(t, []string{"update", "--check"}, "", svc, "v0.1.0")
	if !handled || code != 1 {
		t.Fatalf("code = %d, handled = %v, want 1, true", code, handled)
	}
	if !strings.Contains(stderr, "network down") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestHandleUpdateArgsRejectsDevelopmentBuilds(t *testing.T) {
	svc := &fakeUpdateService{}
	code, handled, _, stderr := runUpdate(t, []string{"update", "--check"}, "", svc, "dev")
	if !handled || code != 1 {
		t.Fatalf("code = %d, handled = %v, want 1, true", code, handled)
	}
	if !strings.Contains(stderr, "release build") {
		t.Fatalf("stderr = %q", stderr)
	}
	if svc.checkCalled {
		t.Fatal("check must not run for a development build")
	}
}

func TestHandleUpdateArgsRejectsUnsupportedPlatform(t *testing.T) {
	svc := &fakeUpdateService{}
	var stdout, stderr bytes.Buffer
	code, handled := handleUpdateArgsWith([]string{"update"}, strings.NewReader(""), &stdout, &stderr, svc, "windows", "amd64", "v0.1.0")
	if !handled || code != 1 {
		t.Fatalf("code = %d, handled = %v, want 1, true", code, handled)
	}
	if !strings.Contains(stderr.String(), "not supported") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestHandleUpdateArgsDeclined(t *testing.T) {
	svc := &fakeUpdateService{release: update.Release{Tag: "v0.2.0"}}
	code, handled, stdout, _ := runUpdate(t, []string{"update"}, "n\n", svc, "v0.1.0")
	if !handled || code != 0 {
		t.Fatalf("code = %d, handled = %v, want 0, true", code, handled)
	}
	if !strings.Contains(stdout, "Update cancelled.") {
		t.Fatalf("stdout = %q", stdout)
	}
	if svc.installCalled {
		t.Fatal("install must not run when declined")
	}
}

func TestHandleUpdateArgsInstalls(t *testing.T) {
	svc := &fakeUpdateService{
		release:   update.Release{Tag: "v0.2.0"},
		installed: "v0.2.0",
		progress: []update.Progress{
			{Stage: update.StageDownloading},
			{Stage: update.StageVerifying},
			{Stage: update.StageInstalling},
		},
	}
	code, handled, stdout, stderr := runUpdate(t, []string{"update"}, "y\n", svc, "v0.1.0")
	if !handled || code != 0 {
		t.Fatalf("code = %d, handled = %v, want 0, true", code, handled)
	}
	if !strings.Contains(stdout, "Updated to v0.2.0") {
		t.Fatalf("stdout = %q", stdout)
	}
	for _, stage := range []string{"Downloading...", "Verifying checksum...", "Installing..."} {
		if !strings.Contains(stderr, stage) {
			t.Fatalf("stderr = %q, missing %q", stderr, stage)
		}
	}
	if !svc.installCalled {
		t.Fatal("install was not called")
	}
}

func TestHandleUpdateArgsInstallFailure(t *testing.T) {
	svc := &fakeUpdateService{
		release:    update.Release{Tag: "v0.2.0"},
		installErr: errors.New("disk full"),
	}
	code, handled, _, stderr := runUpdate(t, []string{"update"}, "y\n", svc, "v0.1.0")
	if !handled || code != 1 {
		t.Fatalf("code = %d, handled = %v, want 1, true", code, handled)
	}
	if !strings.Contains(stderr, "disk full") {
		t.Fatalf("stderr = %q", stderr)
	}
}
