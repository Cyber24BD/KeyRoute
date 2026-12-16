package main

import (
	"embed"
	"fmt"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"

	"keyroute/internal/app"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	rt, err := app.Start(app.Config{})
	if err != nil {
		log.Fatal(err)
	}
	defer rt.Close()

	// Start the local OpenAI-compatible endpoint before the window opens so the
	// UI always sees a live service.
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- rt.Server.Start()
	}()
	log.Printf("KeyRoute %s", app.Version)
	log.Printf("Local endpoint: %s/v1", rt.Server.BaseURL())
	log.Printf("Data directory: %s", rt.Paths.DataDir)

	application.RegisterEvent[string]("server-error")

	wailsApp := application.New(application.Options{
		Name:        "KeyRoute",
		Description: "Local API Key & Response Manager",
		Services: []application.Service{
			application.NewService(NewAppService(rt)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: func() {
			_ = rt.Close()
		},
	})

	wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "KeyRoute",
		Width:     1280,
		Height:    820,
		MinWidth:  900,
		MinHeight: 600,
		BackgroundColour: application.NewRGB(248, 250, 252),
		URL:       "/",
	})

	err = wailsApp.Run()
	if err != nil {
		fmt.Println("Error:", err)
	}
	select {
	case err := <-serverErr:
		if err != nil {
			log.Printf("server error: %v", err)
		}
	default:
	}
}
