package main

import (
	"embed"
	"log"

	"github.com/ulleo/ehv-organizer/desktop/internal/library"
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

func main() {
	app := application.New(application.Options{
		Name: "EHV Organizer",
		Services: []application.Service{
			application.NewService(library.New(chooseLibrary)),
		},
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
		Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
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
