package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/store"
	"github.com/acoradd/otter/src/internal/version"
)

// The auto-update (docs/adr/0006-auto-update.md): Wails' updater downloads,
// checks the SHA-256 published with the release, swaps the app and
// restarts it; this file says where releases are and drives it.
const (
	// EventUpdateChanged carries the new UpdateState.
	EventUpdateChanged = "update.changed"

	updateRepository = "acoradd/otter"
	updateChecksums  = "SHA256SUMS.txt"
	settingUpdate    = "updateCheck" // "off" when automatic checks are off

	// The first automatic check runs at launch, then every 12 hours.
	updateFirstCheck time.Duration = 0
	updateEvery                    = 12 * time.Hour
)

// Error codes of the update.
const (
	CodeUpdateCheck          apperr.Code = "UPDATE_CHECK_FAILED"
	CodeUpdateInstall        apperr.Code = "UPDATE_INSTALL_FAILED"
	CodeUpdateNotInstallable apperr.Code = "UPDATE_NOT_INSTALLABLE"
	CodeUpdateDev            apperr.Code = "UPDATE_DEV_BUILD"
)

// Updater is what the update needs of Wails' updater (app.Updater).
type Updater interface {
	Check(ctx context.Context) (*updater.Release, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// UpdateInfo is a newer release.
type UpdateInfo struct {
	Version string `json:"version"`
	// Notes are the release notes, in Markdown.
	Notes string `json:"notes"`
	// URL is the release's page, to download it by hand.
	URL string `json:"url"`
	// Installable: Otter can replace itself. Not when installed where the
	// user cannot write (a .deb in /usr/bin): the package manager updates it.
	Installable bool `json:"installable"`
}

// UpdateState is what the frontend shows of the update.
type UpdateState struct {
	// Current is the running version, "dev" outside a release.
	Current string `json:"current"`
	// Dev: a build outside a release, which never updates.
	Dev bool `json:"dev"`
	// AutoCheck: look for a newer release at start and twice a day.
	AutoCheck bool `json:"autoCheck"`
	// Status is idle, checking, upToDate, available, installing or error.
	Status    string      `json:"status"`
	Available *UpdateInfo `json:"available"`
	// Error is the code of the last failure, with Status "error".
	Error string `json:"error"`
	// CheckedAt is when the last check ended, in Unix milliseconds (0: never).
	CheckedAt int64 `json:"checkedAt"`
}

// UpdateService looks for newer releases and installs them.
type UpdateService struct {
	db          *store.DB
	emit        func(string, any)
	now         func() time.Time
	updater     Updater // nil until use; never in a dev build
	installable func() bool

	mu    sync.Mutex
	state UpdateState
}

// NewUpdateService makes the service of a running version; use gives it
// Wails' updater, once the app exists. Until then, or in a dev build, it
// never updates.
func NewUpdateService(db *store.DB, emit func(string, any), now func() time.Time, current string, installable func() bool) *UpdateService {
	return &UpdateService{
		db: db, emit: emit, now: now, installable: installable,
		state: UpdateState{Current: current, Dev: true, Status: "idle"},
	}
}

// use gives the service Wails' updater (configured with releaseProvider).
func (s *UpdateService) use(u Updater) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updater = u
	s.state.Dev = s.state.Current == version.Dev || u == nil
}

func (s *UpdateService) dev() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Dev
}

// GetUpdateState returns where the update stands.
func (s *UpdateService) GetUpdateState(ctx context.Context) (UpdateState, error) {
	auto, err := s.autoCheck(ctx)
	if err != nil {
		return UpdateState{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	st.AutoCheck = auto
	return st, nil
}

// SetAutoCheck turns the automatic checks on or off.
func (s *UpdateService) SetAutoCheck(ctx context.Context, on bool) error {
	value := "on"
	if !on {
		value = "off"
	}
	if err := s.db.SetSetting(ctx, settingUpdate, value); err != nil {
		return err
	}
	s.changed(ctx)
	return nil
}

// CheckForUpdates asks GitHub for a newer release.
func (s *UpdateService) CheckForUpdates(ctx context.Context) (UpdateState, error) {
	if s.dev() {
		return s.GetUpdateState(ctx)
	}
	s.set(ctx, func(st *UpdateState) { st.Status, st.Error = "checking", "" })
	rel, err := s.updater.Check(ctx)
	if err != nil {
		slog.Warn("update check", "err", err)
		s.set(ctx, func(st *UpdateState) {
			st.Status, st.Error, st.CheckedAt = "error", string(CodeUpdateCheck), s.now().UnixMilli()
		})
		st, _ := s.GetUpdateState(ctx)
		return st, apperr.Wrap(CodeUpdateCheck, err)
	}
	s.set(ctx, func(st *UpdateState) {
		st.CheckedAt = s.now().UnixMilli()
		if rel == nil {
			st.Status, st.Available = "upToDate", nil
			return
		}
		url, _ := rel.Metadata["github.release.htmlURL"].(string)
		st.Status = "available"
		st.Available = &UpdateInfo{Version: rel.Version, Notes: rel.Notes, URL: url, Installable: s.installable()}
	})
	return s.GetUpdateState(ctx)
}

// InstallUpdate downloads the release found by the last check, checks its
// SHA-256, puts it in place of the app and restarts into it. Returns once
// the restart is under way: the app quits.
func (s *UpdateService) InstallUpdate(ctx context.Context) error {
	s.mu.Lock()
	available := s.state.Available
	s.mu.Unlock()
	switch {
	case s.dev():
		return apperr.New(CodeUpdateDev)
	case available == nil || !available.Installable:
		return apperr.New(CodeUpdateNotInstallable)
	}
	s.set(ctx, func(st *UpdateState) { st.Status, st.Error = "installing", "" })
	if err := s.updater.DownloadAndInstall(ctx); err != nil {
		return s.installFailed(ctx, err)
	}
	if err := s.updater.Restart(ctx); err != nil {
		return s.installFailed(ctx, err)
	}
	return nil
}

func (s *UpdateService) installFailed(ctx context.Context, err error) error {
	slog.Error("update install", "err", err)
	s.set(ctx, func(st *UpdateState) { st.Status, st.Error = "error", string(CodeUpdateInstall) })
	return apperr.Wrap(CodeUpdateInstall, err)
}

// Start runs the automatic checks, in the background, until ctx ends.
func (s *UpdateService) Start(ctx context.Context) {
	if s.dev() {
		return
	}
	go func() {
		wait := updateFirstCheck
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = updateEvery
			if on, err := s.autoCheck(ctx); err == nil && on {
				_, _ = s.CheckForUpdates(ctx) // failures show in the state
			}
		}
	}()
}

func (s *UpdateService) autoCheck(ctx context.Context) (bool, error) {
	v, _, err := s.db.Setting(ctx, settingUpdate)
	return v != "off", err
}

// set changes the state and tells the frontend.
func (s *UpdateService) set(ctx context.Context, change func(*UpdateState)) {
	s.mu.Lock()
	change(&s.state)
	s.mu.Unlock()
	s.changed(ctx)
}

func (s *UpdateService) changed(ctx context.Context) {
	if st, err := s.GetUpdateState(ctx); err == nil {
		s.emit(EventUpdateChanged, st)
	}
}

// --- Where releases are --------------------------------------------------

// releaseProvider finds releases on GitHub (tags vX.Y.Z) with Wails'
// provider, the file for this platform picked by name (docs/releasing.md).
func releaseProvider() (updater.Provider, error) {
	return newReleaseProvider("")
}

// newReleaseProvider reads releases from baseURL ("": api.github.com).
func newReleaseProvider(baseURL string) (updater.Provider, error) {
	p, err := github.New(github.Config{
		BaseURL:       baseURL,
		Repository:    updateRepository,
		ChecksumAsset: updateChecksums,
		AssetMatcher: func(req updater.CheckRequest, assets []github.ReleaseAsset) int {
			names := make([]string, len(assets))
			for i, a := range assets {
				names[i] = a.Name
			}
			return releaseAsset(req.Platform, req.Arch, names)
		},
	})
	if err != nil {
		return nil, err
	}
	return verified{p}, nil
}

// releaseAsset is the index of the file that updates this platform, -1 when
// the release has none: the Linux .tar.gz (not the .deb), the Windows
// portable .zip (not the installer), the macOS .zip of the app.
func releaseAsset(goos, goarch string, names []string) int {
	suffix := map[string]string{
		"linux":   "-linux-" + goarch + ".tar.gz",
		"windows": "-windows-" + goarch + "-portable.zip",
		"darwin":  "-macos-" + goarch + ".zip",
	}[goos]
	if suffix == "" {
		return -1
	}
	for i, n := range names {
		if strings.HasPrefix(n, "otter-desktop-") && strings.HasSuffix(n, suffix) {
			return i
		}
	}
	return -1
}

// errNotVerified: a release whose file has no SHA-256 in SHA256SUMS.txt.
var errNotVerified = errors.New("release without a SHA-256 for its file")

// verified refuses a release that cannot be checked: Wails' updater would
// install it unchecked, as no signing key is configured.
type verified struct{ updater.Provider }

func (v verified) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	rel, err := v.Provider.Check(ctx, req)
	if err != nil || rel == nil {
		return rel, err
	}
	if rel.Verification == nil || len(rel.Verification.Digest) == 0 {
		return nil, errNotVerified
	}
	return rel, nil
}

// --- Can Otter replace itself --------------------------------------------

// canReplaceSelf reports whether the user can write where the app is: the
// folder of the executable, or of the .app bundle on macOS.
func canReplaceSelf() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return false
	}
	return canWriteIn(filepath.Dir(appTarget(runtime.GOOS, exe)))
}

// appTarget is what an update replaces: the executable, or on macOS the
// .app bundle that holds it.
func appTarget(goos, exe string) string {
	if goos == "darwin" {
		for dir := exe; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if strings.HasSuffix(dir, ".app") {
				return dir
			}
		}
	}
	return exe
}

func canWriteIn(dir string) bool {
	f, err := os.CreateTemp(dir, ".otter-update-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	return os.Remove(name) == nil
}
