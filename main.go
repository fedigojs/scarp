package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/git"
	"scarp/internal/history"
	"scarp/internal/lsp"
	"scarp/internal/terminal"
	"scarp/internal/workspace"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

const eventMenuCommand = "menu:command"

func init() {
	application.RegisterEvent[workspace.FileChangeEvent](workspace.EventFSChange)
	application.RegisterEvent[string](eventMenuCommand)
	application.RegisterEvent[terminal.DataEvent](terminal.EventData)
	application.RegisterEvent[terminal.ExitEvent](terminal.EventExit)
	application.RegisterEvent[lsp.DiagnosticsEvent](lsp.EventDiagnostics)
	application.RegisterEvent[lsp.IndexProgressEvent](lsp.EventIndexProgress)
}

func main() {
	historyService := history.NewService()
	wsService := workspace.NewService(historyService)
	gitService := git.NewService()
	termService := terminal.NewService()
	lspService := lsp.NewService()

	// Optionally open a directory passed via CLI arg or SCARP_OPEN_DIR (used by `task dev` & `scarp .`).
	// Skip macOS LaunchServices flags like `-psn_0_12345`.
	initialDir := ""
	for _, arg := range os.Args[1:] {
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		initialDir = arg
		break
	}
	if initialDir == "" {
		initialDir = os.Getenv("SCARP_OPEN_DIR")
	}
	if initialDir != "" {
		if abs, err := filepath.Abs(initialDir); err == nil {
			if info, statErr := os.Stat(abs); statErr == nil {
				targetDir := abs
				if !info.IsDir() {
					targetDir = filepath.Dir(abs)
				}
				_, _ = wsService.OpenFolder(targetDir)
			}
		}
	}

	app := application.New(application.Options{
		Name:        "scarp",
		Description: "Fast Go + Svelte code editor with JetBrains-grade Git",
		Services: []application.Service{
			application.NewService(wsService),
			application.NewService(gitService),
			application.NewService(historyService),
			application.NewService(termService),
			application.NewService(lspService),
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
		termService.CloseAll()
		lspService.CloseAll()
	})

	app.Menu.SetApplicationMenu(buildMenu(app))

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "scarp",
		Width:     1400,
		Height:    880,
		MinWidth:  920,
		MinHeight: 580,
		Mac: application.MacWindow{
			Backdrop:                     application.MacBackdropNormal,
			Appearance:                   application.NSAppearanceNameDarkAqua,
			DisableEscapeExitsFullscreen: true,
			TitleBar: application.MacTitleBar{
				AppearsTransparent:   true,
				Hide:                 false,
				HideTitle:            true,
				FullSizeContent:      true,
				UseToolbar:           false,
				HideToolbarSeparator: true,
			},
		},
		BackgroundColour: application.NewRGB(14, 15, 18),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func buildMenu(app *application.App) *application.Menu {
	menu := app.Menu.New()

	menu.AddRole(application.AppMenu)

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

	menu.AddRole(application.EditMenu)

	viewMenu := menu.AddSubmenu("View")
	viewMenu.Add("Quick Open...").SetAccelerator("CmdOrCtrl+P").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "quick-open")
	})
	viewMenu.Add("Find in Project...").SetAccelerator("CmdOrCtrl+Shift+F").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "find-in-project")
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
	viewMenu.Add("Toggle Terminal").SetAccelerator("CmdOrCtrl+`").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-terminal")
	})
	viewMenu.AddSeparator()
	viewMenu.AddRole(application.ToggleFullscreen)

	gitMenu := menu.AddSubmenu("Git")
	gitMenu.Add("Commit...").SetAccelerator("CmdOrCtrl+K").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-commit")
	})
	gitMenu.Add("Git Log").SetAccelerator("CmdOrCtrl+9").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-log")
	})
	gitMenu.AddSeparator()
	gitMenu.Add("Fetch All").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-fetch")
	})
	gitMenu.Add("Pull").SetAccelerator("CmdOrCtrl+T").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-pull")
	})
	gitMenu.Add("Push").SetAccelerator("CmdOrCtrl+Shift+K").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-push")
	})

	menu.AddRole(application.WindowMenu)

	return menu
}
