package main

import (
	"embed"
	"fmt"
	"log"
	"os/exec"
	"runtime"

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
		Title:            "KeyRoute",
		Width:            1280,
		Height:           820,
		MinWidth:         900,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(248, 250, 252),
		URL:              "/",
	})

	// Native folder picker for the OpenCode project wizard.
	folderPicker = func() (string, error) {
		return wailsApp.Dialog.OpenFile().
			CanChooseDirectories(true).
			CanChooseFiles(false).
			CanCreateDirectories(true).
			SetTitle("Select project folder").
			PromptForSingleSelection()
	}
	openFolder = openFolderInFileManager

	// Native file pickers for encrypted backup export/import.
	backupSavePicker = func(defaultName string) (string, error) {
		return wailsApp.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
			Title:                "Export encrypted KeyRoute backup",
			Filename:             defaultName,
			CanCreateDirectories: true,
			Filters: []application.FileFilter{
				{DisplayName: "KeyRoute Backup", Pattern: "*.krbak"},
			},
		}).PromptForSingleSelection()
	}
	backupOpenPicker = func() (string, error) {
		return wailsApp.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
			Title:                "Import KeyRoute backup",
			CanChooseFiles:       true,
			CanChooseDirectories: false,
			Filters: []application.FileFilter{
				{DisplayName: "KeyRoute Backup", Pattern: "*.krbak"},
			},
		}).PromptForSingleSelection()
	}

	if err := wailsApp.Run(); err != nil {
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

// openFolderInFileManager reveals a folder using the platform's file manager.
func openFolderInFileManager(folder string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", folder)
	case "darwin":
		cmd = exec.Command("open", folder)
	default:
		cmd = exec.Command("xdg-open", folder)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open folder %s: %w", folder, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
