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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/tools"
	"scarp/internal/trust"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventDiagnostics = "lsp:diagnostics"

// ServerStatus describes an LSP server's availability and running state for a language.
type ServerStatus struct {
	Language    string `json:"language"`
	ServerName  string `json:"serverName"`
	Running     bool   `json:"running"`
	Installed   bool   `json:"installed"`
	InstallHint string `json:"installHint"`
	Error       string `json:"error"`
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

type serverSpec struct {
	group       string
	binary      string
	fallbacks   []string
	args        []string
	installHint string
}

func specForLanguage(lang string) (serverSpec, bool) {
	switch lang {
	case "go":
		return serverSpec{
			group:       "go",
			binary:      "gopls",
			args:        []string{},
			installHint: "go install golang.org/x/tools/gopls@latest",
		}, true
	case "typescript", "tsx", "javascript", "jsx":
		return serverSpec{
			group:       "ts",
			binary:      "typescript-language-server",
			args:        []string{"--stdio"},
			installHint: "npm i -g typescript-language-server typescript",
		}, true
	case "svelte":
		return serverSpec{
			group:       "svelte",
			binary:      "svelteserver",
			args:        []string{"--stdio"},
			installHint: "npm i -g svelte-language-server",
		}, true
	case "python":
		return serverSpec{
			group:       "python",
			binary:      "pyright-langserver",
			fallbacks:   []string{"pylsp"},
			args:        []string{"--stdio"},
			installHint: "npm i -g pyright",
		}, true
	case "rust":
		return serverSpec{
			group:       "rust",
			binary:      "rust-analyzer",
			args:        []string{},
			installHint: "rustup component add rust-analyzer",
		}, true
	default:
		return serverSpec{}, false
	}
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
	serverName    string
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
			_ = c.sendRaw(map[string]any{
				"jsonrpc": "2.0",
				"id":      rawID,
				"result":  nil,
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
		"rootUri":   pathToURI(c.workspaceRoot),
		"rootPath":  c.workspaceRoot,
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
		},
	}

	if _, err := c.call(ctx, "initialize", params); err != nil {
		return err
	}
	return c.notify("initialized", map[string]any{})
}

func (c *client) close() {
	_ = c.notify("exit", nil)
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

// Service manages per-workspace Language Server Protocol clients and in-memory symbol indexes.
type Service struct {
	mu       sync.Mutex
	clients  map[string]*client         // key: workspaceRoot + "::" + group
	indexes  map[string]*workspaceIndex // key: cleaned workspaceRoot
	emitDiag func(DiagnosticsEvent)

	janitorOnce sync.Once
}

// NewService creates an LSP Service.
func NewService() *Service {
	return &Service{
		clients: make(map[string]*client),
		indexes: make(map[string]*workspaceIndex),
	}
}

func (s *Service) setDiagEmitter(fn func(DiagnosticsEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitDiag = fn
}

// EnsureServer starts (or reuses) the LSP server for (workspaceRoot, language) and returns its status.
func (s *Service) EnsureServer(workspaceRoot string, language string) *ServerStatus {
	spec, ok := specForLanguage(language)
	if !ok {
		return &ServerStatus{Language: language, Installed: false}
	}

	key := workspaceRoot + "::" + spec.group
	s.mu.Lock()
	existing := s.clients[key]
	s.mu.Unlock()
	if existing != nil {
		return &ServerStatus{
			Language:    language,
			ServerName:  existing.serverName,
			Running:     true,
			Installed:   true,
			InstallHint: spec.installHint,
		}
	}

	binPath, binName := findServerBinary(workspaceRoot, spec)
	if binPath == "" {
		return &ServerStatus{
			Language:    language,
			ServerName:  spec.binary,
			Running:     false,
			Installed:   false,
			InstallHint: spec.installHint,
		}
	}

	args := spec.args
	if binName == "pylsp" {
		args = []string{}
	}

	cmd := exec.Command(binPath, args...)
	cmd.Dir = workspaceRoot
	cmd.Env = augmentedEnv()

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return &ServerStatus{Language: language, ServerName: binName, Installed: true, Error: err.Error()}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return &ServerStatus{Language: language, ServerName: binName, Installed: true, Error: err.Error()}
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		return &ServerStatus{Language: language, ServerName: binName, Installed: true, Error: err.Error()}
	}

	cl := newClient(workspaceRoot, binName, stdout, stdin, cmd, s.dispatchDiagnostics)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := cl.initialize(ctx); err != nil {
		cl.close()
		return &ServerStatus{Language: language, ServerName: binName, Installed: true, Error: err.Error()}
	}

	s.mu.Lock()
	s.clients[key] = cl
	s.mu.Unlock()

	return &ServerStatus{
		Language:    language,
		ServerName:  binName,
		Running:     true,
		Installed:   true,
		InstallHint: spec.installHint,
	}
}

// DidOpen notifies the LSP server that a document was opened.
func (s *Service) DidOpen(workspaceRoot string, language string, filePath string, text string) error {
	cl := s.getClient(workspaceRoot, language)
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
	cl := s.getClient(workspaceRoot, language)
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
	cl := s.getClient(workspaceRoot, language)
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
	cl := s.getClient(workspaceRoot, language)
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
	cl := s.getClient(workspaceRoot, language)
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
	cl := s.getClient(workspaceRoot, language)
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
	return parseDefinitionResponse(raw), nil
}

// StopLanguageServers shuts down any running LSP clients matching any of the given language IDs
// so newly installed/uninstalled language packs take effect immediately.
func (s *Service) StopLanguageServers(languages []string) {
	groups := make(map[string]bool)
	for _, lang := range languages {
		if spec, ok := specForLanguage(lang); ok {
			groups[spec.group] = true
		}
	}
	if len(groups) == 0 {
		return
	}
	s.mu.Lock()
	var toClose []*client
	for k, cl := range s.clients {
		if idx := strings.LastIndex(k, "::"); idx >= 0 {
			if groups[k[idx+2:]] {
				toClose = append(toClose, cl)
				delete(s.clients, k)
			}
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

func (s *Service) getClient(workspaceRoot string, language string) *client {
	spec, ok := specForLanguage(language)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clients[workspaceRoot+"::"+spec.group]
}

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

func findServerBinary(workspaceRoot string, spec serverSpec) (string, string) {
	candidates := append([]string{spec.binary}, spec.fallbacks...)

	// 1. Check project-local virtualenvs / node_modules first when opening a local workspace.
	//    Only for trusted projects: language servers start automatically when a file is opened,
	//    so an untrusted repo must never get its own binaries executed (Workspace Trust).
	if workspaceRoot != "" && !strings.HasPrefix(workspaceRoot, "ssh://") && trust.Shared().IsTrusted(workspaceRoot) {
		localDirs := []string{
			filepath.Join(workspaceRoot, ".venv", "bin"),
			filepath.Join(workspaceRoot, "venv", "bin"),
			filepath.Join(workspaceRoot, "node_modules", ".bin"),
			filepath.Join(workspaceRoot, "frontend", "node_modules", ".bin"),
		}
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
		FilePath:      uriToPath(payload.URI),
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

func parseDefinitionResponse(raw json.RawMessage) *DefinitionLocation {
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
			FilePath: uriToPath(single.URI),
			Line:     single.Range.Start.Line + 1,
			Col:      single.Range.Start.Character + 1,
		}
	}
	var many []loc
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 && many[0].URI != "" {
		return &DefinitionLocation{
			FilePath: uriToPath(many[0].URI),
			Line:     many[0].Range.Start.Line + 1,
			Col:      many[0].Range.Start.Character + 1,
		}
	}
	return nil
}
