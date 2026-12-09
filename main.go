package main

import (
	"embed"
	"log"
	"os"

	"scarp/internal/workspace"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

const eventMenuCommand = "menu:command"

func init() {
	application.RegisterEvent[workspace.FileChangeEvent](workspace.EventFSChange)
	application.RegisterEvent[string](eventMenuCommand)
}

func main() {
	wsService := workspace.NewService()

	// Optionally open a directory passed via CLI arg or SCARP_OPEN_DIR (used by `task dev`).
	initialDir := ""
	if len(os.Args) > 1 {
		initialDir = os.Args[1]
	} else if envDir := os.Getenv("SCARP_OPEN_DIR"); envDir != "" {
		initialDir = envDir
	}
	if initialDir != "" {
		if info, err := os.Stat(initialDir); err == nil && info.IsDir() {
			_, _ = wsService.OpenFolder(initialDir)
		}
	}

	app := application.New(application.Options{
		Name:        "scarp",
		Description: "Fast Go + Svelte code editor with JetBrains-grade Git",
		Services: []application.Service{
			application.NewService(wsService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.OnShutdown(func() {
		wsService.Close()
	})

	app.Menu.SetApplicationMenu(buildMenu(app))

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "scarp",
		Width:     1360,
		Height:    860,
		MinWidth:  900,
		MinHeight: 560,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 38,
			Backdrop:                application.MacBackdropNormal,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(17, 18, 22),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func buildMenu(app *application.App) *application.Menu {
	menu := app.Menu.New()

	// App menu (macOS standard: About, Hide, Quit)
	menu.AddRole(application.AppMenu)

	// File menu
	fileMenu := menu.AddSubmenu("File")
	fileMenu.Add("Open Project...").SetAccelerator("CmdOrCtrl+O").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "open-folder")
	})
	fileMenu.Add("New File").SetAccelerator("CmdOrCtrl+N").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "new-file")
	})
	fileMenu.AddSeparator()
	fileMenu.Add("Save").SetAccelerator("CmdOrCtrl+S").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "save")
	})
	fileMenu.Add("Close Tab").SetAccelerator("CmdOrCtrl+W").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "close-tab")
	})
	fileMenu.Add("Close Project").SetAccelerator("CmdOrCtrl+Shift+W").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "close-project")
	})

	// Standard Edit menu (enables native macOS Cut/Copy/Paste/Undo/Redo/Select All in WKWebView)
	menu.AddRole(application.EditMenu)

	// View menu
	viewMenu := menu.AddSubmenu("View")
	viewMenu.Add("Quick Open...").SetAccelerator("CmdOrCtrl+P").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "quick-open")
	})
	viewMenu.AddSeparator()
	viewMenu.Add("Previous Project Tab").SetAccelerator("CmdOrCtrl+Shift+[").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "prev-project")
	})
	viewMenu.Add("Next Project Tab").SetAccelerator("CmdOrCtrl+Shift+]").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "next-project")
	})
	viewMenu.AddSeparator()
	viewMenu.Add("Toggle Sidebar").SetAccelerator("CmdOrCtrl+B").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-sidebar")
	})
	viewMenu.Add("Toggle Bottom Panel").SetAccelerator("CmdOrCtrl+J").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-bottom")
	})
	viewMenu.AddSeparator()
	viewMenu.AddRole(application.ToggleFullscreen)

	// Window menu
	menu.AddRole(application.WindowMenu)

	return menu
}
