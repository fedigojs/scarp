package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/remotehelper/protocol"
)

// Options configures a Server instance (used by cmd/scarp-server and unit tests).
type Options struct {
	Version      string
	CacheDir     string
	IdleTimeout  time.Duration // default 30m
	PollInterval time.Duration // default 5s (can be shortened in tests)
}

// Server serves Scarp remote helper JSON-RPC requests over a stdio stream.
type Server struct {
	opts      Options
	startedAt time.Time

	writeMu sync.Mutex
	out     io.Writer

	mu            sync.RWMutex
	limits        protocol.ResourceLimits
	workspaces    map[string]*workspaceIndex
	nextWSID      atomic.Int64
	nextSessionID atomic.Int64

	inflightMu sync.Mutex
	inflight   map[int64]context.CancelFunc

	lspMu       sync.Mutex
	lspSessions map[string]*remoteLSPSession

	lastActive atomic.Int64
	shutdownCh chan struct{}
	shutOnce   sync.Once
}

// New constructs a new remote helper Server.
func New(opts Options) *Server {
	if opts.Version == "" {
		opts.Version = "dev"
	}
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = 30 * time.Minute
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = defaultPollInterval
	}
	s := &Server{
		opts:        opts,
		startedAt:   time.Now(),
		workspaces:  make(map[string]*workspaceIndex),
		inflight:    make(map[int64]context.CancelFunc),
		lspSessions: make(map[string]*remoteLSPSession),
		shutdownCh:  make(chan struct{}),
		limits: protocol.ResourceLimits{
			MaxMemoryMB:    256,
			MaxWatchedDirs: defaultMaxWatchedDirs,
			MaxFileBytes:   defaultMaxReadBytes,
			MaxCacheMB:     200,
			IdleMinutes:    30,
		},
	}
	s.lastActive.Store(time.Now().UnixNano())
	return s
}

// Serve runs the JSON-RPC loop reading from in and writing to out until EOF, shutdown, or idle exit.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.out = out
	srvCtx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		s.cleanup()
	}()

	// Idle watchdog: exits cleanly when idle with zero open workspaces.
	go func() {
		checkEvery := min(s.opts.IdleTimeout/2, 30*time.Second)
		if checkEvery < 50*time.Millisecond {
			checkEvery = 50 * time.Millisecond
		}
		t := time.NewTicker(checkEvery)
		defer t.Stop()
		for {
			select {
			case <-srvCtx.Done():
				return
			case <-s.shutdownCh:
				cancel()
				return
			case <-t.C:
				s.mu.RLock()
				wsCount := len(s.workspaces)
				idleDur := s.opts.IdleTimeout
				if s.limits.IdleMinutes > 0 && s.opts.IdleTimeout == 30*time.Minute {
					idleDur = time.Duration(s.limits.IdleMinutes) * time.Minute
				}
				s.mu.RUnlock()
				if wsCount == 0 && time.Since(time.Unix(0, s.lastActive.Load())) >= idleDur {
					s.triggerShutdown()
					return
				}
			}
		}
	}()

	reader := bufio.NewReaderSize(in, 64*1024)
	var wg sync.WaitGroup
	for {
		select {
		case <-srvCtx.Done():
			wg.Wait()
			return nil
		default:
		}

		frame, err := protocol.ReadFrame(reader)
		if err != nil {
			wg.Wait()
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
				return nil
			}
			return err
		}
		s.lastActive.Store(time.Now().UnixNano())

		var env protocol.Envelope
		if err := json.Unmarshal(frame, &env); err != nil {
			s.sendError(nil, protocol.NewRPCError(protocol.CodeParseError, protocol.ErrInvalidParams, "invalid JSON: "+err.Error()))
			continue
		}

		// Handle cancellation synchronously so it immediately aborts running searches.
		if env.Method == protocol.MethodCancel {
			var p protocol.CancelParams
			if json.Unmarshal(env.Params, &p) == nil {
				s.cancelInflight(p.ID)
			}
			continue
		}

		// Shutdown runs synchronously and stops the serve loop after replying.
		if env.Method == protocol.MethodHelperShutdown {
			s.sendResult(env.ID, map[string]bool{"ok": true})
			s.triggerShutdown()
			wg.Wait()
			return nil
		}

		reqCtx, reqCancel := context.WithCancel(srvCtx)
		if env.ID != nil {
			s.inflightMu.Lock()
			s.inflight[*env.ID] = reqCancel
			s.inflightMu.Unlock()
		}

		wg.Add(1)
		go func(e protocol.Envelope, c context.Context, cf context.CancelFunc) {
			defer wg.Done()
			defer func() {
				cf()
				if e.ID != nil {
					s.inflightMu.Lock()
					delete(s.inflight, *e.ID)
					s.inflightMu.Unlock()
				}
			}()
			res, rerr := s.dispatch(c, e)
			if e.ID == nil {
				return
			}
			if rerr != nil {
				s.sendError(e.ID, toRPCError(rerr))
				return
			}
			s.sendResult(e.ID, res)
		}(env, reqCtx, reqCancel)
	}
}

func (s *Server) triggerShutdown() {
	s.shutOnce.Do(func() {
		close(s.shutdownCh)
	})
}

func (s *Server) cancelInflight(id int64) {
	s.inflightMu.Lock()
	cancel := s.inflight[id]
	s.inflightMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) cleanup() {
	s.stopAllLSPSessions()
	s.mu.Lock()
	wss := make([]*workspaceIndex, 0, len(s.workspaces))
	for id, ws := range s.workspaces {
		wss = append(wss, ws)
		delete(s.workspaces, id)
	}
	s.mu.Unlock()
	for _, ws := range wss {
		if ws.cancelWalk != nil {
			ws.cancelWalk()
		}
		if ws.watcher != nil {
			ws.watcher.stop()
		}
	}
}

func (s *Server) dispatch(ctx context.Context, env protocol.Envelope) (any, error) {
	switch env.Method {
	case protocol.MethodInitialize:
		var p protocol.InitializeParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleInitialize(p)

	case protocol.MethodWorkspaceOpen:
		var p protocol.WorkspaceOpenParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleWorkspaceOpen(ctx, p)

	case protocol.MethodWorkspaceClose:
		var p protocol.WorkspaceCloseParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleWorkspaceClose(p)

	case protocol.MethodFSList:
		var p protocol.FSListParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleFSList(p)

	case protocol.MethodFSRead:
		var p protocol.FSReadParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleFSRead(p)

	case protocol.MethodFSStat:
		var p protocol.FSStatParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleFSStat(p)

	case protocol.MethodFSWrite:
		var p protocol.FSWriteParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleFSWrite(p)

	case protocol.MethodFSCreate:
		var p protocol.FSCreateParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleFSCreate(p)

	case protocol.MethodFSRename:
		var p protocol.FSRenameParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleFSRename(p)

	case protocol.MethodFSDelete:
		var p protocol.FSDeleteParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleFSDelete(p)

	case protocol.MethodIndexFiles:
		var p protocol.IndexFilesParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		ws := s.getWorkspace(p.WorkspaceID)
		if ws == nil {
			return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace not open")
		}
		res := ws.queryFiles(p.Query, p.Limit)
		return &res, nil

	case protocol.MethodIndexReindex:
		var p protocol.IndexReindexParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleReindex(p.WorkspaceID)

	case protocol.MethodSearchText:
		var p protocol.SearchTextParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		ws := s.getWorkspace(p.WorkspaceID)
		if ws == nil {
			return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace not open")
		}
		return ws.searchText(ctx, p)

	case protocol.MethodHelperStatus:
		return s.handleStatus(), nil

	case protocol.MethodToolsDetect:
		var p protocol.ToolsDetectParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleToolsDetect(p)

	case protocol.MethodLSPStart:
		var p protocol.LSPStartParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return s.handleLSPStart(p)

	case protocol.MethodLSPMessage:
		var p protocol.LSPMessageParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleLSPMessage(p)

	case protocol.MethodLSPStop:
		var p protocol.LSPStopParams
		if err := unmarshalParams(env.Params, &p); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, s.handleLSPStop(p)

	default:
		return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrUnsupported, fmt.Sprintf("unsupported method %q", env.Method))
	}
}

func (s *Server) handleInitialize(p protocol.InitializeParams) (*protocol.InitializeResult, error) {
	if p.ProtocolVersion != 0 && p.ProtocolVersion != protocol.ProtocolMajor {
		return nil, protocol.NewRPCError(
			protocol.CodeServerError,
			protocol.ErrUnsupported,
			fmt.Sprintf("protocol major version mismatch: client=%d helper=%d", p.ProtocolVersion, protocol.ProtocolMajor),
		)
	}
	s.mu.Lock()
	if p.Limits.MaxMemoryMB > 0 {
		s.limits.MaxMemoryMB = p.Limits.MaxMemoryMB
		debug.SetMemoryLimit(int64(p.Limits.MaxMemoryMB) << 20)
	}
	if p.Limits.MaxWatchedDirs > 0 {
		s.limits.MaxWatchedDirs = p.Limits.MaxWatchedDirs
	}
	if p.Limits.MaxFileBytes > 0 {
		s.limits.MaxFileBytes = p.Limits.MaxFileBytes
	}
	if p.Limits.IdleMinutes > 0 {
		s.limits.IdleMinutes = p.Limits.IdleMinutes
	}
	s.mu.Unlock()

	home, _ := os.UserHomeDir()
	return &protocol.InitializeResult{
		ProtocolVersion: protocol.ProtocolMajor,
		ProtocolMinor:   protocol.ProtocolMinor,
		HelperVersion:   s.opts.Version,
		Platform:        runtime.GOOS + "/" + runtime.GOARCH,
		Capabilities:    []string{"fs", "index", "watch", "atomic-write", "lsp"},
		HomeDir:         home,
	}, nil
}

func (s *Server) handleWorkspaceOpen(_ context.Context, p protocol.WorkspaceOpenParams) (*protocol.WorkspaceOpenResult, error) {
	root, err := resolveWorkspaceRoot(p.Root)
	if err != nil {
		return nil, err
	}

	// Reuse existing workspace if already open for this root.
	s.mu.Lock()
	for _, existing := range s.workspaces {
		if existing.root == root {
			existing.trusted = existing.trusted || p.Trusted
			mode, hint := "off", ""
			if existing.watcher != nil {
				mode, hint = existing.watcher.status()
			}
			s.mu.Unlock()
			return &protocol.WorkspaceOpenResult{
				WorkspaceID: existing.id,
				Root:        existing.root,
				IsGitRepo:   hasGitMarker(existing.root),
				WatchMode:   mode,
				WatchHint:   hint,
			}, nil
		}
	}

	wsID := fmt.Sprintf("ws-%d", s.nextWSID.Add(1))
	ws := newWorkspaceIndex(wsID, root, p.Trusted)
	maxMem := s.limits.MaxMemoryMB
	maxDirs := s.limits.MaxWatchedDirs
	s.workspaces[wsID] = ws
	s.mu.Unlock()

	walkCtx, walkCancel := context.WithCancel(context.Background())
	ws.cancelWalk = walkCancel
	ws.build(walkCtx, maxMem, s.opts.CacheDir)

	watcher := newWorkspaceWatcher(ws, maxDirs, s.opts.PollInterval, func(n protocol.WatchChangesNotification) {
		s.sendNotification(protocol.MethodWatchChanges, n)
	})
	ws.watcher = watcher
	mode, hint := watcher.start(context.Background())

	return &protocol.WorkspaceOpenResult{
		WorkspaceID: wsID,
		Root:        root,
		IsGitRepo:   hasGitMarker(root),
		WatchMode:   mode,
		WatchHint:   hint,
	}, nil
}

func (s *Server) handleWorkspaceClose(p protocol.WorkspaceCloseParams) error {
	s.mu.Lock()
	ws := s.workspaces[p.WorkspaceID]
	delete(s.workspaces, p.WorkspaceID)
	s.mu.Unlock()
	if ws != nil {
		if ws.cancelWalk != nil {
			ws.cancelWalk()
		}
		if ws.watcher != nil {
			ws.watcher.stop()
		}
	}
	return nil
}

func (s *Server) handleReindex(workspaceID string) error {
	ws := s.getWorkspace(workspaceID)
	if ws == nil {
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace not open")
	}
	if ws.cancelWalk != nil {
		ws.cancelWalk()
	}
	s.mu.RLock()
	maxMem := s.limits.MaxMemoryMB
	s.mu.RUnlock()
	walkCtx, walkCancel := context.WithCancel(context.Background())
	ws.cancelWalk = walkCancel
	ws.build(walkCtx, maxMem, s.opts.CacheDir)
	return nil
}

func (s *Server) handleStatus() *protocol.HelperStatusResult {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	s.mu.RLock()
	wsCount := len(s.workspaces)
	indexedFiles := 0
	trigramFiles := 0
	trigramDropped := false
	watchedDirs := 0
	watchMode := "off"
	watchHint := ""
	for _, ws := range s.workspaces {
		ws.mu.RLock()
		indexedFiles += len(ws.byRel)
		trigramFiles += ws.trigramFiles
		if ws.trigramDropped {
			trigramDropped = true
		}
		ws.mu.RUnlock()
		if ws.watcher != nil {
			watchedDirs += ws.watcher.dirCount()
			m, h := ws.watcher.status()
			if watchMode == "off" || m == "polling" {
				watchMode = m
			}
			if h != "" && watchHint == "" {
				watchHint = h
			}
		}
	}
	s.mu.RUnlock()

	return &protocol.HelperStatusResult{
		Version:        s.opts.Version,
		Platform:       runtime.GOOS + "/" + runtime.GOARCH,
		PID:            os.Getpid(),
		UptimeSeconds:  int64(time.Since(s.startedAt).Seconds()),
		MemoryBytes:    ms.Alloc,
		Workspaces:     wsCount,
		IndexedFiles:   indexedFiles,
		TrigramFiles:   trigramFiles,
		TrigramDropped: trigramDropped,
		WatchedDirs:    watchedDirs,
		WatchMode:      watchMode,
		WatchHint:      watchHint,
		ActiveLSPs:     s.activeLSPCount(),
	}
}

func (s *Server) workspaceRoots() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	roots := make([]string, 0, len(s.workspaces))
	for _, ws := range s.workspaces {
		roots = append(roots, ws.root)
	}
	return roots
}

func (s *Server) getWorkspace(id string) *workspaceIndex {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workspaces[id]
}

func (s *Server) maxFileBytes() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.limits.MaxFileBytes > 0 {
		return int64(s.limits.MaxFileBytes)
	}
	return defaultMaxReadBytes
}

func (s *Server) indexUpsertPath(wsRoot, absPath string) {
	s.mu.RLock()
	var target *workspaceIndex
	for _, ws := range s.workspaces {
		if ws.root == wsRoot {
			target = ws
			break
		}
	}
	s.mu.RUnlock()
	if target != nil {
		target.upsertFile(absPath)
	}
}

func (s *Server) indexRemovePath(wsRoot, absPath string) {
	s.mu.RLock()
	var target *workspaceIndex
	for _, ws := range s.workspaces {
		if ws.root == wsRoot {
			target = ws
			break
		}
	}
	s.mu.RUnlock()
	if target != nil {
		target.removeFile(absPath)
	}
}

func (s *Server) watchAddDir(wsRoot, absDir string) {
	s.mu.RLock()
	var target *workspaceIndex
	for _, ws := range s.workspaces {
		if ws.root == wsRoot {
			target = ws
			break
		}
	}
	s.mu.RUnlock()
	if target != nil && target.watcher != nil {
		target.watcher.addDir(absDir)
	}
}

func (s *Server) sendResult(id *int64, res any) {
	raw, err := json.Marshal(res)
	if err != nil {
		s.sendError(id, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInvalidParams, err.Error()))
		return
	}
	s.writeEnvelope(protocol.Envelope{
		JSONRPC: "2.0",
		ID:      id,
		Result:  raw,
	})
}

func (s *Server) sendError(id *int64, rpcErr *protocol.RPCError) {
	s.writeEnvelope(protocol.Envelope{
		JSONRPC: "2.0",
		ID:      id,
		Error:   rpcErr,
	})
}

func (s *Server) sendNotification(method string, params any) {
	raw, err := json.Marshal(params)
	if err != nil {
		return
	}
	s.writeEnvelope(protocol.Envelope{
		JSONRPC: "2.0",
		Method:  method,
		Params:  raw,
	})
}

func (s *Server) writeEnvelope(env protocol.Envelope) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.out == nil {
		return
	}
	_ = protocol.WriteMessage(s.out, env)
}

func unmarshalParams(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error())
	}
	return nil
}

func toRPCError(err error) *protocol.RPCError {
	var r *protocol.RPCError
	if errors.As(err, &r) {
		return r
	}
	return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrInvalidParams, err.Error())
}

func hasGitMarker(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}
