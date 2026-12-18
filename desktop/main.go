package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func chooseLibrary() (string, error) {
	return application.Get().Dialog.OpenFile().
		SetTitle("选择 EHV Organizer 整理库").
		CanChooseFiles(true).
		CanCreateDirectories(false).
		PromptForSingleSelection()
}

func choosePath(kind string) (string, error) {
	dialog := application.Get().Dialog
	dir := kind == "directory"
	return dialog.OpenFile().CanChooseDirectories(dir).CanChooseFiles(!dir).CanCreateDirectories(false).PromptForSingleSelection()
}

func main() {
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	books := library.NewDesktop(chooseLibrary, filepath.Join(configDir, "EHV Organizer", "desktop.yaml"))
	library.EnableDiagnostics(books)
	files := &library.Dialogs{Library: books, Pick: choosePath, OpenFolder: func(path string) error {
		return application.Get().Env.OpenFileManager(path, false)
	}, OpenURL: func(address string) error {
		return application.Get().Browser.OpenURL(address)
	}}
	app := application.New(application.Options{
		Name:           "EHV Organizer",
		SingleInstance: &application.SingleInstanceOptions{UniqueID: "com.github.ulleo.ehv-organizer"},
		Services: []application.Service{
			application.NewService(books),
			application.NewService(files),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	library.OnTaskProgress(books, func(p tasks.Progress) {
		app.Event.Emit("ehv:task-progress", p)
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "EHV Organizer",
		Width: 1120, Height: 760,
		MinWidth: 820, MinHeight: 520,
		URL: "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
