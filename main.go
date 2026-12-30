package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	appsvc "sessiondock/internal/app"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in frontend/dist will be embedded into the binary.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	applyPlatformEnv()
	service := appsvc.NewService()

	app := application.New(application.Options{
		Name:        "SessionDock",
		Description: "按工程路径归类并恢复 Codex / Claude Code 会话",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "SessionDock",
		Width:            1280,
		Height:           820,
		BackgroundColour: application.NewRGB(15, 17, 23),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
