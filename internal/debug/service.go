package debug

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/fsutil"

	"scarp/internal/pyenv"
	"scarp/internal/tools"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const EventDebug = "debug:event"

// DebugLaunchRequest starts a DAP debugging session for a file or test.
type DebugLaunchRequest struct {
	WorkspaceRoot string           `json:"workspaceRoot"`
	FilePath      string           `json:"filePath"`
	Language      string           `json:"language"`
	Mode          string           `json:"mode"`     // "debug" | "test"
	TestName      string           `json:"testName"` // optional single test filter
	SuiteName     string           `json:"suiteName"`
	Args          []string         `json:"args"`
	Breakpoints   map[string][]int `json:"breakpoints"` // filePath -> 1-based line numbers
}

// AdapterStatus reports whether a language debugger adapter is installed and ready.
type AdapterStatus struct {
	Language  string `json:"language"`
	Adapter   string `json:"adapter"`
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	ToolID    string `json:"toolId"`
}

// StackFrame represents one frame in the paused call stack.
type StackFrame struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// DebugVariable represents a scope, local variable, or expandable child variable.
type DebugVariable struct {
	Name               string `json:"name"`
	Value              string `json:"value"`
	Type               string `json:"type"`
	VariablesReference int    `json:"variablesReference"`
}

// EvalResult holds the result of evaluating an expression in the paused frame.
type EvalResult struct {
	Result             string `json:"result"`
	Type               string `json:"type"`
	VariablesReference int    `json:"variablesReference"`
}

// BreakpointStatus reports verified breakpoint line placement from the adapter.
type BreakpointStatus struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Verified bool   `json:"verified"`
	Message  string `json:"message,omitempty"`
}

// DebugEvent streams live debugger state transitions and output to the frontend.
type DebugEvent struct {
	Type     string `json:"type"` // "started" | "stopped" | "continued" | "output" | "terminated" | "error"
	Reason   string `json:"reason,omitempty"`
	ThreadID int    `json:"threadId,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Category string `json:"category,omitempty"`
	Output   string `json:"output,omitempty"`
	Message  string `json:"message,omitempty"`
}

// DebugSessionInfo summarizes the currently active debug session.
type DebugSessionInfo struct {
	Active   bool   `json:"active"`
	State    string `json:"state"` // "idle" | "running" | "paused"
	Language string `json:"language"`
	Adapter  string `json:"adapter"`
	FilePath string `json:"filePath"`
	ThreadID int    `json:"threadId"`
}

type dapEnvelope struct {
	Seq        int64           `json:"seq"`
	Type       string          `json:"type"` // "request" | "response" | "event"
	Command    string          `json:"command,omitempty"`
	RequestSeq int64           `json:"request_seq,omitempty"`
	Success    bool            `json:"success,omitempty"`
	Message    string          `json:"message,omitempty"`
	Event      string          `json:"event,omitempty"`
	Arguments  any             `json:"arguments,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
}

type dapSession struct {
	language      string
	adapter       string
	filePath      string
	cmd           *exec.Cmd
	conn          io.Closer
	writer        io.Writer
	writeMu       sync.Mutex
	pendingMu     sync.Mutex
	pending       map[int64]chan dapEnvelope
	seq           atomic.Int64
	initializedCh chan struct{}
	initOnce      sync.Once
	closed        atomic.Bool
	threadID      atomic.Int64
	state         string // "running" | "paused"
	stateMu       sync.Mutex
	onEvent       func(DebugEvent)
	// realPaths: the adapter only knows files by their real path (lldb reads paths from
	// debug info). Breakpoints go out with symlinks resolved and frames come back in the
	// spelling the editor used (userPaths: real path -> editor path).
	realPaths bool
	userPaths map[string]string
}

func newDAPSession(language, adapter, filePath string, r io.Reader, w io.Writer, closer io.Closer, cmd *exec.Cmd, onEvent func(DebugEvent)) *dapSession {
	s := &dapSession{
		language:      language,
		adapter:       adapter,
		filePath:      filePath,
		cmd:           cmd,
		conn:          closer,
		writer:        w,
		pending:       make(map[int64]chan dapEnvelope),
		initializedCh: make(chan struct{}),
		state:         "running",
		onEvent:       onEvent,
	}
	s.threadID.Store(1)
	go s.readLoop(bufio.NewReader(r))
	return s
}

func (d *dapSession) sendRequestAsync(command string, args any) (int64, chan dapEnvelope, error) {
	seq := d.seq.Add(1)
	ch := make(chan dapEnvelope, 1)
	d.pendingMu.Lock()
	d.pending[seq] = ch
	d.pendingMu.Unlock()

	msg := dapEnvelope{
		Seq:       seq,
		Type:      "request",
		Command:   command,
		Arguments: args,
	}
	body, err := json.Marshal(msg)
	if err != nil {
		return 0, nil, err
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))

	d.writeMu.Lock()
	_, wErr := io.WriteString(d.writer, header)
	if wErr == nil {
		_, wErr = d.writer.Write(body)
	}
	d.writeMu.Unlock()
	if wErr != nil {
		d.pendingMu.Lock()
		delete(d.pending, seq)
		d.pendingMu.Unlock()
		return 0, nil, wErr
	}
	return seq, ch, nil
}

func (d *dapSession) call(ctx context.Context, command string, args any) (json.RawMessage, error) {
	seq, ch, err := d.sendRequestAsync(command, args)
	if err != nil {
		return nil, err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, errors.New("debug adapter connection closed")
		}
		if !resp.Success {
			msg := resp.Message
			if msg == "" {
				msg = fmt.Sprintf("DAP %s failed", command)
			}
			return nil, errors.New(msg)
		}
		return resp.Body, nil
	case <-ctx.Done():
		d.pendingMu.Lock()
		delete(d.pending, seq)
		d.pendingMu.Unlock()
		return nil, ctx.Err()
	}
}

func (d *dapSession) readLoop(br *bufio.Reader) {
	defer func() {
		d.pendingMu.Lock()
		for k, ch := range d.pending {
			close(ch)
			delete(d.pending, k)
		}
		d.pendingMu.Unlock()
		if !d.closed.Swap(true) && d.onEvent != nil {
			d.onEvent(DebugEvent{Type: "terminated"})
		}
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
				if n, err := strconv.Atoi(strings.TrimSpace(line[len("content-length:"):])); err == nil {
					contentLen = n
				}
			}
		}
		if contentLen <= 0 {
			continue
		}
		buf := make([]byte, contentLen)
		if _, err := io.ReadFull(br, buf); err != nil {
			return
		}
		var env dapEnvelope
		if err := json.Unmarshal(buf, &env); err != nil {
			continue
		}

		switch env.Type {
		case "response":
			d.pendingMu.Lock()
			ch, ok := d.pending[env.RequestSeq]
			if ok {
				delete(d.pending, env.RequestSeq)
			}
			d.pendingMu.Unlock()
			if ok {
				ch <- env
			}
		case "event":
			d.handleEvent(env)
		}
	}
}

func (d *dapSession) handleEvent(env dapEnvelope) {
	switch env.Event {
	case "initialized":
		d.initOnce.Do(func() { close(d.initializedCh) })
	case "stopped":
		var body struct {
			Reason   string `json:"reason"`
			ThreadID int    `json:"threadId"`
		}
		_ = json.Unmarshal(env.Body, &body)
		if body.ThreadID > 0 {
			d.threadID.Store(int64(body.ThreadID))
		}
		d.stateMu.Lock()
		d.state = "paused"
		d.stateMu.Unlock()
		if d.onEvent != nil {
			d.onEvent(DebugEvent{
				Type:     "stopped",
				Reason:   body.Reason,
				ThreadID: int(d.threadID.Load()),
			})
		}
	case "continued":
		d.stateMu.Lock()
		d.state = "running"
		d.stateMu.Unlock()
		if d.onEvent != nil {
			d.onEvent(DebugEvent{Type: "continued", ThreadID: int(d.threadID.Load())})
		}
	case "output":
		var body struct {
			Category string `json:"category"`
			Output   string `json:"output"`
		}
		_ = json.Unmarshal(env.Body, &body)
		if body.Output != "" && d.onEvent != nil {
			d.onEvent(DebugEvent{
				Type:     "output",
				Category: body.Category,
				Output:   body.Output,
			})
		}
	case "terminated", "exited":
		if !d.closed.Swap(true) && d.onEvent != nil {
			d.onEvent(DebugEvent{Type: "terminated"})
		}
	}
}

func (d *dapSession) close() {
	d.closed.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	_, _ = d.call(ctx, "disconnect", map[string]any{"terminateDebuggee": true})
	cancel()
	if d.conn != nil {
		_ = d.conn.Close()
	}
	if d.cmd != nil && d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
	}
}

type debugBackend interface {
	isClosed() bool
	info() DebugSessionInfo
	setBreakpoints(ctx context.Context, filePath string, lines []int) ([]BreakpointStatus, error)
	step(ctx context.Context, action string) error
	stackFrames(ctx context.Context) ([]StackFrame, error)
	variables(ctx context.Context, frameID int, varRef int) ([]DebugVariable, error)
	evaluate(ctx context.Context, frameID int, expression string) (*EvalResult, error)
	close()
}

func (d *dapSession) isClosed() bool { return d.closed.Load() }

func (d *dapSession) info() DebugSessionInfo {
	d.stateMu.Lock()
	st := d.state
	d.stateMu.Unlock()
	return DebugSessionInfo{
		Active:   !d.closed.Load(),
		State:    st,
		Language: d.language,
		Adapter:  d.adapter,
		FilePath: d.filePath,
		ThreadID: int(d.threadID.Load()),
	}
}

func (d *dapSession) setBreakpoints(ctx context.Context, filePath string, lines []int) ([]BreakpointStatus, error) {
	return setBreakpointsOnSession(ctx, d, filePath, lines)
}

func (d *dapSession) step(ctx context.Context, cmd string) error {
	_, err := d.call(ctx, cmd, map[string]any{
		"threadId": int(d.threadID.Load()),
	})
	if err == nil && cmd != "pause" {
		d.stateMu.Lock()
		d.state = "running"
		d.stateMu.Unlock()
	}
	return err
}

func (d *dapSession) stackFrames(ctx context.Context) ([]StackFrame, error) {
	raw, err := d.call(ctx, "stackTrace", map[string]any{
		"threadId":   int(d.threadID.Load()),
		"startFrame": 0,
		"levels":     40,
	})
	if err != nil {
		return nil, err
	}
	var body struct {
		StackFrames []struct {
			ID     int    `json:"id"`
			Name   string `json:"name"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Source struct {
				Path string `json:"path"`
			} `json:"source"`
		} `json:"stackFrames"`
	}
	_ = json.Unmarshal(raw, &body)
	frames := make([]StackFrame, 0, len(body.StackFrames))
	for _, f := range body.StackFrames {
		frames = append(frames, StackFrame{
			ID:   f.ID,
			Name: f.Name,
			File: d.editorPath(f.Source.Path),
			Line: f.Line,
			Col:  f.Column,
		})
	}
	return frames, nil
}

func (d *dapSession) variables(ctx context.Context, frameID int, varRef int) ([]DebugVariable, error) {
	if varRef == 0 {
		rawScopes, err := d.call(ctx, "scopes", map[string]any{"frameId": frameID})
		if err != nil {
			return nil, err
		}
		var scopeBody struct {
			Scopes []struct {
				Name               string `json:"name"`
				VariablesReference int    `json:"variablesReference"`
			} `json:"scopes"`
		}
		_ = json.Unmarshal(rawScopes, &scopeBody)
		if len(scopeBody.Scopes) == 0 {
			return nil, nil
		}
		varRef = scopeBody.Scopes[0].VariablesReference
	}
	rawVars, err := d.call(ctx, "variables", map[string]any{
		"variablesReference": varRef,
	})
	if err != nil {
		return nil, err
	}
	var varBody struct {
		Variables []DebugVariable `json:"variables"`
	}
	_ = json.Unmarshal(rawVars, &varBody)
	return varBody.Variables, nil
}

func (d *dapSession) evaluate(ctx context.Context, frameID int, expression string) (*EvalResult, error) {
	raw, err := d.call(ctx, "evaluate", map[string]any{
		"expression": expression,
		"frameId":    frameID,
		"context":    "repl",
	})
	if err != nil {
		return nil, err
	}
	var res EvalResult
	_ = json.Unmarshal(raw, &res)
	return &res, nil
}

// Service manages the active Visual Debugger session (DAP for Go/Python, V8 CDP for TypeScript/JS).
type Service struct {
	mu      sync.Mutex
	session debugBackend
	emitEvt func(DebugEvent)
}

// NewService creates a Debug Service.
func NewService() *Service {
	return &Service{}
}

// CheckAdapters reports installed status of Go (dlv), Python (debugpy), and TypeScript/JS (Node V8) debuggers.
func (s *Service) CheckAdapters(workspaceRoot string) map[string]AdapterStatus {
	dlvPath := tools.FindBinary("dlv")
	pyAdapter := findDebugpyPython(workspaceRoot, workspaceRoot)
	nodePath := tools.FindBinary("node")
	lldbPath := findLLDBDAP()
	return map[string]AdapterStatus{
		"go": {
			Language:  "go",
			Adapter:   "dlv (Delve DAP)",
			Installed: dlvPath != "",
			Path:      dlvPath,
			ToolID:    "go-debug",
		},
		"python": {
			Language:  "python",
			Adapter:   "debugpy",
			Installed: pyAdapter != "",
			Path:      pyAdapter,
			ToolID:    "python-debug",
		},
		"rust": {
			Language:  "rust",
			Adapter:   "lldb-dap",
			Installed: lldbPath != "",
			Path:      lldbPath,
			ToolID:    "",
		},
		"typescript": {
			Language:  "typescript",
			Adapter:   "Node.js V8 Inspector (built-in)",
			Installed: nodePath != "",
			Path:      nodePath,
			ToolID:    "",
		},
	}
}

// GetSessionInfo returns the current debugger session state.
func (s *Service) GetSessionInfo() DebugSessionInfo {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		return DebugSessionInfo{Active: false, State: "idle"}
	}
	return sess.info()
}

// StartDebug launches a visual debug session for Go (dlv), Python (debugpy), or TypeScript/JS (Node V8 Inspector).
func (s *Service) StartDebug(req DebugLaunchRequest) (*DebugSessionInfo, error) {
	if req.WorkspaceRoot == "" || strings.HasPrefix(req.WorkspaceRoot, "ssh://") {
		return nil, errors.New("visual debugger requires a local project")
	}

	s.StopDebug()

	if req.FilePath != "" && !strings.HasPrefix(strings.TrimSpace(req.FilePath), "-m ") && !filepath.IsAbs(req.FilePath) {
		req.FilePath = filepath.Join(req.WorkspaceRoot, req.FilePath)
	}

	switch req.Language {
	case "typescript", "tsx", "javascript", "jsx":
		cdp, err := s.startNodeCDP(req)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.session = cdp
		s.mu.Unlock()
		s.emit(DebugEvent{Type: "started", Message: fmt.Sprintf("Debugging %s (%s)", filepath.Base(req.FilePath), cdp.adapter)})
		info := s.GetSessionInfo()
		return &info, nil

	case "go", "python", "rust":
		var (
			sess       *dapSession
			launchArgs map[string]any
			err        error
		)
		switch req.Language {
		case "go":
			sess, launchArgs, err = s.startGoDelve(req)
		case "rust":
			sess, launchArgs, err = s.startRustLLDB(req)
		default:
			sess, launchArgs, err = s.startPythonDebugpy(req)
		}
		if err != nil {
			return nil, err
		}
		if err := s.runDAPHandshake(sess, launchArgs, req.Breakpoints); err != nil {
			sess.close()
			return nil, err
		}
		s.mu.Lock()
		s.session = sess
		s.mu.Unlock()
		s.emit(DebugEvent{Type: "started", Message: fmt.Sprintf("Debugging %s (%s)", filepath.Base(req.FilePath), sess.adapter)})
		info := s.GetSessionInfo()
		return &info, nil

	default:
		return nil, fmt.Errorf("visual debugger supports Go, Python, Rust tests and TypeScript/JS (got %q)", req.Language)
	}
}

func (s *Service) runDAPHandshake(sess *dapSession, launchArgs map[string]any, breakpoints map[string][]int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Initialize DAP
	if _, err := sess.call(ctx, "initialize", map[string]any{
		"clientID":        "scarp",
		"clientName":      "Scarp",
		"adapterID":       sess.adapter,
		"linesStartAt1":   true,
		"columnsStartAt1": true,
		"pathFormat":      "path",
	}); err != nil {
		return fmt.Errorf("DAP initialize failed: %w", err)
	}

	// 2. Send launch asynchronously (DAP spec: adapter emits `initialized`, waits for configurationDone, then responds to launch)
	_, launchCh, err := sess.sendRequestAsync("launch", launchArgs)
	if err != nil {
		return fmt.Errorf("DAP launch send failed: %w", err)
	}

	// 3. Wait for the initialized event. Some adapters (lldb-dap) answer launch first; the
	// program still waits for configurationDone, so breakpoints must be sent either way.
	launchAnswered := false
	select {
	case <-sess.initializedCh:
	case resp := <-launchCh:
		if !resp.Success {
			return fmt.Errorf("DAP launch failed: %s", resp.Message)
		}
		launchAnswered = true
		select {
		case <-sess.initializedCh:
		case <-ctx.Done():
			return errors.New("timed out waiting for debug adapter initialization")
		}
	case <-ctx.Done():
		return errors.New("timed out waiting for debug adapter initialization")
	}

	// 4. Register all user breakpoints before configurationDone
	for fp, lines := range breakpoints {
		if len(lines) == 0 {
			continue
		}
		_, _ = setBreakpointsOnSession(ctx, sess, fp, lines)
	}

	// 5. ConfigurationDone -> starts execution
	if _, err := sess.call(ctx, "configurationDone", map[string]any{}); err != nil {
		return fmt.Errorf("DAP configurationDone failed: %w", err)
	}

	// 6. Wait briefly for launch response (error if binary failed to compile/start)
	if launchAnswered {
		return nil
	}
	select {
	case resp, ok := <-launchCh:
		if ok && !resp.Success {
			return fmt.Errorf("debug launch failed: %s", resp.Message)
		}
	case <-time.After(10 * time.Second):
		// Running long-lived target is fine
	}
	return nil
}

func (s *Service) startGoDelve(req DebugLaunchRequest) (*dapSession, map[string]any, error) {
	dlvBin := tools.FindBinary("dlv")
	if dlvBin == "" {
		return nil, nil, errors.New("Delve (dlv) is not installed — install Go Debugger in Settings → Languages & Tools")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	buildDir, launchArgs := goLaunch(req)
	cmd := exec.Command(dlvBin, "dap", "--listen="+addr)
	cmd.Dir = buildDir
	cmd.Env = tools.AugmentedEnv()
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start dlv dap: %w", err)
	}

	var conn net.Conn
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		conn, err = net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if conn == nil {
		_ = cmd.Process.Kill()
		return nil, nil, fmt.Errorf("could not connect to dlv dap on %s: %v", addr, err)
	}

	sess := newDAPSession("go", "dlv", req.FilePath, conn, conn, conn, cmd, s.handleSessionEvent)
	return sess, launchArgs, nil
}

// goLaunch returns the folder dlv must run in and its DAP launch arguments. dlv builds from
// the file's own module: a nested go.mod (monorepo) is a separate module and building it from
// the repository root fails with "directory outside main module". Tests run in their package
// folder, as go test does (testdata/ and other relative paths).
func goLaunch(req DebugLaunchRequest) (string, map[string]any) {
	modDir := nearestDirWith(req.FilePath, req.WorkspaceRoot, "go.mod")
	mode := req.Mode
	if mode == "" {
		if strings.HasSuffix(strings.ToLower(req.FilePath), "_test.go") {
			mode = "test"
		} else {
			mode = "debug"
		}
	}
	program := filepath.Dir(req.FilePath)
	if program == "" || program == "." {
		program = req.WorkspaceRoot
	}
	cwd := req.WorkspaceRoot
	if mode == "test" {
		cwd = program
	}
	launchArgs := map[string]any{
		"request": "launch",
		"mode":    mode,
		"program": program,
		"cwd":     cwd,
	}
	if mode == "test" && req.TestName != "" {
		launchArgs["args"] = []string{"-test.run", "^" + regexp.QuoteMeta(req.TestName) + "$"}
	} else if len(req.Args) > 0 {
		launchArgs["args"] = req.Args
	}
	return modDir, launchArgs
}

func (s *Service) startPythonDebugpy(req DebugLaunchRequest) (*dapSession, map[string]any, error) {
	startDir := req.WorkspaceRoot
	if fp := strings.TrimSpace(req.FilePath); fp != "" && !strings.HasPrefix(fp, "-m ") {
		startDir = filepath.Dir(fp)
	}
	adapterPy := findDebugpyPython(req.WorkspaceRoot, startDir)
	if adapterPy == "" {
		return nil, nil, errors.New("debugpy is not installed — install Python Debugger in Settings → Languages & Tools")
	}
	targetPy := findProjectPython(req.WorkspaceRoot, startDir)
	if targetPy == "" {
		targetPy = adapterPy
	}

	cmd := exec.Command(adapterPy, "-m", "debugpy.adapter")
	cmd.Dir = req.WorkspaceRoot
	cmd.Env = tools.AugmentedEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start debugpy adapter: %w", err)
	}

	launchArgs := map[string]any{
		"request":    "launch",
		"cwd":        pythonCwd(req),
		"python":     targetPy,
		"console":    "internalConsole",
		"justMyCode": true,
	}
	if req.Mode == "test" {
		target := req.FilePath
		if req.SuiteName != "" && req.TestName != "" && req.SuiteName != req.TestName {
			target = fmt.Sprintf("%s::%s::%s", req.FilePath, req.SuiteName, req.TestName)
		} else if req.TestName != "" {
			target = fmt.Sprintf("%s::%s", req.FilePath, req.TestName)
		}
		launchArgs["module"] = "pytest"
		args := []string{"-v", "--no-header"}
		if target != "" {
			args = append(args, target)
		}
		if len(req.Args) > 0 {
			args = append(args, req.Args...)
		}
		launchArgs["args"] = args
	} else if strings.HasPrefix(strings.TrimSpace(req.FilePath), "-m ") {
		parts := strings.Fields(strings.TrimSpace(req.FilePath))
		if len(parts) >= 2 {
			launchArgs["module"] = parts[1]
			args := append([]string{}, parts[2:]...)
			args = append(args, req.Args...)
			if len(args) > 0 {
				launchArgs["args"] = args
			}
		}
	} else {
		launchArgs["program"] = req.FilePath
		if len(req.Args) > 0 {
			launchArgs["args"] = req.Args
		}
	}

	sess := newDAPSession("python", "debugpy", req.FilePath, stdout, stdin, stdin, cmd, s.handleSessionEvent)
	return sess, launchArgs, nil
}

// pythonCwd is where a debugged Python program starts: tests run from their sub-project (its
// pytest.ini / conftest.py / Django settings apply), scripts from the workspace root.
func pythonCwd(req DebugLaunchRequest) string {
	if req.Mode != "test" {
		return req.WorkspaceRoot
	}
	return nearestDirWith(req.FilePath, req.WorkspaceRoot, "pyproject.toml", "pytest.ini", "setup.cfg", "setup.py", "tox.ini", "manage.py")
}

// nearestDirWith returns the closest folder from file's folder up to root that holds one of
// names; root when none does.
func nearestDirWith(file, root string, names ...string) string {
	if file == "" || !filepath.IsAbs(file) {
		return root
	}
	root = filepath.Clean(root)
	dir := filepath.Dir(file)
	for {
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			return root
		}
		for _, n := range names {
			if st, err := os.Stat(filepath.Join(dir, n)); err == nil && !st.IsDir() {
				return dir
			}
		}
		if rel == "." {
			return root
		}
		dir = filepath.Dir(dir)
	}
}

func (s *Service) handleSessionEvent(ev DebugEvent) {
	if ev.Type == "terminated" {
		s.mu.Lock()
		s.session = nil
		s.mu.Unlock()
	}
	s.emit(ev)
}

// SetBreakpoints updates breakpoints for a file in the active debug session.
func (s *Service) SetBreakpoints(filePath string, lines []int) ([]BreakpointStatus, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		out := make([]BreakpointStatus, 0, len(lines))
		for _, ln := range lines {
			out = append(out, BreakpointStatus{File: filePath, Line: ln, Verified: false})
		}
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sess.setBreakpoints(ctx, filePath, lines)
}

// adapterPath is filePath as the adapter knows it.
func (d *dapSession) adapterPath(filePath string) string {
	if !d.realPaths || filePath == "" {
		return filePath
	}
	real := fsutil.Canonical(filePath)
	d.stateMu.Lock()
	if d.userPaths == nil {
		d.userPaths = map[string]string{}
	}
	d.userPaths[real] = filePath
	d.stateMu.Unlock()
	return real
}

// editorPath maps a path the adapter reported back to the spelling the editor uses.
func (d *dapSession) editorPath(p string) string {
	if !d.realPaths || p == "" {
		return p
	}
	d.stateMu.Lock()
	user, ok := d.userPaths[filepath.Clean(p)]
	d.stateMu.Unlock()
	if ok {
		return user
	}
	if d.filePath != "" && fsutil.SamePath(d.filePath, p) {
		return d.filePath
	}
	return p
}

func setBreakpointsOnSession(ctx context.Context, sess *dapSession, filePath string, lines []int) ([]BreakpointStatus, error) {
	bps := make([]map[string]any, 0, len(lines))
	for _, ln := range lines {
		bps = append(bps, map[string]any{"line": ln})
	}
	raw, err := sess.call(ctx, "setBreakpoints", map[string]any{
		"source":      map[string]any{"path": sess.adapterPath(filePath)},
		"breakpoints": bps,
	})
	if err != nil {
		return nil, err
	}
	var body struct {
		Breakpoints []struct {
			Line     int    `json:"line"`
			Verified bool   `json:"verified"`
			Message  string `json:"message"`
		} `json:"breakpoints"`
	}
	_ = json.Unmarshal(raw, &body)
	out := make([]BreakpointStatus, 0, len(body.Breakpoints))
	for _, b := range body.Breakpoints {
		out = append(out, BreakpointStatus{
			File:     filePath,
			Line:     b.Line,
			Verified: b.Verified,
			Message:  b.Message,
		})
	}
	return out, nil
}

// Continue resumes execution from a paused breakpoint.
func (s *Service) Continue() error { return s.stepCommand("continue") }

// StepOver executes the next line without stepping into function calls (F8).
func (s *Service) StepOver() error { return s.stepCommand("next") }

// StepInto steps into the function call on the current line (F7).
func (s *Service) StepInto() error { return s.stepCommand("stepIn") }

// StepOut runs until returning from the current function (Shift+F8).
func (s *Service) StepOut() error { return s.stepCommand("stepOut") }

// Pause suspends running execution.
func (s *Service) Pause() error { return s.stepCommand("pause") }

func (s *Service) stepCommand(cmd string) error {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		return errors.New("no active debug session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sess.step(ctx, cmd)
}

// StopDebug terminates the active debugging session.
func (s *Service) StopDebug() {
	s.mu.Lock()
	sess := s.session
	s.session = nil
	s.mu.Unlock()
	if sess != nil {
		sess.close()
	}
}

// GetStackFrames retrieves the current call stack when paused.
func (s *Service) GetStackFrames() ([]StackFrame, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sess.stackFrames(ctx)
}

// GetVariables fetches scope variables for frameID (when varRef == 0) or expands child variables (varRef > 0).
func (s *Service) GetVariables(frameID int, varRef int) ([]DebugVariable, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sess.variables(ctx, frameID, varRef)
}

// Evaluate evaluates an expression in the context of frameID.
func (s *Service) Evaluate(frameID int, expression string) (*EvalResult, error) {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil || sess.isClosed() {
		return nil, errors.New("no active debug session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return sess.evaluate(ctx, frameID, expression)
}

// findProjectPython returns the interpreter for code in startDir: the nearest virtualenv up to
// wsRoot (a sub-project's own .venv in a monorepo), else python3 on PATH.
func findProjectPython(wsRoot, startDir string) string {
	if wsRoot != "" && !strings.HasPrefix(wsRoot, "ssh://") {
		if py := pyenv.ProjectPython(startDir, wsRoot); py != "" {
			return py
		}
	}
	return tools.FindBinary("python3")
}

func findDebugpyPython(wsRoot, startDir string) string {
	candidates := []string{
		filepath.Join(tools.PacksDir(), "python-debug", "venv", "bin", "python"),
	}
	if wsRoot != "" && !strings.HasPrefix(wsRoot, "ssh://") {
		if py := pyenv.ProjectPython(startDir, wsRoot); py != "" {
			candidates = append([]string{py}, candidates...)
		}
	}
	if py3 := tools.FindBinary("python3"); py3 != "" {
		candidates = append(candidates, py3)
	}

	for _, py := range candidates {
		if st, err := os.Stat(py); err != nil || st.IsDir() {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := exec.CommandContext(ctx, py, "-c", "import debugpy").Run()
		cancel()
		if err == nil {
			return py
		}
	}
	return ""
}

func (s *Service) emit(ev DebugEvent) {
	s.mu.Lock()
	custom := s.emitEvt
	s.mu.Unlock()
	if custom != nil {
		custom(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventDebug, ev)
	}
}
