package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func TestReleaseAsset(t *testing.T) {
	names := []string{
		"otter-desktop-1.1.0-linux-amd64.deb",
		"otter-desktop-1.1.0-linux-amd64.tar.gz",
		"otter-desktop-1.1.0-macos-arm64.zip",
		"otter-desktop-1.1.0-windows-amd64-portable.zip",
		"otter-desktop-1.1.0-windows-amd64-setup.exe",
		"SHA256SUMS.txt",
	}
	for _, tt := range []struct {
		goos, goarch string
		want         int
	}{
		{"linux", "amd64", 1},   // the binary, not the .deb
		{"darwin", "arm64", 2},  // the app, named macos
		{"windows", "amd64", 3}, // the portable zip, not the installer
		{"linux", "arm64", -1},
		{"darwin", "amd64", -1},
		{"freebsd", "amd64", -1},
	} {
		if got := releaseAsset(tt.goos, tt.goarch, names); got != tt.want {
			t.Errorf("releaseAsset(%s, %s) = %d, want %d", tt.goos, tt.goarch, got, tt.want)
		}
	}
}

func TestAppTarget(t *testing.T) {
	if got := appTarget("darwin", "/Applications/otter.app/Contents/MacOS/otter"); got != "/Applications/otter.app" {
		t.Errorf("macOS: %s", got)
	}
	if got := appTarget("linux", "/home/me/bin/otter"); got != "/home/me/bin/otter" {
		t.Errorf("linux: %s", got)
	}
	dir := t.TempDir()
	if !canWriteIn(dir) || canWriteIn(filepath.Join(dir, "missing")) {
		t.Error("canWriteIn")
	}
}

// fakeRelease serves a GitHub release of version v for linux-amd64, with
// SHA256SUMS.txt unless sums is false.
func fakeRelease(t *testing.T, v string, binary []byte, sums bool) *httptest.Server {
	t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "otter", Mode: 0o755, Size: int64(len(binary))})
	tw.Write(binary)
	tw.Close()
	gz.Close()
	name := "otter-desktop-" + v + "-linux-amd64.tar.gz"
	sum := sha256.Sum256(archive.Bytes())
	checksums := hex.EncodeToString(sum[:]) + "  " + name + "\n"

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/acoradd/otter/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		assets := []map[string]any{
			{"id": 1, "name": "otter-desktop-" + v + "-linux-amd64.deb", "size": 3, "url": srv.URL + "/deb"},
			{"id": 2, "name": name, "size": archive.Len(), "url": srv.URL + "/tgz"},
		}
		if sums {
			assets = append(assets, map[string]any{"id": 3, "name": "SHA256SUMS.txt", "size": len(checksums), "url": srv.URL + "/sums"})
		}
		json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v" + v, "name": "Otter desktop " + v, "body": "## Features\n- faster",
			"html_url": "https://github.com/acoradd/otter/releases/tag/v" + v, "assets": assets,
		})
	})
	mux.HandleFunc("/tgz", func(w http.ResponseWriter, r *http.Request) { w.Write(archive.Bytes()) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, checksums) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestReleaseProvider(t *testing.T) {
	srv := fakeRelease(t, "1.1.0", []byte("new otter"), true)
	p := must(newReleaseProvider(srv.URL))
	req := updater.CheckRequest{CurrentVersion: "1.0.0", Platform: "linux", Arch: "amd64"}

	rel := must(p.Check(ctx, req))
	if rel == nil || rel.Version != "1.1.0" || rel.Artifact.Filename != "otter-desktop-1.1.0-linux-amd64.tar.gz" ||
		rel.Verification == nil || rel.Verification.DigestAlgo != "sha256" || rel.Metadata["github.release.htmlURL"] != "https://github.com/acoradd/otter/releases/tag/v1.1.0" {
		t.Fatalf("release = %+v", rel)
	}
	var got bytes.Buffer
	if err := p.Download(ctx, rel, &got, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(got.Bytes()); !bytes.Equal(sum[:], rel.Verification.Digest) {
		t.Error("the download does not match its SHA-256")
	}

	// Up to date, or newer: nothing.
	for _, current := range []string{"1.1.0", "2.0.0"} {
		req.CurrentVersion = current
		if rel, err := p.Check(ctx, req); rel != nil || err != nil {
			t.Errorf("%s: %+v, %v", current, rel, err)
		}
	}
	// No file for this platform: an error, not an update.
	req.CurrentVersion, req.Platform = "1.0.0", "freebsd"
	if _, err := p.Check(ctx, req); err == nil {
		t.Error("freebsd")
	}
}

func TestReleaseWithoutChecksumIsRefused(t *testing.T) {
	srv := fakeRelease(t, "1.1.0", []byte("new otter"), false)
	p := must(newReleaseProvider(srv.URL))
	_, err := p.Check(ctx, updater.CheckRequest{CurrentVersion: "1.0.0", Platform: "linux", Arch: "amd64"})
	if !errors.Is(err, errNotVerified) {
		t.Fatalf("err = %v: a release that cannot be checked must not install", err)
	}
}

// fakeUpdater stands for Wails' updater.
type fakeUpdater struct {
	release              *updater.Release
	checkErr, installErr error
	calls                []string
}

func (f *fakeUpdater) Check(context.Context) (*updater.Release, error) {
	f.calls = append(f.calls, "check")
	return f.release, f.checkErr
}

func (f *fakeUpdater) DownloadAndInstall(context.Context) error {
	f.calls = append(f.calls, "install")
	return f.installErr
}

func (f *fakeUpdater) Restart(context.Context) error {
	f.calls = append(f.calls, "restart")
	return nil
}

func newUpdates(t *testing.T, current string, u Updater, installable bool) (*UpdateService, *emitted) {
	t.Helper()
	rec := &emitted{}
	clock := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	s := NewUpdateService(openDB(t), rec.emit, func() time.Time { return clock }, current, func() bool { return installable })
	s.use(u)
	return s, rec
}

func TestUpdateService(t *testing.T) {
	rel := &updater.Release{Version: "1.1.0", Notes: "- faster", Metadata: map[string]any{"github.release.htmlURL": "https://x/v1.1.0"}}
	fake := &fakeUpdater{release: rel}
	s, rec := newUpdates(t, "1.0.0", fake, true)

	st := must(s.GetUpdateState(ctx))
	if st.Dev || !st.AutoCheck || st.Status != "idle" || st.Current != "1.0.0" {
		t.Fatalf("start = %+v", st)
	}
	st = must(s.CheckForUpdates(ctx))
	want := &UpdateInfo{Version: "1.1.0", Notes: "- faster", URL: "https://x/v1.1.0", Installable: true}
	if st.Status != "available" || !reflect.DeepEqual(st.Available, want) || st.CheckedAt == 0 {
		t.Fatalf("after check = %+v", st)
	}
	if last := rec.events[len(rec.events)-1]; last.Name != EventUpdateChanged {
		t.Errorf("event = %+v", last)
	}

	if err := s.InstallUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fake.calls, []string{"check", "install", "restart"}) {
		t.Errorf("calls = %v", fake.calls)
	}

	// Automatic checks can be turned off.
	if err := s.SetAutoCheck(ctx, false); err != nil {
		t.Fatal(err)
	}
	if st := must(s.GetUpdateState(ctx)); st.AutoCheck {
		t.Error("auto check still on")
	}
}

func TestUpdateServiceFailures(t *testing.T) {
	fake := &fakeUpdater{checkErr: errors.New("offline")}
	s, _ := newUpdates(t, "1.0.0", fake, true)
	st, err := s.CheckForUpdates(ctx)
	wantCode(t, err, CodeUpdateCheck)
	if st.Status != "error" || st.Error != string(CodeUpdateCheck) {
		t.Errorf("state = %+v", st)
	}
	// Nothing found: nothing to install.
	wantCode(t, s.InstallUpdate(ctx), CodeUpdateNotInstallable)

	fake.checkErr, fake.release = nil, &updater.Release{Version: "1.1.0"}
	must(s.CheckForUpdates(ctx))
	fake.installErr = errors.New("checksum mismatch")
	wantCode(t, s.InstallUpdate(ctx), CodeUpdateInstall)
	if st := must(s.GetUpdateState(ctx)); st.Status != "error" || st.Available == nil {
		t.Errorf("after a failed install, the update stays on offer: %+v", st)
	}

	// Installed where the user cannot write: offered, not installed.
	ro, _ := newUpdates(t, "1.0.0", &fakeUpdater{release: &updater.Release{Version: "1.1.0"}}, false)
	if st := must(ro.CheckForUpdates(ctx)); st.Available == nil || st.Available.Installable {
		t.Errorf("read-only = %+v", st.Available)
	}
	wantCode(t, ro.InstallUpdate(ctx), CodeUpdateNotInstallable)

	// Up to date.
	upToDate, _ := newUpdates(t, "1.1.0", &fakeUpdater{}, true)
	if st := must(upToDate.CheckForUpdates(ctx)); st.Status != "upToDate" || st.Available != nil {
		t.Errorf("up to date = %+v", st)
	}
}

func TestDevBuildNeverUpdates(t *testing.T) {
	fake := &fakeUpdater{release: &updater.Release{Version: "1.1.0"}}
	s, _ := newUpdates(t, "dev", fake, true)
	if st := must(s.CheckForUpdates(ctx)); !st.Dev || st.Status != "idle" {
		t.Errorf("dev = %+v", st)
	}
	wantCode(t, s.InstallUpdate(ctx), CodeUpdateDev)
	if len(fake.calls) != 0 {
		t.Errorf("calls = %v", fake.calls)
	}
	// Not given an updater (it failed to start): the same.
	none := NewUpdateService(openDB(t), func(string, any) {}, time.Now, "1.0.0", func() bool { return true })
	if st := must(none.GetUpdateState(ctx)); !st.Dev {
		t.Errorf("no updater = %+v", st)
	}
}

// testHost stands for the Wails app around the real updater.
type testHost struct{ events []string }

func (h *testHost) Emit(name string, _ ...any) bool                       { h.events = append(h.events, name); return true }
func (h *testHost) OnEvent(string, func(any)) func()                      { return func() {} }
func (h *testHost) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (h *testHost) Quit()                                                 {}

// TestWailsUpdaterInstallsARelease runs Wails' updater on our provider, up
// to the restart: found, downloaded, checked, the binary unpacked.
func TestWailsUpdaterInstallsARelease(t *testing.T) {
	srv := fakeRelease(t, "1.1.0", []byte("new otter"), true)
	p := must(newReleaseProvider(srv.URL))
	host := &testHost{}
	u := updater.New(host)
	if err := u.Init(updater.Config{CurrentVersion: "1.0.0", Providers: []updater.Provider{p}, Window: updater.WindowNone, Platform: "linux", Arch: "amd64"}); err != nil {
		t.Fatal(err)
	}
	s := NewUpdateService(openDB(t), func(string, any) {}, time.Now, "1.0.0", func() bool { return true })
	s.use(updateOnly{u})

	st := must(s.CheckForUpdates(ctx))
	if st.Available == nil || st.Available.Version != "1.1.0" {
		t.Fatalf("state = %+v", st)
	}
	if err := s.InstallUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	staged := u.DownloadedPath()
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(staged)) })
	if filepath.Base(staged) != "otter" {
		t.Fatalf("staged %s: the binary out of the archive", staged)
	}
	if b, _ := os.ReadFile(staged); string(b) != "new otter" {
		t.Errorf("staged = %q", b)
	}
}

// updateOnly runs the real updater without restarting the test.
type updateOnly struct{ *updater.Updater }

func (updateOnly) Restart(context.Context) error { return nil }
