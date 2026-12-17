package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"wob/internal/app"
	"wob/internal/updater"
	"wob/internal/version"
)

func main() {
	mygo.App.SetName("Wob")
	mygo.App.SetVersion(version.AppVersion)

	if os.Getenv("MYGO_GENERATE") == "" {
		updater.CleanupPreviousBinary()
	}

	// When `mygo generate` runs with MYGO_GENERATE set, App.Run writes src/mygo.ts
	// and exits without opening windows. Avoid side effects before WhenReady.
	dataDir := resolveDataDir()
	mgr, err := app.NewManager(dataDir)
	if err != nil {
		log.Fatalf("initialize wob manager: %v", err)
	}

	mygo.BindAs("Translator", app.NewTranslatorService(mgr))
	mygo.BindAs("Settings", app.NewSettingsService(mgr))
	mygo.BindAs("History", app.NewHistoryService(mgr))
	mygo.BindAs("Updates", app.NewUpdatesService(mgr))
	mygo.BindWindowControls()

	if os.Getenv("MYGO_GENERATE") == "" {
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
		mygo.App.OnSecondInstance(func([]string, string) {
			go mgr.ShowMainWindow()
		})
		// Stay alive in the system tray even when all windows are hidden.
		mygo.App.OnWindowAllClosed(func() {})
		mygo.App.WhenReady(func() {
			mgr.InitDesktop()
		})
	}

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func resolveDataDir() string {
	if os.Getenv("MYGO_GENERATE") != "" {
		return filepath.Join(os.TempDir(), "wob-generate")
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "Wob")
	}
	return filepath.Join(".", ".wob-data")
}
