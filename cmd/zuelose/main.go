package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/daum3ns/zuelose/internal/app"
	"github.com/daum3ns/zuelose/internal/player"
	"github.com/daum3ns/zuelose/internal/radio"
	"github.com/daum3ns/zuelose/internal/store"
	"github.com/daum3ns/zuelose/internal/update"
	"github.com/daum3ns/zuelose/internal/version"
)

func main() {
	if handleVersionArgs(os.Args[1:], os.Stdout) {
		return
	}
	if code, handled := handleUpdateArgs(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	run()
}

func handleVersionArgs(args []string, out io.Writer) bool {
	if len(args) != 1 {
		return false
	}
	switch args[0] {
	case "version", "--version", "-version":
		fmt.Fprintf(out, "zuelose version %s\n", version.String())
		return true
	default:
		return false
	}
}

type updateService interface {
	Check(ctx context.Context, current string, bypassCache bool) (update.Release, error)
	Install(ctx context.Context, release update.Release, goos, goarch string, progress func(update.Progress)) (string, error)
}

func handleUpdateArgs(args []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	return handleUpdateArgsWith(args, stdin, stdout, stderr, update.NewService(), runtime.GOOS, runtime.GOARCH, version.String())
}

func handleUpdateArgsWith(args []string, stdin io.Reader, stdout, stderr io.Writer, svc updateService, goos, goarch, current string) (int, bool) {
	if len(args) == 0 || args[0] != "update" {
		return 0, false
	}

	checkOnly := false
	switch {
	case len(args) == 1:
	case len(args) == 2 && args[1] == "--check":
		checkOnly = true
	default:
		fmt.Fprintln(stderr, "usage: zuelose update [--check]")
		return 2, true
	}

	if !update.IsReleaseVersion(current) {
		fmt.Fprintf(stderr, "update: automatic updates require a release build (current version: %s)\n", current)
		return 1, true
	}
	if !update.Supported(goos, goarch) {
		fmt.Fprintf(stderr, "update: automatic updates are not supported on %s/%s\n", goos, goarch)
		return 1, true
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	release, err := svc.Check(ctx, current, true)
	switch {
	case errors.Is(err, update.ErrNoUpdate):
		fmt.Fprintf(stdout, "zuelose %s is up to date\n", current)
		return 0, true
	case err != nil:
		fmt.Fprintf(stderr, "update check failed: %v\n", err)
		return 1, true
	}

	fmt.Fprintf(stdout, "Update available: %s (current %s)\n", release.Tag, current)
	if checkOnly {
		return 0, true
	}

	fmt.Fprint(stdout, "Install now? [y/N]: ")
	answer, _ := bufio.NewReader(stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		fmt.Fprintln(stdout, "Update cancelled.")
		return 0, true
	}

	installCtx, installCancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer installCancel()
	lastStage := update.Stage("")
	installed, err := svc.Install(installCtx, release, goos, goarch, func(progress update.Progress) {
		if progress.Stage == lastStage {
			return
		}
		lastStage = progress.Stage
		switch progress.Stage {
		case update.StageDownloading:
			fmt.Fprintln(stderr, "Downloading...")
		case update.StageVerifying:
			fmt.Fprintln(stderr, "Verifying checksum...")
		case update.StageInstalling:
			fmt.Fprintln(stderr, "Installing...")
		}
	})
	if err != nil {
		fmt.Fprintf(stderr, "update failed: %v\n", err)
		return 1, true
	}
	fmt.Fprintf(stdout, "Updated to %s. Restart zuelose to use it.\n", installed)
	return 0, true
}

func run() {
	cfg, err := store.LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not load config: %v\n", err)
		cfg = store.DefaultConfig()
	}

	favs, err := store.LoadFavourites()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not load favourites: %v\n", err)
	}

	statusCh := make(chan interface{}, 16)
	mpv := player.New(statusCh, cfg.MpvPath, "")
	client := radio.New(cfg.APIHost)

	m := app.NewModel(cfg, favs, mpv, client)
	p := tea.NewProgram(m, tea.WithAltScreen())

	// Forward player events into the Bubble Tea program.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for msg := range statusCh {
			p.Send(msg)
		}
	}()

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	_ = mpv.Close()
	close(statusCh)
	<-done
}
