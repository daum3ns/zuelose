package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/daum3ns/zuelose/internal/player"
	"github.com/daum3ns/zuelose/internal/podcast"
	"github.com/daum3ns/zuelose/internal/store"
	"github.com/daum3ns/zuelose/internal/ui"
	"github.com/daum3ns/zuelose/internal/update"
)

type fakePlayer struct {
	played       []player.Media
	paused       bool
	volume       int
	started      bool
	seeked       []float64
	toggleCnt    int
	currentMedia player.Media
	playing      bool
}

func (f *fakePlayer) Start() error { f.started = true; return nil }
func (f *fakePlayer) Play(m player.Media) {
	f.played = append(f.played, m)
	f.currentMedia = m
	f.playing = true
}
func (f *fakePlayer) Stop()                { f.playing = false }
func (f *fakePlayer) Seek(seconds float64) { f.seeked = append(f.seeked, seconds) }
func (f *fakePlayer) VolumeUp()            { f.volume += 5 }
func (f *fakePlayer) VolumeDown()          { f.volume -= 5 }
func (f *fakePlayer) SetVolume(v int)      { f.volume = v }
func (f *fakePlayer) TogglePause() {
	f.toggleCnt++
	if f.currentMedia.URL == "" {
		return
	}
	if f.currentMedia.IsPodcast {
		f.paused = !f.paused
		return
	}
	if f.playing {
		f.playing = false
		return
	}
	f.played = append(f.played, f.currentMedia)
	f.playing = true
}

type fakeRadio struct {
	results []store.Station
}

func (f *fakeRadio) Search(ctx context.Context, name string, limit int) ([]store.Station, error) {
	return f.results, nil
}

type fakeUpdater struct {
	release       update.Release
	checkErr      error
	installed     string
	installErr    error
	dismissed     string
	progress      []update.Progress
	checkCalled   bool
	installCalled bool
	bypass        bool
}

func (f *fakeUpdater) Check(ctx context.Context, current string, bypassCache bool) (update.Release, error) {
	f.checkCalled = true
	f.bypass = bypassCache
	return f.release, f.checkErr
}

func (f *fakeUpdater) Dismiss(version string) error {
	f.dismissed = version
	return nil
}

func (f *fakeUpdater) Install(ctx context.Context, release update.Release, goos, goarch string, progress func(update.Progress)) (string, error) {
	f.installCalled = true
	for _, p := range f.progress {
		progress(p)
	}
	return f.installed, f.installErr
}

func newTestModel(t *testing.T) (model, *fakePlayer, *fakeRadio) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fp := &fakePlayer{}
	fr := &fakeRadio{}
	m := NewModel(store.DefaultConfig(), store.Favourites{}, fp, fr)
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, fp, fr
}

func updateModel(m model, msg tea.Msg) model {
	newM, _ := m.Update(msg)
	return newM.(model)
}

func activate(m model, v view) model {
	newM, _ := m.activateView(v)
	return newM.(model)
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "?"},
		{-1, "?"},
		{45, "0:45"},
		{125, "2:05"},
		{3661, "1:01:01"},
	}
	for _, c := range cases {
		if got := formatDuration(c.in); got != c.want {
			t.Errorf("formatDuration(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatDate(t *testing.T) {
	if got := formatDate(time.Time{}); got != "?" {
		t.Errorf("expected ?, got %q", got)
	}
	d := time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)
	if got := formatDate(d); got != "2024-01-15" {
		t.Errorf("expected 2024-01-15, got %q", got)
	}
}

func TestMergeEpisodesPreservesState(t *testing.T) {
	existing := []podcast.Episode{{
		URL:       "http://ep1",
		Position:  120,
		Played:    true,
		Completed: false,
		IsNew:     false,
	}}
	fetched := []podcast.Episode{{
		URL:      "http://ep1",
		Duration: 300,
	}, {
		URL:      "http://ep2",
		Duration: 200,
	}}

	merged := mergeEpisodes(fetched, existing)
	if len(merged) != 2 {
		t.Fatalf("expected 2 episodes, got %d", len(merged))
	}
	if merged[0].Position != 120 || !merged[0].Played || merged[0].Completed {
		t.Fatalf("state not preserved: %+v", merged[0])
	}
	if !merged[1].IsNew {
		t.Fatalf("new episode should be marked IsNew: %+v", merged[1])
	}
}

func TestBuildNewEpisodeItems(t *testing.T) {
	m := model{
		podcasts: []podcast.Feed{{
			Title: "Feed A",
			URL:   "http://feed-a",
			Episodes: []podcast.Episode{
				{Title: "New One", URL: "http://ep1", IsNew: true, PubDate: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)},
				{Title: "Old One", URL: "http://ep2", IsNew: false, PubDate: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
			},
		}},
	}
	items := m.buildNewEpisodeItems()
	if len(items) != 1 {
		t.Fatalf("expected 1 new item, got %d", len(items))
	}
	if items[0].Name != "Feed A — New One" {
		t.Fatalf("unexpected name: %q", items[0].Name)
	}
	if items[0].FeedURL != "http://feed-a" || items[0].URL != "http://ep1" {
		t.Fatalf("unexpected URLs: %+v", items[0])
	}
}

func TestBuildContinueListeningItems(t *testing.T) {
	m := model{
		podcasts: []podcast.Feed{{
			Title: "Feed A",
			URL:   "http://feed-a",
			Episodes: []podcast.Episode{
				{Title: "In Progress", URL: "http://ep1", Position: 120, Duration: 300},
				{Title: "Completed", URL: "http://ep2", Position: 300, Duration: 300, Completed: true},
				{Title: "Unplayed", URL: "http://ep3", Position: 0, Duration: 300},
			},
		}},
	}
	items := m.buildContinueListeningItems()
	if len(items) != 1 {
		t.Fatalf("expected 1 continue item, got %d", len(items))
	}
	if items[0].Name != "Feed A — In Progress" {
		t.Fatalf("unexpected name: %q", items[0].Name)
	}
}

func TestSettingsCount(t *testing.T) {
	m := model{}
	if m.settingsCount() != 8 {
		t.Fatalf("expected 8 settings, got %d", m.settingsCount())
	}
}

func TestThemeModeCycle(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	m.focus = focusList
	m.settingsCursor = 5
	before := m.config.ThemeMode
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.config.ThemeMode == before {
		t.Fatal("expected theme mode to change")
	}
	if ui.CurrentTheme.Mode != m.config.ThemeMode {
		t.Fatalf("theme mode not applied: %s vs %s", ui.CurrentTheme.Mode, m.config.ThemeMode)
	}
	if m.editingSetting {
		t.Fatal("expected no editor popup for theme mode")
	}
}

func TestThemeCycleRespectsMode(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	m.focus = focusList
	m.settingsCursor = 6
	before := m.config.Theme
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.config.Theme == before {
		t.Fatal("expected theme to change")
	}
	if ui.CurrentTheme.Name != m.config.Theme {
		t.Fatalf("theme not applied: %s vs %s", ui.CurrentTheme.Name, m.config.Theme)
	}
	if ui.CurrentTheme.Mode != m.config.ThemeMode {
		t.Fatalf("theme mode mismatch: %s vs %s", ui.CurrentTheme.Mode, m.config.ThemeMode)
	}
	if m.editingSetting {
		t.Fatal("expected no editor popup for theme")
	}
}

func TestUpdateChecksToggle(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	m.focus = focusList
	m.settingsCursor = 7
	if !m.config.CheckForUpdates {
		t.Fatal("expected update checks to start enabled")
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.config.CheckForUpdates {
		t.Fatal("expected update checks to be disabled")
	}
	if m.editingSetting {
		t.Fatal("expected no editor popup for the update toggle")
	}

	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error: %v", err)
	}
	if cfg.CheckForUpdates {
		t.Fatal("expected disabled update checks to be saved")
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.config.CheckForUpdates {
		t.Fatal("expected update checks to be re-enabled")
	}
}

func TestShouldCheckForUpdates(t *testing.T) {
	updater := &fakeUpdater{}
	tests := []struct {
		name    string
		enabled bool
		current string
		updater UpdateService
		want    bool
	}{
		{name: "release enabled", enabled: true, current: "v0.1.0", updater: updater, want: true},
		{name: "disabled", enabled: false, current: "v0.1.0", updater: updater},
		{name: "development build", enabled: true, current: "dev", updater: updater},
		{name: "git describe build", enabled: true, current: "v0.1.0-3-g5f020d3", updater: updater},
		{name: "missing updater", enabled: true, current: "v0.1.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldCheckForUpdates(tt.enabled, tt.current, tt.updater); got != tt.want {
				t.Fatalf("shouldCheckForUpdates() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAutoUpdateCheckCmdSkippedWhenDisabled(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m.config.CheckForUpdates = false
	if cmd := m.autoUpdateCheckCmd(); cmd != nil {
		t.Fatal("expected no update check when disabled")
	}
}

func TestUpdateCheckShowsPrompt(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})

	if !m.updatePromptVisible() {
		t.Fatal("expected the update prompt to be visible")
	}
	if view := m.View(); !strings.Contains(view, "Update available") || !strings.Contains(view, "v0.2.0") {
		t.Fatalf("view does not contain the update prompt:\n%s", view)
	}
}

func TestUpdateCheckFailureIsSilent(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m = updateModel(m, updateCheckMsg{err: errors.New("network down")})

	if m.updateRelease != nil || m.updatePromptVisible() {
		t.Fatal("expected a failed check to stay silent")
	}
}

func TestUpdatePromptDeferredWhileModalOpen(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m.help = true
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})

	if m.updatePromptVisible() {
		t.Fatal("expected the prompt to wait for the help overlay")
	}
	m.help = false
	if !m.updatePromptVisible() {
		t.Fatal("expected the prompt after the help overlay closed")
	}
}

func TestUpdatePromptWaitsForDimensions(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m.width = 0
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})

	if m.updatePromptVisible() {
		t.Fatal("expected the prompt to wait for terminal dimensions")
	}
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !m.updatePromptVisible() {
		t.Fatal("expected the prompt after dimensions arrived")
	}
}

func TestUpdateDismissRecordsVersion(t *testing.T) {
	m, _, _ := newTestModel(t)
	updater := &fakeUpdater{}
	m.updater = updater
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})

	if updater.dismissed != "v0.2.0" {
		t.Fatalf("dismissed = %q, want v0.2.0", updater.dismissed)
	}
	if m.updateRelease != nil || m.updatePromptVisible() {
		t.Fatal("expected the prompt to close after dismissing")
	}
}

func TestUpdateInstallFlow(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.updatePhase != updateInstalling {
		t.Fatalf("phase = %v, want installing", m.updatePhase)
	}
	if m.updateProgressCh == nil || m.updateDoneCh == nil {
		t.Fatal("expected install channels to be created")
	}

	m = updateModel(m, updateProgressMsg{progress: update.Progress{Stage: update.StageDownloading, Downloaded: 50, Total: 100}})
	if view := m.View(); !strings.Contains(view, "Downloading... 50%") {
		t.Fatalf("view does not show download progress:\n%s", view)
	}

	m = updateModel(m, updateFinishedMsg{version: "v0.2.0"})
	if m.updatePhase != updateInstalled {
		t.Fatalf("phase = %v, want installed", m.updatePhase)
	}
	if view := m.View(); !strings.Contains(view, "Update installed") || !strings.Contains(view, "Restart zuelose") {
		t.Fatalf("view does not show the installed message:\n%s", view)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.updatePhase != updateIdle || m.updateRelease != nil {
		t.Fatal("expected the installed dialog to close")
	}
}

func TestUpdateInstallFailure(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(m, updateFinishedMsg{err: errors.New("disk full")})

	if m.updatePhase != updateFailed {
		t.Fatalf("phase = %v, want failed", m.updatePhase)
	}
	if view := m.View(); !strings.Contains(view, "Update failed") || !strings.Contains(view, "disk full") || !strings.Contains(view, "r: retry") {
		t.Fatalf("view does not show the failure and retry hint:\n%s", view)
	}
}

func TestUpdateFailedInstallCanRetry(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.updater = &fakeUpdater{}
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(m, updateFinishedMsg{err: errors.New("disk full")})

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if m.updatePhase != updateInstalling {
		t.Fatalf("phase = %v, want installing after retry", m.updatePhase)
	}
	if m.updateRelease == nil || m.updateRelease.Tag != "v0.2.0" {
		t.Fatalf("release lost after retry: %+v", m.updateRelease)
	}
	if m.updateErr != "" {
		t.Fatalf("error not cleared after retry: %q", m.updateErr)
	}
	if m.updateProgressCh == nil || m.updateDoneCh == nil {
		t.Fatal("expected install channels after retry")
	}

	m = updateModel(m, updateFinishedMsg{err: errors.New("still failing")})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.updatePhase != updateIdle || m.updateRelease != nil {
		t.Fatal("expected the failed dialog to close on Enter")
	}
}

func TestUpdateInstallCommand(t *testing.T) {
	m, _, _ := newTestModel(t)
	updater := &fakeUpdater{
		installed: "v0.2.0",
		progress: []update.Progress{
			{Stage: update.StageDownloading, Downloaded: 10, Total: 100},
			{Stage: update.StageVerifying},
			{Stage: update.StageInstalling},
		},
	}
	m.updater = updater
	m = updateModel(m, updateCheckMsg{release: update.Release{Tag: "v0.2.0"}})

	updated, cmd := m.beginUpdateInstall()
	m = updated.(model)
	if cmd == nil {
		t.Fatal("expected an install command")
	}

	for i := 0; i < 10; i++ {
		msg := cmd()
		if finished, ok := msg.(updateFinishedMsg); ok {
			m = updateModel(m, finished)
			break
		}
		m = updateModel(m, msg)
		cmd = waitForUpdateCmd(m.updateProgressCh, m.updateDoneCh)
		if cmd == nil {
			t.Fatal("lost the install wait command")
		}
	}

	if !updater.installCalled {
		t.Fatal("install was not called")
	}
	if m.updatePhase != updateInstalled || m.updateVersion != "v0.2.0" {
		t.Fatalf("phase = %v, version = %q", m.updatePhase, m.updateVersion)
	}
}

func TestPodcastBrowserCycleDirect(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	m.focus = focusList
	m.settingsCursor = 4
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.editingSetting {
		t.Fatal("expected no editor popup for podcast browser")
	}
}

func TestTextSettingOpensEditor(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	m.focus = focusList
	m.settingsCursor = 0
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.editingSetting {
		t.Fatal("expected editor popup for text setting")
	}
}

func TestCurrentListCoversPodcastViews(t *testing.T) {
	m := model{}
	views := []view{viewRadioBrowse, viewRadioFavourites, viewPodcastSearch, viewPodcastSubscriptions, viewPodcastEpisodes, viewPodcastNewEpisodes, viewPodcastContinueListening}
	for _, v := range views {
		m.view = v
		l := m.currentList()
		if l == nil {
			t.Fatalf("currentList nil for view %s", v)
		}
	}
}

func TestStationPlayURL(t *testing.T) {
	st := store.Station{URL: "http://fallback", URLResolved: "http://resolved"}
	if got := st.PlayURL(); got != "http://resolved" {
		t.Fatalf("expected resolved URL, got %q", got)
	}
	st.URLResolved = ""
	if got := st.PlayURL(); got != "http://fallback" {
		t.Fatalf("expected fallback URL, got %q", got)
	}
}

func TestListItemKind(t *testing.T) {
	if ui.KindStation != 0 {
		t.Fatalf("unexpected KindStation value: %d", ui.KindStation)
	}
}

func TestRadioEnterPlaysStation(t *testing.T) {
	m, fp, fr := newTestModel(t)
	fr.results = []store.Station{{Name: "Radio One", URL: "http://one", Codec: "MP3", Bitrate: 128}}
	m = updateModel(m, searchMsg{stations: fr.results})

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})

	if len(fp.played) != 1 {
		t.Fatalf("expected 1 played media, got %d", len(fp.played))
	}
	if fp.played[0].Name != "Radio One" {
		t.Fatalf("expected Radio One, got %q", fp.played[0].Name)
	}
}

func TestSlashFocusesSearchInRadioBrowse(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if m.focus != focusSearch {
		t.Fatalf("expected focusSearch, got %d", m.focus)
	}
}

func TestGlobalVolumeKeys(t *testing.T) {
	m, fp, _ := newTestModel(t)
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'+'}})
	if fp.volume <= 0 {
		t.Fatalf("expected volume increased, got %d", fp.volume)
	}
}

func TestSettingsNavigation(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewSettings)
	if m.view != viewSettings {
		t.Fatalf("expected settings view, got %s", m.view)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.settingsCursor != 1 {
		t.Fatalf("expected cursor 1, got %d", m.settingsCursor)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyUp})
	if m.settingsCursor != 0 {
		t.Fatalf("expected cursor 0, got %d", m.settingsCursor)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus, got %d", m.focus)
	}
}

func TestTabCyclesPanes(t *testing.T) {
	m, _, _ := newTestModel(t)

	// Main -> Sidebar -> Main.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusList {
		t.Fatalf("expected main list focus, got %d", m.focus)
	}

	// Shift+Tab reverses the cycle.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus from Shift+Tab, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.focus != focusList {
		t.Fatalf("expected main list focus from Shift+Tab, got %d", m.focus)
	}
}

func TestTabRestoresMainSearchFocus(t *testing.T) {
	m, _, _ := newTestModel(t)

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if m.focus != focusSearch {
		t.Fatalf("expected search focus, got %d", m.focus)
	}

	// Main -> Sidebar -> Main should restore the search focus.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != focusSearch {
		t.Fatalf("expected search focus restored, got %d", m.focus)
	}
}

func TestArrowKeysCyclePanes(t *testing.T) {
	m, _, _ := newTestModel(t)

	// Main -> Sidebar -> Main.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus from Left, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.focus != focusList {
		t.Fatalf("expected main list focus from Right, got %d", m.focus)
	}

	// Left from Sidebar wraps around to Main.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != focusSidebar {
		t.Fatalf("expected sidebar focus from Left, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != focusList {
		t.Fatalf("expected main list focus from wrapping Left, got %d", m.focus)
	}
}

func TestArrowsInSearchMoveCursor(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if m.focus != focusSearch {
		t.Fatalf("expected search focus, got %d", m.focus)
	}

	m.query.SetValue("abc")
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.focus != focusSearch {
		t.Fatalf("Left changed pane while typing, got %d", m.focus)
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.focus != focusSearch {
		t.Fatalf("Right changed pane while typing, got %d", m.focus)
	}
}

func TestPodcastSearchEnterPreviews(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewPodcastSearch)
	m = updateModel(m, podcastSearchMsg{results: []podcast.SearchResult{{Title: "Show", URL: "http://feed"}}})

	// Enter triggers an async feed fetch; simulate the fetch completing.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(m, podcastFeedMsg{feed: &podcast.Feed{Title: "Show", URL: "http://feed"}, subscribe: false})

	if m.view != viewPodcastPreview {
		t.Fatalf("expected viewPodcastPreview, got %s", m.view)
	}
	if m.podcastPreviewFeed == nil {
		t.Fatal("expected feed preview to start")
	}
}

func TestPodcastRefreshDoesNotToast(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.podcasts = []podcast.Feed{{Title: "Show", URL: "http://feed"}}
	m.view = viewPodcastSubscriptions

	m = updateModel(m, podcastFeedMsg{
		feed:      &podcast.Feed{Title: "Show", URL: "http://feed"},
		subscribe: true,
	})

	if m.toast != "" {
		t.Fatalf("expected no toast on refresh, got %q", m.toast)
	}
	if m.view != viewPodcastSubscriptions {
		t.Fatalf("expected subscriptions view, got %s", m.view)
	}
	if len(m.podcasts) != 1 {
		t.Fatalf("expected 1 feed, got %d", len(m.podcasts))
	}
}

func TestPodcastRefreshDoesNotChangeSearchView(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.podcasts = []podcast.Feed{{Title: "Show", URL: "http://feed"}}
	m = activate(m, viewPodcastSearch)

	m = updateModel(m, podcastFeedMsg{
		feed:      &podcast.Feed{Title: "Show", URL: "http://feed"},
		subscribe: true,
	})

	if m.view != viewPodcastSearch {
		t.Fatalf("expected search view to stay, got %s", m.view)
	}
	if m.toast != "" {
		t.Fatalf("expected no toast on refresh, got %q", m.toast)
	}
}

func TestPodcastSubscribeToasts(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewPodcastSearch)

	m = updateModel(m, podcastFeedMsg{
		feed:      &podcast.Feed{Title: "Fresh Show", URL: "http://fresh"},
		subscribe: true,
	})

	if m.toast != "Subscribed to Fresh Show" {
		t.Fatalf("expected subscribe toast, got %q", m.toast)
	}
	if m.view != viewPodcastNewEpisodes {
		t.Fatalf("expected new episodes view, got %s", m.view)
	}
	if len(m.podcasts) != 1 {
		t.Fatalf("expected 1 feed, got %d", len(m.podcasts))
	}
}

func TestPodcastPreviewViewTransitions(t *testing.T) {
	m, fp, _ := newTestModel(t)
	m = activate(m, viewPodcastSearch)
	m = updateModel(m, podcastSearchMsg{results: []podcast.SearchResult{{Title: "Show", URL: "http://feed"}}})

	// Enter on a search result opens the preview view.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(m, podcastFeedMsg{feed: &podcast.Feed{
		Title: "Show",
		URL:   "http://feed",
		Episodes: []podcast.Episode{
			{Title: "Episode 1", URL: "http://ep1"},
		},
	}, subscribe: false})

	if m.view != viewPodcastPreview {
		t.Fatalf("expected viewPodcastPreview, got %s", m.view)
	}

	// Enter in the preview plays the episode.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(fp.played) != 1 || fp.played[0].Name != "Episode 1" {
		t.Fatalf("expected episode to play, got %+v", fp.played)
	}

	// Esc returns to search view.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.view != viewPodcastSearch {
		t.Fatalf("expected viewPodcastSearch after Esc, got %s", m.view)
	}
	if m.podcastPreviewFeed != nil {
		t.Fatal("expected preview feed cleared")
	}
}

func TestPreviewEnterPlaysEvenWithStaleSelectedFeed(t *testing.T) {
	m, fp, _ := newTestModel(t)
	m = activate(m, viewPodcastSearch)

	// Pretend a subscription was opened earlier.
	m.podcasts = append(m.podcasts, podcast.Feed{Title: "Stale", URL: "http://stale"})
	m.podcastSelectedFeed = &m.podcasts[0]

	m = updateModel(m, podcastSearchMsg{results: []podcast.SearchResult{{Title: "Show", URL: "http://feed"}}})

	// Open the preview.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(m, podcastFeedMsg{feed: &podcast.Feed{
		Title: "Show",
		URL:   "http://feed",
		Episodes: []podcast.Episode{
			{Title: "Episode 1", URL: "http://ep1"},
		},
	}, subscribe: false})

	// Enter in the preview must play from the preview, not the stale selected feed.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(fp.played) != 1 || fp.played[0].Name != "Episode 1" {
		t.Fatalf("expected episode to play from preview, got %+v", fp.played)
	}
}

func TestBuildPreviewItems(t *testing.T) {
	feed := &podcast.Feed{
		Title:       "My Show",
		URL:         "http://feed",
		Description: "A short description.",
		LastFetched: time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC),
		Episodes: []podcast.Episode{
			{Title: "Old", URL: "http://old", PubDate: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), Duration: 100},
			{Title: "New", URL: "http://new", PubDate: time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC), Duration: 200},
		},
	}

	m := model{}
	items := m.buildPreviewItems(feed, 80)

	if len(items) != 7 { // title header + blank + desc line + meta + separator + 2 episodes
		t.Fatalf("expected 7 preview items, got %d", len(items))
	}
	if items[0].Name != "Preview: My Show" || !items[0].IsHeader {
		t.Fatalf("unexpected title item: %+v", items[0])
	}
	if items[1].Name != "" || items[1].Kind != ui.KindPreviewInfo {
		t.Fatalf("expected blank line after title, got %+v", items[1])
	}
	if items[2].Name != "A short description." || items[2].Kind != ui.KindPreviewInfo {
		t.Fatalf("unexpected description item: %+v", items[2])
	}
	if items[3].Kind != ui.KindPreviewMeta {
		t.Fatalf("expected metadata item, got %+v", items[3])
	}
	if items[4].Kind != ui.KindPreviewMeta {
		t.Fatalf("expected separator item, got %+v", items[4])
	}
	if items[5].Name != "New" || items[5].URL != "http://new" {
		t.Fatalf("expected newest episode first, got %+v", items[5])
	}
	if items[6].Name != "Old" || items[6].URL != "http://old" {
		t.Fatalf("expected older episode second, got %+v", items[6])
	}
}

func TestBuildPreviewItemsCapsAtTen(t *testing.T) {
	feed := &podcast.Feed{Title: "Many", URL: "http://feed"}
	for i := 0; i < 25; i++ {
		feed.Episodes = append(feed.Episodes, podcast.Episode{
			Title:   fmt.Sprintf("Ep %d", i),
			URL:     fmt.Sprintf("http://ep%d", i),
			PubDate: time.Date(2024, 1, i+1, 0, 0, 0, 0, time.UTC),
		})
	}
	m := model{}
	items := m.buildPreviewItems(feed, 80)

	epCount := 0
	for _, it := range items {
		if it.Kind == ui.KindPodcastEpisode {
			epCount++
		}
	}
	if epCount != 10 {
		t.Fatalf("expected 10 episodes, got %d", epCount)
	}
}

func TestActivateViewSetsFocus(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = activate(m, viewRadioFavourites)
	if m.view != viewRadioFavourites {
		t.Fatalf("expected favourites view, got %s", m.view)
	}
	if m.focus != focusList {
		t.Fatalf("expected list focus, got %d", m.focus)
	}
}

func TestActivateFavouritesSelectsFirstEntry(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.favs = store.Favourites{Categories: []store.Category{
		{
			Name: "Music",
			Stations: []store.FavStation{
				{Station: store.Station{Name: "First"}},
				{Station: store.Station{Name: "Second"}},
			},
		},
	}}

	// The shared radio cursor starts on the category header.
	m.list.Cursor = 0
	m = activate(m, viewRadioFavourites)

	if m.list.Cursor != 1 {
		t.Fatalf("expected first favourite at cursor 1, got %d", m.list.Cursor)
	}
	sel := m.list.Selected()
	if sel == nil || sel.Name != "First" {
		t.Fatalf("expected first favourite selected, got %+v", sel)
	}
}

func TestSeekKeysSeekPodcast(t *testing.T) {
	m, fp, _ := newTestModel(t)
	m.status.Media = player.Media{Name: "Episode", URL: "http://ep", IsPodcast: true}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyShiftLeft})
	if len(fp.seeked) != 1 || fp.seeked[0] != -10 {
		t.Fatalf("expected seek -10, got %v", fp.seeked)
	}
	if m.toast != "Seek -10s" {
		t.Fatalf("expected toast, got %q", m.toast)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyShiftRight})
	if len(fp.seeked) != 2 || fp.seeked[1] != 10 {
		t.Fatalf("expected seek +10, got %v", fp.seeked)
	}
}

func TestSaveFavouriteShowsToast(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.saving = true
	m.saveStation = store.Station{Name: "Soma", URL: "http://soma"}
	m.saveCat.SetValue("chill")

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.toast != "Saved to favourites" {
		t.Fatalf("expected toast, got %q", m.toast)
	}
	if m.saving {
		t.Fatal("expected dialog closed")
	}
}

func TestSpaceTogglesPauseOnlyWhenLoaded(t *testing.T) {
	m, fp, _ := newTestModel(t)

	// No media loaded: Space does nothing.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeySpace})
	if fp.toggleCnt != 0 {
		t.Fatalf("expected no toggle when idle, got %d", fp.toggleCnt)
	}

	// Podcast media loaded: Space toggles.
	m.status.Media = player.Media{Name: "Episode", URL: "http://ep", IsPodcast: true}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeySpace})
	if fp.toggleCnt != 1 {
		t.Fatalf("expected one toggle, got %d", fp.toggleCnt)
	}
}

func TestRadioSpaceConnectsAndDisconnects(t *testing.T) {
	m, fp, _ := newTestModel(t)

	// Start playing a radio station.
	m.player.Play(player.Media{Name: "Station", URL: "http://station"})
	m.status.Media = player.Media{Name: "Station", URL: "http://station"}
	m.status.Playing = true

	// Space disconnects.
	m = updateModel(m, tea.KeyMsg{Type: tea.KeySpace})
	if fp.playing {
		t.Fatal("expected radio to disconnect")
	}

	// Space reconnects.
	m.status.Playing = false
	playedBefore := len(fp.played)
	m = updateModel(m, tea.KeyMsg{Type: tea.KeySpace})
	if len(fp.played) != playedBefore+1 {
		t.Fatalf("expected radio to reconnect, played count %d", len(fp.played))
	}
}

func TestPodcastEpisodesEscReturnsToSubscriptions(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.podcasts = []podcast.Feed{
		{Title: "First", URL: "http://first", Episodes: []podcast.Episode{{Title: "One"}}},
		{Title: "Second", URL: "http://second", Episodes: []podcast.Episode{{Title: "Two"}}},
	}
	m = activate(m, viewPodcastSubscriptions)
	m.podcastEpisodeList.Cursor = 1

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.view != viewPodcastEpisodes {
		t.Fatalf("expected episodes view, got %s", m.view)
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.view != viewPodcastSubscriptions {
		t.Fatalf("expected subscriptions view after Esc, got %s", m.view)
	}
	if m.podcastEpisodeList.Cursor != 1 {
		t.Fatalf("expected subscription cursor restored to 1, got %d", m.podcastEpisodeList.Cursor)
	}
}

func TestBodyWidthMatchesTerminal(t *testing.T) {
	m, _, _ := newTestModel(t)
	m = updateModel(m, tea.WindowSizeMsg{Width: 100, Height: 40})

	view := m.View()
	for i, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w != 100 {
			t.Fatalf("line %d has width %d, want 100: %q", i, w, line)
		}
	}
}

func TestLetterShortcutsAreCaseInsensitive(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.openHelp()
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}})
	if m.help {
		t.Fatal("expected uppercase Q to close help")
	}

	m.favs = store.Favourites{Categories: []store.Category{
		{Name: "Music", Stations: []store.FavStation{{Station: store.Station{Name: "First"}}}},
	}}
	m = activate(m, viewRadioFavourites)
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	if len(m.favs.Categories) != 0 {
		t.Fatal("expected uppercase D to remove the favourite")
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	if !m.creatingCategory {
		t.Fatal("expected uppercase C to open create-category dialog")
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if !m.creatingCategory {
		t.Fatal("expected lowercase c to open create-category dialog")
	}
}

func TestSearchEscLeavesInputWithoutCancelling(t *testing.T) {
	for _, v := range []view{viewRadioBrowse, viewPodcastSearch} {
		m, _, _ := newTestModel(t)
		m = activate(m, v)
		if v == viewRadioBrowse {
			m = updateModel(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			m.query.SetValue("abc")
		} else {
			m.podcastQuery.SetValue("abc")
		}

		m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
		if m.focus != focusList {
			t.Fatalf("%s: expected list focus after Esc, got %d", v, m.focus)
		}
		if v == viewRadioBrowse && m.query.Value() != "abc" {
			t.Fatalf("%s: expected query to remain unchanged", v)
		}
		if v == viewPodcastSearch && m.podcastQuery.Value() != "abc" {
			t.Fatalf("%s: expected query to remain unchanged", v)
		}
	}
}

func TestHintTextFits80Columns(t *testing.T) {
	m, _, _ := newTestModel(t)
	cases := []struct {
		view  view
		focus focusArea
	}{
		{viewRadioBrowse, focusList},
		{viewRadioBrowse, focusSearch},
		{viewRadioFavourites, focusList},
		{viewPodcastSearch, focusList},
		{viewPodcastSearch, focusSearch},
		{viewPodcastPreview, focusList},
		{viewPodcastSubscriptions, focusList},
		{viewPodcastEpisodes, focusList},
		{viewPodcastNewEpisodes, focusList},
		{viewPodcastContinueListening, focusList},
		{viewSettings, focusList},
		{viewRadioBrowse, focusSidebar},
	}
	for _, tc := range cases {
		m.view = tc.view
		m.focus = tc.focus
		if w := lipgloss.Width(m.hintText()); w > 80 {
			t.Errorf("%s focus %d: hint width %d exceeds 80: %q", tc.view, tc.focus, w, m.hintText())
		}
	}
}

func TestToastDoesNotReplaceHints(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.toast = "Saved to favourites"

	if hint := m.renderHintBar(1); !strings.Contains(hint, "Enter:") {
		t.Fatalf("expected navigation hints to remain visible, got %q", hint)
	}
	if header := m.renderHeader(2); !strings.Contains(header, "Saved to favourites") {
		t.Fatalf("expected toast in header, got %q", header)
	}
}

func TestHelpViewportFitsTerminalAndScrolls(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.openHelp()

	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 24 {
		t.Fatalf("expected help overlay height 24, got %d", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != 80 {
			t.Fatalf("help line %d has width %d, want 80", i, w)
		}
	}

	m = updateModel(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.helpViewport.YOffset == 0 {
		t.Fatal("expected Down to scroll help")
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEnd})
	if m.helpViewport.YOffset == 0 {
		t.Fatal("expected End to jump help to bottom")
	}
	m = updateModel(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.help {
		t.Fatal("expected Esc to close help")
	}
}

func TestFooterPlaybackHintTracksPauseState(t *testing.T) {
	m, _, _ := newTestModel(t)
	m.status.Media = player.Media{Name: "Episode", URL: "http://ep", IsPodcast: true}
	m.status.Playing = true
	m.status.Paused = false
	if footer := m.renderFooter(7); !strings.Contains(footer, "Space pause") {
		t.Fatalf("expected pause hint while playing, got %q", footer)
	}

	m.status.Paused = true
	if footer := m.renderFooter(7); !strings.Contains(footer, "Space resume") {
		t.Fatalf("expected resume hint while paused, got %q", footer)
	}
}
