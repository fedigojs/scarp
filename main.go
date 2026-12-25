package main

import (
	"context"
	"embed"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"scarp/internal/appearance"
	"scarp/internal/applog"
	"scarp/internal/ci"
	"scarp/internal/database"
	"scarp/internal/debug"
	"scarp/internal/defaultapp"
	"scarp/internal/diag"
	"scarp/internal/git"
	"scarp/internal/gitaccounts"
	"scarp/internal/history"
	"scarp/internal/httpclient"
	"scarp/internal/lifecycle"
	"scarp/internal/lsp"
	"scarp/internal/mcpserver"
	"scarp/internal/memwatch"
	"scarp/internal/openwith"
	"scarp/internal/pathpick"
	"scarp/internal/ports"
	"scarp/internal/preview"
	"scarp/internal/profiler"
	"scarp/internal/remote"
	"scarp/internal/runconfig"
	"scarp/internal/shellenv"
	"scarp/internal/terminal"
	"scarp/internal/testrunner"
	"scarp/internal/tools"
	"scarp/internal/toolwindow"
	"scarp/internal/trust"
	"scarp/internal/updater"
	"scarp/internal/workspace"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

//go:embed build/trayicon.png
var trayIcon []byte

const (
	eventMenuCommand = "menu:command"
	eventFocusLost   = "app:focus-lost"
	// eventSettingsChanged tells every window that settings were saved (settingsChangedEvent).
	eventSettingsChanged = "settings:changed"
	// eventFullscreen tells the main window it is entering (true) or leaving (false)
	// full screen, where macOS hides the traffic lights the title bar leaves room for.
	eventFullscreen = "window:fullscreen"
)

func init() {
	application.RegisterEvent[workspace.FileChangeEvent](workspace.EventFSChange)
	application.RegisterEvent[string](eventMenuCommand)
	application.RegisterEvent[memoryPressureEvent](eventMemoryPressure)
	application.RegisterEvent[string](eventFocusLost)
	application.RegisterEvent[bool](eventFullscreen)
	application.RegisterEvent[terminal.DataEvent](terminal.EventData)
	application.RegisterEvent[terminal.ExitEvent](terminal.EventExit)
	application.RegisterEvent[ci.LogEvent](ci.EventLog)
	application.RegisterEvent[lsp.DiagnosticsEvent](lsp.EventDiagnostics)
	application.RegisterEvent[lsp.IndexProgressEvent](lsp.EventIndexProgress)
	application.RegisterEvent[lsp.ServerStatusEvent](lsp.EventServerStatus)
	application.RegisterEvent[lsp.ConfigChangedEvent](lsp.EventConfigChanged)
	application.RegisterEvent[remote.DockerLogEvent](remote.EventDockerLog)
	application.RegisterEvent[remote.HelperStatus](remote.EventHelperStatus)
	application.RegisterEvent[remote.RemoteFSChangeEvent](remote.EventRemoteFSChange)
	application.RegisterEvent[remote.AuthPrompt](remote.EventAuthPrompt)
	application.RegisterEvent[string](remote.EventAuthPromptDone)
	application.RegisterEvent[tools.ToolProgressEvent](tools.EventProgress)
	application.RegisterEvent[updater.UpdateProgressEvent](updater.EventProgress)
	application.RegisterEvent[testrunner.TestEvent](testrunner.EventTest)
	application.RegisterEvent[debug.DebugEvent](debug.EventDebug)
	application.RegisterEvent[git.ProgressEvent](git.EventProgress)
	application.RegisterEvent[mcpserver.Activity](mcpserver.EventActivity)
}

func main() {
	// ssh started us as its askpass program: forward the prompt to the running Scarp and exit
	// before any app setup.
	if remote.AskpassRequested() {
		os.Exit(remote.AskpassMain(os.Args[1:]))
	}
	// An AI client started us as its MCP server: pass its questions to the running Scarp.
	if mcpserver.BridgeRequested(os.Args[1:]) {
		os.Exit(mcpserver.BridgeMain(updater.NewService().GetCurrentVersion()))
	}
	appLog := startLogging()
	memGuard := newMemoryGuard()
	memGuard.apply(0, false)
	startPprofServer()
	// GUI launches get a minimal PATH; load the login shell's PATH while the
	// services start so git hooks, terminals and run configs find user tools.
	// With the PATH saved by the last run, the window does not wait for the shell.
	shellEnvReady, shellPathCached := shellenv.Start(shellenv.CacheFile(), 3*time.Second)

	historyService := history.NewService()
	// Apply Local History retention in the background so old autosave snapshots don't pile up.
	go historyService.PruneAll()
	wsService := workspace.NewService(historyService)
	if cfg, err := wsService.GetSettings(); err == nil {
		applyLogging(appLog, cfg.DiagnosticLogging)
		memGuard.apply(cfg.MemoryLimitMB, cfg.MemoryPressureNotify)
		applyGitPreferences(*cfg)
	} else {
		applyLogging(appLog, true)
	}
	var mcpService *mcpserver.Service // made below, from other services
	workspace.SetSettingsObserver(func(cfg workspace.AppSettings, origin string) {
		applyLogging(appLog, cfg.DiagnosticLogging)
		menuBarIcon.apply(!cfg.HideMenuBarIcon)
		memGuard.apply(cfg.MemoryLimitMB, cfg.MemoryPressureNotify)
		applyGitPreferences(cfg)
		if mcpService != nil {
			mcpserver.SetEnabled(mcpService, cfg.MCPServer)
		}
		// Every window keeps its own copy of the settings (the main one and tool windows).
		if app := application.Get(); app != nil {
			app.Event.Emit(eventSettingsChanged, settingsChangedEvent{Origin: origin, Settings: cfg})
		}
	})
	logStartup()
	gitService := git.NewService()
	termService := terminal.NewService()
	terminal.SetShellPreference(termService, func() string {
		cfg, err := wsService.GetSettings()
		if err != nil {
			return ""
		}
		return cfg.TerminalShell
	})
	terminal.SetCommandBlocks(termService, func() bool {
		cfg, err := wsService.GetSettings()
		return err != nil || cfg.TerminalCommandBlocks
	})
	lspService := lsp.NewService()
	workspace.SetLanguageResolver(lsp.NewLanguageResolver(lspService))
	toolsService := tools.NewService(func(_ string, languages []string, _ bool) {
		lspService.StopLanguageServers(languages)
	})
	remoteService := remote.NewService()
	lsp.SetRemoteTransport(lspService, remote.NewLSPTransport(remoteService))
	diagService := diag.NewService(wsService, lspService, historyService, termService, toolsService)
	memWatch := memwatch.New(memGuard.onPressure)
	diag.SetGoMemoryStatus(memWatch.Status)
	updaterService := updater.NewService()
	testRunnerService := testrunner.NewService()
	debugService := debug.NewService()
	profilerService := profiler.NewService()
	previewService := preview.NewService(wsService)
	trustService := trust.Shared()
	gitAccountsService := gitaccounts.Shared()
	// Scarp alone decides who commits and pushes: no silent fallback to system credentials.
	gitaccounts.SetEnforced(true)
	runConfigService := runconfig.NewService()
	httpClientService := httpclient.NewService()
	lifecycleService := lifecycle.NewService(termService)
	toolWindowService := toolwindow.NewService(toolwindow.DefaultFramesPath())
	// The main window opens where it was last time (on the same monitor), see mainwindow.go.
	mainPlace := toolwindow.NewMainPlace(toolwindow.DefaultMainPlacePath())
	databaseService := database.NewService()
	pathPickService := pathpick.NewService()
	appearanceService := appearance.NewService()
	portsService := ports.NewService(portSessions(termService), localContainers)
	ciService := ci.NewService()
	mcpService = mcpserver.NewService(mcpserver.DefaultDir(), mcpDeps(wsService, gitService, ciService))
	if cfg, err := wsService.GetSettings(); err == nil {
		mcpserver.SetEnabled(mcpService, cfg.MCPServer)
	}
	// The UI: built in, or a newer one a frontend-only update installed (see wireLiveFrontend).
	frontendAssets := updater.NewFrontendAssets(assets)
	logService := applog.NewService(appLog, updaterService.GetCurrentVersion)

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
	// A file (`scarp config.json`) goes where a file opened from Finder goes (openwith), a
	// folder opens as a project.
	openWithService := openwith.NewService()
	defaultAppService := defaultapp.NewService()
	// Windows: keep Scarp registered under "Open with" and in Settings > Default apps (per
	// user, also for the portable zip or a moved exe). Nothing to do on macOS (Info.plist).
	go func() {
		if err := defaultapp.Register(defaultAppService); err != nil {
			applog.Warn("start", "could not register Scarp for its file types", "error", err)
		}
	}()
	if initialDir != "" {
		if abs, err := filepath.Abs(initialDir); err == nil {
			if info, statErr := os.Stat(abs); statErr == nil {
				if info.IsDir() {
					_, _ = wsService.OpenFolder(abs)
				} else {
					openwith.Push(openWithService, abs)
				}
			}
		}
	}

	app := application.New(application.Options{
		Name:        "Scarp",
		Description: "Fast Go + Svelte native code editor & IDE with built-in Git",
		Icon:        appIcon,
		Linux: application.LinuxOptions{
			// On Wayland this is the window's app_id. Launchers, docks and bars look up the
			// .desktop file of that name for the icon, so the two must match.
			ApplicationID: linuxAppID,
		},
		Services: []application.Service{
			application.NewService(wsService),
			application.NewService(gitService),
			application.NewService(historyService),
			application.NewService(termService),
			application.NewService(lspService),
			application.NewService(toolsService),
			application.NewService(remoteService),
			application.NewService(diagService),
			application.NewService(updaterService),
			application.NewService(testRunnerService),
			application.NewService(debugService),
			application.NewService(profilerService),
			application.NewService(previewService),
			application.NewService(trustService),
			application.NewService(gitAccountsService),
			application.NewService(runConfigService),
			application.NewService(httpClientService),
			application.NewService(lifecycleService),
			application.NewService(databaseService),
			application.NewService(pathPickService),
			application.NewService(appearanceService),
			application.NewService(portsService),
			application.NewService(ciService),
			application.NewService(mcpService),
			application.NewService(logService),
			application.NewService(toolWindowService),
			application.NewService(openWithService),
			application.NewService(defaultAppService),
		},
		// Windows starts a new process for every file opened from Explorer: it hands the file
		// to the running Scarp and quits. macOS sends files to the running app by itself.
		SingleInstance: singleInstanceOptions(openWithService, func() { go toolWindowService.FocusMain() }),
		Logger:         appSlogLogger(),
		PanicHandler:   logPanic,
		Assets: application.AssetOptions{
			Handler: func() http.Handler {
				staticHandler := frontendAssets
				mediaHandler := preview.MediaHandler(previewService)
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/__scarp_media__" {
						mediaHandler.ServeHTTP(w, r)
						return
					}
					staticHandler.ServeHTTP(w, r)
				})
			}(),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// Cmd+Q / Dock "Quit": hold the quit while terminals still run something and let the
		// UI confirm (it then calls LifecycleService.ConfirmQuit).
		ShouldQuit: func() bool {
			if !lifecycle.AllowQuit(lifecycleService) {
				return false
			}
			// Tool windows close with the app; they must not try to dock their tools back.
			toolwindow.CloseAllForQuit(toolWindowService)
			return true
		},
	})
	git.SetProgressEmitter(func(ev git.ProgressEvent) { app.Event.Emit(git.EventProgress, ev) })
	// History-changing git commands go to git.log (turned on/off with the other logs in applyLogging).
	// Quit from the UI (after the confirmation): tool windows first, so their places are saved.
	lifecycle.SetHooks(lifecycleService, func() {
		toolwindow.CloseAllForQuit(toolWindowService)
		app.Quit()
	}, lifecycle.Emitter())
	lifecycle.SetOnCancel(lifecycleService, func() { updater.CancelRelaunch(updaterService) })
	updater.SetLiveFrontend(updaterService, updater.LiveFrontendConfig{
		Assets: frontendAssets,
		Dir:    updater.DefaultFrontendDir(),
		Enabled: func() bool {
			cfg, err := wsService.GetSettings()
			return err == nil && cfg.LiveFrontendUpdates
		},
		// The new UI starts from scratch: what only the old one knew about goes first.
		Reload: func() {
			testRunnerService.StopTestRun()
			debugService.StopDebug()
			profilerService.StopProfile()
			termService.CloseAll()
			for _, w := range app.Window.GetAll() {
				w.ForceReload()
			}
		},
	})
	// Asynchronously: AllowQuit can run on the UI thread, which FocusMain's window calls need.
	lifecycle.SetFocusMain(lifecycleService, func() { go toolWindowService.FocusMain() })

	// Whether Scarp is the frontmost app; macOS reports it (elsewhere it stays true).
	var appActive atomic.Bool
	appActive.Store(true)
	app.Event.OnApplicationEvent(events.Mac.ApplicationDidBecomeActive, func(_ *application.ApplicationEvent) {
		appActive.Store(true)
	})
	app.Event.OnApplicationEvent(events.Mac.ApplicationDidResignActive, func(_ *application.ApplicationEvent) {
		appActive.Store(false)
	})

	// Files opened from Finder ("Open With", double click once Scarp is the default, the Dock
	// icon). On a cold start they arrive before the UI and wait in openwith's queue.
	openwith.SetHooks(openWithService, openwith.Emitter(), func() { go toolWindowService.FocusMain() })
	app.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		openwith.Push(openWithService, e.Context().Filename())
	})

	watchdogCtx, stopWatchdog := context.WithCancel(context.Background())
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		go watchMainThread(watchdogCtx, appActive.Load)
	})

	app.OnShutdown(func() {
		stopWatchdog()
		toolwindow.MarkQuitting(toolWindowService)
		mainPlace.Flush()
		applog.Info("start", "Scarp quitting")
		testRunnerService.StopTestRun()
		debugService.StopDebug()
		profilerService.StopProfile()
		mcpserver.SetEnabled(mcpService, false)
		wsService.Close()
		termService.CloseAll()
		lspService.CloseAll()
		remoteService.CloseAll()
		databaseService.CloseAll()
		appLog.Flush()
		updater.RelaunchOnShutdown(updaterService)
	})

	app.Menu.SetApplicationMenu(buildMenu(app))

	// Native macOS app deactivation / hide hooks -> guaranteed background Autosave on focus change!
	app.Event.OnApplicationEvent(events.Mac.ApplicationDidResignActive, func(_ *application.ApplicationEvent) {
		app.Event.Emit(eventFocusLost, "app-resign")
	})
	app.Event.OnApplicationEvent(events.Mac.ApplicationWillHide, func(_ *application.ApplicationEvent) {
		app.Event.Emit(eventFocusLost, "app-hide")
	})

	mainW, mainH, mainHidden := mainWindowSize(mainPlace)
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "scarp",
		Width:     mainW,
		Height:    mainH,
		MinWidth:  mainMinWidth,
		MinHeight: mainMinHeight,
		Hidden:    mainHidden,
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

	win.OnWindowEvent(events.Common.WindowLostFocus, func(_ *application.WindowEvent) {
		app.Event.Emit(eventFocusLost, "window-blur")
	})
	win.OnWindowEvent(events.Common.WindowMinimise, func(_ *application.WindowEvent) {
		app.Event.Emit(eventFocusLost, "window-minimize")
	})
	// "Will", not "Did": the traffic lights go away as the animation starts, and come back
	// as it ends, so the title bar must make room before they reappear.
	win.OnWindowEvent(events.Mac.WindowWillEnterFullScreen, func(_ *application.WindowEvent) {
		app.Event.Emit(eventFullscreen, true)
	})
	win.OnWindowEvent(events.Mac.WindowWillExitFullScreen, func(_ *application.WindowEvent) {
		app.Event.Emit(eventFullscreen, false)
	})
	placeMainWindow(app, win, mainPlace, mainHidden)
	toolwindow.SetPlatform(toolWindowService, &wailsToolWindows{app: app, main: win})
	// Closing the main window quits the app: same confirmation as Cmd+Q. Tool windows (a
	// terminal on another monitor) close with it.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !lifecycle.AllowQuit(lifecycleService) {
			e.Cancel()
			return
		}
		mainPlace.Flush()
		go toolwindow.CloseAllForQuit(toolWindowService)
	})
	win.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		app.Event.Emit(eventFocusLost, "window-closing")
	})

	// macOS Menu Bar / System Tray icon with Scarp folded-S template mark
	focusMainWindow := func() {
		if win.IsMinimised() {
			win.UnMinimise()
		}
		win.Show()
		win.Focus()
	}
	trayMenu := app.Menu.New()
	trayMenu.Add("Show Scarp").OnClick(func(_ *application.Context) {
		focusMainWindow()
	})
	trayMenu.Add("Open Project...").OnClick(func(_ *application.Context) {
		focusMainWindow()
		app.Event.Emit(eventMenuCommand, "open-folder")
	})
	trayMenu.Add("Settings...").OnClick(func(_ *application.Context) {
		focusMainWindow()
		app.Event.Emit(eventMenuCommand, "settings")
	})
	trayMenu.Add("Check for Updates...").OnClick(func(_ *application.Context) {
		focusMainWindow()
		app.Event.Emit(eventMenuCommand, "check-updates")
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Quit Scarp").OnClick(func(_ *application.Context) {
		if lifecycle.AllowQuit(lifecycleService) {
			toolwindow.CloseAllForQuit(toolWindowService)
			app.Quit()
			return
		}
		focusMainWindow()
	})
	menuBarIcon.setFactory(func() menuBarTray {
		tray := app.SystemTray.New()
		tray.SetTemplateIcon(trayIcon)
		tray.SetTooltip("Scarp")
		tray.SetMenu(trayMenu)
		return tray
	})
	if cfg, err := wsService.GetSettings(); err == nil {
		menuBarIcon.apply(!cfg.HideMenuBarIcon)
	} else {
		menuBarIcon.apply(true)
	}

	if !shellPathCached {
		<-shellEnvReady
	}
	memGuard.mu.Lock()
	memGuard.emit = func(name string, data any) { app.Event.Emit(name, data) }
	memGuard.mu.Unlock()
	memWatch.Start()
	if err := app.Run(); err != nil {
		applog.Error("start", "app stopped with an error", "error", err)
		appLog.Flush()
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
	fileMenu.Add("Save All").SetAccelerator("CmdOrCtrl+Alt+S").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "save-all")
	})
	fileMenu.Add("Settings...").SetAccelerator("CmdOrCtrl+,").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "settings")
	})
	fileMenu.Add("Check for Updates...").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "check-updates")
	})
	fileMenu.AddSeparator()
	fileMenu.Add("Close Tab").SetAccelerator("CmdOrCtrl+W").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "close-tab")
	})
	fileMenu.Add("Close Project").SetAccelerator("CmdOrCtrl+Shift+W").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "close-project")
	})

	menu.AddRole(application.EditMenu)

	navMenu := menu.AddSubmenu("Navigate")
	navMenu.Add("Search Everywhere...").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "search-everywhere")
	})
	navMenu.Add("Go to File...").SetAccelerator("CmdOrCtrl+P").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "quick-open")
	})
	navMenu.Add("Go to Symbol...").SetAccelerator("CmdOrCtrl+Alt+O").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "goto-symbol")
	})
	navMenu.Add("Go to Line...").SetAccelerator("CmdOrCtrl+L").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "goto-line")
	})
	navMenu.Add("File Structure").SetAccelerator("CmdOrCtrl+F12").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "file-structure")
	})
	navMenu.AddSeparator()
	navMenu.Add("Back").SetAccelerator("CmdOrCtrl+[").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "nav-back")
	})
	navMenu.Add("Forward").SetAccelerator("CmdOrCtrl+]").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "nav-forward")
	})

	codeMenu := menu.AddSubmenu("Code")
	codeMenu.Add("Format File").SetAccelerator("CmdOrCtrl+Alt+L").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "format-file")
	})

	viewMenu := menu.AddSubmenu("View")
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
	viewMenu.Add("Project Tool Window").SetAccelerator("CmdOrCtrl+1").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-project")
	})
	viewMenu.Add("Toggle Bottom Panel").SetAccelerator("CmdOrCtrl+J").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-bottom")
	})
	viewMenu.Add("Toggle Terminal").SetAccelerator("CmdOrCtrl+`").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "toggle-terminal")
	})
	viewMenu.Add("Activity Log").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "activity-log")
	})
	viewMenu.Add("Logs").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "show-logs")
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
	gitMenu.Add("Update Project").SetAccelerator("CmdOrCtrl+T").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-pull")
	})
	gitMenu.Add("Push").SetAccelerator("CmdOrCtrl+Shift+K").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "git-push")
	})

	menu.AddRole(application.WindowMenu)

	helpMenu := menu.AddSubmenu("Help")
	helpMenu.Add("Show Logs").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "show-logs")
	})
	helpMenu.Add("Export Logs...").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "export-logs")
	})
	helpMenu.Add("Reveal Log File").OnClick(func(_ *application.Context) {
		app.Event.Emit(eventMenuCommand, "reveal-log")
	})

	return menu
}

// applyGitPreferences passes the Git options from Settings to every git command Scarp runs.
func applyGitPreferences(cfg workspace.AppSettings) {
	git.SetPreferences(git.Preferences{
		PruneOnFetch:      cfg.GitPruneOnFetch,
		Signing:           cfg.GitSignCommits,
		SkipHooks:         cfg.GitSkipHooks,
		FirstParentLog:    cfg.GitLogFirstParent,
		CIOutsideStatuses: cfg.GitCIOutsideStatuses,
	})
	ci.SetActionsAllowed(cfg.CIAllowActions)
	ci.SetRunWorkflowsAllowed(cfg.CIRunWorkflows)
}

// settingsChangedEvent is the payload of eventSettingsChanged. Origin is the id of the window
// that saved (it already has these settings).
type settingsChangedEvent struct {
	Origin   string                `json:"origin"`
	Settings workspace.AppSettings `json:"settings"`
}

// singleInstanceOptions keeps one Scarp per user on Windows; a second launch passes its files
// and folders (relative to its own working folder) to the first.
func singleInstanceOptions(ow *openwith.Service, focus func()) *application.SingleInstanceOptions {
	if runtime.GOOS != "windows" {
		return nil
	}
	return &application.SingleInstanceOptions{
		UniqueID: "dev.scarp.ide",
		OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
			paths := openwith.LaunchPaths(data.Args, data.WorkingDir)
			if len(paths) == 0 {
				focus() // Scarp started again from the Start menu: show the running one
				return
			}
			openwith.Push(ow, paths...)
		},
	}
}
