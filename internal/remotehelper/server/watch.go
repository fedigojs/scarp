package server

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"scarp/internal/remotehelper/protocol"

	"github.com/fsnotify/fsnotify"
)

const (
	defaultMaxWatchedDirs = 50000
	watchDebounceWindow   = 100 * time.Millisecond
	defaultPollInterval   = 5 * time.Second
)

type workspaceWatcher struct {
	mu           sync.Mutex
	ws           *workspaceIndex
	maxDirs      int
	pollInterval time.Duration
	emit         func(protocol.WatchChangesNotification)

	mode        string // "inotify" | "polling" | "off"
	hint        string
	watchedDirs map[string]bool
	fsw         *fsnotify.Watcher
	cancel      context.CancelFunc

	pendingMu sync.Mutex
	pending   map[string]protocol.WatchChangeEvent
	flushTmr  *time.Timer
}

func newWorkspaceWatcher(ws *workspaceIndex, maxDirs int, pollInterval time.Duration, emit func(protocol.WatchChangesNotification)) *workspaceWatcher {
	if maxDirs <= 0 {
		maxDirs = defaultMaxWatchedDirs
	}
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	return &workspaceWatcher{
		ws:           ws,
		maxDirs:      maxDirs,
		pollInterval: pollInterval,
		emit:         emit,
		mode:         "off",
		watchedDirs:  make(map[string]bool),
		pending:      make(map[string]protocol.WatchChangeEvent),
	}
}

// start registers directory watches using fsnotify (inotify on Linux). If the directory count
// exceeds maxDirs or the OS returns ENOSPC/EMFILE, switches cleanly to periodic polling.
func (w *workspaceWatcher) start(parent context.Context) (string, string) {
	ctx, cancel := context.WithCancel(parent)
	w.mu.Lock()
	w.cancel = cancel
	w.mu.Unlock()

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		w.startPolling(ctx, fmt.Sprintf("File watcher fell back to polling (%v)", err))
		return w.status()
	}

	limitHit := ""
	walkErr := filepath.WalkDir(w.ws.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != w.ws.root {
			rel, rerr := filepath.Rel(w.ws.root, p)
			if rerr == nil && w.ws.isIgnoredRel(filepath.ToSlash(rel), true) {
				return filepath.SkipDir
			}
		}
		if len(w.watchedDirs) >= w.maxDirs {
			limitHit = fmt.Sprintf("Reached watch limit (%d directories); switched to polling. Increase fs.inotify.max_user_watches for instant updates.", w.maxDirs)
			return filepath.SkipAll
		}
		if aerr := fsw.Add(p); aerr != nil {
			limitHit = fmt.Sprintf("Reached OS file-watch limit (%v); switched to polling. Increase fs.inotify.max_user_watches for instant updates.", aerr)
			return filepath.SkipAll
		}
		w.watchedDirs[p] = true
		return nil
	})
	_ = walkErr

	if limitHit != "" {
		_ = fsw.Close()
		w.mu.Lock()
		w.watchedDirs = make(map[string]bool)
		w.mu.Unlock()
		w.startPolling(ctx, limitHit)
		return w.status()
	}

	w.mu.Lock()
	w.fsw = fsw
	w.mode = "inotify"
	w.hint = ""
	w.mu.Unlock()

	go w.runFsnotify(ctx, fsw)
	return w.status()
}

func (w *workspaceWatcher) addDir(dir string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mode != "inotify" || w.fsw == nil || w.watchedDirs[dir] {
		return
	}
	if len(w.watchedDirs) >= w.maxDirs {
		return
	}
	if err := w.fsw.Add(dir); err == nil {
		w.watchedDirs[dir] = true
	}
}

func (w *workspaceWatcher) status() (string, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.mode, w.hint
}

func (w *workspaceWatcher) dirCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.watchedDirs)
}

func (w *workspaceWatcher) stop() {
	w.mu.Lock()
	cancel := w.cancel
	fsw := w.fsw
	w.fsw = nil
	w.cancel = nil
	w.mode = "off"
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if fsw != nil {
		_ = fsw.Close()
	}
	w.pendingMu.Lock()
	if w.flushTmr != nil {
		w.flushTmr.Stop()
		w.flushTmr = nil
	}
	w.pending = make(map[string]protocol.WatchChangeEvent)
	w.pendingMu.Unlock()
}

func (w *workspaceWatcher) runFsnotify(ctx context.Context, fsw *fsnotify.Watcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			w.handleFsEvent(ev)
		case _, ok := <-fsw.Errors:
			if !ok {
				return
			}
		}
	}
}

func (w *workspaceWatcher) handleFsEvent(ev fsnotify.Event) {
	p := filepath.Clean(ev.Name)
	rel, err := filepath.Rel(w.ws.root, p)
	if err != nil {
		return
	}
	relSlash := filepath.ToSlash(rel)
	if strings.HasPrefix(relSlash, "..") {
		return
	}

	info, statErr := os.Lstat(p)
	isDir := statErr == nil && info.IsDir()
	if w.ws.isIgnoredRel(relSlash, isDir) {
		return
	}

	var kind string
	switch {
	case ev.Has(fsnotify.Create):
		kind = "created"
		if isDir {
			w.addDir(p)
		} else {
			w.ws.upsertFile(p)
		}
	case ev.Has(fsnotify.Write):
		kind = "changed"
		if !isDir {
			w.ws.upsertFile(p)
		}
	case ev.Has(fsnotify.Remove):
		kind = "deleted"
		w.ws.removeFile(p)
	case ev.Has(fsnotify.Rename):
		kind = "renamed"
		w.ws.removeFile(p)
	default:
		return
	}

	w.queueEvent(protocol.WatchChangeEvent{
		Path:    p,
		RelPath: relSlash,
		Kind:    kind,
		IsDir:   isDir,
	})
}

func (w *workspaceWatcher) startPolling(ctx context.Context, hint string) {
	w.mu.Lock()
	w.mode = "polling"
	w.hint = hint
	w.mu.Unlock()

	// The baseline is taken before startPolling returns, so it is in place before the
	// workspace/open reply goes out. Taken inside the goroutine, it could run after the
	// client already changed files, and those changes were folded into the baseline
	// and never reported.
	prev := w.snapshotMtimes()
	go func() {
		if testHookPollLoopStart != nil {
			testHookPollLoopStart()
		}
		ticker := time.NewTicker(w.pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cur := w.snapshotMtimes()
				for p, info := range cur {
					old, existed := prev[p]
					rel, err := filepath.Rel(w.ws.root, p)
					if err != nil {
						continue
					}
					relSlash := filepath.ToSlash(rel)
					if !existed {
						if !info.isDir {
							w.ws.upsertFile(p)
						}
						w.queueEvent(protocol.WatchChangeEvent{Path: p, RelPath: relSlash, Kind: "created", IsDir: info.isDir})
					} else if info.modNano != old.modNano || info.size != old.size {
						if !info.isDir {
							w.ws.upsertFile(p)
						}
						w.queueEvent(protocol.WatchChangeEvent{Path: p, RelPath: relSlash, Kind: "changed", IsDir: info.isDir})
					}
				}
				for p, old := range prev {
					if _, exists := cur[p]; !exists {
						rel, err := filepath.Rel(w.ws.root, p)
						if err != nil {
							continue
						}
						w.ws.removeFile(p)
						w.queueEvent(protocol.WatchChangeEvent{Path: p, RelPath: filepath.ToSlash(rel), Kind: "deleted", IsDir: old.isDir})
					}
				}
				prev = cur
			}
		}
	}()
}

// testHookPollLoopStart, when set by tests, runs at the start of the polling goroutine.
var testHookPollLoopStart func()

type pollStat struct {
	modNano int64
	size    int64
	isDir   bool
}

func (w *workspaceWatcher) snapshotMtimes() map[string]pollStat {
	snap := make(map[string]pollStat, 256)
	_ = filepath.WalkDir(w.ws.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == w.ws.root {
			return nil
		}
		rel, rerr := filepath.Rel(w.ws.root, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if w.ws.isIgnoredRel(relSlash, true) {
				return filepath.SkipDir
			}
			if info, ierr := d.Info(); ierr == nil {
				snap[p] = pollStat{modNano: info.ModTime().UnixNano(), isDir: true}
			}
			return nil
		}
		if w.ws.isIgnoredRel(relSlash, false) {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			snap[p] = pollStat{modNano: info.ModTime().UnixNano(), size: info.Size(), isDir: false}
		}
		return nil
	})
	return snap
}

func (w *workspaceWatcher) queueEvent(ev protocol.WatchChangeEvent) {
	w.pendingMu.Lock()
	defer w.pendingMu.Unlock()
	w.pending[ev.Path] = ev
	if w.flushTmr == nil {
		w.flushTmr = time.AfterFunc(watchDebounceWindow, w.flushPending)
	}
}

func (w *workspaceWatcher) flushPending() {
	w.pendingMu.Lock()
	if len(w.pending) == 0 {
		w.flushTmr = nil
		w.pendingMu.Unlock()
		return
	}
	batch := make([]protocol.WatchChangeEvent, 0, len(w.pending))
	for _, ev := range w.pending {
		batch = append(batch, ev)
	}
	w.pending = make(map[string]protocol.WatchChangeEvent)
	w.flushTmr = nil
	w.pendingMu.Unlock()

	mode, hint := w.status()
	if w.emit != nil {
		w.emit(protocol.WatchChangesNotification{
			WorkspaceID: w.ws.id,
			Root:        w.ws.root,
			Events:      batch,
			WatchMode:   mode,
			WatchHint:   hint,
		})
	}
}
