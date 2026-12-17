package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"scarp/internal/applog"
	"scarp/internal/git"
	"scarp/internal/updater"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// startLogging creates the diagnostic log (see internal/applog). It starts enabled so problems
// during startup are recorded; applyLogging then follows the "Diagnostic logging" setting.
func startLogging() *applog.Logger {
	dir := applog.DefaultDir()
	l := applog.New(dir, applog.Options{})
	if dir == "" {
		l.SetEnabled(false)
	}
	applog.Init(l)
	return l
}

var loggingApplied atomic.Bool // applyLogging ran once (startup); later calls come from Settings

// applyLogging turns every log file on or off: scarp.log, git.log and crash.log.
func applyLogging(l *applog.Logger, on bool) {
	dir := l.Dir()
	if dir == "" {
		on = false
	}
	if !on && l.Enabled() && loggingApplied.Load() {
		applog.Info("log", "diagnostic logging turned off")
		l.Flush()
	}
	if on && !l.Enabled() && loggingApplied.Load() {
		defer applog.Info("log", "diagnostic logging turned on")
	}
	loggingApplied.Store(true)
	l.SetEnabled(on)
	if on {
		git.SetCommandLogFile(git.DefaultCommandLogPath())
		applog.SetCrashFile(filepath.Join(dir, applog.CrashFileName))
	} else {
		git.SetCommandLogFile("")
		applog.SetCrashFile("")
	}
}

// appSlogLogger routes the UI framework's own log (errors returned to the frontend, panics in
// bound methods) into scarp.log, and to stderr for development runs.
func appSlogLogger() *slog.Logger {
	return slog.New(applog.SlogHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
}

func logPanic(d *application.PanicDetails) {
	msg := "panic"
	if d.Error != nil {
		msg = "panic: " + d.Error.Error()
	}
	applog.Error("panic", msg, "stack", d.StackTrace)
	if l := applog.Default(); l != nil {
		l.Flush()
	}
}

func logStartup() {
	applog.Info("start", "Scarp started", applog.FactsKV(applog.SystemFacts(updater.Version))...)
}

// watchMainThread logs when the native UI thread is busy for 300 ms or longer.
// active tells whether Scarp is the frontmost app (see appActive in main.go).
func watchMainThread(ctx context.Context, active func() bool) {
	applog.WatchMainThread(ctx, application.InvokeAsync, time.Second, 300*time.Millisecond, active, func(d time.Duration) {
		applog.Warn("ui", "main thread busy", "took", d)
	})
}
