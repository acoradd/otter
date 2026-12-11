// Command desktop is the Otter desktop app: a Wails window around the Angular
// frontend, with the Go services it calls.
package main

import (
	"context"
	"embed"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/acoradd/otter/src/internal/secrets"
	"github.com/acoradd/otter/src/internal/store"
	"github.com/acoradd/otter/src/internal/version"
)

//go:embed all:frontend/dist
var assets embed.FS

// The app's icon (docs/design/logo.svg), for its windows and the task bar.
//
//go:embed build/appicon.png
var appIcon []byte

// MainWindowName names the only window.
const MainWindowName = "main"

func init() {
	application.RegisterEvent[Settings](EventSettingsChanged)
	application.RegisterEvent[int64](EventWorkspacesChanged)
	application.RegisterEvent[int64](EventEnvironmentChanged)
	application.RegisterEvent[TreeChange](EventTreeChanged)
	application.RegisterEvent[int64](EventRequestChanged)
	application.RegisterEvent[int64](EventFolderChanged)
	application.RegisterEvent[int64](EventRuntimeVarsChanged)
	application.RegisterEvent[int64](EventHistoryChanged)
	application.RegisterEvent[[]string](EventFilesDropped)
	application.RegisterEvent[UpdateState](EventUpdateChanged)
	application.RegisterEvent[BurstProgress](EventBurstProgress)
	application.RegisterEvent[SyncStatus](EventSyncStatus)
}

func main() {
	dataDir, err := appDataDir()
	if err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(context.Background(), filepath.Join(dataDir, store.FileName))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// Secret values are encrypted with a key kept in the OS keyring. Those
	// saved before Otter encrypted them are encrypted now, when it can.
	vault := secrets.NewVault(secrets.OSKeyring{})
	db.SetCipher(vault)
	if vault.Available() {
		if err := db.EncryptPlainSecrets(context.Background(), secrets.IsEncrypted); err != nil {
			slog.Error("encrypting secrets", "err", err)
		}
	}

	send := func(name string, data any) {
		if app := application.Get(); app != nil {
			app.Event.Emit(name, data)
		}
	}
	// A workspace synced with a folder follows every change (ADR 0008).
	syncer := NewSyncService(db, send, time.Now, nativeDialogs{})
	emit := func(name string, data any) {
		send(name, data)
		syncer.Notify(name, data)
	}

	previews := NewPreviewService(db, runtime.GOOS)
	updates := NewUpdateService(db, emit, time.Now, appInfo().Version, canReplaceSelf)

	app := application.New(application.Options{
		Name:        "Otter",
		Description: "Lightweight HTTP client for large collections",
		Icon:        appIcon,
		Services: []application.Service{
			service(NewAppService()),
			service(NewSettingsService(db, emit)),
			service(NewWorkspaceService(db, emit)),
			service(NewTreeService(db, emit)),
			service(NewEditorService(db, emit, nativeDialogs{})),
			service(previews),
			service(NewSendService(db, previews, emit, time.Now, nativeDialogs{})),
			service(NewImportService(db, emit, time.Now, nativeDialogs{}, fetchHTTP, vault.Available)),
			service(NewExportService(db, nativeDialogs{})),
			service(NewCodeService(previews, nativeDialogs{})),
			service(NewSearchService(db)),
			service(NewSecretsService(vault)),
			service(updates),
			service(syncer),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		MarshalError: marshalError,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	// The auto-update, in a release only: Wails' updater, driven by updates.
	if current := appInfo().Version; current != version.Dev {
		if provider, err := releaseProvider(); err != nil {
			slog.Error("update provider", "err", err)
		} else if err := app.Updater.Init(updater.Config{
			CurrentVersion: current,
			Providers:      []updater.Provider{provider},
			Window:         updater.WindowNone, // the app draws its own (frontend/src/app/update)
		}); err != nil {
			slog.Error("updater", "err", err)
		} else {
			updates.use(app.Updater)
			updates.Start(context.Background())
		}
	}

	syncer.Start(context.Background())

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      MainWindowName,
		Title:     "Otter",
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 600,
		// Matches the dark --color-bg token so there is no flash before
		// Angular renders; the light theme repaints at once.
		BackgroundColour: application.NewRGB(0x0F, 0x12, 0x16),
		URL:              "/",
		// The app's top bar is the title bar: frameless on Windows and Linux
		// (it draws its own window buttons), native traffic lights over it on
		// macOS. It drags the window and maximises on double-click.
		Frameless: runtime.GOOS != "darwin",
		// Files dropped on the app open the import (data-file-drop-target).
		EnableFileDrop: true,
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 40,
		},
	})

	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		emit(EventFilesDropped, e.Context().DroppedFiles())
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// service binds a service with our error marshaler: bound methods do not
// always pick up the app-level MarshalError, so it is set per service too.
func service[T any](instance *T) application.Service {
	return application.NewServiceWithOptions(instance, application.ServiceOptions{MarshalError: marshalError})
}

// appDataDir is where otter.db lives: the user config folder (%AppData% on
// Windows, ~/Library/Application Support on macOS, ~/.config on Linux).
func appDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Otter"), nil
}
