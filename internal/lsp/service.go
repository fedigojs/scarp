package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/applog"
	"scarp/internal/tools"
	"scarp/internal/trust"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventDiagnostics = "lsp:diagnostics"

// ServerStatus describes an LSP server's availability and running state for a language.
type ServerStatus struct {
	Language    string `json:"language"`
	ServerID    string `json:"serverId"`   // "" when no server handles the language
	ServerRoot  string `json:"serverRoot"` // folder the server runs in (a sub-project or the project)
	ServerName  string `json:"serverName"` // binary name of the running (or wanted) server
	Command     string `json:"command"`    // resolved binary path; "" when not found
	Source      string `json:"source"`     // built-in, global or project
	Running     bool   `json:"running"`
	Installed   bool   `json:"installed"`
	InstallHint string `json:"installHint"`
	Error       string `json:"error"`
	Crashed     bool   `json:"crashed"` // stopped on its own; no automatic restart until Restart
}

// Diagnostic represents one compiler/linter error or warning from an LSP server.
type Diagnostic struct {
	Line     int    `json:"line"`     // 1-based
	Col      int    `json:"col"`      // 1-based
	EndLine  int    `json:"endLine"`  // 1-based
	EndCol   int    `json:"endCol"`   // 1-based
	Severity string `json:"severity"` // "error" | "warning" | "info" | "hint"
	Message  string `json:"message"`
	Source   string `json:"source"`
}

// DiagnosticsEvent is emitted to the frontend whenever an LSP server publishes diagnostics.
type DiagnosticsEvent struct {
	WorkspaceRoot string       `json:"workspaceRoot"`
	FilePath      string       `json:"filePath"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
}

// CompletionItem represents a single LSP autocomplete suggestion.
type CompletionItem struct {
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	InsertText string `json:"insertText"`
}

// HoverResult holds markdown/plain hover documentation from an LSP server.
type HoverResult struct {
	Contents string `json:"contents"`
}

// DefinitionLocation points to the target file and 1-based line/col for Go to Definition.
type DefinitionLocation struct {
	FilePath string `json:"filePath"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
}

func lspLanguageID(lang string) string {
	switch lang {
	case "tsx":
		return "typescriptreact"
	case "jsx":
		return "javascriptreact"
	default:
		return lang
	}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type client struct {
	workspaceRoot string
	serverRoot    string // folder the server was started for; inside workspaceRoot
	serverID      string
	serverName    string
	remoteCommand string
	onClose       func()
	languages     []string
	initOptions   any
	settings      any
	stderr        *tailBuffer
	closed        atomic.Bool // set by close(); an exit without it is a crash
	cmd           *exec.Cmd
	stdin         io.WriteCloser
	writeMu       sync.Mutex
	pendingMu     sync.Mutex
	pending       map[int64]chan rpcEnvelope
	nextID        atomic.Int64
	openedDocs    map[string]bool
	docsMu        sync.Mutex
	onDiag        func(DiagnosticsEvent)
}

func newClient(workspaceRoot string, serverName string, r io.Reader, w io.WriteCloser, cmd *exec.Cmd, onDiag func(DiagnosticsEvent)) *client {
	c := &client{
		workspaceRoot: workspaceRoot,
		serverRoot:    workspaceRoot,
		serverName:    serverName,
		cmd:           cmd,
		stdin:         w,
		pending:       make(map[int64]chan rpcEnvelope),
		openedDocs:    make(map[string]bool),
		onDiag:        onDiag,
	}
	go c.readLoop(bufio.NewReader(r))
	return c
}

func (c *client) sendRaw(payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := io.WriteString(c.stdin, header); err != nil {
		return err
	}
	_, err = c.stdin.Write(body)
	return err
}

func (c *client) notify(method string, params any) error {
	return c.sendRaw(rpcRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	})
}

func (c *client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan rpcEnvelope, 1)

	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	err := c.sendRaw(rpcRequest{
		JSONRPC: "2.0",
		ID:      &id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, err
	}

	select {
	case env, ok := <-ch:
		if !ok {
			return nil, errors.New("lsp connection closed")
		}
		if env.Error != nil {
			return nil, errors.New(env.Error.Message)
		}
		return env.Result, nil
	case <-ctx.Done():
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *client) readLoop(br *bufio.Reader) {
	defer func() {
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.pendingMu.Unlock()
	}()

	for {
		contentLen := -1
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				val := strings.TrimSpace(line[len("content-length:"):])
				if n, err := strconv.Atoi(val); err == nil {
					contentLen = n
				}
			}
		}
		if contentLen <= 0 {
			continue
		}

		body := make([]byte, contentLen)
		if _, err := io.ReadFull(br, body); err != nil {
			return
		}

		var env rpcEnvelope
		if err := json.Unmarshal(body, &env); err != nil {
			continue
		}

		// Response to our request
		if len(env.ID) > 0 && env.Method == "" {
			var id int64
			if json.Unmarshal(env.ID, &id) == nil {
				c.pendingMu.Lock()
				ch, ok := c.pending[id]
				if ok {
					delete(c.pending, id)
				}
				c.pendingMu.Unlock()
				if ok {
					ch <- env
				}
			}
			continue
		}

		// Server-initiated request (respond with null result so server doesn't stall)
		if len(env.ID) > 0 && env.Method != "" {
			var rawID any
			_ = json.Unmarshal(env.ID, &rawID)
			var result any
			if env.Method == "workspace/configuration" {
				result = configurationResult(c.settings, env.Params)
			}
			_ = c.sendRaw(map[string]any{
				"jsonrpc": "2.0",
				"id":      rawID,
				"result":  result,
			})
			continue
		}

		// Server notification
		if env.Method == "textDocument/publishDiagnostics" && c.onDiag != nil {
			if ev, ok := parseDiagnosticsNotification(c.workspaceRoot, env.Params); ok {
				c.onDiag(ev)
			}
		}
	}
}

func (c *client) initialize(ctx context.Context) error {
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   pathToURI(c.serverRoot),
		"rootPath":  c.serverRoot,
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"synchronization": map[string]any{
					"didSave": true,
				},
				"completion": map[string]any{
					"completionItem": map[string]any{
						"snippetSupport": false,
					},
				},
				"hover": map[string]any{
					"contentFormat": []string{"markdown", "plaintext"},
				},
				"definition": map[string]any{
					"linkSupport": false,
				},
				"publishDiagnostics": map[string]any{},
			},
			"workspace": map[string]any{
				"configuration": c.settings != nil,
			},
		},
	}
	if c.initOptions != nil {
		params["initializationOptions"] = c.initOptions
	}

	if _, err := c.call(ctx, "initialize", params); err != nil {
		return err
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		return err
	}
	if c.settings != nil {
		return c.notify("workspace/didChangeConfiguration", map[string]any{"settings": c.settings})
	}
	return nil
}

func (c *client) commandPath() string {
	if c.remoteCommand != "" {
		return c.remoteCommand
	}
	if c.cmd != nil {
		return c.cmd.Path
	}
	return c.serverName
}

func (c *client) close() {
	c.closed.Store(true)
	_ = c.notify("exit", nil)
	_ = c.stdin.Close()
	if c.onClose != nil {
		c.onClose()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

// Service manages per-workspace Language Server Protocol clients and in-memory symbol indexes.
type Service struct {
	mu       sync.Mutex
	clients  map[string]*client         // key: workspaceRoot + "::" + server id
	indexes  map[string]*workspaceIndex // key: cleaned workspaceRoot
	emitDiag func(DiagnosticsEvent)

	config          *configStore
	crashes         map[string][]time.Time // client key -> recent unexpected exits
	lastErr         map[string]string      // client key -> why it last stopped
	emitStat        func(ServerStatusEvent)
	remoteTransport RemoteTransport

	janitorOnce sync.Once
}

// NewService creates an LSP Service.
func NewService() *Service {
	return &Service{
		clients: make(map[string]*client),
		indexes: make(map[string]*workspaceIndex),
		config:  newConfigStore(defaultGlobalConfigPath()),
		crashes: make(map[string][]time.Time),
		lastErr: make(map[string]string),
	}
}

func (s *Service) setDiagEmitter(fn func(DiagnosticsEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitDiag = fn
}

// EnsureServer starts (or reuses) the LSP server that handles filePath (of language) in
// workspaceRoot and returns its status. filePath may be "" (the server for the whole project).
func (s *Service) EnsureServer(workspaceRoot string, language string, filePath string) *ServerStatus {
	if alias, remoteRoot, ok := parseSSHPath(workspaceRoot); ok {
		return s.ensureRemoteServer(workspaceRoot, alias, remoteRoot, language, filePath)
	}
	srv, ok := s.config.serverForLanguage(workspaceRoot, language)
	if !ok {
		return &ServerStatus{Language: language, Installed: false}
	}
	serverRoot := serverRootFor(workspaceRoot, filePath, srv.RootMarkers)
	trusted := workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") && trust.Shared().IsTrusted(workspaceRoot)
	if trusted && handlesPython(srv) {
		// Running the venv's python (pyright does, to find packages) is running project code.
		if venv := findVenv(serverRoot, workspaceRoot); venv != "" {
			srv.Env, srv.Settings = withPythonEnv(srv.Env, srv.Settings, venv)
		}
	}
	st := &ServerStatus{
		Language:    language,
		ServerID:    srv.ID,
		ServerName:  filepath.Base(srv.Command),
		Source:      srv.source,
		InstallHint: srv.InstallHint,
		ServerRoot:  serverRoot,
	}

	key := clientKey(serverRoot, srv.ID)
	s.mu.Lock()
	existing := s.clients[key]
	crashLoop := s.crashLoopLocked(key)
	lastErr := s.lastErr[key]
	s.mu.Unlock()
	if existing != nil {
		st.ServerName = existing.serverName
		st.Command = existing.commandPath()
		st.Running, st.Installed = true, true
		return st
	}
	if crashLoop {
		st.Installed, st.Crashed = true, true
		st.Error = fmt.Sprintf("Stopped after %d crashes in a minute. Press Restart in Settings → Language Servers.\n%s", crashLimit, lastErr)
		return st
	}

	binPath, args := resolveCommandIn(workspaceRoot, serverRoot, srv)
	if binPath == "" {
		st.Error = commandNotFound(srv.Command)
		return st
	}
	st.Installed = true
	st.Command = binPath
	st.ServerName = filepath.Base(binPath)

	cmd := exec.Command(binPath, args...)
	if !strings.HasPrefix(serverRoot, "ssh://") {
		cmd.Dir = serverRoot
	}
	cmd.Env = serverEnv(srv.Env)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	tail := newTailBuffer(4096)
	cmd.Stderr = tail

	if err := cmd.Start(); err != nil {
		st.Error = "Failed to start: " + err.Error()
		applog.Warn("lsp", "language server failed to start", "server", st.ServerName, "root", serverRoot, "error", err)
		return st
	}
	started := time.Now()

	cl := newClient(workspaceRoot, st.ServerName, stdout, stdin, cmd, s.dispatchDiagnostics)
	cl.serverID = srv.ID
	cl.serverRoot = serverRoot
	cl.languages = srv.Languages
	cl.initOptions = srv.InitializationOptions
	cl.settings = srv.Settings
	cl.stderr = tail
	exited := make(chan struct{})
	go s.watchExit(key, cl, exited)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := cl.initialize(ctx); err != nil {
		cl.close()
		<-exited
		st.Error = withStderr("Initialization failed: "+err.Error(), tail)
		s.mu.Lock()
		st.Crashed = s.recordFailureLocked(key, st.Error)
		s.mu.Unlock()
		applog.Warn("lsp", "language server failed to initialize", "server", st.ServerName, "root", serverRoot,
			"crashLoop", st.Crashed, "error", st.Error)
		return st
	}
	applog.Info("lsp", "language server started", "server", st.ServerName, "root", serverRoot,
		"pid", cmd.Process.Pid, "init", time.Since(started))

	s.mu.Lock()
	s.clients[key] = cl
	delete(s.lastErr, key)
	s.mu.Unlock()

	st.Running = true
	return st
}

// DidOpen notifies the LSP server that a document was opened.
func (s *Service) DidOpen(workspaceRoot string, language string, filePath string, text string) error {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return nil
	}
	uri := pathToURI(filePath)
	cl.docsMu.Lock()
	already := cl.openedDocs[uri]
	cl.openedDocs[uri] = true
	cl.docsMu.Unlock()
	if already {
		return nil
	}
	return cl.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        uri,
			"languageId": lspLanguageID(language),
			"version":    1,
			"text":       text,
		},
	})
}

// DidChange sends full updated text to the LSP server.
func (s *Service) DidChange(workspaceRoot string, language string, filePath string, version int, text string) error {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return nil
	}
	uri := pathToURI(filePath)
	cl.docsMu.Lock()
	opened := cl.openedDocs[uri]
	cl.docsMu.Unlock()
	if !opened {
		return s.DidOpen(workspaceRoot, language, filePath, text)
	}
	return cl.notify("textDocument/didChange", map[string]any{
		"textDocument": map[string]any{
			"uri":     uri,
			"version": version,
		},
		"contentChanges": []map[string]any{
			{"text": text},
		},
	})
}

// DidSave notifies the LSP server that a document was saved.
func (s *Service) DidSave(workspaceRoot string, language string, filePath string) error {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return nil
	}
	return cl.notify("textDocument/didSave", map[string]any{
		"textDocument": map[string]any{
			"uri": pathToURI(filePath),
		},
	})
}

// Complete queries textDocument/completion at 0-based (line, character).
func (s *Service) Complete(workspaceRoot string, language string, filePath string, line int, character int) ([]CompletionItem, error) {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return []CompletionItem{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	raw, err := cl.call(ctx, "textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(filePath)},
		"position":     map[string]any{"line": line, "character": character},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return []CompletionItem{}, nil
	}

	return parseCompletionResponse(raw), nil
}

// Hover queries textDocument/hover at 0-based (line, character).
func (s *Service) Hover(workspaceRoot string, language string, filePath string, line int, character int) (*HoverResult, error) {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return &HoverResult{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	raw, err := cl.call(ctx, "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(filePath)},
		"position":     map[string]any{"line": line, "character": character},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return &HoverResult{}, nil
	}
	return &HoverResult{Contents: parseHoverResponse(raw)}, nil
}

// Definition queries textDocument/definition at 0-based (line, character) and returns 1-based line/col.
func (s *Service) Definition(workspaceRoot string, language string, filePath string, line int, character int) (*DefinitionLocation, error) {
	cl := s.getClient(workspaceRoot, language, filePath)
	if cl == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	raw, err := cl.call(ctx, "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": pathToURI(filePath)},
		"position":     map[string]any{"line": line, "character": character},
	})
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	return parseDefinitionResponse(workspaceRoot, raw), nil
}

// StopLanguageServers shuts down any running LSP clients matching any of the given language IDs
// so newly installed/uninstalled language packs take effect immediately.
func (s *Service) StopLanguageServers(languages []string) {
	s.stopWhere(func(_ string, cl *client) bool {
		for _, l := range languages {
			if slices.Contains(cl.languages, strings.ToLower(l)) {
				return true
			}
		}
		return false
	})
}

// stopWhere closes and forgets every client match accepts.
func (s *Service) stopWhere(match func(key string, cl *client) bool) {
	s.mu.Lock()
	var toClose []*client
	for k, cl := range s.clients {
		if match(k, cl) {
			toClose = append(toClose, cl)
			delete(s.clients, k)
		}
	}
	s.mu.Unlock()
	for _, cl := range toClose {
		cl.close()
	}
}

// CloseAll terminates all running LSP servers on shutdown.
func (s *Service) CloseAll() {
	s.mu.Lock()
	all := make([]*client, 0, len(s.clients))
	for k, cl := range s.clients {
		all = append(all, cl)
		delete(s.clients, k)
	}
	s.mu.Unlock()
	for _, cl := range all {
		cl.close()
	}
}

// getClient returns the running server for language that covers filePath: the
// one with the deepest server root containing the file ("" = any in the project).
func (s *Service) getClient(workspaceRoot string, language string, filePath string) *client {
	lang := strings.ToLower(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *client
	for _, cl := range s.clients {
		if cl.workspaceRoot != workspaceRoot || !slices.Contains(cl.languages, lang) {
			continue
		}
		if filePath != "" && cl.serverRoot != workspaceRoot && !isWithin(filepath.Clean(filePath), filepath.Clean(cl.serverRoot)) {
			continue
		}
		if best == nil || len(cl.serverRoot) > len(best.serverRoot) {
			best = cl
		}
	}
	return best
}

func clientKey(workspaceRoot, serverID string) string { return workspaceRoot + "::" + serverID }

func (s *Service) dispatchDiagnostics(ev DiagnosticsEvent) {
	s.mu.Lock()
	fn := s.emitDiag
	s.mu.Unlock()
	if fn != nil {
		fn(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventDiagnostics, ev)
	}
}

func (s *Service) dispatchIndexProgress(ev IndexProgressEvent) {
	if app := application.Get(); app != nil {
		app.Event.Emit(EventIndexProgress, ev)
	}
}

func findServerBinaryIn(workspaceRoot, serverRoot string, candidates []string) (string, string) {
	// 1. Check project-local virtualenvs / node_modules first when opening a local workspace.
	//    Only for trusted projects: language servers start automatically when a file is opened,
	//    so an untrusted repo must never get its own binaries executed (Workspace Trust).
	if workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") && trust.Shared().IsTrusted(workspaceRoot) {
		var localDirs []string
		if serverRoot != workspaceRoot && serverRoot != "" {
			localDirs = append(localDirs,
				filepath.Join(serverRoot, ".venv", "bin"),
				filepath.Join(serverRoot, "venv", "bin"),
				filepath.Join(serverRoot, "node_modules", ".bin"),
			)
		}
		localDirs = append(localDirs,
			filepath.Join(workspaceRoot, ".venv", "bin"),
			filepath.Join(workspaceRoot, "venv", "bin"),
			filepath.Join(workspaceRoot, "node_modules", ".bin"),
			filepath.Join(workspaceRoot, "frontend", "node_modules", ".bin"),
		)
		for _, name := range candidates {
			for _, dir := range localDirs {
				full := filepath.Join(dir, name)
				if fi, err := os.Stat(full); err == nil && !fi.IsDir() && (fi.Mode()&0o111) != 0 {
					return full, name
				}
			}
		}
	}

	// 2. Check Scarp managed tools bin directory + augmented macOS PATH (Homebrew, nvm, Go, Cargo).
	for _, name := range candidates {
		if p := tools.FindBinary(name); p != "" {
			return p, name
		}
	}
	return "", ""
}

func augmentedEnv() []string {
	return tools.AugmentedEnv()
}

func pathToURI(filePath string) string {
	if u, ok := sshPathToFileURI(filePath); ok {
		return u
	}
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	u := url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(abs),
	}
	return u.String()
}

func uriToPath(rawURI string) string {
	u, err := url.Parse(rawURI)
	if err != nil || u.Scheme != "file" {
		return rawURI
	}
	return filepath.FromSlash(u.Path)
}

func parseDiagnosticsNotification(wsRoot string, raw json.RawMessage) (DiagnosticsEvent, bool) {
	var payload struct {
		URI         string `json:"uri"`
		Diagnostics []struct {
			Range struct {
				Start struct {
					Line      int `json:"line"`
					Character int `json:"character"`
				} `json:"start"`
				End struct {
					Line      int `json:"line"`
					Character int `json:"character"`
				} `json:"end"`
			} `json:"range"`
			Severity int    `json:"severity"`
			Source   string `json:"source"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.URI == "" {
		return DiagnosticsEvent{}, false
	}

	diags := make([]Diagnostic, 0, len(payload.Diagnostics))
	for _, d := range payload.Diagnostics {
		sev := "info"
		switch d.Severity {
		case 1:
			sev = "error"
		case 2:
			sev = "warning"
		case 3:
			sev = "info"
		case 4:
			sev = "hint"
		}
		diags = append(diags, Diagnostic{
			Line:     d.Range.Start.Line + 1,
			Col:      d.Range.Start.Character + 1,
			EndLine:  d.Range.End.Line + 1,
			EndCol:   d.Range.End.Character + 1,
			Severity: sev,
			Message:  d.Message,
			Source:   d.Source,
		})
	}

	return DiagnosticsEvent{
		WorkspaceRoot: wsRoot,
		FilePath:      uriToPathInWorkspace(wsRoot, payload.URI),
		Diagnostics:   diags,
	}, true
}

func parseCompletionResponse(raw json.RawMessage) []CompletionItem {
	type rawItem struct {
		Label      string `json:"label"`
		Kind       int    `json:"kind"`
		Detail     string `json:"detail"`
		InsertText string `json:"insertText"`
	}
	var list struct {
		Items []rawItem `json:"items"`
	}
	var rawItems []rawItem
	if err := json.Unmarshal(raw, &list); err == nil && len(list.Items) > 0 {
		rawItems = list.Items
	} else {
		_ = json.Unmarshal(raw, &rawItems)
	}

	limit := len(rawItems)
	if limit > 80 {
		limit = 80
	}
	items := make([]CompletionItem, 0, limit)
	for _, it := range rawItems[:limit] {
		ins := it.InsertText
		if ins == "" {
			ins = it.Label
		}
		items = append(items, CompletionItem{
			Label:      it.Label,
			Kind:       completionKindLabel(it.Kind),
			Detail:     it.Detail,
			InsertText: ins,
		})
	}
	return items
}

func completionKindLabel(kind int) string {
	switch kind {
	case 2, 3, 4:
		return "function"
	case 5, 6:
		return "variable"
	case 7, 8, 22:
		return "type"
	case 9:
		return "namespace"
	case 10:
		return "property"
	case 14:
		return "keyword"
	case 21:
		return "constant"
	default:
		return "text"
	}
}

func parseHoverResponse(raw json.RawMessage) string {
	var h struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := json.Unmarshal(raw, &h); err != nil || len(h.Contents) == 0 {
		return ""
	}
	// MarkupContent { kind, value }
	var markup struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(h.Contents, &markup) == nil && markup.Value != "" {
		return strings.TrimSpace(markup.Value)
	}
	// Plain string
	var str string
	if json.Unmarshal(h.Contents, &str) == nil && str != "" {
		return strings.TrimSpace(str)
	}
	// Array of MarkedString
	var arr []json.RawMessage
	if json.Unmarshal(h.Contents, &arr) == nil {
		var parts []string
		for _, el := range arr {
			var s string
			if json.Unmarshal(el, &s) == nil && s != "" {
				parts = append(parts, s)
				continue
			}
			var obj struct {
				Value string `json:"value"`
			}
			if json.Unmarshal(el, &obj) == nil && obj.Value != "" {
				parts = append(parts, obj.Value)
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n\n"))
	}
	return ""
}

func parseDefinitionResponse(workspaceRoot string, raw json.RawMessage) *DefinitionLocation {
	type loc struct {
		URI   string `json:"uri"`
		Range struct {
			Start struct {
				Line      int `json:"line"`
				Character int `json:"character"`
			} `json:"start"`
		} `json:"range"`
	}
	var single loc
	if json.Unmarshal(raw, &single) == nil && single.URI != "" {
		return &DefinitionLocation{
			FilePath: uriToPathInWorkspace(workspaceRoot, single.URI),
			Line:     single.Range.Start.Line + 1,
			Col:      single.Range.Start.Character + 1,
		}
	}
	var many []loc
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 && many[0].URI != "" {
		return &DefinitionLocation{
			FilePath: uriToPathInWorkspace(workspaceRoot, many[0].URI),
			Line:     many[0].Range.Start.Line + 1,
			Col:      many[0].Range.Start.Character + 1,
		}
	}
	return nil
}
